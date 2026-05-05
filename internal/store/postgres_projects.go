package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	internalid "github.com/hyunbridge/website/backend/internal/id"
	"github.com/uptrace/bun"
)

func (s *PostgresStore) ListProjectDTOs(ctx context.Context, includeDraft bool) ([]ProjectDTO, error) {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()

	tableExpr, tableArgs := s.modelTableExpr("content_items")
	rows := make([]contentItemModel, 0)
	query := s.db.NewSelect().
		Model(&rows).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("id", "type", "owner_id", "slug", "title", "summary", "cover_image", "status", "published_at", "current_version_id", "published_version_id", "created_at", "updated_at").
		Where("type = ?", ContentTypeProject)
	if !includeDraft {
		query = query.Where("status = ?", "published").Where("published_version_id IS NOT NULL")
	}
	if err := query.OrderExpr("published_at DESC NULLS LAST, created_at DESC").Scan(ctx); err != nil {
		return nil, err
	}

	items := make([]contentItemRow, 0, len(rows))
	for _, row := range rows {
		items = append(items, contentItemRowFromModel(row))
	}
	dtos, err := s.hydrateProjects(ctx, items, includeDraft)
	if err != nil {
		return nil, err
	}
	sort.Slice(dtos, func(i, j int) bool {
		if dtos[i].SortOrder != dtos[j].SortOrder {
			return dtos[i].SortOrder < dtos[j].SortOrder
		}
		return dtos[i].CreatedAt > dtos[j].CreatedAt
	})
	return dtos, nil
}

func (s *PostgresStore) CountProjects(ctx context.Context, includeDraft bool) (int, error) {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()

	tableExpr, tableArgs := s.modelTableExpr("content_items")
	query := s.db.NewSelect().
		Model((*contentItemModel)(nil)).
		ModelTableExpr(tableExpr, tableArgs...).
		Where("type = ?", ContentTypeProject)
	if !includeDraft {
		query = query.Where("status = ?", "published").Where("published_version_id IS NOT NULL")
	}

	count, err := query.Count(ctx)
	if err != nil {
		return 0, fmt.Errorf("count projects: %w", err)
	}
	return count, nil
}

func (s *PostgresStore) GetProjectDTOByID(ctx context.Context, id string) (ProjectDTO, error) {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	item, err := s.getProjectItemByID(ctx, id)
	if err != nil {
		return ProjectDTO{}, err
	}
	dtos, err := s.hydrateProjects(ctx, []contentItemRow{item}, true)
	if err != nil || len(dtos) == 0 {
		if err != nil {
			return ProjectDTO{}, err
		}
		return ProjectDTO{}, ErrNotFound()
	}
	return dtos[0], nil
}

func (s *PostgresStore) GetProjectDTOBySlug(ctx context.Context, slug string, includeDraft bool) (ProjectDTO, error) {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	tableExpr, tableArgs := s.modelTableExpr("content_items")
	var row contentItemModel
	query := s.db.NewSelect().
		Model(&row).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("id", "type", "owner_id", "slug", "title", "summary", "cover_image", "status", "published_at", "current_version_id", "published_version_id", "created_at", "updated_at").
		Where("type = ?", ContentTypeProject).
		Where("slug = ?", strings.TrimSpace(slug))
	if !includeDraft {
		query = query.Where("status = ?", "published").Where("published_version_id IS NOT NULL")
	}
	if err := query.Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ProjectDTO{}, ErrNotFound()
		}
		return ProjectDTO{}, err
	}
	item := contentItemRowFromModel(row)
	dtos, err := s.hydrateProjects(ctx, []contentItemRow{item}, includeDraft)
	if err != nil || len(dtos) == 0 {
		if err != nil {
			return ProjectDTO{}, err
		}
		return ProjectDTO{}, ErrNotFound()
	}
	return dtos[0], nil
}

