package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

const (
	sessionTokenBytes = 32
	// dummyPasswordHash matches Argon2id (m=19 MiB, t=2, p=1) so unknown/disabled login attempts
	// pay the same verification work as active accounts and avoid timing enumeration.
	dummyPasswordHash = "$argon2id$v=19$m=19456,t=2,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
)

// LoginResult carries the authenticated user and the newly issued one-time session token.
type LoginResult struct {
	User      domain.User
	SessionID string
	Token     string
	ExpiresAt time.Time
}

// AuthSession carries a verified session and its owner.
type AuthSession struct {
	Session domain.Session
	User    domain.User
	Renewed bool
}

// Login validates credentials, enforces IP-then-username throttling, and creates a new session.
func (a *App) Login(ctx context.Context, clientIP, username, password string) (LoginResult, error) {
	if err := domain.ValidateUsername(username); err != nil {
		return LoginResult{}, &domain.Error{
			Code:    "invalid_input",
			Message: "Some fields are not valid",
			Details: []domain.Detail{{
				Field:   "username",
				Message: "Use 3 to 32 characters from a-z, 0-9, _ . -",
			}},
		}
	}

	if ok, retryAfter := a.loginIPThrottle.Allow(clientIP); !ok {
		return LoginResult{}, rateLimitedError(retryAfter)
	}
	if ok, retryAfter := a.loginUserThrottle.Allow(username); !ok {
		return LoginResult{}, rateLimitedError(retryAfter)
	}

	user, err := a.store.UserByUsername(ctx, username)
	if errors.Is(err, domain.ErrNotFound) {
		_, _ = a.hasher.Verify(ctx, password, dummyPasswordHash)
		return LoginResult{}, fmt.Errorf("invalid credentials: %w", domain.ErrUnauthorized)
	}
	if err != nil {
		return LoginResult{}, fmt.Errorf("looking up user: %w", err)
	}
	if user.DisabledAt != nil {
		_, _ = a.hasher.Verify(ctx, password, dummyPasswordHash)
		return LoginResult{}, fmt.Errorf("account disabled: %w", domain.ErrUnauthorized)
	}

	ok, err := a.hasher.Verify(ctx, password, user.PasswordHash)
	if err != nil {
		return LoginResult{}, fmt.Errorf("verifying password: %w", err)
	}
	if !ok {
		return LoginResult{}, fmt.Errorf("invalid credentials: %w", domain.ErrUnauthorized)
	}

	token, err := generateSessionToken()
	if err != nil {
		return LoginResult{}, fmt.Errorf("generating session token: %w", err)
	}

	now := a.now().UTC()
	expiresAt := now.Add(a.sessionTTL)
	session := domain.Session{
		ID:        domain.NewID(),
		UserID:    user.ID,
		TokenHash: hashSessionToken(token),
		ExpiresAt: expiresAt,
		CreatedAt: now,
	}
	var currentUser domain.User
	if err := a.store.InTx(ctx, func(tx domain.Tx) error {
		// Re-check account state inside the write transaction so a concurrent password recovery
		// or disable cannot be raced by an in-flight login verified against the old hash.
		latest, err := tx.UserByID(ctx, user.ID)
		if errors.Is(err, domain.ErrNotFound) {
			return fmt.Errorf("account removed: %w", domain.ErrUnauthorized)
		}
		if err != nil {
			return fmt.Errorf("re-checking user: %w", err)
		}
		if latest.DisabledAt != nil || latest.PasswordHash != user.PasswordHash {
			return fmt.Errorf("account changed during login: %w", domain.ErrUnauthorized)
		}
		currentUser = latest
		return tx.CreateSession(ctx, session)
	}); err != nil {
		if errors.Is(err, domain.ErrUnauthorized) {
			return LoginResult{}, err
		}
		return LoginResult{}, fmt.Errorf("persisting session: %w", err)
	}

	return LoginResult{
		User:      currentUser,
		SessionID: session.ID,
		Token:     token,
		ExpiresAt: expiresAt,
	}, nil
}

