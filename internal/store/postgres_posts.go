package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	internalid "github.com/hyunbridge/website/backend/internal/id"
	"github.com/uptrace/bun"
)

func (s *PostgresStore) ListPostDTOs(ctx context.Context, includeDraft bool) ([]PostDTO, error) {
	return s.ListPostDTOsFiltered(ctx, includeDraft, 0, 0, "")
}

func (s *PostgresStore) CountPosts(ctx context.Context, includeDraft bool) (int, error) {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()

	tableExpr, tableArgs := s.modelTableExpr("content_items")
	query := s.db.NewSelect().
		Model((*contentItemModel)(nil)).
		ModelTableExpr(tableExpr, tableArgs...).
		Where("type = ?", ContentTypePost)
	if !includeDraft {
		query = query.Where("status = ?", StatusPublished).Where("published_version_id IS NOT NULL")
	}

	count, err := query.Count(ctx)
	if err != nil {
		return 0, fmt.Errorf("count posts: %w", err)
	}
	return count, nil
}

func (s *PostgresStore) ListPostDTOsFiltered(ctx context.Context, includeDraft bool, page int, pageSize int, tagID string) ([]PostDTO, error) {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()

	tableExpr, tableArgs := s.modelTableExpr("content_items")
	rows := make([]contentItemModel, 0)
	query := s.db.NewSelect().
		Model(&rows).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("id", "type", "owner_id", "slug", "title", "summary", "cover_image", "status", "published_at", "current_version_id", "published_version_id", "created_at", "updated_at").
		Where("type = ?", ContentTypePost)
	if !includeDraft {
		query = query.Where("status = ?", StatusPublished).Where("published_version_id IS NOT NULL")
	}
	if strings.TrimSpace(tagID) != "" {
		trimmedTagID := strings.TrimSpace(tagID)
		if includeDraft {
			tagExists := s.db.NewSelect().
				TableExpr("? AS item_tags", s.tableIdent("content_item_tags")).
				ColumnExpr("1").
				Where("item_tags.content_item_id = content_item.id").
				Where("item_tags.tag_id = ?", trimmedTagID)
			query = query.Where("EXISTS (?)", tagExists)
		} else {
			publishedTagExists := s.db.NewSelect().
				TableExpr("? AS published_version", s.tableIdent("content_versions")).
				ColumnExpr("1").
				Where("published_version.id = content_item.published_version_id").
				Where("jsonb_exists(COALESCE(published_version.body_json->'tag_ids', '[]'::jsonb), ?)", trimmedTagID)
			query = query.Where("EXISTS (?)", publishedTagExists)
		}
	}
	query = query.OrderExpr("published_at DESC NULLS LAST, created_at DESC")
	if pageSize > 0 {
		if page <= 0 {
			page = 1
		}
		query = query.Limit(pageSize).Offset((page - 1) * pageSize)
	}

	if err := query.Scan(ctx); err != nil {
		return nil, err
	}

	items := make([]contentItemRow, 0, len(rows))
	for _, row := range rows {
		items = append(items, contentItemRowFromModel(row))
	}

	dtos, err := s.hydratePosts(ctx, items, includeDraft)
	if err != nil {
		return nil, err
	}
	return dtos, nil
}

func (s *PostgresStore) GetPostDTOByID(ctx context.Context, id string) (PostDTO, error) {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	item, err := s.getPostItemByID(ctx, strings.TrimSpace(id))
	if err != nil {
		return PostDTO{}, err
	}
	dtos, err := s.hydratePosts(ctx, []contentItemRow{item}, true)
	if err != nil || len(dtos) == 0 {
		if err != nil {
			return PostDTO{}, err
		}
		return PostDTO{}, ErrNotFound()
	}
	return dtos[0], nil
}

func (s *PostgresStore) GetPostDTOBySlug(ctx context.Context, slug string, includeDraft bool) (PostDTO, error) {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	tableExpr, tableArgs := s.modelTableExpr("content_items")
	var row contentItemModel
	query := s.db.NewSelect().
		Model(&row).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("id", "type", "owner_id", "slug", "title", "summary", "cover_image", "status", "published_at", "current_version_id", "published_version_id", "created_at", "updated_at").
		Where("type = ?", ContentTypePost).
		Where("slug = ?", strings.TrimSpace(slug))
	if !includeDraft {
		query = query.Where("status = ?", StatusPublished).Where("published_version_id IS NOT NULL")
	}
	if err := query.Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return PostDTO{}, ErrNotFound()
		}
		return PostDTO{}, err
	}
	item := contentItemRowFromModel(row)
	dtos, err := s.hydratePosts(ctx, []contentItemRow{item}, includeDraft)
	if err != nil || len(dtos) == 0 {
		if err != nil {
			return PostDTO{}, err
		}
		return PostDTO{}, ErrNotFound()
	}
	return dtos[0], nil
}

