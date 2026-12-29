package main

import (
	"math"
	"net/netip"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/adapters/sqlite"
)

func env(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestListenAddr(t *testing.T) {
	if got := listenAddr(env(nil)); got != ":8080" {
		t.Errorf("default = %q, want :8080", got)
	}
	if got := listenAddr(env(map[string]string{"LISTEN_ADDR": "0.0.0.0:9000"})); got != "0.0.0.0:9000" {
		t.Errorf("override = %q", got)
	}
}

func TestLoadServeConfig(t *testing.T) {
	cfg, err := loadServeConfig(env(map[string]string{
		"APP_BASE_URL":    "https://resume.example:8443",
		"TRUSTED_PROXIES": "10.0.0.0/8, fd00::/8",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.baseURL.String(); got != "https://resume.example:8443" {
		t.Errorf("baseURL = %q", got)
	}
	want := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("fd00::/8")}
	if !slices.Equal(cfg.trustedProxies, want) {
		t.Errorf("trustedProxies = %v, want %v", cfg.trustedProxies, want)
	}
}

func TestLoadServeConfigTrustsNoProxyByDefault(t *testing.T) {
	cfg, err := loadServeConfig(env(map[string]string{"APP_BASE_URL": "http://localhost"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.trustedProxies) != 0 {
		t.Errorf("trustedProxies = %v, want empty", cfg.trustedProxies)
	}
}

func TestLoadServeConfigRejects(t *testing.T) {
	cases := map[string]map[string]string{
		"missing base URL":      {},
		"other scheme":          {"APP_BASE_URL": "ftp://host"},
		"no scheme":             {"APP_BASE_URL": "host:8080"},
		"no host":               {"APP_BASE_URL": "http://"},
		"port only":             {"APP_BASE_URL": "http://:8080"},
		"port out of range":     {"APP_BASE_URL": "http://host:70000"},
		"trailing slash":        {"APP_BASE_URL": "http://host/"},
		"path":                  {"APP_BASE_URL": "http://host/app"},
		"query":                 {"APP_BASE_URL": "http://host?a=1"},
		"empty query":           {"APP_BASE_URL": "http://host?"},
		"fragment":              {"APP_BASE_URL": "http://host#top"},
		"user info":             {"APP_BASE_URL": "http://me@host"},
		"proxy not a CIDR":      {"APP_BASE_URL": "http://host", "TRUSTED_PROXIES": "10.0.0.1"},
		"profile TTL over 365d": {"APP_BASE_URL": "http://host", "PROFILE_TOKEN_TTL": "8761h"},
		"profile TTL huge":      {"APP_BASE_URL": "http://host", "PROFILE_TOKEN_TTL": "100000h"},
		"profile TTL zero":      {"APP_BASE_URL": "http://host", "PROFILE_TOKEN_TTL": "0s"},
		"profile TTL negative":  {"APP_BASE_URL": "http://host", "PROFILE_TOKEN_TTL": "-1h"},
	}
	for name, values := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := loadServeConfig(env(values)); err == nil {
				t.Errorf("loadServeConfig(%v) succeeded, want error", values)
			}
		})
	}
}

func TestApplyMemoryLimit(t *testing.T) {
	previous := debug.SetMemoryLimit(math.MaxInt64)
	t.Cleanup(func() { debug.SetMemoryLimit(previous) })

	applyMemoryLimit(env(map[string]string{"GOMEMLIMIT": "1GiB"}))
	if got := debug.SetMemoryLimit(-1); got != math.MaxInt64 {
		t.Errorf("with GOMEMLIMIT set, limit changed to %d", got)
	}

	applyMemoryLimit(env(nil))
	if got := debug.SetMemoryLimit(-1); got != 100<<20 {
		t.Errorf("limit = %d, want 100 MiB", got)
	}
}

func TestStorageSettings(t *testing.T) {
	cfg, err := loadServeConfig(env(map[string]string{"APP_BASE_URL": "http://localhost"}))
	if err != nil {
		t.Fatal(err)
	}
	if want := (sqlite.Options{BusyTimeoutMS: 5000, Readers: 4}); cfg.dataDir != "/data" || cfg.database != want {
		t.Errorf("defaults = %q %+v", cfg.dataDir, cfg.database)
	}

	cfg, err = loadServeConfig(env(map[string]string{
		"APP_BASE_URL": "http://localhost", "DATA_DIR": "elsewhere", "DB_BUSY_TIMEOUT_MS": "0", "DB_READERS": "9",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if want := (sqlite.Options{BusyTimeoutMS: 0, Readers: 9}); cfg.dataDir != "elsewhere" || cfg.database != want {
		t.Errorf("overrides = %q %+v", cfg.dataDir, cfg.database)
	}

	if cfg.keepPreUpgrade != 5 {
		t.Errorf("keepPreUpgrade = %d, want the default 5", cfg.keepPreUpgrade)
	}

	for key, value := range map[string]string{
		"DB_BUSY_TIMEOUT_MS": "-1", "DB_READERS": "0", "BACKUP_KEEP_PRE_UPGRADE": "0",
		"LOGIN_RATE": "0", "SESSION_TTL": "0s", "COOKIE_SECURE": "maybe", "WRITE_RATE": "0", "IDEMPOTENCY_TTL": "0s",
	} {
		for _, bad := range []string{value, "many"} {
			_, err := loadServeConfig(env(map[string]string{"APP_BASE_URL": "http://localhost", key: bad}))
			if err == nil || !strings.Contains(err.Error(), key) {
				t.Errorf("%s=%q: err = %v", key, bad, err)
			}
		}
	}
}

func TestWriteSettings(t *testing.T) {
	cfg, err := loadServeConfig(env(map[string]string{"APP_BASE_URL": "http://localhost"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.writeRate != 60 || cfg.idempotencyTTL != 24*time.Hour {
		t.Errorf("defaults = %d, %s", cfg.writeRate, cfg.idempotencyTTL)
	}
	cfg, err = loadServeConfig(env(map[string]string{"APP_BASE_URL": "http://localhost", "WRITE_RATE": "5", "IDEMPOTENCY_TTL": "90m"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.writeRate != 5 || cfg.idempotencyTTL != 90*time.Minute {
		t.Errorf("overrides = %d, %s", cfg.writeRate, cfg.idempotencyTTL)
	}
}

func TestRenderSettings(t *testing.T) {
	cfg, err := loadServeConfig(env(map[string]string{"APP_BASE_URL": "http://localhost"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.render.Timeout != 5*time.Second || cfg.render.MemoryBytes != 512<<20 ||
		cfg.render.FontDir != "/usr/share/chitragupta/fonts" || cfg.render.CustomFontDir != "/fonts" ||
		cfg.render.Proxy != "http://127.0.0.1:9" {
		t.Errorf("render defaults = %+v", cfg.render)
	}

	cfg, err = loadServeConfig(env(map[string]string{"APP_BASE_URL": "http://localhost",
		"RENDER_TIMEOUT": "12s", "RENDER_MEM_MB": "768", "BUNDLED_FONTS_DIR": "/elsewhere",
		"CUSTOM_FONTS_DIR": "/custom-fonts"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.render.Timeout != 12*time.Second || cfg.render.MemoryBytes != 768<<20 ||
		cfg.render.FontDir != "/elsewhere" || cfg.render.CustomFontDir != "/custom-fonts" {
		t.Errorf("render overrides = %+v", cfg.render)
	}

	for key, value := range map[string]string{"RENDER_TIMEOUT": "0s", "RENDER_MEM_MB": "0"} {
		if _, err := loadServeConfig(env(map[string]string{"APP_BASE_URL": "http://localhost", key: value})); err == nil ||
			!strings.Contains(err.Error(), key) {
			t.Errorf("%s=%s: err = %v", key, value, err)
		}
	}
}

func TestExportSettings(t *testing.T) {
	cfg, err := loadServeConfig(env(map[string]string{"APP_BASE_URL": "http://localhost"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.renderRate != 30 || cfg.renderQueue != 8 || cfg.renderWorkers != 2 || cfg.linkTTL != 15*time.Minute {
		t.Errorf("defaults = %d %d %d %s", cfg.renderRate, cfg.renderQueue, cfg.renderWorkers, cfg.linkTTL)
	}
	cfg, err = loadServeConfig(env(map[string]string{"APP_BASE_URL": "http://localhost",
		"RENDER_RATE": "5", "RENDER_QUEUE": "3", "RENDER_WORKERS": "4", "LINK_TTL": "2m"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.renderRate != 5 || cfg.renderQueue != 3 || cfg.renderWorkers != 4 || cfg.linkTTL != 2*time.Minute {
		t.Errorf("overrides = %d %d %d %s", cfg.renderRate, cfg.renderQueue, cfg.renderWorkers, cfg.linkTTL)
	}
	for key, value := range map[string]string{
		"RENDER_RATE": "0", "RENDER_QUEUE": "-1", "RENDER_WORKERS": "0", "LINK_TTL": "0s", "LINK_TTL ": "x", "LINK_TTL  ": "500ms",
	} {
		key = strings.TrimSpace(key)
		if _, err := loadServeConfig(env(map[string]string{"APP_BASE_URL": "http://localhost", key: value})); err == nil ||
			!strings.Contains(err.Error(), key) {
			t.Errorf("%s=%s: err = %v", key, value, err)
		}
	}
}
