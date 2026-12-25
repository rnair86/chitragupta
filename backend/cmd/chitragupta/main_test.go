package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/adapters/sqlite"
)

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

func foreignDataDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, databaseFile), bytes.Repeat([]byte("not a database "), 100), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestServeRefusesNewerDatabase(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, databaseFile)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("PRAGMA application_id = 0x43484750; CREATE TABLE system_settings (key, value); PRAGMA user_version = 999")
	if err := errors.Join(err, db.Close()); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var out bytes.Buffer
	code := run(ctx, nil, env(map[string]string{
		"APP_BASE_URL": "http://localhost", "LISTEN_ADDR": "127.0.0.1:0", "DATA_DIR": dir, "GOMEMLIMIT": "off",
	}), &out, &out)
	if code != 1 || !strings.Contains(out.String(), "newer") {
		t.Errorf("exit = %d, output: %s", code, &out)
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
		t.Errorf("the refused database changed (%v)", err)
	}
}

func TestServeAndHealthcheck(t *testing.T) {
	addr := freeAddr(t)
	dataDir := filepath.Join(t.TempDir(), "not-yet-created")
	getenv := env(map[string]string{
		"APP_BASE_URL":   "http://" + addr,
		"LISTEN_ADDR":    addr,
		"DATA_DIR":       dataDir,
		"GOMEMLIMIT":     "off", // keeps serve from changing the test process's limit
		"ADMIN_USERNAME": "admin",
		"ADMIN_PASSWORD": "correct-horse-battery",
	})
	ctx, cancel := context.WithCancel(t.Context())
	var logs bytes.Buffer
	exit := make(chan int, 1)
	go func() { exit <- run(ctx, nil, getenv, &logs, &logs) }()

	deadline := time.Now().Add(5 * time.Second)
	for run(ctx, []string{"healthcheck"}, getenv, &bytes.Buffer{}, &bytes.Buffer{}) != 0 {
		if time.Now().After(deadline) {
			t.Fatal("healthcheck never succeeded")
		}
		time.Sleep(10 * time.Millisecond)
	}
	for path, want := range map[string]int{"/ready": 200, "/": 200, "/mcp": 405, "/mcp/nope": 404} {
		resp, err := http.Get("http://" + addr + path)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if path == "/ready" && !strings.Contains(string(body), `"schema_version":10`) {
			t.Errorf("/ready body = %s", body)
		}
		if resp.StatusCode != want {
			t.Errorf("%s = %d, want %d", path, resp.StatusCode, want)
		}
	}

	var second bytes.Buffer
	otherPort := env(map[string]string{
		"APP_BASE_URL": "http://localhost", "LISTEN_ADDR": "127.0.0.1:0", "DATA_DIR": dataDir, "GOMEMLIMIT": "off",
	})
	secondCtx, stopSecond := context.WithTimeout(ctx, 5*time.Second)
	defer stopSecond()
	if code := run(secondCtx, nil, otherPort, &second, &second); code != 1 || !strings.Contains(second.String(), "locked") {
		t.Errorf("a second server on the same data directory: exit = %d, output: %s", code, &second)
	}

	cancel()
	select {
	case code := <-exit:
		if code != 0 {
			t.Errorf("serve exit = %d, logs: %s", code, &logs)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("serve did not stop")
	}
	lock, err := sqlite.Lock(dataDir)
	if err != nil {
		t.Fatalf("the lock was not released at shutdown: %v", err)
	}
	lock.Close()
	for line := range strings.Lines(logs.String()) {
		if !json.Valid([]byte(line)) {
			t.Errorf("log line is not JSON: %q", line)
		}
	}
}

func TestHealthcheckFails(t *testing.T) {
	unhealthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer unhealthy.Close()

	cases := map[string]string{
		"nothing listening": freeAddr(t),
		"unhealthy":         unhealthy.Listener.Addr().String(),
		"bad LISTEN_ADDR":   "8080",
	}
	for name, addr := range cases {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(t.Context(), []string{"healthcheck"}, env(map[string]string{"LISTEN_ADDR": addr}), &stdout, &stderr)
			if code != 1 {
				t.Errorf("exit = %d, want 1", code)
			}
			if stdout.Len() != 0 || stderr.Len() == 0 {
				t.Errorf("want the failure on stderr only, stdout=%q stderr=%q", &stdout, &stderr)
			}
		})
	}
}

// The probe always dials loopback, whatever address the server was told to bind.
func TestHealthcheckDialsLoopback(t *testing.T) {
	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer healthy.Close()
	_, port, err := net.SplitHostPort(healthy.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	for _, listen := range []string{":" + port, "0.0.0.0:" + port, "[::]:" + port} {
		if err := healthcheck(t.Context(), listen); err != nil {
			t.Errorf("healthcheck(%q): %v", listen, err)
		}
	}
}

func TestRunFailures(t *testing.T) {
	cases := map[string]struct {
		args []string
		env  map[string]string
		code int
	}{
		"unknown subcommand":   {[]string{"nope"}, nil, 2},
		"serve without config": {nil, nil, 1},
		"serve on a bad address": {nil, map[string]string{
			"APP_BASE_URL": "http://localhost", "LISTEN_ADDR": "bad", "DATA_DIR": t.TempDir(), "GOMEMLIMIT": "off",
			"ADMIN_USERNAME": "admin", "ADMIN_PASSWORD": "correct-horse-battery",
		}, 1},
		"serve on a foreign database": {nil, map[string]string{
			"APP_BASE_URL": "http://localhost", "LISTEN_ADDR": "127.0.0.1:0", "DATA_DIR": foreignDataDir(t), "GOMEMLIMIT": "off",
		}, 1},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			// A server that wrongly starts must not hang the test.
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			if code := run(ctx, tc.args, env(tc.env), &out, &out); code != tc.code {
				t.Errorf("exit = %d, want %d, output: %s", code, tc.code, &out)
			}
		})
	}
}
