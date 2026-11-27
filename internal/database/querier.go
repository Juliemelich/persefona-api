package database

import (
	"context"
	"database/sql"
)

// Querier is the subset of database/sql methods shared by *sql.DB and *sql.Tx.
// Repos take a Querier so each method is written once and works both
// inside and outside a transaction.
type Querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Compile-time checks that both implementations satisfy the interface.
var (
	_ Querier = (*sql.DB)(nil)
	_ Querier = (*sql.Tx)(nil)
)
