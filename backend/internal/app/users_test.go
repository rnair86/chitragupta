package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

type fakeHasher struct {
	hashCalls int
	// store, when set, puts the hasher's calls in the store's fault list.
	store *fakeStore
}

func (f *fakeHasher) Hash(_ context.Context, password string) (string, error) {
	if err := f.fault("Hash"); err != nil {
		return "", err
	}
	f.hashCalls++
	return "phc:" + password, nil
}

func (f *fakeHasher) Verify(_ context.Context, password, encodedHash string) (bool, error) {
	if err := f.fault("Verify"); err != nil {
		return false, err
	}
	return encodedHash == "phc:"+password, nil
}

func (f *fakeHasher) fault(name string) error {
	if f.store == nil {
		return nil
	}
	return f.store.faults.hit(name)
}

type fakeStore struct {
	settings         map[string]string
	users            map[string]domain.User
	sessions         map[string]domain.Session
	apiTokens        map[string]domain.APIToken
	profileBasics    map[string]domain.ProfileBasics
	profileSections  map[string]domain.ProfileSection
	profileEntries   map[string]domain.ProfileEntry
	profileRevisions map[string]domain.ProfileRevision
	// checkpoints stands in for profile_checkpoints; it is a slice so the zero value needs no init.
	checkpoints      []domain.ProfileCheckpoint
	templates        map[string]domain.Template
	templateSources  map[string]string
	templateVersions map[templateVersionKey]domain.TemplateVersion
	documents        map[string]domain.Document
	revisions        map[documentVersionKey]domain.DocumentRevision
	idempotency      map[idempotencyKey]domain.IdempotencyRecord
	artifacts        map[artifactKey]domain.Artifact
	artifactMu       *sync.Mutex

	// txMu stands in for SQLite's single writer.
	txMu sync.Mutex
	// failIdempotencySave makes the last write of a save fail.
	failIdempotencySave error
	// failRevisionRead, failSectionRead and failRevisionCreate fail those profile calls inside a write.
	failRevisionRead   error
	failSectionRead    error
	failRevisionCreate error
	pruneBatches       []int64
	// faults is shared with the transaction copy that InTx hands out.
	faults *faults
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		settings:         make(map[string]string),
		users:            make(map[string]domain.User),
		sessions:         make(map[string]domain.Session),
		apiTokens:        make(map[string]domain.APIToken),
		profileBasics:    make(map[string]domain.ProfileBasics),
		profileSections:  make(map[string]domain.ProfileSection),
		profileEntries:   make(map[string]domain.ProfileEntry),
		profileRevisions: make(map[string]domain.ProfileRevision),
		templates:        make(map[string]domain.Template),
		templateSources:  make(map[string]string),
		templateVersions: make(map[templateVersionKey]domain.TemplateVersion),
		documents:        make(map[string]domain.Document),
		revisions:        make(map[documentVersionKey]domain.DocumentRevision),
		idempotency:      make(map[idempotencyKey]domain.IdempotencyRecord),
		artifacts:        make(map[artifactKey]domain.Artifact),
		artifactMu:       &sync.Mutex{},
	}
}

func (s *fakeStore) Setting(_ context.Context, key string) (string, error) {
	if err := s.faults.hit("Setting"); err != nil {
		return *new(string), err
	}
	v, ok := s.settings[key]
	if !ok {
		return "", domain.ErrNotFound
	}
	return v, nil
}

func (s *fakeStore) SetSetting(_ context.Context, key, value string) error {
	if err := s.faults.hit("SetSetting"); err != nil {
		return err
	}
	s.settings[key] = value
	return nil
}

func (s *fakeStore) DeleteSetting(_ context.Context, key string) error {
	if err := s.faults.hit("DeleteSetting"); err != nil {
		return err
	}
	delete(s.settings, key)
	return nil
}

func (s *fakeStore) UserByID(_ context.Context, id string) (domain.User, error) {
	if err := s.faults.hit("UserByID"); err != nil {
		return *new(domain.User), err
	}
	u, ok := s.users[id]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return u, nil
}

