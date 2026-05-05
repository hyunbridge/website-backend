package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	internalid "github.com/hyunbridge/website/backend/internal/id"
	"github.com/hyunbridge/website/backend/internal/platform/objectstorage"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"github.com/uptrace/bun/driver/pgdriver"
)

type PostgresStore struct {
	db     *bun.DB
	schema string
}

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

	store := &PostgresStore{
		db:     db,
		schema: schema,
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
	if email == "" || strings.TrimSpace(password) == "" {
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
	tableExpr, tableArgs := s.modelTableExpr("admin_accounts")
	account := adminAccountModel{
		ID:           internalid.NewPersistentID(),
		Email:        email,
		Username:     adminUsername,
		PasswordHash: hash,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if _, err := s.db.NewInsert().
		Model(&account).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("id", "email", "username", "password_hash", "full_name", "avatar_url", "created_at", "updated_at").
		Exec(ctx); err != nil {
		return fmt.Errorf("insert admin account: %w", err)
	}
	return nil
}

func (s *PostgresStore) countAdmins(ctx context.Context) (int, error) {
	tableExpr, tableArgs := s.modelTableExpr("admin_accounts")
	count, err := s.db.NewSelect().
		Model((*adminAccountModel)(nil)).
		ModelTableExpr(tableExpr, tableArgs...).
		Count(ctx)
	if err != nil {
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
	if _, err := s.db.NewRaw("CREATE SCHEMA IF NOT EXISTS ?", bun.Ident(s.schema)).Exec(ctx); err != nil {
		return fmt.Errorf("ensure schema %q: %w", s.schema, err)
	}
	if err := s.createModelTable(ctx, "admin_accounts", (*adminAccountModel)(nil), nil); err != nil {
		return fmt.Errorf("ensure admin_accounts table: %w", err)
	}
	if err := s.createModelTable(ctx, "identity_profiles", (*identityProfileModel)(nil), nil); err != nil {
		return fmt.Errorf("ensure identity_profiles table: %w", err)
	}
	if err := s.createModelTable(ctx, "refresh_tokens", (*refreshTokenModel)(nil), func(query *bun.CreateTableQuery) *bun.CreateTableQuery {
		return query.ForeignKey("(admin_id) REFERENCES ? (id) ON DELETE CASCADE", s.tableIdent("admin_accounts"))
	}); err != nil {
		return fmt.Errorf("ensure refresh_tokens table: %w", err)
	}
	if err := s.dropColumnIfExists(ctx, "admin_accounts", "git_author_name"); err != nil {
		return fmt.Errorf("drop admin_accounts.git_author_name: %w", err)
	}
	if err := s.dropColumnIfExists(ctx, "admin_accounts", "git_author_email"); err != nil {
		return fmt.Errorf("drop admin_accounts.git_author_email: %w", err)
	}
	return nil
}

func (s *PostgresStore) ensureContentSchema(ctx context.Context) error {
	if s == nil || s.db == nil {
		return errors.New("postgres store is not initialized")
	}

	if err := s.createModelTable(ctx, "content_items", (*contentItemModel)(nil), nil); err != nil {
		return fmt.Errorf("ensure content_items: %w", err)
	}
	if err := s.createModelTable(ctx, "content_versions", (*contentVersionModel)(nil), func(query *bun.CreateTableQuery) *bun.CreateTableQuery {
		return query.ForeignKey("(content_item_id) REFERENCES ? (id) ON DELETE CASCADE", s.tableIdent("content_items"))
	}); err != nil {
		return fmt.Errorf("ensure content_versions: %w", err)
	}
	if err := s.createModelTable(ctx, "content_tags", (*contentTagModel)(nil), nil); err != nil {
		return fmt.Errorf("ensure content_tags: %w", err)
	}
	if err := s.createModelTable(ctx, "content_item_tags", (*contentItemTagModel)(nil), func(query *bun.CreateTableQuery) *bun.CreateTableQuery {
		return query.
			ForeignKey("(content_item_id) REFERENCES ? (id) ON DELETE CASCADE", s.tableIdent("content_items")).
			ForeignKey("(tag_id) REFERENCES ? (id) ON DELETE CASCADE", s.tableIdent("content_tags"))
	}); err != nil {
		return fmt.Errorf("ensure content_item_tags: %w", err)
	}
	if err := s.createModelTable(ctx, "content_assets", (*contentAssetModel)(nil), func(query *bun.CreateTableQuery) *bun.CreateTableQuery {
		return query.ForeignKey("(content_item_id) REFERENCES ? (id) ON DELETE CASCADE", s.tableIdent("content_items"))
	}); err != nil {
		return fmt.Errorf("ensure content_assets: %w", err)
	}
	if err := s.createModelTable(ctx, "asset_delete_jobs", (*assetDeleteJobModel)(nil), nil); err != nil {
		return fmt.Errorf("ensure asset_delete_jobs: %w", err)
	}
	if err := s.createModelTable(ctx, "post_contents", (*postContentModel)(nil), func(query *bun.CreateTableQuery) *bun.CreateTableQuery {
		return query.ForeignKey("(content_item_id) REFERENCES ? (id) ON DELETE CASCADE", s.tableIdent("content_items"))
	}); err != nil {
		return fmt.Errorf("ensure post_contents: %w", err)
	}
	if err := s.createModelTable(ctx, "project_contents", (*projectContentModel)(nil), func(query *bun.CreateTableQuery) *bun.CreateTableQuery {
		return query.ForeignKey("(content_item_id) REFERENCES ? (id) ON DELETE CASCADE", s.tableIdent("content_items"))
	}); err != nil {
		return fmt.Errorf("ensure project_contents: %w", err)
	}
	if err := s.createModelTable(ctx, "page_contents", (*pageContentModel)(nil), func(query *bun.CreateTableQuery) *bun.CreateTableQuery {
		return query.ForeignKey("(content_item_id) REFERENCES ? (id) ON DELETE CASCADE", s.tableIdent("content_items"))
	}); err != nil {
		return fmt.Errorf("ensure page_contents: %w", err)
	}

	indexes := []struct {
		name      string
		table     string
		configure func(*bun.CreateIndexQuery) *bun.CreateIndexQuery
	}{
		{
			name:  "idx_content_items_type_slug_unique",
			table: "content_items",
			configure: func(query *bun.CreateIndexQuery) *bun.CreateIndexQuery {
				return query.Unique().Column("type", "slug").Where("slug IS NOT NULL")
			},
		},
		{
			name:  "idx_content_items_type_status_published",
			table: "content_items",
			configure: func(query *bun.CreateIndexQuery) *bun.CreateIndexQuery {
				return query.Column("type", "status", "published_version_id")
			},
		},
		{
			name:  "idx_content_items_type_published_at",
			table: "content_items",
			configure: func(query *bun.CreateIndexQuery) *bun.CreateIndexQuery {
				return query.Column("type").ColumnExpr("published_at DESC").ColumnExpr("created_at DESC")
			},
		},
		{
			name:  "idx_content_versions_item_created",
			table: "content_versions",
			configure: func(query *bun.CreateIndexQuery) *bun.CreateIndexQuery {
				return query.Column("content_item_id").ColumnExpr("version_number DESC")
			},
		},
		{
			name:  "idx_content_item_tags_tag_item",
			table: "content_item_tags",
			configure: func(query *bun.CreateIndexQuery) *bun.CreateIndexQuery {
				return query.Column("tag_id", "content_item_id")
			},
		},
		{
			name:  "idx_content_assets_item",
			table: "content_assets",
			configure: func(query *bun.CreateIndexQuery) *bun.CreateIndexQuery {
				return query.Column("content_item_id").ColumnExpr("created_at DESC").Column("object_key")
			},
		},
		{
			name:  "idx_asset_delete_jobs_pending",
			table: "asset_delete_jobs",
			configure: func(query *bun.CreateIndexQuery) *bun.CreateIndexQuery {
				return query.
					ColumnExpr("next_attempt_at ASC").
					ColumnExpr("created_at ASC").
					Where("completed_at IS NULL").
					Where("abandoned_at IS NULL")
			},
		},
	}
	for _, index := range indexes {
		if err := s.createIndex(ctx, index.name, index.table, index.configure); err != nil {
			return fmt.Errorf("ensure %s: %w", index.name, err)
		}
	}

	if err := s.ensureContentItemConstraint(ctx, "content_items_type_check", "CHECK (type IN ('post', 'project', 'page')) NOT VALID"); err != nil {
		return fmt.Errorf("ensure content_items_type_check: %w", err)
	}
	if err := s.ensureContentItemConstraint(ctx, "content_items_status_check", "CHECK (status IN ('draft', 'published')) NOT VALID"); err != nil {
		return fmt.Errorf("ensure content_items_status_check: %w", err)
	}
	if err := s.ensureContentItemConstraint(ctx, "content_items_current_version_fk", "FOREIGN KEY (current_version_id) REFERENCES ? (id) ON DELETE SET NULL NOT VALID", s.tableIdent("content_versions")); err != nil {
		return fmt.Errorf("ensure content_items_current_version_fk: %w", err)
	}
	if err := s.ensureContentItemConstraint(ctx, "content_items_published_version_fk", "FOREIGN KEY (published_version_id) REFERENCES ? (id) ON DELETE SET NULL NOT VALID", s.tableIdent("content_versions")); err != nil {
		return fmt.Errorf("ensure content_items_published_version_fk: %w", err)
	}

	return nil
}

func (s *PostgresStore) createModelTable(ctx context.Context, tableName string, model any, configure func(*bun.CreateTableQuery) *bun.CreateTableQuery) error {
	query := s.db.NewCreateTable().
		Model(model).
		ModelTableExpr("?", s.tableIdent(tableName)).
		IfNotExists()
	if configure != nil {
		query = configure(query)
	}
	_, err := query.Exec(ctx)
	return err
}

func (s *PostgresStore) createIndex(ctx context.Context, indexName string, tableName string, configure func(*bun.CreateIndexQuery) *bun.CreateIndexQuery) error {
	query := s.db.NewCreateIndex().
		Index(indexName).
		TableExpr("?", s.tableIdent(tableName)).
		IfNotExists()
	if configure != nil {
		query = configure(query)
	}
	_, err := query.Exec(ctx)
	return err
}

func (s *PostgresStore) dropColumnIfExists(ctx context.Context, tableName string, columnName string) error {
	_, err := s.db.NewDropColumn().
		TableExpr("?", s.tableIdent(tableName)).
		ColumnExpr("IF EXISTS ?", bun.Ident(columnName)).
		Exec(ctx)
	return err
}

func (s *PostgresStore) ensureContentItemConstraint(ctx context.Context, constraintName string, constraintClause string, args ...any) error {
	exists, err := s.constraintExists(ctx, "content_items", constraintName)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}

	rawArgs := make([]any, 0, len(args)+2)
	rawArgs = append(rawArgs, s.tableIdent("content_items"), bun.Ident(constraintName))
	rawArgs = append(rawArgs, args...)
	_, err = s.db.NewRaw("ALTER TABLE ? ADD CONSTRAINT ? "+constraintClause, rawArgs...).Exec(ctx)
	if isDuplicateObjectError(err) {
		return nil
	}
	return err
}

func (s *PostgresStore) constraintExists(ctx context.Context, tableName string, constraintName string) (bool, error) {
	var exists bool
	err := s.db.NewSelect().
		TableExpr("pg_constraint AS c").
		ColumnExpr("COUNT(*) > 0").
		Join("JOIN pg_class AS t ON t.oid = c.conrelid").
		Join("JOIN pg_namespace AS n ON n.oid = t.relnamespace").
		Where("n.nspname = ?", s.schema).
		Where("t.relname = ?", tableName).
		Where("c.conname = ?", constraintName).
		Scan(ctx, &exists)
	return exists, err
}

func isDuplicateObjectError(err error) bool {
	var pgErr pgdriver.Error
	return errors.As(err, &pgErr) && pgErr.Field('C') == "42710"
}

func (s *PostgresStore) AuthenticateAdmin(ctx context.Context, email, password string) (AdminProfile, bool) {
	ctx, cancel := operationContext(ctx, 5*time.Second)
	defer cancel()
	account, err := s.getAdminByEmail(ctx, email)
	if err != nil {
		_ = verifyPasswordArgon2id(fallbackAdminPasswordHash, password)
		return AdminProfile{}, false
	}
	if account.PasswordHash == "" {
		_ = verifyPasswordArgon2id(fallbackAdminPasswordHash, password)
		return AdminProfile{}, false
	}
	if !verifyPasswordArgon2id(account.PasswordHash, password) {
		return AdminProfile{}, false
	}
	return account.toAdminProfile(), true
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
	tableExpr, tableArgs := s.modelTableExpr("admin_accounts")
	row := adminAccountModel{
		FullName:  CloneOptionalString(fullName),
		AvatarURL: CloneOptionalString(avatarURL),
		UpdatedAt: now,
	}
	if _, err := s.db.NewUpdate().
		Model(&row).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("full_name", "avatar_url", "updated_at").
		Where("id = ?", account.ID).
		Exec(ctx); err != nil {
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
	if !verifyPasswordArgon2id(account.PasswordHash, currentPassword) {
		return ErrInvalidPassword()
	}
	hash, err := hashPasswordArgon2id(nextPassword)
	if err != nil {
		return err
	}
	tableExpr, tableArgs := s.modelTableExpr("admin_accounts")
	row := adminAccountModel{
		PasswordHash: hash,
		UpdatedAt:    time.Now().UTC(),
	}
	_, err = s.db.NewUpdate().
		Model(&row).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("password_hash", "updated_at").
		Where("id = ?", account.ID).
		Exec(ctx)
	return err
}

func (s *PostgresStore) CreateRefreshToken(ctx context.Context, adminID, tokenHash string, expiresAt time.Time) error {
	ctx, cancel := operationContext(ctx, 5*time.Second)
	defer cancel()
	tableExpr, tableArgs := s.modelTableExpr("refresh_tokens")
	record := refreshTokenModel{
		ID:        internalid.NewPersistentID(),
		AdminID:   adminID,
		TokenHash: tokenHash,
		ExpiresAt: expiresAt,
		CreatedAt: time.Now().UTC(),
	}
	_, err := s.db.NewInsert().Model(&record).ModelTableExpr(tableExpr, tableArgs...).Exec(ctx)
	return err
}

func (s *PostgresStore) FindRefreshTokenByHash(ctx context.Context, tokenHash string) (*RefreshTokenRecord, error) {
	ctx, cancel := operationContext(ctx, 5*time.Second)
	defer cancel()
	tableExpr, tableArgs := s.modelTableExpr("refresh_tokens")
	var model refreshTokenModel
	err := s.db.NewSelect().Model(&model).ModelTableExpr(tableExpr, tableArgs...).Where("token_hash = ?", tokenHash).Scan(ctx)
	if err != nil {
		return nil, err
	}
	return &RefreshTokenRecord{
		ID:        model.ID,
		AdminID:   model.AdminID,
		TokenHash: model.TokenHash,
		ExpiresAt: model.ExpiresAt,
		Revoked:   model.Revoked,
	}, nil
}

func (s *PostgresStore) RevokeRefreshToken(ctx context.Context, adminID, tokenHash string) error {
	ctx, cancel := operationContext(ctx, 5*time.Second)
	defer cancel()
	tableExpr, tableArgs := s.modelTableExpr("refresh_tokens")
	_, err := s.db.NewUpdate().Model((*refreshTokenModel)(nil)).ModelTableExpr(tableExpr, tableArgs...).Set("revoked = ?", true).Where("admin_id = ? AND token_hash = ?", adminID, tokenHash).Exec(ctx)
	return err
}

func (s *PostgresStore) RevokeAllRefreshTokens(ctx context.Context, adminID string) error {
	ctx, cancel := operationContext(ctx, 5*time.Second)
	defer cancel()
	tableExpr, tableArgs := s.modelTableExpr("refresh_tokens")
	_, err := s.db.NewUpdate().Model((*refreshTokenModel)(nil)).ModelTableExpr(tableExpr, tableArgs...).Set("revoked = ?", true).Where("admin_id = ?", adminID).Exec(ctx)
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

	tableExpr, tableArgs := s.modelTableExpr("identity_profiles")
	profile := identityProfileModel{
		ID:        trimmedUserID,
		Email:     trimmedEmail,
		Username:  username,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if _, err := s.db.NewInsert().
		Model(&profile).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("id", "email", "username", "full_name", "avatar_url", "created_at", "updated_at").
		On("CONFLICT (id) DO UPDATE").
		Set("email = EXCLUDED.email").
		Set("username = EXCLUDED.username").
		Set("updated_at = EXCLUDED.updated_at").
		Exec(ctx); err != nil {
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

	tableExpr, tableArgs := s.modelTableExpr("identity_profiles")
	profile := identityProfileModel{
		ID:        trimmedUserID,
		Email:     trimmedEmail,
		Username:  username,
		FullName:  CloneOptionalString(fullName),
		AvatarURL: CloneOptionalString(avatarURL),
		CreatedAt: now,
		UpdatedAt: now,
	}
	if _, err := s.db.NewInsert().
		Model(&profile).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("id", "email", "username", "full_name", "avatar_url", "created_at", "updated_at").
		On("CONFLICT (id) DO UPDATE").
		Set("email = EXCLUDED.email").
		Set("username = EXCLUDED.username").
		Set("full_name = EXCLUDED.full_name").
		Set("avatar_url = EXCLUDED.avatar_url").
		Set("updated_at = EXCLUDED.updated_at").
		Exec(ctx); err != nil {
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
	tableExpr, tableArgs := s.modelTableExpr("content_assets")
	return s.db.NewSelect().
		Model((*contentAssetModel)(nil)).
		ModelTableExpr(tableExpr, tableArgs...).
		Where("object_key = ?", trimmedObjectKey).
		Exists(ctx)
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

	itemTableExpr, itemTableArgs := s.modelTableExpr("content_items")
	exists, err := s.db.NewSelect().
		Model((*contentItemModel)(nil)).
		ModelTableExpr(itemTableExpr, itemTableArgs...).
		Where("id = ?", trimmedID).
		Where("type = ?", strings.TrimSpace(contentType)).
		Exists(ctx)
	if err != nil {
		return err
	}
	if !exists {
		return ErrNotFound()
	}
	assetTableExpr, assetTableArgs := s.modelTableExpr("content_assets")
	asset := contentAssetModel{
		ContentItemID: trimmedID,
		ObjectKey:     trimmedObjectKey,
		CreatedAt:     time.Now().UTC(),
	}
	if _, err := s.db.NewInsert().
		Model(&asset).
		ModelTableExpr(assetTableExpr, assetTableArgs...).
		Column("content_item_id", "object_key", "created_at").
		On("CONFLICT (content_item_id, object_key) DO NOTHING").
		Exec(ctx); err != nil {
		return err
	}

	return nil
}

func (s *PostgresStore) getIdentityProfileByID(ctx context.Context, userID string) (AdminProfile, error) {
	tableExpr, tableArgs := s.modelTableExpr("identity_profiles")
	var profile identityProfileModel
	if err := s.db.NewSelect().
		Model(&profile).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("id", "email", "username", "full_name", "avatar_url").
		Where("id = ?", strings.TrimSpace(userID)).
		Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return AdminProfile{}, ErrNotFound()
		}
		return AdminProfile{}, err
	}
	return adminProfileFromIdentityModel(profile), nil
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
	tableExpr, tableArgs := s.modelTableExpr("content_assets")
	rows := make([]contentAssetModel, 0)
	if err := tx.NewSelect().
		Model(&rows).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("object_key").
		Where("content_item_id = ?", strings.TrimSpace(contentItemID)).
		OrderExpr("created_at ASC, object_key ASC").
		Scan(ctx); err != nil {
		return nil, err
	}

	keys := make([]string, 0, len(rows))
	for _, row := range rows {
		trimmed := strings.TrimSpace(row.ObjectKey)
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

	assetTableExpr, assetTableArgs := s.modelTableExpr("content_assets")
	rows := make([]contentAssetModel, 0)
	if err := tx.NewSelect().
		Model(&rows).
		ModelTableExpr(assetTableExpr, assetTableArgs...).
		Column("object_key").
		Where("object_key IN (?)", bun.In(normalizedKeys)).
		Scan(ctx); err != nil {
		return err
	}
	stillReferenced := make(map[string]struct{}, len(rows))
	for _, row := range rows {
		stillReferenced[row.ObjectKey] = struct{}{}
	}

	now := time.Now().UTC()
	for _, key := range normalizedKeys {
		if _, ok := stillReferenced[key]; ok {
			continue
		}
		jobTableExpr, jobTableArgs := s.modelTableExpr("asset_delete_jobs")
		job := assetDeleteJobModel{
			ObjectKey:     key,
			AttemptCount:  0,
			NextAttemptAt: now,
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		if _, err := tx.NewInsert().
			Model(&job).
			ModelTableExpr(jobTableExpr, jobTableArgs...).
			Column("object_key", "attempt_count", "next_attempt_at", "last_error", "created_at", "updated_at", "completed_at", "abandoned_at").
			On("CONFLICT (object_key) DO UPDATE").
			Set("attempt_count = 0").
			Set("next_attempt_at = EXCLUDED.next_attempt_at").
			Set("last_error = NULL").
			Set("updated_at = EXCLUDED.updated_at").
			Set("completed_at = NULL").
			Set("abandoned_at = NULL").
			Exec(ctx); err != nil {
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

	tx, err := s.beginTx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	tableExpr, tableArgs := s.modelTableExpr("asset_delete_jobs")
	rows := make([]assetDeleteJobModel, 0, limit)
	if err := tx.NewSelect().
		Model(&rows).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("object_key", "attempt_count").
		Where("completed_at IS NULL").
		Where("abandoned_at IS NULL").
		Where("next_attempt_at <= ?", now).
		OrderExpr("next_attempt_at ASC, created_at ASC").
		Limit(limit).
		For("UPDATE SKIP LOCKED").
		Scan(ctx); err != nil {
		return nil, err
	}

	keys := make([]string, 0, len(rows))
	jobs := make([]assetDeleteJobRow, 0, limit)
	for _, row := range rows {
		objectKey := strings.TrimSpace(row.ObjectKey)
		if objectKey == "" {
			continue
		}
		keys = append(keys, objectKey)
		jobs = append(jobs, assetDeleteJobRow{
			ObjectKey:    objectKey,
			AttemptCount: row.AttemptCount,
		})
	}
	if len(keys) > 0 {
		if _, err := tx.NewUpdate().
			Model((*assetDeleteJobModel)(nil)).
			ModelTableExpr(tableExpr, tableArgs...).
			Set("next_attempt_at = ?", claimUntil).
			Set("updated_at = ?", now).
			Where("object_key IN (?)", bun.In(keys)).
			Exec(ctx); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return jobs, nil
}

func (s *PostgresStore) markAssetDeleteJobCompleted(ctx context.Context, objectKey string) error {
	now := time.Now().UTC()
	tableExpr, tableArgs := s.modelTableExpr("asset_delete_jobs")
	job := assetDeleteJobModel{
		CompletedAt: &now,
		UpdatedAt:   now,
		LastError:   nil,
	}
	_, err := s.db.NewUpdate().
		Model(&job).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("completed_at", "updated_at", "last_error").
		Where("object_key = ?", strings.TrimSpace(objectKey)).
		Exec(ctx)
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

	tableExpr, tableArgs := s.modelTableExpr("asset_delete_jobs")
	job := assetDeleteJobModel{
		AttemptCount: attemptCount,
		UpdatedAt:    now,
		LastError:    CloneOptionalString(&lastError),
	}
	if abandon {
		job.AbandonedAt = &now
		_, err := s.db.NewUpdate().
			Model(&job).
			ModelTableExpr(tableExpr, tableArgs...).
			Column("attempt_count", "updated_at", "last_error", "abandoned_at").
			Where("object_key = ?", strings.TrimSpace(objectKey)).
			Exec(ctx)
		return err
	}

	job.NextAttemptAt = now.Add(assetDeleteBackoff(attemptCount))
	_, err := s.db.NewUpdate().
		Model(&job).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("attempt_count", "next_attempt_at", "updated_at", "last_error").
		Where("object_key = ?", strings.TrimSpace(objectKey)).
		Exec(ctx)
	return err
}

func assetDeleteBackoff(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if attempt > 11 {
		return 12 * time.Hour
	}
	return time.Duration(30) * time.Second * time.Duration(1<<(attempt-1))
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
		FullName:  CloneOptionalString(a.FullName),
		AvatarURL: CloneOptionalString(a.AvatarURL),
	}
}

func adminAccountRowFromModel(model adminAccountModel) adminAccountRow {
	return adminAccountRow{
		ID:           model.ID,
		Email:        model.Email,
		Username:     model.Username,
		PasswordHash: model.PasswordHash,
		FullName:     model.FullName,
		AvatarURL:    model.AvatarURL,
	}
}

func adminProfileFromIdentityModel(model identityProfileModel) AdminProfile {
	return AdminProfile{
		ID:        model.ID,
		Email:     model.Email,
		Username:  model.Username,
		FullName:  CloneOptionalString(model.FullName),
		AvatarURL: CloneOptionalString(model.AvatarURL),
	}
}

func contentItemRowFromModel(model contentItemModel) contentItemRow {
	return contentItemRow{
		ID:                 model.ID,
		Type:               model.Type,
		OwnerID:            model.OwnerID,
		Slug:               model.Slug,
		Title:              model.Title,
		Summary:            model.Summary,
		CoverImage:         model.CoverImage,
		Status:             model.Status,
		PublishedAt:        model.PublishedAt,
		CurrentVersionID:   model.CurrentVersionID,
		PublishedVersionID: model.PublishedVersionID,
		CreatedAt:          model.CreatedAt,
		UpdatedAt:          model.UpdatedAt,
	}
}

func versionRowFromModel(model contentVersionModel) versionRow {
	return versionRow{
		ID:                model.ID,
		ContentItemID:     model.ContentItemID,
		VersionNumber:     model.VersionNumber,
		Title:             model.Title,
		Summary:           model.Summary,
		BodyJSON:          model.BodyJSON,
		ChangeDescription: model.ChangeDescription,
		CreatedAt:         model.CreatedAt,
		CreatedBy:         model.CreatedBy,
	}
}

func (s *PostgresStore) getFirstAdmin(ctx context.Context) (adminAccountRow, error) {
	tableExpr, tableArgs := s.modelTableExpr("admin_accounts")
	var account adminAccountModel
	if err := s.db.NewSelect().
		Model(&account).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("id", "email", "username", "password_hash", "full_name", "avatar_url").
		OrderExpr("created_at ASC").
		Limit(1).
		Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return adminAccountRow{}, ErrNotFound()
		}
		return adminAccountRow{}, err
	}
	return adminAccountRowFromModel(account), nil
}

func (s *PostgresStore) getAdminByID(ctx context.Context, id string) (adminAccountRow, error) {
	tableExpr, tableArgs := s.modelTableExpr("admin_accounts")
	var account adminAccountModel
	if err := s.db.NewSelect().
		Model(&account).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("id", "email", "username", "password_hash", "full_name", "avatar_url").
		Where("id = ?", strings.TrimSpace(id)).
		Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return adminAccountRow{}, ErrNotFound()
		}
		return adminAccountRow{}, err
	}
	return adminAccountRowFromModel(account), nil
}

func (s *PostgresStore) getAdminByEmail(ctx context.Context, email string) (adminAccountRow, error) {
	tableExpr, tableArgs := s.modelTableExpr("admin_accounts")
	var account adminAccountModel
	if err := s.db.NewSelect().
		Model(&account).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("id", "email", "username", "password_hash", "full_name", "avatar_url").
		Where("LOWER(email) = LOWER(?)", strings.TrimSpace(email)).
		Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return adminAccountRow{}, ErrNotFound()
		}
		return adminAccountRow{}, err
	}
	return adminAccountRowFromModel(account), nil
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

func (s *PostgresStore) tableIdent(table string) bun.Ident {
	if s == nil || strings.TrimSpace(s.schema) == "" {
		return bun.Ident(defaultPostgresSchema + "." + table)
	}
	return bun.Ident(s.schema + "." + table)
}

func (s *PostgresStore) modelTableExpr(table string) (string, []any) {
	return "? AS " + tableAlias(table), []any{s.tableIdent(table)}
}

func tableAlias(table string) string {
	switch table {
	case "admin_accounts":
		return "admin_account"
	case "identity_profiles":
		return "identity_profile"
	case "content_items":
		return "content_item"
	case "content_versions":
		return "content_version"
	case "content_tags":
		return "content_tag"
	case "content_item_tags":
		return "content_item_tag"
	case "content_assets":
		return "content_asset"
	case "asset_delete_jobs":
		return "asset_delete_job"
	case "post_contents":
		return "post_content"
	case "project_contents":
		return "project_content"
	case "page_contents":
		return "page_content"
	default:
		return table
	}
}

func (s *PostgresStore) beginTx(ctx context.Context) (bun.Tx, error) {
	if s == nil || s.db == nil {
		return bun.Tx{}, errors.New("postgres store is not initialized")
	}
	return s.db.BeginTx(ctx, nil)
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
