package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	internalid "github.com/hyunbridge/website/backend/internal/id"
	"github.com/hyunbridge/website/backend/internal/platform/objectstorage"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"github.com/uptrace/bun/driver/pgdriver"
)

const (
	defaultPostgresSchema = "app"
	homePageSlug          = "home"
	adminUsername         = "admin"
)

type PostgresStore struct {
	db            *bun.DB
	schema        string
	tableReplacer *strings.Replacer
}

var pgPositionalArgPattern = regexp.MustCompile(`\$\d+`)

type PostgresOptions struct {
	AutoMigrate     bool
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
}

type adminAccountRow struct {
	ID           string
	Email        string
	Username     string
	PasswordHash string
	FullName     *string
	AvatarURL    *string
}

type contentItemRow struct {
	ID                 string
	Type               string
	OwnerID            *string
	Slug               *string
	Title              string
	Summary            *string
	CoverImage         *string
	Status             string
	PublishedAt        *time.Time
	CurrentVersionID   *string
	PublishedVersionID *string
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

type versionRow struct {
	ID                string
	ContentItemID     string
	VersionNumber     int
	Title             string
	Summary           *string
	BodyJSON          []byte
	ChangeDescription *string
	CreatedAt         time.Time
	CreatedBy         *string
}

type postVersionSnapshot struct {
	Content        string   `json:"content"`
	CoverImage     *string  `json:"cover_image"`
	PublishedAt    *string  `json:"published_at"`
	EnableComments bool     `json:"enable_comments"`
	TagIDs         []string `json:"tag_ids"`
}

type projectVersionSnapshot struct {
	Content     string           `json:"content"`
	CoverImage  *string          `json:"cover_image"`
	PublishedAt *string          `json:"published_at"`
	SortOrder   int              `json:"sort_order"`
	TagIDs      []string         `json:"tag_ids"`
	Links       []ProjectLinkDTO `json:"links"`
}

type assetDeleteJobRow struct {
	ObjectKey    string
	AttemptCount int
}

type AssetDeleteGCResult struct {
	Attempted int
	Succeeded int
	Failed    int
	Abandoned int
}

func NewPostgresStore(ctx context.Context, dbURL string, schema string) (*PostgresStore, error) {
	return newPostgresStore(ctx, dbURL, schema, true, PostgresOptions{AutoMigrate: true})
}

func NewPostgresStoreWithOptions(ctx context.Context, dbURL string, schema string, options PostgresOptions) (*PostgresStore, error) {
	return newPostgresStore(ctx, dbURL, schema, true, options)
}

func NewPostgresStoreForInstall(ctx context.Context, dbURL string, schema string) (*PostgresStore, error) {
	return newPostgresStore(ctx, dbURL, schema, false, PostgresOptions{AutoMigrate: true})
}

func newPostgresStore(ctx context.Context, dbURL string, schema string, requireBootstrap bool, options PostgresOptions) (*PostgresStore, error) {
	if strings.TrimSpace(dbURL) == "" {
		return nil, errors.New("POSTGRES_DSN is required")
	}
	var err error
	schema, err = normalizePostgresSchema(schema)
	if err != nil {
		return nil, err
	}

	connector := pgdriver.NewConnector(
		pgdriver.WithDSN(dbURL),
	)
	sqlDB := sql.OpenDB(connector)
	applyPostgresOptions(sqlDB, options)
	if err := sqlDB.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("ping postgres db: %w", err)
	}
	db := bun.NewDB(sqlDB, pgdialect.New())
	if db == nil {
		_ = sqlDB.Close()
		return nil, errors.New("connect postgres db: bun db init failed")
	}

	store := &PostgresStore{
		db:            db,
		schema:        schema,
		tableReplacer: buildTableTokenReplacer(schema),
	}
	if options.AutoMigrate {
		if err := store.ensureAdminSchema(ctx); err != nil {
			_ = db.Close()
			return nil, err
		}
		if err := store.ensureContentSchema(ctx); err != nil {
			_ = db.Close()
			return nil, err
		}
	}
	if requireBootstrap {
		if err := store.ensureAdminExists(ctx); err != nil {
			_ = db.Close()
			return nil, err
		}
	}
	return store, nil
}

func applyPostgresOptions(sqlDB *sql.DB, options PostgresOptions) {
	if sqlDB == nil {
		return
	}
	if options.MaxOpenConns > 0 {
		sqlDB.SetMaxOpenConns(options.MaxOpenConns)
	}
	if options.MaxIdleConns > 0 {
		sqlDB.SetMaxIdleConns(options.MaxIdleConns)
	}
	if options.ConnMaxLifetime > 0 {
		sqlDB.SetConnMaxLifetime(options.ConnMaxLifetime)
	}
}

func operationContext(parent context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if parent == nil {
		parent = context.Background()
	}
	return context.WithTimeout(parent, timeout)
}

func (s *PostgresStore) ensureAdminExists(ctx context.Context) error {
	count, err := s.countAdmins(ctx)
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrBootstrapRequired()
	}
	return nil
}

func (s *PostgresStore) InstallAdmin(ctx context.Context, email string, password string) error {
	email = strings.TrimSpace(email)
	password = strings.TrimSpace(password)
	if email == "" || password == "" {
		return errors.New("admin email and password are required")
	}

	count, err := s.countAdmins(ctx)
	if err != nil {
		return err
	}
	if count > 0 {
		return ErrBootstrapAlreadyInitialized()
	}

	hash, err := hashPasswordArgon2id(password)
	if err != nil {
		return fmt.Errorf("hash admin password: %w", err)
	}
	now := time.Now().UTC()
	_, err = s.exec(ctx, `
INSERT INTO {{admin_accounts}} (
  id, email, username, password_hash, full_name, avatar_url, created_at, updated_at
) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
`,
		internalid.NewPersistentID(),
		email,
		adminUsername,
		hash,
		nil,
		nil,
		now,
		now,
	)
	if err != nil {
		return fmt.Errorf("insert admin account: %w", err)
	}
	return nil
}

