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
		for _, args := range [][]string{{"admin"}, {"admin", "unknown"}, {"admin", "set-password"}, {"admin", "set-password", "a", "b"}, {"admin", "create-user"}, {"admin", "create-user", "a", "b"}} {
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
	// Seed a regular member to verify failed commands leave it untouched.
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

func TestAdminCreateUserAndMemberPasswordReset(t *testing.T) {
	dir := t.TempDir()
	serveOnce(t, "v0.1.0", map[string]string{
		"APP_BASE_URL":   "http://localhost",
		"LISTEN_ADDR":    "127.0.0.1:0",
		"DATA_DIR":       dir,
		"GOMEMLIMIT":     "off",
		"ADMIN_USERNAME": "admin",
		"ADMIN_PASSWORD": "initial-bootstrap-secret",
	})
	cliEnv := env(map[string]string{"DATA_DIR": dir})
	runCLI := func(stdin string, args ...string) (int, string, string) {
		var stdout, stderr bytes.Buffer
		code := runWithInput(t.Context(), args, cliEnv, strings.NewReader(stdin), &stdout, &stderr)
		return code, stdout.String(), stderr.String()
	}
	readUser := func(username string) (domain.User, error) {
		store, err := sqlite.OpenCurrent(t.Context(), filepath.Join(dir, databaseFile), sqlite.Options{BusyTimeoutMS: 5000, Readers: 2})
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		return store.UserByUsername(t.Context(), username)
	}

	const temp = "temporary-member-pass"
	code, stdout, stderr := runCLI(temp+"\n", "admin", "create-user", "demo")
	if code != 0 {
		t.Fatalf("create-user exit = %d, stderr = %q", code, stderr)
	}
	if strings.Contains(stdout+stderr, temp) {
		t.Fatalf("create-user leaked the password: %q %q", stdout, stderr)
	}
	member, err := readUser("demo")
	if err != nil {
		t.Fatal(err)
	}
	if member.Role != domain.RoleUser || !member.MustChangePassword || member.PasswordHash == "" || strings.Contains(member.PasswordHash, temp) {
		t.Fatalf("unexpected member: %+v", member)
	}

	// A duplicate fails and leaves the original untouched.
	if code, stdout, _ := runCLI("another-temp-password\n", "admin", "create-user", "demo"); code != 1 || stdout != "" {
		t.Errorf("duplicate create-user exit = %d, stdout = %q, want 1 with empty stdout", code, stdout)
	}
	if again, _ := readUser("demo"); again.PasswordHash != member.PasswordHash {
		t.Error("duplicate create-user changed the existing member")
	}
	if code, _, _ := runCLI("first-part-of-it\nsecond-part-of-it\n", "admin", "create-user", "other"); code != 1 {
		t.Errorf("multi-line password create-user exit = %d, want 1", code)
	}
	if code, _, _ := runCLI("short\n", "admin", "create-user", "other"); code != 1 {
		t.Errorf("short password create-user exit = %d, want 1", code)
	}
	if _, err := readUser("other"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("rejected create-user left a user behind: %v", err)
	}

	// Resetting a member issues a new temporary password and keeps the forced change.
	store, err := sqlite.OpenCurrent(t.Context(), filepath.Join(dir, databaseFile), sqlite.Options{BusyTimeoutMS: 5000, Readers: 2})
	if err != nil {
		t.Fatal(err)
	}
	err = store.InTx(t.Context(), func(tx domain.Tx) error {
		if err := tx.UpdateUserPassword(t.Context(), member.ID, member.PasswordHash, false); err != nil {
			return err
		}
		return tx.CreateSession(t.Context(), domain.Session{
			ID: domain.NewID(), UserID: member.ID, TokenHash: "member-session",
			ExpiresAt: time.Now().Add(time.Hour), CreatedAt: time.Now().UTC(),
		})
	})
	store.Close()
	if err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := runCLI("second-temporary-pass\n", "admin", "set-password", "demo"); code != 0 {
		t.Fatalf("member set-password exit = %d, stderr = %q", code, stderr)
	}
	reset, err := readUser("demo")
	if err != nil {
		t.Fatal(err)
	}
	if !reset.MustChangePassword || reset.PasswordHash == member.PasswordHash {
		t.Errorf("member after reset: %+v", reset)
	}
	store, err = sqlite.OpenCurrent(t.Context(), filepath.Join(dir, databaseFile), sqlite.Options{BusyTimeoutMS: 5000, Readers: 2})
	if err != nil {
		t.Fatal(err)
	}
	_, sessionErr := store.SessionByTokenHash(t.Context(), "member-session")
	store.Close()
	if !errors.Is(sessionErr, domain.ErrNotFound) {
		t.Errorf("member session survived the reset: %v", sessionErr)
	}
}

func TestAdminCreateUserRefusesSchemaMismatch(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := runWithInput(t.Context(), []string{"admin", "create-user", "demo"},
		env(map[string]string{"DATA_DIR": t.TempDir()}), strings.NewReader("temporary-member-pass\n"), &stdout, &stderr)
	if code != 1 || stdout.Len() != 0 {
		t.Errorf("exit = %d, stdout = %q, want 1 with empty stdout", code, &stdout)
	}
}

func TestAdminCreateTokenCLI(t *testing.T) {
	dir := t.TempDir()
	serveOnce(t, "v0.1.0", map[string]string{
		"APP_BASE_URL":   "http://localhost",
		"LISTEN_ADDR":    "127.0.0.1:0",
		"DATA_DIR":       dir,
		"GOMEMLIMIT":     "off",
		"ADMIN_USERNAME": "admin",
		"ADMIN_PASSWORD": "initial-bootstrap-secret",
	})
	baseEnv := map[string]string{
		"DATA_DIR":          dir,
		"PROFILE_TOKEN_TTL": "12h",
	}
	runCLI := func(extraEnv map[string]string, stdin string, args ...string) (int, string, string) {
		merged := map[string]string{}
		for k, v := range baseEnv {
			merged[k] = v
		}
		for k, v := range extraEnv {
			merged[k] = v
		}
		var stdout, stderr bytes.Buffer
		code := runWithInput(t.Context(), args, env(merged), strings.NewReader(stdin), &stdout, &stderr)
		return code, stdout.String(), stderr.String()
	}

	if code, _, stderr := runCLI(nil, "temporary-member-pass\n", "admin", "create-user", "demo"); code != 0 {
		t.Fatalf("create-user failed: exit=%d stderr=%q", code, stderr)
	}

	// Usage errors: missing username, flags before username, missing --scopes, extra positional arg.
	for _, badArgs := range [][]string{
		{"admin", "create-token"},
		{"admin", "create-token", "--scopes", "read", "demo"},
		{"admin", "create-token", "demo"},
		{"admin", "create-token", "demo", "--scopes", "read", "extra"},
	} {
		if code, stdout, _ := runCLI(nil, "", badArgs...); code != 2 || stdout != "" {
			t.Errorf("%v: exit=%d stdout=%q, want 2 with empty stdout", badArgs, code, stdout)
		}
	}

	// Valid --print creates token with default label "cli" and prints only plaintext to stdout.
	code, stdout, stderr := runCLI(nil, "", "admin", "create-token", "demo", "--scopes", "documents:write", "--print")
	if code != 0 || stderr != "" {
		t.Fatalf("create-token --print failed: exit=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "cgt_") {
		t.Fatalf("expected single cgt_ token line on stdout, got %q", stdout)
	}
	printedToken := lines[0]

	path := filepath.Join(dir, databaseFile)
	rawDB, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(rawDB, []byte(printedToken)) {
		t.Fatal("database file contains plaintext API token")
	}

	store, err := sqlite.OpenCurrent(t.Context(), path, sqlite.Options{BusyTimeoutMS: 5000, Readers: 2})
	if err != nil {
		t.Fatal(err)
	}
	stored, err := store.APITokenByHash(t.Context(), domain.HashAPIToken(printedToken))
	store.Close()
	if err != nil {
		t.Fatalf("APITokenByHash: %v", err)
	}
	if stored.Name != "cli" {
		t.Errorf("default label = %q, want cli", stored.Name)
	}
	if len(stored.Scopes) != 2 || stored.Scopes[0] != domain.ScopeRead || stored.Scopes[1] != domain.ScopeDocumentsWrite {
		t.Errorf("scopes = %v, want [read documents:write]", stored.Scopes)
	}
	if stored.ExpiresAt != nil {
		t.Errorf("expected nil expiry for tailoring token, got %v", stored.ExpiresAt)
	}

	// Admin account, excessive profile:write expiry, and invalid expiry are refused without minting.
	for name, args := range map[string][]string{
		"admin account":         {"admin", "create-token", "admin", "--scopes", "read", "--print"},
		"excessive profile ttl": {"admin", "create-token", "demo", "--scopes", "profile:write", "--expires", "13h", "--print"},
		"bad duration":          {"admin", "create-token", "demo", "--scopes", "read", "--expires", "notaduration", "--print"},
		"unknown scope":         {"admin", "create-token", "demo", "--scopes", "bogus", "--print"},
	} {
		if code, out, _ := runCLI(nil, "", args...); code != 1 || out != "" {
			t.Errorf("%s: exit=%d stdout=%q, want 1 with empty stdout", name, code, out)
		}
	}

	// Excessive PROFILE_TOKEN_TTL (> 365d) is rejected without minting.
	if code, out, _ := runCLI(map[string]string{"PROFILE_TOKEN_TTL": "100000h"}, "", "admin", "create-token", "demo", "--scopes", "profile:write", "--print"); code != 1 || out != "" {
		t.Errorf("excessive PROFILE_TOKEN_TTL env: exit=%d stdout=%q, want 1 with empty stdout", code, out)
	}

	// profile:write defaults expiry to PROFILE_TOKEN_TTL (12h) and supports custom --name.
	code, stdout, stderr = runCLI(nil, "", "admin", "create-token", "demo", "--scopes", "profile:write", "--name", "import-job", "--print")
	if code != 0 || stderr != "" {
		t.Fatalf("profile:write create-token failed: exit=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	impPlaintext := strings.TrimSpace(stdout)
	store, err = sqlite.OpenCurrent(t.Context(), path, sqlite.Options{BusyTimeoutMS: 5000, Readers: 2})
	if err != nil {
		t.Fatal(err)
	}
	impStored, err := store.APITokenByHash(t.Context(), domain.HashAPIToken(impPlaintext))
	store.Close()
	if err != nil {
		t.Fatalf("APITokenByHash(import): %v", err)
	}
	if impStored.Name != "import-job" || impStored.ExpiresAt == nil {
		t.Fatalf("unexpected import token: %+v", impStored)
	}
	delta := impStored.ExpiresAt.Sub(impStored.CreatedAt)
	if delta != 12*time.Hour {
		t.Errorf("profile:write default expiry delta = %v, want 12h", delta)
	}
}

func TestAdminCreateTokenRefusesSchemaMismatch(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, databaseFile)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("PRAGMA application_id = 0x43484750; CREATE TABLE system_settings (key TEXT PRIMARY KEY, value TEXT) STRICT; PRAGMA user_version = 1")
	if err := errors.Join(err, db.Close()); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := runWithInput(t.Context(), []string{"admin", "create-token", "demo", "--scopes", "read", "--print"},
		env(map[string]string{"DATA_DIR": dir}), strings.NewReader(""), &stdout, &stderr)
	if code != 1 || stdout.Len() != 0 {
		t.Errorf("exit = %d, stdout = %q, stderr = %q, want 1 with empty stdout", code, &stdout, &stderr)
	}
}

func TestServeCreatesTheSigningKeyAndAdminRotatesIt(t *testing.T) {
	dir := t.TempDir()
	serveOnce(t, "v0.1.0", map[string]string{
		"APP_BASE_URL": "http://localhost", "LISTEN_ADDR": "127.0.0.1:0", "DATA_DIR": dir, "GOMEMLIMIT": "off",
		"ADMIN_USERNAME": "admin", "ADMIN_PASSWORD": "initial-bootstrap-secret",
	})
	readKey := func() string {
		t.Helper()
		store, err := sqlite.OpenCurrent(t.Context(), filepath.Join(dir, databaseFile), sqlite.Options{BusyTimeoutMS: 5000, Readers: 1})
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		key, err := store.Setting(t.Context(), "signing_key")
		if err != nil {
			t.Fatalf("no signing key after a start: %v", err)
		}
		return key
	}
	before := readKey()

	var stdout, stderr bytes.Buffer
	code := runWithInput(t.Context(), []string{"admin", "rotate-signing-key"}, env(map[string]string{"DATA_DIR": dir}),
		strings.NewReader(""), &stdout, &stderr)
	if code != 0 || strings.Contains(stdout.String(), before) {
		t.Fatalf("rotate = %d, stdout %q stderr %q", code, stdout.String(), stderr.String())
	}
	if after := readKey(); after == before || len(after) != 44 {
		t.Errorf("the key was not replaced: %q -> %q", before, after)
	}
	if strings.Contains(stdout.String(), readKey()) || strings.Contains(stderr.String(), readKey()) {
		t.Error("the new key was printed")
	}

	if code := runWithInput(t.Context(), []string{"admin", "rotate-signing-key", "extra"}, env(map[string]string{"DATA_DIR": dir}),
		strings.NewReader(""), &stdout, &stderr); code != 2 {
		t.Errorf("extra argument exit = %d, want 2", code)
	}
}