// AuthenticateSession verifies a raw session cookie token, rejects expired or disabled accounts,
// and renews the session when remaining lifetime falls below SESSION_TTL - min(24h, SESSION_TTL/2).
func (a *App) AuthenticateSession(ctx context.Context, rawToken string) (AuthSession, error) {
	if rawToken == "" {
		return AuthSession{}, domain.ErrUnauthorized
	}

	tokenHash := hashSessionToken(rawToken)
	session, err := a.store.SessionByTokenHash(ctx, tokenHash)
	if errors.Is(err, domain.ErrNotFound) {
		return AuthSession{}, domain.ErrUnauthorized
	}
	if err != nil {
		return AuthSession{}, fmt.Errorf("reading session: %w", err)
	}

	now := a.now().UTC()
	if !session.ExpiresAt.After(now) {
		return AuthSession{}, domain.ErrUnauthorized
	}

	user, err := a.store.UserByID(ctx, session.UserID)
	if errors.Is(err, domain.ErrNotFound) {
		return AuthSession{}, domain.ErrUnauthorized
	}
	if err != nil {
		return AuthSession{}, fmt.Errorf("reading session user: %w", err)
	}
	if user.DisabledAt != nil {
		return AuthSession{}, domain.ErrUnauthorized
	}
	// The session and user reads are separate snapshots. A password change or reset deletes the
	// session and updates the user in one commit, so a session that still exists after the user
	// read proves both reads came from the same side of that commit.
	if _, err := a.store.SessionByTokenHash(ctx, tokenHash); errors.Is(err, domain.ErrNotFound) {
		return AuthSession{}, domain.ErrUnauthorized
	} else if err != nil {
		return AuthSession{}, fmt.Errorf("re-checking session: %w", err)
	}

	renewed := false
	renewThreshold := a.sessionTTL - min(24*time.Hour, a.sessionTTL/2)
	if session.ExpiresAt.Sub(now) < renewThreshold {
		newExpiry := now.Add(a.sessionTTL)
		err := a.store.InTx(ctx, func(tx domain.Tx) error {
			// Re-check inside the write transaction so concurrent requests do not each write
			// or overwrite a later expiry with an earlier one.
			latest, err := tx.SessionByTokenHash(ctx, tokenHash)
			if errors.Is(err, domain.ErrNotFound) {
				return domain.ErrUnauthorized
			}
			if err != nil {
				return err
			}
			if !latest.ExpiresAt.After(now) {
				return domain.ErrUnauthorized
			}
			if latest.ExpiresAt.Sub(now) >= renewThreshold || !newExpiry.After(latest.ExpiresAt) {
				session = latest
				return nil
			}
			if err := tx.UpdateSessionExpiry(ctx, latest.ID, newExpiry); err != nil {
				return err
			}
			latest.ExpiresAt = newExpiry
			session = latest
			renewed = true
			return nil
		})
		if errors.Is(err, domain.ErrNotFound) || errors.Is(err, domain.ErrUnauthorized) {
			return AuthSession{}, domain.ErrUnauthorized
		}
		if err != nil {
			return AuthSession{}, fmt.Errorf("renewing session: %w", err)
		}
	}

	return AuthSession{
		Session: session,
		User:    user,
		Renewed: renewed,
	}, nil
}

// checkSessionInTx re-reads the session and its owner inside a write transaction, so a profile
// write cannot commit after the session was revoked or expired, the account was removed or
// disabled, the password gate turned on, or the role changed while the request waited. It
// returns the live user. Errors are checked in the middleware's order: 401 for a missing or
// expired session or a missing or disabled account, then the 403 password gate, then 403 for a
// role other than user.
func (a *App) checkSessionInTx(ctx context.Context, tx domain.Tx, session domain.Session) (domain.User, error) {
	live, err := tx.SessionByTokenHash(ctx, session.TokenHash)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, domain.ErrUnauthorized
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("re-reading session: %w", err)
	}
	if !live.ExpiresAt.After(a.now().UTC()) {
		return domain.User{}, domain.ErrUnauthorized
	}
	user, err := tx.UserByID(ctx, live.UserID)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, domain.ErrUnauthorized
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("re-reading session user: %w", err)
	}
	if user.DisabledAt != nil {
		return domain.User{}, domain.ErrUnauthorized
	}
	if user.MustChangePassword {
		return domain.User{}, mustChangePasswordError()
	}
	if user.Role != domain.RoleUser {
		return domain.User{}, domain.ErrForbidden
	}
	return user, nil
}