func (s *fakeStore) UserByUsername(_ context.Context, username string) (domain.User, error) {
	if err := s.faults.hit("UserByUsername"); err != nil {
		return *new(domain.User), err
	}
	for _, u := range s.users {
		if u.Username == username {
			return u, nil
		}
	}
	return domain.User{}, domain.ErrNotFound
}

func (s *fakeStore) HasAdmin(_ context.Context) (bool, error) {
	if err := s.faults.hit("HasAdmin"); err != nil {
		return *new(bool), err
	}
	for _, u := range s.users {
		if u.Role == domain.RoleAdmin {
			return true, nil
		}
	}
	return false, nil
}

func (s *fakeStore) ListUsers(_ context.Context) ([]domain.User, error) {
	if err := s.faults.hit("ListUsers"); err != nil {
		return *new([]domain.User), err
	}
	out := make([]domain.User, 0, len(s.users))
	for _, u := range s.users {
		out = append(out, u)
	}
	return out, nil
}

func (s *fakeStore) CreateUser(_ context.Context, u domain.User) error {
	if err := s.faults.hit("CreateUser"); err != nil {
		return err
	}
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

func (s *fakeStore) DeleteUser(_ context.Context, id string) error {
	if err := s.faults.hit("DeleteUser"); err != nil {
		return err
	}
	if _, ok := s.users[id]; !ok {
		return domain.ErrNotFound
	}
	delete(s.users, id)
	return nil
}

func (s *fakeStore) UpdateUserPassword(_ context.Context, userID, passwordHash string, mustChangePassword bool) error {
	if err := s.faults.hit("UpdateUserPassword"); err != nil {
		return err
	}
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
	if err := s.faults.hit("SessionByTokenHash"); err != nil {
		return *new(domain.Session), err
	}
	for _, sess := range s.sessions {
		if sess.TokenHash == tokenHash {
			return sess, nil
		}
	}
	return domain.Session{}, domain.ErrNotFound
}

func (s *fakeStore) CreateSession(_ context.Context, sess domain.Session) error {
	if err := s.faults.hit("CreateSession"); err != nil {
		return err
	}
	s.sessions[sess.ID] = sess
	return nil
}

func (s *fakeStore) UpdateSessionExpiry(_ context.Context, sessionID string, expiresAt time.Time) error {
	if err := s.faults.hit("UpdateSessionExpiry"); err != nil {
		return err
	}
	sess, ok := s.sessions[sessionID]
	if !ok {
		return domain.ErrNotFound
	}
	sess.ExpiresAt = expiresAt
	s.sessions[sessionID] = sess
	return nil
}

func (s *fakeStore) DeleteSession(_ context.Context, sessionID string) error {
	if err := s.faults.hit("DeleteSession"); err != nil {
		return err
	}
	delete(s.sessions, sessionID)
	return nil
}

func (s *fakeStore) DeleteUserSessions(_ context.Context, userID string) error {
	if err := s.faults.hit("DeleteUserSessions"); err != nil {
		return err
	}
	for id, sess := range s.sessions {
		if sess.UserID == userID {
			delete(s.sessions, id)
		}
	}
	return nil
}

func (s *fakeStore) DeleteOtherUserSessions(_ context.Context, userID, keepSessionID string) error {
	if err := s.faults.hit("DeleteOtherUserSessions"); err != nil {
		return err
	}
	for id, sess := range s.sessions {
		if sess.UserID == userID && id != keepSessionID {
			delete(s.sessions, id)
		}
	}
	return nil
}

func (s *fakeStore) DeleteExpiredSessions(_ context.Context, now time.Time, limit int) (int64, error) {
	if err := s.faults.hit("DeleteExpiredSessions"); err != nil {
		return *new(int64), err
	}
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

func (s *fakeStore) APITokenByHash(_ context.Context, tokenHash string) (domain.APIToken, error) {
	if err := s.faults.hit("APITokenByHash"); err != nil {
		return *new(domain.APIToken), err
	}
	for _, tok := range s.apiTokens {
		if tok.TokenHash == tokenHash {
			return tok, nil
		}
	}
	return domain.APIToken{}, domain.ErrNotFound
}

func (s *fakeStore) ListAPITokens(_ context.Context, userID string) ([]domain.APIToken, error) {
	if err := s.faults.hit("ListAPITokens"); err != nil {
		return *new([]domain.APIToken), err
	}
	out := []domain.APIToken{}
	for _, tok := range s.apiTokens {
		if tok.UserID == userID && tok.RevokedAt == nil {
			out = append(out, tok)
		}
	}
	slices.SortFunc(out, func(a, b domain.APIToken) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}
		return cmp.Compare(b.ID, a.ID)
	})
	return out, nil
}

