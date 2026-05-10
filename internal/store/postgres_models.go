package store

import (
	"time"

	"github.com/uptrace/bun"
)

type adminAccountModel struct {
	bun.BaseModel `bun:"alias:admin_account"`

	ID           string    `bun:"id,pk,type:text"`
	Email        string    `bun:"email,notnull,unique,type:text"`
	Username     string    `bun:"username,notnull,type:text"`
	PasswordHash string    `bun:"password_hash,notnull,type:text"`
	FullName     *string   `bun:"full_name,type:text"`
	AvatarURL    *string   `bun:"avatar_url,type:text"`
	CreatedAt    time.Time `bun:"created_at,notnull,default:now()"`
	UpdatedAt    time.Time `bun:"updated_at,notnull,default:now()"`
}

type identityProfileModel struct {
	bun.BaseModel `bun:"alias:identity_profile"`

	ID        string    `bun:"id,pk,type:text"`
	Email     string    `bun:"email,notnull,type:text"`
	Username  string    `bun:"username,notnull,type:text"`
	FullName  *string   `bun:"full_name,type:text"`
	AvatarURL *string   `bun:"avatar_url,type:text"`
	CreatedAt time.Time `bun:"created_at,notnull,default:now()"`
	UpdatedAt time.Time `bun:"updated_at,notnull,default:now()"`
}

type contentItemModel struct {
	bun.BaseModel `bun:"alias:content_item"`

	ID                 string     `bun:"id,pk,type:text"`
	Type               string     `bun:"type,notnull,type:text"`
	OwnerID            *string    `bun:"owner_id,type:text"`
	Slug               *string    `bun:"slug,type:text"`
	Title              string     `bun:"title,notnull,type:text,default:''"`
	Summary            *string    `bun:"summary,type:text"`
	CoverImage         *string    `bun:"cover_image,type:text"`
	Status             string     `bun:"status,notnull,type:text,default:'draft'"`
	PublishedAt        *time.Time `bun:"published_at"`
	CurrentVersionID   *string    `bun:"current_version_id,type:text"`
	PublishedVersionID *string    `bun:"published_version_id,type:text"`
	Source             string     `bun:"source,notnull,type:text,default:'postgres'"`
	CreatedAt          time.Time  `bun:"created_at,notnull,default:now()"`
	UpdatedAt          time.Time  `bun:"updated_at,notnull,default:now()"`
}

type contentVersionModel struct {
	bun.BaseModel `bun:"alias:content_version"`

	ID                string    `bun:"id,pk,type:text"`
	ContentItemID     string    `bun:"content_item_id,notnull,type:text,unique:content_versions_item_version"`
	VersionNumber     int       `bun:"version_number,notnull,unique:content_versions_item_version"`
	SnapshotStatus    string    `bun:"snapshot_status,notnull,type:text,default:'draft'"`
	BodyFormat        string    `bun:"body_format,notnull,type:text,default:'json'"`
	Title             string    `bun:"title,notnull,type:text,default:''"`
	Summary           *string   `bun:"summary,type:text"`
	BodyJSON          []byte    `bun:"body_json,notnull,type:jsonb,default:'{}'::jsonb"`
	CreatedBy         *string   `bun:"created_by,type:text"`
	ChangeDescription *string   `bun:"change_description,type:text"`
	CreatedAt         time.Time `bun:"created_at,notnull,default:now()"`
}

type contentTagModel struct {
	bun.BaseModel `bun:"alias:content_tag"`

	ID        string    `bun:"id,pk,type:text"`
	Name      string    `bun:"name,notnull,type:text"`
	Slug      string    `bun:"slug,notnull,unique,type:text"`
	CreatedAt time.Time `bun:"created_at,notnull,default:now()"`
}

type contentItemTagModel struct {
	bun.BaseModel `bun:"alias:content_item_tag"`

	ContentItemID string    `bun:"content_item_id,pk,type:text"`
	TagID         string    `bun:"tag_id,pk,type:text"`
	CreatedAt     time.Time `bun:"created_at,notnull,default:now()"`
}

type contentAssetModel struct {
	bun.BaseModel `bun:"alias:content_asset"`

	ContentItemID string    `bun:"content_item_id,pk,type:text"`
	ObjectKey     string    `bun:"object_key,pk,type:text"`
	CreatedAt     time.Time `bun:"created_at,notnull,default:now()"`
}

type assetDeleteJobModel struct {
	bun.BaseModel `bun:"alias:asset_delete_job"`

	ObjectKey     string     `bun:"object_key,pk,type:text"`
	AttemptCount  int        `bun:"attempt_count,notnull,default:0"`
	NextAttemptAt time.Time  `bun:"next_attempt_at,notnull,default:now()"`
	LastError     *string    `bun:"last_error,type:text"`
	CreatedAt     time.Time  `bun:"created_at,notnull,default:now()"`
	UpdatedAt     time.Time  `bun:"updated_at,notnull,default:now()"`
	CompletedAt   *time.Time `bun:"completed_at"`
	AbandonedAt   *time.Time `bun:"abandoned_at"`
}

type postContentModel struct {
	bun.BaseModel `bun:"alias:post_content"`

	ContentItemID  string `bun:"content_item_id,pk,type:text"`
	EnableComments bool   `bun:"enable_comments,notnull,default:true"`
}

type projectContentModel struct {
	bun.BaseModel `bun:"alias:project_content"`

	ContentItemID string `bun:"content_item_id,pk,type:text"`
	SortOrder     int    `bun:"sort_order,notnull,default:0"`
	Links         []byte `bun:"links,notnull,type:jsonb,default:'[]'::jsonb"`
}

type refreshTokenModel struct {
	bun.BaseModel `bun:"alias:refresh_token"`

	ID        string    `bun:"id,pk,type:text"`
	AdminID   string    `bun:"admin_id,notnull,type:text"`
	TokenHash string    `bun:"token_hash,notnull,unique,type:text"`
	ExpiresAt time.Time `bun:"expires_at,notnull"`
	Revoked   bool      `bun:"revoked,notnull,default:false"`
	CreatedAt time.Time `bun:"created_at,notnull,default:now()"`
}

type pageContentModel struct {
	bun.BaseModel `bun:"alias:page_content"`

	ContentItemID string `bun:"content_item_id,pk,type:text"`
	IsSingleton   bool   `bun:"is_singleton,notnull,default:true"`
}
