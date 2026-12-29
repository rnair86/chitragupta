package main

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/adapters/sqlite"
	"github.com/rnair86/chitragupta/backend/internal/adapters/typst"
	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
)

const (
	defaultMemoryLimit   = 100 << 20
	defaultFontDir       = "/usr/share/chitragupta/fonts"
	defaultCustomFontDir = "/fonts"
)

type serveConfig struct {
	baseURL         *url.URL
	trustedProxies  []netip.Prefix
	dataDir         string
	database        sqlite.Options
	keepPreUpgrade  int
	cookieSecure    bool
	sessionTTL      time.Duration
	profileTokenTTL time.Duration
	loginRate       int
	writeRate       int
	idempotencyTTL  time.Duration
	render          typst.Config // without the helper, which serve fills in
	renderRate      int
	renderQueue     int
	renderWorkers   int
	linkTTL         time.Duration
}

// listenAddr is separate from serveConfig because healthcheck needs it and must run without APP_BASE_URL.
func listenAddr(getenv func(string) string) string {
	if addr := getenv("LISTEN_ADDR"); addr != "" {
		return addr
	}
	return ":8080"
}

func loadServeConfig(getenv func(string) string) (serveConfig, error) {
	baseURL, err := parseBaseURL(getenv("APP_BASE_URL"))
	if err != nil {
		return serveConfig{}, fmt.Errorf("reading APP_BASE_URL: %w", err)
	}
	proxies, err := parseCIDRs(getenv("TRUSTED_PROXIES"))
	if err != nil {
		return serveConfig{}, fmt.Errorf("reading TRUSTED_PROXIES: %w", err)
	}
	busyTimeout, err := databaseBusyTimeout(getenv)
	if err != nil {
		return serveConfig{}, err
	}
	readers, err := intSetting(getenv, "DB_READERS", 4, 1)
	if err != nil {
		return serveConfig{}, err
	}
	keepPreUpgrade, err := intSetting(getenv, "BACKUP_KEEP_PRE_UPGRADE", 5, 1)
	if err != nil {
		return serveConfig{}, err
	}
	cookieSecure, err := boolSetting(getenv, "COOKIE_SECURE", false)
	if err != nil {
		return serveConfig{}, err
	}
	sessionTTL, err := durationSetting(getenv, "SESSION_TTL", app.DefaultSessionTTL)
	if err != nil {
		return serveConfig{}, err
	}
	profileTokenTTL, err := profileTokenTTLSetting(getenv)
	if err != nil {
		return serveConfig{}, err
	}
	loginRate, err := intSetting(getenv, "LOGIN_RATE", app.DefaultLoginRate, 1)
	if err != nil {
		return serveConfig{}, err
	}
	writeRate, err := intSetting(getenv, "WRITE_RATE", app.DefaultWriteRate, 1)
	if err != nil {
		return serveConfig{}, err
	}
	idempotencyTTL, err := durationSetting(getenv, "IDEMPOTENCY_TTL", app.DefaultIdempotencyTTL)
	if err != nil {
		return serveConfig{}, err
	}
	render, err := renderSettings(getenv)
	if err != nil {
		return serveConfig{}, err
	}
	renderRate, err := intSetting(getenv, "RENDER_RATE", app.DefaultRenderRate, 1)
	if err != nil {
		return serveConfig{}, err
	}
	renderQueue, err := intSetting(getenv, "RENDER_QUEUE", app.DefaultRenderQueue, 1)
	if err != nil {
		return serveConfig{}, err
	}
	renderWorkers, err := intSetting(getenv, "RENDER_WORKERS", app.DefaultRenderWorkers, 1)
	if err != nil {
		return serveConfig{}, err
	}
	linkTTL, err := durationSetting(getenv, "LINK_TTL", app.DefaultLinkTTL)
	if err != nil {
		return serveConfig{}, err
	}
	// Link expiry is whole seconds, so a shorter lifetime would expire a link as it is issued.
	if linkTTL < time.Second {
		return serveConfig{}, errors.New("reading LINK_TTL: must be at least 1s")
	}
	return serveConfig{
		render:          render,
		renderRate:      renderRate,
		renderQueue:     renderQueue,
		renderWorkers:   renderWorkers,
		linkTTL:         linkTTL,
		writeRate:       writeRate,
		idempotencyTTL:  idempotencyTTL,
		keepPreUpgrade:  keepPreUpgrade,
		baseURL:         baseURL,
		trustedProxies:  proxies,
		dataDir:         dataDirectory(getenv),
		database:        sqlite.Options{BusyTimeoutMS: busyTimeout, Readers: readers},
		cookieSecure:    cookieSecure,
		sessionTTL:      sessionTTL,
		profileTokenTTL: profileTokenTTL,
		loginRate:       loginRate,
	}, nil
}

