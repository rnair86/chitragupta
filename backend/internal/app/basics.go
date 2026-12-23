package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// BasicsInput is one explicit save of a member's basics (rest-routes 4.2). It replaces every field.
type BasicsInput struct {
	ExpectedVersion int
	Name            string
	Title           string
	Email           string
	Phone           string
	Location        domain.Location
	Links           []domain.Link
	SummaryVariants []domain.SummaryVariant
	// Custom is the raw JSON object; the app decodes it so the number rules see the original tokens.
	Custom json.RawMessage
}

// SaveProfileBasics writes the member's basics and, in the same transaction, appends a revision
// when the profile's canonical snapshot differs from the latest revision. The session is checked
// again first inside the transaction so a revoked or gated session cannot write.
func (a *App) SaveProfileBasics(ctx context.Context, session domain.Session, in BasicsInput) (domain.ProfileBasics, error) {
	valid, err := normalizeBasics(session.UserID, in)
	if err != nil {
		return domain.ProfileBasics{}, err
	}
	var saved domain.ProfileBasics
	err = a.store.InTx(ctx, func(tx domain.Tx) error {
		user, err := a.checkSessionInTx(ctx, tx, session)
		if err != nil {
			return err
		}
		valid.UserID = user.ID
		saved, err = a.writeProfileBasics(ctx, tx, user.ID, in.ExpectedVersion, valid)
		return err
	})
	if err != nil {
		return domain.ProfileBasics{}, err
	}
	return saved, nil
}

// SaveSeedProfileBasics writes the seed member's basics without a browser session. Only the seed
// command uses it; browser routes call SaveProfileBasics so the session re-check runs.
func (a *App) SaveSeedProfileBasics(ctx context.Context, userID string, in BasicsInput) (domain.ProfileBasics, error) {
	valid, err := normalizeBasics(userID, in)
	if err != nil {
		return domain.ProfileBasics{}, err
	}
	var saved domain.ProfileBasics
	err = a.store.InTx(ctx, func(tx domain.Tx) error {
		saved, err = a.writeProfileBasics(ctx, tx, userID, in.ExpectedVersion, valid)
		return err
	})
	if err != nil {
		return domain.ProfileBasics{}, err
	}
	return saved, nil
}

func (a *App) writeProfileBasics(ctx context.Context, tx domain.Tx, userID string, expectedVersion int, valid domain.ProfileBasics) (domain.ProfileBasics, error) {
	starting, err := a.startingSnapshot(ctx, tx, userID)
	if err != nil {
		return domain.ProfileBasics{}, err
	}
	current, err := currentBasics(ctx, tx, userID)
	if err != nil {
		return domain.ProfileBasics{}, err
	}
	if expectedVersion != current.Version {
		return domain.ProfileBasics{}, fmt.Errorf("saving profile basics at version %d, stored %d: %w %w",
			expectedVersion, current.Version, domain.ErrConflict, &domain.Error{
				Code:    "conflict",
				Message: "Your basics changed since you loaded them",
				Details: []domain.Detail{{Field: "expected_version", Message: "basics changed since you loaded them"}},
			})
	}

	// An unchanged save still runs the revision check: after a snapshot schema bump the same content
	// hashes differently (profile-snapshot.v1 section 3).
	saved, err := storeBasics(ctx, tx, current, valid)
	if err != nil {
		return domain.ProfileBasics{}, err
	}
	if _, err := a.appendRevisionIfChanged(ctx, tx, userID, browserWriter, starting, ""); err != nil {
		return domain.ProfileBasics{}, err
	}
	return saved, nil
}

// currentBasics reads the member's basics, or the version 0 state before their first save.
func currentBasics(ctx context.Context, tx domain.Tx, userID string) (domain.ProfileBasics, error) {
	current, err := tx.ProfileBasicsByUser(ctx, userID)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.EmptyProfileBasics(userID), nil
	}
	if err != nil {
		return domain.ProfileBasics{}, fmt.Errorf("reading profile basics: %w", err)
	}
	return current, nil
}

