package app

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// revisionsFor returns what crossed the store port for one user, oldest first.
func (s *fakeStore) revisionsFor(userID string) []domain.ProfileRevision {
	var out []domain.ProfileRevision
	for _, r := range s.profileRevisions {
		if r.UserID == userID {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b domain.ProfileRevision) int { return cmp.Compare(a.Version, b.Version) })
	return out
}

// memberSession returns a browser session for userID, adding one when the test has none.
func memberSession(store *fakeStore, userID string) domain.Session {
	for _, s := range store.sessions {
		if s.UserID == userID {
			return s
		}
	}
	return addSession(store, userID, "session-"+userID)
}

// activateMember clears the first-sign-in password gate and gives the member a session, as
// after they changed their temporary password. Tests that exercise the gate set it again.
func activateMember(store *fakeStore, userID string) domain.Session {
	user := store.users[userID]
	user.MustChangePassword = false
	store.users[userID] = user
	return memberSession(store, userID)
}

func newMember(t *testing.T) (*App, *fakeStore, string) {
	t.Helper()
	store := newFakeStore()
	svc := New(store, &fakeHasher{store: store})
	user, err := svc.CreateMember(t.Context(), "basicsmember", "temporary-password-12")
	if err != nil {
		t.Fatal(err)
	}
	activateMember(store, user.ID)
	return svc, store, user.ID
}

type sessionDenial struct {
	name     string
	mutate   func(store *fakeStore, userID string, session domain.Session)
	setClock func(app *App, session domain.Session)
	want     func(t *testing.T, err error)
}

func mustChangeError(t *testing.T, err error) {
	t.Helper()
	var coded *domain.Error
	if !errors.As(err, &coded) || coded.Code != "forbidden" ||
		coded.Message != "Change your password to continue" ||
		len(coded.Details) != 1 ||
		coded.Details[0].Field != "must_change_password" ||
		coded.Details[0].Message != "A new password is required" {
		t.Fatalf("error = %#v, want the must_change_password forbidden gate", err)
	}
}

func unauthorizedError(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("error = %v, want ErrUnauthorized", err)
	}
}

func forbiddenRoleError(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("error = %v, want ErrForbidden", err)
	}
}

func mutateDeletedSession(store *fakeStore, _ string, session domain.Session) {
	delete(store.sessions, session.ID)
}

func mutateExpiredSession(store *fakeStore, _ string, session domain.Session) {
	s := store.sessions[session.ID]
	s.ExpiresAt = time.Now().UTC().Add(-time.Minute)
	store.sessions[session.ID] = s
}

func mutateRemovedAccount(store *fakeStore, userID string, _ domain.Session) {
	delete(store.users, userID)
}

func mutateDisabledAccount(store *fakeStore, userID string, _ domain.Session) {
	u := store.users[userID]
	at := time.Now().UTC()
	u.DisabledAt = &at
	store.users[userID] = u
}

func mutateMustChangePassword(store *fakeStore, userID string, _ domain.Session) {
	u := store.users[userID]
	u.MustChangePassword = true
	store.users[userID] = u
}

func mutateNonUserRole(store *fakeStore, userID string, _ domain.Session) {
	u := store.users[userID]
	u.Role = domain.RoleAdmin
	store.users[userID] = u
}

