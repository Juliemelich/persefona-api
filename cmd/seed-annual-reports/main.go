package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/config"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/storage"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "seed-annual-reports:", err)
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
	cfg, err := storage.ConfigFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	if err := requireSeedStorage(cfg, staging); err != nil {
		return err
	}
	store, err := storage.NewS3Store(*cfg)
	if err != nil {
		return err
	}
	db, err := database.OpenSeedDB(dsn, staging, os.LookupEnv)
	if err != nil {
		return err
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	inserted, err := runSeed(ctx, db, audit.NewService(db), store, seedYears)
	if err != nil {
		return err
	}
	if inserted == 0 {
		fmt.Println("Every seed year already has an annual report; no changes made.")
		return nil
	}
	fmt.Printf("Seeded %d test annual report drafts with generated PDFs.\n", inserted)
	return nil
}
