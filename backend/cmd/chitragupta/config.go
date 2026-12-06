package main

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"runtime/debug"
	"strconv"
	"strings"
)

const defaultMemoryLimit = 100 << 20

type serveConfig struct {
	baseURL        *url.URL
	trustedProxies []netip.Prefix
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
	return serveConfig{baseURL: baseURL, trustedProxies: proxies}, nil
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