// sessionDenialCases are the credential changes that must stop a write inside its transaction,
// including combinations that prove the check order (401 before gate before role).
func sessionDenialCases() []sessionDenial {
	return []sessionDenial{
		{name: "deleted session", mutate: mutateDeletedSession, want: unauthorizedError},
		{name: "expired session", mutate: mutateExpiredSession, want: unauthorizedError},
		{name: "session at its exact expiry instant", mutate: func(*fakeStore, string, domain.Session) {},
			setClock: func(app *App, session domain.Session) {
				app.now = func() time.Time { return session.ExpiresAt }
			}, want: unauthorizedError},
		{name: "removed account", mutate: mutateRemovedAccount, want: unauthorizedError},
		{name: "disabled account", mutate: mutateDisabledAccount, want: unauthorizedError},
		{name: "must change password", mutate: mutateMustChangePassword, want: mustChangeError},
		{name: "admin role", mutate: mutateNonUserRole, want: forbiddenRoleError},
		{name: "deleted session wins over account state and role", mutate: func(store *fakeStore, userID string, session domain.Session) {
			mutateDeletedSession(store, userID, session)
			mutateDisabledAccount(store, userID, session)
			mutateMustChangePassword(store, userID, session)
			mutateNonUserRole(store, userID, session)
		}, want: unauthorizedError},
		{name: "expired session wins over the gate", mutate: func(store *fakeStore, userID string, session domain.Session) {
			mutateExpiredSession(store, userID, session)
			mutateMustChangePassword(store, userID, session)
		}, want: unauthorizedError},
		{name: "disabled account wins over the gate", mutate: func(store *fakeStore, userID string, session domain.Session) {
			mutateDisabledAccount(store, userID, session)
			mutateMustChangePassword(store, userID, session)
		}, want: unauthorizedError},
		{name: "removed account wins over the gate", mutate: func(store *fakeStore, userID string, session domain.Session) {
			mutateMustChangePassword(store, userID, session)
			mutateRemovedAccount(store, userID, session)
		}, want: unauthorizedError},
		{name: "gate wins over the role", mutate: func(store *fakeStore, userID string, session domain.Session) {
			mutateMustChangePassword(store, userID, session)
			mutateNonUserRole(store, userID, session)
		}, want: mustChangeError},
	}
}

func TestSaveProfileBasicsRechecksTheSessionInsideTheTransaction(t *testing.T) {
	for _, tc := range sessionDenialCases() {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			svc, store, userID := newMember(t)
			session := memberSession(store, userID)
			if tc.setClock != nil {
				tc.setClock(svc, session)
			}
			tc.mutate(store, userID, session)

			// A stale expected_version would be a conflict if the target were read first.
			saved, err := svc.SaveProfileBasics(ctx, session, basicsInput(9, "Blocked Save"))
			tc.want(t, err)
			if saved.Version != 0 || saved.Name != "" || saved.UserID != "" {
				t.Errorf("saved = %+v, want zero value", saved)
			}
			if _, ok := store.profileBasics[userID]; ok {
				t.Error("basics were written by a refused save")
			}
			if n := len(store.revisionsFor(userID)); n != 0 {
				t.Errorf("revisions = %d, want 0", n)
			}
		})
	}
}

// Seed writes use a session-less path reserved for the seed command; they still write basics and
// revisions through the same core.
func TestSaveSeedProfileBasicsNeedsNoSession(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	saved, err := svc.SaveSeedProfileBasics(ctx, userID, basicsInput(0, "Seed Name"))
	if err != nil {
		t.Fatal(err)
	}
	if saved.Version != 1 || saved.Name != "Seed Name" || store.profileBasics[userID].Name != "Seed Name" {
		t.Errorf("saved = %+v, stored = %+v", saved, store.profileBasics[userID])
	}
}

func basicsInput(expected int, name string) BasicsInput {
	return BasicsInput{
		ExpectedVersion: expected,
		Name:            name,
		Title:           "Data Engineer",
		Email:           "jordan@example.com",
		Location:        domain.Location{City: "Springfield", CountryCode: "US"},
		Links:           []domain.Link{{Label: "Portfolio", URL: "https://example.com/jordan"}},
		Custom:          json.RawMessage(`{}`),
	}
}

