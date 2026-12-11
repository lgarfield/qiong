package authstore

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

type EmailBatchKey struct {
	EmailKey string // Lookup key supplied by the auth service.
	Purpose  Purpose
}

type EmailChallenge struct {
	ID                 pgtype.UUID
	Key                EmailBatchKey
	IssuedBatch        int64
	DeliveryCiphertext []byte
	ReturnTo           *string
	ExpiresAt          time.Time
}

type NewEmailChallenge struct {
	ID                 pgtype.UUID
	Key                EmailBatchKey
	TokenDigest        [32]byte
	DeliveryCiphertext []byte
	ReturnTo           *string
	CreatedAt          time.Time
	ExpiresAt          time.Time
	OutboxID           pgtype.UUID
	PayloadCiphertext  []byte
}

func (tx *Tx) LockEmailBatch(ctx context.Context, key EmailBatchKey) (int64, error) {
	var batch int64
	err := tx.tx.QueryRow(ctx, `
		SELECT current_batch FROM auth_email_batches
		WHERE email_key = $1 AND purpose = $2
		FOR UPDATE`, key.EmailKey, key.Purpose).Scan(&batch)
	return batch, databaseError("lock email batch", err)
}

// IssueEmailChallenge records the challenge and its delivery event in the same transaction.
func (tx *Tx) IssueEmailChallenge(ctx context.Context, input NewEmailChallenge) error {
	_, err := tx.tx.Exec(ctx, `
		INSERT INTO auth_email_batches (email_key, purpose)
		VALUES ($1, $2)
		ON CONFLICT (email_key, purpose) DO NOTHING`, input.Key.EmailKey, input.Key.Purpose)
	if err != nil {
		return databaseError("initialize email batch", err)
	}

	batch, err := tx.LockEmailBatch(ctx, input.Key)
	if err != nil {
		return err
	}
	_, err = tx.tx.Exec(ctx, `
		INSERT INTO auth_login_challenges (
			id, email_key, purpose, issued_batch, token_digest, delivery_ciphertext,
			return_to, created_at, expires_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		input.ID, input.Key.EmailKey, input.Key.Purpose, batch, input.TokenDigest[:],
		input.DeliveryCiphertext, input.ReturnTo, input.CreatedAt, input.ExpiresAt)
	if err != nil {
		return databaseError("insert email challenge", err)
	}
	_, err = tx.tx.Exec(ctx, `
		INSERT INTO auth_email_outbox (id, challenge_id, payload_ciphertext, available_at, expires_at)
		VALUES ($1, $2, $3, $4, $5)`,
		input.OutboxID, input.ID, input.PayloadCiphertext, input.CreatedAt, input.ExpiresAt)
	return databaseError("insert email delivery event", err)
}

// FindUsableEmailChallenge supports preview and rechecking after the batch row is locked.
func (tx *Tx) FindUsableEmailChallenge(ctx context.Context, purpose Purpose, digest [32]byte, at time.Time) (EmailChallenge, error) {
	challenge := EmailChallenge{Key: EmailBatchKey{Purpose: purpose}}
	err := tx.tx.QueryRow(ctx, `
		SELECT c.id, c.email_key, c.issued_batch, c.delivery_ciphertext, c.return_to, c.expires_at
		FROM auth_login_challenges c
		JOIN auth_email_batches b USING (email_key, purpose)
		WHERE c.token_digest = $1 AND c.purpose = $2 AND c.issued_batch = b.current_batch
			AND c.consumed_at IS NULL AND c.created_at <= $3 AND c.expires_at > $3`,
		digest[:], purpose, at).Scan(
		&challenge.ID, &challenge.Key.EmailKey, &challenge.IssuedBatch,
		&challenge.DeliveryCiphertext, &challenge.ReturnTo, &challenge.ExpiresAt,
	)
	return challenge, databaseError("find usable email challenge", err)
}

// ConsumeEmailChallenge also invalidates the rest of the batch. Confirmation callers
// lock the batch before any user or session locks and commit all changes together.
func (tx *Tx) ConsumeEmailChallenge(ctx context.Context, key EmailBatchKey, challengeID pgtype.UUID, at time.Time) error {
	batch, err := tx.LockEmailBatch(ctx, key)
	if err != nil {
		return err
	}
	update, err := tx.tx.Exec(ctx, `
		UPDATE auth_login_challenges SET consumed_at = $1
		WHERE id = $2 AND email_key = $3 AND purpose = $4 AND issued_batch = $5
			AND consumed_at IS NULL AND created_at <= $1 AND expires_at > $1`,
		at, challengeID, key.EmailKey, key.Purpose, batch)
	if err != nil {
		return databaseError("consume email challenge", err)
	}
	if update.RowsAffected() == 0 {
		return ErrNotFound
	}
	return tx.AdvanceEmailBatch(ctx, key)
}

// AdvanceEmailBatch invalidates previously issued links for the locked key.
func (tx *Tx) AdvanceEmailBatch(ctx context.Context, key EmailBatchKey) error {
	update, err := tx.tx.Exec(ctx, `
		UPDATE auth_email_batches SET current_batch = current_batch + 1
		WHERE email_key = $1 AND purpose = $2`, key.EmailKey, key.Purpose)
	if err != nil {
		return databaseError("advance email batch", err)
	}
	if update.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
