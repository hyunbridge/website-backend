package store

// persistedData is used for site export functionality.
type persistedData struct {
	Posts        []persistedPost       `json:"posts"`
	Projects     []persistedProject    `json:"projects"`
	Tags         []persistedTag        `json:"tags"`
	Home         persistedHome         `json:"home"`
	AdminProfile persistedAdminProfile `json:"adminProfile"`
}

// TagDTO represents a tag for API responses.
type TagDTO struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

// PostDTO represents a post for API responses.
// Content is the body text, typically markdown.
type PostDTO struct {
	ID                 string    `json:"id"`
	CreatedAt          string    `json:"created_at"`
	UpdatedAt          string    `json:"updated_at"`
	Title              string    `json:"title"`
	Slug               string    `json:"slug"`
	Content            string    `json:"content"`
	AuthorID           string    `json:"author_id"`
	Summary            string    `json:"summary"`
	CoverImage         *string   `json:"cover_image"`
	PublishedAt        *string   `json:"published_at"`
	PublishedVersionID *string   `json:"-"` // Internal use only
	CurrentVersionID   *string   `json:"-"` // Internal use only
	EnableComments     bool      `json:"enable_comments"`
	Tags               []TagDTO  `json:"tags"`
	Author             AuthorDTO `json:"author"`
}

// AuthorDTO represents the author information embedded in content DTOs.
type AuthorDTO struct {
	FullName  string  `json:"full_name"`
	AvatarURL *string `json:"avatar_url"`
}

// PostVersionDTO represents a specific version of a post.
type PostVersionDTO struct {
	ID                string   `json:"id"`
	VersionNumber     int      `json:"version_number"`
	PostID            string   `json:"post_id"`
	Title             string   `json:"title"`
	Slug              string   `json:"slug"`
	Content           string   `json:"content"`
	Summary           string   `json:"summary"`
	PublishedAt       *string  `json:"published_at"`
	CoverImage        *string  `json:"cover_image"`
	EnableComments    bool     `json:"enable_comments"`
	Tags              []TagDTO `json:"tags"`
	ChangeDescription *string  `json:"change_description"`
	CreatedAt         string   `json:"created_at"`
	CreatedBy         string   `json:"created_by"`
}

// ProjectLinkDTO represents a link associated with a project.
type ProjectLinkDTO struct {
	ID        string  `json:"id"`
	ProjectID string  `json:"project_id"`
	Label     string  `json:"label"`
	URL       string  `json:"url"`
	LinkType  *string `json:"link_type"`
	SortOrder int     `json:"sort_order"`
}

// ProjectDTO represents a project for API responses.
type ProjectDTO struct {
	ID                 string           `json:"id"`
	CreatedAt          string           `json:"created_at"`
	UpdatedAt          string           `json:"updated_at"`
	Title              string           `json:"title"`
	Slug               string           `json:"slug"`
	Content            string           `json:"content"`
	OwnerID            string           `json:"owner_id"`
	Summary            string           `json:"summary"`
	CoverImage         *string          `json:"cover_image"`
	PublishedAt        *string          `json:"published_at"`
	PublishedVersionID *string          `json:"-"` // Internal use only
	CurrentVersionID   *string          `json:"-"` // Internal use only
	SortOrder          int              `json:"sort_order"`
	Tags               []TagDTO         `json:"tags"`
	Links              []ProjectLinkDTO `json:"links"`
	Owner              AuthorDTO        `json:"owner"`
}

// ProjectVersionDTO represents a specific version of a project.
type ProjectVersionDTO struct {
	ID                string           `json:"id"`
	VersionNumber     int              `json:"version_number"`
	ProjectID         string           `json:"project_id"`
	Title             string           `json:"title"`
	Slug              string           `json:"slug"`
	Content           string           `json:"content"`
	Summary           string           `json:"summary"`
	PublishedAt       *string          `json:"published_at"`
	CoverImage        *string          `json:"cover_image"`
	SortOrder         int              `json:"sort_order"`
	Tags              []TagDTO         `json:"tags"`
	Links             []ProjectLinkDTO `json:"links"`
	ChangeDescription *string          `json:"change_description"`
	CreatedAt         string           `json:"created_at"`
	CreatedBy         string           `json:"created_by"`
}

// PostPatch represents optional fields that can be updated on a post.
type PostPatch struct {
	Title          *string   `json:"title"`
	Slug           *string   `json:"slug"`
	Summary        *string   `json:"summary"`
	Content        *string   `json:"content"`
	CoverImage     *string   `json:"cover_image"`
	PublishedAt    *string   `json:"published_at"`
	EnableComments *bool     `json:"enable_comments"`
	TagIDs         *[]string `json:"tag_ids"`
}

// ProjectPatch represents optional fields that can be updated on a project.
type ProjectPatch struct {
	Title       *string           `json:"title"`
	Slug        *string           `json:"slug"`
	Summary     *string           `json:"summary"`
	Content     *string           `json:"content"`
	CoverImage  *string           `json:"cover_image"`
	PublishedAt *string           `json:"published_at"`
	SortOrder   *int              `json:"sort_order"`
	TagIDs      *[]string         `json:"tag_ids"`
	Links       *[]ProjectLinkDTO `json:"links"`
}

