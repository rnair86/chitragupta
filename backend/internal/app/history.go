package app

import (
	"context"
	"fmt"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// RevisionPageSize is the fixed number of revision summaries per history page.
const RevisionPageSize = 25

// RevisionCheckpoint is a named marker on a revision.
type RevisionCheckpoint struct {
	Name      string
	CreatedAt time.Time
}

// RevisionSummary is a revision's metadata with its checkpoints, which are always non-nil.
type RevisionSummary struct {
	domain.ProfileRevisionSummary
	Checkpoints []RevisionCheckpoint
}

// RevisionPage is one page of history, newest first. NextBeforeVersion is nil on the last page.
type RevisionPage struct {
	Revisions         []RevisionSummary
	NextBeforeVersion *int
}

// RevisionDetail is a revision summary plus its decoded snapshot.
type RevisionDetail struct {
	RevisionSummary
	Snapshot domain.SnapshotContent
}

// ListProfileRevisions returns up to RevisionPageSize of the member's revisions with a version below
// beforeVersion (all when nil). The cursor is a version number, so saves made while paging neither
// skip nor repeat older items.
func (a *App) ListProfileRevisions(ctx context.Context, userID string, beforeVersion *int) (RevisionPage, error) {
	page := RevisionPage{Revisions: []RevisionSummary{}}
	err := a.store.View(ctx, func(r domain.Reader) error {
		// One extra row tells whether an older revision exists.
		rows, err := r.ListProfileRevisions(ctx, userID, beforeVersion, RevisionPageSize+1)
		if err != nil {
			return err
		}
		if len(rows) > RevisionPageSize {
			rows = rows[:RevisionPageSize]
			next := rows[len(rows)-1].Version
			page.NextBeforeVersion = &next
		}
		for _, row := range rows {
			page.Revisions = append(page.Revisions, RevisionSummary{ProfileRevisionSummary: row, Checkpoints: []RevisionCheckpoint{}})
		}
		return nil
	})
	if err != nil {
		return RevisionPage{}, fmt.Errorf("listing profile revisions: %w", err)
	}
	return page, nil
}

// GetProfileRevision returns one of the member's revisions with its decoded snapshot. A stored
// snapshot that cannot be decoded, or whose version disagrees with its column, is internal_error.
func (a *App) GetProfileRevision(ctx context.Context, userID, revisionID string) (RevisionDetail, error) {
	var stored domain.ProfileRevisionDetail
	err := a.store.View(ctx, func(r domain.Reader) error {
		var err error
		stored, err = r.GetProfileRevision(ctx, userID, revisionID)
		return err
	})
	if err != nil {
		return RevisionDetail{}, fmt.Errorf("reading profile revision: %w", err)
	}
	snapshot, err := domain.DecodeProfileSnapshot([]byte(stored.SnapshotJSON), stored.SnapshotSchemaVersion)
	if err != nil {
		return RevisionDetail{}, fmt.Errorf("decoding profile revision %s: %w", stored.ID, err)
	}
	return RevisionDetail{
		RevisionSummary: RevisionSummary{ProfileRevisionSummary: stored.ProfileRevisionSummary, Checkpoints: []RevisionCheckpoint{}},
		Snapshot:        snapshot,
	}, nil
}
