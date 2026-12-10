package sqlite

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func TestIdentitySchemaStrictAndIndexes(t *testing.T) {
	store := newStore(t)

	for _, table := range []string{"users", "sessions"} {
		var strict int
		if err := store.writer.QueryRow(`SELECT strict FROM pragma_table_list(?)`, table).Scan(&strict); err != nil || strict != 1 {
			t.Errorf("table %s strict = %d, %v, want 1", table, strict, err)
		}
	}

	for _, idx := range []string{"users_single_admin", "sessions_expires_at", "sessions_user_id"} {
		var count int
		if err := store.writer.QueryRow(`SELECT count(*) FROM sqlite_schema WHERE type = 'index' AND name = ?`, idx).Scan(&count); err != nil || count != 1 {
			t.Errorf("index %s count = %d, %v, want 1", idx, count, err)
		}
	}
}

func TestUsersCRUDAndConstraints(t *testing.T) {
	store := newStore(t)
	ctx := t.Context()

	has, err := store.HasAdmin(ctx)
	if err != nil || has {
		t.Fatalf("HasAdmin on empty DB = %v, %v, want false, nil", has, err)
	}

	now := time.Now().UTC().Truncate(time.Millisecond)
	admin := domain.User{
		ID:                 domain.NewID(),
		Username:           "admin",
		PasswordHash:       "$argon2id$v=19$m=19456,t=2,p=1$c2FsdA$aGFzaA",
		Role:               domain.RoleAdmin,
		MustChangePassword: false,
		CanEditTemplates:   false,
		CreatedAt:          now,
	}
	if err := store.InTx(ctx, func(tx domain.Tx) error {
		return tx.CreateUser(ctx, admin)
	}); err != nil {
		t.Fatalf("CreateUser(admin): %v", err)
	}

	has, err = store.HasAdmin(ctx)
	if err != nil || !has {
		t.Fatalf("HasAdmin after insert = %v, %v, want true, nil", has, err)
	}

	got, err := store.UserByUsername(ctx, "admin")
	if err != nil {
		t.Fatalf("UserByUsername: %v", err)
	}
	if got.ID != admin.ID || got.Username != admin.Username || got.PasswordHash != admin.PasswordHash || got.Role != domain.RoleAdmin || !got.CreatedAt.Equal(now) {
		t.Errorf("UserByUsername = %+v, want %+v", got, admin)
	}

	byID, err := store.UserByID(ctx, admin.ID)
	if err != nil || byID.Username != "admin" {
		t.Errorf("UserByID = %+v, %v", byID, err)
	}

	// Duplicate username returns ErrConflict.
	dupName := admin
	dupName.ID = domain.NewID()
	dupName.Role = domain.RoleUser
	err = store.InTx(ctx, func(tx domain.Tx) error { return tx.CreateUser(ctx, dupName) })
	if !errors.Is(err, domain.ErrConflict) {
		t.Errorf("CreateUser(duplicate username) = %v, want ErrConflict", err)
	}

	// Second admin returns ErrConflict via partial unique index.
	secondAdmin := admin
	secondAdmin.ID = domain.NewID()
	secondAdmin.Username = "admin2"
	err = store.InTx(ctx, func(tx domain.Tx) error { return tx.CreateUser(ctx, secondAdmin) })
	if !errors.Is(err, domain.ErrConflict) {
		t.Errorf("CreateUser(second admin) = %v, want ErrConflict", err)
	}

	// UpdateUserPassword updates hash and must_change_password.
	newHash := "$argon2id$v=19$m=19456,t=2,p=1$bmV3c2FsdA$bmV3aGFzaA"
	if err := store.InTx(ctx, func(tx domain.Tx) error {
		return tx.UpdateUserPassword(ctx, admin.ID, newHash, true)
	}); err != nil {
		t.Fatalf("UpdateUserPassword: %v", err)
	}
	updated, err := store.UserByID(ctx, admin.ID)
	if err != nil || updated.PasswordHash != newHash || !updated.MustChangePassword {
		t.Errorf("updated user = %+v, %v", updated, err)
	}

	// UpdateUserPassword for unknown ID returns ErrNotFound.
	err = store.InTx(ctx, func(tx domain.Tx) error {
		return tx.UpdateUserPassword(ctx, domain.NewID(), newHash, false)
	})
	if !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("UpdateUserPassword(unknown) = %v, want ErrNotFound", err)
	}

	// ListUsers returns ascending by created_at.
	member := domain.User{
		ID:                 domain.NewID(),
		Username:           "demo",
		PasswordHash:       newHash,
		Role:               domain.RoleUser,
		MustChangePassword: true,
		CreatedAt:          now.Add(time.Second),
	}
	if err := store.InTx(ctx, func(tx domain.Tx) error { return tx.CreateUser(ctx, member) }); err != nil {
		t.Fatal(err)
	}
	list, err := store.ListUsers(ctx)
	if err != nil || len(list) != 2 || list[0].Username != "admin" || list[1].Username != "demo" {
		t.Errorf("ListUsers = %+v, %v", list, err)
	}
}