func (s *PostgresStore) CreatePost(ctx context.Context, authorID, title, slug, summary string) (persistedPost, error) {
	ctx, cancel := operationContext(ctx, 15*time.Second)
	defer cancel()
	title, err := validateTitle(title)
	if err != nil {
		return persistedPost{}, err
	}
	slug, err = validateSlug(slug)
	if err != nil {
		return persistedPost{}, err
	}
	summary, err = validateSummary(summary)
	if err != nil {
		return persistedPost{}, err
	}
	now := time.Now().UTC()
	itemID := internalid.NewPersistentID()
	versionID := internalid.NewPersistentID()
	tx, err := s.beginTx(ctx)
	if err != nil {
		return persistedPost{}, err
	}
	defer func() { _ = tx.Rollback() }()

	if err := s.insertContentItemTx(ctx, tx, contentItemModel{
		ID:        itemID,
		Type:      ContentTypePost,
		OwnerID:   CloneOptionalString(strPtr(authorID)),
		Slug:      strPtr(slug),
		Title:     title,
		Summary:   strPtr(summary),
		Status:    StatusDraft,
		Source:    ContentSourcePostgres,
		CreatedAt: now,
		UpdatedAt: now,
	}); err != nil {
		return persistedPost{}, err
	}

	if err := s.upsertPostContentTx(ctx, tx, itemID, true); err != nil {
		return persistedPost{}, err
	}

	initialBody, _ := encodePostSnapshot(postVersionSnapshot{
		Content:        "",
		EnableComments: true,
		TagIDs:         []string{},
	})
	if err := s.insertContentVersionTx(ctx, tx, contentVersionModel{
		ID:                versionID,
		ContentItemID:     itemID,
		VersionNumber:     1,
		SnapshotStatus:    SnapshotStatusDraft,
		BodyFormat:        BodyFormatJSON,
		Title:             title,
		Summary:           strPtr(summary),
		BodyJSON:          initialBody,
		CreatedBy:         CloneOptionalString(strPtr(authorID)),
		ChangeDescription: strPtr("Initial draft"),
		CreatedAt:         now,
	}); err != nil {
		return persistedPost{}, err
	}

	if err := s.updateContentItemTx(ctx, tx, contentItemModel{
		ID:               itemID,
		CurrentVersionID: strPtr(versionID),
		Status:           StatusDraft,
		UpdatedAt:        now,
	}, "current_version_id", "published_version_id", "status", "published_at", "updated_at"); err != nil {
		return persistedPost{}, err
	}
	if err := tx.Commit(); err != nil {
		return persistedPost{}, err
	}
	return persistedPost{
		ID:               itemID,
		CreatedAt:        now.Format(time.RFC3339),
		UpdatedAt:        now.Format(time.RFC3339),
		Title:            title,
		Slug:             slug,
		Content:          "",
		AuthorID:         "",
		Summary:          summary,
		EnableComments:   true,
		CurrentVersionID: &versionID,
		DraftDirty:       false,
	}, nil
}

