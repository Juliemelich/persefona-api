package dbmigrate

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/lib/pq"
)

// Status reads the metadata without opening the migration driver, whose
// constructor can create the metadata table. Dirty state exits nonzero.
func Status(dsn string, out io.Writer, logger *slog.Logger) error {
	r := runner{logger: logger}
	u, err := url.Parse(dsn)
	if err != nil || !isPostgresURL(dsn) {
		return r.fail(newFailure(kindInvalidConnectionString, phaseConfig))
	}
	options := u.Query()
	if options.Has("x-migrations-table") || options.Has("x-migrations-table-quoted") {
		return r.fail(newFailure("unsupported_metadata_table_option", phaseConfig))
	}
	db, err := sql.Open("postgres", migrate.FilterCustomQuery(u).String())
	if err != nil {
		return r.fail(classify(phaseConnect, err, nil))
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := readStatus(ctx, db, out); err != nil {
		return r.fail(classify(phaseMigrate, err, nil))
	}
	return nil
}

func readStatus(ctx context.Context, db *sql.DB, out io.Writer) error {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var schema string
	if err := tx.QueryRowContext(ctx, `SELECT current_schema()`).Scan(&schema); err != nil {
		return err
	}
	var version int
	var dirty bool
	query := `SELECT version, dirty FROM ` + pq.QuoteIdentifier(schema) + `.` + pq.QuoteIdentifier(postgres.DefaultMigrationsTable) + ` LIMIT 1`
	err = tx.QueryRowContext(ctx, query).Scan(&version, &dirty)
	var pgErr *pq.Error
	if errors.Is(err, sql.ErrNoRows) || (errors.As(err, &pgErr) && pgErr.Code == "42P01") {
		_, err := fmt.Fprintln(out, "version=none dirty=false")
		return err
	}
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "version=%06d dirty=%t\n", version, dirty); err != nil {
		return err
	}
	if dirty {
		return migrate.ErrDirty{Version: version}
	}
	return nil
}
