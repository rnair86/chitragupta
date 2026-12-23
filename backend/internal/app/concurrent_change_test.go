package app

import (
	"errors"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// during applies change just before the named port call, as a concurrent request would.
func (s *fakeStore) during(call string, change func()) {
	s.faults = &faults{before: map[string]func(){call: change}}
}

func editUser(store *fakeStore, userID string, edit func(u *domain.User)) {
	user := store.users[userID]
	edit(&user)
	store.users[userID] = user
}

var userChanges = map[string]func(store *fakeStore, userID string){
	"removed": func(store *fakeStore, userID string) { delete(store.users, userID) },
	"disabled": func(store *fakeStore, userID string) {
		editUser(store, userID, func(u *domain.User) { u.DisabledAt = &u.CreatedAt })
	},
}

func TestLoginRefusesAnAccountThatChangedAfterItsPasswordWasChecked(t *testing.T) {
	changes := map[string]func(store *fakeStore, userID string){
		"password reset": func(store *fakeStore, userID string) {
			editUser(store, userID, func(u *domain.User) { u.PasswordHash = "phc:reset-by-operator" })
		},
	}
	for name, change := range userChanges {
		changes[name] = change
	}
	for name, change := range changes {
		svc, store, userID := newMember(t)
		sessions := len(store.sessions)
		store.during("InTx", func() { change(store, userID) })

		got, err := svc.Login(t.Context(), "192.0.2.1", "basicsmember", memberPassword)
		if !errors.Is(err, domain.ErrUnauthorized) || got.Token != "" || len(store.sessions) != sessions {
			t.Errorf("%s: Login = %+v, %v with %d sessions; want unauthorized and %d", name, got, err, len(store.sessions), sessions)
		}
	}
}

func TestBootstrapAdminStepsAsideForAnAdminCreatedMeanwhile(t *testing.T) {
	store := newFakeStore()
	svc := New(store, &fakeHasher{})
	store.during("InTx", func() {
		store.users["other"] = domain.User{ID: "other", Username: "root", Role: domain.RoleAdmin}
	})
	username, created, err := svc.BootstrapAdmin(t.Context(), func() (string, string) { return "admin", "initial-secret-pass" })
	if err != nil || created || username != "" || len(store.users) != 1 {
		t.Errorf("BootstrapAdmin = %q, %v, %v with %d users", username, created, err, len(store.users))
	}
}

func TestSessionRenewalFollowsWhatHappenedToTheSessionMeanwhile(t *testing.T) {
	cases := []struct {
		name    string
		change  func(store *fakeStore, id string, now time.Time)
		refused bool
	}{
		{name: "signed out", refused: true, change: func(store *fakeStore, id string, _ time.Time) { delete(store.sessions, id) }},
		{name: "expired", refused: true, change: func(store *fakeStore, id string, now time.Time) {
			session := store.sessions[id]
			session.ExpiresAt = now
			store.sessions[id] = session
		}},
		{name: "already renewed", change: func(store *fakeStore, id string, now time.Time) {
			session := store.sessions[id]
			session.ExpiresAt = now.Add(90 * 24 * time.Hour)
			store.sessions[id] = session
		}},
	}
	for _, c := range cases {
		svc, store, _ := newMember(t)
		login := signIn(t, svc)
		now := login.ExpiresAt.Add(-time.Hour)
		svc.now = func() time.Time { return now }
		store.during("InTx", func() { c.change(store, login.SessionID, now) })

		got, err := svc.AuthenticateSession(t.Context(), login.Token)
		if c.refused {
			if !errors.Is(err, domain.ErrUnauthorized) || got.Session.ID != "" {
				t.Errorf("%s: AuthenticateSession = %+v, %v; want unauthorized", c.name, got, err)
			}
			continue
		}
		want := now.Add(90 * 24 * time.Hour)
		if err != nil || got.Renewed || !got.Session.ExpiresAt.Equal(want) || !store.sessions[login.SessionID].ExpiresAt.Equal(want) {
			t.Errorf("%s: AuthenticateSession = %+v, %v; want the later expiry kept", c.name, got, err)
		}
	}
}

func TestSessionAuthenticationRefusesAUserOrSessionThatIsGone(t *testing.T) {
	for name, change := range map[string]struct {
		call   string
		change func(store *fakeStore, userID, sessionID string)
	}{
		"user removed":  {"UserByID", func(store *fakeStore, userID, _ string) { delete(store.users, userID) }},
		"user disabled": {"UserByID", func(store *fakeStore, userID, _ string) { userChanges["disabled"](store, userID) }},
	} {
		svc, store, userID := newMember(t)
		login := signIn(t, svc)
		store.during(change.call, func() { change.change(store, userID, login.SessionID) })

		if got, err := svc.AuthenticateSession(t.Context(), login.Token); !errors.Is(err, domain.ErrUnauthorized) || got.User.ID != "" {
			t.Errorf("%s: AuthenticateSession = %+v, %v; want unauthorized", name, got, err)
		}
	}
}

func TestProfileWriteRechecksTheSessionAndAccountInItsTransaction(t *testing.T) {
	type change = func(store *fakeStore, userID string, session domain.Session)
	onUser := func(edit func(u *domain.User)) change {
		return func(store *fakeStore, userID string, _ domain.Session) { editUser(store, userID, edit) }
	}
	cases := map[string]struct {
		change change
		want   func(error) bool
	}{
		"signed out": {func(store *fakeStore, _ string, s domain.Session) { delete(store.sessions, s.ID) }, isUnauthorized},
		"session expired": {func(store *fakeStore, _ string, s domain.Session) {
			s.ExpiresAt = time.Unix(0, 0)
			store.sessions[s.ID] = s
		}, isUnauthorized},
		"account removed":  {func(store *fakeStore, userID string, _ domain.Session) { delete(store.users, userID) }, isUnauthorized},
		"account disabled": {onUser(func(u *domain.User) { u.DisabledAt = &u.CreatedAt }), isUnauthorized},
		"password gate": {onUser(func(u *domain.User) { u.MustChangePassword = true }), func(err error) bool {
			var de *domain.Error
			return errors.As(err, &de) && de.Code == "forbidden" && de.Details[0].Field == "must_change_password"
		}},
		"now an admin": {onUser(func(u *domain.User) { u.Role = domain.RoleAdmin }), func(err error) bool { return errors.Is(err, domain.ErrForbidden) }},
	}
	for name, c := range cases {
		svc, store, userID := newMember(t)
		session := memberSession(store, userID)
		store.during("InTx", func() { c.change(store, userID, session) })

		_, err := svc.SaveProfileBasics(t.Context(), session, basicsInput(0, "Jordan"))
		if !c.want(err) {
			t.Errorf("%s: error = %v", name, err)
		}
		if len(store.profileBasics) != 0 || len(store.profileRevisions) != 0 {
			t.Errorf("%s: the refused write stored rows", name)
		}
	}
}

func isUnauthorized(err error) bool { return errors.Is(err, domain.ErrUnauthorized) }

func TestChangePasswordRechecksInItsTransaction(t *testing.T) {
	const newPassword = "a-new-password-34"
	cases := map[string]func(store *fakeStore, userID string, session domain.Session){
		"signed out": func(store *fakeStore, _ string, s domain.Session) { delete(store.sessions, s.ID) },
		"session expired": func(store *fakeStore, _ string, s domain.Session) {
			s.ExpiresAt = time.Unix(0, 0)
			store.sessions[s.ID] = s
		},
		"account removed":  func(store *fakeStore, userID string, _ domain.Session) { delete(store.users, userID) },
		"account disabled": func(store *fakeStore, userID string, _ domain.Session) { userChanges["disabled"](store, userID) },
		"password reset": func(store *fakeStore, userID string, _ domain.Session) {
			editUser(store, userID, func(u *domain.User) { u.PasswordHash = "phc:reset-by-operator" })
		},
	}
	for name, change := range cases {
		svc, store, userID := newMember(t)
		session := memberSession(store, userID)
		store.during("InTx", func() { change(store, userID, session) })

		err := svc.ChangePassword(t.Context(), session, memberPassword, newPassword)
		var de *domain.Error
		refusedPassword := errors.As(err, &de) && de.Details[0].Field == "current_password"
		if name == "password reset" && !refusedPassword || name != "password reset" && !errors.Is(err, domain.ErrUnauthorized) {
			t.Errorf("%s: error = %v", name, err)
		}
		if user, ok := store.users[userID]; ok && user.PasswordHash == "phc:"+newPassword {
			t.Errorf("%s: the password was changed", name)
		}
	}
}

func TestCreateAPITokenRefusesAnOwnerDisabledMeanwhile(t *testing.T) {
	svc, store, userID := newMember(t)
	store.during("InTx", func() { userChanges["disabled"](store, userID) })

	_, raw, err := svc.CreateAPIToken(t.Context(), userID, CreateTokenInput{Name: "Laptop", Scopes: []string{"read"}})
	if !errors.Is(err, domain.ErrForbidden) || raw != "" || len(store.apiTokens) != 0 {
		t.Errorf("CreateAPIToken = %q, %v with %d tokens", raw, err, len(store.apiTokens))
	}
}

func TestAuthenticateAPITokenObservesAChangeBetweenItsReads(t *testing.T) {
	for name, c := range map[string]struct {
		call   string
		change func(store *fakeStore, userID, tokenID string)
	}{
		"owner removed": {"UserByID", func(store *fakeStore, userID, _ string) { delete(store.users, userID) }},
		"revoked": {"UserByID", func(store *fakeStore, _, tokenID string) {
			token := store.apiTokens[tokenID]
			token.RevokedAt = &token.CreatedAt
			store.apiTokens[tokenID] = token
		}},
	} {
		svc, store, userID := newMember(t)
		token, raw, err := svc.CreateAPIToken(t.Context(), userID, CreateTokenInput{Name: "Laptop", Scopes: []string{"read"}})
		if err != nil {
			t.Fatal(err)
		}
		// The first use records last_used_at, so the second takes the path without a write.
		if _, err := svc.AuthenticateAPIToken(t.Context(), raw); err != nil {
			t.Fatal(err)
		}
		store.during(c.call, func() { c.change(store, userID, token.ID) })

		if got, err := svc.AuthenticateAPIToken(t.Context(), raw); !errors.Is(err, domain.ErrUnauthorized) || got.User.ID != "" {
			t.Errorf("%s: AuthenticateAPIToken = %+v, %v; want unauthorized", name, got, err)
		}
	}
}

func TestDownloadAnswersNotFoundWhenTheArtifactIsDeletedBeforeItsBytesAreRead(t *testing.T) {
	env := newExportEnv(t, Options{})
	syncOne(t, env.app, builtin("v1", themeA))
	result, err := env.export(env.newDocument("Acme"), 0)
	if err != nil {
		t.Fatal(err)
	}
	env.store.during("ArtifactByRevision", func() { clear(env.store.artifacts) })

	// The second try proves the first released its transfer slot.
	for range cap(env.app.transfers) + 1 {
		got, err := env.app.Download(t.Context(), tokenOf(t, result.DownloadURL))
		if !errors.Is(err, domain.ErrNotFound) || got.PDF != nil {
			t.Fatalf("Download = %+v, %v; want not found", got, err)
		}
	}
}
