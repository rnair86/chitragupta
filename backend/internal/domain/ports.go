package domain

import (
	"context"
	"time"
)

// PasswordHasher encodes passwords into PHC verifiers and verifies passwords against them.
type PasswordHasher interface {
	Hash(ctx context.Context, password string) (string, error)
	Verify(ctx context.Context, password, encodedHash string) (bool, error)
}

// SettingsReader returns ErrNotFound for a key that was never set.
type SettingsReader interface {
	Setting(ctx context.Context, key string) (string, error)
}

// UserReader reads user accounts. Lookup methods return ErrNotFound when no matching row exists.
type UserReader interface {
	UserByID(ctx context.Context, id string) (User, error)
	UserByUsername(ctx context.Context, username string) (User, error)
	HasAdmin(ctx context.Context) (bool, error)
	ListUsers(ctx context.Context) ([]User, error)
}

// SessionReader reads browser sessions. Lookup methods return ErrNotFound when no matching row exists.
type SessionReader interface {
	SessionByTokenHash(ctx context.Context, tokenHash string) (Session, error)
}

// APITokenReader reads scoped API token metadata and digests.
// APITokenByHash returns ErrNotFound when no matching row exists.
type APITokenReader interface {
	APITokenByHash(ctx context.Context, tokenHash string) (APIToken, error)
	ListAPITokens(ctx context.Context, userID string) ([]APIToken, error)
}

// ProfileRevisionSummary is a revision's metadata without its snapshot. TokenName is the name of the
// API token that wrote it, kept after the token is revoked.
type ProfileRevisionSummary struct {
	ID            string
	Version       int
	CreatedAt     time.Time
	CreatedBy     string
	APITokenID    *string
	TokenName     *string
	ChangeSummary string
}

// ProfileCheckpoint is a member-chosen name on one profile revision. Ownership comes from the revision.
type ProfileCheckpoint struct {
	RevisionID string
	Name       string
	CreatedAt  time.Time
}

// ProfileRevisionDetail is a revision summary with its stored snapshot bytes and schema version column.
type ProfileRevisionDetail struct {
	ProfileRevisionSummary
	SnapshotJSON          string
	SnapshotSchemaVersion int
}

// ProfileReader reads a member's Master Profile rows.
// ProfileBasicsByUser and LatestProfileRevision return ErrNotFound when there is no row yet.
type ProfileReader interface {
	ProfileBasicsByUser(ctx context.Context, userID string) (ProfileBasics, error)
	LatestProfileRevision(ctx context.Context, userID string) (ProfileRevision, error)
	// ListProfileRevisions returns userID's revision metadata, newest version first, never reading
	// snapshot_json. beforeVersion, when set, is an exclusive upper bound. It returns at most limit rows.
	ListProfileRevisions(ctx context.Context, userID string, beforeVersion *int, limit int) ([]ProfileRevisionSummary, error)
	// GetProfileRevision returns ErrNotFound unless the revision exists and is owned by userID.
	GetProfileRevision(ctx context.Context, userID, revisionID string) (ProfileRevisionDetail, error)
	// ProfileCheckpointsByRevisions returns the checkpoints of userID's revisions among revisionIDs,
	// keyed by revision ID and ordered created_at ASC, name ASC. Revisions without one have no key.
	ProfileCheckpointsByRevisions(ctx context.Context, userID string, revisionIDs []string) (map[string][]ProfileCheckpoint, error)
	// CheckpointCountForRevision returns how many checkpoints userID's revision has, or ErrNotFound unless
	// the revision exists and is owned by userID. It never reads the snapshot.
	CheckpointCountForRevision(ctx context.Context, userID, revisionID string) (int, error)
	ListProfileSections(ctx context.Context, userID string) ([]ProfileSection, error)
	ListProfileEntries(ctx context.Context, userID string) ([]ProfileEntry, error)
	// ProfileSectionByID and ProfileEntryByID return ErrNotFound unless the row is live and owned by userID.
	ProfileSectionByID(ctx context.Context, userID, sectionID string) (ProfileSection, error)
	ProfileEntryByID(ctx context.Context, userID, entryID string) (ProfileEntry, error)
	// NextEntrySortOrder is one above the highest live entry's sort_order in the section, or 0.
	NextEntrySortOrder(ctx context.Context, userID, sectionID string) (int, error)
	// ListAllProfileSectionsForUser includes soft-deleted sections, for restore. Only userID's rows are returned.
	ListAllProfileSectionsForUser(ctx context.Context, userID string) ([]ProfileSection, error)
	// ProfileEntriesByIDs returns userID's entries with the given IDs, live or soft-deleted, in no
	// particular order. Unknown IDs and other members' entries are left out. Restore and drafts use it to read
	// only the soft-deleted entries a target revision names, never a member's whole deleted history.
	ProfileEntriesByIDs(ctx context.Context, userID string, ids []string) ([]ProfileEntry, error)
}

