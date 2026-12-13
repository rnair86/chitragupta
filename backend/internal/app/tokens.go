package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// AuthToken is the verified caller identity returned by AuthenticateAPIToken.
type AuthToken struct {
	Token domain.APIToken
	User  domain.User
}

// CreateTokenInput holds caller-supplied parameters for minting an API token.
type CreateTokenInput struct {
	Name      string
	Scopes    []string
	ExpiresIn *time.Duration
}

// CreateAPIToken mints a scoped API token for the given member account and returns
// its persisted metadata together with the one-time plaintext value.
func (a *App) CreateAPIToken(ctx context.Context, userID string, in CreateTokenInput) (domain.APIToken, string, error) {
	user, err := a.store.UserByID(ctx, userID)
	if err != nil {
		return domain.APIToken{}, "", fmt.Errorf("looking up token owner: %w", err)
	}
	return a.createAPITokenForUser(ctx, user, in)
}

// CreateAPITokenByUsername is the operator CLI entry point for minting a scoped API token.
func (a *App) CreateAPITokenByUsername(ctx context.Context, username string, in CreateTokenInput) (domain.APIToken, string, error) {
	if err := domain.ValidateUsername(username); err != nil {
		return domain.APIToken{}, "", fmt.Errorf("validating username: %w", err)
	}
	user, err := a.store.UserByUsername(ctx, username)
	if err != nil {
		return domain.APIToken{}, "", fmt.Errorf("looking up user %q: %w", username, err)
	}
	return a.createAPITokenForUser(ctx, user, in)
}

func (a *App) createAPITokenForUser(ctx context.Context, user domain.User, in CreateTokenInput) (domain.APIToken, string, error) {
	if err := checkTokenOwner(user); err != nil {
		return domain.APIToken{}, "", err
	}

	name, err := domain.ValidateTokenName(in.Name)
	if err != nil {
		return domain.APIToken{}, "", err
	}
	scopes, err := domain.NormalizeScopes(in.Scopes)
	if err != nil {
		return domain.APIToken{}, "", err
	}

	now := a.now().UTC()
	expiresAt, err := domain.ResolveTokenExpiry(now, scopes, in.ExpiresIn, a.profileTokenTTL)
	if err != nil {
		return domain.APIToken{}, "", err
	}

	plaintext, hash, err := domain.GenerateAPIToken()
	if err != nil {
		return domain.APIToken{}, "", err
	}

	tok := domain.APIToken{
		ID:        domain.NewID(),
		UserID:    user.ID,
		Name:      name,
		TokenHash: hash,
		Scopes:    scopes,
		ExpiresAt: expiresAt,
		CreatedAt: now,
	}

	err = a.store.InTx(ctx, func(tx domain.Tx) error {
		current, err := tx.UserByID(ctx, user.ID)
		if err != nil {
			return fmt.Errorf("re-checking token owner: %w", err)
		}
		if err := checkTokenOwner(current); err != nil {
			return err
		}
		return tx.CreateAPIToken(ctx, tok)
	})
	if err != nil {
		return domain.APIToken{}, "", fmt.Errorf("creating api token: %w", err)
	}
	return tok, plaintext, nil
}

func checkTokenOwner(user domain.User) error {
	if user.Role != domain.RoleUser {
		return fmt.Errorf("admin accounts cannot hold API tokens: %w", domain.ErrForbidden)
	}
	if user.DisabledAt != nil {
		return fmt.Errorf("disabled accounts cannot hold API tokens: %w", domain.ErrForbidden)
	}
	return nil
}

// ListAPITokens returns the active (non-revoked) API token metadata owned by userID.
func (a *App) ListAPITokens(ctx context.Context, userID string) ([]domain.APIToken, error) {
	tokens, err := a.store.ListAPITokens(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("listing api tokens: %w", err)
	}
	return tokens, nil
}

