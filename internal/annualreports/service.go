package annualreports

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"time"

	"github.com/lib/pq"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/files"
)

const (
	pqUniqueViolation = "23505"
	yearUniqueIndex   = "uq_annual_reports_year"

	// cleanupTimeout bounds best-effort object deletion, which runs detached
	// from the request context so a disconnecting client cannot skip it.
	cleanupTimeout = 30 * time.Second

	pdfContentType = "application/pdf"
)

// FileStore is the object storage of the PDFs; *storage.S3Store implements
// it. Its errors must not contain secrets.
type FileStore interface {
	PutStream(ctx context.Context, key string, r io.Reader, size int64, contentType string) error
	Delete(ctx context.Context, key string) error
}

// Service serves the public list and the staff management of annual
// reports. Every mutation writes its audit event in the same transaction.
type Service struct {
	db       *sql.DB
	repo     *Repository
	auditSvc audit.Logger
	files    FileStore
	// now gives the current year limit of report years.
	now func() time.Time
}

func NewService(db *sql.DB, auditSvc audit.Logger) *Service {
	return &Service{db: db, repo: NewRepository(), auditSvc: auditSvc, now: time.Now}
}

// WithFileStore enables file uploads and the cleanup of stored files.
// Without a store, uploads fail with ErrStorageUnavailable and everything
// else works.
func (s *Service) WithFileStore(store FileStore) *Service {
	s.files = store
	return s
}

// ListPublished returns published, non-deleted reports, newest year first.
func (s *Service) ListPublished(ctx context.Context) ([]*AnnualReport, error) {
	return s.repo.ListPublished(ctx, s.db)
}

// List returns every non-deleted report for staff, newest year first.
func (s *Service) List(ctx context.Context) ([]*AnnualReport, error) {
	return s.repo.List(ctx, s.db)
}

// GetByID returns ErrNotFound for missing and soft-deleted reports.
func (s *Service) GetByID(ctx context.Context, id int) (*AnnualReport, error) {
	r, err := s.repo.GetByID(ctx, s.db, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return r, err
}

// LookupFile implements files.Lookup for GET /files/*: only the current file
// of a published, non-deleted report is public. Drafts are opened by staff
// through the admin file route.
func (s *Service) LookupFile(ctx context.Context, key string) (*files.FileInfo, error) {
	year, sha, err := s.repo.FindPublishedByFileKey(ctx, s.db, key)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, files.ErrFileNotFound
	}
	if err != nil {
		return nil, err
	}
	return &files.FileInfo{DownloadName: DownloadName(year), SHA256: sha}, nil
}

// Create stores a draft without a file for a free year and logs
// annual_report_created with {year}.
func (s *Service) Create(ctx context.Context, actorID int, rawYear *int) (*AnnualReport, error) {
	year, err := validateYear(rawYear, s.now())
	if err != nil {
		return nil, err
	}
	r, err := database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) (*AnnualReport, error) {
		if err := s.requireFreeYear(ctx, tx, year, 0); err != nil {
			return nil, err
		}
		id, err := s.repo.Create(ctx, tx, actorID, year)
		if err != nil {
			return nil, err
		}
		if err := s.logEvent(ctx, tx, actorID, id, audit.AnnualReportCreated, audit.Metadata{"year": year}); err != nil {
			return nil, err
		}
		return s.repo.GetByID(ctx, tx, id)
	})
	return r, mapYearConflict(err)
}

// UpdateYear changes the year of a report under a row lock. Sending the
// current year changes nothing and logs nothing.
func (s *Service) UpdateYear(ctx context.Context, actorID, id int, rawYear *int) (*AnnualReport, error) {
	year, err := validateYear(rawYear, s.now())
	if err != nil {
		return nil, err
	}
	r, err := database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) (*AnnualReport, error) {
		current, err := s.lock(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if current.Year == year {
			return current, nil
		}
		if err := s.requireFreeYear(ctx, tx, year, id); err != nil {
			return nil, err
		}
		if err := s.repo.SetYear(ctx, tx, id, year); err != nil {
			return nil, err
		}
		if err := s.logEvent(ctx, tx, actorID, id, audit.AnnualReportUpdated, audit.Metadata{
			"changed_fields": []string{"year"},
		}); err != nil {
			return nil, err
		}
		return s.repo.GetByID(ctx, tx, id)
	})
	return r, mapYearConflict(err)
}

// CheckUpload fails fast, before the upload body is read, when the report
// does not exist or files cannot be stored.
func (s *Service) CheckUpload(ctx context.Context, id int) error {
	if s.files == nil {
		return ErrStorageUnavailable
	}
	_, err := s.GetByID(ctx, id)
	return err
}

