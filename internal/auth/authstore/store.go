// Package authstore implements PostgreSQL persistence for email authentication.
package authstore

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNotFound = errors.New("authentication record not found or no longer usable")

type Purpose string

const (
	Community Purpose = "community"
	Admin     Purpose = "admin"
)

type Store struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

type Tx struct {
	tx pgx.Tx
}

// WithinTx commits only if run succeeds. When operations touch multiple rows,
// lock email batches, then users, then sessions, each in ascending key order.
func (store *Store) WithinTx(ctx context.Context, run func(*Tx) error) error {
	tx, err := store.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return databaseError("begin auth transaction", err)
	}
	defer tx.Rollback(ctx)

	if err := run(&Tx{tx: tx}); err != nil {
		return err
	}
	return databaseError("commit auth transaction", tx.Commit(ctx))
}

func databaseError(operation string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%s: %w", operation, ErrNotFound)
	}
	var serverError *pgconn.PgError
	if errors.As(err, &serverError) {
		// PostgreSQL details may include identity keys or protected payloads.
		return fmt.Errorf("%s: %w", operation, &pgconn.PgError{
			Code: serverError.Code, Message: "database rejected the operation",
		})
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%s: %w", operation, err)
	}
	return fmt.Errorf("%s: database operation failed", operation)
}
