package app

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

const memberPassword = "temporary-password-12"

// memberOperation prepares an activated member with one signed-in session and runs act for them.
func memberOperation(act func(t *testing.T, svc *App, store *fakeStore, userID string) func() error) func(*testing.T) operation {
	return func(t *testing.T) operation {
		t.Helper()
		svc, store, userID := newMember(t)
		return operation{store, act(t, svc, store, userID)}
	}
}

func signIn(t *testing.T, svc *App) LoginResult {
	t.Helper()
	result, err := svc.Login(t.Context(), "192.0.2.1", "basicsmember", memberPassword)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func discard[T any](_ T, err error) error { return err }

// TestEveryStoreFailureReachesTheCallerAndWritesNothing covers each use case in turn. It also shows
// that a use case's writes share one transaction: a failure after the first write leaves none behind.
func TestEveryStoreFailureReachesTheCallerAndWritesNothing(t *testing.T) {
	credentials := func() (string, string) { return "admin", "initial-secret-pass" }
	tokenInput := CreateTokenInput{Name: "Laptop", Scopes: []string{"read", "profile:write"}}

	cases := []struct {
		name    string
		prepare func(t *testing.T) operation
		except  exceptions
	}{
		{name: "BootstrapAdmin", prepare: func(t *testing.T) operation {
			store := newFakeStore()
			svc := New(store, &fakeHasher{store: store})
			return operation{store, func() error {
				_, _, err := svc.BootstrapAdmin(t.Context(), credentials)
				return err
			}}
		}},
		{name: "SetPassword", prepare: memberOperation(func(t *testing.T, svc *App, _ *fakeStore, _ string) func() error {
			signIn(t, svc)
			return func() error { return svc.SetPassword(t.Context(), "basicsmember", "a-new-password-34") }
		})},
		{name: "DeleteUser", prepare: memberOperation(func(t *testing.T, svc *App, _ *fakeStore, userID string) func() error {
			signIn(t, svc)
			return func() error { return svc.DeleteUser(t.Context(), userID) }
		})},
		{name: "ListUsers", prepare: memberOperation(func(t *testing.T, svc *App, _ *fakeStore, _ string) func() error {
			return func() error { return discard(svc.ListUsers(t.Context())) }
		})},
		{name: "CreateSeedMember over an existing demo", prepare: func(t *testing.T) operation {
			store := newFakeStore()
			svc := New(store, &fakeHasher{store: store})
			if _, err := svc.CreateSeedMember(t.Context(), memberPassword, false); err != nil {
				t.Fatal(err)
			}
			return operation{store, func() error { return discard(svc.CreateSeedMember(t.Context(), memberPassword, true)) }}
		}},
		{name: "CreateMember", prepare: memberOperation(func(t *testing.T, svc *App, _ *fakeStore, _ string) func() error {
			return func() error { return discard(svc.CreateMember(t.Context(), "second", memberPassword)) }
		})},
		{name: "CreateMemberWithTemporaryPassword", prepare: memberOperation(func(t *testing.T, svc *App, _ *fakeStore, _ string) func() error {
			return func() error {
				_, _, err := svc.CreateMemberWithTemporaryPassword(t.Context(), "second", false)
				return err
			}
		})},
		{name: "Login", prepare: memberOperation(func(t *testing.T, svc *App, _ *fakeStore, _ string) func() error {
			return func() error { return discard(svc.Login(t.Context(), "192.0.2.1", "basicsmember", memberPassword)) }
		})},
		{name: "AuthenticateSession with renewal", prepare: memberOperation(func(t *testing.T, svc *App, _ *fakeStore, _ string) func() error {
			login := signIn(t, svc)
			later := login.ExpiresAt.Add(-time.Hour)
			svc.now = func() time.Time { return later }
			return func() error { return discard(svc.AuthenticateSession(t.Context(), login.Token)) }
		})},
		{name: "Logout", prepare: memberOperation(func(t *testing.T, svc *App, _ *fakeStore, _ string) func() error {
			login := signIn(t, svc)
			return func() error { return svc.Logout(t.Context(), login.SessionID) }
		})},
		{name: "ChangePassword", prepare: memberOperation(func(t *testing.T, svc *App, store *fakeStore, userID string) func() error {
			session := memberSession(store, userID)
			return func() error { return svc.ChangePassword(t.Context(), session, memberPassword, "a-new-password-34") }
		})},
		{name: "SaveProfileBasics", prepare: memberOperation(func(t *testing.T, svc *App, store *fakeStore, userID string) func() error {
			session := memberSession(store, userID)
			return func() error { return discard(svc.SaveProfileBasics(t.Context(), session, basicsInput(0, "Jordan"))) }
		})},
		{name: "SaveSeedProfileBasics", prepare: memberOperation(func(t *testing.T, svc *App, _ *fakeStore, userID string) func() error {
			return func() error { return discard(svc.SaveSeedProfileBasics(t.Context(), userID, basicsInput(0, "Jordan"))) }
		})},
		{name: "GetProfile", prepare: memberOperation(func(t *testing.T, svc *App, _ *fakeStore, userID string) func() error {
			return func() error { return discard(svc.GetProfile(t.Context(), userID)) }
		})},
		{name: "CreateProfileEntry", prepare: memberOperation(func(t *testing.T, svc *App, store *fakeStore, userID string) func() error {
			session, work := memberSession(store, userID), sectionID(t, svc, userID, "work")
			return func() error {
				return discard(svc.CreateProfileEntry(t.Context(), session, work, json.RawMessage(workData), domain.DisplayFlags{}))
			}
		})},
		{name: "CreateSeedProfileEntry", prepare: memberOperation(func(t *testing.T, svc *App, _ *fakeStore, userID string) func() error {
			work := sectionID(t, svc, userID, "work")
			return func() error {
				return discard(svc.CreateSeedProfileEntry(t.Context(), userID, work, json.RawMessage(workData)))
			}
		})},
		{name: "UpdateProfileEntry", prepare: func(t *testing.T) operation {
			f := newRestoreFixture(t)
			session := memberSession(f.store, f.userID)
			return operation{f.store, func() error {
				return discard(f.svc.UpdateProfileEntry(t.Context(), session, f.entry.ID, 1, json.RawMessage(`{"name":"Other","position":"Manager","startDate":"2023"}`), domain.DisplayFlags{}))
			}}
		}},
		{name: "DeleteProfileEntry", prepare: func(t *testing.T) operation {
			f := newRestoreFixture(t)
			session := memberSession(f.store, f.userID)
			return operation{f.store, func() error { return f.svc.DeleteProfileEntry(t.Context(), session, f.entry.ID, 1) }}
		}},
		{name: "CreateProfileSection", prepare: memberOperation(func(t *testing.T, svc *App, store *fakeStore, userID string) func() error {
			session := memberSession(store, userID)
			return func() error { return discard(svc.CreateProfileSection(t.Context(), session, "Talks")) }
		})},
		{name: "UpdateProfileSection", prepare: memberOperation(func(t *testing.T, svc *App, store *fakeStore, userID string) func() error {
			session, work := memberSession(store, userID), sectionID(t, svc, userID, "work")
			version := store.profileSections[work].Version
			return func() error {
				return discard(svc.UpdateProfileSection(t.Context(), session, work, SectionUpdate{ExpectedVersion: version, Title: "Jobs"}))
			}
		})},
		{name: "DeleteProfileSection", prepare: memberOperation(func(t *testing.T, svc *App, store *fakeStore, userID string) func() error {
			session := memberSession(store, userID)
			created, err := svc.CreateProfileSection(t.Context(), session, "Talks")
			if err != nil {
				t.Fatal(err)
			}
			return func() error { return svc.DeleteProfileSection(t.Context(), session, created.ID, 1) }
		})},
		{name: "ReorderProfileSections", prepare: memberOperation(func(t *testing.T, svc *App, store *fakeStore, userID string) func() error {
			session, rows := memberSession(store, userID), sectionPositions(t, svc, userID)
			return func() error {
				return discard(svc.ReorderProfileSections(t.Context(), session, swapped(orderOf(rows), 0, 1), movedAt(rows, 1, 0)))
			}
		})},
		{name: "ReorderProfileEntries", prepare: memberOperation(func(t *testing.T, svc *App, store *fakeStore, userID string) func() error {
			session := memberSession(store, userID)
			work, rows := entriesAt(t, svc, store, userID, 0, 1)
			return func() error {
				return discard(svc.ReorderProfileEntries(t.Context(), session, work, swapped(orderOf(rows), 0, 1), movedAt(rows, 1, 0)))
			}
		})},
		{name: "ListProfileRevisions", prepare: func(t *testing.T) operation {
			f := newRestoreFixture(t)
			return operation{f.store, func() error { return discard(f.svc.ListProfileRevisions(t.Context(), f.userID, nil)) }}
		}},
		{name: "GetProfileRevision", prepare: func(t *testing.T) operation {
			f := newRestoreFixture(t)
			return operation{f.store, func() error { return discard(f.svc.GetProfileRevision(t.Context(), f.userID, f.targetID)) }}
		}},
		{name: "CreateProfileCheckpoint", prepare: func(t *testing.T) operation {
			f := newRestoreFixture(t)
			return operation{f.store, func() error {
				return discard(f.svc.CreateProfileCheckpoint(t.Context(), f.userID, f.targetID, "Before rewrite"))
			}}
		}},
		{name: "RestoreProfile", prepare: func(t *testing.T) operation {
			f := newRestoreFixture(t)
			f.drift(t)
			in := RestoreInput{CurrentRevisionID: f.latestID(t), Mode: RestoreModeRestoreOnly}
			return operation{f.store, func() error { return discard(f.svc.RestoreProfile(t.Context(), f.userID, f.targetID, in)) }}
		}},
		{name: "SyncBuiltinTemplates", prepare: func(t *testing.T) operation {
			store := newFakeStore()
			svc := New(store, &fakeHasher{store: store})
			bundle := []domain.BuiltinTemplate{builtin("#let a = 1", themeA)}
			return operation{store, func() error { return discard(svc.SyncBuiltinTemplates(t.Context(), bundle)) }}
		}},
		{name: "CreateAPIToken", prepare: memberOperation(func(t *testing.T, svc *App, _ *fakeStore, userID string) func() error {
			return func() error {
				_, _, err := svc.CreateAPIToken(t.Context(), userID, tokenInput)
				return err
			}
		})},
		{name: "CreateAPITokenByUsername", prepare: memberOperation(func(t *testing.T, svc *App, _ *fakeStore, _ string) func() error {
			return func() error {
				_, _, err := svc.CreateAPITokenByUsername(t.Context(), "basicsmember", tokenInput)
				return err
			}
		})},
		{name: "ListAPITokens", prepare: memberOperation(func(t *testing.T, svc *App, _ *fakeStore, userID string) func() error {
			return func() error { return discard(svc.ListAPITokens(t.Context(), userID)) }
		})},
		{name: "RevokeAPIToken", prepare: memberOperation(func(t *testing.T, svc *App, _ *fakeStore, userID string) func() error {
			token, _, err := svc.CreateAPIToken(t.Context(), userID, tokenInput)
			if err != nil {
				t.Fatal(err)
			}
			return func() error { return svc.RevokeAPIToken(t.Context(), userID, token.ID) }
		})},
		{name: "AuthenticateAPIToken", prepare: memberOperation(func(t *testing.T, svc *App, _ *fakeStore, userID string) func() error {
			_, raw, err := svc.CreateAPIToken(t.Context(), userID, tokenInput)
			if err != nil {
				t.Fatal(err)
			}
			return func() error { return discard(svc.AuthenticateAPIToken(t.Context(), raw)) }
		})},
		{name: "SaveResume create", except: exceptions{unwrapped: []string{"TemplateByBuiltinKey", "LatestTemplateVersion", "TemplateByID", "TemplateVersion"}}, prepare: func(t *testing.T) operation {
			env := newSaveEnv(t, Options{})
			return operation{env.store, func() error {
				return discard(env.app.SaveResume(t.Context(), env.auth, []byte(createInput(`"idempotency_key":"k1",`))))
			}}
		}},
		{name: "SaveCoverLetter create", except: exceptions{unwrapped: []string{"TemplateByBuiltinKey", "LatestTemplateVersion", "TemplateByID", "TemplateVersion"}}, prepare: func(t *testing.T) operation {
			env := newCoverLetterEnv(t, Options{})
			return operation{env.store, func() error {
				return discard(env.app.SaveCoverLetter(t.Context(), env.auth, []byte(coverCreate(`"idempotency_key":"k1",`))))
			}}
		}},
		{name: "SaveCoverLetter append", except: exceptions{unwrapped: []string{"TemplateByBuiltinKey", "LatestTemplateVersion", "TemplateByID", "TemplateVersion"}}, prepare: func(t *testing.T) operation {
			env := newCoverLetterEnv(t, Options{})
			created, _ := env.mustSaveCoverLetter(coverCreate(""))
			input := coverAppend(created.Document.ID, 1, `"idempotency_key":"k2",`)
			return operation{env.store, func() error {
				return discard(env.app.SaveCoverLetter(t.Context(), env.auth, []byte(input)))
			}}
		}},
		{name: "SaveCoverLetter copy", except: exceptions{unwrapped: []string{"TemplateByBuiltinKey", "LatestTemplateVersion", "TemplateByID", "TemplateVersion"}}, prepare: func(t *testing.T) operation {
			env := newCoverLetterEnv(t, Options{})
			created, _ := env.mustSaveCoverLetter(coverCreate(""))
			input := `{"schema_version":1,"base_document_id":"` + created.Document.ID + `","title":"Globex","idempotency_key":"k3","markdown":"Hello."}`
			return operation{env.store, func() error {
				return discard(env.app.SaveCoverLetter(t.Context(), env.auth, []byte(input)))
			}}
		}},
		{name: "ListDocuments", except: exceptions{unwrapped: []string{"TemplateByID"}}, prepare: func(t *testing.T) operation {
			env := newExportEnv(t, Options{})
			env.newDocument("Acme")
			return operation{env.store, func() error { return discard(env.app.ListDocuments(t.Context(), env.auth.User.ID)) }}
		}},
		{name: "GetDocument", except: exceptions{unwrapped: []string{"TemplateByID"}}, prepare: func(t *testing.T) operation {
			env := newExportEnv(t, Options{})
			id := env.newDocument("Acme")
			return operation{env.store, func() error { return discard(env.app.GetDocument(t.Context(), env.auth.User.ID, id, 0)) }}
		}},
		{name: "AddOrUpdateProfileEntry create", prepare: func(t *testing.T) operation {
			env := newWriteEnv(t, Options{})
			return operation{env.store, func() error { return discard(env.addEntry(entryInput(workSectionID, newWorkData))) }}
		}},
		{name: "Export", except: exceptions{unwrapped: []string{"TemplateVersion", "TemplateSource"}, afterCommit: []string{"Commit", "ArtifactByRevision"}}, prepare: func(t *testing.T) operation {
			env := newExportEnv(t, Options{})
			syncOne(t, env.app, builtin("v1", themeA))
			id := env.newDocument("Acme")
			return operation{env.store, func() error { return discard(env.export(id, 0)) }}
		}},
		{name: "Download", prepare: func(t *testing.T) operation {
			env := newExportEnv(t, Options{})
			syncOne(t, env.app, builtin("v1", themeA))
			result, err := env.export(env.newDocument("Acme"), 0)
			if err != nil {
				t.Fatal(err)
			}
			token := tokenOf(t, result.DownloadURL)
			return operation{env.store, func() error {
				download, err := env.app.Download(t.Context(), token)
				if err == nil {
					download.Release()
				}
				return err
			}}
		}},
		{name: "CleanupExpiredSessions", prepare: memberOperation(func(t *testing.T, svc *App, _ *fakeStore, _ string) func() error {
			login := signIn(t, svc)
			svc.now = func() time.Time { return login.ExpiresAt.Add(time.Hour) }
			return func() error { return discard(svc.CleanupExpiredSessions(t.Context())) }
		})},
		{name: "CleanupExpiredIdempotencyKeys", prepare: func(t *testing.T) operation {
			env := newSaveEnv(t, Options{})
			env.mustSave(createInput(`"idempotency_key":"k1",`))
			env.now = env.now.Add(365 * 24 * time.Hour)
			return operation{env.store, func() error { return discard(env.app.CleanupExpiredIdempotencyKeys(t.Context())) }}
		}},
		{name: "LoadSigningKey", prepare: func(t *testing.T) operation {
			store := newFakeStore()
			svc := New(store, &fakeHasher{store: store})
			return operation{store, func() error { return svc.LoadSigningKey(t.Context()) }}
		}},
		{name: "RotateSigningKey", prepare: func(t *testing.T) operation {
			env := newExportEnv(t, Options{})
			return operation{env.store, func() error { return env.app.RotateSigningKey(t.Context()) }}
		}},
		{name: "SaveResume append", except: exceptions{unwrapped: []string{"TemplateByBuiltinKey", "LatestTemplateVersion", "TemplateByID", "TemplateVersion"}}, prepare: func(t *testing.T) operation {
			env := newExportEnv(t, Options{})
			id := env.newDocument("Acme")
			input := `{"schema_version":1,"document_id":"` + id + `","expected_version":1,` + selectWork("") + `}`
			return operation{env.store, func() error { return discard(env.app.SaveResume(t.Context(), env.auth, []byte(input))) }}
		}},
		{name: "SaveResume from a base document", except: exceptions{unwrapped: []string{"TemplateByBuiltinKey", "LatestTemplateVersion", "TemplateByID", "TemplateVersion"}}, prepare: func(t *testing.T) operation {
			env := newExportEnv(t, Options{})
			id := env.newDocument("Acme")
			input := `{"schema_version":1,"title":"Globex","base_document_id":"` + id + `",` + selectWork("") + `}`
			return operation{env.store, func() error { return discard(env.app.SaveResume(t.Context(), env.auth, []byte(input))) }}
		}},
		{name: "AddOrUpdateProfileEntry update", prepare: func(t *testing.T) operation {
			env := newWriteEnv(t, Options{})
			entry := newWrittenEntry(t, env)
			input := updateInput(entry.EntryID, entry.Version, keptWorkData, "")
			return operation{env.store, func() error { return discard(env.addEntry(input)) }}
		}},
		{name: "BatchUpsertProfileEntries", prepare: func(t *testing.T) operation {
			env := newWriteEnv(t, Options{})
			input := batchInput(createItem(workSectionID, newWorkData), createItem(workSectionID, keptWorkData))
			return operation{env.store, func() error { return discard(env.batch(input)) }}
		}},
		{name: "BatchUpsertProfileEntries with sections", prepare: func(t *testing.T) operation {
			env := newSectionEnv(t)
			input := sectionInput([]string{createSectionItem("talks", "Talks"), renameItem(workSectionID, 1, "Experience")},
				refItem("talks", talkData))
			return operation{env.store, func() error { return discard(env.batch(input)) }}
		}},
		{name: "BatchUpsertProfileEntries with basics", prepare: func(t *testing.T) operation {
			env := newWriteEnv(t, Options{})
			input := batchBasicsInput(1, "{}", `{"name":"Default","summary":"S"}`)
			return operation{env.store, func() error { return discard(env.batch(input)) }}
		}},
		{name: "AuthenticateAPIToken used a moment ago", prepare: memberOperation(func(t *testing.T, svc *App, _ *fakeStore, userID string) func() error {
			_, raw, err := svc.CreateAPIToken(t.Context(), userID, tokenInput)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := svc.AuthenticateAPIToken(t.Context(), raw); err != nil {
				t.Fatal(err)
			}
			return func() error { return discard(svc.AuthenticateAPIToken(t.Context(), raw)) }
		})},
		{name: "LoadSigningKey with a stored key", prepare: func(t *testing.T) operation {
			env := newExportEnv(t, Options{})
			return operation{env.store, func() error { return env.app.LoadSigningKey(t.Context()) }}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { failEachStoreCall(t, c.prepare, c.except) })
	}
}