// DocumentReader reads saved documents. Its methods return ErrNotFound when no matching row
// exists, or when the document is not userID's.
type DocumentReader interface {
	DocumentByID(ctx context.Context, userID, documentID string) (Document, error)
	// ListDocuments returns the user's documents, newest updated first, then ID descending.
	ListDocuments(ctx context.Context, userID string) ([]Document, error)
	// ListDocumentRevisions returns the metadata of a document's revisions, newest first,
	// without content or theme. It is empty when the document is not userID's.
	ListDocumentRevisions(ctx context.Context, userID, documentID string) ([]DocumentRevision, error)
	DocumentRevision(ctx context.Context, userID, documentID string, version int) (DocumentRevision, error)
	// DocumentRevisionByRequestKey returns the revision a browser save attempt created in any of
	// the user's documents.
	DocumentRevisionByRequestKey(ctx context.Context, userID, requestKey string) (DocumentRevision, error)
}

// IdempotencyReader returns ErrNotFound when the token never used the key. Expiry is the caller's rule.
type IdempotencyReader interface {
	IdempotencyRecord(ctx context.Context, apiTokenID, key string) (IdempotencyRecord, error)
}

// TemplateReader reads templates and their immutable versions.
// Its methods return ErrNotFound when no matching row exists.
type TemplateReader interface {
	TemplateByID(ctx context.Context, templateID string) (Template, error)
	TemplateByBuiltinKey(ctx context.Context, builtinKey string) (Template, error)
	LatestTemplateVersion(ctx context.Context, templateID string) (TemplateVersion, error)
	TemplateVersion(ctx context.Context, templateID string, version int) (TemplateVersion, error)
	TemplateSource(ctx context.Context, hash string) (string, error)
}

// ArtifactReader returns ErrNotFound when the revision has no stored artifact in that format.
type ArtifactReader interface {
	ArtifactByRevision(ctx context.Context, revisionID, format string) (Artifact, error)
	// ArtifactMetaByRevision is ArtifactByRevision without the bytes, for checks that must not load a PDF.
	ArtifactMetaByRevision(ctx context.Context, revisionID, format string) (Artifact, error)
}

// Reader groups the read methods of every repository.
type Reader interface {
	SettingsReader
	UserReader
	SessionReader
	APITokenReader
	ProfileReader
	TemplateReader
	DocumentReader
	IdempotencyReader
	ArtifactReader
}

