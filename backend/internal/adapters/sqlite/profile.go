package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func (r reader) ProfileBasicsByUser(ctx context.Context, userID string) (domain.ProfileBasics, error) {
	var (
		b            domain.ProfileBasics
		locationJSON string
		linksJSON    string
		variantsJSON string
		customJSON   string
	)
	err := r.q.QueryRowContext(ctx, `
		SELECT user_id, name, title, email, phone,
		       location_json, links_json, summary_variants_json, custom_json, version
		FROM profile_basics
		WHERE user_id = ?`, userID).Scan(
		&b.UserID,
		&b.Name,
		&b.Title,
		&b.Email,
		&b.Phone,
		&locationJSON,
		&linksJSON,
		&variantsJSON,
		&customJSON,
		&b.Version,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ProfileBasics{}, fmt.Errorf("reading profile basics for user %s: %w", userID, domain.ErrNotFound)
	}
	if err != nil {
		return domain.ProfileBasics{}, fmt.Errorf("reading profile basics for user %s: %w", userID, err)
	}
	if err := json.Unmarshal([]byte(locationJSON), &b.Location); err != nil {
		return domain.ProfileBasics{}, fmt.Errorf("decoding location_json: %w", err)
	}
	if err := json.Unmarshal([]byte(linksJSON), &b.Links); err != nil {
		return domain.ProfileBasics{}, fmt.Errorf("decoding links_json: %w", err)
	}
	if b.Links == nil {
		b.Links = []domain.Link{}
	}
	if err := json.Unmarshal([]byte(variantsJSON), &b.SummaryVariants); err != nil {
		return domain.ProfileBasics{}, fmt.Errorf("decoding summary_variants_json: %w", err)
	}
	if b.SummaryVariants == nil {
		b.SummaryVariants = []domain.SummaryVariant{}
	}
	// UseNumber keeps number tokens as written (profile-snapshot.v1 section 2.4).
	dec := json.NewDecoder(strings.NewReader(customJSON))
	dec.UseNumber()
	if err := dec.Decode(&b.Custom); err != nil {
		return domain.ProfileBasics{}, fmt.Errorf("decoding custom_json: %w", err)
	}
	if b.Custom == nil {
		b.Custom = map[string]any{}
	}
	return b, nil
}

func (w writer) UpsertProfileBasics(ctx context.Context, b domain.ProfileBasics) error {
	locationBytes, err := json.Marshal(b.Location)
	if err != nil {
		return fmt.Errorf("encoding location_json: %w", err)
	}
	links := b.Links
	if links == nil {
		links = []domain.Link{}
	}
	linksBytes, err := json.Marshal(links)
	if err != nil {
		return fmt.Errorf("encoding links_json: %w", err)
	}
	variants := b.SummaryVariants
	if variants == nil {
		variants = []domain.SummaryVariant{}
	}
	variantsBytes, err := json.Marshal(variants)
	if err != nil {
		return fmt.Errorf("encoding summary_variants_json: %w", err)
	}
	custom := b.Custom
	if custom == nil {
		custom = map[string]any{}
	}
	customBytes, err := json.Marshal(custom)
	if err != nil {
		return fmt.Errorf("encoding custom_json: %w", err)
	}

	_, err = w.q.ExecContext(ctx, `
		INSERT INTO profile_basics (
			user_id, name, title, email, phone,
			location_json, links_json, summary_variants_json, custom_json, version
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(user_id) DO UPDATE SET
			name = excluded.name,
			title = excluded.title,
			email = excluded.email,
			phone = excluded.phone,
			location_json = excluded.location_json,
			links_json = excluded.links_json,
			summary_variants_json = excluded.summary_variants_json,
			custom_json = excluded.custom_json,
			version = excluded.version`,
		b.UserID,
		b.Name,
		b.Title,
		b.Email,
		b.Phone,
		string(locationBytes),
		string(linksBytes),
		string(variantsBytes),
		string(customBytes),
		b.Version,
	)
	if err != nil {
		return fmt.Errorf("upserting profile basics for user %s: %w", b.UserID, err)
	}
	return nil
}