func (s *PostgresStore) CreateProject(ctx context.Context, ownerID, title, slug, summary string) (persistedProject, error) {
	ctx, cancel := operationContext(ctx, 15*time.Second)
	defer cancel()
	title, err := validateTitle(title)
	if err != nil {
		return persistedProject{}, err
	}
	slug, err = validateSlug(slug)
	if err != nil {
		return persistedProject{}, err
	}
	summary, err = validateSummary(summary)
	if err != nil {
		return persistedProject{}, err
	}
	now := time.Now().UTC()
	itemID := internalid.NewPersistentID()
	versionID := internalid.NewPersistentID()
	tx, err := s.beginTx(ctx)
	if err != nil {
		return persistedProject{}, err
	}
	defer func() { _ = tx.Rollback() }()

	if err := s.insertContentItemTx(ctx, tx, contentItemModel{
		ID:        itemID,
		Type:      "project",
		OwnerID:   CloneOptionalString(strPtr(ownerID)),
		Slug:      strPtr(slug),
		Title:     title,
		Summary:   strPtr(summary),
		Status:    StatusDraft,
		Source:    ContentSourcePostgres,
		CreatedAt: now,
		UpdatedAt: now,
	}); err != nil {
		return persistedProject{}, err
	}
	if err := s.upsertProjectContentTx(ctx, tx, itemID, 0, []byte(`[]`)); err != nil {
		return persistedProject{}, err
	}
	initialBody, _ := encodeProjectSnapshot(projectVersionSnapshot{
		Content:   "",
		SortOrder: 0,
		TagIDs:    []string{},
		Links:     []ProjectLinkDTO{},
	})
	if err := s.insertContentVersionTx(ctx, tx, contentVersionModel{
		ID:                versionID,
		ContentItemID:     itemID,
		VersionNumber:     1,
		SnapshotStatus:    StatusDraft,
		BodyFormat:        BodyFormatJSON,
		Title:             title,
		Summary:           strPtr(summary),
		BodyJSON:          initialBody,
		CreatedBy:         CloneOptionalString(strPtr(ownerID)),
		ChangeDescription: strPtr("Initial draft"),
		CreatedAt:         now,
	}); err != nil {
		return persistedProject{}, err
	}
	if err := s.updateContentItemTx(ctx, tx, contentItemModel{
		ID:               itemID,
		CurrentVersionID: strPtr(versionID),
		Status:           "draft",
		UpdatedAt:        now,
	}, "current_version_id", "published_version_id", "status", "published_at", "updated_at"); err != nil {
		return persistedProject{}, err
	}
	if err := tx.Commit(); err != nil {
		return persistedProject{}, err
	}
	return persistedProject{
		ID:               itemID,
		CreatedAt:        now.Format(time.RFC3339),
		UpdatedAt:        now.Format(time.RFC3339),
		Title:            title,
		Slug:             slug,
		Content:          "",
		OwnerID:          "",
		Summary:          summary,
		SortOrder:        0,
		Links:            []ProjectLink{},
		CurrentVersionID: &versionID,
	}, nil
}