func TestSaveBasicsFirstSaveWritesVersionOneAndTheStartingProfilePlusOneRevision(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)

	saved, err := svc.SaveProfileBasics(ctx, memberSession(store, userID), basicsInput(0, "Jordan Example"))
	if err != nil {
		t.Fatal(err)
	}
	if saved.Version != 1 || saved.Name != "Jordan Example" {
		t.Errorf("saved = %+v, want version 1 with the name", saved)
	}

	profile, err := svc.GetProfile(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	if profile.Basics.Name != "Jordan Example" || profile.Basics.Version != 1 {
		t.Errorf("reload basics = %+v", profile.Basics)
	}

	revs := store.revisionsFor(userID)
	if len(revs) != 2 {
		t.Fatalf("revisions = %d, want 2 (starting profile and the change)", len(revs))
	}
	start := revs[0]
	if start.Version != 1 || start.CreatedBy != "system" || start.ChangeSummary != "Starting profile" || start.APITokenID != nil ||
		strings.Contains(start.SnapshotJSON, "Jordan Example") || !strings.Contains(start.SnapshotJSON, `"slug":"work"`) {
		t.Errorf("starting revision = %+v", start)
	}
	r := revs[1]
	sum := sha256.Sum256([]byte(r.SnapshotJSON))
	if r.Version != 2 || r.CreatedBy != "user" || r.ChangeSummary != "" || r.SnapshotSchemaVersion != 1 || r.APITokenID != nil ||
		r.ContentHash != hex.EncodeToString(sum[:]) || r.ID == "" || r.CreatedAt.IsZero() {
		t.Errorf("revision = %+v", r)
	}
	if !strings.Contains(r.SnapshotJSON, `"name":"Jordan Example"`) || !strings.Contains(r.SnapshotJSON, `"slug":"work"`) {
		t.Errorf("snapshot does not hold the saved profile: %s", r.SnapshotJSON)
	}
}

func TestSaveBasicsEqualContentIsANoOp(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	if _, err := svc.SaveProfileBasics(ctx, memberSession(store, userID), basicsInput(0, "Jordan Example")); err != nil {
		t.Fatal(err)
	}

	again, err := svc.SaveProfileBasics(ctx, memberSession(store, userID), basicsInput(1, "Jordan Example"))
	if err != nil {
		t.Fatal(err)
	}
	if again.Version != 1 {
		t.Errorf("no-op save reported version %d, want 1", again.Version)
	}
	if got := store.profileBasics[userID].Version; got != 1 {
		t.Errorf("stored version = %d, want 1", got)
	}
	if n := len(store.revisionsFor(userID)); n != 2 {
		t.Errorf("revisions = %d, want 2", n)
	}
}

func TestSaveBasicsChangeAppendsTheNextRevision(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	for i, name := range []string{"Jordan Example", "Jordan Q. Example", "Jordan Example"} {
		saved, err := svc.SaveProfileBasics(ctx, memberSession(store, userID), basicsInput(i, name))
		if err != nil {
			t.Fatal(err)
		}
		if saved.Version != i+1 {
			t.Errorf("save %d version = %d, want %d", i, saved.Version, i+1)
		}
	}
	revs := store.revisionsFor(userID)
	if len(revs) != 4 {
		t.Fatalf("revisions = %d, want 4 (starting profile and three changes)", len(revs))
	}
	for i, r := range revs {
		if r.Version != i+1 {
			t.Errorf("revision %d version = %d", i, r.Version)
		}
	}
	if revs[1].ContentHash != revs[3].ContentHash || revs[1].ContentHash == revs[2].ContentHash || revs[0].ContentHash == revs[1].ContentHash {
		t.Error("revision hashes do not follow the content")
	}
}

func TestSaveBasicsStaleVersionConflictsAndWritesNothing(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	if _, err := svc.SaveProfileBasics(ctx, memberSession(store, userID), basicsInput(0, "Jordan Example")); err != nil {
		t.Fatal(err)
	}

	for _, stale := range []int{0, 2} {
		_, err := svc.SaveProfileBasics(ctx, memberSession(store, userID), basicsInput(stale, "Someone Else"))
		if !errors.Is(err, domain.ErrConflict) {
			t.Fatalf("expected_version %d: err = %v, want ErrConflict", stale, err)
		}
		var de *domain.Error
		if !errors.As(err, &de) || de.Code != "conflict" || len(de.Details) != 1 || de.Details[0].Field != "expected_version" {
			t.Errorf("expected_version %d: err = %#v, want a conflict on field expected_version", stale, err)
		}
	}
	if b := store.profileBasics[userID]; b.Name != "Jordan Example" || b.Version != 1 {
		t.Errorf("basics changed: %+v", b)
	}
	if n := len(store.revisionsFor(userID)); n != 2 {
		t.Errorf("revisions = %d, want 2", n)
	}
}

// failingRevisions makes the revision append fail inside the transaction.
type failingRevisions struct{ *fakeStore }

func (f failingRevisions) InTx(ctx context.Context, fn func(domain.Tx) error) error {
	return f.fakeStore.InTx(ctx, func(tx domain.Tx) error { return fn(failingRevisionTx{tx}) })
}

