package app

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

type fakeHasher struct {
	hashCalls int
}

func (f *fakeHasher) Hash(_ context.Context, password string) (string, error) {
	f.hashCalls++
	return "phc:" + password, nil
}

func (f *fakeHasher) Verify(_ context.Context, password, encodedHash string) (bool, error) {
	return encodedHash == "phc:"+password, nil
}

type fakeStore struct {
	settings map[string]string
	users    map[string]domain.User
	sessions map[string]domain.Session
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		settings: make(map[string]string),
		users:    make(map[string]domain.User),
		sessions: make(map[string]domain.Session),
	}
}

func (s *fakeStore) Setting(_ context.Context, key string) (string, error) {
	v, ok := s.settings[key]
	if !ok {
		return "", domain.ErrNotFound
	}
	return v, nil
}

func (s *fakeStore) SetSetting(_ context.Context, key, value string) error {
	s.settings[key] = value
	return nil
}

func (s *fakeStore) DeleteSetting(_ context.Context, key string) error {
	delete(s.settings, key)
	return nil
}

func (s *fakeStore) UserByID(_ context.Context, id string) (domain.User, error) {
	u, ok := s.users[id]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return u, nil
}

func (s *fakeStore) UserByUsername(_ context.Context, username string) (domain.User, error) {
	for _, u := range s.users {
		if u.Username == username {
			return u, nil
		}
	}
	return domain.User{}, domain.ErrNotFound
}

func (s *fakeStore) HasAdmin(_ context.Context) (bool, error) {
	for _, u := range s.users {
		if u.Role == domain.RoleAdmin {
			return true, nil
		}
	}
	return false, nil
}

func (s *fakeStore) ListUsers(_ context.Context) ([]domain.User, error) {
	out := make([]domain.User, 0, len(s.users))
	for _, u := range s.users {
		out = append(out, u)
	}
	return out, nil
}

func (s *fakeStore) CreateUser(_ context.Context, u domain.User) error {
	for _, existing := range s.users {
		if existing.Username == u.Username {
			return domain.ErrConflict
		}
		if u.Role == domain.RoleAdmin && existing.Role == domain.RoleAdmin {
			return domain.ErrConflict
		}
	}
	s.users[u.ID] = u
	return nil
}

func (s *fakeStore) UpdateUserPassword(_ context.Context, userID, passwordHash string, mustChangePassword bool) error {
	u, ok := s.users[userID]
	if !ok {
		return domain.ErrNotFound
	}
	u.PasswordHash = passwordHash
	u.MustChangePassword = mustChangePassword
	s.users[userID] = u
	return nil
}

func (s *fakeStore) SessionByTokenHash(_ context.Context, tokenHash string) (domain.Session, error) {
	for _, sess := range s.sessions {
		if sess.TokenHash == tokenHash {
			return sess, nil
		}
	}
	return domain.Session{}, domain.ErrNotFound
}

func (s *fakeStore) CreateSession(_ context.Context, sess domain.Session) error {
	s.sessions[sess.ID] = sess
	return nil
}

func (s *fakeStore) UpdateSessionExpiry(_ context.Context, sessionID string, expiresAt time.Time) error {
	sess, ok := s.sessions[sessionID]
	if !ok {
		return domain.ErrNotFound
	}
	sess.ExpiresAt = expiresAt
	s.sessions[sessionID] = sess
	return nil
}

func (s *fakeStore) DeleteSession(_ context.Context, sessionID string) error {
	delete(s.sessions, sessionID)
	return nil
}

func (s *fakeStore) DeleteUserSessions(_ context.Context, userID string) error {
	for id, sess := range s.sessions {
		if sess.UserID == userID {
			delete(s.sessions, id)
		}
	}
	return nil
}

func (s *fakeStore) DeleteOtherUserSessions(_ context.Context, userID, keepSessionID string) error {
	for id, sess := range s.sessions {
		if sess.UserID == userID && id != keepSessionID {
			delete(s.sessions, id)
		}
	}
	return nil
}

func (s *fakeStore) DeleteExpiredSessions(_ context.Context, now time.Time, limit int) (int64, error) {
	var deleted int64
	for id, sess := range s.sessions {
		if int(deleted) >= limit {
			break
		}
		if !sess.ExpiresAt.After(now) {
			delete(s.sessions, id)
			deleted++
		}
	}
	return deleted, nil
}

func (s *fakeStore) InTx(_ context.Context, fn func(domain.Tx) error) error {
	tx := &fakeStore{
		settings: maps.Clone(s.settings),
		users:    maps.Clone(s.users),
		sessions: maps.Clone(s.sessions),
	}
	if err := fn(tx); err != nil {
		return err
	}
	s.settings = tx.settings
	s.users = tx.users
	s.sessions = tx.sessions
	return nil
}

