package store

// Content type constants for content items.
const (
	ContentTypePost    = "post"
	ContentTypeProject = "project"
	ContentTypePage    = "page"
)

// Status constants for content items.
const (
	StatusDraft     = "draft"
	StatusPublished = "published"
)

// ContentSourcePostgres indicates content originates from PostgreSQL.
const ContentSourcePostgres = "postgres"

// Snapshot status constants for content versions.
const (
	SnapshotStatusDraft     = "draft"
	SnapshotStatusPublished = "published"
)

// BodyFormatJSON indicates the content body is stored as JSON.
const BodyFormatJSON = "json"

// Internal constants for well-known slugs and usernames.
const (
	homePageSlug    = "home"
	adminUsername   = "admin"
	defaultPostgresSchema = "app"
)

// validContentTypes is a lookup map for content type validation.
var validContentTypes = map[string]bool{
	ContentTypePost:    true,
	ContentTypeProject: true,
	ContentTypePage:    true,
}

// validStatuses is a lookup map for status validation.
var validStatuses = map[string]bool{
	StatusDraft:     true,
	StatusPublished: true,
}

// IsValidContentType returns true if the given type is a valid content type.
func IsValidContentType(t string) bool {
	return validContentTypes[t]
}

// IsValidStatus returns true if the given status is a valid status.
func IsValidStatus(s string) bool {
	return validStatuses[s]
}