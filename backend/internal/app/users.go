package app

import (
	"context"
	"crypto/rand"
	"errors"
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

// SetPassword replaces an account's password hash from the operator CLI and revokes every session
// the account holds. The system admin's reset is final; a member's reset is temporary and forces a
// password change at next sign-in.
func (a *App) SetPassword(ctx context.Context, username, newPassword string) error {
	if err := domain.ValidateUsername(username); err != nil {
		return fmt.Errorf("validating username: %w", err)
	}
	if err := domain.ValidatePassword(newPassword); err != nil {
		return fmt.Errorf("validating password: %w", err)
	}

	_, err := a.store.UserByUsername(ctx, username)
	if err != nil {
		return fmt.Errorf("looking up user: %w", err)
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
		if err := tx.UpdateUserPassword(ctx, current.ID, hash, current.Role == domain.RoleUser); err != nil {
			return fmt.Errorf("updating password: %w", err)
		}
		if err := tx.DeleteUserSessions(ctx, current.ID); err != nil {
			return fmt.Errorf("revoking sessions: %w", err)
		}
		return nil
	})
}

// DeleteUser atomically removes a user and their owned data.
func (a *App) DeleteUser(ctx context.Context, userID string) error {
	return a.store.InTx(ctx, func(tx domain.Tx) error {
		return deleteUser(ctx, tx, userID)
	})
}

func deleteUser(ctx context.Context, tx domain.Tx, userID string) error {
	// Children go first: keys before their tokens, documents before the templates they point at.
	if err := tx.DeleteUserIdempotencyKeys(ctx, userID); err != nil {
		return fmt.Errorf("deleting user idempotency keys: %w", err)
	}
	if err := tx.DeleteUserArtifacts(ctx, userID); err != nil {
		return fmt.Errorf("deleting user artifacts: %w", err)
	}
	if err := tx.DeleteUserDocuments(ctx, userID); err != nil {
		return fmt.Errorf("deleting user documents: %w", err)
	}
	if err := tx.DeleteUserTemplates(ctx, userID); err != nil {
		return fmt.Errorf("deleting user templates: %w", err)
	}
	// Checkpoints reference revisions without a cascade, so they go first.
	if err := tx.DeleteUserProfileCheckpoints(ctx, userID); err != nil {
		return fmt.Errorf("deleting user profile checkpoints: %w", err)
	}
	if err := tx.DeleteUserProfileRevisions(ctx, userID); err != nil {
		return fmt.Errorf("deleting user profile revisions: %w", err)
	}
	if err := tx.DeleteUserProfileEntries(ctx, userID); err != nil {
		return fmt.Errorf("deleting user profile entries: %w", err)
	}
	if err := tx.DeleteUserProfileSections(ctx, userID); err != nil {
		return fmt.Errorf("deleting user profile sections: %w", err)
	}
	if err := tx.DeleteUserProfileBasics(ctx, userID); err != nil {
		return fmt.Errorf("deleting user profile basics: %w", err)
	}
	if err := tx.DeleteUserAPITokens(ctx, userID); err != nil {
		return fmt.Errorf("deleting user api tokens: %w", err)
	}
	if err := tx.DeleteUserSessions(ctx, userID); err != nil {
		return fmt.Errorf("deleting user sessions: %w", err)
	}
	if err := tx.DeleteUser(ctx, userID); err != nil {
		return fmt.Errorf("deleting user: %w", err)
	}
	return nil
}

// ListUsers returns every account ordered by creation time.
func (a *App) ListUsers(ctx context.Context) ([]domain.User, error) {
	users, err := a.store.ListUsers(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing users: %w", err)
	}
	return users, nil
}

