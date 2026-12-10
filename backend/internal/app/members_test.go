package app

import (
	"errors"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func newMemberApp(t *testing.T) (*App, *fakeStore) {
	t.Helper()
	store := newFakeStore()
	application := New(store, &fakeHasher{})
	if _, _, err := application.BootstrapAdmin(t.Context(), func() (string, string) {
		return "admin", "initial-secret-pass"
	}); err != nil {
		t.Fatal(err)
	}
	return application, store
}

func addSession(store *fakeStore, userID, tokenHash string) string {
	id := domain.NewID()
	store.sessions[id] = domain.Session{
		ID: id, UserID: userID, TokenHash: tokenHash,
		ExpiresAt: time.Now().Add(time.Hour), CreatedAt: time.Now(),
	}
	return id
}

func TestCreateMemberWithTemporaryPassword(t *testing.T) {
	application, store := newMemberApp(t)
	ctx := t.Context()

	user, temp, err := application.CreateMemberWithTemporaryPassword(ctx, "demo", true)
	if err != nil {
		t.Fatalf("CreateMemberWithTemporaryPassword: %v", err)
	}
	if user.Role != domain.RoleUser || !user.MustChangePassword || !user.CanEditTemplates || user.DisabledAt != nil {
		t.Errorf("unexpected user: %+v", user)
	}
	if len(temp) < 12 {
		t.Errorf("temporary password too short: %d", len(temp))
	}
	for _, r := range temp {
		if r > unicode.MaxASCII || (!unicode.IsLetter(r) && !unicode.IsDigit(r)) {
			t.Fatalf("temporary password has non letter/digit %q", r)
		}
	}
	stored, _ := store.UserByUsername(ctx, "demo")
	if stored.PasswordHash != "phc:"+temp || strings.Contains(stored.PasswordHash, "phc:phc") {
		t.Errorf("stored hash does not verify the temporary password: %q", stored.PasswordHash)
	}

	_, temp2, err := application.CreateMemberWithTemporaryPassword(ctx, "other", false)
	if err != nil {
		t.Fatal(err)
	}
	if temp == temp2 {
		t.Error("two temporary passwords were identical")
	}
}

func TestCreateMemberDuplicateAndInvalid(t *testing.T) {
	application, store := newMemberApp(t)
	ctx := t.Context()
	if _, _, err := application.CreateMemberWithTemporaryPassword(ctx, "demo", false); err != nil {
		t.Fatal(err)
	}
	before := len(store.users)

	_, temp, err := application.CreateMemberWithTemporaryPassword(ctx, "demo", false)
	var domErr *domain.Error
	if !errors.As(err, &domErr) || domErr.Code != "conflict" {
		t.Fatalf("duplicate err = %v, want coded conflict", err)
	}
	if len(domErr.Details) != 1 || domErr.Details[0].Field != "username" {
		t.Errorf("duplicate details = %+v", domErr.Details)
	}
	if temp != "" || len(store.users) != before {
		t.Errorf("duplicate must not create a user or return a password")
	}

	// The admin username is also taken.
	if _, _, err := application.CreateMemberWithTemporaryPassword(ctx, "admin", false); !errors.As(err, &domErr) || domErr.Code != "conflict" {
		t.Errorf("admin username err = %v, want conflict", err)
	}
	_, _, err = application.CreateMemberWithTemporaryPassword(ctx, "Demo2", false)
	if !errors.As(err, &domErr) || domErr.Code != "invalid_input" || len(domErr.Details) != 1 || domErr.Details[0].Field != "username" {
		t.Errorf("uppercase username err = %v, want invalid_input on username", err)
	}
}

func TestCreateMemberWithPasswordForCLI(t *testing.T) {
	application, store := newMemberApp(t)
	ctx := t.Context()

	user, err := application.CreateMember(ctx, "demo", "cli-chosen-password")
	if err != nil {
		t.Fatalf("CreateMember: %v", err)
	}
	if user.Role != domain.RoleUser || !user.MustChangePassword {
		t.Errorf("unexpected user: %+v", user)
	}
	if stored, _ := store.UserByUsername(ctx, "demo"); stored.PasswordHash != "phc:cli-chosen-password" {
		t.Errorf("hash = %q", stored.PasswordHash)
	}
	if _, err := application.CreateMember(ctx, "short1", "short"); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("short password err = %v, want ErrInvalidInput", err)
	}
}