func (s *PostgresStore) PatchPost(ctx context.Context, id string, patch PostPatch) (PostDTO, error) {
	ctx, cancel := operationContext(ctx, 15*time.Second)
	defer cancel()
	tx, err := s.beginTx(ctx)
	if err != nil {
		return PostDTO{}, err
	}
	defer func() { _ = tx.Rollback() }()

	item, err := s.getPostItemByIDTx(ctx, tx, id)
	if err != nil {
		return PostDTO{}, err
	}
	if item.CurrentVersionID == nil || strings.TrimSpace(*item.CurrentVersionID) == "" {
		return PostDTO{}, ErrNotFound()
	}
	version, err := s.getVersionByIDTx(ctx, tx, *item.CurrentVersionID)
	if err != nil {
		return PostDTO{}, err
	}
	snapshot := decodePostSnapshot(version.BodyJSON)

	nextTitle := item.Title
	if patch.Title != nil {
		nextTitle, err = validateTitle(*patch.Title)
		if err != nil {
			return PostDTO{}, err
		}
	}
	nextSlug := deref(item.Slug, "")
	if patch.Slug != nil {
		nextSlug, err = validateSlug(*patch.Slug)
		if err != nil {
			return PostDTO{}, err
		}
	}
	nextSummary := deref(item.Summary, "")
	if patch.Summary != nil {
		nextSummary, err = validateSummary(*patch.Summary)
		if err != nil {
			return PostDTO{}, err
		}
	}
	nextCover := CloneOptionalString(item.CoverImage)
	if patch.CoverImage != nil {
		nextCover = CloneOptionalString(patch.CoverImage)
	}
	nextPublishedAt := toRFC3339Ptr(item.PublishedAt)
	if patch.PublishedAt != nil {
		nextPublishedAt = CloneOptionalString(patch.PublishedAt)
	}
	nextPublishedAtTime := item.PublishedAt
	if patch.PublishedAt != nil {
		nextPublishedAtTime = fromRFC3339Ptr(nextPublishedAt)
	}

	if patch.Content != nil {
		snapshot.Content = *patch.Content
	}
	snapshot.CoverImage = nextCover
	snapshot.PublishedAt = nextPublishedAt
	if patch.EnableComments != nil {
		snapshot.EnableComments = *patch.EnableComments
	}
	if patch.TagIDs != nil {
		snapshot.TagIDs = uniqueStrings(*patch.TagIDs)
	}
	if snapshot.TagIDs == nil {
		currentTagIDs, tagErr := s.listTagIDsForContentTx(ctx, tx, item.ID)
		if tagErr != nil {
			return PostDTO{}, tagErr
		}
		snapshot.TagIDs = currentTagIDs
	}
	versionMutationRequested :=
		patch.Title != nil ||
			patch.Summary != nil ||
			patch.Content != nil ||
			patch.CoverImage != nil ||
			patch.PublishedAt != nil ||
			patch.EnableComments != nil ||
			patch.TagIDs != nil

	targetVersionID := strings.TrimSpace(version.ID)
	if versionMutationRequested {
		bodyJSON, encodeErr := encodePostSnapshot(snapshot)
		if encodeErr != nil {
			return PostDTO{}, encodeErr
		}

		currentVersionID := strings.TrimSpace(deref(item.CurrentVersionID, ""))
		publishedVersionID := strings.TrimSpace(deref(item.PublishedVersionID, ""))
		currentIsPublished := currentVersionID != "" && currentVersionID == publishedVersionID
		now := time.Now().UTC()

		if currentIsPublished {
			nextVersionNumber, err := s.nextVersionNumberTx(ctx, tx, item.ID)
			if err != nil {
				return PostDTO{}, err
			}
			targetVersionID = internalid.NewPersistentID()
			if err := s.insertContentVersionTx(ctx, tx, contentVersionModel{
				ID:             targetVersionID,
				ContentItemID:  item.ID,
				VersionNumber:  nextVersionNumber,
				SnapshotStatus: SnapshotStatusDraft,
				BodyFormat:     BodyFormatJSON,
				Title:          nextTitle,
				Summary:        strPtr(nextSummary),
				BodyJSON:       bodyJSON,
				CreatedAt:      now,
			}); err != nil {
				return PostDTO{}, err
			}
		} else {
			if err := s.updateContentVersionTx(ctx, tx, contentVersionModel{
				ID:       version.ID,
				Title:    nextTitle,
				Summary:  strPtr(nextSummary),
				BodyJSON: bodyJSON,
			}, "title", "summary", "body_json"); err != nil {
				return PostDTO{}, err
			}
		}
	}

	now := time.Now().UTC()
	if err := s.updateContentItemTx(ctx, tx, contentItemModel{
		ID:               item.ID,
		Title:            nextTitle,
		Slug:             strPtr(nextSlug),
		Summary:          strPtr(nextSummary),
		CoverImage:       nextCover,
		CurrentVersionID: strPtr(targetVersionID),
		Status:           statusFromPublishedVersion(item.PublishedVersionID),
		PublishedAt:      nextPublishedAtTime,
		UpdatedAt:        now,
	}, "title", "slug", "summary", "cover_image", "current_version_id", "status", "published_at", "updated_at"); err != nil {
		return PostDTO{}, err
	}
	if patch.EnableComments != nil {
		if err := s.upsertPostContentTx(ctx, tx, item.ID, snapshot.EnableComments); err != nil {
			return PostDTO{}, err
		}
	}
	if patch.TagIDs != nil {
		if err := s.replaceContentTags(ctx, tx, item.ID, snapshot.TagIDs); err != nil {
			return PostDTO{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return PostDTO{}, err
	}
	return s.GetPostDTOByID(ctx, id)
}

func (s *PostgresStore) DeletePostWithAssets(ctx context.Context, id string) ([]string, error) {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	tx, err := s.beginTx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	assetKeys, err := s.listAssetKeysByContentIDTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	rowsAffected, err := s.deleteContentItemByTypeTx(ctx, tx, id, ContentTypePost)
	if err != nil {
		return nil, err
	}
	if rowsAffected == 0 {
		return nil, ErrNotFound()
	}
	if err := s.enqueueAssetDeleteJobsTx(ctx, tx, assetKeys); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return assetKeys, nil
}

func (s *PostgresStore) GetPostVersionState(ctx context.Context, id string) (VersionStateItemDTO, VersionStateVersionDTO, *VersionStateVersionDTO, error) {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	item, err := s.getPostItemByID(ctx, id)
	if err != nil {
		return VersionStateItemDTO{}, VersionStateVersionDTO{}, nil, err
	}

	var current VersionStateVersionDTO
	if item.CurrentVersionID != nil {
		currentVersion, currentErr := s.getVersionByID(ctx, *item.CurrentVersionID)
		if currentErr == nil {
			snapshot := decodePostSnapshot(currentVersion.BodyJSON)
			current = VersionStateVersionDTO{
				ID:                currentVersion.ID,
				VersionNumber:     currentVersion.VersionNumber,
				Title:             currentVersion.Title,
				Summary:           CloneOptionalString(currentVersion.Summary),
				BodyMarkdown:      snapshot.Content,
				ChangeDescription: CloneOptionalString(currentVersion.ChangeDescription),
			}
		}
	}
	latest, latestErr := s.getLatestVersionByContentID(ctx, item.ID)
	var latestDTO *VersionStateVersionDTO
	if latestErr == nil {
		snapshot := decodePostSnapshot(latest.BodyJSON)
		latestDTO = &VersionStateVersionDTO{
			ID:                latest.ID,
			VersionNumber:     latest.VersionNumber,
			Title:             latest.Title,
			Summary:           CloneOptionalString(latest.Summary),
			BodyMarkdown:      snapshot.Content,
			ChangeDescription: CloneOptionalString(latest.ChangeDescription),
		}
	}
	if strings.TrimSpace(current.ID) == "" {
		current = VersionStateVersionDTO{
			ID:            deref(item.CurrentVersionID, ""),
			Title:         item.Title,
			Summary:       CloneOptionalString(item.Summary),
			BodyMarkdown:  "",
			VersionNumber: 0,
		}
	}

	status := StatusDraft
	if strings.TrimSpace(item.Status) == StatusPublished && item.PublishedVersionID != nil && strings.TrimSpace(*item.PublishedVersionID) != "" {
		status = StatusPublished
	}
	return VersionStateItemDTO{
			ID:                 item.ID,
			Title:              item.Title,
			Summary:            CloneOptionalString(item.Summary),
			CurrentVersionID:   CloneOptionalString(item.CurrentVersionID),
			PublishedVersionID: CloneOptionalString(item.PublishedVersionID),
			Status:             status,
		},
		current,
		latestDTO,
		nil
}

func (s *PostgresStore) UpdatePostVersion(ctx context.Context, versionID string, title string, summary string, content string, actorID string, changeDescription *string) (string, error) {
	ctx, cancel := operationContext(ctx, 15*time.Second)
	defer cancel()
	title, err := validateTitle(title)
	if err != nil {
		return "", err
	}
	summary, err = validateSummary(summary)
	if err != nil {
		return "", err
	}
	tx, err := s.beginTx(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()

	normalizedVersionID := strings.TrimSpace(versionID)
	itemID, err := s.findItemIDByCurrentVersionTx(ctx, tx, ContentTypePost, normalizedVersionID)
	if err != nil {
		return "", err
	}

	item, err := s.getPostItemByIDTx(ctx, tx, itemID)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(deref(item.PublishedVersionID, "")) == normalizedVersionID {
		return "", ErrImmutablePublishedVersion()
	}

	version, err := s.getVersionByIDTx(ctx, tx, normalizedVersionID)
	if err != nil {
		return "", err
	}
	if version.ContentItemID != item.ID {
		return "", ErrNotFound()
	}

	// actorID is reserved for audit log integration.
	_ = actorID
	snapshot := decodePostSnapshot(version.BodyJSON)
	snapshot.Content = content
	bodyJSON, err := encodePostSnapshot(snapshot)
	if err != nil {
		return "", err
	}
	if err := s.updateContentVersionTx(ctx, tx, contentVersionModel{
		ID:                normalizedVersionID,
		Title:             title,
		Summary:           strPtr(summary),
		BodyJSON:          bodyJSON,
		ChangeDescription: CloneOptionalString(changeDescription),
	}, "title", "summary", "body_json", "change_description"); err != nil {
		return "", err
	}

	now := time.Now().UTC()
	if err := s.updateContentItemTx(ctx, tx, contentItemModel{
		ID:        item.ID,
		Title:     title,
		Summary:   strPtr(summary),
		Status:    statusFromPublishedVersion(item.PublishedVersionID),
		UpdatedAt: now,
	}, "title", "summary", "status", "updated_at"); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return normalizedVersionID, nil
}

func (s *PostgresStore) CreatePostVersion(ctx context.Context, postID string, title string, summary string, content string, actorID string, changeDescription *string) (string, error) {
	ctx, cancel := operationContext(ctx, 15*time.Second)
	defer cancel()
	tx, err := s.beginTx(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := s.getPostItemByIDTx(ctx, tx, postID); err != nil {
		return "", err
	}
	newVersionID, err := s.createPostVersionTx(ctx, tx, postID, title, summary, content, actorID, changeDescription)
	if err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return newVersionID, nil
}

func (s *PostgresStore) SetPostCurrentVersion(ctx context.Context, postID, versionID, title, summary string) error {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	title, err := validateTitle(title)
	if err != nil {
		return err
	}
	summary, err = validateSummary(summary)
	if err != nil {
		return err
	}
	tx, err := s.beginTx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	item, err := s.getPostItemByIDTx(ctx, tx, postID)
	if err != nil {
		return err
	}
	version, err := s.getVersionByIDTx(ctx, tx, versionID)
	if err != nil {
		return err
	}
	if version.ContentItemID != item.ID {
		return ErrNotFound()
	}
	if err := s.applyPostVersionSnapshotTx(ctx, tx, item, version, title, summary); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *PostgresStore) PublishPostCurrentVersion(ctx context.Context, postID, userID string) error {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	tx, err := s.beginTx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	item, err := s.getPostItemByIDTx(ctx, tx, postID)
	if err != nil {
		return err
	}
	currentVersionID := strings.TrimSpace(deref(item.CurrentVersionID, ""))
	if currentVersionID == "" {
		return ErrNotFound()
	}
	version, err := s.getVersionByIDTx(ctx, tx, currentVersionID)
	if err != nil {
		return err
	}
	if version.ContentItemID != item.ID {
		return ErrNotFound()
	}

	// userID is reserved for audit log integration.
	_ = userID
	snapshot := decodePostSnapshot(version.BodyJSON)
	titleValue := strings.TrimSpace(version.Title)
	if titleValue == "" {
		titleValue = strings.TrimSpace(item.Title)
	}
	summaryValue := strings.TrimSpace(deref(version.Summary, ""))
	if summaryValue == "" {
		summaryValue = strings.TrimSpace(deref(item.Summary, ""))
	}

	now := time.Now().UTC()
	if err := s.updateContentItemTx(ctx, tx, contentItemModel{
		ID:                 item.ID,
		Title:              titleValue,
		Summary:            strPtr(summaryValue),
		CoverImage:         snapshot.CoverImage,
		PublishedVersionID: strPtr(currentVersionID),
		Status:             StatusPublished,
		PublishedAt:        &now,
		UpdatedAt:          now,
	}, "title", "summary", "cover_image", "published_version_id", "status", "published_at", "updated_at"); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *PostgresStore) UnpublishPost(ctx context.Context, postID, userID string) error {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	tx, err := s.beginTx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	item, err := s.getPostItemByIDTx(ctx, tx, postID)
	if err != nil {
		return err
	}

	// userID is reserved for audit log integration.
	_ = userID
	now := time.Now().UTC()
	if err := s.updateContentItemTx(ctx, tx, contentItemModel{
		ID:        item.ID,
		Status:    StatusDraft,
		UpdatedAt: now,
	}, "published_version_id", "status", "published_at", "updated_at"); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *PostgresStore) ListPostVersions(ctx context.Context, postID string) ([]PostVersionDTO, error) {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	item, err := s.getPostItemByID(ctx, postID)
	if err != nil {
		return nil, err
	}
	versionRows, err := s.listVersionRowsByContentID(ctx, item.ID)
	if err != nil {
		return nil, err
	}

	versions := make([]PostVersionDTO, 0)
	tagIDs := make([]string, 0)
	versionSnapshots := map[string]postVersionSnapshot{}
	for _, version := range versionRows {
		snapshot := decodePostSnapshot(version.BodyJSON)
		versionSnapshots[version.ID] = snapshot
		tagIDs = append(tagIDs, snapshot.TagIDs...)
		versions = append(versions, PostVersionDTO{
			ID:                version.ID,
			VersionNumber:     version.VersionNumber,
			PostID:            item.ID,
			Title:             version.Title,
			Slug:              deref(item.Slug, ""),
			Content:           snapshot.Content,
			Summary:           deref(version.Summary, ""),
			PublishedAt:       CloneOptionalString(snapshot.PublishedAt),
			CoverImage:        CloneOptionalString(snapshot.CoverImage),
			EnableComments:    snapshot.EnableComments,
			Tags:              []TagDTO{},
			ChangeDescription: CloneOptionalString(version.ChangeDescription),
			CreatedAt:         version.CreatedAt.UTC().Format(time.RFC3339),
			CreatedBy:         deref(version.CreatedBy, ""),
		})
	}
	tagsByID, err := s.getTagsByIDs(ctx, uniqueStrings(tagIDs))
	if err != nil {
		return nil, err
	}
	for index := range versions {
		snapshot := versionSnapshots[versions[index].ID]
		tags := make([]TagDTO, 0, len(snapshot.TagIDs))
		for _, tagID := range snapshot.TagIDs {
			if tag, ok := tagsByID[tagID]; ok {
				tags = append(tags, tag)
			}
		}
		versions[index].Tags = tags
	}
	return versions, nil
}

func (s *PostgresStore) GetPostVersionByID(ctx context.Context, versionID string) (PostVersionDTO, error) {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	version, err := s.getVersionByID(ctx, versionID)
	if err != nil {
		return PostVersionDTO{}, err
	}
	item, err := s.getPostItemByID(ctx, version.ContentItemID)
	if err != nil {
		return PostVersionDTO{}, err
	}
	snapshot := decodePostSnapshot(version.BodyJSON)
	tagsByID, err := s.getTagsByIDs(ctx, uniqueStrings(snapshot.TagIDs))
	if err != nil {
		return PostVersionDTO{}, err
	}
	tags := make([]TagDTO, 0, len(snapshot.TagIDs))
	for _, tagID := range snapshot.TagIDs {
		if tag, ok := tagsByID[tagID]; ok {
			tags = append(tags, tag)
		}
	}
	return PostVersionDTO{
		ID:                version.ID,
		VersionNumber:     version.VersionNumber,
		PostID:            item.ID,
		Title:             version.Title,
		Slug:              deref(item.Slug, ""),
		Content:           snapshot.Content,
		Summary:           deref(version.Summary, ""),
		PublishedAt:       CloneOptionalString(snapshot.PublishedAt),
		CoverImage:        CloneOptionalString(snapshot.CoverImage),
		EnableComments:    snapshot.EnableComments,
		Tags:              tags,
		ChangeDescription: CloneOptionalString(version.ChangeDescription),
		CreatedAt:         version.CreatedAt.UTC().Format(time.RFC3339),
		CreatedBy:         deref(version.CreatedBy, ""),
	}, nil
}

func (s *PostgresStore) GetPublishedPostVersionByID(ctx context.Context, versionID string) (PostVersionDTO, error) {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	exists, err := s.publishedItemExistsByVersion(ctx, "post", versionID)
	if err != nil {
		return PostVersionDTO{}, err
	}
	if !exists {
		return PostVersionDTO{}, ErrNotFound()
	}
	return s.GetPostVersionByID(ctx, versionID)
}

func (s *PostgresStore) RestorePostVersion(ctx context.Context, postID string, versionNumber int, userID string) error {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	tx, err := s.beginTx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	item, err := s.getPostItemByIDTx(ctx, tx, postID)
	if err != nil {
		return err
	}
	version, err := s.getVersionByNumberTx(ctx, tx, item.ID, versionNumber)
	if err != nil {
		return err
	}
	if err := s.applyPostVersionSnapshotTx(ctx, tx, item, version, version.Title, deref(version.Summary, "")); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *PostgresStore) getPostItemByID(ctx context.Context, id string) (contentItemRow, error) {
	tableExpr, tableArgs := s.modelTableExpr("content_items")
	var item contentItemModel
	if err := s.db.NewSelect().
		Model(&item).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("id", "type", "owner_id", "slug", "title", "summary", "cover_image", "status", "published_at", "current_version_id", "published_version_id", "created_at", "updated_at").
		Where("id = ?", strings.TrimSpace(id)).
		Where("type = ?", ContentTypePost).
		Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return contentItemRow{}, ErrNotFound()
		}
		return contentItemRow{}, err
	}
	return contentItemRowFromModel(item), nil
}

func (s *PostgresStore) getPostItemByIDTx(ctx context.Context, tx bun.Tx, id string) (contentItemRow, error) {
	tableExpr, tableArgs := s.modelTableExpr("content_items")
	var item contentItemModel
	if err := tx.NewSelect().
		Model(&item).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("id", "type", "owner_id", "slug", "title", "summary", "cover_image", "status", "published_at", "current_version_id", "published_version_id", "created_at", "updated_at").
		Where("id = ?", strings.TrimSpace(id)).
		Where("type = ?", ContentTypePost).
		For("UPDATE").
		Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return contentItemRow{}, ErrNotFound()
		}
		return contentItemRow{}, err
	}
	return contentItemRowFromModel(item), nil
}