func TestSessionsCRUDAndRevocation(t *testing.T) {
	store := newStore(t)
	ctx := t.Context()

	now := time.Now().UTC().Truncate(time.Millisecond)
	user := domain.User{
		ID:           domain.NewID(),
		Username:     "admin",
		PasswordHash: "$argon2id$v=19$m=19456,t=2,p=1$c2FsdA$aGFzaA",
		Role:         domain.RoleAdmin,
		CreatedAt:    now,
	}
	if err := store.InTx(ctx, func(tx domain.Tx) error { return tx.CreateUser(ctx, user) }); err != nil {
		t.Fatal(err)
	}

	s1 := domain.Session{
		ID:        domain.NewID(),
		UserID:    user.ID,
		TokenHash: "hash-1",
		ExpiresAt: now.Add(time.Hour),
		CreatedAt: now,
	}
	s2 := domain.Session{
		ID:        domain.NewID(),
		UserID:    user.ID,
		TokenHash: "hash-2",
		ExpiresAt: now.Add(-time.Minute), // expired
		CreatedAt: now,
	}
	if err := store.InTx(ctx, func(tx domain.Tx) error {
		if err := tx.CreateSession(ctx, s1); err != nil {
			return err
		}
		return tx.CreateSession(ctx, s2)
	}); err != nil {
		t.Fatal(err)
	}

	got, err := store.SessionByTokenHash(ctx, "hash-1")
	if err != nil || got.ID != s1.ID || !got.ExpiresAt.Equal(s1.ExpiresAt) {
		t.Fatalf("SessionByTokenHash = %+v, %v", got, err)
	}

	// DeleteExpiredSessions removes s2 only.
	var deleted int64
	if err := store.InTx(ctx, func(tx domain.Tx) error {
		var err error
		deleted, err = tx.DeleteExpiredSessions(ctx, now, 10)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if deleted != 1 {
		t.Errorf("DeleteExpiredSessions = %d, want 1", deleted)
	}
	if _, err := store.SessionByTokenHash(ctx, "hash-2"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("expired session still present: %v", err)
	}

	// UpdateSessionExpiry extends s1.
	later := now.Add(2 * time.Hour)
	if err := store.InTx(ctx, func(tx domain.Tx) error {
		return tx.UpdateSessionExpiry(ctx, s1.ID, later)
	}); err != nil {
		t.Fatal(err)
	}
	got, err = store.SessionByTokenHash(ctx, "hash-1")
	if err != nil || !got.ExpiresAt.Equal(later) {
		t.Errorf("updated session = %+v, %v", got, err)
	}

	// DeleteUserSessions removes remaining sessions.
	if err := store.InTx(ctx, func(tx domain.Tx) error {
		return tx.DeleteUserSessions(ctx, user.ID)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SessionByTokenHash(ctx, "hash-1"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("session survived DeleteUserSessions: %v", err)
	}
}

func TestOpenCurrentRejectsMismatchedSchemasWithoutModifyingFile(t *testing.T) {
	ctx := t.Context()

	t.Run("missing file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "missing.db")
		if _, err := OpenCurrent(ctx, path, testOptions); !errors.Is(err, ErrSchemaMismatch) {
			t.Errorf("OpenCurrent(missing) = %v, want ErrSchemaMismatch", err)
		}
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("OpenCurrent created missing file: %v", err)
		}
	})

	cases := map[string]struct {
		statements []string
		want       error
	}{
		"older version": {
			[]string{"PRAGMA application_id = 0x43484750", "CREATE TABLE system_settings (key TEXT PRIMARY KEY, value TEXT) STRICT", "PRAGMA user_version = 1"},
			ErrSchemaMismatch,
		},
		"newer version": {
			[]string{"PRAGMA application_id = 0x43484750", "CREATE TABLE system_settings (key TEXT PRIMARY KEY, value TEXT) STRICT", "PRAGMA user_version = 999"},
			ErrNewerSchema,
		},
		"foreign db": {
			[]string{"CREATE TABLE other (x TEXT)"},
			ErrForeignDatabase,
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "db")
			rawExec(t, path, tc.statements...)
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := OpenCurrent(ctx, path, testOptions); !errors.Is(err, tc.want) {
				t.Errorf("OpenCurrent(%s) = %v, want %v", name, err, tc.want)
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(before, after) {
				t.Errorf("OpenCurrent modified refused file (%v)", err)
			}
		})
	}

	t.Run("current version succeeds", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "current.db")
		s := openTest(t, path)
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		cur, err := OpenCurrent(ctx, path, testOptions)
		if err != nil {
			t.Fatalf("OpenCurrent(current) = %v", err)
		}
		defer cur.Close()
		if _, err := cur.Ready(ctx); err != nil {
			t.Errorf("Ready: %v", err)
		}

		// Simulate a concurrent schema upgrade after OpenCurrent; InTx must refuse before running fn.
		rawExec(t, path, "PRAGMA user_version = 999")
		called := false
		err = cur.InTx(ctx, func(domain.Tx) error {
			called = true
			return nil
		})
		if !errors.Is(err, ErrSchemaMismatch) || called {
			t.Errorf("InTx after concurrent upgrade = %v (called=%v), want ErrSchemaMismatch and not called", err, called)
		}
	})
}