type failingRevisionTx struct{ domain.Tx }

func (failingRevisionTx) CreateProfileRevision(context.Context, domain.ProfileRevision) error {
	return errors.New("disk full")
}

func TestSaveBasicsFailedRevisionAppendCommitsNothing(t *testing.T) {
	ctx := t.Context()
	_, store, userID := newMember(t)
	svc := New(failingRevisions{store}, &fakeHasher{store: store})

	if _, err := svc.SaveProfileBasics(ctx, memberSession(store, userID), basicsInput(0, "Jordan Example")); err == nil {
		t.Fatal("save succeeded although the revision append failed")
	}
	if _, ok := store.profileBasics[userID]; ok {
		t.Error("basics were committed although the revision append failed")
	}
	if n := len(store.revisionsFor(userID)); n != 0 {
		t.Errorf("revisions = %d, want 0", n)
	}
}

func TestSaveBasicsNormalizesInput(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	in := BasicsInput{
		Name:     "  Jordan Example \t",
		Title:    " Data Engineer ",
		Email:    " jordan@example.com ",
		Phone:    " +1 555 0100 ",
		Location: domain.Location{City: " Springfield ", Region: " IL ", CountryCode: " us "},
		Links:    []domain.Link{{Label: " Portfolio ", URL: " https://example.com/jordan "}},
		SummaryVariants: []domain.SummaryVariant{
			{Name: " Default ", Headline: " Builds pipelines ", Summary: "\r\n  First paragraph.\r\n\r\nSecond paragraph.  \r\n"},
		},
		Custom: json.RawMessage(`{"seeking": "Senior roles", "monogram": "JE"}`),
	}
	saved, err := svc.SaveProfileBasics(ctx, memberSession(store, userID), in)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Name != "Jordan Example" || saved.Title != "Data Engineer" || saved.Email != "jordan@example.com" || saved.Phone != "+1 555 0100" {
		t.Errorf("single-line fields not trimmed: %+v", saved)
	}
	if saved.Location != (domain.Location{City: "Springfield", Region: "IL", CountryCode: "US"}) {
		t.Errorf("location = %+v", saved.Location)
	}
	if saved.Links[0] != (domain.Link{Label: "Portfolio", URL: "https://example.com/jordan"}) {
		t.Errorf("link = %+v", saved.Links[0])
	}
	v := saved.SummaryVariants[0]
	if v.Name != "Default" || v.Headline != "Builds pipelines" || v.Summary != "First paragraph.\n\nSecond paragraph." {
		t.Errorf("variant = %q", v)
	}
	if len(v.ID) != 36 || v.ID[14] != '7' {
		t.Errorf("variant id %q is not a UUIDv7", v.ID)
	}
}

