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
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "seed-courses:", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) != 1 {
		return errors.New("takes no arguments")
	}

	seeds, err := loadSeedData()
	if err != nil {
		return err
	}
	dsn, err := config.LoadDatabaseConnectionString()
	if err != nil {
		return err
	}
	staging, err := config.ParseStaging(os.Getenv)
	if err != nil {
		return err
	}
	if staging {
		seeds = stagingDrafts(seeds)
	}
	db, err := database.OpenSeedDB(dsn, staging, os.LookupEnv)
	if err != nil {
		return err
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	inserted, err := runSeed(ctx, db, audit.NewService(db), seeds)
	if err != nil {
		return err
	}
	if inserted == 0 {
		fmt.Println("Sample courses already match the seed; no changes made.")
		return nil
	}
	fmt.Printf("Seeded %d sample course drafts.\n", inserted)
	return nil
}