// Tx is a unit of work. Its reads see its own writes.
type Tx interface {
	Reader
	SetSetting(ctx context.Context, key, value string) error
	DeleteSetting(ctx context.Context, key string) error

	CreateUser(ctx context.Context, user User) error
	DeleteUser(ctx context.Context, userID string) error
	UpdateUserPassword(ctx context.Context, userID, passwordHash string, mustChangePassword bool) error

	CreateSession(ctx context.Context, session Session) error
	UpdateSessionExpiry(ctx context.Context, sessionID string, expiresAt time.Time) error
	DeleteSession(ctx context.Context, sessionID string) error
	DeleteUserSessions(ctx context.Context, userID string) error
	DeleteOtherUserSessions(ctx context.Context, userID, keepSessionID string) error
	DeleteExpiredSessions(ctx context.Context, now time.Time, limit int) (int64, error)

	CreateAPIToken(ctx context.Context, token APIToken) error
	// RevokeAPIToken sets revoked_at on a live token owned by userID; returns ErrNotFound otherwise.
	RevokeAPIToken(ctx context.Context, userID, tokenID string, revokedAt time.Time) error
	// TouchAPITokenLastUsed updates last_used_at only when it is unset or at least LastUsedThrottle old.
	TouchAPITokenLastUsed(ctx context.Context, tokenID string, usedAt time.Time) error
	DeleteUserAPITokens(ctx context.Context, userID string) error

	UpsertProfileBasics(ctx context.Context, basics ProfileBasics) error
	CreateProfileSection(ctx context.Context, section ProfileSection) error
	// UpdateProfileSection writes title, is_hidden and version of a live section owned by
	// section.UserID; ErrNotFound otherwise.
	UpdateProfileSection(ctx context.Context, section ProfileSection) error
	// SoftDeleteProfileSection sets deleted_at and version of a live section owned by userID and
	// keeps the row, so its slug stays reserved; ErrNotFound otherwise.
	SoftDeleteProfileSection(ctx context.Context, userID, sectionID string, version int, deletedAt time.Time) error
	// SetProfileSectionPosition and SetProfileEntryPosition write the sort_order and version of a
	// live row owned by userID, and return ErrNotFound otherwise. The entry one also writes updated_at.
	SetProfileSectionPosition(ctx context.Context, userID, sectionID string, sortOrder, version int) error
	SetProfileEntryPosition(ctx context.Context, userID, entryID string, sortOrder, version int, updatedAt time.Time) error
	CreateProfileEntry(ctx context.Context, entry ProfileEntry) error
	// UpdateProfileEntry writes data, display_style, is_featured, version and updated_at of a live
	// entry owned by entry.UserID, and SoftDeleteProfileEntry sets deleted_at and version; both
	// return ErrNotFound otherwise.
	UpdateProfileEntry(ctx context.Context, entry ProfileEntry) error
	SoftDeleteProfileEntry(ctx context.Context, userID, entryID string, version int, deletedAt time.Time) error
	// UpdateProfileSectionForRestore writes title, sort_order, is_hidden, deleted_at and version of a
	// section owned by section.UserID, live or soft-deleted; ErrNotFound otherwise. Sections have no
	// updated_at column (design 5.0), so none is written.
	UpdateProfileSectionForRestore(ctx context.Context, section ProfileSection) error
	// UpdateProfileEntryForRestore writes section_id, data, display_style, is_featured, sort_order,
	// deleted_at, updated_at and version of an entry owned by entry.UserID, live or soft-deleted;
	// ErrNotFound otherwise.
	UpdateProfileEntryForRestore(ctx context.Context, entry ProfileEntry) error
	// UpsertProfileBasicsForRestore writes every basics field and the version as given.
	UpsertProfileBasicsForRestore(ctx context.Context, basics ProfileBasics) error
	CreateProfileRevision(ctx context.Context, rev ProfileRevision) error
	// CreateProfileCheckpoint returns ErrConflict, joined with a coded error on field "name", when the
	// revision already has a checkpoint with that name.
	CreateProfileCheckpoint(ctx context.Context, checkpoint ProfileCheckpoint) error
	// DeleteUserProfileCheckpoints must run before DeleteUserProfileRevisions: the foreign key has no cascade.
	DeleteUserProfileCheckpoints(ctx context.Context, userID string) error
	DeleteUserProfileRevisions(ctx context.Context, userID string) error
	DeleteUserProfileEntries(ctx context.Context, userID string) error
	DeleteUserProfileSections(ctx context.Context, userID string) error
	DeleteUserProfileBasics(ctx context.Context, userID string) error

	CreateTemplate(ctx context.Context, template Template) error
	// SaveTemplateSource stores source once; saving a stored hash again changes nothing.
	SaveTemplateSource(ctx context.Context, hash, source string) error
	CreateTemplateVersion(ctx context.Context, version TemplateVersion) error
	DeleteUserTemplates(ctx context.Context, userID string) error
	CreateDocument(ctx context.Context, document Document) error
	// UpdateDocument writes the head of a document owned by document.UserID; ErrNotFound otherwise.
	UpdateDocument(ctx context.Context, document Document) error
	// CreateDocumentRevision returns ErrConflict when the document already has that version.
	CreateDocumentRevision(ctx context.Context, revision DocumentRevision) error
	DeleteUserDocuments(ctx context.Context, userID string) error
	// SaveArtifact keeps the first artifact stored for a revision and format; a later one is ignored.
	SaveArtifact(ctx context.Context, artifact Artifact) error
	// DeleteUserArtifacts must run before DeleteUserDocuments.
	DeleteUserArtifacts(ctx context.Context, userID string) error

	// SaveIdempotencyRecord replaces any record the token holds under the same key.
	SaveIdempotencyRecord(ctx context.Context, record IdempotencyRecord) error
	// DeleteExpiredIdempotencyKeys deletes at most limit records created at or before cutoff.
	DeleteExpiredIdempotencyKeys(ctx context.Context, cutoff time.Time, limit int) (int64, error)
	DeleteUserIdempotencyKeys(ctx context.Context, userID string) error
}

// Store runs Reader calls outside any transaction. InTx commits when fn returns nil
// and rolls back on an error or a panic. View runs fn's reads against one snapshot.
type Store interface {
	Reader
	View(ctx context.Context, fn func(Reader) error) error
	InTx(ctx context.Context, fn func(Tx) error) error
}

// Renderer compiles documents to PDF and multi-page SVG and discovers the fonts available to
// them (design 7.3). RenderSVG returns one raw UTF-8 SVG per page in page order. A categorised
// render failure is an *Error with CodeRenderFailed. Fonts returns the families available on the
// font path, sorted by family.
type Renderer interface {
	RenderPDF(ctx context.Context, in RenderInput) ([]byte, error)
	RenderSVG(ctx context.Context, in RenderInput) ([]string, error)
	Toolchain(ctx context.Context) (Toolchain, error)
	Fonts(ctx context.Context) ([]FontFamily, error)
}
