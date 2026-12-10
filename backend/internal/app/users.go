package app

import (
	"context"
	"fmt"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// BootstrapAdmin creates the single system admin account when none exists.
// credentials is called only when no admin exists; if an admin already exists,
// credentials is not invoked and ("", false, nil) is returned.
func (a *App) BootstrapAdmin(ctx context.Context, credentials func() (username, password string)) (string, bool, error) {
	hasAdmin, err := a.store.HasAdmin(ctx)
	if err != nil {
		return "", false, fmt.Errorf("checking admin existence: %w", err)
	}
	if hasAdmin {
		return "", false, nil
	}

	username, password := credentials()
	if username == "" || password == "" {
		return "", false, fmt.Errorf("admin bootstrap username and password are required when no admin exists: %w", domain.ErrInvalidInput)
	}
	if err := domain.ValidateUsername(username); err != nil {
		return "", false, fmt.Errorf("validating bootstrap admin username: %w", err)
	}
	if err := domain.ValidatePassword(password); err != nil {
		return "", false, fmt.Errorf("validating bootstrap admin password: %w", err)
	}

	hash, err := a.hasher.Hash(ctx, password)
	if err != nil {
		return "", false, fmt.Errorf("hashing bootstrap admin password: %w", err)
	}

	var created bool
	err = a.store.InTx(ctx, func(tx domain.Tx) error {
		exists, err := tx.HasAdmin(ctx)
		if err != nil {
			return fmt.Errorf("re-checking admin existence: %w", err)
		}
		if exists {
			return nil
		}
		user := domain.User{
			ID:                 domain.NewID(),
			Username:           username,
			PasswordHash:       hash,
			Role:               domain.RoleAdmin,
			MustChangePassword: false,
			CanEditTemplates:   false,
			CreatedAt:          a.now().UTC(),
		}
		if err := tx.CreateUser(ctx, user); err != nil {
			return fmt.Errorf("persisting bootstrap admin: %w", err)
		}
		created = true
		return nil
	})
	if err != nil {
		return "", false, err
	}
	if !created {
		return "", false, nil
	}
	return username, true, nil
}

// RecoverAdminPassword replaces the system admin's password hash, clears must_change_password,
// and revokes any existing sessions for that account.
func (a *App) RecoverAdminPassword(ctx context.Context, username, newPassword string) error {
	if err := domain.ValidateUsername(username); err != nil {
		return fmt.Errorf("validating username: %w", err)
	}
	if err := domain.ValidatePassword(newPassword); err != nil {
		return fmt.Errorf("validating password: %w", err)
	}

	user, err := a.store.UserByUsername(ctx, username)
	if err != nil {
		return fmt.Errorf("looking up user: %w", err)
	}
	if user.Role != domain.RoleAdmin {
		return fmt.Errorf("account %q is not the system admin: %w", username, domain.ErrForbidden)
	}

	hash, err := a.hasher.Hash(ctx, newPassword)
	if err != nil {
		return fmt.Errorf("hashing replacement password: %w", err)
	}

	return a.store.InTx(ctx, func(tx domain.Tx) error {
		current, err := tx.UserByUsername(ctx, username)
		if err != nil {
			return fmt.Errorf("re-checking user: %w", err)
		}
		if current.Role != domain.RoleAdmin {
			return fmt.Errorf("account %q is not the system admin: %w", username, domain.ErrForbidden)
		}
		if err := tx.UpdateUserPassword(ctx, current.ID, hash, false); err != nil {
			return fmt.Errorf("updating admin password: %w", err)
		}
		if err := tx.DeleteUserSessions(ctx, current.ID); err != nil {
			return fmt.Errorf("revoking admin sessions: %w", err)
		}
		return nil
	})
}
