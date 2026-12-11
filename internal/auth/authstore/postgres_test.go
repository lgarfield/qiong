package authstore

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/lgarfield/qiong/internal/platform/postgres"
)

var testTime = time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)

func TestPostgresEmailAuth(t *testing.T) {
	databaseURL := os.Getenv("QIONG_AUTH_TEST_DATABASE_URL")
	compose := os.Getenv("QIONG_AUTH_TEST_COMPOSE")
	if databaseURL == "" && compose == "" {
		t.Skip("run make check-auth-storage for migration and storage tests")
	}
	repo, err := filepath.Abs("../../..")
	mustSucceed(t, err)
	useLocalCompose := databaseURL == ""
	if useLocalCompose {
		databaseURL, err = postgres.ComposeDatabaseURL(t.Context(), repo, compose, "postgres")
		mustSucceed(t, err)
	}

	base, err := url.Parse(databaseURL)
	if err != nil || (base.Scheme != "postgres" && base.Scheme != "postgresql") {
		t.Fatal("test database URL must use the postgres or postgresql scheme")
	}
	root, err := postgres.Open(t.Context(), databaseURL)
	if err != nil && useLocalCompose {
		t.Fatal("could not connect to local PostgreSQL; run make deps-up and check the published port and credentials")
	}
	mustSucceed(t, err)
	t.Cleanup(root.Close)
	var version string
	mustSucceed(t, root.QueryRow(t.Context(), "SHOW server_version").Scan(&version))
	var major int
	mustSucceed(t, root.QueryRow(t.Context(), "SELECT current_setting('server_version_num')::integer / 10000").Scan(&major))
	if major != 18 {
		t.Fatalf("expected PostgreSQL 18, got %s", version)
	}
	t.Logf("PostgreSQL %s", version)

	goose := os.Getenv("QIONG_GOOSE_BIN")
	if goose == "" {
		goose = "goose"
	}
	migrations := filepath.Join(repo, "db", "migrations")

	t.Run("empty_database", func(t *testing.T) {
		pool, migrate := testDatabase(t, root, *base, goose, migrations)
		migrate("up")
		assertMigrationVersion(t, pool)
		assertAuthIndexes(t, pool)
		checkEmailDelivery(t, pool)
		checkAuthConstraints(t, pool)
		checkEmailRequestQuota(t, pool)
	})

	t.Run("populated_database", func(t *testing.T) {
		pool, migrate := testDatabase(t, root, *base, goose, migrations)
		_, err := pool.Exec(t.Context(), "CREATE TABLE existing_data (label text NOT NULL)")
		mustSucceed(t, err)
		_, err = pool.Exec(t.Context(), "INSERT INTO existing_data VALUES ('synthetic row')")
		mustSucceed(t, err)
		migrate("up")
		challenge := newChallenge(1, Community)
		mustSucceed(t, New(pool).WithinTx(t.Context(), func(tx *Tx) error {
			return tx.IssueEmailChallenge(t.Context(), challenge)
		}))
		migrate("up")
		migrate("down")
		assertMigrationVersion(t, pool)
		var label string
		mustSucceed(t, pool.QueryRow(t.Context(), "SELECT label FROM existing_data").Scan(&label))
		if label != "synthetic row" {
			t.Fatalf("existing row changed: %q", label)
		}
		mustSucceed(t, New(pool).WithinTx(t.Context(), func(tx *Tx) error {
			_, err := tx.FindUsableEmailChallenge(t.Context(), Community, challenge.TokenDigest, testTime)
			return err
		}))
	})
}