func mustChangePasswordError() error {
	return &domain.Error{
		Code:    "forbidden",
		Message: "Change your password to continue",
		Details: []domain.Detail{{
			Field:   "must_change_password",
			Message: "A new password is required",
		}},
	}
}

// Logout revokes a single browser session.
func (a *App) Logout(ctx context.Context, sessionID string) error {
	if err := a.store.InTx(ctx, func(tx domain.Tx) error {
		return tx.DeleteSession(ctx, sessionID)
	}); err != nil {
		return fmt.Errorf("revoking session: %w", err)
	}
	return nil
}

// ChangePassword replaces the signed-in user's password after verifying the current one, clears
// must_change_password and revokes the user's other sessions while keeping the calling one.
// The calling session is re-checked inside the write transaction so a session revoked after it
// authenticated (logout, reset, another change) cannot still change the password.
func (a *App) ChangePassword(ctx context.Context, session domain.Session, currentPassword, newPassword string) error {
	if err := domain.ValidatePassword(newPassword); err != nil {
		return passwordFieldError("new_password", "Use at least 12 characters")
	}
	if newPassword == currentPassword {
		return passwordFieldError("new_password", "Choose a password different from the current one")
	}

	user, err := a.store.UserByID(ctx, session.UserID)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.ErrUnauthorized
	}
	if err != nil {
		return fmt.Errorf("reading user: %w", err)
	}
	if user.DisabledAt != nil {
		return domain.ErrUnauthorized
	}
	// A session revoked since it authenticated must not learn whether a guess matched, so check it
	// before verifying. The write transaction below re-checks it to close the remaining window.
	if _, err := a.store.SessionByTokenHash(ctx, session.TokenHash); errors.Is(err, domain.ErrNotFound) {
		return domain.ErrUnauthorized
	} else if err != nil {
		return fmt.Errorf("re-checking session: %w", err)
	}
	ok, err := a.hasher.Verify(ctx, currentPassword, user.PasswordHash)
	if err != nil {
		return fmt.Errorf("verifying current password: %w", err)
	}
	if !ok {
		return passwordFieldError("current_password", "Current password is not correct")
	}

	hash, err := a.hasher.Hash(ctx, newPassword)
	if err != nil {
		return fmt.Errorf("hashing new password: %w", err)
	}

	err = a.store.InTx(ctx, func(tx domain.Tx) error {
		live, err := tx.SessionByTokenHash(ctx, session.TokenHash)
		if err != nil {
			return err
		}
		if !live.ExpiresAt.After(a.now().UTC()) {
			return domain.ErrUnauthorized
		}
		latest, err := tx.UserByID(ctx, session.UserID)
		if err != nil {
			return err
		}
		if latest.DisabledAt != nil {
			return domain.ErrUnauthorized
		}
		if latest.PasswordHash != user.PasswordHash {
			// A concurrent reset or change won; the verified password is no longer current.
			return passwordFieldError("current_password", "Current password is not correct")
		}
		if err := tx.UpdateUserPassword(ctx, session.UserID, hash, false); err != nil {
			return fmt.Errorf("updating password: %w", err)
		}
		if err := tx.DeleteOtherUserSessions(ctx, session.UserID, live.ID); err != nil {
			return fmt.Errorf("revoking other sessions: %w", err)
		}
		return nil
	})
	if errors.Is(err, domain.ErrNotFound) {
		return domain.ErrUnauthorized
	}
	return err
}

func passwordFieldError(field, message string) error {
	return &domain.Error{
		Code:    "invalid_input",
		Message: "Some fields are not valid",
		Details: []domain.Detail{{Field: field, Message: message}},
	}
}

func generateSessionToken() (string, error) {
	raw := make([]byte, sessionTokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func hashSessionToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func rateLimitedError(retryAfterS int) error {
	return &domain.Error{
		Code:    "rate_limited",
		Message: "Too many sign-in attempts. Try again shortly",
		Details: []domain.Detail{{RetryAfterS: &retryAfterS}},
	}
}
