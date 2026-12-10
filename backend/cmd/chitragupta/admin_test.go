package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/adapters/argon2"
	"github.com/rnair86/chitragupta/backend/internal/adapters/sqlite"
	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func TestServeBootstrapsAdminOnceAndNeverStoresPlaintext(t *testing.T) {
	dir := t.TempDir()
	bootstrapPass := "initial-bootstrap-secret"
	logs := serveOnce(t, "v0.1.0", map[string]string{
		"APP_BASE_URL":   "http://localhost",
		"LISTEN_ADDR":    "127.0.0.1:0",
		"DATA_DIR":       dir,
		"GOMEMLIMIT":     "off",
		"ADMIN_USERNAME": "admin",
		"ADMIN_PASSWORD": bootstrapPass,
	})
	if strings.Contains(logs, bootstrapPass) {
		t.Fatalf("serve logs leaked ADMIN_PASSWORD: %s", logs)
	}

	path := filepath.Join(dir, databaseFile)
	rawDB, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(rawDB, []byte(bootstrapPass)) {
		t.Fatal("database file contains plaintext bootstrap password")
	}

	store, err := sqlite.OpenCurrent(t.Context(), path, sqlite.Options{BusyTimeoutMS: 5000, Readers: 2})
	if err != nil {
		t.Fatal(err)
	}
	users, err := store.ListUsers(t.Context())
	store.Close()
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 1 || users[0].Username != "admin" || users[0].Role != domain.RoleAdmin {
		t.Fatalf("users = %+v, want single admin", users)
	}
	if !strings.HasPrefix(users[0].PasswordHash, "$argon2id$") {
		t.Fatalf("password hash = %q, want PHC argon2id", users[0].PasswordHash)
	}
	ok, err := argon2.New().Verify(t.Context(), bootstrapPass, users[0].PasswordHash)
	if err != nil || !ok {
		t.Fatalf("Verify(bootstrapPass) = %v, %v, want true, nil", ok, err)
	}
}

func TestServeFailsWithoutValidBootstrapConfigWhenNoAdminExists(t *testing.T) {
	cases := map[string]map[string]string{
		"missing both":     {},
		"missing username": {"ADMIN_PASSWORD": "valid-bootstrap-secret"},
		"missing password": {"ADMIN_USERNAME": "admin"},
		"invalid username": {"ADMIN_USERNAME": "Admin", "ADMIN_PASSWORD": "valid-bootstrap-secret"},
		"short password":   {"ADMIN_USERNAME": "admin", "ADMIN_PASSWORD": "too-short"},
	}
	for name, extra := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			values := map[string]string{
				"APP_BASE_URL": "http://localhost",
				"LISTEN_ADDR":  "127.0.0.1:0",
				"DATA_DIR":     dir,
				"GOMEMLIMIT":   "off",
			}
			for k, v := range extra {
				values[k] = v
			}

			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			var out bytes.Buffer
			if code := run(ctx, nil, env(values), &out, &out); code != 1 {
				t.Fatalf("exit = %d, want 1, output: %s", code, &out)
			}

			store, err := sqlite.OpenCurrent(t.Context(), filepath.Join(dir, databaseFile), sqlite.Options{BusyTimeoutMS: 5000, Readers: 2})
			if err != nil {
				t.Fatal(err)
			}
			users, err := store.ListUsers(t.Context())
			store.Close()
			if err != nil {
				t.Fatal(err)
			}
			if len(users) != 0 {
				t.Errorf("partial account created: %+v", users)
			}
		})
	}
}

