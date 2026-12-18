package db

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// DBTX is satisfied by both *pgxpool.Pool and pgx.Tx, so query helpers can run
// inside or outside a transaction.
type DBTX interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// IsUniqueViolation reports whether err is a unique-constraint violation.
func IsUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return asPgErr(err, &pgErr) && pgErr.Code == "23505"
}

// IsInvalidText reports a malformed value such as a bad uuid in a path.
func IsInvalidText(err error) bool {
	var pgErr *pgconn.PgError
	return asPgErr(err, &pgErr) && pgErr.Code == "22P02"
}
