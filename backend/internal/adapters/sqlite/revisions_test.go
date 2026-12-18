package sqlite

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func TestBasicsAndRevisionCommitTogetherOrNotAtAll(t *testing.T) {
	ctx := t.Context()
	store := openTest(t, filepath.Join(t.TempDir(), "revisions.db"))
	now := time.Now().UTC().Truncate(time.Millisecond)
	userID, other := domain.NewID(), domain.NewID()
	rev := func(version int, hash string) domain.ProfileRevision {
		return domain.ProfileRevision{
			ID: domain.NewID(), UserID: userID, Version: version, SnapshotJSON: `{"basics":{}}`,
			SnapshotSchemaVersion: 1, ContentHash: hash, CreatedBy: "user", CreatedAt: now,
		}
	}

	err := store.InTx(ctx, func(tx domain.Tx) error {
		for _, id := range []string{userID, other} {
			if err := tx.CreateUser(ctx, domain.User{ID: id, Username: "u" + id[len(id)-6:], PasswordHash: "h", Role: domain.RoleUser, CreatedAt: now}); err != nil {
				return err
			}
		}
		if _, err := tx.LatestProfileRevision(ctx, userID); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("latest before any revision: err = %v, want ErrNotFound", err)
		}
		if err := tx.UpsertProfileBasics(ctx, domain.ProfileBasics{UserID: userID, Name: "First", Version: 1}); err != nil {
			return err
		}
		return tx.CreateProfileRevision(ctx, rev(1, strings.Repeat("a", 64)))
	})
	if err != nil {
		t.Fatal(err)
	}

	// The revision version is unique per user: a clash rolls back the basics written in the same transaction.
	err = store.InTx(ctx, func(tx domain.Tx) error {
		if err := tx.UpsertProfileBasics(ctx, domain.ProfileBasics{UserID: userID, Name: "Second", Version: 2}); err != nil {
			return err
		}
		return tx.CreateProfileRevision(ctx, rev(1, strings.Repeat("b", 64)))
	})
	if !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("duplicate revision version: err = %v, want ErrConflict", err)
	}
	basics, err := store.ProfileBasicsByUser(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	if basics.Name != "First" || basics.Version != 1 {
		t.Errorf("basics after rollback = %+v, want First at version 1", basics)
	}

	err = store.InTx(ctx, func(tx domain.Tx) error { return tx.CreateProfileRevision(ctx, rev(2, strings.Repeat("c", 64))) })
	if err != nil {
		t.Fatal(err)
	}
	latest, err := store.LatestProfileRevision(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	if latest.Version != 2 || latest.ContentHash != strings.Repeat("c", 64) || latest.CreatedBy != "user" || latest.APITokenID != nil ||
		!latest.CreatedAt.Equal(now) || latest.SnapshotSchemaVersion != 1 || latest.SnapshotJSON != `{"basics":{}}` {
		t.Errorf("latest = %+v", latest)
	}
	if _, err := store.LatestProfileRevision(ctx, other); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("another member's latest: err = %v, want ErrNotFound", err)
	}
}

func TestBasicsCustomNumbersReloadAsWritten(t *testing.T) {
	ctx := t.Context()
	store := openTest(t, filepath.Join(t.TempDir(), "custom.db"))
	userID := domain.NewID()
	custom := map[string]any{
		"tiny": json.Number("1e-400"),
		"big":  json.Number("9007199254740991"),
		"list": []any{json.Number("1.0"), "text", true, nil},
	}
	err := store.InTx(ctx, func(tx domain.Tx) error {
		if err := tx.CreateUser(ctx, domain.User{ID: userID, Username: "numbers", PasswordHash: "h", Role: domain.RoleUser, CreatedAt: time.Now()}); err != nil {
			return err
		}
		return tx.UpsertProfileBasics(ctx, domain.ProfileBasics{UserID: userID, Custom: custom, Version: 1})
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := store.ProfileBasicsByUser(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Custom, custom) {
		t.Errorf("custom reloaded as %#v, want %#v", got.Custom, custom)
	}
}

func TestStartingProfileAndFirstChangeNumberSequentiallyAndRollBackTogether(t *testing.T) {
	ctx := t.Context()
	store := openTest(t, filepath.Join(t.TempDir(), "starting.db"))
	now := time.Now().UTC().Truncate(time.Millisecond)
	userID := domain.NewID()
	rev := func(version int, hash, by, summary string) domain.ProfileRevision {
		return domain.ProfileRevision{
			ID: domain.NewID(), UserID: userID, Version: version, SnapshotJSON: `{"basics":{}}`,
			SnapshotSchemaVersion: 1, ContentHash: hash, CreatedBy: by, ChangeSummary: summary, CreatedAt: now,
		}
	}
	err := store.InTx(ctx, func(tx domain.Tx) error {
		return tx.CreateUser(ctx, domain.User{ID: userID, Username: "starting", PasswordHash: "h", Role: domain.RoleUser, CreatedAt: now})
	})
	if err != nil {
		t.Fatal(err)
	}

	// A failure after the starting revision is inserted leaves neither revision.
	err = store.InTx(ctx, func(tx domain.Tx) error {
		if err := tx.CreateProfileRevision(ctx, rev(1, strings.Repeat("a", 64), "system", "Starting profile")); err != nil {
			return err
		}
		return errors.New("second append failed")
	})
	if err == nil {
		t.Fatal("transaction succeeded")
	}
	if _, err := store.LatestProfileRevision(ctx, userID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("latest after rollback: err = %v, want ErrNotFound", err)
	}

	err = store.InTx(ctx, func(tx domain.Tx) error {
		if err := tx.CreateProfileRevision(ctx, rev(1, strings.Repeat("a", 64), "system", "Starting profile")); err != nil {
			return err
		}
		return tx.CreateProfileRevision(ctx, rev(2, strings.Repeat("b", 64), "user", ""))
	})
	if err != nil {
		t.Fatal(err)
	}
	latest, err := store.LatestProfileRevision(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	if latest.Version != 2 || latest.CreatedBy != "user" || latest.ChangeSummary != "" {
		t.Errorf("latest = %+v, want version 2 by user", latest)
	}
	var system string
	var summary string
	row := store.readers.QueryRowContext(ctx, `SELECT created_by, change_summary FROM profile_revisions WHERE user_id = ? AND version = 1`, userID)
	if err := row.Scan(&system, &summary); err != nil || system != "system" || summary != "Starting profile" {
		t.Errorf("starting revision = %q %q, %v", system, summary, err)
	}
}
