package main

import (
	"bytes"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/rnair86/chitragupta/backend/internal/adapters/argon2"
	"github.com/rnair86/chitragupta/backend/internal/adapters/sqlite"
	"github.com/rnair86/chitragupta/backend/internal/app"
)

func TestSeedProfileSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	settings := map[string]string{"DATA_DIR": dir, "APP_BASE_URL": "http://localhost", "LISTEN_ADDR": "127.0.0.1:0", "GOMEMLIMIT": "off", "ADMIN_USERNAME": "admin", "ADMIN_PASSWORD": "initial-bootstrap-secret"}
	serveOnce(t, "v0.1.0", settings)
	var out, errout bytes.Buffer
	if code := run(t.Context(), []string{"seed"}, env(settings), &out, &errout); code != 0 {
		t.Fatalf("seed exit %d: %s", code, errout.String())
	}
	password := strings.TrimSuffix(out.String(), "\n")
	if !regexp.MustCompile(`^[A-Za-z0-9_-]{20}$`).MatchString(password) || strings.Contains(errout.String(), password) {
		t.Fatal("seed must print only a 20-character credential and never log it")
	}
	serveOnce(t, "v0.1.0", settings)
	store, err := sqlite.OpenCurrent(t.Context(), filepath.Join(dir, databaseFile), sqlite.Options{BusyTimeoutMS: 5000, Readers: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	service := app.New(store, argon2.New())
	login, err := service.Login(t.Context(), "127.0.0.1", "demo", password)
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if login.User.MustChangePassword {
		t.Fatal("seed password requires change")
	}
	profile, err := service.GetProfile(t.Context(), login.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	if profile.Basics.Name == "" || len(profile.Sections) != 10 {
		t.Fatal("missing fixture basics or sections")
	}
	for _, section := range profile.Sections {
		if len(section.Entries) == 0 {
			t.Errorf("section %s has no fixture entry", section.Slug)
		}
	}
}

func TestSeedForcePreservesOtherMemberAndHonorsLock(t *testing.T) {
	dir := t.TempDir()
	settings := map[string]string{"DATA_DIR": dir, "APP_BASE_URL": "http://localhost", "LISTEN_ADDR": "127.0.0.1:0", "GOMEMLIMIT": "off", "ADMIN_USERNAME": "admin", "ADMIN_PASSWORD": "initial-bootstrap-secret"}
	serveOnce(t, "v0.1.0", settings)
	cli := env(settings)
	var out, errout bytes.Buffer
	if run(t.Context(), []string{"seed"}, cli, &out, &errout) != 0 {
		t.Fatalf("seed: %s", &errout)
	}
	first := out.String()
	if runWithInput(t.Context(), []string{"admin", "create-user", "other"}, cli, strings.NewReader("other-password-123\n"), &bytes.Buffer{}, &errout) != 0 {
		t.Fatalf("create member: %s", &errout)
	}
	out.Reset()
	errout.Reset()
	if run(t.Context(), []string{"seed"}, cli, &out, &errout) != 1 || out.Len() != 0 {
		t.Fatal("plain seed accepted existing members")
	}
	lock, err := sqlite.Lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errout.Reset()
	if run(t.Context(), []string{"seed", "--force-dev"}, cli, &out, &errout) != 1 || out.Len() != 0 {
		t.Fatal("force seed accepted held lock")
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errout.Reset()
	if run(t.Context(), []string{"seed", "--force-dev"}, cli, &out, &errout) != 0 {
		t.Fatalf("offline force seed: %s", &errout)
	}
	if out.String() == first {
		t.Fatal("force seed reused credential")
	}
	store, err := sqlite.OpenCurrent(t.Context(), filepath.Join(dir, databaseFile), sqlite.Options{BusyTimeoutMS: 5000, Readers: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	service := app.New(store, argon2.New())
	if _, err := service.Login(t.Context(), "127.0.0.1", "other", "other-password-123"); err != nil {
		t.Fatalf("other member lost: %v", err)
	}
	if _, err := service.Login(t.Context(), "127.0.0.1", "demo", strings.TrimSpace(out.String())); err != nil {
		t.Fatalf("new demo login: %v", err)
	}
}

func TestSeedRejectsUninitializedStorage(t *testing.T) {
	var out, errout bytes.Buffer
	if code := run(t.Context(), []string{"seed"}, env(map[string]string{"DATA_DIR": t.TempDir()}), &out, &errout); code != 1 || out.Len() != 0 {
		t.Fatalf("seed on uninitialized storage exited %d with stdout length %d", code, out.Len())
	}
}

func TestSeedRefusesOtherMemberWithoutDemo(t *testing.T) {
	dir := t.TempDir()
	settings := map[string]string{"DATA_DIR": dir, "APP_BASE_URL": "http://localhost", "LISTEN_ADDR": "127.0.0.1:0", "GOMEMLIMIT": "off", "ADMIN_USERNAME": "admin", "ADMIN_PASSWORD": "initial-bootstrap-secret"}
	serveOnce(t, "v0.1.0", settings)
	cli := env(settings)
	if runWithInput(t.Context(), []string{"admin", "create-user", "other"}, cli, strings.NewReader("other-password-123\n"), &bytes.Buffer{}, &bytes.Buffer{}) != 0 {
		t.Fatal("create member failed")
	}
	var out, errout bytes.Buffer
	if run(t.Context(), []string{"seed"}, cli, &out, &errout) != 1 || out.Len() != 0 {
		t.Fatal("seed accepted existing non-demo member")
	}
}