func (s *PostgresStore) countAdmins(ctx context.Context) (int, error) {
	count := 0
	if err := s.queryRow(ctx, `SELECT COUNT(*) FROM {{admin_accounts}}`).Scan(&count); err != nil {
		return 0, fmt.Errorf("count admin_accounts: %w", err)
	}
	return count, nil
}

func (s *PostgresStore) Close() {
	if s == nil || s.db == nil {
		return
	}
	_ = s.db.Close()
}

func (s *PostgresStore) Ping(ctx context.Context) error {
	if s == nil || s.db == nil {
		return errors.New("postgres store is not initialized")
	}
	return s.db.PingContext(ctx)
}

func (s *PostgresStore) ensureAdminSchema(ctx context.Context) error {
	if s == nil || s.db == nil {
		return errors.New("postgres store is not initialized")
	}
	if _, err := s.exec(ctx, fmt.Sprintf("CREATE SCHEMA IF NOT EXISTS %s", quotePostgresIdentifier(s.schema))); err != nil {
		return fmt.Errorf("ensure schema %q: %w", s.schema, err)
	}
	_, err := s.exec(ctx, `
CREATE TABLE IF NOT EXISTS {{admin_accounts}} (
  id text PRIMARY KEY,
  email text NOT NULL UNIQUE,
  username text NOT NULL,
  password_hash text NOT NULL,
  full_name text NULL,
  avatar_url text NULL,
  created_at timestamp with time zone NOT NULL DEFAULT now(),
  updated_at timestamp with time zone NOT NULL DEFAULT now()
);
`)
	if err != nil {
		return fmt.Errorf("ensure admin_accounts table: %w", err)
	}
	_, err = s.exec(ctx, `
CREATE TABLE IF NOT EXISTS {{identity_profiles}} (
  id text PRIMARY KEY,
  email text NOT NULL,
  username text NOT NULL,
  full_name text NULL,
  avatar_url text NULL,
  created_at timestamp with time zone NOT NULL DEFAULT now(),
  updated_at timestamp with time zone NOT NULL DEFAULT now()
);
`)
	if err != nil {
		return fmt.Errorf("ensure identity_profiles table: %w", err)
	}
	if _, err := s.exec(ctx, `ALTER TABLE {{admin_accounts}} DROP COLUMN IF EXISTS git_author_name`); err != nil {
		return fmt.Errorf("drop admin_accounts.git_author_name: %w", err)
	}
	if _, err := s.exec(ctx, `ALTER TABLE {{admin_accounts}} DROP COLUMN IF EXISTS git_author_email`); err != nil {
		return fmt.Errorf("drop admin_accounts.git_author_email: %w", err)
	}
	return nil
}