func TestAdminSetPasswordWhileServerRunsAndSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	addr := freeAddr(t)
	initialPass := "initial-bootstrap-secret"
	recoveredPass := "recovered-admin-secret-42"

	serverEnv := env(map[string]string{
		"DATA_DIR":       dir,
		"APP_BASE_URL":   "http://" + addr,
		"LISTEN_ADDR":    addr,
		"GOMEMLIMIT":     "off",
		"ADMIN_USERNAME": "admin",
		"ADMIN_PASSWORD": initialPass,
	})
	ctx, stop := context.WithCancel(t.Context())
	serverDone := make(chan int, 1)
	go func() { serverDone <- run(ctx, nil, serverEnv, &bytes.Buffer{}, &bytes.Buffer{}) }()

	deadline := time.Now().Add(5 * time.Second)
	for run(ctx, []string{"healthcheck"}, serverEnv, &bytes.Buffer{}, &bytes.Buffer{}) != 0 {
		if time.Now().After(deadline) {
			stop()
			t.Fatal("server did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Recover password while the live server holds the serve lock.
	var stdout, stderr bytes.Buffer
	code := runWithInput(
		t.Context(),
		[]string{"admin", "set-password", "admin"},
		env(map[string]string{"DATA_DIR": dir}),
		strings.NewReader(recoveredPass+"\n"),
		&stdout,
		&stderr,
	)
	if code != 0 || stderr.Len() != 0 {
		stop()
		t.Fatalf("admin set-password exit = %d, stdout = %q, stderr = %q", code, &stdout, &stderr)
	}
	if strings.Contains(stdout.String(), recoveredPass) || strings.Contains(stderr.String(), recoveredPass) {
		stop()
		t.Fatalf("CLI output leaked password: stdout=%q stderr=%q", &stdout, &stderr)
	}

	stop()
	select {
	case exitCode := <-serverDone:
		if exitCode != 0 {
			t.Fatalf("server exited with %d", exitCode)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("server did not stop")
	}

	// Restart with missing bootstrap vars, then with changed bootstrap vars.
	serveOnce(t, "v0.1.0", map[string]string{
		"APP_BASE_URL": "http://localhost",
		"LISTEN_ADDR":  "127.0.0.1:0",
		"DATA_DIR":     dir,
		"GOMEMLIMIT":   "off",
	})
	serveOnce(t, "v0.1.0", map[string]string{
		"APP_BASE_URL":   "http://localhost",
		"LISTEN_ADDR":    "127.0.0.1:0",
		"DATA_DIR":       dir,
		"GOMEMLIMIT":     "off",
		"ADMIN_USERNAME": "otheradmin",
		"ADMIN_PASSWORD": "changed-bootstrap-secret",
	})

	store, err := sqlite.OpenCurrent(t.Context(), filepath.Join(dir, databaseFile), sqlite.Options{BusyTimeoutMS: 5000, Readers: 2})
	if err != nil {
		t.Fatal(err)
	}
	admin, err := store.UserByUsername(t.Context(), "admin")
	store.Close()
	if err != nil {
		t.Fatal(err)
	}
	hasher := argon2.New()
	if ok, err := hasher.Verify(t.Context(), recoveredPass, admin.PasswordHash); err != nil || !ok {
		t.Fatalf("recovered password did not verify after restarts: ok=%v err=%v", ok, err)
	}
	if ok, err := hasher.Verify(t.Context(), initialPass, admin.PasswordHash); err != nil || ok {
		t.Fatalf("old bootstrap password still verified: ok=%v err=%v", ok, err)
	}
}

func TestAdminSetPasswordFailuresLeaveIdentityUntouched(t *testing.T) {
	t.Run("usage errors", func(t *testing.T) {
		for _, args := range [][]string{{"admin"}, {"admin", "unknown"}, {"admin", "set-password"}, {"admin", "set-password", "a", "b"}} {
			var stderr bytes.Buffer
			if code := runWithInput(t.Context(), args, env(nil), strings.NewReader(""), &bytes.Buffer{}, &stderr); code != 2 {
				t.Errorf("%v exit = %d, want 2", args, code)
			}
		}
	})

	dir := t.TempDir()
	serveOnce(t, "v0.1.0", map[string]string{
		"APP_BASE_URL":   "http://localhost",
		"LISTEN_ADDR":    "127.0.0.1:0",
		"DATA_DIR":       dir,
		"GOMEMLIMIT":     "off",
		"ADMIN_USERNAME": "admin",
		"ADMIN_PASSWORD": "initial-bootstrap-secret",
	})

	path := filepath.Join(dir, databaseFile)
	store, err := sqlite.OpenCurrent(t.Context(), path, sqlite.Options{BusyTimeoutMS: 5000, Readers: 2})
	if err != nil {
		t.Fatal(err)
	}
	adminBefore, err := store.UserByUsername(t.Context(), "admin")
	if err != nil {
		store.Close()
		t.Fatal(err)
	}
	// Seed a regular member to verify CHIT-11 rejects non-admin recovery.
	member := domain.User{
		ID:           domain.NewID(),
		Username:     "demo",
		PasswordHash: adminBefore.PasswordHash,
		Role:         domain.RoleUser,
		CreatedAt:    time.Now().UTC(),
	}
	if err := store.InTx(t.Context(), func(tx domain.Tx) error { return tx.CreateUser(t.Context(), member) }); err != nil {
		store.Close()
		t.Fatal(err)
	}
	store.Close()

	cases := map[string]struct {
		username string
		password string
	}{
		"invalid username": {"BadUser", "valid-replacement-pass"},
		"short password":   {"admin", "too-short"},
		"unknown user":     {"nobody", "valid-replacement-pass"},
		"non-admin member": {"demo", "valid-replacement-pass"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := runWithInput(
				t.Context(),
				[]string{"admin", "set-password", tc.username},
				env(map[string]string{"DATA_DIR": dir}),
				strings.NewReader(tc.password+"\n"),
				&stdout,
				&stderr,
			)
			if code != 1 || stdout.Len() != 0 {
				t.Errorf("exit = %d, stdout = %q, stderr = %q, want 1 with empty stdout", code, &stdout, &stderr)
			}
		})
	}

	store, err = sqlite.OpenCurrent(t.Context(), path, sqlite.Options{BusyTimeoutMS: 5000, Readers: 2})
	if err != nil {
		t.Fatal(err)
	}
	adminAfter, err := store.UserByUsername(t.Context(), "admin")
	memberAfter, err2 := store.UserByUsername(t.Context(), "demo")
	store.Close()
	if err != nil || err2 != nil {
		t.Fatalf("reading users after failed commands: %v, %v", err, err2)
	}
	if adminAfter.PasswordHash != adminBefore.PasswordHash {
		t.Error("admin password hash changed after failed commands")
	}
	if memberAfter.PasswordHash != member.PasswordHash {
		t.Error("member password hash changed after failed commands")
	}
}

func TestAdminSetPasswordRefusesSchemaMismatch(t *testing.T) {
	cases := map[string]string{
		"missing database": "",
		"older version":    "PRAGMA application_id = 0x43484750; CREATE TABLE system_settings (key TEXT PRIMARY KEY, value TEXT) STRICT; PRAGMA user_version = 1",
		"newer version":    "PRAGMA application_id = 0x43484750; CREATE TABLE system_settings (key TEXT PRIMARY KEY, value TEXT) STRICT; PRAGMA user_version = 999",
		"foreign database": "CREATE TABLE other (x TEXT)",
	}
	for name, sqlInit := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, databaseFile)
			var before []byte
			if sqlInit != "" {
				db, err := sql.Open("sqlite", path)
				if err != nil {
					t.Fatal(err)
				}
				_, err = db.Exec(sqlInit)
				if err := errors.Join(err, db.Close()); err != nil {
					t.Fatal(err)
				}
				before, err = os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
			}

			var stdout, stderr bytes.Buffer
			code := runWithInput(
				t.Context(),
				[]string{"admin", "set-password", "admin"},
				env(map[string]string{"DATA_DIR": dir}),
				strings.NewReader("valid-replacement-pass\n"),
				&stdout,
				&stderr,
			)
			if code != 1 || stdout.Len() != 0 {
				t.Errorf("exit = %d, stdout = %q, stderr = %q, want 1", code, &stdout, &stderr)
			}
			if sqlInit == "" {
				if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("missing database was created: %v", err)
				}
			} else if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
				t.Errorf("refused database was modified (%v)", err)
			}
		})
	}
}
