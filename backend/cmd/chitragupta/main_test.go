package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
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

func TestServeAndHealthcheck(t *testing.T) {
	addr := freeAddr(t)
	getenv := env(map[string]string{
		"APP_BASE_URL": "http://" + addr,
		"LISTEN_ADDR":  addr,
		"GOMEMLIMIT":   "off", // keeps serve from changing the test process's limit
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
	for path, want := range map[string]int{"/ready": 200, "/": 200, "/mcp": 404} {
		resp, err := http.Get("http://" + addr + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("%s = %d, want %d", path, resp.StatusCode, want)
		}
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
			"APP_BASE_URL": "http://localhost", "LISTEN_ADDR": "bad", "GOMEMLIMIT": "off",
		}, 1},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			if code := run(t.Context(), tc.args, env(tc.env), &out, &out); code != tc.code {
				t.Errorf("exit = %d, want %d, output: %s", code, tc.code, &out)
			}
		})
	}
}