// SetFile stores a checked PDF under a fresh key and then, in one
// transaction, points the report at it and logs annual_report_file_uploaded
// with {replaced, size_bytes}. Replacing the file of a published report is
// allowed and takes effect at once.
//
// Consistency as for images: the new object is written before the
// transaction and deleted again if it fails; the previous object is deleted
// only after a confirmed commit, and nothing is deleted when the commit
// outcome is unknown.
func (s *Service) SetFile(ctx context.Context, actorID, id int, pdf PDF) (*AnnualReport, error) {
	if s.files == nil {
		return nil, ErrStorageUnavailable
	}
	if _, err := s.GetByID(ctx, id); err != nil {
		return nil, err
	}

	key := files.NewAnnualReportKey(id)
	if err := s.files.PutStream(ctx, key, pdf.Reader(), pdf.Size(), pdfContentType); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			// A failed upload stores nothing; minio-go aborts multipart uploads.
			return nil, ctxErr
		}
		slog.With("service", "annualreports").With("error", err).Error("failed to store annual report file")
		return nil, ErrStorageUnavailable
	}

	var previous *string
	txDone := false
	r, err := database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) (*AnnualReport, error) {
		locked, err := s.lock(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		previous = locked.FileKey

		if err := s.repo.SetFile(ctx, tx, id, key, pdf.Size(), pdf.SHA256()); err != nil {
			return nil, err
		}
		if err := s.logEvent(ctx, tx, actorID, id, audit.AnnualReportFileUploaded, audit.Metadata{
			"replaced":   previous != nil,
			"size_bytes": pdf.Size(),
		}); err != nil {
			return nil, err
		}
		r, err := s.repo.GetByID(ctx, tx, id)
		txDone = err == nil
		return r, err
	})
	if err != nil {
		if txDone {
			slog.With("service", "annualreports").Error("file commit outcome unknown; keeping the uploaded object")
		} else {
			s.deleteObject(ctx, &key, "failed to remove the file of a failed upload")
		}
		return nil, err
	}

	s.deleteObject(ctx, previous, "failed to delete the previous annual report file")
	return r, nil
}

// Publish publishes a draft that has a file.
func (s *Service) Publish(ctx context.Context, actorID, id int) (*AnnualReport, error) {
	return database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) (*AnnualReport, error) {
		r, err := s.lock(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if r.PublishedAt != nil {
			return nil, ErrAlreadyPublished
		}
		if r.FileKey == nil {
			return nil, fieldError("file", msgFileRequired)
		}
		if err := s.repo.Publish(ctx, tx, id); err != nil {
			return nil, err
		}
		if err := s.logEvent(ctx, tx, actorID, id, audit.AnnualReportPublished, nil); err != nil {
			return nil, err
		}
		return s.repo.GetByID(ctx, tx, id)
	})
}

// Unpublish turns a published report back into a draft.
func (s *Service) Unpublish(ctx context.Context, actorID, id int) (*AnnualReport, error) {
	return database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) (*AnnualReport, error) {
		r, err := s.lock(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if r.PublishedAt == nil {
			return nil, ErrNotPublished
		}
		if err := s.repo.Unpublish(ctx, tx, id); err != nil {
			return nil, err
		}
		if err := s.logEvent(ctx, tx, actorID, id, audit.AnnualReportUnpublished, nil); err != nil {
			return nil, err
		}
		return s.repo.GetByID(ctx, tx, id)
	})
}

// Delete soft-deletes a report and, after the commit, deletes its stored
// file. The file URL stops working at once: GET /files/* serves only files
// of non-deleted reports.
func (s *Service) Delete(ctx context.Context, actorID, id int) error {
	var fileKey *string
	txDone := false
	err := database.InTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		r, err := s.lock(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := s.repo.SoftDelete(ctx, tx, id); err != nil {
			return err
		}
		if err := s.logEvent(ctx, tx, actorID, id, audit.AnnualReportDeleted, audit.Metadata{
			"was_published": r.PublishedAt != nil,
		}); err != nil {
			return err
		}
		fileKey = r.FileKey
		txDone = true
		return nil
	})
	if err != nil {
		if txDone {
			slog.With("service", "annualreports").Error("delete commit outcome unknown; keeping the stored file")
		}
		return err
	}
	s.deleteObject(ctx, fileKey, "failed to delete the file of a deleted annual report")
	return nil
}

func (s *Service) lock(ctx context.Context, tx *sql.Tx, id int) (*AnnualReport, error) {
	r, err := s.repo.GetByIDForUpdate(ctx, tx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return r, err
}

func (s *Service) requireFreeYear(ctx context.Context, tx *sql.Tx, year, excludeID int) error {
	taken, err := s.repo.YearTaken(ctx, tx, year, excludeID)
	if err != nil {
		return err
	}
	if taken {
		return fieldError("year", msgYearDuplicate)
	}
	return nil
}

// mapYearConflict turns a concurrent duplicate year, rejected by
// uq_annual_reports_year, into the same validation error as the check.
func mapYearConflict(err error) error {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == pqUniqueViolation && pqErr.Constraint == yearUniqueIndex {
		return fieldError("year", msgYearDuplicate)
	}
	return err
}

// deleteObject best-effort deletes key, logging failures without failing
// the caller.
func (s *Service) deleteObject(ctx context.Context, key *string, logMessage string) {
	if key == nil || s.files == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	if err := s.files.Delete(ctx, *key); err != nil {
		slog.With("service", "annualreports").With("error", err).Warn(logMessage)
	}
}

func (s *Service) logEvent(ctx context.Context, q database.Querier, actorID, reportID int, action audit.Action, metadata audit.Metadata) error {
	_, err := s.auditSvc.LogEvent(ctx, q, audit.AuditLog{
		ActorType:   domain.ActorTypeStaff,
		ActorID:     &actorID,
		SubjectType: audit.SubjectAnnualReport,
		SubjectID:   &reportID,
		Action:      action,
		Entity:      audit.AnnualReport,
		EntityID:    &reportID,
		Metadata:    metadata,
	})
	return err
}
