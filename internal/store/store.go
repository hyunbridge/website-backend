// Package store defines the persistence layer interfaces and the PostgreSQL
// implementation for the website backend. It uses Bun ORM for database
// operations and provides content management, authentication, asset tracking,
// and publish-state snapshot capabilities.
package store

import (
	"context"
	"time"
)

type AdminProfile struct {
	ID        string  `json:"id"`
	Email     string  `json:"email"`
	Username  string  `json:"username"`
	FullName  *string `json:"full_name"`
	AvatarURL *string `json:"avatar_url"`
}

type AdminAuthStore interface {
	AuthenticateAdmin(ctx context.Context, email, password string) (AdminProfile, bool)
}

type RefreshTokenStore interface {
	CreateRefreshToken(ctx context.Context, adminID, tokenHash string, expiresAt time.Time) error
	FindRefreshTokenByHash(ctx context.Context, tokenHash string) (*RefreshTokenRecord, error)
	RevokeRefreshToken(ctx context.Context, adminID, tokenHash string) error
	RevokeAllRefreshTokens(ctx context.Context, adminID string) error
}

type RefreshTokenRecord struct {
	ID        string
	AdminID   string
	TokenHash string
	ExpiresAt time.Time
	Revoked   bool
}

type AdminProfileStore interface {
	GetAdminProfile(ctx context.Context) AdminProfile
	UpdateAdminProfile(ctx context.Context, fullName *string, avatarURL *string) (AdminProfile, error)
	UpdateAdminPassword(ctx context.Context, currentPassword, nextPassword string) error
}

type IdentityProfileStore interface {
	GetOrCreateIdentityProfile(ctx context.Context, userID, email string) (AdminProfile, error)
	UpsertIdentityProfile(ctx context.Context, userID, email string, fullName *string, avatarURL *string) (AdminProfile, error)
}

type AssetAdminStore interface {
	AddPostAsset(ctx context.Context, id, objectKey string) error
	AddProjectAsset(ctx context.Context, id, objectKey string) error
	AssetKeyExists(ctx context.Context, objectKey string) (bool, error)
}

type PublishPointerState struct {
	ID                 string  `json:"id"`
	CurrentVersionID   *string `json:"current_version_id,omitempty"`
	PublishedVersionID *string `json:"published_version_id,omitempty"`
	PublishedAt        *string `json:"published_at,omitempty"`
}

type PublishPointerSnapshot struct {
	Posts    []PublishPointerState `json:"posts"`
	Projects []PublishPointerState `json:"projects"`
	Home     PublishPointerState   `json:"home"`
}

type PublishedContentStore interface {
	GetPublishedHomeDocument(ctx context.Context) (HomeDocumentDTO, error)
	ListPostDTOsFiltered(ctx context.Context, includeDraft bool, page int, pageSize int, tagID string) ([]PostDTO, error)
	GetPostDTOBySlug(ctx context.Context, slug string, includeDraft bool) (PostDTO, error)
	GetPublishedPostVersionByID(ctx context.Context, versionID string) (PostVersionDTO, error)
	ListTags(ctx context.Context) []TagDTO
	ListProjectDTOs(ctx context.Context, includeDraft bool) ([]ProjectDTO, error)
	GetProjectDTOBySlug(ctx context.Context, slug string, includeDraft bool) (ProjectDTO, error)
	GetPublishedProjectVersionByID(ctx context.Context, versionID string) (ProjectVersionDTO, error)
}

type HomeAdminStore interface {
	GetHomeDocument(ctx context.Context) HomeDocumentDTO
	GetHomeVersionByID(ctx context.Context, versionID string) (HomeVersionDTO, error)
	GetPublishedHomeDocument(ctx context.Context) (HomeDocumentDTO, error)
	SaveHomeDraft(ctx context.Context, userID string, data map[string]any, changeDescription string, forceNewVersion bool) (HomeDocumentDTO, error)
	SaveHomeVersion(ctx context.Context, userID string, changeDescription string) (HomeDocumentDTO, error)
	PublishHomeCurrentVersion(ctx context.Context, userID string) (HomeDocumentDTO, error)
	ListHomeVersions(ctx context.Context) []HomeVersionDTO
	RestoreHomeVersion(ctx context.Context, versionNumber int, userID string) (HomeDocumentDTO, error)
	CapturePublishedPointerSnapshot() PublishPointerSnapshot
	RestorePublishedPointerSnapshot(snapshot PublishPointerSnapshot) error
	SyncPublishedContentPointers() error
}