func (s *fakeStore) CreateAPIToken(_ context.Context, token domain.APIToken) error {
	if err := s.faults.hit("CreateAPIToken"); err != nil {
		return err
	}
	for _, existing := range s.apiTokens {
		if existing.TokenHash == token.TokenHash {
			return domain.ErrConflict
		}
	}
	s.apiTokens[token.ID] = token
	return nil
}

func (s *fakeStore) RevokeAPIToken(_ context.Context, userID, tokenID string, revokedAt time.Time) error {
	if err := s.faults.hit("RevokeAPIToken"); err != nil {
		return err
	}
	tok, ok := s.apiTokens[tokenID]
	if !ok || tok.UserID != userID || tok.RevokedAt != nil {
		return domain.ErrNotFound
	}
	rev := revokedAt.UTC()
	tok.RevokedAt = &rev
	s.apiTokens[tokenID] = tok
	return nil
}

func (s *fakeStore) TouchAPITokenLastUsed(_ context.Context, tokenID string, usedAt time.Time) error {
	if err := s.faults.hit("TouchAPITokenLastUsed"); err != nil {
		return err
	}
	tok, ok := s.apiTokens[tokenID]
	if !ok || tok.RevokedAt != nil {
		return nil
	}
	t := usedAt.UTC()
	if tok.LastUsedAt == nil || t.Sub(*tok.LastUsedAt) >= domain.LastUsedThrottle {
		tok.LastUsedAt = &t
		s.apiTokens[tokenID] = tok
	}
	return nil
}

func (s *fakeStore) DeleteUserAPITokens(_ context.Context, userID string) error {
	if err := s.faults.hit("DeleteUserAPITokens"); err != nil {
		return err
	}
	for id, tok := range s.apiTokens {
		if tok.UserID == userID {
			delete(s.apiTokens, id)
		}
	}
	return nil
}

func (s *fakeStore) ProfileBasicsByUser(_ context.Context, userID string) (domain.ProfileBasics, error) {
	if err := s.faults.hit("ProfileBasicsByUser"); err != nil {
		return *new(domain.ProfileBasics), err
	}
	b, ok := s.profileBasics[userID]
	if !ok {
		return domain.ProfileBasics{}, domain.ErrNotFound
	}
	return b, nil
}

func (s *fakeStore) UpsertProfileBasics(_ context.Context, b domain.ProfileBasics) error {
	if err := s.faults.hit("UpsertProfileBasics"); err != nil {
		return err
	}
	s.profileBasics[b.UserID] = b
	return nil
}

