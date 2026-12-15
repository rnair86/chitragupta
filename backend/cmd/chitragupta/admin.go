package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/adapters/argon2"
	"github.com/rnair86/chitragupta/backend/internal/adapters/sqlite"
	"github.com/rnair86/chitragupta/backend/internal/app"
	"github.com/rnair86/chitragupta/backend/internal/domain"
)

const maxStdinPasswordBytes = 4096

// adminSetPassword resets an account's password from stdin against an already-migrated database.
// It runs alongside a live server without taking the serve lock. The admin's reset is final; a
// member's reset is temporary and revokes every session.
func adminSetPassword(ctx context.Context, getenv func(string) string, username string, stdin io.Reader, stdout io.Writer) error {
	return adminWithPassword(ctx, getenv, username, stdin, func(application *app.App, password string) error {
		if err := application.SetPassword(ctx, username, password); err != nil {
			return err
		}
		_, err := fmt.Fprintf(stdout, "password updated for %s\n", username)
		return err
	})
}

// adminCreateUser creates a member whose temporary password is read from stdin. The member must
// change it at first sign-in.
func adminCreateUser(ctx context.Context, getenv func(string) string, username string, stdin io.Reader, stdout io.Writer) error {
	return adminWithPassword(ctx, getenv, username, stdin, func(application *app.App, password string) error {
		if _, err := application.CreateMember(ctx, username, password); err != nil {
			return err
		}
		_, err := fmt.Fprintf(stdout, "created %s; a password change is required at first sign-in\n", username)
		return err
	})
}

func adminWithPassword(ctx context.Context, getenv func(string) string, username string, stdin io.Reader, fn func(*app.App, string) error) error {
	password, err := readPasswordStdin(stdin)
	if err != nil {
		return err
	}
	if err := domain.ValidateUsername(username); err != nil {
		return err
	}
	if err := domain.ValidatePassword(password); err != nil {
		return err
	}

	busyTimeout, err := databaseBusyTimeout(getenv)
	if err != nil {
		return err
	}
	readers, err := intSetting(getenv, "DB_READERS", 4, 1)
	if err != nil {
		return err
	}
	store, err := sqlite.OpenCurrent(ctx, filepath.Join(dataDirectory(getenv), databaseFile), sqlite.Options{
		BusyTimeoutMS: busyTimeout,
		Readers:       readers,
	})
	if err != nil {
		return fmt.Errorf("opening storage: %w", err)
	}
	defer store.Close()

	if err := fn(app.New(store, argon2.New()), password); err != nil {
		return err
	}
	return nil
}

// readPasswordStdin reads a password from stdin, stripping at most one trailing line ending
// without trimming spaces.
func readPasswordStdin(r io.Reader) (string, error) {
	raw, err := io.ReadAll(io.LimitReader(r, maxStdinPasswordBytes+1))
	if err != nil {
		return "", fmt.Errorf("reading password from stdin: %w", err)
	}
	if len(raw) > maxStdinPasswordBytes {
		return "", fmt.Errorf("password input exceeds %d bytes: %w", maxStdinPasswordBytes, domain.ErrInvalidInput)
	}
	s := string(raw)
	s = strings.TrimSuffix(s, "\n")
	s = strings.TrimSuffix(s, "\r")
	if strings.ContainsAny(s, "\r\n") {
		// A browser password field drops line breaks, so such a password could never sign in there.
		return "", fmt.Errorf("password must be a single line: %w", domain.ErrInvalidInput)
	}
	return s, nil
}

// adminRotateSigningKey replaces the link signing key against a migrated database. A running
// server keeps its old key, so outstanding links stop working at its next start.
func adminRotateSigningKey(ctx context.Context, getenv func(string) string, stdout io.Writer) error {
	busyTimeout, err := databaseBusyTimeout(getenv)
	if err != nil {
		return err
	}
	store, err := sqlite.OpenCurrent(ctx, filepath.Join(dataDirectory(getenv), databaseFile), sqlite.Options{
		BusyTimeoutMS: busyTimeout,
		Readers:       1,
	})
	if err != nil {
		return fmt.Errorf("opening storage: %w", err)
	}
	defer store.Close()
	if err := app.New(store, nil).RotateSigningKey(ctx); err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, "signing key rotated; every outstanding download link stops working at the next server start")
	return err
}