type EditorialAdminStore interface {
	ListPostDTOs(ctx context.Context, includeDraft bool) ([]PostDTO, error)
	ListPostDTOsFiltered(ctx context.Context, includeDraft bool, page int, pageSize int, tagID string) ([]PostDTO, error)
	CountPosts(ctx context.Context, includeDraft bool) (int, error)
	GetPostDTOByID(ctx context.Context, id string) (PostDTO, error)
	GetPostDTOBySlug(ctx context.Context, slug string, includeDraft bool) (PostDTO, error)
	CreatePost(ctx context.Context, authorID, title, slug, summary string) (persistedPost, error)
	PatchPost(ctx context.Context, id string, patch PostPatch) (PostDTO, error)
	DeletePostWithAssets(ctx context.Context, id string) ([]string, error)
	GetPostVersionState(ctx context.Context, id string) (VersionStateItemDTO, VersionStateVersionDTO, *VersionStateVersionDTO, error)
	UpdatePostVersion(ctx context.Context, versionID string, title string, summary string, content string, actorID string, changeDescription *string) (string, error)
	CreatePostVersion(ctx context.Context, postID string, title string, summary string, content string, actorID string, changeDescription *string) (string, error)
	SetPostCurrentVersion(ctx context.Context, postID, versionID, title, summary string) error
	PublishPostCurrentVersion(ctx context.Context, postID, userID string) error
	UnpublishPost(ctx context.Context, postID, userID string) error
	ListPostVersions(ctx context.Context, postID string) ([]PostVersionDTO, error)
	GetPostVersionByID(ctx context.Context, versionID string) (PostVersionDTO, error)
	GetPublishedPostVersionByID(ctx context.Context, versionID string) (PostVersionDTO, error)
	RestorePostVersion(ctx context.Context, postID string, versionNumber int, userID string) error

	ListProjectDTOs(ctx context.Context, includeDraft bool) ([]ProjectDTO, error)
	CountProjects(ctx context.Context, includeDraft bool) (int, error)
	GetProjectDTOByID(ctx context.Context, id string) (ProjectDTO, error)
	GetProjectDTOBySlug(ctx context.Context, slug string, includeDraft bool) (ProjectDTO, error)
	CreateProject(ctx context.Context, ownerID, title, slug, summary string) (persistedProject, error)
	PatchProject(ctx context.Context, id string, patch ProjectPatch) (ProjectDTO, error)
	DeleteProjectWithAssets(ctx context.Context, id string) ([]string, error)
	GetProjectVersionState(ctx context.Context, id string) (VersionStateItemDTO, VersionStateVersionDTO, *VersionStateVersionDTO, error)
	UpdateProjectVersion(ctx context.Context, versionID string, title string, summary string, content string, links []ProjectLinkDTO, actorID string, changeDescription *string) (string, error)
	CreateProjectVersion(ctx context.Context, projectID string, title string, summary string, content string, links []ProjectLinkDTO, actorID string, changeDescription *string) (string, error)
	SetProjectCurrentVersion(ctx context.Context, projectID, versionID, title, summary string) error
	PublishProjectCurrentVersion(ctx context.Context, projectID, userID string) error
	UnpublishProject(ctx context.Context, projectID, userID string) error
	ListProjectVersions(ctx context.Context, projectID string) ([]ProjectVersionDTO, error)
	GetProjectVersionByID(ctx context.Context, versionID string) (ProjectVersionDTO, error)
	GetPublishedProjectVersionByID(ctx context.Context, versionID string) (ProjectVersionDTO, error)
	RestoreProjectVersion(ctx context.Context, projectID string, versionNumber int, userID string) error

	ListTags(ctx context.Context) []TagDTO
	CreateTag(ctx context.Context, name, slug string) (persistedTag, error)
	UpdateTag(ctx context.Context, id, name, slug string) (persistedTag, error)
	DeleteTag(ctx context.Context, id string) error
}

type PublishStateStore interface {
	CapturePublishedPointerSnapshot() PublishPointerSnapshot
	RestorePublishedPointerSnapshot(snapshot PublishPointerSnapshot) error
	SyncPublishedContentPointers() error
}

type WorkspaceStore interface {
	AdminAuthStore
	AdminProfileStore
	RefreshTokenStore
	HomeAdminStore
	EditorialAdminStore
}