func (s *PostgresStore) ensureContentSchema(ctx context.Context) error {
	if s == nil || s.db == nil {
		return errors.New("postgres store is not initialized")
	}

	statements := []struct {
		name string
		sql  string
	}{
		{
			name: "content_items",
			sql: `
CREATE TABLE IF NOT EXISTS {{content_items}} (
  id text PRIMARY KEY,
  type text NOT NULL,
  owner_id text NULL,
  slug text NULL,
  title text NOT NULL DEFAULT '',
  summary text NULL,
  cover_image text NULL,
  status text NOT NULL DEFAULT 'draft',
  published_at timestamp with time zone NULL,
  current_version_id text NULL,
  published_version_id text NULL,
  source text NOT NULL DEFAULT 'postgres',
  created_at timestamp with time zone NOT NULL DEFAULT now(),
  updated_at timestamp with time zone NOT NULL DEFAULT now()
);
`,
		},
		{
			name: "content_versions",
			sql: `
CREATE TABLE IF NOT EXISTS {{content_versions}} (
  id text PRIMARY KEY,
  content_item_id text NOT NULL REFERENCES {{content_items}}(id) ON DELETE CASCADE,
  version_number integer NOT NULL,
  snapshot_status text NOT NULL DEFAULT 'draft',
  body_format text NOT NULL DEFAULT 'json',
  title text NOT NULL DEFAULT '',
  summary text NULL,
  body_json jsonb NOT NULL DEFAULT '{}'::jsonb,
  created_by text NULL,
  change_description text NULL,
  created_at timestamp with time zone NOT NULL DEFAULT now(),
  UNIQUE (content_item_id, version_number)
);
`,
		},
		{
			name: "content_tags",
			sql: `
CREATE TABLE IF NOT EXISTS {{content_tags}} (
  id text PRIMARY KEY,
  name text NOT NULL,
  slug text NOT NULL UNIQUE,
  created_at timestamp with time zone NOT NULL DEFAULT now()
);
`,
		},
		{
			name: "content_item_tags",
			sql: `
CREATE TABLE IF NOT EXISTS {{content_item_tags}} (
  content_item_id text NOT NULL REFERENCES {{content_items}}(id) ON DELETE CASCADE,
  tag_id text NOT NULL REFERENCES {{content_tags}}(id) ON DELETE CASCADE,
  created_at timestamp with time zone NOT NULL DEFAULT now(),
  PRIMARY KEY (content_item_id, tag_id)
);
`,
		},
		{
			name: "content_assets",
			sql: `
CREATE TABLE IF NOT EXISTS {{content_assets}} (
  content_item_id text NOT NULL REFERENCES {{content_items}}(id) ON DELETE CASCADE,
  object_key text NOT NULL,
  created_at timestamp with time zone NOT NULL DEFAULT now(),
  PRIMARY KEY (content_item_id, object_key)
);
`,
		},
		{
			name: "asset_delete_jobs",
			sql: `
CREATE TABLE IF NOT EXISTS {{asset_delete_jobs}} (
  object_key text PRIMARY KEY,
  attempt_count integer NOT NULL DEFAULT 0,
  next_attempt_at timestamp with time zone NOT NULL DEFAULT now(),
  last_error text NULL,
  created_at timestamp with time zone NOT NULL DEFAULT now(),
  updated_at timestamp with time zone NOT NULL DEFAULT now(),
  completed_at timestamp with time zone NULL,
  abandoned_at timestamp with time zone NULL
);
`,
		},
		{
			name: "post_contents",
			sql: `
CREATE TABLE IF NOT EXISTS {{post_contents}} (
  content_item_id text PRIMARY KEY REFERENCES {{content_items}}(id) ON DELETE CASCADE,
  enable_comments boolean NOT NULL DEFAULT true
);
`,
		},
		{
			name: "project_contents",
			sql: `
CREATE TABLE IF NOT EXISTS {{project_contents}} (
  content_item_id text PRIMARY KEY REFERENCES {{content_items}}(id) ON DELETE CASCADE,
  sort_order integer NOT NULL DEFAULT 0,
  links jsonb NOT NULL DEFAULT '[]'::jsonb
);
`,
		},
		{
			name: "page_contents",
			sql: `
CREATE TABLE IF NOT EXISTS {{page_contents}} (
  content_item_id text PRIMARY KEY REFERENCES {{content_items}}(id) ON DELETE CASCADE,
  is_singleton boolean NOT NULL DEFAULT true
);
`,
		},
		{
			name: "idx_content_items_type_slug_unique",
			sql: `
CREATE UNIQUE INDEX IF NOT EXISTS idx_content_items_type_slug_unique
ON {{content_items}} (type, slug)
WHERE slug IS NOT NULL;
`,
		},
		{
			name: "idx_content_items_type_status_published",
			sql: `
CREATE INDEX IF NOT EXISTS idx_content_items_type_status_published
ON {{content_items}} (type, status, published_version_id);
`,
		},
		{
			name: "idx_content_items_type_published_at",
			sql: `
CREATE INDEX IF NOT EXISTS idx_content_items_type_published_at
ON {{content_items}} (type, published_at DESC, created_at DESC);
`,
		},
		{
			name: "idx_content_versions_item_created",
			sql: `
CREATE INDEX IF NOT EXISTS idx_content_versions_item_created
ON {{content_versions}} (content_item_id, version_number DESC);
`,
		},
		{
			name: "idx_content_item_tags_tag_item",
			sql: `
CREATE INDEX IF NOT EXISTS idx_content_item_tags_tag_item
ON {{content_item_tags}} (tag_id, content_item_id);
`,
		},
		{
			name: "idx_content_assets_item",
			sql: `
CREATE INDEX IF NOT EXISTS idx_content_assets_item
ON {{content_assets}} (content_item_id, created_at DESC, object_key);
`,
		},
		{
			name: "idx_asset_delete_jobs_pending",
			sql: `
CREATE INDEX IF NOT EXISTS idx_asset_delete_jobs_pending
ON {{asset_delete_jobs}} (next_attempt_at ASC, created_at ASC)
WHERE completed_at IS NULL AND abandoned_at IS NULL;
`,
		},
		{
			name: "content_items_type_check",
			sql: `
DO $$
BEGIN
  ALTER TABLE {{content_items}}
  ADD CONSTRAINT content_items_type_check
  CHECK (type IN ('post', 'project', 'page')) NOT VALID;
EXCEPTION WHEN duplicate_object THEN
  NULL;
END $$;
`,
		},
		{
			name: "content_items_status_check",
			sql: `
DO $$
BEGIN
  ALTER TABLE {{content_items}}
  ADD CONSTRAINT content_items_status_check
  CHECK (status IN ('draft', 'published')) NOT VALID;
EXCEPTION WHEN duplicate_object THEN
  NULL;
END $$;
`,
		},
		{
			name: "content_items_current_version_fk",
			sql: `
DO $$
BEGIN
  ALTER TABLE {{content_items}}
  ADD CONSTRAINT content_items_current_version_fk
  FOREIGN KEY (current_version_id) REFERENCES {{content_versions}}(id) ON DELETE SET NULL NOT VALID;
EXCEPTION WHEN duplicate_object THEN
  NULL;
END $$;
`,
		},
		{
			name: "content_items_published_version_fk",
			sql: `
DO $$
BEGIN
  ALTER TABLE {{content_items}}
  ADD CONSTRAINT content_items_published_version_fk
  FOREIGN KEY (published_version_id) REFERENCES {{content_versions}}(id) ON DELETE SET NULL NOT VALID;
EXCEPTION WHEN duplicate_object THEN
  NULL;
END $$;
`,
		},
	}

	for _, statement := range statements {
		if _, err := s.exec(ctx, statement.sql); err != nil {
			return fmt.Errorf("ensure %s: %w", statement.name, err)
		}
	}

	return nil
}

func (s *PostgresStore) AuthenticateAdmin(ctx context.Context, email, password string) bool {
	ctx, cancel := operationContext(ctx, 5*time.Second)
	defer cancel()
	password = strings.TrimSpace(password)
	account, err := s.getAdminByEmail(ctx, email)
	if err != nil {
		_ = verifyPasswordArgon2id(fallbackAdminPasswordHash, password)
		return false
	}
	if account.PasswordHash == "" {
		_ = verifyPasswordArgon2id(fallbackAdminPasswordHash, password)
		return false
	}
	return verifyPasswordArgon2id(account.PasswordHash, password)
}

func (s *PostgresStore) GetAdminProfile(ctx context.Context) AdminProfile {
	ctx, cancel := operationContext(ctx, 5*time.Second)
	defer cancel()
	account, err := s.getFirstAdmin(ctx)
	if err != nil {
		return AdminProfile{
			ID:       "",
			Email:    "",
			Username: adminUsername,
		}
	}
	return account.toAdminProfile()
}

