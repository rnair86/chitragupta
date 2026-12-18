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
// when the profile's canonical snapshot differs from the latest revision.
func (a *App) SaveProfileBasics(ctx context.Context, userID string, in BasicsInput) (domain.ProfileBasics, error) {
	valid, err := normalizeBasics(userID, in)
	if err != nil {
		return domain.ProfileBasics{}, err
	}
	var saved domain.ProfileBasics
	err = a.store.InTx(ctx, func(tx domain.Tx) error {
		starting, err := a.startingSnapshot(ctx, tx, userID)
		if err != nil {
			return err
		}
		current, err := tx.ProfileBasicsByUser(ctx, userID)
		if errors.Is(err, domain.ErrNotFound) {
			current = domain.EmptyProfileBasics(userID)
		} else if err != nil {
			return fmt.Errorf("reading profile basics: %w", err)
		}
		if in.ExpectedVersion != current.Version {
			return fmt.Errorf("saving profile basics at version %d, stored %d: %w %w",
				in.ExpectedVersion, current.Version, domain.ErrConflict, &domain.Error{
					Code:    "conflict",
					Message: "Your basics changed since you loaded them",
					Details: []domain.Detail{{Field: "expected_version", Message: "basics changed since you loaded them"}},
				})
		}

		next := valid
		next.Version = current.Version + 1
		saved = next
		// Equal content keeps the stored row and version, but the revision check still runs:
		// after a snapshot schema bump the same content hashes differently (profile-snapshot.v1 section 3).
		if current.Version > 0 && current.SameContent(next) {
			saved = current
		} else if err := tx.UpsertProfileBasics(ctx, next); err != nil {
			return fmt.Errorf("writing profile basics: %w", err)
		}
		return a.appendRevisionIfChanged(ctx, tx, userID, starting, "")
	})
	if err != nil {
		return domain.ProfileBasics{}, err
	}
	return saved, nil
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

// appendRevisionIfChanged snapshots the profile as the transaction sees it and appends a revision
// unless the snapshot hashes the same as the member's latest revision (profile-snapshot.v1 section 3).
// starting is the pre-change snapshot from startingSnapshot (nil when the member already has
// revisions). A member's first changing write appends it as version 1 ("Starting profile") before
// the change; a first write that leaves the content as it was appends nothing.
func (a *App) appendRevisionIfChanged(ctx context.Context, tx domain.Tx, userID string, starting *domain.ProfileSnapshot, changeSummary string) error {
	profile, err := loadProfile(ctx, tx, userID)
	if err != nil {
		return err
	}
	snap, err := domain.NewProfileSnapshot(profile)
	if err != nil {
		return err
	}
	nextVersion := 1
	if starting != nil {
		if starting.ContentHash == snap.ContentHash {
			return nil
		}
		if err := a.createRevision(ctx, tx, userID, 1, *starting, "Starting profile", "system"); err != nil {
			return err
		}
		nextVersion = 2
	} else {
		latest, err := tx.LatestProfileRevision(ctx, userID)
		switch {
		case errors.Is(err, domain.ErrNotFound):
		case err != nil:
			return fmt.Errorf("reading the latest profile revision: %w", err)
		case latest.ContentHash == snap.ContentHash:
			return nil
		default:
			nextVersion = latest.Version + 1
		}
	}
	return a.createRevision(ctx, tx, userID, nextVersion, snap, changeSummary, "user")
}

func (a *App) createRevision(ctx context.Context, tx domain.Tx, userID string, version int, snap domain.ProfileSnapshot, changeSummary, createdBy string) error {
	rev := domain.ProfileRevision{
		ID:                    domain.NewID(),
		UserID:                userID,
		Version:               version,
		SnapshotJSON:          string(snap.JSON),
		SnapshotSchemaVersion: snap.SchemaVersion,
		ContentHash:           snap.ContentHash,
		CreatedBy:             createdBy,
		ChangeSummary:         changeSummary,
		CreatedAt:             a.now(),
	}
	if err := tx.CreateProfileRevision(ctx, rev); err != nil {
		return fmt.Errorf("appending profile revision: %w", err)
	}
	return nil
}
