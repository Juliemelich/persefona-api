// Command seed-annual-reports inserts annual report drafts with small
// generated test PDFs into the local database and the local object storage,
// so the website and the admin can be developed against the API.
//
// TEST DATA, LOCAL ONLY. The PDFs say on their page that they are test files
// and not real annual reports. The real reports are uploaded by hand in the
// admin. The command refuses any database or object storage that is not on
// this machine, except in a test deployment (STAGING=true).
package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"time"

	"github.com/Juliemelich/persefona-api/internal/annualreports"
	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/files"
	"github.com/Juliemelich/persefona-api/internal/files/pdftest"
	"github.com/Juliemelich/persefona-api/internal/storage"
)

// seedYears are the years of the test drafts.
var seedYears = []int{2022, 2023, 2024}

const cleanupTimeout = 30 * time.Second

type seedAuditLogger interface {
	LogEvent(ctx context.Context, q database.Querier, log audit.AuditLog) (*audit.AuditLog, error)
}

type objectStore interface {
	PutStream(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
	Delete(ctx context.Context, key string) error
}

// requireSeedStorage allows the object storage of a test deployment
// (STAGING=true) and otherwise only the local one.
func requireSeedStorage(cfg *storage.Config, staging bool) error {
	if staging && cfg != nil {
		return nil
	}
	return requireLocalStorage(cfg)
}

// requireLocalStorage refuses a missing storage configuration and any S3
// endpoint that is not a loopback host, so test PDFs never reach production.
func requireLocalStorage(cfg *storage.Config) error {
	if cfg == nil {
		return errors.New("S3 storage is not configured; set the local Garage S3_* variables")
	}
	host := cfg.Endpoint
	if h, _, err := net.SplitHostPort(cfg.Endpoint); err == nil {
		host = h
	}
	if strings.EqualFold(host, "localhost") {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return nil
	}
	return errors.New("S3_ENDPOINT must target the local object storage (localhost/127.0.0.1)")
}

// testPDF returns the generated test file of a year.
func testPDF(year int) []byte {
	return pdftest.PDF(pdftest.Options{Lines: []string{
		fmt.Sprintf("TESTOVACI SOUBOR - vyrocni zprava %d", year),
		"Neni to skutecna vyrocni zprava.",
		"Vytvoreno prikazem make seed-annual-reports pro lokalni vyvoj.",
	}})
}

// runSeed inserts a draft with a test PDF for every seed year that has no
// non-deleted report yet; existing reports, real or seeded, are never
// touched. Each year is one transaction; its object is uploaded inside it
// and deleted again when the transaction fails.
func runSeed(ctx context.Context, db *sql.DB, auditSvc seedAuditLogger, store objectStore, years []int) (int, error) {
	inserted := 0
	for _, year := range years {
		var uploadedKey string
		created, err := database.InTxResult(ctx, db, func(ctx context.Context, tx *sql.Tx) (bool, error) {
			if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('persefona:seed-annual-reports'))`); err != nil {
				return false, fmt.Errorf("acquire seed lock: %w", err)
			}
			repo := annualreports.NewRepository()
			taken, err := repo.YearTaken(ctx, tx, year, 0)
			if err != nil || taken {
				return false, err
			}
			var authorID int
			if err := tx.QueryRowContext(ctx, `SELECT id FROM staff ORDER BY id LIMIT 1`).Scan(&authorID); err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return false, errors.New("make seed-annual-reports requires an existing staff account; run make seed-admin first")
				}
				return false, fmt.Errorf("find author: %w", err)
			}
			id, err := repo.Create(ctx, tx, authorID, year)
			if err != nil {
				return false, fmt.Errorf("insert report %d: %w", year, err)
			}

			data := testPDF(year)
			pdf, err := files.ReceivePDF(bytes.NewReader(data), "")
			if err != nil {
				return false, fmt.Errorf("check generated PDF %d: %w", year, err)
			}
			defer pdf.Close()
			key := files.NewAnnualReportKey(id)
			if err := store.PutStream(ctx, key, pdf.Reader(), pdf.Size(), "application/pdf"); err != nil {
				return false, fmt.Errorf("upload PDF %d: %w", year, err)
			}
			uploadedKey = key
			if err := repo.SetFile(ctx, tx, id, key, pdf.Size(), pdf.SHA256()); err != nil {
				return false, err
			}

			for _, event := range []struct {
				action   audit.Action
				metadata audit.Metadata
			}{
				{audit.AnnualReportCreated, audit.Metadata{"year": year, "source": "development_seed"}},
				{audit.AnnualReportFileUploaded, audit.Metadata{"replaced": false, "size_bytes": pdf.Size(), "source": "development_seed"}},
			} {
				if _, err := auditSvc.LogEvent(ctx, tx, audit.AuditLog{
					ActorType:   domain.ActorTypeSystem,
					SubjectType: audit.SubjectAnnualReport,
					SubjectID:   &id,
					Action:      event.action,
					Entity:      audit.AnnualReport,
					EntityID:    &id,
					Metadata:    event.metadata,
				}); err != nil {
					return false, fmt.Errorf("audit report %d: %w", year, err)
				}
			}
			return true, nil
		})
		if err != nil {
			if uploadedKey != "" {
				cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
				if delErr := store.Delete(cleanupCtx, uploadedKey); delErr != nil {
					slog.Warn("failed to delete the test PDF of a failed seed", slog.Any("error", delErr))
				}
				cancel()
			}
			return inserted, err
		}
		if created {
			inserted++
		}
	}
	return inserted, nil
}