// HomeDocumentDTO represents the home page document for API responses.
type HomeDocumentDTO struct {
	ID                 string              `json:"id"`
	OwnerID            string              `json:"ownerId"`
	Status             string              `json:"status"`
	UpdatedAt          *string             `json:"updatedAt"`
	PublishedAt        *string             `json:"publishedAt"`
	CurrentVersionID   *string             `json:"currentVersionId"`
	PublishedVersionID *string             `json:"publishedVersionId"`
	Data               map[string]any      `json:"data"`
	Notices            []map[string]string `json:"notices"`
}

// HomeVersionDTO represents a specific version of the home document.
type HomeVersionDTO struct {
	ID                string              `json:"id"`
	PageID            string              `json:"page_id"`
	VersionNumber     int                 `json:"version_number"`
	Title             string              `json:"title"`
	Data              map[string]any      `json:"data"`
	Notices           []map[string]string `json:"notices"`
	Summary           *string             `json:"summary"`
	ChangeDescription *string             `json:"change_description"`
	CreatedAt         string              `json:"created_at"`
	CreatedBy         string              `json:"created_by"`
}

// VersionStateItemDTO represents a content item in the version state view.
type VersionStateItemDTO struct {
	ID                 string  `json:"id"`
	Title              string  `json:"title"`
	Summary            *string `json:"summary"`
	CurrentVersionID   *string `json:"current_version_id"`
	PublishedVersionID *string `json:"published_version_id"`
	Status             string  `json:"status"`
}

// VersionStateVersionDTO represents a version in the version state view.
type VersionStateVersionDTO struct {
	ID                string  `json:"id"`
	VersionNumber     int     `json:"version_number"`
	Title             string  `json:"title"`
	Summary           *string `json:"summary"`
	BodyMarkdown      string  `json:"body_markdown"`
	ChangeDescription *string `json:"change_description"`
}

// persistedAdminProfile is used for internal persistence operations.
type persistedAdminProfile struct {
	ID        string  `json:"id"`
	Email     string  `json:"email"`
	Username  string  `json:"username"`
	Password  string  `json:"password"`
	FullName  *string `json:"full_name"`
	AvatarURL *string `json:"avatar_url"`
}

// persistedTag is used for internal persistence operations.
type persistedTag struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

// persistedPost is returned after creating a new post.
type persistedPost struct {
	ID                 string   `json:"id"`
	CreatedAt          string   `json:"created_at"`
	UpdatedAt          string   `json:"updated_at"`
	Title              string   `json:"title"`
	Slug               string   `json:"slug"`
	Content            string   `json:"content"`
	AuthorID           string   `json:"author_id"`
	Summary            string   `json:"summary"`
	CoverImage         *string  `json:"cover_image"`
	PublishedAt        *string  `json:"published_at"`
	PublishedVersionID *string  `json:"published_version_id"`
	CurrentVersionID   *string  `json:"current_version_id"`
	EnableComments     bool     `json:"enable_comments"`
	TagIDs             []string `json:"tag_ids"`
	AssetKeys          []string `json:"asset_keys"`
	DraftDirty         bool     `json:"draft_dirty"`
}

// ProjectLink is used for internal persistence of project links.
type ProjectLink struct {
	ID        string  `json:"id"`
	Label     string  `json:"label"`
	URL       string  `json:"url"`
	LinkType  *string `json:"link_type"`
	SortOrder int     `json:"sort_order"`
}

// persistedProject is returned after creating a new project.
type persistedProject struct {
	ID                 string        `json:"id"`
	CreatedAt          string        `json:"created_at"`
	UpdatedAt          string        `json:"updated_at"`
	Title              string        `json:"title"`
	Slug               string        `json:"slug"`
	Content            string        `json:"content"`
	OwnerID            string        `json:"owner_id"`
	Summary            string        `json:"summary"`
	CoverImage         *string       `json:"cover_image"`
	PublishedAt        *string       `json:"published_at"`
	PublishedVersionID *string       `json:"published_version_id"`
	CurrentVersionID   *string       `json:"current_version_id"`
	SortOrder          int           `json:"sort_order"`
	TagIDs             []string      `json:"tag_ids"`
	AssetKeys          []string      `json:"asset_keys"`
	Links              []ProjectLink `json:"links"`
	DraftDirty         bool          `json:"draft_dirty"`
}

// persistedHome is used for internal persistence of home document state.
type persistedHome struct {
	ID                 string         `json:"id"`
	OwnerID            string         `json:"owner_id"`
	UpdatedAt          *string        `json:"updated_at"`
	PublishedAt        *string        `json:"published_at"`
	CurrentVersionID   *string        `json:"current_version_id"`
	PublishedVersionID *string        `json:"published_version_id"`
	Data               map[string]any `json:"data"`
	DraftDirty         bool           `json:"draft_dirty"`
}
