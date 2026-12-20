package sqlite

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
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

func TestListAndGetProfileRevisions(t *testing.T) {
	ctx := t.Context()
	store := openTest(t, filepath.Join(t.TempDir(), "history.db"))
	base := time.Date(2026, 12, 17, 17, 55, 12, 450_000_000, time.UTC)
	userID, other, tokenID := domain.NewID(), domain.NewID(), domain.NewID()
	hash := strings.Repeat("a", 64)
	ids := map[int]string{}
	err := store.InTx(ctx, func(tx domain.Tx) error {
		for _, id := range []string{userID, other} {
			if err := tx.CreateUser(ctx, domain.User{ID: id, Username: "u" + id[len(id)-6:], PasswordHash: "h", Role: domain.RoleUser, CreatedAt: base}); err != nil {
				return err
			}
		}
		if err := tx.CreateAPIToken(ctx, domain.APIToken{ID: tokenID, UserID: userID, Name: "Resume Importer", TokenHash: "th", Scopes: []domain.TokenScope{domain.ScopeRead}, CreatedAt: base}); err != nil {
			return err
		}
		if err := tx.RevokeAPIToken(ctx, userID, tokenID, base); err != nil {
			return err
		}
		for v := 1; v <= 30; v++ {
			rev := domain.ProfileRevision{
				ID: domain.NewID(), UserID: userID, Version: v, SnapshotJSON: `{"basics":{},"sections":[],"snapshot_schema_version":1}`,
				SnapshotSchemaVersion: 1, ContentHash: hash, CreatedBy: "user", CreatedAt: base.Add(time.Duration(v) * time.Millisecond),
			}
			if v == 30 {
				rev.CreatedBy, rev.APITokenID, rev.ChangeSummary = "agent", &tokenID, "Imported 8 entries"
			}
			ids[v] = rev.ID
			if err := tx.CreateProfileRevision(ctx, rev); err != nil {
				return err
			}
		}
		// The other member's revision points at a token that is not theirs, and then at one that does not exist.
		for v, id := range []string{tokenID, domain.NewID()} {
			if err := tx.CreateProfileRevision(ctx, domain.ProfileRevision{
				ID: domain.NewID(), UserID: other, Version: v + 1, SnapshotJSON: `{}`, SnapshotSchemaVersion: 1, ContentHash: hash,
				CreatedBy: "agent", APITokenID: &id, CreatedAt: base,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	page1, err := store.ListProfileRevisions(ctx, userID, nil, 26)
	if err != nil {
		t.Fatal(err)
	}
	if got := summaryVersions(page1); !slices.Equal(got, descending(30, 5)) {
		t.Fatalf("page1 versions = %v, want 30 down to 5", got)
	}
	top := page1[0]
	if top.CreatedBy != "agent" || top.APITokenID == nil || *top.APITokenID != tokenID || top.TokenName == nil || *top.TokenName != "Resume Importer" {
		t.Errorf("agent row = %+v, want the revoked token's name", top)
	}
	if !top.CreatedAt.Equal(base.Add(30*time.Millisecond)) || top.CreatedAt.Nanosecond() != 480_000_000 {
		t.Errorf("created_at = %v, want millisecond precision kept", top.CreatedAt)
	}
	if page1[1].APITokenID != nil || page1[1].TokenName != nil {
		t.Errorf("user row = %+v, want null token fields", page1[1])
	}

	before := 6
	page2, err := store.ListProfileRevisions(ctx, userID, &before, 26)
	if err != nil {
		t.Fatal(err)
	}
	if got := summaryVersions(page2); !slices.Equal(got, descending(5, 1)) {
		t.Errorf("page2 versions = %v, want 5 down to 1", got)
	}
	foreign, err := store.ListProfileRevisions(ctx, other, nil, 26)
	if err != nil || len(foreign) != 2 || foreign[0].TokenName != nil || foreign[1].TokenName != nil || foreign[0].APITokenID == nil {
		t.Errorf("another member's token or a missing one: %+v, err %v, want the id kept and the name null", foreign, err)
	}
	none, err := store.ListProfileRevisions(ctx, domain.NewID(), nil, 26)
	if err != nil || none == nil || len(none) != 0 {
		t.Errorf("unknown member: %v, %v, want empty non-nil", none, err)
	}

	got, err := store.GetProfileRevision(ctx, userID, ids[30])
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != 30 || got.SnapshotSchemaVersion != 1 || got.SnapshotJSON == "" || got.TokenName == nil {
		t.Errorf("detail = %+v", got)
	}
	if _, err := store.GetProfileRevision(ctx, other, ids[30]); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("another member's revision: err = %v, want ErrNotFound", err)
	}
	if _, err := store.GetProfileRevision(ctx, userID, "not-a-uuid"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("malformed id: err = %v, want ErrNotFound", err)
	}
}

func TestListProfileRevisionsSeeksTheVersionRange(t *testing.T) {
	ctx := t.Context()
	store := openTest(t, filepath.Join(t.TempDir(), "plan.db"))
	for name, query := range map[string]string{"first page": listRevisionsFirstPage, "cursor page": listRevisionsBefore} {
		args := []any{"user"}
		if name == "cursor page" {
			args = append(args, 10)
		}
		args = append(args, 26)
		rows, err := store.readers.QueryContext(ctx, "EXPLAIN QUERY PLAN "+query, args...)
		if err != nil {
			t.Fatal(err)
		}
		var plan []string
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			plan = append(plan, detail)
		}
		rows.Close()
		joined := strings.Join(plan, " | ")
		if !strings.Contains(joined, "profile_revisions_user_version") && !strings.Contains(joined, "sqlite_autoindex_profile_revisions") {
			t.Errorf("%s plan = %s, want an index on (user_id, version)", name, joined)
		}
		if strings.Contains(joined, "SCAN pr") || strings.Contains(joined, "USE TEMP B-TREE FOR ORDER BY") {
			t.Errorf("%s plan = %s, want no full scan or sort", name, joined)
		}
		if name == "cursor page" && !strings.Contains(joined, "version<") {
			t.Errorf("cursor plan = %s, want the version bound in the index seek", joined)
		}
		t.Logf("%s: %s", name, joined)
	}
}

func summaryVersions(rows []domain.ProfileRevisionSummary) []int {
	out := make([]int, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Version)
	}
	return out
}

// descending returns from, from-1, ... to.
func descending(from, to int) []int {
	var out []int
	for v := from; v >= to; v-- {
		out = append(out, v)
	}
	return out
}

func TestProfileCheckpoints(t *testing.T) {
	ctx := t.Context()
	store := openTest(t, filepath.Join(t.TempDir(), "checkpoints.db"))
	now := time.Now().UTC().Truncate(time.Millisecond)
	userA, userB := domain.NewID(), domain.NewID()
	revA1, revA2, revB := domain.NewID(), domain.NewID(), domain.NewID()

	err := store.InTx(ctx, func(tx domain.Tx) error {
		for i, u := range []string{userA, userB} {
			if err := tx.CreateUser(ctx, domain.User{ID: u, Username: "u" + u[len(u)-6:], PasswordHash: "h", Role: domain.RoleUser, CreatedAt: now}); err != nil {
				return err
			}
			rids := map[int][]string{0: {revA1, revA2}, 1: {revB}}[i]
			for v, id := range rids {
				rev := domain.ProfileRevision{
					ID: id, UserID: u, Version: v + 1, SnapshotJSON: `{"basics":{}}`, SnapshotSchemaVersion: 1,
					ContentHash: strings.Repeat("a", 64), CreatedBy: "user", CreatedAt: now,
				}
				if err := tx.CreateProfileRevision(ctx, rev); err != nil {
					return err
				}
			}
		}
		for _, c := range []domain.ProfileCheckpoint{
			{RevisionID: revA1, Name: "zeta", CreatedAt: now},
			{RevisionID: revA1, Name: "alpha", CreatedAt: now},
			{RevisionID: revA1, Name: "first", CreatedAt: now.Add(-time.Second)},
			{RevisionID: revB, Name: "theirs", CreatedAt: now},
		} {
			if err := tx.CreateProfileCheckpoint(ctx, c); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		user, rev string
		want      int
		notFound  bool
	}{{userA, revA1, 3, false}, {userA, revA2, 0, false}, {userB, revA1, 0, true}, {userA, domain.NewID(), 0, true}} {
		n, err := store.CheckpointCountForRevision(ctx, tc.user, tc.rev)
		if tc.notFound != errors.Is(err, domain.ErrNotFound) || n != tc.want || (!tc.notFound && err != nil) {
			t.Errorf("count(%s) = %d, %v; want %d, notFound=%v", tc.rev, n, err, tc.want, tc.notFound)
		}
	}

	got, err := store.ProfileCheckpointsByRevisions(ctx, userA, []string{revA1, revA2, revB})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range got[revA1] {
		names = append(names, c.Name)
	}
	if want := []string{"first", "alpha", "zeta"}; !slices.Equal(names, want) {
		t.Errorf("checkpoint order = %v, want %v (created_at ASC, name ASC)", names, want)
	}
	if _, ok := got[revA2]; ok {
		t.Error("a revision without checkpoints must have no key")
	}
	if _, ok := got[revB]; ok {
		t.Error("another member's revision must not be returned")
	}
	if !got[revA1][0].CreatedAt.Equal(now.Add(-time.Second)) {
		t.Errorf("created_at = %v, want millisecond round trip", got[revA1][0].CreatedAt)
	}
	if empty, err := store.ProfileCheckpointsByRevisions(ctx, userA, nil); err != nil || len(empty) != 0 {
		t.Errorf("no ids: %v, %v", empty, err)
	}

	err = store.InTx(ctx, func(tx domain.Tx) error {
		return tx.CreateProfileCheckpoint(ctx, domain.ProfileCheckpoint{RevisionID: revA1, Name: "alpha", CreatedAt: now})
	})
	var coded *domain.Error
	if !errors.Is(err, domain.ErrConflict) || !errors.As(err, &coded) || coded.Code != "conflict" || len(coded.Details) != 1 || coded.Details[0].Field != "name" {
		t.Fatalf("duplicate name: err = %v, want ErrConflict with a coded conflict on field name", err)
	}

	// Deleting revisions first violates the foreign key; checkpoints go first and only for the member.
	if err := store.InTx(ctx, func(tx domain.Tx) error { return tx.DeleteUserProfileRevisions(ctx, userA) }); err == nil {
		t.Fatal("deleting revisions before their checkpoints must fail on the foreign key")
	}
	err = store.InTx(ctx, func(tx domain.Tx) error {
		if err := tx.DeleteUserProfileCheckpoints(ctx, userA); err != nil {
			return err
		}
		return tx.DeleteUserProfileRevisions(ctx, userA)
	})
	if err != nil {
		t.Fatal(err)
	}
	if left, _ := store.ProfileCheckpointsByRevisions(ctx, userB, []string{revB}); len(left[revB]) != 1 {
		t.Errorf("other member's checkpoints = %v, want intact", left)
	}
}