func (s *PostgresStore) PatchProject(ctx context.Context, id string, patch ProjectPatch) (ProjectDTO, error) {
	ctx, cancel := operationContext(ctx, 15*time.Second)
	defer cancel()
	tx, err := s.beginTx(ctx)
	if err != nil {
		return ProjectDTO{}, err
	}
	defer func() { _ = tx.Rollback() }()

	item, err := s.getProjectItemByIDTx(ctx, tx, id)
	if err != nil {
		return ProjectDTO{}, err
	}
	if item.CurrentVersionID == nil || strings.TrimSpace(*item.CurrentVersionID) == "" {
		return ProjectDTO{}, ErrNotFound()
	}
	version, err := s.getVersionByIDTx(ctx, tx, *item.CurrentVersionID)
	if err != nil {
		return ProjectDTO{}, err
	}
	snapshot := decodeProjectSnapshot(version.BodyJSON)

	nextTitle := item.Title
	if patch.Title != nil {
		nextTitle, err = validateTitle(*patch.Title)
		if err != nil {
			return ProjectDTO{}, err
		}
	}
	nextSlug := deref(item.Slug, "")
	if patch.Slug != nil {
		nextSlug, err = validateSlug(*patch.Slug)
		if err != nil {
			return ProjectDTO{}, err
		}
	}
	nextSummary := deref(item.Summary, "")
	if patch.Summary != nil {
		nextSummary, err = validateSummary(*patch.Summary)
		if err != nil {
			return ProjectDTO{}, err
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
	if patch.SortOrder != nil {
		snapshot.SortOrder = *patch.SortOrder
	}
	if patch.TagIDs != nil {
		snapshot.TagIDs = uniqueStrings(*patch.TagIDs)
	}
	if patch.Links != nil {
		snapshot.Links = normalizeProjectLinksForSnapshot(*patch.Links, item.ID)
	}
	if snapshot.TagIDs == nil {
		currentTagIDs, tagErr := s.listTagIDsForContentTx(ctx, tx, item.ID)
		if tagErr == nil {
			snapshot.TagIDs = currentTagIDs
		}
	}
	versionMutationRequested :=
		patch.Title != nil ||
			patch.Summary != nil ||
			patch.Content != nil ||
			patch.CoverImage != nil ||
			patch.PublishedAt != nil ||
			patch.SortOrder != nil ||
			patch.TagIDs != nil ||
			patch.Links != nil

	targetVersionID := strings.TrimSpace(version.ID)
	if versionMutationRequested {
		bodyJSON, encodeErr := encodeProjectSnapshot(snapshot)
		if encodeErr != nil {
			return ProjectDTO{}, encodeErr
		}

		currentVersionID := strings.TrimSpace(deref(item.CurrentVersionID, ""))
		publishedVersionID := strings.TrimSpace(deref(item.PublishedVersionID, ""))
		currentIsPublished := currentVersionID != "" && currentVersionID == publishedVersionID
		now := time.Now().UTC()

		if currentIsPublished {
			nextVersionNumber, err := s.nextVersionNumberTx(ctx, tx, item.ID)
			if err != nil {
				return ProjectDTO{}, err
			}
			targetVersionID = internalid.NewPersistentID()
			if err := s.insertContentVersionTx(ctx, tx, contentVersionModel{
				ID:             targetVersionID,
				ContentItemID:  item.ID,
				VersionNumber:  nextVersionNumber,
				SnapshotStatus: StatusDraft,
				BodyFormat:     BodyFormatJSON,
				Title:          nextTitle,
				Summary:        strPtr(nextSummary),
				BodyJSON:       bodyJSON,
				CreatedAt:      now,
			}); err != nil {
				return ProjectDTO{}, err
			}
		} else {
			if err := s.updateContentVersionTx(ctx, tx, contentVersionModel{
				ID:       version.ID,
				Title:    nextTitle,
				Summary:  strPtr(nextSummary),
				BodyJSON: bodyJSON,
			}, "title", "summary", "body_json"); err != nil {
				return ProjectDTO{}, err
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
		return ProjectDTO{}, err
	}
	if err := s.upsertProjectContentTx(ctx, tx, item.ID, snapshot.SortOrder, snapshot.Links); err != nil {
		return ProjectDTO{}, err
	}
	if patch.TagIDs != nil {
		if err := s.replaceContentTags(ctx, tx, item.ID, snapshot.TagIDs); err != nil {
			return ProjectDTO{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return ProjectDTO{}, err
	}
	return s.GetProjectDTOByID(ctx, id)
}

func (s *PostgresStore) DeleteProjectWithAssets(ctx context.Context, id string) ([]string, error) {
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
	rowsAffected, err := s.deleteContentItemByTypeTx(ctx, tx, id, "project")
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

func (s *PostgresStore) GetProjectVersionState(ctx context.Context, id string) (VersionStateItemDTO, VersionStateVersionDTO, *VersionStateVersionDTO, error) {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	item, err := s.getProjectItemByID(ctx, id)
	if err != nil {
		return VersionStateItemDTO{}, VersionStateVersionDTO{}, nil, err
	}
	var current VersionStateVersionDTO
	if item.CurrentVersionID != nil {
		if currentVersion, currentErr := s.getVersionByID(ctx, *item.CurrentVersionID); currentErr == nil {
			snapshot := decodeProjectSnapshot(currentVersion.BodyJSON)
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
		snapshot := decodeProjectSnapshot(latest.BodyJSON)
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
	status := "draft"
	if strings.TrimSpace(item.Status) == "published" && item.PublishedVersionID != nil && strings.TrimSpace(*item.PublishedVersionID) != "" {
		status = "published"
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

func (s *PostgresStore) UpdateProjectVersion(ctx context.Context, versionID string, title string, summary string, content string, links []ProjectLinkDTO, actorID string, changeDescription *string) (string, error) {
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
	itemID, err := s.findItemIDByCurrentVersionTx(ctx, tx, "project", normalizedVersionID)
	if err != nil {
		return "", err
	}

	item, err := s.getProjectItemByIDTx(ctx, tx, itemID)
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
	snapshot := decodeProjectSnapshot(version.BodyJSON)
	snapshot.Content = content
	if len(links) > 0 {
		snapshot.Links = normalizeProjectLinksForSnapshot(links, item.ID)
	}
	if snapshot.SortOrder == 0 {
		if sortOrder, ok, sortErr := s.getProjectSortOrderTx(ctx, tx, item.ID); sortErr != nil {
			return "", sortErr
		} else if ok {
			snapshot.SortOrder = sortOrder
		}
	}
	bodyJSON, err := encodeProjectSnapshot(snapshot)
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
	if err := s.upsertProjectContentTx(ctx, tx, item.ID, snapshot.SortOrder, snapshot.Links); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return normalizedVersionID, nil
}

func (s *PostgresStore) CreateProjectVersion(ctx context.Context, projectID string, title string, summary string, content string, links []ProjectLinkDTO, actorID string, changeDescription *string) (string, error) {
	ctx, cancel := operationContext(ctx, 15*time.Second)
	defer cancel()
	tx, err := s.beginTx(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := s.getProjectItemByIDTx(ctx, tx, projectID); err != nil {
		return "", err
	}
	newVersionID, err := s.createProjectVersionTx(ctx, tx, projectID, title, summary, content, links, actorID, changeDescription)
	if err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return newVersionID, nil
}

func (s *PostgresStore) SetProjectCurrentVersion(ctx context.Context, projectID, versionID, title, summary string) error {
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
	item, err := s.getProjectItemByIDTx(ctx, tx, projectID)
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
	if err := s.applyProjectVersionSnapshotTx(ctx, tx, item, version, title, summary); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *PostgresStore) PublishProjectCurrentVersion(ctx context.Context, projectID, userID string) error {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	tx, err := s.beginTx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	item, err := s.getProjectItemByIDTx(ctx, tx, projectID)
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
	snapshot := decodeProjectSnapshot(version.BodyJSON)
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

func (s *PostgresStore) UnpublishProject(ctx context.Context, projectID, userID string) error {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	tx, err := s.beginTx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	item, err := s.getProjectItemByIDTx(ctx, tx, projectID)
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

func (s *PostgresStore) ListProjectVersions(ctx context.Context, projectID string) ([]ProjectVersionDTO, error) {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	item, err := s.getProjectItemByID(ctx, projectID)
	if err != nil {
		return nil, err
	}
	versionRows, err := s.listVersionRowsByContentID(ctx, item.ID)
	if err != nil {
		return nil, err
	}

	versions := make([]ProjectVersionDTO, 0)
	tagIDs := make([]string, 0)
	versionSnapshots := map[string]projectVersionSnapshot{}
	for _, version := range versionRows {
		snapshot := decodeProjectSnapshot(version.BodyJSON)
		versionSnapshots[version.ID] = snapshot
		tagIDs = append(tagIDs, snapshot.TagIDs...)
		versions = append(versions, ProjectVersionDTO{
			ID:                version.ID,
			VersionNumber:     version.VersionNumber,
			ProjectID:         item.ID,
			Title:             version.Title,
			Slug:              deref(item.Slug, ""),
			Content:           snapshot.Content,
			Summary:           deref(version.Summary, ""),
			PublishedAt:       CloneOptionalString(snapshot.PublishedAt),
			CoverImage:        CloneOptionalString(snapshot.CoverImage),
			SortOrder:         snapshot.SortOrder,
			Tags:              []TagDTO{},
			Links:             snapshot.Links,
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

func (s *PostgresStore) GetProjectVersionByID(ctx context.Context, versionID string) (ProjectVersionDTO, error) {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	version, err := s.getVersionByID(ctx, versionID)
	if err != nil {
		return ProjectVersionDTO{}, err
	}
	item, err := s.getProjectItemByID(ctx, version.ContentItemID)
	if err != nil {
		return ProjectVersionDTO{}, err
	}
	snapshot := decodeProjectSnapshot(version.BodyJSON)
	tagsByID, err := s.getTagsByIDs(ctx, uniqueStrings(snapshot.TagIDs))
	if err != nil {
		return ProjectVersionDTO{}, err
	}
	tags := make([]TagDTO, 0, len(snapshot.TagIDs))
	for _, tagID := range snapshot.TagIDs {
		if tag, ok := tagsByID[tagID]; ok {
			tags = append(tags, tag)
		}
	}
	return ProjectVersionDTO{
		ID:                version.ID,
		VersionNumber:     version.VersionNumber,
		ProjectID:         item.ID,
		Title:             version.Title,
		Slug:              deref(item.Slug, ""),
		Content:           snapshot.Content,
		Summary:           deref(version.Summary, ""),
		PublishedAt:       CloneOptionalString(snapshot.PublishedAt),
		CoverImage:        CloneOptionalString(snapshot.CoverImage),
		SortOrder:         snapshot.SortOrder,
		Tags:              tags,
		Links:             snapshot.Links,
		ChangeDescription: CloneOptionalString(version.ChangeDescription),
		CreatedAt:         version.CreatedAt.UTC().Format(time.RFC3339),
		CreatedBy:         deref(version.CreatedBy, ""),
	}, nil
}

func (s *PostgresStore) GetPublishedProjectVersionByID(ctx context.Context, versionID string) (ProjectVersionDTO, error) {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	exists, err := s.publishedItemExistsByVersion(ctx, "project", versionID)
	if err != nil {
		return ProjectVersionDTO{}, err
	}
	if !exists {
		return ProjectVersionDTO{}, ErrNotFound()
	}
	return s.GetProjectVersionByID(ctx, versionID)
}

func (s *PostgresStore) RestoreProjectVersion(ctx context.Context, projectID string, versionNumber int, userID string) error {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	tx, err := s.beginTx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	item, err := s.getProjectItemByIDTx(ctx, tx, projectID)
	if err != nil {
		return err
	}
	version, err := s.getVersionByNumberTx(ctx, tx, item.ID, versionNumber)
	if err != nil {
		return err
	}
	if err := s.applyProjectVersionSnapshotTx(ctx, tx, item, version, version.Title, deref(version.Summary, "")); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *PostgresStore) getProjectItemByID(ctx context.Context, id string) (contentItemRow, error) {
	tableExpr, tableArgs := s.modelTableExpr("content_items")
	var item contentItemModel
	if err := s.db.NewSelect().
		Model(&item).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("id", "type", "owner_id", "slug", "title", "summary", "cover_image", "status", "published_at", "current_version_id", "published_version_id", "created_at", "updated_at").
		Where("id = ?", strings.TrimSpace(id)).
		Where("type = ?", ContentTypeProject).
		Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return contentItemRow{}, ErrNotFound()
		}
		return contentItemRow{}, err
	}
	return contentItemRowFromModel(item), nil
}

func (s *PostgresStore) getProjectItemByIDTx(ctx context.Context, tx bun.Tx, id string) (contentItemRow, error) {
	tableExpr, tableArgs := s.modelTableExpr("content_items")
	var item contentItemModel
	if err := tx.NewSelect().
		Model(&item).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("id", "type", "owner_id", "slug", "title", "summary", "cover_image", "status", "published_at", "current_version_id", "published_version_id", "created_at", "updated_at").
		Where("id = ?", strings.TrimSpace(id)).
		Where("type = ?", ContentTypeProject).
		For("UPDATE").
		Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return contentItemRow{}, ErrNotFound()
		}
		return contentItemRow{}, err
	}
	return contentItemRowFromModel(item), nil
}

func (s *PostgresStore) hydrateProjects(ctx context.Context, items []contentItemRow, includeDraft bool) ([]ProjectDTO, error) {
	if len(items) == 0 {
		return []ProjectDTO{}, nil
	}
	contentIDs := make([]string, 0, len(items))
	for _, item := range items {
		contentIDs = append(contentIDs, item.ID)
	}
	tagMap, err := s.getTagsByContentID(ctx, contentIDs)
	if err != nil {
		return nil, err
	}
	projectContents := map[string]struct {
		SortOrder int
		Links     []ProjectLinkDTO
	}{}
	tableExpr, tableArgs := s.modelTableExpr("project_contents")
	rows := make([]projectContentModel, 0, len(contentIDs))
	if err := s.db.NewSelect().
		Model(&rows).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("content_item_id", "sort_order", "links").
		Where("content_item_id IN (?)", bun.In(contentIDs)).
		Scan(ctx); err != nil {
		return nil, err
	}
	for _, row := range rows {
		links := []ProjectLinkDTO{}
		if err := jsonUnmarshalLinks(row.Links, &links); err != nil {
			return nil, err
		}
		projectContents[row.ContentItemID] = struct {
			SortOrder int
			Links     []ProjectLinkDTO
		}{SortOrder: row.SortOrder, Links: normalizeProjectLinksForSnapshot(links, row.ContentItemID)}
	}

	owner := s.authorDTO(ctx)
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
	snapshotsByVersionID := make(map[string]projectVersionSnapshot, len(versionsByID))
	snapshotTagIDs := make([]string, 0)
	for versionID, version := range versionsByID {
		snapshot := decodeProjectSnapshot(version.BodyJSON)
		snapshotsByVersionID[versionID] = snapshot
		snapshotTagIDs = append(snapshotTagIDs, snapshot.TagIDs...)
	}
	tagsByID, err := s.getTagsByIDs(ctx, uniqueStrings(snapshotTagIDs))
	if err != nil {
		return nil, err
	}

	result := make([]ProjectDTO, 0, len(items))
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
		projectContent := projectContents[item.ID]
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
		links := snapshot.Links
		if includeDraft && len(links) == 0 {
			links = projectContent.Links
		}
		sortOrder := snapshot.SortOrder
		if includeDraft && sortOrder == 0 {
			sortOrder = projectContent.SortOrder
		}
		content := snapshot.Content
		if strings.TrimSpace(content) == "" {
			content = decodeBodyToString(version.BodyJSON)
		}
		title := strings.TrimSpace(version.Title)
		if title == "" && includeDraft {
			title = strings.TrimSpace(item.Title)
		}
		summary := strings.TrimSpace(deref(version.Summary, ""))
		if summary == "" && includeDraft {
			summary = strings.TrimSpace(deref(item.Summary, ""))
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
		result = append(result, ProjectDTO{
			ID:          item.ID,
			CreatedAt:   item.CreatedAt.UTC().Format(time.RFC3339),
			UpdatedAt:   item.UpdatedAt.UTC().Format(time.RFC3339),
			Title:       title,
			Slug:        fallbackString(deref(item.Slug, ""), item.ID),
			Content:     content,
			OwnerID:     fallbackString(deref(item.OwnerID, ""), ""),
			Summary:     summary,
			CoverImage:  coverImage,
			PublishedAt: toRFC3339Ptr(item.PublishedAt),
			SortOrder:   sortOrder,
			Tags:        tags,
			Links:       normalizeProjectLinksForSnapshot(links, item.ID),
			Owner:       owner,
		})
	}
	return result, nil
}

func (s *PostgresStore) createProjectVersionTx(ctx context.Context, tx bun.Tx, projectID string, title string, summary string, content string, links []ProjectLinkDTO, actorID string, changeDescription *string) (string, error) {
	title, err := validateTitle(title)
	if err != nil {
		return "", err
	}
	summary, err = validateSummary(summary)
	if err != nil {
		return "", err
	}
	item, err := s.getProjectItemByIDTx(ctx, tx, projectID)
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
	snapshot := decodeProjectSnapshot(currentVersion.BodyJSON)
	snapshot.Content = content
	snapshot.CoverImage = CloneOptionalString(item.CoverImage)
	snapshot.PublishedAt = toRFC3339Ptr(item.PublishedAt)
	currentTagIDs, tagErr := s.listTagIDsForContentTx(ctx, tx, item.ID)
	if tagErr == nil {
		snapshot.TagIDs = currentTagIDs
	}
	if len(links) > 0 {
		snapshot.Links = normalizeProjectLinksForSnapshot(links, item.ID)
	}
	if snapshot.SortOrder == 0 {
		if sortOrder, ok, sortErr := s.getProjectSortOrderTx(ctx, tx, item.ID); sortErr != nil {
			return "", sortErr
		} else if ok {
			snapshot.SortOrder = sortOrder
		}
	}
	bodyJSON, err := encodeProjectSnapshot(snapshot)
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

func (s *PostgresStore) applyProjectVersionSnapshotTx(ctx context.Context, tx bun.Tx, item contentItemRow, version versionRow, title string, summary string) error {
	snapshot := decodeProjectSnapshot(version.BodyJSON)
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
	if err := s.upsertProjectContentTx(ctx, tx, item.ID, snapshot.SortOrder, snapshot.Links); err != nil {
		return err
	}
	if err := s.replaceContentTags(ctx, tx, item.ID, snapshot.TagIDs); err != nil {
		return err
	}
	return nil
}

func normalizeProjectLinksForSnapshot(links []ProjectLinkDTO, projectID string) []ProjectLinkDTO {
	normalized := make([]ProjectLinkDTO, 0, len(links))
	for index, link := range links {
		id := strings.TrimSpace(link.ID)
		if id == "" {
			id = internalid.NewPersistentID()
		}
		label := strings.TrimSpace(link.Label)
		linkURL := sanitizeProjectLinkURL(link.URL)
		if linkURL == "" {
			continue
		}
		if label == "" {
			label = linkURL
		}
		sortOrder := link.SortOrder
		if sortOrder < 0 {
			sortOrder = index
		}
		normalized = append(normalized, ProjectLinkDTO{
			ID:        id,
			ProjectID: projectID,
			Label:     label,
			URL:       linkURL,
			LinkType:  CloneOptionalString(link.LinkType),
			SortOrder: sortOrder,
		})
	}
	sort.Slice(normalized, func(i, j int) bool {
		return normalized[i].SortOrder < normalized[j].SortOrder
	})
	return normalized
}

func sanitizeProjectLinkURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.HasPrefix(trimmed, "//") {
		return ""
	}

	if strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "?") {
		return trimmed
	}

	parsed, err := url.Parse(trimmed)
	if err != nil || parsed == nil {
		return ""
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
		if strings.TrimSpace(parsed.Host) == "" {
			return ""
		}
		return parsed.String()
	case "mailto", "tel":
		return parsed.String()
	default:
		return ""
	}
}

func jsonUnmarshalLinks(raw []byte, out *[]ProjectLinkDTO) error {
	if len(raw) == 0 {
		*out = []ProjectLinkDTO{}
		return nil
	}
	return json.Unmarshal(raw, out)
}
