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
		return a.appendRevisionIfChanged(ctx, tx, userID)
	})
	if err != nil {
		return domain.ProfileBasics{}, err
	}
	return saved, nil
}

// appendRevisionIfChanged snapshots the profile as the transaction sees it and appends a revision
// unless the snapshot hashes the same as the member's latest revision (profile-snapshot.v1 section 3).
func (a *App) appendRevisionIfChanged(ctx context.Context, tx domain.Tx, userID string) error {
	profile, err := loadProfile(ctx, tx, userID)
	if err != nil {
		return err
	}
	snap, err := domain.NewProfileSnapshot(profile)
	if err != nil {
		return err
	}
	nextVersion := 1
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
	rev := domain.ProfileRevision{
		ID:                    domain.NewID(),
		UserID:                userID,
		Version:               nextVersion,
		SnapshotJSON:          string(snap.JSON),
		SnapshotSchemaVersion: snap.SchemaVersion,
		ContentHash:           snap.ContentHash,
		CreatedBy:             "user",
		CreatedAt:             a.now(),
	}
	if err := tx.CreateProfileRevision(ctx, rev); err != nil {
		return fmt.Errorf("appending profile revision: %w", err)
	}
	return nil
}
