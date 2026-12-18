package db

import (
	"errors"
	"regexp"

	"github.com/jackc/pgx/v5/pgconn"
)

func asPgErr(err error, target **pgconn.PgError) bool { return errors.As(err, target) }

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// ValidUUID reports whether s is a canonical UUID string.
func ValidUUID(s string) bool { return uuidRe.MatchString(s) }