func TestSaveBasicsRejectsInvalidInput(t *testing.T) {
	long := func(n int) string { return strings.Repeat("a", n) }
	variant := domain.SummaryVariant{Name: "Default", Summary: "Text."}
	cases := []struct {
		name  string
		edit  func(*BasicsInput)
		field string
		index int // -1 when the detail has no index
	}{
		{"name too long", func(in *BasicsInput) { in.Name = long(201) }, "name", -1},
		{"title too long", func(in *BasicsInput) { in.Title = long(201) }, "title", -1},
		{"email too long", func(in *BasicsInput) { in.Email = long(250) + "@x.io" }, "email", -1},
		{"email without at", func(in *BasicsInput) { in.Email = "jordan.example.com" }, "email", -1},
		{"email with two ats", func(in *BasicsInput) { in.Email = "a@b@c" }, "email", -1},
		{"email empty side", func(in *BasicsInput) { in.Email = "@example.com" }, "email", -1},
		{"phone too long", func(in *BasicsInput) { in.Phone = long(51) }, "phone", -1},
		{"name on two lines", func(in *BasicsInput) { in.Name = "Jordan\nExample" }, "name", -1},
		{"city too long", func(in *BasicsInput) { in.Location.City = long(201) }, "location.city", -1},
		{"country code shape", func(in *BasicsInput) { in.Location.CountryCode = "USA" }, "location.countryCode", -1},
		{"too many links", func(in *BasicsInput) {
			in.Links = slices.Repeat([]domain.Link{{Label: "L", URL: "https://example.com"}}, 21)
		}, "links", -1},
		{"link label empty", func(in *BasicsInput) { in.Links[0].Label = "  " }, "links.label", 0},
		{"link url relative", func(in *BasicsInput) {
			in.Links = append(in.Links, domain.Link{Label: "Home", URL: "/jordan"})
		}, "links.url", 1},
		{"link url scheme", func(in *BasicsInput) { in.Links[0].URL = "javascript:alert(1)" }, "links.url", 0},
		{"too many variants", func(in *BasicsInput) { in.SummaryVariants = slices.Repeat([]domain.SummaryVariant{variant}, 21) }, "summary_variants", -1},
		{"variant name empty", func(in *BasicsInput) {
			in.SummaryVariants = []domain.SummaryVariant{{Name: " ", Summary: "Text."}}
		}, "summary_variants.name", 0},
		{"variant summary empty", func(in *BasicsInput) {
			in.SummaryVariants = []domain.SummaryVariant{variant, {Name: "Other", Summary: " \r\n "}}
		}, "summary_variants.summary", 1},
		{"variant summary too long", func(in *BasicsInput) {
			in.SummaryVariants = []domain.SummaryVariant{{Name: "Default", Summary: long(10_001)}}
		}, "summary_variants.summary", 0},
		{"variant headline too long", func(in *BasicsInput) {
			in.SummaryVariants = []domain.SummaryVariant{{Name: "Default", Headline: long(201), Summary: "Text."}}
		}, "summary_variants.headline", 0},
		{"variant id not a uuid", func(in *BasicsInput) {
			in.SummaryVariants = []domain.SummaryVariant{{ID: "nope", Name: "Default", Summary: "Text."}}
		}, "summary_variants.id", 0},
		{"variant ids repeat", func(in *BasicsInput) {
			id := "01960a3e-b000-7d00-8000-000000000401"
			in.SummaryVariants = []domain.SummaryVariant{{ID: id, Name: "A", Summary: "Text."}, {ID: id, Name: "B", Summary: "Text."}}
		}, "summary_variants.id", 1},
		{"monogram too long", func(in *BasicsInput) { in.Custom = json.RawMessage(`{"monogram":"ABCDE"}`) }, "custom.monogram", -1},
		{"monogram not text", func(in *BasicsInput) { in.Custom = json.RawMessage(`{"monogram":7}`) }, "custom.monogram", -1},
		{"seeking not text", func(in *BasicsInput) { in.Custom = json.RawMessage(`{"seeking":true}`) }, "custom.seeking", -1},
		{"custom number out of range", func(in *BasicsInput) { in.Custom = json.RawMessage(`{"n":1e309}`) }, "custom.n", -1},
		{"custom integer too big", func(in *BasicsInput) {
			in.Custom = json.RawMessage(`{"deep":{"list":[1,9007199254740993]}}`)
		}, "custom.deep.list", -1},
		{"custom negative integer too big", func(in *BasicsInput) { in.Custom = json.RawMessage(`{"n":-9007199254740992}`) }, "custom.n", -1},
		{"custom not an object", func(in *BasicsInput) { in.Custom = json.RawMessage(`["seeking"]`) }, "custom", -1},
		{"custom null", func(in *BasicsInput) { in.Custom = json.RawMessage(`null`) }, "custom", -1},
		{"custom malformed", func(in *BasicsInput) { in.Custom = json.RawMessage(`{"a":`) }, "custom", -1},
		{"custom trailing data", func(in *BasicsInput) { in.Custom = json.RawMessage(`{"a":1} {"b":2}`) }, "custom", -1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			svc, store, userID := newMember(t)
			in := basicsInput(0, "Jordan Example")
			tc.edit(&in)

			_, err := svc.SaveProfileBasics(ctx, memberSession(store, userID), in)
			if !errors.Is(err, domain.ErrInvalidInput) {
				t.Fatalf("err = %v, want ErrInvalidInput", err)
			}
			var de *domain.Error
			if !errors.As(err, &de) || de.Code != "invalid_input" || len(de.Details) != 1 {
				t.Fatalf("err = %#v, want one invalid_input detail", err)
			}
			d := de.Details[0]
			gotIndex := -1
			if d.Index != nil {
				gotIndex = *d.Index
			}
			if d.Field != tc.field || gotIndex != tc.index || d.Message == "" {
				t.Errorf("detail = {field %q, index %d, message %q}, want field %q index %d", d.Field, gotIndex, d.Message, tc.field, tc.index)
			}
			if _, ok := store.profileBasics[userID]; ok {
				t.Error("invalid input was stored")
			}
		})
	}
}

