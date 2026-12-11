package authstore

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

func checkConcurrentConfirmation(t *testing.T, pool *pgxpool.Pool) {
	t.Run("one_confirmation_and_atomic_rollback", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		store := New(pool)
		first := newChallenge(4, Community)
		second := newChallenge(5, Community)
		first.Key.EmailKey = "synthetic-concurrent-key"
		second.Key = first.Key
		for _, challenge := range []NewEmailChallenge{first, second} {
			mustSucceed(t, store.WithinTx(ctx, func(tx *Tx) error {
				return tx.IssueEmailChallenge(ctx, challenge)
			}))
		}

		userID := testID(22)
		session := newSession(23, userID, Community)
		sessionDigest := [32]byte{23}
		failure := errors.New("synthetic failure before commit")
		err := store.WithinTx(ctx, func(tx *Tx) error {
			if err := confirmNewEmailForTest(ctx, tx, first, userID, session, sessionDigest); err != nil {
				return err
			}
			return failure
		})
		if !errors.Is(err, failure) {
			t.Fatalf("expected simulated rollback, got %v", err)
		}
		var exists bool
		mustSucceed(t, pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM users WHERE id = $1)", userID).Scan(&exists))
		if exists {
			t.Fatal("user survived the rollback")
		}
		_, err = store.FindActiveSession(ctx, Community, sessionDigest, testTime)
		assertMissing(t, err)

		secondPID := make(chan int32, 1)
		loser := make(chan error, 1)
		mustSucceed(t, store.WithinTx(ctx, func(tx *Tx) error {
			if err := confirmNewEmailForTest(ctx, tx, first, userID, session, sessionDigest); err != nil {
				return err
			}
			var winnerPID int32
			if err := tx.tx.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&winnerPID); err != nil {
				return err
			}
			go func() {
				loser <- store.WithinTx(ctx, func(other *Tx) error {
					var pid int32
					if err := other.tx.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pid); err != nil {
						return err
					}
					secondPID <- pid
					batch, err := other.LockEmailBatch(ctx, second.Key)
					if err != nil {
						return err
					}
					if batch != 1 {
						return fmt.Errorf("waiting transaction saw batch %d, want 1", batch)
					}
					_, err = other.FindUsableEmailChallenge(ctx, Community, second.TokenDigest, testTime)
					return err
				})
			}()
			select {
			case pid := <-secondPID:
				return waitForDatabaseLock(ctx, pool, winnerPID, pid)
			case err := <-loser:
				return fmt.Errorf("second transaction finished before taking a lock: %v", err)
			case <-ctx.Done():
				return ctx.Err()
			}
		}))
		select {
		case err := <-loser:
			assertMissing(t, err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}

		_, err = store.FindActiveSession(ctx, Community, sessionDigest, testTime)
		mustSucceed(t, err)
		mustSucceed(t, store.WithinTx(ctx, func(tx *Tx) error {
			id, err := tx.FindEmailUser(ctx, first.Key.EmailKey)
			if err == nil && id != userID {
				return errors.New("committed email identity points to the wrong user")
			}
			return err
		}))
		third := newChallenge(6, Community)
		third.Key = first.Key
		mustSucceed(t, store.WithinTx(ctx, func(tx *Tx) error {
			if err := tx.IssueEmailChallenge(ctx, third); err != nil {
				return err
			}
			challenge, err := tx.FindUsableEmailChallenge(ctx, Community, third.TokenDigest, testTime)
			if err == nil && challenge.IssuedBatch != 1 {
				return fmt.Errorf("new challenge issued in batch %d, want 1", challenge.IssuedBatch)
			}
			return err
		}))
	})
}

func confirmNewEmailForTest(ctx context.Context, tx *Tx, input NewEmailChallenge, userID pgtype.UUID, session Session, digest [32]byte) error {
	if _, err := tx.LockEmailBatch(ctx, input.Key); err != nil {
		return err
	}
	challenge, err := tx.FindUsableEmailChallenge(ctx, input.Key.Purpose, input.TokenDigest, testTime)
	if err != nil {
		return err
	}
	if err := tx.CreateUser(ctx, userID, testTime); err != nil {
		return err
	}
	if err := tx.CreateEmailIdentity(ctx, testIdentity(userID, input)); err != nil {
		return err
	}
	if err := tx.ConsumeEmailChallenge(ctx, challenge.Key, challenge.ID, testTime); err != nil {
		return err
	}
	return tx.CreateSession(ctx, session, digest)
}

func waitForDatabaseLock(ctx context.Context, pool *pgxpool.Pool, winner, waiter int32) error {
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		var blocked bool
		err := pool.QueryRow(ctx, "SELECT $1::integer = ANY(pg_blocking_pids($2::integer))", winner, waiter).Scan(&blocked)
		if err != nil || blocked {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func checkSessionIsolation(t *testing.T, pool *pgxpool.Pool) {
	t.Run("session_purpose_expiry_and_revocation_scope", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		store := New(pool)
		userID := testID(25)
		device := newSession(26, userID, Community)
		otherDevice := newSession(27, userID, Community)
		adminDevice := newSession(28, userID, Admin)
		mustSucceed(t, store.WithinTx(ctx, func(tx *Tx) error {
			if err := tx.CreateUser(ctx, userID, testTime); err != nil {
				return err
			}
			for _, session := range []Session{device, otherDevice, adminDevice} {
				if err := tx.CreateSession(ctx, session, [32]byte{session.ID.Bytes[0]}); err != nil {
					return err
				}
			}
			return nil
		}))

		_, err := store.FindActiveSession(ctx, Community, [32]byte{28}, testTime)
		assertMissing(t, err)
		_, err = store.FindActiveSession(ctx, Community, [32]byte{27}, otherDevice.IdleExpiresAt)
		assertMissing(t, err)
		duplicate := newSession(29, userID, Admin)
		err = store.WithinTx(ctx, func(tx *Tx) error { return tx.CreateSession(ctx, duplicate, [32]byte{27}) })
		assertSQLState(t, err, "23505")

		mustSucceed(t, store.WithinTx(ctx, func(tx *Tx) error {
			if err := tx.RevokeSession(ctx, device, testTime); err != nil {
				return err
			}
			_, err := store.FindActiveSession(ctx, Community, [32]byte{26}, testTime)
			return err
		}))
		_, err = store.FindActiveSession(ctx, Community, [32]byte{26}, testTime)
		assertMissing(t, err)
		_, err = store.FindActiveSession(ctx, Community, [32]byte{27}, testTime)
		mustSucceed(t, err)
		_, err = store.FindActiveSession(ctx, Admin, [32]byte{28}, testTime)
		mustSucceed(t, err)

		mustSucceed(t, store.WithinTx(ctx, func(tx *Tx) error { return tx.RevokeUserSessions(ctx, userID, testTime) }))
		_, err = store.FindActiveSession(ctx, Community, [32]byte{27}, testTime)
		assertMissing(t, err)
		_, err = store.FindActiveSession(ctx, Admin, [32]byte{28}, testTime)
		assertMissing(t, err)
	})
}

func newSession(id byte, userID pgtype.UUID, purpose Purpose) Session {
	return Session{
		ID: testID(id), UserID: userID, Purpose: purpose, CreatedAt: testTime,
		IdleExpiresAt: testTime.Add(time.Hour), AbsoluteExpiresAt: testTime.Add(2 * time.Hour),
	}
}

func assertMissing(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected an unusable record, got %v", err)
	}
}
