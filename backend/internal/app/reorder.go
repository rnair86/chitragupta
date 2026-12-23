package app

import (
	"context"
	"fmt"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// ReorderProfileSections puts the member's live sections, hidden ones included, in the given order
// (rest-routes 9.4) and returns every one of them in that order.
func (a *App) ReorderProfileSections(ctx context.Context, session domain.Session, order []string, moved []domain.MovedRow) ([]domain.Position, error) {
	load := func(tx domain.Tx, userID string) ([]domain.Position, error) {
		sections, err := tx.ListProfileSections(ctx, userID)
		if err != nil {
			return nil, fmt.Errorf("listing sections to reorder: %w", err)
		}
		rows := make([]domain.Position, len(sections))
		for i, s := range sections {
			rows[i] = domain.Position{ID: s.ID, SortOrder: s.SortOrder, Version: s.Version}
		}
		return rows, nil
	}
	write := func(tx domain.Tx, userID string, row domain.Position) error {
		if err := tx.SetProfileSectionPosition(ctx, userID, row.ID, row.SortOrder, row.Version); err != nil {
			return fmt.Errorf("writing section position: %w", err)
		}
		return nil
	}
	return a.reorder(ctx, session, order, moved, load, write)
}

// ReorderProfileEntries puts the live entries of one of the member's sections in the given order
// (rest-routes 9.4) and returns every one of them in that order.
func (a *App) ReorderProfileEntries(ctx context.Context, session domain.Session, sectionID string, order []string, moved []domain.MovedRow) ([]domain.Position, error) {
	load := func(tx domain.Tx, userID string) ([]domain.Position, error) {
		if _, err := tx.ProfileSectionByID(ctx, userID, sectionID); err != nil {
			return nil, fmt.Errorf("reading section to reorder: %w", err)
		}
		entries, err := tx.ListProfileEntries(ctx, userID)
		if err != nil {
			return nil, fmt.Errorf("listing entries to reorder: %w", err)
		}
		rows := []domain.Position{}
		for _, e := range entries {
			if e.SectionID == sectionID {
				rows = append(rows, domain.Position{ID: e.ID, SortOrder: e.SortOrder, Version: e.Version})
			}
		}
		return rows, nil
	}
	now := a.now()
	write := func(tx domain.Tx, userID string, row domain.Position) error {
		if err := tx.SetProfileEntryPosition(ctx, userID, row.ID, row.SortOrder, row.Version, now); err != nil {
			return fmt.Errorf("writing entry position: %w", err)
		}
		return nil
	}
	return a.reorder(ctx, session, order, moved, load, write)
}

// reorder runs both reorder routes in one transaction: the session re-check, the checks over the
// scope load returns, the renumbered rows and at most one user revision.
func (a *App) reorder(ctx context.Context, session domain.Session, order []string, moved []domain.MovedRow,
	load func(tx domain.Tx, userID string) ([]domain.Position, error),
	write func(tx domain.Tx, userID string, row domain.Position) error,
) ([]domain.Position, error) {
	var items []domain.Position
	err := a.store.InTx(ctx, func(tx domain.Tx) error {
		user, err := a.checkSessionInTx(ctx, tx, session)
		if err != nil {
			return err
		}
		var renumbered []domain.Position
		items, renumbered, err = domain.PlanReorder(order, moved, func() ([]domain.Position, error) {
			return load(tx, user.ID)
		})
		if err != nil || len(renumbered) == 0 {
			return err
		}
		starting, err := a.startingSnapshot(ctx, tx, user.ID)
		if err != nil {
			return err
		}
		for _, row := range renumbered {
			if err := write(tx, user.ID, row); err != nil {
				return err
			}
		}
		_, err = a.appendRevisionIfChanged(ctx, tx, user.ID, browserWriter, starting, "")
		return err
	})
	if err != nil {
		return nil, err
	}
	return items, nil
}