func (s *PostgresStore) UpdateAdminProfile(ctx context.Context, fullName *string, avatarURL *string) (AdminProfile, error) {
	ctx, cancel := operationContext(ctx, 5*time.Second)
	defer cancel()
	account, err := s.getFirstAdmin(ctx)
	if err != nil {
		return AdminProfile{}, err
	}
	now := time.Now().UTC()
	_, err = s.exec(ctx, `
UPDATE {{admin_accounts}}
SET full_name=$2, avatar_url=$3, updated_at=$4
WHERE id=$1
`,
		account.ID,
		normalizeOptionalString(fullName),
		normalizeOptionalString(avatarURL),
		now,
	)
	if err != nil {
		return AdminProfile{}, err
	}
	next, err := s.getAdminByID(ctx, account.ID)
	if err != nil {
		return AdminProfile{}, err
	}
	return next.toAdminProfile(), nil
}

func (s *PostgresStore) UpdateAdminPassword(ctx context.Context, currentPassword, nextPassword string) error {
	ctx, cancel := operationContext(ctx, 5*time.Second)
	defer cancel()
	account, err := s.getFirstAdmin(ctx)
	if err != nil {
		return err
	}
	if !verifyPasswordArgon2id(account.PasswordHash, strings.TrimSpace(currentPassword)) {
		return ErrInvalidPassword()
	}
	hash, err := hashPasswordArgon2id(strings.TrimSpace(nextPassword))
	if err != nil {
		return err
	}
	_, err = s.exec(ctx, `UPDATE {{admin_accounts}} SET password_hash=$2, updated_at=$3 WHERE id=$1`, account.ID, hash, time.Now().UTC())
	return err
}

func (s *PostgresStore) GetOrCreateIdentityProfile(ctx context.Context, userID, email string) (AdminProfile, error) {
	ctx, cancel := operationContext(ctx, 5*time.Second)
	defer cancel()

	trimmedUserID := strings.TrimSpace(userID)
	if trimmedUserID == "" {
		return AdminProfile{}, errors.New("identity user id is required")
	}
	trimmedEmail := strings.TrimSpace(email)
	now := time.Now().UTC()
	username := deriveIdentityUsername(trimmedUserID, trimmedEmail)

	_, err := s.exec(ctx, `
INSERT INTO {{identity_profiles}} (id, email, username, full_name, avatar_url, created_at, updated_at)
VALUES ($1,$2,$3,NULL,NULL,$4,$4)
ON CONFLICT (id)
DO UPDATE SET email=EXCLUDED.email, username=EXCLUDED.username, updated_at=EXCLUDED.updated_at
`, trimmedUserID, trimmedEmail, username, now)
	if err != nil {
		return AdminProfile{}, err
	}

	return s.getIdentityProfileByID(ctx, trimmedUserID)
}

func (s *PostgresStore) UpsertIdentityProfile(ctx context.Context, userID, email string, fullName *string, avatarURL *string) (AdminProfile, error) {
	ctx, cancel := operationContext(ctx, 5*time.Second)
	defer cancel()

	trimmedUserID := strings.TrimSpace(userID)
	if trimmedUserID == "" {
		return AdminProfile{}, errors.New("identity user id is required")
	}
	trimmedEmail := strings.TrimSpace(email)
	now := time.Now().UTC()
	username := deriveIdentityUsername(trimmedUserID, trimmedEmail)

	_, err := s.exec(ctx, `
INSERT INTO {{identity_profiles}} (id, email, username, full_name, avatar_url, created_at, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$6)
ON CONFLICT (id)
DO UPDATE SET
  email=EXCLUDED.email,
  username=EXCLUDED.username,
  full_name=EXCLUDED.full_name,
  avatar_url=EXCLUDED.avatar_url,
  updated_at=EXCLUDED.updated_at
`, trimmedUserID, trimmedEmail, username, normalizeOptionalString(fullName), normalizeOptionalString(avatarURL), now)
	if err != nil {
		return AdminProfile{}, err
	}

	return s.getIdentityProfileByID(ctx, trimmedUserID)
}

func (s *PostgresStore) AddPostAsset(ctx context.Context, id, objectKey string) error {
	return s.addContentAsset(ctx, "post", id, objectKey)
}

func (s *PostgresStore) AddProjectAsset(ctx context.Context, id, objectKey string) error {
	return s.addContentAsset(ctx, "project", id, objectKey)
}

func (s *PostgresStore) AssetKeyExists(ctx context.Context, objectKey string) (bool, error) {
	ctx, cancel := operationContext(ctx, 5*time.Second)
	defer cancel()

	trimmedObjectKey := strings.TrimSpace(objectKey)
	if trimmedObjectKey == "" {
		return false, nil
	}
	var exists bool
	err := s.queryRow(ctx, `
SELECT EXISTS(
  SELECT 1
  FROM {{content_assets}}
  WHERE object_key=$1
)
`, trimmedObjectKey).Scan(&exists)
	if err != nil {
		return false, err
	}
	return exists, nil
}

func (s *PostgresStore) addContentAsset(ctx context.Context, contentType string, id string, objectKey string) error {
	ctx, cancel := operationContext(ctx, 5*time.Second)
	defer cancel()
	trimmedID := strings.TrimSpace(id)
	trimmedObjectKey := strings.TrimSpace(objectKey)
	if trimmedID == "" {
		return ErrNotFound()
	}
	if trimmedObjectKey == "" {
		return errors.New("object key is required")
	}

	var exists bool
	err := s.queryRow(ctx, `SELECT EXISTS(SELECT 1 FROM {{content_items}} WHERE id=$1 AND type=$2)`, trimmedID, strings.TrimSpace(contentType)).Scan(&exists)
	if err != nil {
		return err
	}
	if !exists {
		return ErrNotFound()
	}
	_, err = s.exec(ctx, `
INSERT INTO {{content_assets}} (content_item_id, object_key, created_at)
VALUES ($1,$2,$3)
ON CONFLICT (content_item_id, object_key) DO NOTHING
`, trimmedID, trimmedObjectKey, time.Now().UTC())
	if err != nil {
		return err
	}

	return nil
}