func (s *PostgresStore) hydratePosts(ctx context.Context, items []contentItemRow, includeDraft bool) ([]PostDTO, error) {
	if len(items) == 0 {
		return []PostDTO{}, nil
	}
	contentIDs := make([]string, 0, len(items))
	for _, item := range items {
		contentIDs = append(contentIDs, item.ID)
	}
	tagMap, err := s.getTagsByContentID(ctx, contentIDs)
	if err != nil {
		return nil, err
	}
	postSettings := make(map[string]bool, len(items))
	tableExpr, tableArgs := s.modelTableExpr("post_contents")
	setRows := make([]postContentModel, 0, len(contentIDs))
	if err := s.db.NewSelect().
		Model(&setRows).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("content_item_id", "enable_comments").
		Where("content_item_id IN (?)", bun.In(contentIDs)).
		Scan(ctx); err != nil {
		return nil, err
	}
	for _, row := range setRows {
		postSettings[row.ContentItemID] = row.EnableComments
	}

	author := s.authorDTO(ctx)
	versionIDs := make([]string, 0, len(items))
	for _, item := range items {
		versionID := deref(item.CurrentVersionID, "")
		if !includeDraft {
			versionID = deref(item.PublishedVersionID, "")
		}
		if strings.TrimSpace(versionID) != "" {
			versionIDs = append(versionIDs, versionID)
		}
	}
	versionsByID, err := s.getVersionsByIDs(ctx, versionIDs)
	if err != nil {
		return nil, err
	}
	snapshotsByVersionID := make(map[string]postVersionSnapshot, len(versionsByID))
	snapshotTagIDs := make([]string, 0)
	for versionID, version := range versionsByID {
		snapshot := decodePostSnapshot(version.BodyJSON)
		snapshotsByVersionID[versionID] = snapshot
		snapshotTagIDs = append(snapshotTagIDs, snapshot.TagIDs...)
	}
	tagsByID, err := s.getTagsByIDs(ctx, uniqueStrings(snapshotTagIDs))
	if err != nil {
		return nil, err
	}

	result := make([]PostDTO, 0, len(items))
	for _, item := range items {
		versionID := deref(item.CurrentVersionID, "")
		if !includeDraft {
			versionID = deref(item.PublishedVersionID, "")
		}
		if strings.TrimSpace(versionID) == "" {
			continue
		}
		version, ok := versionsByID[strings.TrimSpace(versionID)]
		if !ok {
			return nil, ErrNotFound()
		}
		snapshot := snapshotsByVersionID[strings.TrimSpace(versionID)]
		tags := []TagDTO{}
		if includeDraft {
			tags = tagMap[item.ID]
		}
		if len(snapshot.TagIDs) > 0 {
			ordered := make([]TagDTO, 0, len(snapshot.TagIDs))
			for _, tagID := range snapshot.TagIDs {
				if tag, ok := tagsByID[tagID]; ok {
					ordered = append(ordered, tag)
				}
			}
			tags = ordered
		}

		enableComments := snapshot.EnableComments
		if includeDraft {
			if postSettingValue, ok := postSettings[item.ID]; ok {
				enableComments = postSettingValue
			}
		}

		title := strings.TrimSpace(version.Title)
		if title == "" && includeDraft {
			title = item.Title
		}
		summary := strings.TrimSpace(deref(version.Summary, ""))
		if summary == "" && includeDraft {
			summary = strings.TrimSpace(deref(item.Summary, ""))
		}
		content := snapshot.Content
		if strings.TrimSpace(content) == "" {
			content = decodeBodyToString(version.BodyJSON)
		}
		coverImage := CloneOptionalString(item.CoverImage)
		if !includeDraft {
			coverImage = CloneOptionalString(snapshot.CoverImage)
			currentVersionID := strings.TrimSpace(deref(item.CurrentVersionID, ""))
			publishedVersionID := strings.TrimSpace(deref(item.PublishedVersionID, ""))
			if coverImage == nil && currentVersionID != "" && currentVersionID == publishedVersionID {
				coverImage = CloneOptionalString(item.CoverImage)
			}
		}

		result = append(result, PostDTO{
			ID:             item.ID,
			CreatedAt:      item.CreatedAt.UTC().Format(time.RFC3339),
			UpdatedAt:      item.UpdatedAt.UTC().Format(time.RFC3339),
			Title:          title,
			Slug:           fallbackString(deref(item.Slug, ""), item.ID),
			Content:        content,
			AuthorID:       fallbackString(deref(item.OwnerID, ""), ""),
			Summary:        summary,
			CoverImage:     coverImage,
			PublishedAt:    toRFC3339Ptr(item.PublishedAt),
			EnableComments: enableComments,
			Tags:           tags,
			Author:         author,
		})
	}
	return result, nil
}