// CreateSeedMember atomically checks that no member exists and creates the demo account.
func (a *App) CreateSeedMember(ctx context.Context, password string, force bool) (domain.User, error) {
	if err := domain.ValidatePassword(password); err != nil {
		return domain.User{}, err
	}
	hash, err := a.hasher.Hash(ctx, password)
	if err != nil {
		return domain.User{}, fmt.Errorf("hashing seed password: %w", err)
	}
	user := domain.User{ID: domain.NewID(), Username: "demo", PasswordHash: hash, Role: domain.RoleUser, CreatedAt: a.now().UTC()}
	err = a.store.InTx(ctx, func(tx domain.Tx) error {
		users, err := tx.ListUsers(ctx)
		if err != nil {
			return err
		}
		for _, existing := range users {
			if !force && existing.Role != domain.RoleAdmin {
				return fmt.Errorf("seed requires no existing members: %w", domain.ErrConflict)
			}
			if force && existing.Username == "demo" {
				if existing.Role != domain.RoleUser {
					return fmt.Errorf("demo is not a member: %w", domain.ErrConflict)
				}
				if err := deleteUser(ctx, tx, existing.ID); err != nil {
					return fmt.Errorf("deleting demo: %w", err)
				}
			}
		}
		if err := tx.CreateUser(ctx, user); err != nil {
			return err
		}
		for _, section := range domain.NewDefaultSectionsForUser(user.ID) {
			if err := tx.CreateProfileSection(ctx, section); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return domain.User{}, fmt.Errorf("creating seed member: %w", err)
	}
	return user, nil
}

// CreateMember creates a role-user account with a caller-supplied temporary password.
// The member must change it at first sign-in.
func (a *App) CreateMember(ctx context.Context, username, password string) (domain.User, error) {
	if err := domain.ValidatePassword(password); err != nil {
		return domain.User{}, fmt.Errorf("validating password: %w", err)
	}
	return a.createMember(ctx, username, password, false)
}

// CreateMemberWithTemporaryPassword creates a role-user account and returns the server-generated
// temporary password, which is never stored in clear text and cannot be fetched again.
func (a *App) CreateMemberWithTemporaryPassword(ctx context.Context, username string, canEditTemplates bool) (domain.User, string, error) {
	if err := domain.ValidateUsername(username); err != nil {
		return domain.User{}, "", usernameInvalidError()
	}
	// Reject an existing username before spending a password draw and an Argon2id hash on it.
	// The insert below still decides races between two concurrent creates.
	if _, err := a.store.UserByUsername(ctx, username); err == nil {
		return domain.User{}, "", usernameTakenError()
	} else if !errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, "", fmt.Errorf("checking username: %w", err)
	}
	password, err := generateTemporaryPassword()
	if err != nil {
		return domain.User{}, "", fmt.Errorf("generating temporary password: %w", err)
	}
	user, err := a.createMember(ctx, username, password, canEditTemplates)
	if err != nil {
		return domain.User{}, "", err
	}
	return user, password, nil
}

func (a *App) createMember(ctx context.Context, username, password string, canEditTemplates bool) (domain.User, error) {
	if err := domain.ValidateUsername(username); err != nil {
		return domain.User{}, fmt.Errorf("validating username: %w", err)
	}
	hash, err := a.hasher.Hash(ctx, password)
	if err != nil {
		return domain.User{}, fmt.Errorf("hashing temporary password: %w", err)
	}
	user := domain.User{
		ID:                 domain.NewID(),
		Username:           username,
		PasswordHash:       hash,
		Role:               domain.RoleUser,
		MustChangePassword: true,
		CanEditTemplates:   canEditTemplates,
		CreatedAt:          a.now().UTC(),
	}
	err = a.store.InTx(ctx, func(tx domain.Tx) error {
		if err := tx.CreateUser(ctx, user); err != nil {
			return err
		}
		for _, sec := range domain.NewDefaultSectionsForUser(user.ID) {
			if err := tx.CreateProfileSection(ctx, sec); err != nil {
				return fmt.Errorf("seeding default section %q: %w", sec.Slug, err)
			}
		}
		return nil
	})
	if errors.Is(err, domain.ErrConflict) {
		return domain.User{}, usernameTakenError()
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("creating member: %w", err)
	}
	return user, nil
}

const (
	temporaryPasswordLength   = 16
	temporaryPasswordAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
)

// generateTemporaryPassword draws letters and digits uniformly by rejecting bytes that would bias
// the modulo, so the result can be read aloud and typed.
func generateTemporaryPassword() (string, error) {
	const limit = 256 - 256%len(temporaryPasswordAlphabet)
	out := make([]byte, 0, temporaryPasswordLength)
	buf := make([]byte, temporaryPasswordLength*2)
	for len(out) < temporaryPasswordLength {
		if _, err := rand.Read(buf); err != nil {
			return "", err
		}
		for _, b := range buf {
			if int(b) >= limit {
				continue
			}
			out = append(out, temporaryPasswordAlphabet[int(b)%len(temporaryPasswordAlphabet)])
			if len(out) == temporaryPasswordLength {
				break
			}
		}
	}
	return string(out), nil
}

func usernameTakenError() error {
	return &domain.Error{
		Code:    "conflict",
		Message: "That username is already taken",
		Details: []domain.Detail{{Field: "username", Message: "Choose a different username"}},
	}
}

func usernameInvalidError() error {
	return &domain.Error{
		Code:    "invalid_input",
		Message: "Some fields are not valid",
		Details: []domain.Detail{{Field: "username", Message: "Use 3 to 32 characters from a-z, 0-9, _ . -"}},
	}
}