func testDatabase(t *testing.T, root *pgxpool.Pool, base url.URL, goose, migrations string) (*pgxpool.Pool, func(string)) {
	t.Helper()
	var suffix [8]byte
	_, err := rand.Read(suffix[:])
	mustSucceed(t, err)
	name := fmt.Sprintf("qiong_t01_%x", suffix)
	identifier := pgx.Identifier{name}.Sanitize()
	_, err = root.Exec(t.Context(), "CREATE DATABASE "+identifier+" TEMPLATE template0")
	mustSucceed(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_, err := root.Exec(ctx, "DROP DATABASE "+identifier)
		if err != nil {
			t.Errorf("remove isolated test database: %v", err)
		}
	})

	params := base.Query()
	params.Del("dbname")
	params.Del("database")
	params.Set("search_path", "public")
	base.Path = "/" + name
	base.RawPath = ""
	base.RawQuery = params.Encode()
	databaseURL := base.String()
	poolParams := base.Query()
	poolParams.Set("pool_max_conns", "4")
	base.RawQuery = poolParams.Encode()
	pool, err := postgres.Open(t.Context(), base.String())
	mustSucceed(t, err)
	t.Cleanup(pool.Close)
	var current string
	mustSucceed(t, pool.QueryRow(t.Context(), "SELECT current_database()").Scan(&current))
	if current != name {
		t.Fatal("test connection did not select the isolated database")
	}
	return pool, func(command string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, goose, "-env=none", "-dir", migrations, "-table", "goose_db_version", command)
		cmd.Env = append(os.Environ(), "GOOSE_DRIVER=postgres", "GOOSE_DBSTRING="+databaseURL)
		output, err := cmd.CombinedOutput()
		if command == "down" && err != nil &&
			strings.Contains(string(output), "Email auth data must be retained") &&
			strings.Contains(string(output), "SQLSTATE P0001") {
			return
		}
		if err != nil || command == "down" {
			t.Fatalf("goose %s: %v\n%s", command, err, strings.ReplaceAll(string(output), databaseURL, "[test database URL]"))
		}
	}
}

func assertMigrationVersion(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	var applied int
	mustSucceed(t, pool.QueryRow(t.Context(), `
		SELECT count(*) FROM goose_db_version WHERE version_id = 1 AND is_applied`).Scan(&applied))
	if applied != 1 {
		t.Fatalf("expected version 1 to be applied once, got %d", applied)
	}
}

func assertAuthIndexes(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	names := []string{
		"auth_identities_user_idx", "auth_login_challenges_batch_idx", "auth_login_challenges_expiry_idx",
		"auth_sessions_user_idx", "auth_sessions_expiry_idx", "auth_email_outbox_available_idx",
		"auth_email_outbox_lease_idx", "auth_email_outbox_expiry_idx",
	}
	var indexes int
	mustSucceed(t, pool.QueryRow(t.Context(), `
		SELECT count(*) FROM pg_indexes
		WHERE schemaname = current_schema() AND indexname = ANY($1::text[])`, names).Scan(&indexes))
	if indexes != len(names) {
		t.Fatalf("expected %d auth lookup indexes, got %d", len(names), indexes)
	}
}

