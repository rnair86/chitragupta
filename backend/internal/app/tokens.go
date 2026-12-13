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

	tok, err := a.store.APITokenByHash(ctx, domain.HashAPIToken(rawToken))
	if errors.Is(err, domain.ErrNotFound) {
		return AuthToken{}, domain.ErrUnauthorized
	}
	if err != nil {
		return AuthToken{}, fmt.Errorf("reading api token: %w", err)
	}

	now := a.now().UTC()
	if tok.RevokedAt != nil {
		return AuthToken{}, domain.ErrUnauthorized
	}
	if tok.ExpiresAt != nil && !tok.ExpiresAt.After(now) {
		return AuthToken{}, domain.ErrUnauthorized
	}
	if domain.HasScope(tok.Scopes, domain.ScopeProfileWrite) && !tok.CreatedAt.Add(a.profileTokenTTL).After(now) {
		return AuthToken{}, domain.ErrUnauthorized
	}

	user, err := a.store.UserByID(ctx, tok.UserID)
	if errors.Is(err, domain.ErrNotFound) {
		return AuthToken{}, domain.ErrUnauthorized
	}
	if err != nil {
		return AuthToken{}, fmt.Errorf("reading api token owner: %w", err)
	}
	if user.Role != domain.RoleUser || user.DisabledAt != nil {
		return AuthToken{}, domain.ErrUnauthorized
	}

	if tok.LastUsedAt == nil || now.Sub(*tok.LastUsedAt) >= domain.LastUsedThrottle {
		if err := a.store.InTx(ctx, func(tx domain.Tx) error {
			return tx.TouchAPITokenLastUsed(ctx, tok.ID, now)
		}); err != nil {
			return AuthToken{}, fmt.Errorf("updating api token last_used_at: %w", err)
		}
		tok.LastUsedAt = &now
	}

	return AuthToken{Token: tok, User: user}, nil
}