// storeBasics writes next over current at the following version and returns the stored row. Equal
// content keeps the row and its version.
func storeBasics(ctx context.Context, tx domain.Tx, current, next domain.ProfileBasics) (domain.ProfileBasics, error) {
	next.UserID = current.UserID
	next.Version = current.Version + 1
	if current.Version > 0 && current.SameContent(next) {
		return current, nil
	}
	if err := tx.UpsertProfileBasics(ctx, next); err != nil {
		return domain.ProfileBasics{}, fmt.Errorf("writing profile basics: %w", err)
	}
	return next, nil
}

// startingSnapshot returns the member's untouched profile when they have no revision yet, and nil
// otherwise. Call it before the transaction's first write so it captures the state before the change.
func (a *App) startingSnapshot(ctx context.Context, tx domain.Tx, userID string) (*domain.ProfileSnapshot, error) {
	_, err := tx.LatestProfileRevision(ctx, userID)
	switch {
	case err == nil:
		return nil, nil
	case !errors.Is(err, domain.ErrNotFound):
		return nil, fmt.Errorf("reading the latest profile revision: %w", err)
	}
	profile, err := loadProfile(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	snap, err := domain.NewProfileSnapshot(profile)
	if err != nil {
		return nil, err
	}
	return &snap, nil
}

// writeActor is who a profile revision is recorded as. apiTokenID is nil for a browser write.
type writeActor struct {
	createdBy  string
	apiTokenID *string
}

var browserWriter = writeActor{createdBy: "user"}

// appendRevisionIfChanged snapshots the profile as the transaction sees it and appends a revision
// unless the snapshot hashes the same as the member's latest revision (profile-snapshot.v1 section 3).
// starting is the pre-change snapshot from startingSnapshot (nil when the member already has
// revisions). A member's first changing write appends it as version 1 ("Starting profile") before
// the change; a first write that leaves the content as it was appends nothing.
// It returns the revision recording this write, or nil when it appended none.
func (a *App) appendRevisionIfChanged(ctx context.Context, tx domain.Tx, userID string, actor writeActor, starting *domain.ProfileSnapshot, changeSummary string) (*domain.ProfileRevision, error) {
	profile, err := loadProfile(ctx, tx, userID)
	if err != nil {
		return nil, err
	}
	snap, err := domain.NewProfileSnapshot(profile)
	if err != nil {
		return nil, err
	}
	nextVersion := 1
	if starting != nil {
		if starting.ContentHash == snap.ContentHash {
			return nil, nil
		}
		if _, err := a.createRevision(ctx, tx, userID, 1, *starting, "Starting profile", writeActor{createdBy: "system"}); err != nil {
			return nil, err
		}
		nextVersion = 2
	} else {
		latest, err := tx.LatestProfileRevision(ctx, userID)
		switch {
		case errors.Is(err, domain.ErrNotFound):
		case err != nil:
			return nil, fmt.Errorf("reading the latest profile revision: %w", err)
		case latest.ContentHash == snap.ContentHash:
			return nil, nil
		default:
			nextVersion = latest.Version + 1
		}
	}
	return a.createRevision(ctx, tx, userID, nextVersion, snap, changeSummary, actor)
}

func (a *App) createRevision(ctx context.Context, tx domain.Tx, userID string, version int, snap domain.ProfileSnapshot, changeSummary string, actor writeActor) (*domain.ProfileRevision, error) {
	rev := domain.ProfileRevision{
		ID:                    domain.NewID(),
		UserID:                userID,
		Version:               version,
		SnapshotJSON:          string(snap.JSON),
		SnapshotSchemaVersion: snap.SchemaVersion,
		ContentHash:           snap.ContentHash,
		CreatedBy:             actor.createdBy,
		APITokenID:            actor.apiTokenID,
		ChangeSummary:         changeSummary,
		CreatedAt:             a.now(),
	}
	if err := tx.CreateProfileRevision(ctx, rev); err != nil {
		return nil, fmt.Errorf("appending profile revision: %w", err)
	}
	return &rev, nil
}
