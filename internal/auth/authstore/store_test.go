package authstore

import (
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestDatabaseErrorRedactsServerDetails(t *testing.T) {
	sensitive := "private@example.invalid"
	err := databaseError("insert identity", &pgconn.PgError{
		Code: "23505", Message: sensitive, Detail: sensitive,
	})
	var serverError *pgconn.PgError
	if !errors.As(err, &serverError) || serverError.Code != "23505" || strings.Contains(err.Error(), sensitive) {
		t.Fatalf("expected a redacted unique-violation error, got %v", err)
	}
	if !errors.Is(databaseError("find identity", pgx.ErrNoRows), ErrNotFound) {
		t.Fatal("missing rows must map to ErrNotFound")
	}
}
