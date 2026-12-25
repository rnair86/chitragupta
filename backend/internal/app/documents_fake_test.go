package app

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

type documentVersionKey struct {
	documentID string
	version    int
}

type idempotencyKey struct{ tokenID, key string }

func (s *fakeStore) DocumentByID(_ context.Context, userID, documentID string) (domain.Document, error) {
	if err := s.faults.hit("DocumentByID"); err != nil {
		return *new(domain.Document), err
	}
	return s.ownDocument(userID, documentID)
}

func (s *fakeStore) ownDocument(userID, documentID string) (domain.Document, error) {
	d, ok := s.documents[documentID]
	if !ok || d.UserID != userID {
		return domain.Document{}, domain.ErrNotFound
	}
	return d, nil
}

func (s *fakeStore) DocumentRevision(ctx context.Context, userID, documentID string, version int) (domain.DocumentRevision, error) {
	if err := s.faults.hit("DocumentRevision"); err != nil {
		return *new(domain.DocumentRevision), err
	}
	if _, err := s.ownDocument(userID, documentID); err != nil {
		return domain.DocumentRevision{}, err
	}
	rev, ok := s.revisions[documentVersionKey{documentID, version}]
	if !ok {
		return domain.DocumentRevision{}, domain.ErrNotFound
	}
	rev.APITokenName = s.apiTokens[rev.APITokenID].Name
	return rev, nil
}

func (s *fakeStore) DocumentRevisionByRequestKey(_ context.Context, userID, requestKey string) (domain.DocumentRevision, error) {
	if err := s.faults.hit("DocumentRevisionByRequestKey"); err != nil {
		return domain.DocumentRevision{}, err
	}
	for key, rev := range s.revisions {
		if _, err := s.ownDocument(userID, key.documentID); err == nil && requestKey != "" && rev.RequestKey == requestKey {
			rev.APITokenName = s.apiTokens[rev.APITokenID].Name
			return rev, nil
		}
	}
	return domain.DocumentRevision{}, domain.ErrNotFound
}

func (s *fakeStore) CreateDocument(_ context.Context, d domain.Document) error {
	if err := s.faults.hit("CreateDocument"); err != nil {
		return err
	}
	s.documents[d.ID] = d
	return nil
}

func (s *fakeStore) UpdateDocument(ctx context.Context, d domain.Document) error {
	if err := s.faults.hit("UpdateDocument"); err != nil {
		return err
	}
	if _, err := s.ownDocument(d.UserID, d.ID); err != nil {
		return err
	}
	s.documents[d.ID] = d
	return nil
}

func (s *fakeStore) CreateDocumentRevision(_ context.Context, rev domain.DocumentRevision) error {
	if err := s.faults.hit("CreateDocumentRevision"); err != nil {
		return err
	}
	key := documentVersionKey{rev.DocumentID, rev.Version}
	if _, ok := s.revisions[key]; ok {
		return domain.ErrConflict
	}
	s.revisions[key] = rev
	return nil
}

func (s *fakeStore) DeleteUserDocuments(context.Context, string) error {
	return s.faults.hit("DeleteUserDocuments")
}

func (s *fakeStore) IdempotencyRecord(_ context.Context, tokenID, key string) (domain.IdempotencyRecord, error) {
	if err := s.faults.hit("IdempotencyRecord"); err != nil {
		return *new(domain.IdempotencyRecord), err
	}
	rec, ok := s.idempotency[idempotencyKey{tokenID, key}]
	if !ok {
		return domain.IdempotencyRecord{}, domain.ErrNotFound
	}
	return rec, nil
}

func (s *fakeStore) SaveIdempotencyRecord(_ context.Context, rec domain.IdempotencyRecord) error {
	if err := s.faults.hit("SaveIdempotencyRecord"); err != nil {
		return err
	}
	if s.failIdempotencySave != nil {
		return s.failIdempotencySave
	}
	rec.CreatedAt = rec.CreatedAt.Truncate(time.Millisecond) // as SQLite stores it
	s.idempotency[idempotencyKey{rec.APITokenID, rec.Key}] = rec
	return nil
}

