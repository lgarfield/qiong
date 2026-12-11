package authstore

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	EmailDeliveryMaxAttempts = 4
	emailDeliveryLease       = time.Minute
)

type EmailLease struct {
	ID       pgtype.UUID
	Token    pgtype.UUID
	Attempts int
}

type PendingEmail struct {
	PayloadCiphertext []byte
	TokenDigest       []byte
	ExpiresAt         time.Time
	LeaseUntil        time.Time
}

// ClaimEmailDelivery leases one ready community message without blocking other workers.
func (store *Store) ClaimEmailDelivery(ctx context.Context, at time.Time) (EmailLease, error) {
	var lease EmailLease
	err := store.pool.QueryRow(ctx, `
		WITH ready AS (
			SELECT o.id
			FROM auth_email_outbox o JOIN auth_login_challenges c ON c.id = o.challenge_id
			WHERE c.purpose = 'community' AND o.status = 'pending' AND o.available_at <= $1
				AND o.expires_at > $1 AND (o.leased_until IS NULL OR o.leased_until <= $1)
				AND o.attempts < $3
			ORDER BY o.available_at, o.id LIMIT 1 FOR UPDATE OF o SKIP LOCKED
		)
		UPDATE auth_email_outbox o
		SET attempts = o.attempts + 1, lease_token = gen_random_uuid(), leased_until = $2
		FROM ready WHERE o.id = ready.id
		RETURNING o.id, o.lease_token, o.attempts`,
		at, at.Add(emailDeliveryLease), EmailDeliveryMaxAttempts,
	).Scan(&lease.ID, &lease.Token, &lease.Attempts)
	return lease, databaseError("claim email delivery", err)
}

// PrepareEmailDelivery rechecks the lease and the current login batch before sending.
func (store *Store) PrepareEmailDelivery(ctx context.Context, lease EmailLease, at time.Time) (PendingEmail, error) {
	var pending PendingEmail
	err := store.pool.QueryRow(ctx, `
		SELECT o.payload_ciphertext, c.token_digest, LEAST(o.expires_at, c.expires_at), o.leased_until
		FROM auth_email_outbox o
		JOIN auth_login_challenges c ON c.id = o.challenge_id
		JOIN auth_email_batches b ON b.email_key = c.email_key AND b.purpose = c.purpose
		WHERE o.id = $1 AND o.lease_token = $2 AND o.status = 'pending'
			AND o.leased_until > $3 AND o.expires_at > $3 AND c.expires_at > $3
			AND c.purpose = 'community' AND c.consumed_at IS NULL AND c.issued_batch = b.current_batch`,
		lease.ID, lease.Token, at,
	).Scan(&pending.PayloadCiphertext, &pending.TokenDigest, &pending.ExpiresAt, &pending.LeaseUntil)
	return pending, databaseError("prepare email delivery", err)
}

func (store *Store) FinishEmailDelivery(ctx context.Context, lease EmailLease, sent bool, at time.Time) error {
	status := "expired"
	if sent {
		status = "sent"
	}
	update, err := store.pool.Exec(ctx, `
		UPDATE auth_email_outbox SET status = $3, payload_ciphertext = NULL, lease_token = NULL, leased_until = NULL
		WHERE id = $1 AND lease_token = $2 AND status = 'pending' AND leased_until > $4`, lease.ID, lease.Token, status, at)
	return deliveryUpdate("finish email delivery", update, err)
}

func (store *Store) RescheduleEmailDelivery(ctx context.Context, lease EmailLease, at, availableAt time.Time) error {
	update, err := store.pool.Exec(ctx, `
		UPDATE auth_email_outbox SET available_at = $3, lease_token = NULL, leased_until = NULL
		WHERE id = $1 AND lease_token = $2 AND status = 'pending' AND expires_at > $3 AND leased_until > $4`,
		lease.ID, lease.Token, availableAt, at)
	return deliveryUpdate("reschedule email delivery", update, err)
}

func (store *Store) CleanEmailDeliveries(ctx context.Context, at time.Time) error {
	_, err := store.pool.Exec(ctx, `
		WITH closed AS (
			SELECT o.id
			FROM auth_email_outbox o
			JOIN auth_login_challenges c ON c.id = o.challenge_id
			JOIN auth_email_batches b ON b.email_key = c.email_key AND b.purpose = c.purpose
			WHERE c.purpose = 'community' AND o.status = 'pending' AND (o.leased_until IS NULL OR o.leased_until <= $1)
				AND (o.expires_at <= $1 OR c.expires_at <= $1 OR c.consumed_at IS NOT NULL
					OR c.issued_batch <> b.current_batch OR o.attempts >= $2)
			ORDER BY o.expires_at, o.id LIMIT 32 FOR UPDATE OF o SKIP LOCKED
		)
		UPDATE auth_email_outbox o SET status = 'expired', payload_ciphertext = NULL, lease_token = NULL, leased_until = NULL
		FROM closed WHERE o.id = closed.id`, at, EmailDeliveryMaxAttempts)
	return databaseError("clean closed email deliveries", err)
}

func deliveryUpdate(operation string, result pgconn.CommandTag, err error) error {
	if err != nil {
		return databaseError(operation, err)
	}
	if result.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