func (s *PostgresStore) getIdentityProfileByID(ctx context.Context, userID string) (AdminProfile, error) {
	var profile AdminProfile
	if err := s.queryRow(ctx, `
SELECT id, email, username, full_name, avatar_url
FROM {{identity_profiles}}
WHERE id=$1
`, strings.TrimSpace(userID)).Scan(&profile.ID, &profile.Email, &profile.Username, &profile.FullName, &profile.AvatarURL); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return AdminProfile{}, ErrNotFound()
		}
		return AdminProfile{}, err
	}
	profile.FullName = cloneOptionalString(profile.FullName)
	profile.AvatarURL = cloneOptionalString(profile.AvatarURL)
	return profile, nil
}

func deriveIdentityUsername(userID string, email string) string {
	trimmedEmail := strings.TrimSpace(email)
	if trimmedEmail != "" {
		if at := strings.Index(trimmedEmail, "@"); at > 0 {
			if candidate := strings.TrimSpace(trimmedEmail[:at]); candidate != "" {
				return candidate
			}
		}
		return trimmedEmail
	}
	return strings.TrimSpace(userID)
}

func (s *PostgresStore) listAssetKeysByContentIDTx(ctx context.Context, tx bun.Tx, contentItemID string) ([]string, error) {
	rows, err := s.txQuery(ctx, tx, `
SELECT object_key
FROM {{content_assets}}
WHERE content_item_id=$1
ORDER BY created_at ASC, object_key ASC
`, strings.TrimSpace(contentItemID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	keys := make([]string, 0)
	for rows.Next() {
		var key string
		if scanErr := rows.Scan(&key); scanErr != nil {
			continue
		}
		trimmed := strings.TrimSpace(key)
		if trimmed == "" {
			continue
		}
		keys = append(keys, trimmed)
	}
	return keys, nil
}

func (s *PostgresStore) enqueueAssetDeleteJobsTx(ctx context.Context, tx bun.Tx, keys []string) error {
	normalizedKeys := normalizeAssetKeys(keys)
	if len(normalizedKeys) == 0 {
		return nil
	}

	now := time.Now().UTC()
	for _, key := range normalizedKeys {
		var stillReferenced bool
		if err := s.txQueryRow(ctx, tx, `
SELECT EXISTS(
  SELECT 1
  FROM {{content_assets}}
  WHERE object_key=$1
)
`, key).Scan(&stillReferenced); err != nil {
			return err
		}
		// Another content item still references this object key, so GC must not delete it.
		if stillReferenced {
			continue
		}
		if _, err := s.txExec(ctx, tx, `
INSERT INTO {{asset_delete_jobs}} (
  object_key, attempt_count, next_attempt_at, last_error, created_at, updated_at, completed_at, abandoned_at
) VALUES ($1,0,$2,NULL,$2,$2,NULL,NULL)
ON CONFLICT (object_key)
DO UPDATE SET
  attempt_count=0,
  next_attempt_at=EXCLUDED.next_attempt_at,
  last_error=NULL,
  updated_at=EXCLUDED.updated_at,
  completed_at=NULL,
  abandoned_at=NULL
`, key, now); err != nil {
			return err
		}
	}

	return nil
}

func (s *PostgresStore) ProcessAssetDeleteJobs(ctx context.Context, storage objectstorage.Client, batchSize int, maxAttempts int) (AssetDeleteGCResult, error) {
	result := AssetDeleteGCResult{}
	if batchSize <= 0 {
		batchSize = 50
	}
	if maxAttempts <= 0 {
		maxAttempts = 20
	}
	if !storage.IsConfigured() {
		return result, nil
	}

	jobs, err := s.claimPendingAssetDeleteJobs(ctx, batchSize)
	if err != nil {
		return result, err
	}
	result.Attempted = len(jobs)

	for _, job := range jobs {
		deleteErr := storage.DeleteObjects(ctx, []string{job.ObjectKey})
		if deleteErr == nil {
			if err := s.markAssetDeleteJobCompleted(ctx, job.ObjectKey); err != nil {
				return result, err
			}
			result.Succeeded++
			continue
		}

		nextAttemptCount := job.AttemptCount + 1
		abandon := nextAttemptCount >= maxAttempts
		if err := s.markAssetDeleteJobFailed(ctx, job.ObjectKey, nextAttemptCount, deleteErr, abandon); err != nil {
			return result, err
		}
		result.Failed++
		if abandon {
			result.Abandoned++
		}
	}

	return result, nil
}

func (s *PostgresStore) claimPendingAssetDeleteJobs(ctx context.Context, limit int) ([]assetDeleteJobRow, error) {
	if limit <= 0 {
		limit = 50
	}
	now := time.Now().UTC()
	claimUntil := now.Add(2 * time.Minute)

	rows, err := s.query(ctx, `
WITH picked AS (
  SELECT object_key
  FROM {{asset_delete_jobs}}
  WHERE completed_at IS NULL
    AND abandoned_at IS NULL
    AND next_attempt_at <= $1
  ORDER BY next_attempt_at ASC, created_at ASC
  LIMIT $2
  FOR UPDATE SKIP LOCKED
)
UPDATE {{asset_delete_jobs}} AS jobs
SET next_attempt_at=$3, updated_at=$1
FROM picked
WHERE jobs.object_key = picked.object_key
RETURNING jobs.object_key, jobs.attempt_count
`, now, limit, claimUntil)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	jobs := make([]assetDeleteJobRow, 0, limit)
	for rows.Next() {
		var job assetDeleteJobRow
		if scanErr := rows.Scan(&job.ObjectKey, &job.AttemptCount); scanErr != nil {
			continue
		}
		job.ObjectKey = strings.TrimSpace(job.ObjectKey)
		if job.ObjectKey == "" {
			continue
		}
		jobs = append(jobs, job)
	}
	return jobs, nil
}

func (s *PostgresStore) markAssetDeleteJobCompleted(ctx context.Context, objectKey string) error {
	_, err := s.exec(ctx, `
UPDATE {{asset_delete_jobs}}
SET completed_at=$2, updated_at=$2, last_error=NULL
WHERE object_key=$1
`, strings.TrimSpace(objectKey), time.Now().UTC())
	return err
}

func (s *PostgresStore) markAssetDeleteJobFailed(ctx context.Context, objectKey string, attemptCount int, cause error, abandon bool) error {
	now := time.Now().UTC()
	lastError := ""
	if cause != nil {
		lastError = strings.TrimSpace(cause.Error())
	}
	if len(lastError) > 2000 {
		lastError = lastError[:2000]
	}

	if abandon {
		_, err := s.exec(ctx, `
UPDATE {{asset_delete_jobs}}
SET attempt_count=$2, updated_at=$3, last_error=$4, abandoned_at=$3
WHERE object_key=$1
`, strings.TrimSpace(objectKey), attemptCount, now, normalizeOptionalString(&lastError))
		return err
	}

	_, err := s.exec(ctx, `
UPDATE {{asset_delete_jobs}}
SET attempt_count=$2, next_attempt_at=$3, updated_at=$4, last_error=$5
WHERE object_key=$1
`, strings.TrimSpace(objectKey), attemptCount, now.Add(assetDeleteBackoff(attemptCount)), now, normalizeOptionalString(&lastError))
	return err
}

func assetDeleteBackoff(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	delay := 30 * time.Second
	for i := 1; i < attempt; i++ {
		if delay >= 12*time.Hour {
			return 12 * time.Hour
		}
		delay *= 2
	}
	if delay > 12*time.Hour {
		return 12 * time.Hour
	}
	return delay
}

func normalizeAssetKeys(keys []string) []string {
	seen := make(map[string]struct{}, len(keys))
	result := make([]string, 0, len(keys))
	for _, key := range keys {
		trimmed := strings.TrimSpace(key)
		if trimmed == "" {
			continue
		}
		if _, ok := seen[trimmed]; ok {
			continue
		}
		seen[trimmed] = struct{}{}
		result = append(result, trimmed)
	}
	return result
}

func (a adminAccountRow) toAdminProfile() AdminProfile {
	return AdminProfile{
		ID:        a.ID,
		Email:     a.Email,
		Username:  a.Username,
		FullName:  cloneOptionalString(a.FullName),
		AvatarURL: cloneOptionalString(a.AvatarURL),
	}
}

func (s *PostgresStore) getFirstAdmin(ctx context.Context) (adminAccountRow, error) {
	row := s.queryRow(ctx, `
SELECT id, email, username, password_hash, full_name, avatar_url
FROM {{admin_accounts}}
ORDER BY created_at ASC
LIMIT 1
`)
	return scanAdminAccount(row)
}

func (s *PostgresStore) getAdminByID(ctx context.Context, id string) (adminAccountRow, error) {
	row := s.queryRow(ctx, `
SELECT id, email, username, password_hash, full_name, avatar_url
FROM {{admin_accounts}}
WHERE id=$1
`, strings.TrimSpace(id))
	return scanAdminAccount(row)
}

func (s *PostgresStore) getAdminByEmail(ctx context.Context, email string) (adminAccountRow, error) {
	row := s.queryRow(ctx, `
SELECT id, email, username, password_hash, full_name, avatar_url
FROM {{admin_accounts}}
WHERE LOWER(email)=LOWER($1)
`, strings.TrimSpace(email))
	return scanAdminAccount(row)
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanAdminAccount(row rowScanner) (adminAccountRow, error) {
	var account adminAccountRow
	if err := row.Scan(
		&account.ID,
		&account.Email,
		&account.Username,
		&account.PasswordHash,
		&account.FullName,
		&account.AvatarURL,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return adminAccountRow{}, ErrNotFound()
		}
		return adminAccountRow{}, err
	}
	return account, nil
}

func normalizeOptionalString(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func toRFC3339Ptr(value *time.Time) *string {
	if value == nil {
		return nil
	}
	text := value.UTC().Format(time.RFC3339)
	return &text
}

func fromRFC3339Ptr(value *string) *time.Time {
	if value == nil {
		return nil
	}
	parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(*value))
	if err != nil {
		return nil
	}
	return &parsed
}

func coalesceTime(value *time.Time, fallback time.Time) *time.Time {
	if value != nil {
		return value
	}
	copied := fallback
	return &copied
}

func decodeBodyToString(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	var anyValue any
	if err := json.Unmarshal(raw, &anyValue); err != nil {
		return strings.TrimSpace(string(raw))
	}
	switch typed := anyValue.(type) {
	case string:
		return typed
	case map[string]any:
		if content, ok := typed["content"].(string); ok {
			return content
		}
		encoded, _ := json.Marshal(typed)
		return string(encoded)
	default:
		encoded, _ := json.Marshal(anyValue)
		return string(encoded)
	}
}

func decodePostSnapshot(raw []byte) postVersionSnapshot {
	if len(raw) == 0 {
		return postVersionSnapshot{EnableComments: true}
	}
	var anyValue any
	if err := json.Unmarshal(raw, &anyValue); err != nil {
		return postVersionSnapshot{
			Content:        strings.TrimSpace(string(raw)),
			EnableComments: true,
		}
	}
	switch typed := anyValue.(type) {
	case string:
		return postVersionSnapshot{
			Content:        typed,
			EnableComments: true,
		}
	case map[string]any:
		snapshot := postVersionSnapshot{
			EnableComments: true,
		}
		if content, ok := typed["content"].(string); ok {
			snapshot.Content = content
		}
		if coverImage, ok := typed["cover_image"].(string); ok && strings.TrimSpace(coverImage) != "" {
			snapshot.CoverImage = &coverImage
		}
		if publishedAt, ok := typed["published_at"].(string); ok && strings.TrimSpace(publishedAt) != "" {
			snapshot.PublishedAt = &publishedAt
		}
		if enableComments, ok := typed["enable_comments"].(bool); ok {
			snapshot.EnableComments = enableComments
		}
		if tagIDs, ok := typed["tag_ids"].([]any); ok {
			snapshot.TagIDs = make([]string, 0, len(tagIDs))
			for _, value := range tagIDs {
				text, ok := value.(string)
				if !ok || strings.TrimSpace(text) == "" {
					continue
				}
				snapshot.TagIDs = append(snapshot.TagIDs, text)
			}
		}
		return snapshot
	default:
		return postVersionSnapshot{
			Content:        decodeBodyToString(raw),
			EnableComments: true,
		}
	}
}

func decodeProjectSnapshot(raw []byte) projectVersionSnapshot {
	if len(raw) == 0 {
		return projectVersionSnapshot{}
	}
	var anyValue any
	if err := json.Unmarshal(raw, &anyValue); err != nil {
		return projectVersionSnapshot{Content: strings.TrimSpace(string(raw))}
	}
	switch typed := anyValue.(type) {
	case string:
		return projectVersionSnapshot{Content: typed}
	case map[string]any:
		snapshot := projectVersionSnapshot{}
		if content, ok := typed["content"].(string); ok {
			snapshot.Content = content
		}
		if coverImage, ok := typed["cover_image"].(string); ok && strings.TrimSpace(coverImage) != "" {
			snapshot.CoverImage = &coverImage
		}
		if publishedAt, ok := typed["published_at"].(string); ok && strings.TrimSpace(publishedAt) != "" {
			snapshot.PublishedAt = &publishedAt
		}
		if sortOrder, ok := typed["sort_order"].(float64); ok {
			snapshot.SortOrder = int(sortOrder)
		}
		if tagIDs, ok := typed["tag_ids"].([]any); ok {
			snapshot.TagIDs = make([]string, 0, len(tagIDs))
			for _, value := range tagIDs {
				text, ok := value.(string)
				if !ok || strings.TrimSpace(text) == "" {
					continue
				}
				snapshot.TagIDs = append(snapshot.TagIDs, text)
			}
		}
		if linksAny, ok := typed["links"].([]any); ok {
			links := make([]ProjectLinkDTO, 0, len(linksAny))
			for index, value := range linksAny {
				entry, ok := value.(map[string]any)
				if !ok {
					continue
				}
				label, _ := entry["label"].(string)
				url, _ := entry["url"].(string)
				if strings.TrimSpace(label) == "" && strings.TrimSpace(url) == "" {
					continue
				}
				id, _ := entry["id"].(string)
				if strings.TrimSpace(id) == "" {
					id = internalid.NewPersistentID()
				}
				var linkType *string
				if text, ok := entry["link_type"].(string); ok && strings.TrimSpace(text) != "" {
					trimmed := strings.TrimSpace(text)
					linkType = &trimmed
				}
				sortOrder := index
				if valueFloat, ok := entry["sort_order"].(float64); ok {
					sortOrder = int(valueFloat)
				}
				links = append(links, ProjectLinkDTO{
					ID:        id,
					Label:     label,
					URL:       url,
					LinkType:  linkType,
					SortOrder: sortOrder,
				})
			}
			snapshot.Links = links
		}
		return snapshot
	default:
		return projectVersionSnapshot{Content: decodeBodyToString(raw)}
	}
}

func normalizePostgresSchema(input string) (string, error) {
	schema := strings.TrimSpace(input)
	if schema == "" {
		schema = defaultPostgresSchema
	}
	if !isValidPostgresIdentifier(schema) {
		return "", fmt.Errorf("invalid POSTGRES_SCHEMA: %q", input)
	}
	return schema, nil
}

func isValidPostgresIdentifier(value string) bool {
	if value == "" {
		return false
	}
	for i, ch := range value {
		switch {
		case ch == '_':
			continue
		case ch >= 'a' && ch <= 'z':
			continue
		case ch >= 'A' && ch <= 'Z':
			continue
		case ch >= '0' && ch <= '9':
			if i == 0 {
				return false
			}
			continue
		default:
			return false
		}
	}
	return true
}

func quotePostgresIdentifier(value string) string {
	return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
}

func buildTableTokenReplacer(schema string) *strings.Replacer {
	qualified := func(table string) string {
		return quotePostgresIdentifier(schema) + "." + quotePostgresIdentifier(table)
	}
	return strings.NewReplacer(
		"{{admin_accounts}}", qualified("admin_accounts"),
		"{{identity_profiles}}", qualified("identity_profiles"),
		"{{content_items}}", qualified("content_items"),
		"{{content_versions}}", qualified("content_versions"),
		"{{content_tags}}", qualified("content_tags"),
		"{{content_item_tags}}", qualified("content_item_tags"),
		"{{content_assets}}", qualified("content_assets"),
		"{{asset_delete_jobs}}", qualified("asset_delete_jobs"),
		"{{post_contents}}", qualified("post_contents"),
		"{{project_contents}}", qualified("project_contents"),
		"{{page_contents}}", qualified("page_contents"),
	)
}

func (s *PostgresStore) expandSQL(query string) string {
	if s == nil || s.tableReplacer == nil || query == "" {
		return query
	}
	return s.tableReplacer.Replace(query)
}

func normalizeSQLArgs(query string, args []any) (string, []any, error) {
	if !pgPositionalArgPattern.MatchString(query) {
		return query, args, nil
	}
	var b strings.Builder
	b.Grow(len(query))
	normalizedArgs := make([]any, 0, len(args))
	replaced := false
	inSingleQuote := false
	for index := 0; index < len(query); {
		ch := query[index]
		if !inSingleQuote && ch == '-' && index+1 < len(query) && query[index+1] == '-' {
			end := index + 2
			for end < len(query) && query[end] != '\n' {
				end++
			}
			b.WriteString(query[index:end])
			index = end
			continue
		}
		if !inSingleQuote && ch == '/' && index+1 < len(query) && query[index+1] == '*' {
			end := index + 2
			for end+1 < len(query) && !(query[end] == '*' && query[end+1] == '/') {
				end++
			}
			if end+1 < len(query) {
				end += 2
			}
			b.WriteString(query[index:end])
			index = end
			continue
		}
		if !inSingleQuote && ch == '$' {
			if tag, ok := readPostgresDollarQuoteTag(query[index:]); ok {
				end := index + len(tag)
				closeAt := strings.Index(query[end:], tag)
				if closeAt >= 0 {
					end += closeAt + len(tag)
					b.WriteString(query[index:end])
					index = end
					continue
				}
			}
		}
		if ch == '\'' {
			b.WriteByte(ch)
			if inSingleQuote && index+1 < len(query) && query[index+1] == '\'' {
				b.WriteByte(query[index+1])
				index += 2
				continue
			}
			inSingleQuote = !inSingleQuote
			index++
			continue
		}
		if inSingleQuote || ch != '$' || index+1 >= len(query) || query[index+1] < '0' || query[index+1] > '9' {
			b.WriteByte(ch)
			index++
			continue
		}

		end := index + 2
		for end < len(query) && query[end] >= '0' && query[end] <= '9' {
			end++
		}
		n, err := strconv.Atoi(query[index+1 : end])
		if err != nil || n <= 0 || n > len(args) {
			return "", nil, fmt.Errorf("invalid sql placeholder index %q", query[index:end])
		}
		arg := args[n-1]
		if bytes, ok := arg.([]byte); ok {
			arg = string(bytes)
		}
		b.WriteByte('?')
		normalizedArgs = append(normalizedArgs, arg)
		replaced = true
		index = end
	}
	if !replaced {
		return query, args, nil
	}
	return b.String(), normalizedArgs, nil
}

func readPostgresDollarQuoteTag(input string) (string, bool) {
	if input == "" || input[0] != '$' {
		return "", false
	}
	for index := 1; index < len(input); index++ {
		ch := input[index]
		if ch == '$' {
			return input[:index+1], true
		}
		isAlpha := (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z')
		isDigit := ch >= '0' && ch <= '9'
		if ch != '_' && !isAlpha && !isDigit {
			return "", false
		}
	}
	return "", false
}

func (s *PostgresStore) exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	expanded := s.expandSQL(query)
	normalizedQuery, normalizedArgs, err := normalizeSQLArgs(expanded, args)
	if err != nil {
		return nil, err
	}
	return s.db.ExecContext(ctx, normalizedQuery, normalizedArgs...)
}

func (s *PostgresStore) query(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	expanded := s.expandSQL(query)
	normalizedQuery, normalizedArgs, err := normalizeSQLArgs(expanded, args)
	if err != nil {
		return nil, err
	}
	return s.db.QueryContext(ctx, normalizedQuery, normalizedArgs...)
}

func (s *PostgresStore) queryRow(ctx context.Context, query string, args ...any) rowScanner {
	expanded := s.expandSQL(query)
	normalizedQuery, normalizedArgs, err := normalizeSQLArgs(expanded, args)
	if err != nil {
		return rowErr{err: err}
	}
	return s.db.QueryRowContext(ctx, normalizedQuery, normalizedArgs...)
}

func (s *PostgresStore) txExec(ctx context.Context, tx bun.Tx, query string, args ...any) (sql.Result, error) {
	expanded := s.expandSQL(query)
	normalizedQuery, normalizedArgs, err := normalizeSQLArgs(expanded, args)
	if err != nil {
		return nil, err
	}
	return tx.ExecContext(ctx, normalizedQuery, normalizedArgs...)
}

func (s *PostgresStore) txQuery(ctx context.Context, tx bun.Tx, query string, args ...any) (*sql.Rows, error) {
	expanded := s.expandSQL(query)
	normalizedQuery, normalizedArgs, err := normalizeSQLArgs(expanded, args)
	if err != nil {
		return nil, err
	}
	return tx.QueryContext(ctx, normalizedQuery, normalizedArgs...)
}

func (s *PostgresStore) txQueryRow(ctx context.Context, tx bun.Tx, query string, args ...any) rowScanner {
	expanded := s.expandSQL(query)
	normalizedQuery, normalizedArgs, err := normalizeSQLArgs(expanded, args)
	if err != nil {
		return rowErr{err: err}
	}
	return tx.QueryRowContext(ctx, normalizedQuery, normalizedArgs...)
}

type rowErr struct {
	err error
}

func (r rowErr) Scan(dest ...any) error {
	return r.err
}

func encodePostSnapshot(snapshot postVersionSnapshot) ([]byte, error) {
	payload := map[string]any{
		"content":         snapshot.Content,
		"cover_image":     snapshot.CoverImage,
		"published_at":    snapshot.PublishedAt,
		"enable_comments": snapshot.EnableComments,
		"tag_ids":         snapshot.TagIDs,
	}
	return json.Marshal(payload)
}

func encodeProjectSnapshot(snapshot projectVersionSnapshot) ([]byte, error) {
	payload := map[string]any{
		"content":      snapshot.Content,
		"cover_image":  snapshot.CoverImage,
		"published_at": snapshot.PublishedAt,
		"sort_order":   snapshot.SortOrder,
		"tag_ids":      snapshot.TagIDs,
		"links":        snapshot.Links,
	}
	return json.Marshal(payload)
}