// RevokeAPIToken revokes an active token owned by userID.
func (a *App) RevokeAPIToken(ctx context.Context, userID, tokenID string) error {
	now := a.now().UTC()
	return a.store.InTx(ctx, func(tx domain.Tx) error {
		return tx.RevokeAPIToken(ctx, userID, tokenID, now)
	})
}

// AuthenticateAPIToken verifies a raw cgt_ Bearer credential against its stored SHA-256 digest,
// rejects revoked, expired, admin-owned or disabled-owner tokens (including profile:write tokens
// past the current PROFILE_TOKEN_TTL), and updates last_used_at at most once per minute.
func (a *App) AuthenticateAPIToken(ctx context.Context, rawToken string) (AuthToken, error) {
	if !strings.HasPrefix(rawToken, domain.APITokenPrefix) {
		return AuthToken{}, domain.ErrUnauthorized
	}

	tokenHash := domain.HashAPIToken(rawToken)
	now := a.now().UTC()
	tok, user, err := a.verifyAPIToken(ctx, a.store, tokenHash, now)
	if err != nil {
		return AuthToken{}, err
	}

	if tok.LastUsedAt == nil || now.Sub(*tok.LastUsedAt) >= domain.LastUsedThrottle {
		// Re-verify inside the write transaction so a concurrent revocation or owner disable
		// serialized by BEGIN IMMEDIATE cannot be raced by an in-flight authentication.
		if err := a.store.InTx(ctx, func(tx domain.Tx) error {
			currentTok, currentUser, err := a.verifyAPIToken(ctx, tx, tokenHash, now)
			if err != nil {
				return err
			}
			if err := tx.TouchAPITokenLastUsed(ctx, currentTok.ID, now); err != nil {
				return err
			}
			currentTok.LastUsedAt = &now
			tok = currentTok
			user = currentUser
			return nil
		}); err != nil {
			if errors.Is(err, domain.ErrUnauthorized) {
				return AuthToken{}, err
			}
			return AuthToken{}, fmt.Errorf("updating api token last_used_at: %w", err)
		}
		return AuthToken{Token: tok, User: user}, nil
	}

	// Re-read the token after reading the user (mirrors AuthenticateSession) so a revocation
	// committed between the two separate snapshot reads is observed.
	latest, err := a.store.APITokenByHash(ctx, tokenHash)
	if errors.Is(err, domain.ErrNotFound) || (err == nil && latest.RevokedAt != nil) {
		return AuthToken{}, domain.ErrUnauthorized
	}
	if err != nil {
		return AuthToken{}, fmt.Errorf("re-checking api token: %w", err)
	}

	return AuthToken{Token: tok, User: user}, nil
}

func (a *App) verifyAPIToken(ctx context.Context, r domain.Reader, tokenHash string, now time.Time) (domain.APIToken, domain.User, error) {
	tok, err := r.APITokenByHash(ctx, tokenHash)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.APIToken{}, domain.User{}, domain.ErrUnauthorized
	}
	if err != nil {
		return domain.APIToken{}, domain.User{}, fmt.Errorf("reading api token: %w", err)
	}
	if tok.RevokedAt != nil {
		return domain.APIToken{}, domain.User{}, domain.ErrUnauthorized
	}
	if tok.ExpiresAt != nil && !tok.ExpiresAt.After(now) {
		return domain.APIToken{}, domain.User{}, domain.ErrUnauthorized
	}
	if domain.HasScope(tok.Scopes, domain.ScopeProfileWrite) && !tok.CreatedAt.Add(a.profileTokenTTL).After(now) {
		return domain.APIToken{}, domain.User{}, domain.ErrUnauthorized
	}

	user, err := r.UserByID(ctx, tok.UserID)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.APIToken{}, domain.User{}, domain.ErrUnauthorized
	}
	if err != nil {
		return domain.APIToken{}, domain.User{}, fmt.Errorf("reading api token owner: %w", err)
	}
	if user.Role != domain.RoleUser || user.DisabledAt != nil {
		return domain.APIToken{}, domain.User{}, domain.ErrUnauthorized
	}
	return tok, user, nil
}
