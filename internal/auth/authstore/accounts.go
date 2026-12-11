package authstore

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

func (tx *Tx) CreateUser(ctx context.Context, id pgtype.UUID, createdAt time.Time) error {
	_, err := tx.tx.Exec(ctx, `INSERT INTO users (id, created_at) VALUES ($1, $2)`, id, createdAt)
	return databaseError("insert user", err)
}

func (tx *Tx) LockUser(ctx context.Context, id pgtype.UUID) (string, error) {
	var status string
	err := tx.tx.QueryRow(ctx, `SELECT status FROM users WHERE id = $1 FOR UPDATE`, id).Scan(&status)
	return status, databaseError("lock user", err)
}

type NewEmailIdentity struct {
	ID                 pgtype.UUID
	UserID             pgtype.UUID
	EmailKey           string
	DeliveryCiphertext []byte
	CreatedAt          time.Time
}

func (tx *Tx) CreateEmailIdentity(ctx context.Context, input NewEmailIdentity) error {
	_, err := tx.tx.Exec(ctx, `
		INSERT INTO auth_identities (id, user_id, channel, subject, verified_email_key, delivery_ciphertext, created_at)
		VALUES ($1, $2, 'email', $3, $3, $4, $5)`,
		input.ID, input.UserID, input.EmailKey, input.DeliveryCiphertext, input.CreatedAt)
	return databaseError("insert email identity", err)
}

func (tx *Tx) FindEmailUser(ctx context.Context, emailKey string) (pgtype.UUID, error) {
	var userID pgtype.UUID
	err := tx.tx.QueryRow(ctx, `
		SELECT user_id FROM auth_identities
		WHERE channel = 'email' AND verified_email_key = $1`, emailKey).Scan(&userID)
	return userID, databaseError("find email identity", err)
}
