package app

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

const (
	signingKeySetting = "signing_key"
	signingKeyBytes   = 32
)

// linkClaims is the signed payload of a download link (render_document.v1 section 4.1). The
// field order is the contract's.
type linkClaims struct {
	User     string `json:"u"`
	Document string `json:"d"`
	Version  int    `json:"v"`
	Format   string `json:"f"`
	Expires  int64  `json:"exp"`
}

// LoadSigningKey reads the link signing key, creating it on first start. It must run before the
// first export or download.
func (a *App) LoadSigningKey(ctx context.Context) error {
	var key []byte
	err := a.store.InTx(ctx, func(tx domain.Tx) error {
		stored, err := tx.Setting(ctx, signingKeySetting)
		if errors.Is(err, domain.ErrNotFound) {
			key, err = newSigningKey()
			if err != nil {
				return err
			}
			return tx.SetSetting(ctx, signingKeySetting, base64.StdEncoding.EncodeToString(key))
		}
		if err != nil {
			return err
		}
		if key, err = base64.StdEncoding.DecodeString(stored); err != nil || len(key) != signingKeyBytes {
			return fmt.Errorf("the stored signing key is not %d bytes of base64", signingKeyBytes)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("loading the signing key: %w", err)
	}
	a.signingKey = key
	return nil
}

// RotateSigningKey replaces the stored key. A running server keeps its old key, so links stay
// valid until the next start (design 10).
func (a *App) RotateSigningKey(ctx context.Context) error {
	key, err := newSigningKey()
	if err != nil {
		return err
	}
	err = a.store.InTx(ctx, func(tx domain.Tx) error {
		return tx.SetSetting(ctx, signingKeySetting, base64.StdEncoding.EncodeToString(key))
	})
	if err != nil {
		return fmt.Errorf("rotating the signing key: %w", err)
	}
	return nil
}

func newSigningKey() ([]byte, error) {
	key := make([]byte, signingKeyBytes)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("generating a signing key: %w", err)
	}
	return key, nil
}

func (a *App) sign(payload string) string {
	mac := hmac.New(sha256.New, a.signingKey)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// signLink returns the <payload>.<signature> token.
func (a *App) signLink(claims linkClaims) (string, error) {
	if len(a.signingKey) == 0 {
		return "", errors.New("the signing key is not loaded")
	}
	raw, err := json.Marshal(claims)
	if err != nil {
		return "", fmt.Errorf("encoding link claims: %w", err)
	}
	payload := base64.RawURLEncoding.EncodeToString(raw)
	return payload + "." + a.sign(payload), nil
}

// verifyLink checks framing, signature and claims in the contract's order. It does not look at
// the database or the clock. Every failure is the same ErrNotFound.
func (a *App) verifyLink(token string) (linkClaims, error) {
	invalid := linkClaims{}
	payload, signature, ok := strings.Cut(token, ".")
	if !ok || payload == "" || signature == "" || strings.Contains(signature, ".") || len(a.signingKey) == 0 {
		return invalid, domain.ErrNotFound
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return invalid, domain.ErrNotFound
	}
	sig, err := base64.RawURLEncoding.DecodeString(signature)
	if err != nil || len(sig) != sha256.Size {
		return invalid, domain.ErrNotFound
	}
	want, _ := base64.RawURLEncoding.DecodeString(a.sign(payload))
	if !hmac.Equal(sig, want) {
		return invalid, domain.ErrNotFound
	}
	return decodeClaims(raw)
}

func decodeClaims(raw []byte) (linkClaims, error) {
	var in struct {
		User     *string `json:"u"`
		Document *string `json:"d"`
		Version  *int    `json:"v"`
		Format   *string `json:"f"`
		Expires  *int64  `json:"exp"`
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || dec.More() {
		return linkClaims{}, domain.ErrNotFound
	}
	if in.User == nil || in.Document == nil || in.Version == nil || in.Format == nil || in.Expires == nil ||
		!domain.IsUUID(*in.User) || !domain.IsUUID(*in.Document) || *in.Version < 1 || *in.Format != domain.FormatPDF {
		return linkClaims{}, domain.ErrNotFound
	}
	return linkClaims{*in.User, *in.Document, *in.Version, *in.Format, *in.Expires}, nil
}

func linkExpiry(now time.Time, ttl time.Duration) time.Time {
	return now.Truncate(time.Second).Add(ttl).UTC()
}
