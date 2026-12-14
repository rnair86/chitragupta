package app

import (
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
	d, ok := s.documents[documentID]
	if !ok || d.UserID != userID {
		return domain.Document{}, domain.ErrNotFound
	}
	return d, nil
}

func (s *fakeStore) DocumentRevision(ctx context.Context, userID, documentID string, version int) (domain.DocumentRevision, error) {
	if _, err := s.DocumentByID(ctx, userID, documentID); err != nil {
		return domain.DocumentRevision{}, err
	}
	rev, ok := s.revisions[documentVersionKey{documentID, version}]
	if !ok {
		return domain.DocumentRevision{}, domain.ErrNotFound
	}
	return rev, nil
}

func (s *fakeStore) CreateDocument(_ context.Context, d domain.Document) error {
	s.documents[d.ID] = d
	return nil
}

func (s *fakeStore) UpdateDocument(ctx context.Context, d domain.Document) error {
	if _, err := s.DocumentByID(ctx, d.UserID, d.ID); err != nil {
		return err
	}
	s.documents[d.ID] = d
	return nil
}

func (s *fakeStore) CreateDocumentRevision(_ context.Context, rev domain.DocumentRevision) error {
	key := documentVersionKey{rev.DocumentID, rev.Version}
	if _, ok := s.revisions[key]; ok {
		return domain.ErrConflict
	}
	s.revisions[key] = rev
	return nil
}

func (s *fakeStore) DeleteUserDocuments(context.Context, string) error { return nil }

func (s *fakeStore) IdempotencyRecord(_ context.Context, tokenID, key string) (domain.IdempotencyRecord, error) {
	rec, ok := s.idempotency[idempotencyKey{tokenID, key}]
	if !ok {
		return domain.IdempotencyRecord{}, domain.ErrNotFound
	}
	return rec, nil
}

func (s *fakeStore) SaveIdempotencyRecord(_ context.Context, rec domain.IdempotencyRecord) error {
	if s.failIdempotencySave != nil {
		return s.failIdempotencySave
	}
	rec.CreatedAt = rec.CreatedAt.Truncate(time.Millisecond) // as SQLite stores it
	s.idempotency[idempotencyKey{rec.APITokenID, rec.Key}] = rec
	return nil
}

func (s *fakeStore) DeleteExpiredIdempotencyKeys(_ context.Context, cutoff time.Time, limit int) (int64, error) {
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

func (s *fakeStore) DeleteUserIdempotencyKeys(context.Context, string) error { return nil }
