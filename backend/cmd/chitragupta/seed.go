package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"

	"github.com/rnair86/chitragupta/backend/internal/adapters/argon2"
	"github.com/rnair86/chitragupta/backend/internal/adapters/sqlite"
	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
	"github.com/rnair86/chitragupta/backend/seeddata"
)

func seed(ctx context.Context, getenv func(string) string, stdout io.Writer, force bool) error {
	var fixture struct {
		Name    string                     `json:"name"`
		Title   string                     `json:"title"`
		Entries map[string]json.RawMessage `json:"entries"`
	}
	if err := json.Unmarshal(seeddata.Profile, &fixture); err != nil {
		return fmt.Errorf("reading seed fixture: %w", err)
	}
	if force {
		lock, err := sqlite.Lock(dataDirectory(getenv))
		if err != nil {
			return fmt.Errorf("locking data directory: %w", err)
		}
		defer lock.Close()
	}
	busy, err := databaseBusyTimeout(getenv)
	if err != nil {
		return err
	}
	readers, err := intSetting(getenv, "DB_READERS", 4, 1)
	if err != nil {
		return err
	}
	store, err := sqlite.OpenCurrent(ctx, filepath.Join(dataDirectory(getenv), databaseFile), sqlite.Options{BusyTimeoutMS: busy, Readers: readers})
	if err != nil {
		return fmt.Errorf("opening storage: %w", err)
	}
	defer store.Close()
	var random [15]byte
	if _, err := rand.Read(random[:]); err != nil {
		return fmt.Errorf("generating seed password: %w", err)
	}
	password := base64.RawURLEncoding.EncodeToString(random[:])
	service := app.New(store, argon2.New())
	if force {
		old, err := store.UserByUsername(ctx, "demo")
		if err == nil {
			if old.Role != domain.RoleUser {
				return fmt.Errorf("demo is not a member")
			}
			if err := service.DeleteUser(ctx, old.ID); err != nil {
				return fmt.Errorf("deleting demo: %w", err)
			}
		} else if !errors.Is(err, domain.ErrNotFound) {
			return err
		}
	}
	user, err := service.CreateSeedMember(ctx, password, force)
	if err != nil {
		return err
	}
	complete := false
	defer func() {
		if !complete {
			_ = service.DeleteUser(context.WithoutCancel(ctx), user.ID)
		}
	}()
	if _, err := service.SaveProfileBasics(ctx, user.ID, app.BasicsInput{Name: fixture.Name, Title: fixture.Title}); err != nil {
		return fmt.Errorf("saving seed basics: %w", err)
	}
	profile, err := service.GetProfile(ctx, user.ID)
	if err != nil {
		return err
	}
	for _, section := range profile.Sections {
		if _, err := service.CreateProfileEntry(ctx, user.ID, section.ID, fixture.Entries[section.Slug]); err != nil {
			return fmt.Errorf("saving seed %s: %w", section.Slug, err)
		}
	}
	_, err = fmt.Fprintln(stdout, password)
	complete = err == nil
	return err
}
