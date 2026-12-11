package authstore

import (
	"bytes"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

func checkEmailDelivery(t *testing.T, pool *pgxpool.Pool) {
	store := New(pool)
	t.Run("delivery_lease_retry_and_completion", func(t *testing.T) {
		ctx := t.Context()
		issue := newChallenge(80, Community)
		issue.Key.EmailKey = "synthetic-delivery"
		issue.ExpiresAt = testTime.Add(15 * time.Minute)
		mustSucceed(t, store.WithinTx(ctx, func(tx *Tx) error {
			return tx.IssueEmailChallenge(ctx, issue)
		}))

		type result struct {
			lease EmailLease
			err   error
		}
		var workers sync.WaitGroup
		results := make(chan result, 2)
		for range 2 {
			workers.Go(func() {
				lease, err := store.ClaimEmailDelivery(ctx, testTime)
				results <- result{lease, err}
			})
		}
		workers.Wait()
		close(results)
		var first EmailLease
		claimed := 0
		for result := range results {
			if result.err != nil {
				assertMissing(t, result.err)
				continue
			}
			claimed++
			first = result.lease
		}
		if claimed != 1 || first.ID != issue.OutboxID || first.Attempts != 1 {
			t.Fatalf("expected just one lease of the new delivery, got %d", claimed)
		}
		pending, err := store.PrepareEmailDelivery(ctx, first, testTime)
		mustSucceed(t, err)
		if !bytes.Equal(pending.PayloadCiphertext, issue.PayloadCiphertext) ||
			!bytes.Equal(pending.TokenDigest, issue.TokenDigest[:]) || !pending.LeaseUntil.Equal(testTime.Add(time.Minute)) {
			t.Fatal("incorrect protected payload or lease expiration")
		}

		retryAt := testTime.Add(15 * time.Second)
		mustSucceed(t, store.RescheduleEmailDelivery(ctx, first, testTime, retryAt))
		_, err = store.ClaimEmailDelivery(ctx, retryAt.Add(-time.Second))
		assertMissing(t, err)
		second, err := store.ClaimEmailDelivery(ctx, retryAt)
		mustSucceed(t, err)
		if second.Token == first.Token || second.Attempts != 2 {
			t.Fatal("rescheduled delivery was not claimed with a new lease")
		}
		reclaimedAt := retryAt.Add(time.Minute)
		third, err := store.ClaimEmailDelivery(ctx, reclaimedAt)
		mustSucceed(t, err)
		if third.Token == second.Token || third.Attempts != 3 {
			t.Fatal("worker did not reclaim the expired lease")
		}
		assertMissing(t, store.FinishEmailDelivery(ctx, second, true, reclaimedAt))
		mustSucceed(t, store.FinishEmailDelivery(ctx, third, true, reclaimedAt))
		assertDeliveryState(t, pool, issue.OutboxID, "sent", true)
		_, err = store.ClaimEmailDelivery(ctx, reclaimedAt)
		assertMissing(t, err)
	})

	t.Run("recheck_invalidated_batch_and_clear_expired_payloads", func(t *testing.T) {
		ctx := t.Context()
		at := testTime.Add(time.Hour)
		first := newChallenge(82, Community)
		first.Key.EmailKey = "synthetic-invalidated-delivery"
		first.CreatedAt = at
		first.ExpiresAt = at.Add(time.Minute)
		other := newChallenge(83, Community)
		other.Key = first.Key
		other.CreatedAt = at.Add(time.Second)
		other.ExpiresAt = first.ExpiresAt
		admin := newChallenge(84, Admin)
		admin.CreatedAt = at
		admin.ExpiresAt = at.Add(time.Minute)
		for _, challenge := range []NewEmailChallenge{first, other, admin} {
			mustSucceed(t, store.WithinTx(ctx, func(tx *Tx) error {
				return tx.IssueEmailChallenge(ctx, challenge)
			}))
		}
		lease, err := store.ClaimEmailDelivery(ctx, at)
		mustSucceed(t, err)
		if lease.ID != first.OutboxID {
			t.Fatal("worker claimed a non-community or future delivery")
		}
		confirmAt := at.Add(2 * time.Second)
		mustSucceed(t, store.WithinTx(ctx, func(tx *Tx) error {
			return tx.ConsumeEmailChallenge(ctx, other.Key, other.ID, confirmAt)
		}))
		_, err = store.PrepareEmailDelivery(ctx, lease, confirmAt)
		assertMissing(t, err)
		mustSucceed(t, store.FinishEmailDelivery(ctx, lease, false, confirmAt))
		mustSucceed(t, store.CleanEmailDeliveries(ctx, confirmAt))
		assertDeliveryState(t, pool, first.OutboxID, "expired", true)
		assertDeliveryState(t, pool, other.OutboxID, "expired", true)
		expired := newChallenge(85, Community)
		mustSucceed(t, store.WithinTx(ctx, func(tx *Tx) error {
			return tx.IssueEmailChallenge(ctx, expired)
		}))
		mustSucceed(t, store.CleanEmailDeliveries(ctx, at.Add(time.Minute)))
		assertDeliveryState(t, pool, expired.OutboxID, "expired", true)
		assertDeliveryState(t, pool, admin.OutboxID, "pending", false)
	})
}

func assertDeliveryState(t *testing.T, pool *pgxpool.Pool, id pgtype.UUID, want string, clear bool) {
	t.Helper()
	var status string
	var payloadCleared, noLease bool
	err := pool.QueryRow(t.Context(), `
		SELECT status, payload_ciphertext IS NULL, lease_token IS NULL AND leased_until IS NULL
		FROM auth_email_outbox WHERE id = $1`, id).Scan(&status, &payloadCleared, &noLease)
	mustSucceed(t, err)
	if status != want || payloadCleared != clear || !noLease {
		t.Fatalf("unexpected state %s, cleared=%t, no lease=%t", status, payloadCleared, noLease)
	}
}