func (s *PostgresStore) createPostVersionTx(ctx context.Context, tx bun.Tx, postID string, title string, summary string, content string, actorID string, changeDescription *string) (string, error) {
	title, err := validateTitle(title)
	if err != nil {
		return "", err
	}
	summary, err = validateSummary(summary)
	if err != nil {
		return "", err
	}
	item, err := s.getPostItemByIDTx(ctx, tx, postID)
	if err != nil {
		return "", err
	}
	if item.CurrentVersionID == nil || strings.TrimSpace(*item.CurrentVersionID) == "" {
		return "", ErrNotFound()
	}
	currentVersion, err := s.getVersionByIDTx(ctx, tx, *item.CurrentVersionID)
	if err != nil {
		return "", err
	}
	snapshot := decodePostSnapshot(currentVersion.BodyJSON)
	snapshot.Content = content
	snapshot.CoverImage = CloneOptionalString(item.CoverImage)
	snapshot.PublishedAt = toRFC3339Ptr(item.PublishedAt)
	currentTagIDs, tagErr := s.listTagIDsForContentTx(ctx, tx, item.ID)
	if tagErr == nil {
		snapshot.TagIDs = currentTagIDs
	}
	enableComments := true
	if value, ok, postContentErr := s.getPostContentEnableCommentsTx(ctx, tx, item.ID); postContentErr != nil {
		return "", postContentErr
	} else if ok {
		enableComments = value
		snapshot.EnableComments = enableComments
	}
	bodyJSON, err := encodePostSnapshot(snapshot)
	if err != nil {
		return "", err
	}
	nextVersionNumber, err := s.nextVersionNumberTx(ctx, tx, item.ID)
	if err != nil {
		return "", err
	}
	versionID := internalid.NewPersistentID()
	now := time.Now().UTC()
	if err := s.insertContentVersionTx(ctx, tx, contentVersionModel{
		ID:                versionID,
		ContentItemID:     item.ID,
		VersionNumber:     nextVersionNumber,
		SnapshotStatus:    StatusDraft,
		BodyFormat:        BodyFormatJSON,
		Title:             title,
		Summary:           strPtr(summary),
		BodyJSON:          bodyJSON,
		CreatedBy:         CloneOptionalString(strPtr(actorID)),
		ChangeDescription: CloneOptionalString(changeDescription),
		CreatedAt:         now,
	}); err != nil {
		return "", err
	}
	if err := s.updateContentItemTx(ctx, tx, contentItemModel{
		ID:               item.ID,
		Title:            title,
		Summary:          strPtr(summary),
		CurrentVersionID: strPtr(versionID),
		Status:           statusFromPublishedVersion(item.PublishedVersionID),
		UpdatedAt:        now,
	}, "title", "summary", "current_version_id", "status", "updated_at"); err != nil {
		return "", err
	}
	return versionID, nil
}

