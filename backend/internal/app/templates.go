package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// InstalledTemplate is a built-in template version that a sync appended.
type InstalledTemplate struct {
	Key     string
	Version int
}

type builtinVersion struct {
	domain.BuiltinTemplate
	sourceHash string
	theme      string
}

// SyncBuiltinTemplates brings the stored built-ins up to the ones this binary ships (design §7.2):
// a key gets a new version when its source or default theme differs from the latest one. The whole
// bundle is checked before anything is written, and it lands in one transaction.
func (a *App) SyncBuiltinTemplates(ctx context.Context, builtins []domain.BuiltinTemplate) ([]InstalledTemplate, error) {
	checked := make([]builtinVersion, 0, len(builtins))
	keys := make(map[string]bool, len(builtins))
	for _, b := range builtins {
		v, err := checkBuiltin(b)
		if err != nil {
			return nil, fmt.Errorf("built-in template %q: %w", b.Key, err)
		}
		if keys[b.Key] {
			return nil, fmt.Errorf("built-in template %q appears twice: %w", b.Key, domain.ErrInvalidInput)
		}
		keys[b.Key] = true
		checked = append(checked, v)
	}

	var installed []InstalledTemplate
	err := a.store.InTx(ctx, func(tx domain.Tx) error {
		for _, b := range checked {
			version, err := a.syncBuiltin(ctx, tx, b)
			if err != nil {
				return fmt.Errorf("syncing built-in template %q: %w", b.Key, err)
			}
			if version > 0 {
				installed = append(installed, InstalledTemplate{Key: b.Key, Version: version})
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return installed, nil
}

func checkBuiltin(b domain.BuiltinTemplate) (builtinVersion, error) {
	if b.Key == "" || b.Name == "" || len(b.Source) == 0 {
		return builtinVersion{}, fmt.Errorf("key, name and source are required: %w", domain.ErrInvalidInput)
	}
	if b.Kind != domain.DocumentResume && b.Kind != domain.DocumentCoverLetter {
		return builtinVersion{}, fmt.Errorf("unknown kind %q: %w", b.Kind, domain.ErrInvalidInput)
	}
	theme, err := domain.CanonicalTheme(b.DefaultTheme)
	if err != nil {
		return builtinVersion{}, err
	}
	sum := sha256.Sum256(b.Source)
	return builtinVersion{BuiltinTemplate: b, sourceHash: hex.EncodeToString(sum[:]), theme: theme}, nil
}

// syncBuiltin returns the version it appended, or 0 when the latest one already matches.
func (a *App) syncBuiltin(ctx context.Context, tx domain.Tx, b builtinVersion) (int, error) {
	var latest domain.TemplateVersion
	tmpl, err := tx.TemplateByBuiltinKey(ctx, b.Key)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		tmpl = domain.Template{ID: domain.NewID(), BuiltinKey: b.Key, Kind: b.Kind, Name: b.Name, Visibility: domain.TemplateShared}
		if err := tx.CreateTemplate(ctx, tmpl); err != nil {
			return 0, err
		}
	case err != nil:
		return 0, err
	default:
		latest, err = tx.LatestTemplateVersion(ctx, tmpl.ID)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return 0, err
		}
	}
	if latest.SourceHash == b.sourceHash && latest.DefaultThemeJSON == b.theme {
		return 0, nil
	}
	if err := tx.SaveTemplateSource(ctx, b.sourceHash, string(b.Source)); err != nil {
		return 0, err
	}
	next := domain.TemplateVersion{
		TemplateID:       tmpl.ID,
		Version:          latest.Version + 1,
		SourceHash:       b.sourceHash,
		DefaultThemeJSON: b.theme,
		CreatedAt:        a.now().UTC(),
	}
	if err := tx.CreateTemplateVersion(ctx, next); err != nil {
		return 0, err
	}
	return next.Version, nil
}