func (s *fakeStore) DeleteExpiredIdempotencyKeys(_ context.Context, cutoff time.Time, limit int) (int64, error) {
	if err := s.faults.hit("DeleteExpiredIdempotencyKeys"); err != nil {
		return *new(int64), err
	}
	var expired []idempotencyKey
	for key, rec := range s.idempotency {
		if !rec.CreatedAt.After(cutoff) {
			expired = append(expired, key)
		}
	}
	for _, key := range expired[:min(limit, len(expired))] {
		delete(s.idempotency, key)
	}
	n := int64(min(limit, len(expired)))
	s.pruneBatches = slices.Concat(s.pruneBatches, []int64{n})
	return n, nil
}

func (s *fakeStore) DeleteUserIdempotencyKeys(context.Context, string) error {
	return s.faults.hit("DeleteUserIdempotencyKeys")
}

func (s *fakeStore) View(_ context.Context, fn func(domain.Reader) error) error {
	if err := s.faults.hit("View"); err != nil {
		return err
	}
	s.txMu.Lock()
	defer s.txMu.Unlock()
	return fn(s)
}

func (s *fakeStore) ListDocuments(_ context.Context, userID string) ([]domain.Document, error) {
	if err := s.faults.hit("ListDocuments"); err != nil {
		return *new([]domain.Document), err
	}
	var out []domain.Document
	for _, d := range s.documents {
		if d.UserID == userID {
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b domain.Document) int {
		return cmp.Or(b.UpdatedAt.Compare(a.UpdatedAt), cmp.Compare(b.ID, a.ID))
	})
	return out, nil
}

func (s *fakeStore) ListDocumentRevisions(ctx context.Context, userID, documentID string) ([]domain.DocumentRevision, error) {
	if err := s.faults.hit("ListDocumentRevisions"); err != nil {
		return *new([]domain.DocumentRevision), err
	}
	if _, err := s.ownDocument(userID, documentID); err != nil {
		return nil, nil
	}
	var out []domain.DocumentRevision
	for key, rev := range s.revisions {
		if key.documentID == documentID {
			rev.ContentJSON, rev.ThemeSnapshotJSON, rev.ThemeOverridesJSON = "", "", ""
			rev.APITokenName = s.apiTokens[rev.APITokenID].Name
			out = append(out, rev)
		}
	}
	slices.SortFunc(out, func(a, b domain.DocumentRevision) int { return cmp.Compare(b.Version, a.Version) })
	return out, nil
}

type artifactKey struct{ revisionID, format string }

func (s *fakeStore) ArtifactByRevision(_ context.Context, revisionID, format string) (domain.Artifact, error) {
	if err := s.faults.hit("ArtifactByRevision"); err != nil {
		return *new(domain.Artifact), err
	}
	s.artifactMu.Lock()
	defer s.artifactMu.Unlock()
	a, ok := s.artifacts[artifactKey{revisionID, format}]
	if !ok {
		return domain.Artifact{}, domain.ErrNotFound
	}
	return a, nil
}

func (s *fakeStore) ArtifactMetaByRevision(ctx context.Context, revisionID, format string) (domain.Artifact, error) {
	if err := s.faults.hit("ArtifactMetaByRevision"); err != nil {
		return *new(domain.Artifact), err
	}
	a, err := s.ArtifactByRevision(ctx, revisionID, format)
	a.Bytes = nil
	return a, err
}

func (s *fakeStore) SaveArtifact(_ context.Context, a domain.Artifact) error {
	if err := s.faults.hit("SaveArtifact"); err != nil {
		return err
	}
	s.artifactMu.Lock()
	defer s.artifactMu.Unlock()
	key := artifactKey{a.RevisionID, a.Format}
	if _, ok := s.artifacts[key]; !ok {
		s.artifacts[key] = a
	}
	return nil
}

func (s *fakeStore) DeleteUserArtifacts(context.Context, string) error {
	return s.faults.hit("DeleteUserArtifacts")
}
