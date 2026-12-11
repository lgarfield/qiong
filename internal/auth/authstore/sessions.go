package authstore

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

type Session struct {
	ID                pgtype.UUID
	UserID            pgtype.UUID
	Purpose           Purpose
	CreatedAt         time.Time
	IdleExpiresAt     time.Time
	AbsoluteExpiresAt time.Time
}

func (tx *Tx) CreateSession(ctx context.Context, session Session, digest [32]byte) error {
	status, err := tx.LockUser(ctx, session.UserID)
	if err != nil {
		return err
	}
	if status != "active" {
		return ErrNotFound
	}
	_, err = tx.tx.Exec(ctx, `
		INSERT INTO auth_sessions (
			id, user_id, purpose, token_digest, created_at, idle_expires_at, absolute_expires_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		session.ID, session.UserID, session.Purpose, digest[:],
		session.CreatedAt, session.IdleExpiresAt, session.AbsoluteExpiresAt)
	return databaseError("insert auth session", err)
}

func (store *Store) FindActiveSession(ctx context.Context, purpose Purpose, digest [32]byte, at time.Time) (Session, error) {
	session := Session{Purpose: purpose}
	err := store.pool.QueryRow(ctx, `
		SELECT s.id, s.user_id, s.created_at, s.idle_expires_at, s.absolute_expires_at
		FROM auth_sessions s JOIN users u ON u.id = s.user_id
		WHERE s.purpose = $1 AND s.token_digest = $2 AND s.revoked_at IS NULL AND u.status = 'active'
			AND s.created_at <= $3 AND s.idle_expires_at > $3 AND s.absolute_expires_at > $3`,
		purpose, digest[:], at).Scan(
		&session.ID, &session.UserID, &session.CreatedAt, &session.IdleExpiresAt, &session.AbsoluteExpiresAt,
	)
	return session, databaseError("find active auth session", err)
}

func (tx *Tx) RevokeSession(ctx context.Context, session Session, at time.Time) error {
	_, err := tx.tx.Exec(ctx, `
		UPDATE auth_sessions SET revoked_at = $1
		WHERE id = $2 AND user_id = $3 AND purpose = $4 AND revoked_at IS NULL`,
		at, session.ID, session.UserID, session.Purpose)
	return databaseError("revoke auth session", err)
}

// RevokeUserSessions locks the user before the sessions. The account workflow
// commits the account status change and revocations in the same transaction.
func (tx *Tx) RevokeUserSessions(ctx context.Context, userID pgtype.UUID, at time.Time) error {
	if _, err := tx.LockUser(ctx, userID); err != nil {
		return err
	}
	_, err := tx.tx.Exec(ctx, `
		WITH locked AS (
			SELECT id FROM auth_sessions
			WHERE user_id = $2 AND revoked_at IS NULL
			ORDER BY id FOR UPDATE
		)
		UPDATE auth_sessions SET revoked_at = $1
		FROM locked WHERE auth_sessions.id = locked.id`, at, userID)
	return databaseError("revoke user sessions", err)
}