func TestBootstrapAdminCreatesOnceAndIgnoresLaterEnv(t *testing.T) {
	store := newFakeStore()
	hasher := &fakeHasher{}
	application := New(store, hasher)
	ctx := t.Context()

	createdUser, created, err := application.BootstrapAdmin(ctx, func() (string, string) {
		return "admin", "initial-secret-pass"
	})
	if err != nil || !created || createdUser != "admin" {
		t.Fatalf("BootstrapAdmin(fresh) = %q, %v, %v, want admin, true, nil", createdUser, created, err)
	}
	if len(store.users) != 1 {
		t.Fatalf("user count = %d, want 1", len(store.users))
	}
	u, err := store.UserByUsername(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if u.ID == "" || u.Role != domain.RoleAdmin || u.MustChangePassword || u.PasswordHash != "phc:initial-secret-pass" {
		t.Errorf("unexpected admin user: %+v", u)
	}

	// Second call must not invoke credentials callback, hash, or overwrite.
	callsBefore := hasher.hashCalls
	credCalls := 0
	for range 3 {
		user, created, err := application.BootstrapAdmin(ctx, func() (string, string) {
			credCalls++
			return "other", "different-secret-pass"
		})
		if err != nil || created || user != "" {
			t.Errorf("BootstrapAdmin(existing) = %q, %v, %v, want \"\", false, nil", user, created, err)
		}
	}
	if credCalls != 0 {
		t.Errorf("credentials callback was called %d times after admin existed", credCalls)
	}
	if hasher.hashCalls != callsBefore {
		t.Errorf("hasher was called %d extra times after admin existed", hasher.hashCalls-callsBefore)
	}
	after, _ := store.UserByUsername(ctx, "admin")
	if after.PasswordHash != "phc:initial-secret-pass" {
		t.Errorf("admin password hash changed to %q", after.PasswordHash)
	}
}

func TestBootstrapAdminRejectsMissingOrInvalidInputs(t *testing.T) {
	cases := map[string][2]string{
		"missing both":     {"", ""},
		"missing username": {"", "valid-password-123"},
		"missing password": {"admin", ""},
		"bad username":     {"Admin", "valid-password-123"},
		"short password":   {"admin", "too-short"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			store := newFakeStore()
			application := New(store, &fakeHasher{})
			_, created, err := application.BootstrapAdmin(t.Context(), func() (string, string) {
				return tc[0], tc[1]
			})
			if !errors.Is(err, domain.ErrInvalidInput) || created {
				t.Errorf("BootstrapAdmin = %v, %v, want false, ErrInvalidInput", created, err)
			}
			if len(store.users) != 0 {
				t.Errorf("partial account created: %+v", store.users)
			}
		})
	}
}

func TestRecoverAdminPassword(t *testing.T) {
	store := newFakeStore()
	hasher := &fakeHasher{}
	application := New(store, hasher)
	ctx := t.Context()

	if _, _, err := application.BootstrapAdmin(ctx, func() (string, string) {
		return "admin", "initial-secret-pass"
	}); err != nil {
		t.Fatal(err)
	}
	admin, _ := store.UserByUsername(ctx, "admin")
	// Seed a session and must_change_password=true to verify recovery clears both.
	_ = store.UpdateUserPassword(ctx, admin.ID, admin.PasswordHash, true)
	_ = store.CreateSession(ctx, domain.Session{
		ID: domain.NewID(), UserID: admin.ID, TokenHash: "tok1",
		ExpiresAt: time.Now().Add(time.Hour), CreatedAt: time.Now(),
	})

	if err := application.RecoverAdminPassword(ctx, "admin", "recovered-secret-pass"); err != nil {
		t.Fatalf("RecoverAdminPassword: %v", err)
	}
	updated, _ := store.UserByUsername(ctx, "admin")
	if updated.PasswordHash != "phc:recovered-secret-pass" || updated.MustChangePassword {
		t.Errorf("unexpected recovered admin: %+v", updated)
	}
	if len(store.sessions) != 0 {
		t.Errorf("sessions were not revoked: %+v", store.sessions)
	}

	// Non-admin user is rejected without modifying identity.
	member := domain.User{
		ID: domain.NewID(), Username: "demo", PasswordHash: "phc:member-pass-123",
		Role: domain.RoleUser, CreatedAt: time.Now(),
	}
	_ = store.CreateUser(ctx, member)
	if err := application.RecoverAdminPassword(ctx, "demo", "new-member-pass-123"); !errors.Is(err, domain.ErrForbidden) {
		t.Errorf("RecoverAdminPassword(member) = %v, want ErrForbidden", err)
	}
	memberAfter, _ := store.UserByUsername(ctx, "demo")
	if memberAfter.PasswordHash != "phc:member-pass-123" {
		t.Errorf("member password changed on rejected recovery")
	}

	// Invalid inputs and unknown user fail without modifying admin.
	if err := application.RecoverAdminPassword(ctx, "BadUser", "recovered-secret-pass"); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("bad username = %v, want ErrInvalidInput", err)
	}
	if err := application.RecoverAdminPassword(ctx, "admin", "short"); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("short password = %v, want ErrInvalidInput", err)
	}
	if err := application.RecoverAdminPassword(ctx, "nobody", "recovered-secret-pass"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("unknown user = %v, want ErrNotFound", err)
	}
	adminAfter, _ := store.UserByUsername(ctx, "admin")
	if !strings.EqualFold(adminAfter.PasswordHash, "phc:recovered-secret-pass") {
		t.Errorf("admin hash changed after failed calls: %q", adminAfter.PasswordHash)
	}
}