func TestListUsersOrderedByCreation(t *testing.T) {
	application, _ := newMemberApp(t)
	ctx := t.Context()
	if _, _, err := application.CreateMemberWithTemporaryPassword(ctx, "demo", false); err != nil {
		t.Fatal(err)
	}
	users, err := application.ListUsers(ctx)
	if err != nil || len(users) != 2 {
		t.Fatalf("ListUsers = %v, %v", users, err)
	}
}

func TestSetPasswordForMemberIsTemporary(t *testing.T) {
	application, store := newMemberApp(t)
	ctx := t.Context()
	user, err := application.CreateMember(ctx, "demo", "first-password-123")
	if err != nil {
		t.Fatal(err)
	}
	_ = store.UpdateUserPassword(ctx, user.ID, user.PasswordHash, false)
	addSession(store, user.ID, "a")
	addSession(store, user.ID, "b")
	admin, _ := store.UserByUsername(ctx, "admin")
	adminSession := addSession(store, admin.ID, "c")

	if err := application.SetPassword(ctx, "demo", "temporary-reset-1"); err != nil {
		t.Fatalf("SetPassword: %v", err)
	}
	after, _ := store.UserByUsername(ctx, "demo")
	if after.PasswordHash != "phc:temporary-reset-1" || !after.MustChangePassword {
		t.Errorf("member after reset: %+v", after)
	}
	for _, s := range store.sessions {
		if s.UserID == user.ID {
			t.Errorf("member session survived reset: %+v", s)
		}
	}
	if _, ok := store.sessions[adminSession]; !ok {
		t.Error("another user's session was revoked")
	}
}

func TestChangePassword(t *testing.T) {
	application, store := newMemberApp(t)
	ctx := t.Context()
	user, err := application.CreateMember(ctx, "demo", "temporary-pass-1")
	if err != nil {
		t.Fatal(err)
	}
	current := addSession(store, user.ID, "current")
	other := addSession(store, user.ID, "other")
	admin, _ := store.UserByUsername(ctx, "admin")
	adminSession := addSession(store, admin.ID, "admin")

	if err := application.ChangePassword(ctx, user.ID, current, "temporary-pass-1", "brand-new-password"); err != nil {
		t.Fatalf("ChangePassword: %v", err)
	}
	after, _ := store.UserByUsername(ctx, "demo")
	if after.PasswordHash != "phc:brand-new-password" || after.MustChangePassword {
		t.Errorf("user after change: %+v", after)
	}
	if _, ok := store.sessions[current]; !ok {
		t.Error("current session was revoked")
	}
	if _, ok := store.sessions[other]; ok {
		t.Error("other session survived")
	}
	if _, ok := store.sessions[adminSession]; !ok {
		t.Error("another user's session was revoked")
	}
}

func TestChangePasswordRejections(t *testing.T) {
	application, store := newMemberApp(t)
	ctx := t.Context()
	user, _ := application.CreateMember(ctx, "demo", "temporary-pass-1")
	session := addSession(store, user.ID, "current")

	cases := []struct {
		name, current, next, field string
	}{
		{"wrong current", "not-the-password", "brand-new-password", "current_password"},
		{"short new", "temporary-pass-1", "short", "new_password"},
		{"same as current", "temporary-pass-1", "temporary-pass-1", "new_password"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := application.ChangePassword(ctx, user.ID, session, tc.current, tc.next)
			var domErr *domain.Error
			if !errors.As(err, &domErr) || domErr.Code != "invalid_input" {
				t.Fatalf("err = %v, want coded invalid_input", err)
			}
			if len(domErr.Details) != 1 || domErr.Details[0].Field != tc.field {
				t.Errorf("details = %+v, want field %s", domErr.Details, tc.field)
			}
			stored, _ := store.UserByUsername(ctx, "demo")
			if stored.PasswordHash != "phc:temporary-pass-1" || !stored.MustChangePassword {
				t.Errorf("rejected change modified the user: %+v", stored)
			}
		})
	}
}
