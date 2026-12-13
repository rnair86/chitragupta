package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

const (
	sqliteConstraintPrimaryKey = 1555
	sqliteConstraintUnique     = 2067
)

type rowScanner interface {
	Scan(dest ...any) error
}

func isUniqueConstraint(err error) bool {
	var coded interface{ Code() int }
	if errors.As(err, &coded) {
		code := coded.Code()
		return code == sqliteConstraintUnique || code == sqliteConstraintPrimaryKey
	}
	return false
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func scanUser(s rowScanner) (domain.User, error) {
	var (
		u           domain.User
		role        string
		mustChange  int
		disabledAt  sql.NullInt64
		canEditTmpl int
		createdAtMs int64
	)
	err := s.Scan(
		&u.ID,
		&u.Username,
		&u.PasswordHash,
		&role,
		&mustChange,
		&disabledAt,
		&canEditTmpl,
		&createdAtMs,
	)
	if err != nil {
		return domain.User{}, err
	}
	u.Role = domain.Role(role)
	u.MustChangePassword = mustChange != 0
	if disabledAt.Valid {
		ts := time.UnixMilli(disabledAt.Int64).UTC()
		u.DisabledAt = &ts
	}
	u.CanEditTemplates = canEditTmpl != 0
	u.CreatedAt = time.UnixMilli(createdAtMs).UTC()
	return u, nil
}

const userColumns = `id, username, password_hash, role, must_change_password, disabled_at, can_edit_templates, created_at`

func (r reader) UserByID(ctx context.Context, id string) (domain.User, error) {
	u, err := scanUser(r.q.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.User{}, fmt.Errorf("reading user %s: %w", id, domain.ErrNotFound)
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("reading user %s: %w", id, err)
	}
	return u, nil
}

func (r reader) UserByUsername(ctx context.Context, username string) (domain.User, error) {
	u, err := scanUser(r.q.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE username = ?`, username))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.User{}, fmt.Errorf("reading user %q: %w", username, domain.ErrNotFound)
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("reading user %q: %w", username, err)
	}
	return u, nil
}

func (r reader) HasAdmin(ctx context.Context) (bool, error) {
	var exists int
	if err := r.q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE role = ?)`, string(domain.RoleAdmin)).Scan(&exists); err != nil {
		return false, fmt.Errorf("checking for admin user: %w", err)
	}
	return exists != 0, nil
}

func (r reader) ListUsers(ctx context.Context) ([]domain.User, error) {
	rows, err := r.q.QueryContext(ctx, `SELECT `+userColumns+` FROM users ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("listing users: %w", err)
	}
	defer rows.Close()

	var users []domain.User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning user: %w", err)
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating users: %w", err)
	}
	return users, nil
}

func (w writer) CreateUser(ctx context.Context, u domain.User) error {
	var disabledAt any
	if u.DisabledAt != nil {
		disabledAt = u.DisabledAt.UTC().UnixMilli()
	}
	_, err := w.q.ExecContext(ctx, `
		INSERT INTO users (id, username, password_hash, role, must_change_password, disabled_at, can_edit_templates, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID,
		u.Username,
		u.PasswordHash,
		string(u.Role),
		boolToInt(u.MustChangePassword),
		disabledAt,
		boolToInt(u.CanEditTemplates),
		u.CreatedAt.UTC().UnixMilli(),
	)
	if err != nil {
		if isUniqueConstraint(err) {
			return fmt.Errorf("creating user %q: %w", u.Username, domain.ErrConflict)
		}
		return fmt.Errorf("creating user %q: %w", u.Username, err)
	}
	return nil
}

func (w writer) UpdateUserPassword(ctx context.Context, userID, passwordHash string, mustChangePassword bool) error {
	res, err := w.q.ExecContext(ctx, `
		UPDATE users SET password_hash = ?, must_change_password = ? WHERE id = ?`,
		passwordHash,
		boolToInt(mustChangePassword),
		userID,
	)
	if err != nil {
		return fmt.Errorf("updating password for user %s: %w", userID, err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("checking updated user rows: %w", err)
	}
	if rows == 0 {
		return fmt.Errorf("updating password for user %s: %w", userID, domain.ErrNotFound)
	}
	return nil
}

func (w writer) DeleteUser(ctx context.Context, userID string) error {
	result, err := w.q.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, userID)
	if err != nil {
		return fmt.Errorf("deleting user: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("counting deleted users: %w", err)
	}
	if rows == 0 {
		return fmt.Errorf("deleting user: %w", domain.ErrNotFound)
	}
	return nil
}
