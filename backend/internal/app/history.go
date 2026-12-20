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
		summaries, err := withCheckpoints(ctx, r, userID, rows)
		if err != nil {
			return err
		}
		page.Revisions = append(page.Revisions, summaries...)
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
	var (
		stored  domain.ProfileRevisionDetail
		summary RevisionSummary
	)
	err := a.store.View(ctx, func(r domain.Reader) error {
		var err error
		stored, err = r.GetProfileRevision(ctx, userID, revisionID)
		if err != nil {
			return err
		}
		summaries, err := withCheckpoints(ctx, r, userID, []domain.ProfileRevisionSummary{stored.ProfileRevisionSummary})
		if err != nil {
			return err
		}
		summary = summaries[0]
		return nil
	})
	if err != nil {
		return RevisionDetail{}, fmt.Errorf("reading profile revision: %w", err)
	}
	snapshot, err := domain.DecodeProfileSnapshot([]byte(stored.SnapshotJSON), stored.SnapshotSchemaVersion)
	if err != nil {
		return RevisionDetail{}, fmt.Errorf("decoding profile revision %s: %w", stored.ID, err)
	}
	return RevisionDetail{
		RevisionSummary: summary,
		Snapshot:        snapshot,
	}, nil
}

// withCheckpoints attaches each revision's checkpoints with one query for the whole page.
func withCheckpoints(ctx context.Context, r domain.Reader, userID string, rows []domain.ProfileRevisionSummary) ([]RevisionSummary, error) {
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	byRevision, err := r.ProfileCheckpointsByRevisions(ctx, userID, ids)
	if err != nil {
		return nil, fmt.Errorf("loading checkpoints: %w", err)
	}
	out := make([]RevisionSummary, 0, len(rows))
	for _, row := range rows {
		checkpoints := make([]RevisionCheckpoint, 0, len(byRevision[row.ID]))
		for _, c := range byRevision[row.ID] {
			checkpoints = append(checkpoints, RevisionCheckpoint{Name: c.Name, CreatedAt: c.CreatedAt})
		}
		out = append(out, RevisionSummary{ProfileRevisionSummary: row, Checkpoints: checkpoints})
	}
	return out, nil
}

// CreateProfileCheckpoint names one of the member's revisions. It writes no profile row and appends
// no revision, so the live profile and the revision count are unchanged.
func (a *App) CreateProfileCheckpoint(ctx context.Context, userID, revisionID, name string) (RevisionCheckpoint, error) {
	name, err := domain.ValidateCheckpointName(name)
	if err != nil {
		return RevisionCheckpoint{}, err
	}
	checkpoint := domain.ProfileCheckpoint{RevisionID: revisionID, Name: name, CreatedAt: a.now().UTC().Truncate(time.Millisecond)}
	err = a.store.InTx(ctx, func(tx domain.Tx) error {
		// Ownership and the per-revision cap share one query and one transaction with the insert, so
		// a revision cannot change hands or fill up in between. It never reads the snapshot.
		count, err := tx.CheckpointCountForRevision(ctx, userID, revisionID)
		if err != nil {
			return fmt.Errorf("counting checkpoints: %w", err)
		}
		if count >= domain.MaxCheckpointsPerRevision {
			return domain.CheckpointLimitError()
		}
		return tx.CreateProfileCheckpoint(ctx, checkpoint)
	})
	if err != nil {
		return RevisionCheckpoint{}, fmt.Errorf("creating profile checkpoint: %w", err)
	}
	return RevisionCheckpoint{Name: checkpoint.Name, CreatedAt: checkpoint.CreatedAt}, nil
}