func (s *fakeStore) ListProfileSections(_ context.Context, userID string) ([]domain.ProfileSection, error) {
	if err := s.faults.hit("ListProfileSections"); err != nil {
		return *new([]domain.ProfileSection), err
	}
	out := []domain.ProfileSection{}
	for _, sec := range s.profileSections {
		if sec.UserID == userID && sec.DeletedAt == nil {
			sec.Entries = []domain.ProfileEntry{}
			out = append(out, sec)
		}
	}
	slices.SortFunc(out, func(a, b domain.ProfileSection) int {
		if c := cmp.Compare(a.SortOrder, b.SortOrder); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (s *fakeStore) CreateProfileSection(_ context.Context, sec domain.ProfileSection) error {
	if err := s.faults.hit("CreateProfileSection"); err != nil {
		return err
	}
	for _, existing := range s.profileSections {
		if existing.UserID == sec.UserID && existing.Slug == sec.Slug && existing.DeletedAt == nil && sec.DeletedAt == nil {
			return domain.ErrConflict
		}
	}
	sec.Version = max(sec.Version, 1)
	s.profileSections[sec.ID] = sec
	return nil
}

func (s *fakeStore) UpdateProfileSection(_ context.Context, sec domain.ProfileSection) error {
	if err := s.faults.hit("UpdateProfileSection"); err != nil {
		return err
	}
	cur, ok := s.profileSections[sec.ID]
	if !ok || cur.UserID != sec.UserID || cur.DeletedAt != nil {
		return domain.ErrNotFound
	}
	cur.Title, cur.IsHidden, cur.Version = sec.Title, sec.IsHidden, sec.Version
	s.profileSections[sec.ID] = cur
	return nil
}

func (s *fakeStore) SoftDeleteProfileSection(_ context.Context, userID, sectionID string, version int, deletedAt time.Time) error {
	if err := s.faults.hit("SoftDeleteProfileSection"); err != nil {
		return err
	}
	cur, ok := s.profileSections[sectionID]
	if !ok || cur.UserID != userID || cur.DeletedAt != nil {
		return domain.ErrNotFound
	}
	cur.DeletedAt, cur.Version = &deletedAt, version
	s.profileSections[sectionID] = cur
	return nil
}

func (s *fakeStore) SetProfileSectionPosition(_ context.Context, userID, sectionID string, sortOrder, version int) error {
	if err := s.faults.hit("SetProfileSectionPosition"); err != nil {
		return err
	}
	cur, ok := s.profileSections[sectionID]
	if !ok || cur.UserID != userID || cur.DeletedAt != nil {
		return domain.ErrNotFound
	}
	cur.SortOrder, cur.Version = sortOrder, version
	s.profileSections[sectionID] = cur
	return nil
}

func (s *fakeStore) SetProfileEntryPosition(_ context.Context, userID, entryID string, sortOrder, version int, updatedAt time.Time) error {
	if err := s.faults.hit("SetProfileEntryPosition"); err != nil {
		return err
	}
	cur, ok := s.profileEntries[entryID]
	if !ok || cur.UserID != userID || cur.DeletedAt != nil {
		return domain.ErrNotFound
	}
	cur.SortOrder, cur.Version, cur.UpdatedAt = sortOrder, version, updatedAt
	s.profileEntries[entryID] = cur
	return nil
}

func (s *fakeStore) ListProfileEntries(_ context.Context, userID string) ([]domain.ProfileEntry, error) {
	if err := s.faults.hit("ListProfileEntries"); err != nil {
		return *new([]domain.ProfileEntry), err
	}
	out := []domain.ProfileEntry{}
	for _, e := range s.profileEntries {
		if e.UserID == userID && e.DeletedAt == nil {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b domain.ProfileEntry) int {
		if c := cmp.Compare(a.SortOrder, b.SortOrder); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (s *fakeStore) CreateProfileEntry(_ context.Context, e domain.ProfileEntry) error {
	if err := s.faults.hit("CreateProfileEntry"); err != nil {
		return err
	}
	s.profileEntries[e.ID] = e
	return nil
}

func (s *fakeStore) ProfileSectionByID(_ context.Context, userID, sectionID string) (domain.ProfileSection, error) {
	if err := s.faults.hit("ProfileSectionByID"); err != nil {
		return *new(domain.ProfileSection), err
	}
	if s.failSectionRead != nil {
		return domain.ProfileSection{}, s.failSectionRead
	}
	sec, ok := s.profileSections[sectionID]
	if !ok || sec.UserID != userID || sec.DeletedAt != nil {
		return domain.ProfileSection{}, domain.ErrNotFound
	}
	sec.Entries = []domain.ProfileEntry{}
	return sec, nil
}

func (s *fakeStore) ProfileEntryByID(_ context.Context, userID, entryID string) (domain.ProfileEntry, error) {
	if err := s.faults.hit("ProfileEntryByID"); err != nil {
		return *new(domain.ProfileEntry), err
	}
	e, ok := s.profileEntries[entryID]
	if !ok || e.UserID != userID || e.DeletedAt != nil {
		return domain.ProfileEntry{}, domain.ErrNotFound
	}
	return e, nil
}

func (s *fakeStore) NextEntrySortOrder(_ context.Context, userID, sectionID string) (int, error) {
	if err := s.faults.hit("NextEntrySortOrder"); err != nil {
		return *new(int), err
	}
	next := 0
	for _, e := range s.profileEntries {
		if e.UserID == userID && e.SectionID == sectionID && e.DeletedAt == nil && e.SortOrder >= next {
			next = e.SortOrder + 1
		}
	}
	return next, nil
}

func (s *fakeStore) UpdateProfileEntry(_ context.Context, e domain.ProfileEntry) error {
	if err := s.faults.hit("UpdateProfileEntry"); err != nil {
		return err
	}
	cur, ok := s.profileEntries[e.ID]
	if !ok || cur.UserID != e.UserID || cur.DeletedAt != nil {
		return domain.ErrNotFound
	}
	cur.Data, cur.DisplayStyle, cur.IsFeatured = e.Data, e.DisplayStyle, e.IsFeatured
	cur.Version, cur.UpdatedAt = e.Version, e.UpdatedAt
	s.profileEntries[e.ID] = cur
	return nil
}

func (s *fakeStore) SoftDeleteProfileEntry(_ context.Context, userID, entryID string, version int, deletedAt time.Time) error {
	if err := s.faults.hit("SoftDeleteProfileEntry"); err != nil {
		return err
	}
	cur, ok := s.profileEntries[entryID]
	if !ok || cur.UserID != userID || cur.DeletedAt != nil {
		return domain.ErrNotFound
	}
	cur.DeletedAt, cur.Version, cur.UpdatedAt = &deletedAt, version, deletedAt
	s.profileEntries[entryID] = cur
	return nil
}

func (s *fakeStore) ListAllProfileSectionsForUser(_ context.Context, userID string) ([]domain.ProfileSection, error) {
	if err := s.faults.hit("ListAllProfileSectionsForUser"); err != nil {
		return *new([]domain.ProfileSection), err
	}
	out := []domain.ProfileSection{}
	for _, sec := range s.profileSections {
		if sec.UserID == userID {
			sec.Entries = []domain.ProfileEntry{}
			out = append(out, sec)
		}
	}
	slices.SortFunc(out, func(a, b domain.ProfileSection) int {
		return cmp.Or(cmp.Compare(a.SortOrder, b.SortOrder), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

func (s *fakeStore) ProfileEntriesByIDs(_ context.Context, userID string, ids []string) ([]domain.ProfileEntry, error) {
	if err := s.faults.hit("ProfileEntriesByIDs"); err != nil {
		return *new([]domain.ProfileEntry), err
	}
	out := []domain.ProfileEntry{}
	for _, id := range ids {
		if e, ok := s.profileEntries[id]; ok && e.UserID == userID {
			out = append(out, e)
		}
	}
	return out, nil
}

func (s *fakeStore) UpdateProfileSectionForRestore(_ context.Context, sec domain.ProfileSection) error {
	if err := s.faults.hit("UpdateProfileSectionForRestore"); err != nil {
		return err
	}
	cur, ok := s.profileSections[sec.ID]
	if !ok || cur.UserID != sec.UserID {
		return domain.ErrNotFound
	}
	cur.Title, cur.SortOrder, cur.IsHidden, cur.DeletedAt, cur.Version = sec.Title, sec.SortOrder, sec.IsHidden, sec.DeletedAt, sec.Version
	s.profileSections[sec.ID] = cur
	return nil
}

func (s *fakeStore) UpdateProfileEntryForRestore(_ context.Context, e domain.ProfileEntry) error {
	if err := s.faults.hit("UpdateProfileEntryForRestore"); err != nil {
		return err
	}
	cur, ok := s.profileEntries[e.ID]
	if !ok || cur.UserID != e.UserID {
		return domain.ErrNotFound
	}
	cur.SectionID, cur.Data, cur.DisplayStyle, cur.IsFeatured, cur.SortOrder = e.SectionID, e.Data, e.DisplayStyle, e.IsFeatured, e.SortOrder
	cur.DeletedAt, cur.UpdatedAt, cur.Version = e.DeletedAt, e.UpdatedAt, e.Version
	s.profileEntries[e.ID] = cur
	return nil
}

func (s *fakeStore) UpsertProfileBasicsForRestore(ctx context.Context, b domain.ProfileBasics) error {
	if err := s.faults.hit("UpsertProfileBasicsForRestore"); err != nil {
		return err
	}
	return s.UpsertProfileBasics(ctx, b)
}

func (s *fakeStore) LatestProfileRevision(_ context.Context, userID string) (domain.ProfileRevision, error) {
	if err := s.faults.hit("LatestProfileRevision"); err != nil {
		return *new(domain.ProfileRevision), err
	}
	if s.failRevisionRead != nil {
		return domain.ProfileRevision{}, s.failRevisionRead
	}
	var latest domain.ProfileRevision
	found := false
	for _, r := range s.profileRevisions {
		if r.UserID == userID && (!found || r.Version > latest.Version) {
			latest, found = r, true
		}
	}
	if !found {
		return domain.ProfileRevision{}, domain.ErrNotFound
	}
	return latest, nil
}

func (s *fakeStore) ListProfileRevisions(_ context.Context, userID string, beforeVersion *int, limit int) ([]domain.ProfileRevisionSummary, error) {
	if err := s.faults.hit("ListProfileRevisions"); err != nil {
		return *new([]domain.ProfileRevisionSummary), err
	}
	var rows []domain.ProfileRevision
	for _, r := range s.profileRevisions {
		if r.UserID == userID && (beforeVersion == nil || r.Version < *beforeVersion) {
			rows = append(rows, r)
		}
	}
	slices.SortFunc(rows, func(a, b domain.ProfileRevision) int { return cmp.Compare(b.Version, a.Version) })
	if len(rows) > limit {
		rows = rows[:limit]
	}
	out := make([]domain.ProfileRevisionSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, s.revisionSummary(r))
	}
	return out, nil
}

func (s *fakeStore) GetProfileRevision(_ context.Context, userID, revisionID string) (domain.ProfileRevisionDetail, error) {
	if err := s.faults.hit("GetProfileRevision"); err != nil {
		return *new(domain.ProfileRevisionDetail), err
	}
	r, ok := s.profileRevisions[revisionID]
	if !ok || r.UserID != userID {
		return domain.ProfileRevisionDetail{}, domain.ErrNotFound
	}
	return domain.ProfileRevisionDetail{
		ProfileRevisionSummary: s.revisionSummary(r), SnapshotJSON: r.SnapshotJSON, SnapshotSchemaVersion: r.SnapshotSchemaVersion,
	}, nil
}

func (s *fakeStore) revisionSummary(r domain.ProfileRevision) domain.ProfileRevisionSummary {
	sum := domain.ProfileRevisionSummary{
		ID: r.ID, Version: r.Version, CreatedAt: r.CreatedAt, CreatedBy: r.CreatedBy, APITokenID: r.APITokenID, ChangeSummary: r.ChangeSummary,
	}
	// Like the SQLite left join: a missing or another member's token leaves the name null.
	if r.APITokenID != nil {
		if tok, ok := s.apiTokens[*r.APITokenID]; ok && tok.UserID == r.UserID {
			sum.TokenName = &tok.Name
		}
	}
	return sum
}

func (s *fakeStore) CreateProfileRevision(_ context.Context, rev domain.ProfileRevision) error {
	if err := s.faults.hit("CreateProfileRevision"); err != nil {
		return err
	}
	if s.failRevisionCreate != nil {
		return s.failRevisionCreate
	}
	s.profileRevisions[rev.ID] = rev
	return nil
}

func (s *fakeStore) ProfileCheckpointsByRevisions(_ context.Context, userID string, revisionIDs []string) (map[string][]domain.ProfileCheckpoint, error) {
	if err := s.faults.hit("ProfileCheckpointsByRevisions"); err != nil {
		return *new(map[string][]domain.ProfileCheckpoint), err
	}
	out := map[string][]domain.ProfileCheckpoint{}
	for _, c := range s.checkpoints {
		if rev, ok := s.profileRevisions[c.RevisionID]; ok && rev.UserID == userID && slices.Contains(revisionIDs, c.RevisionID) {
			out[c.RevisionID] = append(out[c.RevisionID], c)
		}
	}
	for _, list := range out {
		slices.SortFunc(list, func(a, b domain.ProfileCheckpoint) int {
			return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.Name, b.Name))
		})
	}
	return out, nil
}

func (s *fakeStore) CheckpointCountForRevision(_ context.Context, userID, revisionID string) (int, error) {
	if err := s.faults.hit("CheckpointCountForRevision"); err != nil {
		return *new(int), err
	}
	if rev, ok := s.profileRevisions[revisionID]; !ok || rev.UserID != userID {
		return 0, domain.ErrNotFound
	}
	n := 0
	for _, c := range s.checkpoints {
		if c.RevisionID == revisionID {
			n++
		}
	}
	return n, nil
}

func (s *fakeStore) CreateProfileCheckpoint(_ context.Context, c domain.ProfileCheckpoint) error {
	if err := s.faults.hit("CreateProfileCheckpoint"); err != nil {
		return err
	}
	for _, existing := range s.checkpoints {
		if existing.RevisionID == c.RevisionID && existing.Name == c.Name {
			return fmt.Errorf("duplicate checkpoint: %w %w", domain.ErrConflict, &domain.Error{
				Code: "conflict", Message: "That checkpoint name is already used on this revision",
				Details: []domain.Detail{{Field: "name", Message: "Choose a different name"}},
			})
		}
	}
	s.checkpoints = append(s.checkpoints, c)
	return nil
}

func (s *fakeStore) DeleteUserProfileCheckpoints(_ context.Context, userID string) error {
	if err := s.faults.hit("DeleteUserProfileCheckpoints"); err != nil {
		return err
	}
	s.checkpoints = slices.DeleteFunc(s.checkpoints, func(c domain.ProfileCheckpoint) bool {
		return s.profileRevisions[c.RevisionID].UserID == userID
	})
	return nil
}

func (s *fakeStore) DeleteUserProfileRevisions(_ context.Context, userID string) error {
	if err := s.faults.hit("DeleteUserProfileRevisions"); err != nil {
		return err
	}
	// Mirrors the foreign key: a revision with a checkpoint cannot be deleted.
	for _, c := range s.checkpoints {
		if s.profileRevisions[c.RevisionID].UserID == userID {
			return errors.New("FOREIGN KEY constraint failed: checkpoints still reference this member's revisions")
		}
	}
	for id, rev := range s.profileRevisions {
		if rev.UserID == userID {
			delete(s.profileRevisions, id)
		}
	}
	return nil
}

func (s *fakeStore) DeleteUserProfileEntries(_ context.Context, userID string) error {
	if err := s.faults.hit("DeleteUserProfileEntries"); err != nil {
		return err
	}
	for id, e := range s.profileEntries {
		if e.UserID == userID {
			delete(s.profileEntries, id)
		}
	}
	return nil
}

func (s *fakeStore) DeleteUserProfileSections(_ context.Context, userID string) error {
	if err := s.faults.hit("DeleteUserProfileSections"); err != nil {
		return err
	}
	for id, sec := range s.profileSections {
		if sec.UserID == userID {
			delete(s.profileSections, id)
		}
	}
	return nil
}

func (s *fakeStore) DeleteUserProfileBasics(_ context.Context, userID string) error {
	if err := s.faults.hit("DeleteUserProfileBasics"); err != nil {
		return err
	}
	delete(s.profileBasics, userID)
	return nil
}

func (s *fakeStore) InTx(_ context.Context, fn func(domain.Tx) error) error {
	if err := s.faults.hit("InTx"); err != nil {
		return err
	}
	s.txMu.Lock()
	defer s.txMu.Unlock()
	tx := &fakeStore{
		faults:              s.faults,
		documents:           maps.Clone(s.documents),
		revisions:           maps.Clone(s.revisions),
		idempotency:         maps.Clone(s.idempotency),
		failIdempotencySave: s.failIdempotencySave,
		failRevisionRead:    s.failRevisionRead,
		failSectionRead:     s.failSectionRead,
		failRevisionCreate:  s.failRevisionCreate,
		// Artifacts are shared, not copied: a stored artifact is never rolled back.
		artifacts:        s.artifacts,
		artifactMu:       s.artifactMu,
		settings:         maps.Clone(s.settings),
		users:            maps.Clone(s.users),
		sessions:         maps.Clone(s.sessions),
		apiTokens:        maps.Clone(s.apiTokens),
		profileBasics:    maps.Clone(s.profileBasics),
		profileSections:  maps.Clone(s.profileSections),
		profileEntries:   maps.Clone(s.profileEntries),
		profileRevisions: maps.Clone(s.profileRevisions),
		checkpoints:      slices.Clone(s.checkpoints),
		templates:        maps.Clone(s.templates),
		templateSources:  maps.Clone(s.templateSources),
		templateVersions: maps.Clone(s.templateVersions),
	}
	if err := fn(tx); err != nil {
		return err
	}
	if err := s.faults.hit("Commit"); err != nil {
		return err
	}
	s.settings = tx.settings
	s.users = tx.users
	s.sessions = tx.sessions
	s.apiTokens = tx.apiTokens
	s.profileBasics = tx.profileBasics
	s.profileSections = tx.profileSections
	s.profileEntries = tx.profileEntries
	s.profileRevisions = tx.profileRevisions
	s.checkpoints = tx.checkpoints
	s.templates = tx.templates
	s.templateSources = tx.templateSources
	s.templateVersions = tx.templateVersions
	s.documents = tx.documents
	s.revisions = tx.revisions
	s.idempotency = tx.idempotency
	s.pruneBatches = append(s.pruneBatches, tx.pruneBatches...)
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

func TestSetPasswordForAdmin(t *testing.T) {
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

	if err := application.SetPassword(ctx, "admin", "recovered-secret-pass"); err != nil {
		t.Fatalf("SetPassword: %v", err)
	}
	updated, _ := store.UserByUsername(ctx, "admin")
	if updated.PasswordHash != "phc:recovered-secret-pass" || updated.MustChangePassword {
		t.Errorf("unexpected recovered admin: %+v", updated)
	}
	if len(store.sessions) != 0 {
		t.Errorf("sessions were not revoked: %+v", store.sessions)
	}

	// Invalid inputs and unknown user fail without modifying admin.
	if err := application.SetPassword(ctx, "BadUser", "recovered-secret-pass"); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("bad username = %v, want ErrInvalidInput", err)
	}
	if err := application.SetPassword(ctx, "admin", "short"); !errors.Is(err, domain.ErrInvalidInput) {
		t.Errorf("short password = %v, want ErrInvalidInput", err)
	}
	if err := application.SetPassword(ctx, "nobody", "recovered-secret-pass"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("unknown user = %v, want ErrNotFound", err)
	}
	adminAfter, _ := store.UserByUsername(ctx, "admin")
	if !strings.EqualFold(adminAfter.PasswordHash, "phc:recovered-secret-pass") {
		t.Errorf("admin hash changed after failed calls: %q", adminAfter.PasswordHash)
	}
}