type createTokenCLIOptions struct {
	username  string
	scopesCSV string
	name      string
	expires   string
	printOnly bool
}

func parseCreateTokenArgs(args []string) (createTokenCLIOptions, error) {
	if len(args) == 0 || args[0] == "" || strings.HasPrefix(args[0], "-") {
		return createTokenCLIOptions{}, errors.New("username must precede flags")
	}
	opts := createTokenCLIOptions{username: args[0]}
	fs := flag.NewFlagSet("admin create-token", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&opts.scopesCSV, "scopes", "", "comma-separated scopes")
	fs.StringVar(&opts.name, "name", "cli", "token label")
	fs.StringVar(&opts.expires, "expires", "", "token lifetime duration")
	fs.BoolVar(&opts.printOnly, "print", false, "print only the raw token to stdout")
	if err := fs.Parse(args[1:]); err != nil {
		return createTokenCLIOptions{}, err
	}
	if fs.NArg() != 0 {
		return createTokenCLIOptions{}, errors.New("unexpected positional arguments")
	}
	if strings.TrimSpace(opts.scopesCSV) == "" {
		return createTokenCLIOptions{}, errors.New("--scopes is required")
	}
	return opts, nil
}

// adminCreateToken issues a scoped API token for an existing member against a migrated database.
func adminCreateToken(ctx context.Context, getenv func(string) string, opts createTokenCLIOptions, stdout io.Writer) error {
	if err := domain.ValidateUsername(opts.username); err != nil {
		return err
	}
	profileTokenTTL, err := profileTokenTTLSetting(getenv)
	if err != nil {
		return err
	}
	var expiresIn *time.Duration
	if strings.TrimSpace(opts.expires) != "" {
		d, err := time.ParseDuration(strings.TrimSpace(opts.expires))
		if err != nil {
			return fmt.Errorf("parsing --expires: %w", err)
		}
		expiresIn = &d
	}
	rawScopes := splitCSVScopes(opts.scopesCSV)

	busyTimeout, err := databaseBusyTimeout(getenv)
	if err != nil {
		return err
	}
	readers, err := intSetting(getenv, "DB_READERS", 4, 1)
	if err != nil {
		return err
	}
	store, err := sqlite.OpenCurrent(ctx, filepath.Join(dataDirectory(getenv), databaseFile), sqlite.Options{
		BusyTimeoutMS: busyTimeout,
		Readers:       readers,
	})
	if err != nil {
		return fmt.Errorf("opening storage: %w", err)
	}
	defer store.Close()

	application := app.NewWithOptions(store, nil, app.Options{
		ProfileTokenTTL: profileTokenTTL,
	})
	tok, plaintext, err := application.CreateAPITokenByUsername(ctx, opts.username, app.CreateTokenInput{
		Name:      opts.name,
		Scopes:    rawScopes,
		ExpiresIn: expiresIn,
	})
	if err != nil {
		return err
	}
	if opts.printOnly {
		_, err = fmt.Fprintf(stdout, "%s\n", plaintext)
		return err
	}
	exp := "never"
	if tok.ExpiresAt != nil {
		exp = tok.ExpiresAt.UTC().Format(time.RFC3339)
	}
	scopeStrs := make([]string, len(tok.Scopes))
	for i, s := range tok.Scopes {
		scopeStrs[i] = string(s)
	}
	_, err = fmt.Fprintf(stdout, "created token %s (%s) scopes=%s expires=%s\n%s\n",
		tok.ID, tok.Name, strings.Join(scopeStrs, ","), exp, plaintext)
	return err
}

func splitCSVScopes(csv string) []string {
	parts := strings.Split(csv, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		out = append(out, strings.TrimSpace(p))
	}
	return out
}