func checkAuthConstraints(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := t.Context()
	store := New(pool)
	userID := testID(20)
	first := newChallenge(1, Community)
	mustSucceed(t, store.WithinTx(ctx, func(tx *Tx) error {
		if err := tx.CreateUser(ctx, userID, testTime); err != nil {
			return err
		}
		if err := tx.CreateEmailIdentity(ctx, testIdentity(userID, first)); err != nil {
			return err
		}
		return tx.IssueEmailChallenge(ctx, first)
	}))

	t.Run("verified_email_is_unique_across_channels", func(t *testing.T) {
		_, err := pool.Exec(t.Context(), `
			INSERT INTO auth_identities (id, user_id, channel, subject, verified_email_key, created_at)
			VALUES ($1, $2, 'social', 'synthetic-subject', $3, $4)`,
			testID(21), userID, first.Key.EmailKey, testTime)
		assertSQLState(t, err, "23505")
	})
	t.Run("challenge_digest_is_unique", func(t *testing.T) {
		duplicate := newChallenge(2, Admin)
		duplicate.TokenDigest = first.TokenDigest
		err := store.WithinTx(t.Context(), func(tx *Tx) error {
			return tx.IssueEmailChallenge(t.Context(), duplicate)
		})
		assertSQLState(t, err, "23505")
	})
	t.Run("outbox_failure_rolls_back_challenge_and_batch", func(t *testing.T) {
		input := newChallenge(3, Community)
		input.Key.EmailKey = "synthetic-other-key"
		input.PayloadCiphertext = nil
		err := store.WithinTx(t.Context(), func(tx *Tx) error {
			return tx.IssueEmailChallenge(t.Context(), input)
		})
		assertSQLState(t, err, "23514")
		var rows int
		mustSucceed(t, pool.QueryRow(t.Context(), `
			SELECT count(*) FROM auth_email_batches WHERE email_key = $1`, input.Key.EmailKey).Scan(&rows))
		if rows != 0 {
			t.Fatalf("batch for a failed issuance was committed")
		}
	})
	t.Run("challenge_and_session_references_are_enforced", func(t *testing.T) {
		_, err := pool.Exec(t.Context(), `
			INSERT INTO auth_email_outbox (id, challenge_id, payload_ciphertext, available_at, expires_at)
			VALUES ($1, $2, $3, $4, $5)`, testID(30), testID(31), []byte{1}, testTime, testTime.Add(time.Minute))
		assertSQLState(t, err, "23503")
		_, err = pool.Exec(t.Context(), `
			INSERT INTO auth_sessions (id, user_id, purpose, token_digest, created_at, idle_expires_at, absolute_expires_at)
			VALUES ($1, $2, 'community', $3, $4, $5, $5)`,
			testID(30), testID(31), make([]byte, 32), testTime, testTime.Add(time.Hour))
		assertSQLState(t, err, "23503")
	})
	t.Run("challenge_data_survives_outbox_payload_cleanup", func(t *testing.T) {
		_, err := pool.Exec(t.Context(), `
			UPDATE auth_email_outbox SET status = 'sent', payload_ciphertext = NULL WHERE id = $1`, first.OutboxID)
		mustSucceed(t, err)
		mustSucceed(t, store.WithinTx(t.Context(), func(tx *Tx) error {
			challenge, err := tx.FindUsableEmailChallenge(t.Context(), Community, first.TokenDigest, testTime)
			if err == nil && len(challenge.DeliveryCiphertext) == 0 {
				return errors.New("delivery data was lost after the outbox payload was cleared")
			}
			return err
		}))
	})

	checkConcurrentConfirmation(t, pool)
	checkSessionIsolation(t, pool)
}

func newChallenge(id byte, purpose Purpose) NewEmailChallenge {
	return NewEmailChallenge{
		ID: testID(id), Key: EmailBatchKey{"synthetic-email-key", purpose}, TokenDigest: [32]byte{id},
		DeliveryCiphertext: []byte{1, 2}, CreatedAt: testTime, ExpiresAt: testTime.Add(time.Minute),
		OutboxID: testID(id + 60), PayloadCiphertext: []byte{3, 4},
	}
}

func testIdentity(userID pgtype.UUID, challenge NewEmailChallenge) NewEmailIdentity {
	return NewEmailIdentity{
		ID: testID(challenge.ID.Bytes[0] + 100), UserID: userID, EmailKey: challenge.Key.EmailKey,
		DeliveryCiphertext: challenge.DeliveryCiphertext, CreatedAt: testTime,
	}
}

func testID(id byte) pgtype.UUID {
	return pgtype.UUID{Bytes: [16]byte{id}, Valid: true}
}

func mustSucceed(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func assertSQLState(t *testing.T, err error, code string) {
	t.Helper()
	var serverError *pgconn.PgError
	if !errors.As(err, &serverError) || serverError.Code != code {
		t.Fatalf("expected PostgreSQL SQLSTATE %s, got %v", code, err)
	}
}
