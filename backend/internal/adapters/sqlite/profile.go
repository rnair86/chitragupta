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

const sectionColumns = `id, user_id, slug, title, entry_type, sort_order, is_hidden, is_custom, deleted_at, version`

func scanProfileSection(row rowScanner) (domain.ProfileSection, error) {
	var (
		s         domain.ProfileSection
		entryType string
		isHidden  int
		isCustom  int
		deletedMs sql.NullInt64
	)
	if err := row.Scan(&s.ID, &s.UserID, &s.Slug, &s.Title, &entryType, &s.SortOrder, &isHidden, &isCustom, &deletedMs, &s.Version); err != nil {
		return domain.ProfileSection{}, err
	}
	s.EntryType = domain.EntryType(entryType)
	s.IsHidden = isHidden != 0
	s.IsCustom = isCustom != 0
	s.DeletedAt = millisToTime(deletedMs)
	s.Entries = []domain.ProfileEntry{}
	return s, nil
}

func (r reader) listSections(ctx context.Context, userID string, liveOnly bool) ([]domain.ProfileSection, error) {
	query := `SELECT ` + sectionColumns + ` FROM profile_sections WHERE user_id = ?`
	if liveOnly {
		query += ` AND deleted_at IS NULL`
	}
	rows, err := r.q.QueryContext(ctx, query+` ORDER BY sort_order ASC, id ASC`, userID)
	if err != nil {
		return nil, fmt.Errorf("listing profile sections for user %s: %w", userID, err)
	}
	defer rows.Close()

	sections := []domain.ProfileSection{}
	for rows.Next() {
		s, err := scanProfileSection(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning profile section: %w", err)
		}
		sections = append(sections, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating profile sections: %w", err)
	}
	return sections, nil
}

func (r reader) ListProfileSections(ctx context.Context, userID string) ([]domain.ProfileSection, error) {
	return r.listSections(ctx, userID, true)
}

func (w writer) CreateProfileSection(ctx context.Context, s domain.ProfileSection) error {
	var deletedAt any
	if s.DeletedAt != nil {
		deletedAt = s.DeletedAt.UTC().UnixMilli()
	}
	_, err := w.q.ExecContext(ctx, `
		INSERT INTO profile_sections (id, user_id, slug, title, entry_type, sort_order, is_hidden, is_custom, deleted_at, version)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		s.ID,
		s.UserID,
		s.Slug,
		s.Title,
		string(s.EntryType),
		s.SortOrder,
		boolToInt(s.IsHidden),
		boolToInt(s.IsCustom),
		deletedAt,
		max(s.Version, 1),
	)
	if err != nil {
		if isUniqueConstraint(err) {
			return fmt.Errorf("creating profile section %q: %w", s.Slug, domain.ErrConflict)
		}
		return fmt.Errorf("creating profile section %q: %w", s.Slug, err)
	}
	return nil
}

func (w writer) UpdateProfileSection(ctx context.Context, s domain.ProfileSection) error {
	res, err := w.q.ExecContext(ctx, `
		UPDATE profile_sections
		SET title = ?, is_hidden = ?, version = ?
		WHERE id = ? AND user_id = ? AND deleted_at IS NULL`,
		s.Title, boolToInt(s.IsHidden), s.Version, s.ID, s.UserID)
	if err != nil {
		return fmt.Errorf("updating profile section %s: %w", s.ID, err)
	}
	return requireOneRow(res, "updating profile section "+s.ID)
}

func (w writer) SoftDeleteProfileSection(ctx context.Context, userID, sectionID string, version int, deletedAt time.Time) error {
	res, err := w.q.ExecContext(ctx, `
		UPDATE profile_sections
		SET deleted_at = ?, version = ?
		WHERE id = ? AND user_id = ? AND deleted_at IS NULL`,
		deletedAt.UTC().UnixMilli(), version, sectionID, userID)
	if err != nil {
		return fmt.Errorf("deleting profile section %s: %w", sectionID, err)
	}
	return requireOneRow(res, "deleting profile section "+sectionID)
}

const entryColumns = `id, user_id, section_id, entry_type, data_json, display_style, is_featured, sort_order, version, updated_at`

func scanProfileEntry(row rowScanner, extra ...any) (domain.ProfileEntry, error) {
	var (
		e          domain.ProfileEntry
		entryType  string
		dataJSON   string
		isFeatured int
		updatedMs  int64
	)
	dest := append([]any{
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
	}, extra...)
	if err := row.Scan(dest...); err != nil {
		return domain.ProfileEntry{}, err
	}
	e.EntryType = domain.EntryType(entryType)
	e.IsFeatured = isFeatured != 0
	e.UpdatedAt = time.UnixMilli(updatedMs).UTC()
	// UseNumber keeps number tokens inside custom as written (profile-snapshot.v1 section 2.4).
	dec := json.NewDecoder(strings.NewReader(dataJSON))
	dec.UseNumber()
	if err := dec.Decode(&e.Data); err != nil {
		return domain.ProfileEntry{}, fmt.Errorf("decoding entry data_json: %w", err)
	}
	if e.Data == nil {
		e.Data = map[string]any{}
	}
	return e, nil
}

func (r reader) ListProfileEntries(ctx context.Context, userID string) ([]domain.ProfileEntry, error) {
	rows, err := r.q.QueryContext(ctx, `
		SELECT `+entryColumns+`
		FROM profile_entries
		WHERE user_id = ? AND deleted_at IS NULL
		ORDER BY sort_order ASC, id ASC`, userID)
	if err != nil {
		return nil, fmt.Errorf("listing profile entries for user %s: %w", userID, err)
	}
	defer rows.Close()

	entries := []domain.ProfileEntry{}
	for rows.Next() {
		e, err := scanProfileEntry(rows)
		if err != nil {
			return nil, fmt.Errorf("scanning profile entry: %w", err)
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating profile entries: %w", err)
	}
	return entries, nil
}

func (r reader) ProfileEntryByID(ctx context.Context, userID, entryID string) (domain.ProfileEntry, error) {
	e, err := scanProfileEntry(r.q.QueryRowContext(ctx, `
		SELECT `+entryColumns+`
		FROM profile_entries
		WHERE id = ? AND user_id = ? AND deleted_at IS NULL`, entryID, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ProfileEntry{}, fmt.Errorf("reading profile entry %s: %w", entryID, domain.ErrNotFound)
	}
	if err != nil {
		return domain.ProfileEntry{}, fmt.Errorf("reading profile entry %s: %w", entryID, err)
	}
	return e, nil
}

func (r reader) ProfileSectionByID(ctx context.Context, userID, sectionID string) (domain.ProfileSection, error) {
	s, err := scanProfileSection(r.q.QueryRowContext(ctx, `
		SELECT `+sectionColumns+`
		FROM profile_sections
		WHERE id = ? AND user_id = ? AND deleted_at IS NULL`, sectionID, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ProfileSection{}, fmt.Errorf("reading profile section %s: %w", sectionID, domain.ErrNotFound)
	}
	if err != nil {
		return domain.ProfileSection{}, fmt.Errorf("reading profile section %s: %w", sectionID, err)
	}
	return s, nil
}

func (r reader) NextEntrySortOrder(ctx context.Context, userID, sectionID string) (int, error) {
	var next int
	err := r.q.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(sort_order) + 1, 0)
		FROM profile_entries
		WHERE user_id = ? AND section_id = ? AND deleted_at IS NULL`, userID, sectionID).Scan(&next)
	if err != nil {
		return 0, fmt.Errorf("reading next entry sort order for section %s: %w", sectionID, err)
	}
	return next, nil
}

func (w writer) UpdateProfileEntry(ctx context.Context, e domain.ProfileEntry) error {
	dataBytes, err := json.Marshal(e.Data)
	if err != nil {
		return fmt.Errorf("encoding entry data_json: %w", err)
	}
	res, err := w.q.ExecContext(ctx, `
		UPDATE profile_entries
		SET data_json = ?, display_style = ?, is_featured = ?, version = ?, updated_at = ?
		WHERE id = ? AND user_id = ? AND deleted_at IS NULL`,
		string(dataBytes), e.DisplayStyle, boolToInt(e.IsFeatured), e.Version, e.UpdatedAt.UTC().UnixMilli(), e.ID, e.UserID)
	if err != nil {
		return fmt.Errorf("updating profile entry %s: %w", e.ID, err)
	}
	return requireOneRow(res, "updating profile entry "+e.ID)
}

func (w writer) SoftDeleteProfileEntry(ctx context.Context, userID, entryID string, version int, deletedAt time.Time) error {
	ms := deletedAt.UTC().UnixMilli()
	res, err := w.q.ExecContext(ctx, `
		UPDATE profile_entries
		SET deleted_at = ?, version = ?, updated_at = ?
		WHERE id = ? AND user_id = ? AND deleted_at IS NULL`,
		ms, version, ms, entryID, userID)
	if err != nil {
		return fmt.Errorf("deleting profile entry %s: %w", entryID, err)
	}
	return requireOneRow(res, "deleting profile entry "+entryID)
}

func (w writer) SetProfileSectionPosition(ctx context.Context, userID, sectionID string, sortOrder, version int) error {
	res, err := w.q.ExecContext(ctx, `
		UPDATE profile_sections
		SET sort_order = ?, version = ?
		WHERE id = ? AND user_id = ? AND deleted_at IS NULL`,
		sortOrder, version, sectionID, userID)
	if err != nil {
		return fmt.Errorf("moving profile section %s: %w", sectionID, err)
	}
	return requireOneRow(res, "moving profile section "+sectionID)
}

func (w writer) SetProfileEntryPosition(ctx context.Context, userID, entryID string, sortOrder, version int, updatedAt time.Time) error {
	res, err := w.q.ExecContext(ctx, `
		UPDATE profile_entries
		SET sort_order = ?, version = ?, updated_at = ?
		WHERE id = ? AND user_id = ? AND deleted_at IS NULL`,
		sortOrder, version, updatedAt.UTC().UnixMilli(), entryID, userID)
	if err != nil {
		return fmt.Errorf("moving profile entry %s: %w", entryID, err)
	}
	return requireOneRow(res, "moving profile entry "+entryID)
}

func requireOneRow(res sql.Result, doing string) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("%s: %w", doing, err)
	}
	if n != 1 {
		return fmt.Errorf("%s: %w", doing, domain.ErrNotFound)
	}
	return nil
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