func TestSaveBasicsAcceptsBoundaryValues(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	in := basicsInput(0, strings.Repeat("a", 200))
	in.Email = ""
	in.Links = slices.Repeat([]domain.Link{{Label: "L", URL: "http://example.com"}}, 20)
	in.Custom = json.RawMessage(`{"monogram":"JQEX","n":9007199254740991,"m":-9007199254740991,"tiny":1e-400,"f":1.5e300}`)
	in.SummaryVariants = []domain.SummaryVariant{{Name: "Default", Summary: strings.Repeat("a", 10_000)}}
	if _, err := svc.SaveProfileBasics(ctx, memberSession(store, userID), in); err != nil {
		t.Fatalf("boundary values rejected: %v", err)
	}
}

// After a snapshot schema bump the latest revision hashes differently even though the content is the same.
// profile-snapshot.v1 section 3: the next save appends a revision; the basics themselves are not rewritten.
func TestSaveBasicsNoOpStillAppendsARevisionWhenTheLatestSnapshotDiffers(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	if _, err := svc.SaveProfileBasics(ctx, memberSession(store, userID), basicsInput(0, "Jordan Example")); err != nil {
		t.Fatal(err)
	}
	old := store.revisionsFor(userID)[1]
	old.SnapshotSchemaVersion = 0
	old.ContentHash = strings.Repeat("0", 64)
	store.profileRevisions[old.ID] = old

	again, err := svc.SaveProfileBasics(ctx, memberSession(store, userID), basicsInput(1, "Jordan Example"))
	if err != nil {
		t.Fatal(err)
	}
	if again.Version != 1 || store.profileBasics[userID].Version != 1 {
		t.Errorf("identical save bumped basics: reported %d, stored %d", again.Version, store.profileBasics[userID].Version)
	}
	revs := store.revisionsFor(userID)
	if len(revs) != 3 || revs[2].Version != 3 || revs[2].SnapshotSchemaVersion != 1 {
		t.Fatalf("revisions = %+v, want a third revision at schema 1", revs)
	}
}

// Basics are written (version 0 to 1) but the profile snapshot already matches the latest revision,
// for example when an earlier revision recorded the empty profile. No duplicate revision is appended.
func TestSaveBasicsWrittenButUnchangedSnapshotAppendsNoRevision(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	profile, err := svc.GetProfile(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := domain.NewProfileSnapshot(profile)
	if err != nil {
		t.Fatal(err)
	}
	existing := domain.ProfileRevision{
		ID: domain.NewID(), UserID: userID, Version: 1, SnapshotJSON: string(snap.JSON),
		SnapshotSchemaVersion: snap.SchemaVersion, ContentHash: snap.ContentHash, CreatedBy: "system",
	}
	store.profileRevisions[existing.ID] = existing

	saved, err := svc.SaveProfileBasics(ctx, memberSession(store, userID), BasicsInput{ExpectedVersion: 0})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Version != 1 || store.profileBasics[userID].Version != 1 {
		t.Errorf("first save did not write version 1: reported %d", saved.Version)
	}
	if revs := store.revisionsFor(userID); len(revs) != 1 || revs[0].ID != existing.ID {
		t.Errorf("revisions = %+v, want only the existing one", revs)
	}
}

func TestSaveBasicsEmptyVariantIDMeansNew(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	in := basicsInput(0, "Jordan Example")
	in.SummaryVariants = []domain.SummaryVariant{{ID: "", Name: "A", Summary: "One."}, {ID: "   ", Name: "B", Summary: "Two."}}
	saved, err := svc.SaveProfileBasics(ctx, memberSession(store, userID), in)
	if err != nil {
		t.Fatal(err)
	}
	a, b := saved.SummaryVariants[0].ID, saved.SummaryVariants[1].ID
	if len(a) != 36 || len(b) != 36 || a == b {
		t.Errorf("ids = %q, %q, want two distinct new UUIDs", a, b)
	}
}

// A number rewritten in an equal form (1 to 1.0) is stored as written, but the snapshot,
// which uses canonical numbers, is unchanged, so no revision is appended.
func TestSaveBasicsKeepsRewrittenNumberTokens(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)
	in := basicsInput(0, "Jordan Example")
	in.Custom = json.RawMessage(`{"n":1}`)
	if _, err := svc.SaveProfileBasics(ctx, memberSession(store, userID), in); err != nil {
		t.Fatal(err)
	}
	in.ExpectedVersion = 1
	in.Custom = json.RawMessage(`{"n":1.0}`)
	saved, err := svc.SaveProfileBasics(ctx, memberSession(store, userID), in)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Version != 2 || store.profileBasics[userID].Custom["n"] != json.Number("1.0") {
		t.Errorf("rewritten token not stored: version %d, custom %v", saved.Version, store.profileBasics[userID].Custom)
	}
	if n := len(store.revisionsFor(userID)); n != 2 {
		t.Errorf("revisions = %d, want 2 (canonical snapshot unchanged)", n)
	}
}

