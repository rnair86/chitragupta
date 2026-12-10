package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func (r reader) SessionByTokenHash(ctx context.Context, tokenHash string) (domain.Session, error) {
	var (
		s           domain.Session
		expiresAtMs int64
		createdAtMs int64
	)
	err := r.q.QueryRowContext(ctx, `
		SELECT id, user_id, token_hash, expires_at, created_at
		FROM sessions
		WHERE token_hash = ?`, tokenHash,
	).Scan(&s.ID, &s.UserID, &s.TokenHash, &expiresAtMs, &createdAtMs)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Session{}, fmt.Errorf("reading session: %w", domain.ErrNotFound)
	}
	if err != nil {
		return domain.Session{}, fmt.Errorf("reading session: %w", err)
	}
	s.ExpiresAt = time.UnixMilli(expiresAtMs).UTC()
	s.CreatedAt = time.UnixMilli(createdAtMs).UTC()
	return s, nil
}

func (w writer) CreateSession(ctx context.Context, s domain.Session) error {
	_, err := w.q.ExecContext(ctx, `
		INSERT INTO sessions (id, user_id, token_hash, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?)`,
		s.ID,
		s.UserID,
		s.TokenHash,
		s.ExpiresAt.UTC().UnixMilli(),
		s.CreatedAt.UTC().UnixMilli(),
	)
	if err != nil {
		if isUniqueConstraint(err) {
			return fmt.Errorf("creating session: %w", domain.ErrConflict)
		}
		return fmt.Errorf("creating session: %w", err)
	}
	return nil
}

func (w writer) UpdateSessionExpiry(ctx context.Context, sessionID string, expiresAt time.Time) error {
	res, err := w.q.ExecContext(ctx, `
		UPDATE sessions SET expires_at = ? WHERE id = ?`,
		expiresAt.UTC().UnixMilli(),
		sessionID,
	)
	if err != nil {
		return fmt.Errorf("updating session %s expiry: %w", sessionID, err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("checking updated session rows: %w", err)
	}
	if rows == 0 {
		return fmt.Errorf("updating session %s expiry: %w", sessionID, domain.ErrNotFound)
	}
	return nil
}

func (w writer) DeleteSession(ctx context.Context, sessionID string) error {
	if _, err := w.q.ExecContext(ctx, `DELETE FROM sessions WHERE id = ?`, sessionID); err != nil {
		return fmt.Errorf("deleting session %s: %w", sessionID, err)
	}
	return nil
}

func (w writer) DeleteUserSessions(ctx context.Context, userID string) error {
	if _, err := w.q.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID); err != nil {
		return fmt.Errorf("deleting sessions for user %s: %w", userID, err)
	}
	return nil
}

func (w writer) DeleteOtherUserSessions(ctx context.Context, userID, keepSessionID string) error {
	if _, err := w.q.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND id <> ?`, userID, keepSessionID); err != nil {
		return fmt.Errorf("deleting other sessions for user %s: %w", userID, err)
	}
	return nil
}

func (w writer) DeleteExpiredSessions(ctx context.Context, now time.Time, limit int) (int64, error) {
	res, err := w.q.ExecContext(ctx, `
		DELETE FROM sessions
		WHERE id IN (SELECT id FROM sessions WHERE expires_at <= ? LIMIT ?)`,
		now.UTC().UnixMilli(),
		limit,
	)
	if err != nil {
		return 0, fmt.Errorf("deleting expired sessions: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("counting deleted expired sessions: %w", err)
	}
	return n, nil
}
