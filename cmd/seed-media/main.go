// Command seed-media inserts three links to other media into the local
// database as drafts, so the administration has something to work with.
//
// TEST DATA, LOCAL ONLY. No medium, title or address in it is real: the
// addresses are on example.com, a domain reserved for examples, and the marker
// in every item keeps the API from publishing it. Never add the name of a real
// medium here; that would claim it has written about Persefona. The command
// refuses any database that is not on this machine, except in a test
// deployment (STAGING=true).
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/config"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/mediaitems"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

var seedItems = []mediaitems.Content{
	{
		Outlet: "Testovací rozhlas",
		Title:  translation.WorkingTextMarker + " Testovací rozhovor",
		Date:   "2026-01-15",
		Kind:   "Rozhovor",
		URL:    "https://example.com/testovaci-rozhovor",
	},
	{
		Outlet: "Testovací deník",
		Title:  translation.WorkingTextMarker + " Testovací článek s delším titulkem, na kterém je vidět zalomení na více řádků v seznamu i na úzkém displeji",
		Date:   "2026-01-10",
		Kind:   "Článek",
		URL:    "https://example.com/testovaci-clanek",
	},
	{
		Outlet: "Testovací televize",
		Title:  translation.WorkingTextMarker + " Testovací reportáž",
		Date:   "2025-11-03",
		Kind:   "Reportáž",
		URL:    "https://example.com/testovaci-reportaz",
	},
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "seed-media:", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) != 1 {
		return errors.New("takes no arguments")
	}
	dsn, err := config.LoadDatabaseConnectionString()
	if err != nil {
		return err
	}
	staging, err := config.ParseStaging(os.Getenv)
	if err != nil {
		return err
	}
	db, err := database.OpenSeedDB(dsn, staging, os.LookupEnv)
	if err != nil {
		return err
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	seeded, err := runSeed(ctx, db, audit.NewService(db))
	if err != nil {
		return err
	}
	if seeded == 0 {
		fmt.Println("Every test media item already exists; no changes made.")
		return nil
	}
	fmt.Printf("Seeded %d test media item drafts with the working text marker.\n", seeded)
	return nil
}

// runSeed is repeatable: it skips an address the table already has, also of a
// deleted item.
func runSeed(ctx context.Context, db *sql.DB, auditSvc audit.Logger) (int, error) {
	return database.InTxResult(ctx, db, func(ctx context.Context, tx *sql.Tx) (int, error) {
		var authorID int
		if err := tx.QueryRowContext(ctx, `SELECT id FROM staff ORDER BY id LIMIT 1`).Scan(&authorID); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return 0, errors.New("make seed-media requires an existing staff account; run make seed-admin first")
			}
			return 0, fmt.Errorf("find the author: %w", err)
		}
		repo := mediaitems.NewRepository()
		seeded := 0
		for _, item := range seedItems {
			var exists bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM media_items WHERE url = $1)`, item.URL).Scan(&exists); err != nil {
				return 0, fmt.Errorf("read media items (run make migrate first): %w", err)
			}
			if exists {
				continue
			}
			id, err := repo.Create(ctx, tx, authorID, item)
			if err != nil {
				return 0, fmt.Errorf("insert %s: %w", item.URL, err)
			}
			if _, err := auditSvc.LogEvent(ctx, tx, audit.AuditLog{
				ActorType:   domain.ActorTypeSystem,
				SubjectType: audit.SubjectMediaItem,
				SubjectID:   &id,
				Action:      audit.MediaItemCreated,
				Entity:      audit.MediaItem,
				EntityID:    &id,
				Metadata:    audit.Metadata{"source": "development_seed"},
			}); err != nil {
				return 0, fmt.Errorf("audit: %w", err)
			}
			seeded++
		}
		return seeded, nil
	})
}