func TestSaveBasicsAllEmptyFirstSaveAppendsNoRevisionThenTheNextChangeAppendsBoth(t *testing.T) {
	ctx := t.Context()
	svc, store, userID := newMember(t)

	saved, err := svc.SaveProfileBasics(ctx, memberSession(store, userID), BasicsInput{ExpectedVersion: 0})
	if err != nil {
		t.Fatal(err)
	}
	if saved.Version != 1 || store.profileBasics[userID].Version != 1 {
		t.Errorf("all-empty first save version = %d, want 1", saved.Version)
	}
	if n := len(store.revisionsFor(userID)); n != 0 {
		t.Fatalf("revisions = %d, want 0", n)
	}

	if _, err := svc.SaveProfileBasics(ctx, memberSession(store, userID), basicsInput(1, "Jordan Example")); err != nil {
		t.Fatal(err)
	}
	revs := store.revisionsFor(userID)
	if len(revs) != 2 || revs[0].Version != 1 || revs[0].CreatedBy != "system" || revs[0].ChangeSummary != "Starting profile" ||
		revs[1].Version != 2 || revs[1].CreatedBy != "user" {
		t.Fatalf("revisions = %+v, want the starting profile then the change", revs)
	}
}

// failingSecondRevision lets the first revision append succeed and fails the second.
type failingSecondRevision struct {
	*fakeStore
	creates int
}

func (f *failingSecondRevision) InTx(ctx context.Context, fn func(domain.Tx) error) error {
	return f.fakeStore.InTx(ctx, func(tx domain.Tx) error { return fn(&secondFailsTx{Tx: tx, owner: f}) })
}

type secondFailsTx struct {
	domain.Tx
	owner *failingSecondRevision
}

func (t *secondFailsTx) CreateProfileRevision(ctx context.Context, r domain.ProfileRevision) error {
	t.owner.creates++
	if t.owner.creates == 2 {
		return errors.New("disk full")
	}
	return t.Tx.CreateProfileRevision(ctx, r)
}

func TestSaveBasicsFailureAfterTheStartingRevisionStoresNeitherRevision(t *testing.T) {
	ctx := t.Context()
	_, store, userID := newMember(t)
	failing := &failingSecondRevision{fakeStore: store}
	svc := New(failing, &fakeHasher{store: store})

	if _, err := svc.SaveProfileBasics(ctx, memberSession(store, userID), basicsInput(0, "Jordan Example")); err == nil {
		t.Fatal("save succeeded although the second revision append failed")
	}
	if failing.creates != 2 {
		t.Fatalf("revision appends attempted = %d, want 2", failing.creates)
	}
	if _, ok := store.profileBasics[userID]; ok {
		t.Error("basics were committed")
	}
	if n := len(store.revisionsFor(userID)); n != 0 {
		t.Errorf("revisions = %d, want 0", n)
	}
}
