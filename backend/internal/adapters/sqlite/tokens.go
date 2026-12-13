package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func (r reader) APITokenByHash(ctx context.Context, tokenHash string) (domain.APIToken, error) {
	row := r.q.QueryRowContext(ctx, `
		SELECT id, user_id, name, token_hash, scopes_json, expires_at, last_used_at, revoked_at, created_at
		FROM api_tokens
		WHERE token_hash = ?`, tokenHash,
	)
	tok, err := scanAPIToken(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.APIToken{}, fmt.Errorf("reading api token: %w", domain.ErrNotFound)
	}
	if err != nil {
		return domain.APIToken{}, fmt.Errorf("reading api token: %w", err)
	}
	return tok, nil
}

func (r reader) ListAPITokens(ctx context.Context, userID string) ([]domain.APIToken, error) {
	rows, err := r.q.QueryContext(ctx, `
		SELECT id, user_id, name, token_hash, scopes_json, expires_at, last_used_at, revoked_at, created_at
		FROM api_tokens
		WHERE user_id = ? AND revoked_at IS NULL
		ORDER BY created_at DESC, id DESC`, userID,
	)
	if err != nil {
		return nil, fmt.Errorf("listing api tokens: %w", err)
	}
	defer rows.Close()

	out := []domain.APIToken{}
	for rows.Next() {
		tok, err := scanAPIToken(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning api token: %w", err)
		}
		out = append(out, tok)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating api tokens: %w", err)
	}
	return out, nil
}

func (w writer) CreateAPIToken(ctx context.Context, token domain.APIToken) error {
	scopesJSON, err := json.Marshal(token.Scopes)
	if err != nil {
		return fmt.Errorf("encoding api token scopes: %w", err)
	}
	_, err = w.q.ExecContext(ctx, `
		INSERT INTO api_tokens (id, user_id, name, token_hash, scopes_json, expires_at, last_used_at, revoked_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		token.ID,
		token.UserID,
		token.Name,
		token.TokenHash,
		string(scopesJSON),
		nullableUnixMilli(token.ExpiresAt),
		nullableUnixMilli(token.LastUsedAt),
		nullableUnixMilli(token.RevokedAt),
		token.CreatedAt.UTC().UnixMilli(),
	)
	if err != nil {
		if isUniqueConstraint(err) {
			return fmt.Errorf("creating api token: %w", domain.ErrConflict)
		}
		return fmt.Errorf("creating api token: %w", err)
	}
	return nil
}

func (w writer) RevokeAPIToken(ctx context.Context, userID, tokenID string, revokedAt time.Time) error {
	res, err := w.q.ExecContext(ctx, `
		UPDATE api_tokens
		SET revoked_at = ?
		WHERE id = ? AND user_id = ? AND revoked_at IS NULL`,
		revokedAt.UTC().UnixMilli(),
		tokenID,
		userID,
	)
	if err != nil {
		return fmt.Errorf("revoking api token %s: %w", tokenID, err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("checking revoked api token rows: %w", err)
	}
	if rows == 0 {
		return fmt.Errorf("revoking api token %s: %w", tokenID, domain.ErrNotFound)
	}
	return nil
}

func (w writer) TouchAPITokenLastUsed(ctx context.Context, tokenID string, usedAt time.Time) error {
	usedAtMs := usedAt.UTC().UnixMilli()
	cutoffMs := usedAtMs - domain.LastUsedThrottle.Milliseconds()
	if _, err := w.q.ExecContext(ctx, `
		UPDATE api_tokens
		SET last_used_at = ?
		WHERE id = ? AND revoked_at IS NULL AND (last_used_at IS NULL OR last_used_at <= ?)`,
		usedAtMs,
		tokenID,
		cutoffMs,
	); err != nil {
		return fmt.Errorf("updating api token %s last_used_at: %w", tokenID, err)
	}
	return nil
}

func (w writer) DeleteUserAPITokens(ctx context.Context, userID string) error {
	if _, err := w.q.ExecContext(ctx, `DELETE FROM api_tokens WHERE user_id = ?`, userID); err != nil {
		return fmt.Errorf("deleting api tokens for user %s: %w", userID, err)
	}
	return nil
}

type tokenScanner interface {
	Scan(dest ...any) error
}

func scanAPIToken(sc tokenScanner) (domain.APIToken, error) {
	var (
		tok          domain.APIToken
		scopesJSON   string
		expiresAtMs  sql.NullInt64
		lastUsedAtMs sql.NullInt64
		revokedAtMs  sql.NullInt64
		createdAtMs  int64
	)
	if err := sc.Scan(
		&tok.ID,
		&tok.UserID,
		&tok.Name,
		&tok.TokenHash,
		&scopesJSON,
		&expiresAtMs,
		&lastUsedAtMs,
		&revokedAtMs,
		&createdAtMs,
	); err != nil {
		return domain.APIToken{}, err
	}
	if err := json.Unmarshal([]byte(scopesJSON), &tok.Scopes); err != nil {
		return domain.APIToken{}, fmt.Errorf("decoding scopes_json: %w", err)
	}
	if expiresAtMs.Valid {
		t := time.UnixMilli(expiresAtMs.Int64).UTC()
		tok.ExpiresAt = &t
	}
	if lastUsedAtMs.Valid {
		t := time.UnixMilli(lastUsedAtMs.Int64).UTC()
		tok.LastUsedAt = &t
	}
	if revokedAtMs.Valid {
		t := time.UnixMilli(revokedAtMs.Int64).UTC()
		tok.RevokedAt = &t
	}
	tok.CreatedAt = time.UnixMilli(createdAtMs).UTC()
	return tok, nil
}

func nullableUnixMilli(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC().UnixMilli()
}