func (r reader) ListProfileSections(ctx context.Context, userID string) ([]domain.ProfileSection, error) {
	rows, err := r.q.QueryContext(ctx, `
		SELECT id, user_id, slug, title, entry_type, sort_order, is_hidden, is_custom
		FROM profile_sections
		WHERE user_id = ? AND deleted_at IS NULL
		ORDER BY sort_order ASC, id ASC`, userID)
	if err != nil {
		return nil, fmt.Errorf("listing profile sections for user %s: %w", userID, err)
	}
	defer rows.Close()

	sections := []domain.ProfileSection{}
	for rows.Next() {
		var (
			s         domain.ProfileSection
			entryType string
			isHidden  int
			isCustom  int
		)
		if err := rows.Scan(
			&s.ID,
			&s.UserID,
			&s.Slug,
			&s.Title,
			&entryType,
			&s.SortOrder,
			&isHidden,
			&isCustom,
		); err != nil {
			return nil, fmt.Errorf("scanning profile section: %w", err)
		}
		s.EntryType = domain.EntryType(entryType)
		s.IsHidden = isHidden != 0
		s.IsCustom = isCustom != 0
		s.Entries = []domain.ProfileEntry{}
		sections = append(sections, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating profile sections: %w", err)
	}
	return sections, nil
}

func (w writer) CreateProfileSection(ctx context.Context, s domain.ProfileSection) error {
	var deletedAt any
	if s.DeletedAt != nil {
		deletedAt = s.DeletedAt.UTC().UnixMilli()
	}
	_, err := w.q.ExecContext(ctx, `
		INSERT INTO profile_sections (id, user_id, slug, title, entry_type, sort_order, is_hidden, is_custom, deleted_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		s.ID,
		s.UserID,
		s.Slug,
		s.Title,
		string(s.EntryType),
		s.SortOrder,
		boolToInt(s.IsHidden),
		boolToInt(s.IsCustom),
		deletedAt,
	)
	if err != nil {
		if isUniqueConstraint(err) {
			return fmt.Errorf("creating profile section %q: %w", s.Slug, domain.ErrConflict)
		}
		return fmt.Errorf("creating profile section %q: %w", s.Slug, err)
	}
	return nil
}

func (r reader) ListProfileEntries(ctx context.Context, userID string) ([]domain.ProfileEntry, error) {
	rows, err := r.q.QueryContext(ctx, `
		SELECT id, user_id, section_id, entry_type, data_json, display_style, is_featured, sort_order, version, updated_at
		FROM profile_entries
		WHERE user_id = ? AND deleted_at IS NULL
		ORDER BY sort_order ASC, id ASC`, userID)
	if err != nil {
		return nil, fmt.Errorf("listing profile entries for user %s: %w", userID, err)
	}
	defer rows.Close()

	entries := []domain.ProfileEntry{}
	for rows.Next() {
		var (
			e          domain.ProfileEntry
			entryType  string
			dataJSON   string
			isFeatured int
			updatedMs  int64
		)
		if err := rows.Scan(
			&e.ID,
			&e.UserID,
			&e.SectionID,
			&entryType,
			&dataJSON,
			&e.DisplayStyle,
			&isFeatured,
			&e.SortOrder,
			&e.Version,
			&updatedMs,
		); err != nil {
			return nil, fmt.Errorf("scanning profile entry: %w", err)
		}
		e.EntryType = domain.EntryType(entryType)
		e.IsFeatured = isFeatured != 0
		e.UpdatedAt = time.UnixMilli(updatedMs).UTC()
		if err := json.Unmarshal([]byte(dataJSON), &e.Data); err != nil {
			return nil, fmt.Errorf("decoding entry data_json: %w", err)
		}
		if e.Data == nil {
			e.Data = map[string]any{}
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating profile entries: %w", err)
	}
	return entries, nil
}

func (w writer) CreateProfileEntry(ctx context.Context, e domain.ProfileEntry) error {
	data := e.Data
	if data == nil {
		data = map[string]any{}
	}
	dataBytes, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("encoding entry data_json: %w", err)
	}
	displayStyle := e.DisplayStyle
	if displayStyle == "" {
		displayStyle = "full"
	}
	version := e.Version
	if version < 1 {
		version = 1
	}
	var deletedAt any
	if e.DeletedAt != nil {
		deletedAt = e.DeletedAt.UTC().UnixMilli()
	}
	_, err = w.q.ExecContext(ctx, `
		INSERT INTO profile_entries (
			id, user_id, section_id, entry_type, data_json,
			display_style, is_featured, sort_order, version, deleted_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.ID,
		e.UserID,
		e.SectionID,
		string(e.EntryType),
		string(dataBytes),
		displayStyle,
		boolToInt(e.IsFeatured),
		e.SortOrder,
		version,
		deletedAt,
		e.UpdatedAt.UTC().UnixMilli(),
	)
	if err != nil {
		if isUniqueConstraint(err) {
			return fmt.Errorf("creating profile entry %s: %w", e.ID, domain.ErrConflict)
		}
		return fmt.Errorf("creating profile entry %s: %w", e.ID, err)
	}
	return nil
}

func (w writer) DeleteUserProfileEntries(ctx context.Context, userID string) error {
	if _, err := w.q.ExecContext(ctx, `DELETE FROM profile_entries WHERE user_id = ?`, userID); err != nil {
		return fmt.Errorf("deleting profile entries for user %s: %w", userID, err)
	}
	return nil
}

func (w writer) DeleteUserProfileSections(ctx context.Context, userID string) error {
	if _, err := w.q.ExecContext(ctx, `DELETE FROM profile_sections WHERE user_id = ?`, userID); err != nil {
		return fmt.Errorf("deleting profile sections for user %s: %w", userID, err)
	}
	return nil
}

func (w writer) DeleteUserProfileBasics(ctx context.Context, userID string) error {
	if _, err := w.q.ExecContext(ctx, `DELETE FROM profile_basics WHERE user_id = ?`, userID); err != nil {
		return fmt.Errorf("deleting profile basics for user %s: %w", userID, err)
	}
	return nil
}