func renderSettings(getenv func(string) string) (typst.Config, error) {
	timeout, err := durationSetting(getenv, "RENDER_TIMEOUT", typst.DefaultTimeout)
	if err != nil {
		return typst.Config{}, err
	}
	memoryMB, err := intSetting(getenv, "RENDER_MEM_MB", typst.DefaultMemoryBytes>>20, 1)
	if err != nil {
		return typst.Config{}, err
	}
	fonts := getenv("BUNDLED_FONTS_DIR")
	if fonts == "" {
		fonts = defaultFontDir
	}
	customFonts := getenv("CUSTOM_FONTS_DIR")
	if customFonts == "" {
		customFonts = defaultCustomFontDir
	}
	return typst.Config{
		FontDir: fonts, CustomFontDir: customFonts,
		Timeout: timeout, MemoryBytes: uint64(memoryMB) << 20, Proxy: typst.DefaultProxy,
	}, nil
}

func dataDirectory(getenv func(string) string) string {
	if dir := getenv("DATA_DIR"); dir != "" {
		return dir
	}
	return "/data"
}

func databaseBusyTimeout(getenv func(string) string) (int, error) {
	return intSetting(getenv, "DB_BUSY_TIMEOUT_MS", 5000, 0)
}

func intSetting(getenv func(string) string, key string, fallback, minimum int) (int, error) {
	raw := getenv(key)
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("reading %s: %w", key, err)
	}
	if value < minimum {
		return 0, fmt.Errorf("reading %s: must be at least %d", key, minimum)
	}
	return value, nil
}

func boolSetting(getenv func(string) string, key string, fallback bool) (bool, error) {
	raw := getenv(key)
	if raw == "" {
		return fallback, nil
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("reading %s: %w", key, err)
	}
	return value, nil
}

func durationSetting(getenv func(string) string, key string, fallback time.Duration) (time.Duration, error) {
	raw := getenv(key)
	if raw == "" {
		return fallback, nil
	}
	value, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("reading %s: %w", key, err)
	}
	if value <= 0 {
		return 0, fmt.Errorf("reading %s: must be positive", key)
	}
	return value, nil
}

func profileTokenTTLSetting(getenv func(string) string) (time.Duration, error) {
	value, err := durationSetting(getenv, "PROFILE_TOKEN_TTL", app.DefaultProfileTokenTTL)
	if err != nil {
		return 0, err
	}
	if value > domain.MaxTokenLifetime {
		return 0, fmt.Errorf("reading PROFILE_TOKEN_TTL: cannot exceed %s", domain.MaxTokenLifetime)
	}
	return value, nil
}

func parseBaseURL(raw string) (*url.URL, error) {
	if raw == "" {
		return nil, errors.New("required to serve")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("scheme must be http or https")
	}
	if u.Hostname() == "" {
		return nil, errors.New("host is missing")
	}
	if port := u.Port(); port != "" {
		if _, err := strconv.ParseUint(port, 10, 16); err != nil {
			return nil, fmt.Errorf("port: %w", err)
		}
	}
	// Anything beyond scheme and host (user info, path, query, fragment) makes the string differ.
	if !strings.EqualFold(raw, u.Scheme+"://"+u.Host) {
		return nil, errors.New("only scheme, host and optional port are allowed")
	}
	return u, nil
}

func parseCIDRs(raw string) ([]netip.Prefix, error) {
	var prefixes []netip.Prefix
	for item := range strings.SplitSeq(raw, ",") {
		if item = strings.TrimSpace(item); item == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(item)
		if err != nil {
			return nil, err
		}
		prefixes = append(prefixes, prefix)
	}
	return prefixes, nil
}

func applyMemoryLimit(getenv func(string) string) {
	if getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(defaultMemoryLimit)
	}
}