func (r reader) ListAllProfileSectionsForUser(ctx context.Context, userID string) ([]domain.ProfileSection, error) {
	return r.listSections(ctx, userID, false)
}

// entryIDBatch keeps one IN list far below SQLite's bound-variable limit.
const entryIDBatch = 500

func (r reader) ProfileEntriesByIDs(ctx context.Context, userID string, ids []string) ([]domain.ProfileEntry, error) {
	entries := []domain.ProfileEntry{}
	for start := 0; start < len(ids); start += entryIDBatch {
		batch := ids[start:min(start+entryIDBatch, len(ids))]
		args := make([]any, 0, len(batch)+1)
		args = append(args, userID)
		for _, id := range batch {
			args = append(args, id)
		}
		rows, err := r.q.QueryContext(ctx, `
			SELECT `+entryColumns+`, deleted_at
			FROM profile_entries
			WHERE user_id = ? AND id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(batch)), ",")+`)`, args...)
		if err != nil {
			return nil, fmt.Errorf("reading profile entries by ID for user %s: %w", userID, err)
		}
		for rows.Next() {
			var deletedMs sql.NullInt64
			e, err := scanProfileEntry(rows, &deletedMs)
			if err != nil {
				rows.Close()
				return nil, fmt.Errorf("scanning profile entry: %w", err)
			}
			e.DeletedAt = millisToTime(deletedMs)
			entries = append(entries, e)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, fmt.Errorf("iterating profile entries: %w", err)
		}
	}
	return entries, nil
}

func millisToTime(ms sql.NullInt64) *time.Time {
	if !ms.Valid {
		return nil
	}
	t := time.UnixMilli(ms.Int64).UTC()
	return &t
}

func (w writer) UpdateProfileSectionForRestore(ctx context.Context, s domain.ProfileSection) error {
	res, err := w.q.ExecContext(ctx, `
		UPDATE profile_sections
		SET title = ?, sort_order = ?, is_hidden = ?, deleted_at = ?, version = ?
		WHERE id = ? AND user_id = ?`,
		s.Title, s.SortOrder, boolToInt(s.IsHidden), nullableUnixMilli(s.DeletedAt), s.Version, s.ID, s.UserID)
	if err != nil {
		if isUniqueConstraint(err) {
			return fmt.Errorf("restoring profile section %s: %w", s.ID, domain.ErrConflict)
		}
		return fmt.Errorf("restoring profile section %s: %w", s.ID, err)
	}
	return requireOneRow(res, "restoring profile section "+s.ID)
}

func (w writer) UpdateProfileEntryForRestore(ctx context.Context, e domain.ProfileEntry) error {
	data := e.Data
	if data == nil {
		data = map[string]any{}
	}
	dataBytes, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("encoding entry data_json: %w", err)
	}
	res, err := w.q.ExecContext(ctx, `
		UPDATE profile_entries
		SET section_id = ?, data_json = ?, display_style = ?, is_featured = ?, sort_order = ?,
		    deleted_at = ?, updated_at = ?, version = ?
		WHERE id = ? AND user_id = ?`,
		e.SectionID, string(dataBytes), e.DisplayStyle, boolToInt(e.IsFeatured), e.SortOrder,
		nullableUnixMilli(e.DeletedAt), e.UpdatedAt.UTC().UnixMilli(), e.Version, e.ID, e.UserID)
	if err != nil {
		return fmt.Errorf("restoring profile entry %s: %w", e.ID, err)
	}
	return requireOneRow(res, "restoring profile entry "+e.ID)
}

func (w writer) UpsertProfileBasicsForRestore(ctx context.Context, b domain.ProfileBasics) error {
	return w.UpsertProfileBasics(ctx, b)
}
