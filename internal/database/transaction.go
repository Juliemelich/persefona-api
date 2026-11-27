package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// InTx runs fn inside a transaction. Commit on nil error, rollback on error
// or panic.
//
// NOTE: if fn returns an error, the WHOLE tx rolls back — including the
// business write. Once audit events are introduced they must be written in
// the same transaction; do not swallow their errors.
func InTx(ctx context.Context, db *sql.DB, fn func(ctx context.Context, tx *sql.Tx) error) (err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}

	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p) // re-throw after cleanup
		}
	}()

	if err := fn(ctx, tx); err != nil {
		if rbErr := tx.Rollback(); rbErr != nil && !errors.Is(rbErr, sql.ErrTxDone) {
			return errors.Join(err, fmt.Errorf("rollback: %w", rbErr))
		}
		return err
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// InTxResult is a generic convenience for the common "run a workflow, return
// a value" shape, so services don't need a captured variable.
func InTxResult[T any](ctx context.Context, db *sql.DB, fn func(ctx context.Context, tx *sql.Tx) (T, error)) (T, error) {
	var out T
	err := InTx(ctx, db, func(ctx context.Context, tx *sql.Tx) error {
		var err error
		out, err = fn(ctx, tx)
		return err
	})
	return out, err
}