func (s *PostgresStore) applyPostVersionSnapshotTx(ctx context.Context, tx bun.Tx, item contentItemRow, version versionRow, title string, summary string) error {
	snapshot := decodePostSnapshot(version.BodyJSON)
	now := time.Now().UTC()
	if err := s.updateContentItemTx(ctx, tx, contentItemModel{
		ID:               item.ID,
		Title:            strings.TrimSpace(title),
		Summary:          strPtr(strings.TrimSpace(summary)),
		CurrentVersionID: strPtr(version.ID),
		Status:           statusFromPublishedVersion(item.PublishedVersionID),
		CoverImage:       snapshot.CoverImage,
		UpdatedAt:        now,
	}, "title", "summary", "current_version_id", "status", "cover_image", "updated_at"); err != nil {
		return err
	}
	if err := s.upsertPostContentTx(ctx, tx, item.ID, snapshot.EnableComments); err != nil {
		return err
	}
	if err := s.replaceContentTags(ctx, tx, item.ID, snapshot.TagIDs); err != nil {
		return err
	}
	return nil
}

func (s *PostgresStore) authorDTO(ctx context.Context) AuthorDTO {
	profile := s.GetAdminProfile(ctx)
	return AuthorDTO{
		FullName:  displayName(profile),
		AvatarURL: CloneOptionalString(profile.AvatarURL),
	}
}

func displayName(profile AdminProfile) string {
	if profile.FullName != nil && strings.TrimSpace(*profile.FullName) != "" {
		return strings.TrimSpace(*profile.FullName)
	}
	if strings.TrimSpace(profile.Username) != "" {
		return strings.TrimSpace(profile.Username)
	}
	return "관리자"
}
