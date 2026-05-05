package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	internalid "github.com/hyunbridge/website/backend/internal/id"
	"github.com/uptrace/bun"
)

func (s *PostgresStore) GetHomeDocument(ctx context.Context) HomeDocumentDTO {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	item, err := s.getHomeItem(ctx, true)
	if err != nil {
		return HomeDocumentDTO{
			ID:                 "",
			OwnerID:            "",
			Status:             StatusDraft,
			UpdatedAt:          nil,
			PublishedAt:        nil,
			CurrentVersionID:   nil,
			PublishedVersionID: nil,
			Data:               nil,
			Notices:            []map[string]string{},
		}
	}
	versionID := deref(item.CurrentVersionID, "")
	if versionID == "" {
		versionID = deref(item.PublishedVersionID, "")
	}
	if versionID == "" {
		return HomeDocumentDTO{
			ID:                 item.ID,
			OwnerID:            deref(item.OwnerID, ""),
			Status:             item.Status,
			UpdatedAt:          toRFC3339Ptr(item.UpdatedAtPtr()),
			PublishedAt:        toRFC3339Ptr(item.PublishedAt),
			CurrentVersionID:   cloneOptionalString(item.CurrentVersionID),
			PublishedVersionID: cloneOptionalString(item.PublishedVersionID),
			Data:               nil,
			Notices:            []map[string]string{},
		}
	}
	version, err := s.getVersionByID(ctx, versionID)
	if err != nil {
		return HomeDocumentDTO{
			ID:                 item.ID,
			OwnerID:            deref(item.OwnerID, ""),
			Status:             item.Status,
			UpdatedAt:          toRFC3339Ptr(item.UpdatedAtPtr()),
			PublishedAt:        toRFC3339Ptr(item.PublishedAt),
			CurrentVersionID:   cloneOptionalString(item.CurrentVersionID),
			PublishedVersionID: cloneOptionalString(item.PublishedVersionID),
			Data:               nil,
			Notices:            []map[string]string{},
		}
	}
	return HomeDocumentDTO{
		ID:                 item.ID,
		OwnerID:            deref(item.OwnerID, ""),
		Status:             item.Status,
		UpdatedAt:          toRFC3339Ptr(item.UpdatedAtPtr()),
		PublishedAt:        toRFC3339Ptr(item.PublishedAt),
		CurrentVersionID:   cloneOptionalString(item.CurrentVersionID),
		PublishedVersionID: cloneOptionalString(item.PublishedVersionID),
		Data:               decodeMapBody(version.BodyJSON),
		Notices:            []map[string]string{},
	}
}

func (s *PostgresStore) GetPublishedHomeDocument(ctx context.Context) (HomeDocumentDTO, error) {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	item, err := s.getHomeItem(ctx, false)
	if err != nil {
		return HomeDocumentDTO{}, err
	}
	if item.PublishedVersionID == nil || strings.TrimSpace(*item.PublishedVersionID) == "" {
		return HomeDocumentDTO{}, ErrNotFound()
	}
	version, err := s.getVersionByID(ctx, *item.PublishedVersionID)
	if err != nil {
		return HomeDocumentDTO{}, err
	}
	return HomeDocumentDTO{
		ID:                 item.ID,
		OwnerID:            deref(item.OwnerID, ""),
		Status:             item.Status,
		UpdatedAt:          toRFC3339Ptr(item.UpdatedAtPtr()),
		PublishedAt:        toRFC3339Ptr(item.PublishedAt),
		CurrentVersionID:   cloneOptionalString(item.CurrentVersionID),
		PublishedVersionID: cloneOptionalString(item.PublishedVersionID),
		Data:               decodeMapBody(version.BodyJSON),
		Notices:            []map[string]string{},
	}, nil
}

func (s *PostgresStore) SaveHomeDraft(ctx context.Context, userID string, data map[string]any, changeDescription string, forceNewVersion bool) (HomeDocumentDTO, error) {
	data = normalizeHomeData(data)

	ctx, cancel := operationContext(ctx, 15*time.Second)
	defer cancel()
	tx, err := s.beginTx(ctx)
	if err != nil {
		return HomeDocumentDTO{}, err
	}
	defer func() { _ = tx.Rollback() }()

	item, err := s.getHomeItemTx(ctx, tx)
	now := time.Now().UTC()
	if err != nil {
		if !errors.Is(err, ErrNotFound()) {
			return HomeDocumentDTO{}, err
		}
		itemID := internalid.NewPersistentID()
		versionID := internalid.NewPersistentID()
		summary := homeSummary(data)
		if err := s.insertContentItemTx(ctx, tx, contentItemModel{
			ID:          itemID,
			Type:        ContentTypePage,
			Slug:        strPtr(homePageSlug),
			Title:       "Homepage",
			Summary:     strPtr(summary),
			Status:      StatusPublished,
			PublishedAt: &now,
			Source:      ContentSourcePostgres,
			CreatedAt:   now,
			UpdatedAt:   now,
		}); err != nil {
			return HomeDocumentDTO{}, err
		}
		if err := s.upsertPageContentTx(ctx, tx, itemID); err != nil {
			return HomeDocumentDTO{}, err
		}
		payload, err := marshalHomeJSON(data)
		if err != nil {
			return HomeDocumentDTO{}, err
		}
		if err := s.insertContentVersionTx(ctx, tx, contentVersionModel{
			ID:                versionID,
			ContentItemID:     itemID,
			VersionNumber:     1,
			SnapshotStatus:    SnapshotStatusDraft,
			BodyFormat:        BodyFormatJSON,
			Title:             "Homepage",
			Summary:           strPtr(summary),
			BodyJSON:          payload,
			CreatedBy:         normalizeOptionalString(strPtr(userID)),
			ChangeDescription: normalizeOptionalString(strPtr(changeDescription)),
			CreatedAt:         now,
		}); err != nil {
			return HomeDocumentDTO{}, err
		}
		if err := s.updateContentItemTx(ctx, tx, contentItemModel{
			ID:                 itemID,
			CurrentVersionID:   strPtr(versionID),
			PublishedVersionID: strPtr(versionID),
			Status:             StatusPublished,
			PublishedAt:        &now,
			UpdatedAt:          now,
		}, "current_version_id", "published_version_id", "status", "published_at", "updated_at"); err != nil {
			return HomeDocumentDTO{}, err
		}
		item, err = s.getHomeItemTx(ctx, tx)
		if err != nil {
			return HomeDocumentDTO{}, err
		}
	} else {
		currentVersionID := strings.TrimSpace(deref(item.CurrentVersionID, ""))
		publishedVersionID := strings.TrimSpace(deref(item.PublishedVersionID, ""))
		isCurrentPublished := currentVersionID != "" && currentVersionID == publishedVersionID
		shouldCreateNewVersion := currentVersionID == "" || isCurrentPublished || forceNewVersion
		if shouldCreateNewVersion {
			nextVersionNumber, err := s.nextVersionNumberTx(ctx, tx, item.ID)
			if err != nil {
				return HomeDocumentDTO{}, err
			}
			versionID := internalid.NewPersistentID()
			payload, err := marshalHomeJSON(data)
			if err != nil {
				return HomeDocumentDTO{}, err
			}
			summary := homeSummary(data)
			if err := s.insertContentVersionTx(ctx, tx, contentVersionModel{
				ID:                versionID,
				ContentItemID:     item.ID,
				VersionNumber:     nextVersionNumber,
				SnapshotStatus:    StatusDraft,
				BodyFormat:        BodyFormatJSON,
				Title:             "Homepage",
				Summary:           strPtr(summary),
				BodyJSON:          payload,
				CreatedBy:         normalizeOptionalString(strPtr(userID)),
				ChangeDescription: normalizeOptionalString(strPtr(changeDescription)),
				CreatedAt:         now,
			}); err != nil {
				return HomeDocumentDTO{}, err
			}
			if err := s.updateContentItemTx(ctx, tx, contentItemModel{
				ID:               item.ID,
				Title:            "Homepage",
				Summary:          strPtr(summary),
				CurrentVersionID: strPtr(versionID),
				Status:           statusFromPublishedVersion(item.PublishedVersionID),
				UpdatedAt:        now,
			}, "title", "summary", "current_version_id", "status", "updated_at"); err != nil {
				return HomeDocumentDTO{}, err
			}
		} else {
			payload, err := marshalHomeJSON(data)
			if err != nil {
				return HomeDocumentDTO{}, err
			}
			summary := homeSummary(data)
			if err := s.updateContentVersionTx(ctx, tx, contentVersionModel{
				ID:       currentVersionID,
				Title:    "Homepage",
				Summary:  strPtr(summary),
				BodyJSON: payload,
			}, "title", "summary", "body_json"); err != nil {
				return HomeDocumentDTO{}, err
			}
			if err := s.updateContentItemTx(ctx, tx, contentItemModel{
				ID:        item.ID,
				Title:     "Homepage",
				Summary:   strPtr(summary),
				Status:    statusFromPublishedVersion(item.PublishedVersionID),
				UpdatedAt: now,
			}, "title", "summary", "status", "updated_at"); err != nil {
				return HomeDocumentDTO{}, err
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return HomeDocumentDTO{}, err
	}
	return s.GetHomeDocument(ctx), nil
}

func (s *PostgresStore) SaveHomeVersion(ctx context.Context, userID string, changeDescription string) (HomeDocumentDTO, error) {
	ctx, cancel := operationContext(ctx, 15*time.Second)
	defer cancel()
	tx, err := s.beginTx(ctx)
	if err != nil {
		return HomeDocumentDTO{}, err
	}
	defer func() { _ = tx.Rollback() }()

	item, err := s.getHomeItemTx(ctx, tx)
	if err != nil {
		return HomeDocumentDTO{}, err
	}
	currentVersionID := deref(item.CurrentVersionID, "")
	if currentVersionID == "" {
		return HomeDocumentDTO{}, ErrNotFound()
	}
	currentVersion, err := s.getVersionByIDTx(ctx, tx, currentVersionID)
	if err != nil {
		return HomeDocumentDTO{}, err
	}
	nextVersionNumber, err := s.nextVersionNumberTx(ctx, tx, item.ID)
	if err != nil {
		return HomeDocumentDTO{}, err
	}
	versionID := internalid.NewPersistentID()
	now := time.Now().UTC()
	if err := s.insertContentVersionTx(ctx, tx, contentVersionModel{
		ID:                versionID,
		ContentItemID:     item.ID,
		VersionNumber:     nextVersionNumber,
		SnapshotStatus:    StatusDraft,
		BodyFormat:        BodyFormatJSON,
		Title:             currentVersion.Title,
		Summary:           cloneOptionalString(currentVersion.Summary),
		BodyJSON:          currentVersion.BodyJSON,
		CreatedBy:         normalizeOptionalString(strPtr(userID)),
		ChangeDescription: normalizeOptionalString(strPtr(changeDescription)),
		CreatedAt:         now,
	}); err != nil {
		return HomeDocumentDTO{}, err
	}
	if err := s.updateContentItemTx(ctx, tx, contentItemModel{
		ID:               item.ID,
		Title:            "Homepage",
		Summary:          strPtr(deref(currentVersion.Summary, "Homepage")),
		CurrentVersionID: strPtr(versionID),
		Status:           statusFromPublishedVersion(item.PublishedVersionID),
		UpdatedAt:        now,
	}, "title", "summary", "current_version_id", "status", "updated_at"); err != nil {
		return HomeDocumentDTO{}, err
	}
	if err := tx.Commit(); err != nil {
		return HomeDocumentDTO{}, err
	}
	return s.GetHomeDocument(ctx), nil
}

func (s *PostgresStore) ListHomeVersions(ctx context.Context) []HomeVersionDTO {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	item, err := s.getHomeItem(ctx, true)
	if err != nil {
		return []HomeVersionDTO{}
	}
	versionRows, err := s.listVersionRowsByContentID(ctx, item.ID)
	if err != nil {
		return []HomeVersionDTO{}
	}

	versions := make([]HomeVersionDTO, 0)
	for _, version := range versionRows {
		versions = append(versions, HomeVersionDTO{
			ID:                version.ID,
			PageID:            item.ID,
			VersionNumber:     version.VersionNumber,
			Title:             version.Title,
			Data:              decodeMapBody(version.BodyJSON),
			Notices:           []map[string]string{},
			Summary:           cloneOptionalString(version.Summary),
			ChangeDescription: cloneOptionalString(version.ChangeDescription),
			CreatedAt:         version.CreatedAt.UTC().Format(time.RFC3339),
			CreatedBy:         deref(version.CreatedBy, ""),
		})
	}
	return versions
}

func (s *PostgresStore) PublishHomeCurrentVersion(ctx context.Context, userID string) (HomeDocumentDTO, error) {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	tx, err := s.beginTx(ctx)
	if err != nil {
		return HomeDocumentDTO{}, err
	}
	defer func() { _ = tx.Rollback() }()

	item, err := s.getHomeItemTx(ctx, tx)
	if err != nil {
		return HomeDocumentDTO{}, err
	}
	currentVersionID := strings.TrimSpace(deref(item.CurrentVersionID, ""))
	if currentVersionID == "" {
		return HomeDocumentDTO{}, ErrNotFound()
	}
	version, err := s.getVersionByIDTx(ctx, tx, currentVersionID)
	if err != nil {
		return HomeDocumentDTO{}, err
	}
	if version.ContentItemID != item.ID {
		return HomeDocumentDTO{}, ErrNotFound()
	}
	now := time.Now().UTC()
	if err := s.updateContentItemTx(ctx, tx, contentItemModel{
		ID:                 item.ID,
		Title:              "Homepage",
		Summary:            strPtr(deref(version.Summary, "Homepage")),
		PublishedVersionID: strPtr(currentVersionID),
		Status:             StatusPublished,
		PublishedAt:        &now,
		UpdatedAt:          now,
	}, "title", "summary", "published_version_id", "status", "published_at", "updated_at"); err != nil {
		return HomeDocumentDTO{}, err
	}
	if err := tx.Commit(); err != nil {
		return HomeDocumentDTO{}, err
	}
	return s.GetHomeDocument(ctx), nil
}

func (s *PostgresStore) RestoreHomeVersion(ctx context.Context, versionNumber int, userID string) (HomeDocumentDTO, error) {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	tx, err := s.beginTx(ctx)
	if err != nil {
		return HomeDocumentDTO{}, err
	}
	defer func() { _ = tx.Rollback() }()
	item, err := s.getHomeItemTx(ctx, tx)
	if err != nil {
		return HomeDocumentDTO{}, err
	}
	version, err := s.getVersionByNumberTx(ctx, tx, item.ID, versionNumber)
	if err != nil {
		return HomeDocumentDTO{}, err
	}
	now := time.Now().UTC()
	if err := s.updateContentItemTx(ctx, tx, contentItemModel{
		ID:               item.ID,
		Title:            "Homepage",
		Summary:          strPtr(deref(version.Summary, "Homepage")),
		CurrentVersionID: strPtr(version.ID),
		Status:           statusFromPublishedVersion(item.PublishedVersionID),
		UpdatedAt:        now,
	}, "title", "summary", "current_version_id", "status", "updated_at"); err != nil {
		return HomeDocumentDTO{}, err
	}
	if err := tx.Commit(); err != nil {
		return HomeDocumentDTO{}, err
	}
	return s.GetHomeDocument(ctx), nil
}

func (s *PostgresStore) GetHomeVersionByID(ctx context.Context, versionID string) (HomeVersionDTO, error) {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	item, err := s.getHomeItem(ctx, true)
	if err != nil {
		return HomeVersionDTO{}, err
	}
	version, err := s.getVersionByID(ctx, versionID)
	if err != nil {
		return HomeVersionDTO{}, err
	}
	if version.ContentItemID != item.ID {
		return HomeVersionDTO{}, ErrNotFound()
	}
	return HomeVersionDTO{
		ID:                version.ID,
		PageID:            item.ID,
		VersionNumber:     version.VersionNumber,
		Title:             version.Title,
		Data:              decodeMapBody(version.BodyJSON),
		Notices:           []map[string]string{},
		Summary:           cloneOptionalString(version.Summary),
		ChangeDescription: cloneOptionalString(version.ChangeDescription),
		CreatedAt:         version.CreatedAt.UTC().Format(time.RFC3339),
		CreatedBy:         deref(version.CreatedBy, ""),
	}, nil
}

func (s *PostgresStore) CapturePublishedPointerSnapshot() PublishPointerSnapshot {
	ctx, cancel := operationContext(context.Background(), 10*time.Second)
	defer cancel()
	snapshot := PublishPointerSnapshot{
		Posts:    []PublishPointerState{},
		Projects: []PublishPointerState{},
		Home: PublishPointerState{
			ID: homePageSlug,
		},
	}
	postStates, err := s.listPointerStateRows(ctx, "post")
	if err == nil {
		snapshot.Posts = append(snapshot.Posts, postStates...)
	}

	projectStates, err := s.listPointerStateRows(ctx, "project")
	if err == nil {
		snapshot.Projects = append(snapshot.Projects, projectStates...)
	}

	homeItem, homeErr := s.getHomeItem(ctx, true)
	if homeErr == nil {
		snapshot.Home = PublishPointerState{
			ID:                 homeItem.ID,
			CurrentVersionID:   cloneOptionalString(homeItem.CurrentVersionID),
			PublishedVersionID: cloneOptionalString(homeItem.PublishedVersionID),
			PublishedAt:        toRFC3339Ptr(homeItem.PublishedAt),
		}
	}
	sort.Slice(snapshot.Posts, func(i, j int) bool { return snapshot.Posts[i].ID < snapshot.Posts[j].ID })
	sort.Slice(snapshot.Projects, func(i, j int) bool { return snapshot.Projects[i].ID < snapshot.Projects[j].ID })
	return snapshot
}

func (s *PostgresStore) RestorePublishedPointerSnapshot(snapshot PublishPointerSnapshot) error {
	ctx, cancel := operationContext(context.Background(), 15*time.Second)
	defer cancel()
	tx, err := s.beginTx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for _, state := range snapshot.Posts {
		if err := s.updateContentItemByTypeTx(ctx, tx, contentItemModel{
			ID:                 state.ID,
			CurrentVersionID:   cloneOptionalString(state.CurrentVersionID),
			PublishedVersionID: cloneOptionalString(state.PublishedVersionID),
			PublishedAt:        fromRFC3339Ptr(state.PublishedAt),
			Status:             statusFromPublishedVersion(state.PublishedVersionID),
			UpdatedAt:          time.Now().UTC(),
		}, "post", "current_version_id", "published_version_id", "published_at", "status", "updated_at"); err != nil {
			return err
		}
	}

	for _, state := range snapshot.Projects {
		if err := s.updateContentItemByTypeTx(ctx, tx, contentItemModel{
			ID:                 state.ID,
			CurrentVersionID:   cloneOptionalString(state.CurrentVersionID),
			PublishedVersionID: cloneOptionalString(state.PublishedVersionID),
			PublishedAt:        fromRFC3339Ptr(state.PublishedAt),
			Status:             statusFromPublishedVersion(state.PublishedVersionID),
			UpdatedAt:          time.Now().UTC(),
		}, "project", "current_version_id", "published_version_id", "published_at", "status", "updated_at"); err != nil {
			return err
		}
	}

	if strings.TrimSpace(snapshot.Home.ID) != "" {
		if err := s.updateContentItemByTypeTx(ctx, tx, contentItemModel{
			ID:                 snapshot.Home.ID,
			CurrentVersionID:   cloneOptionalString(snapshot.Home.CurrentVersionID),
			PublishedVersionID: cloneOptionalString(snapshot.Home.PublishedVersionID),
			PublishedAt:        fromRFC3339Ptr(snapshot.Home.PublishedAt),
			Status:             statusFromPublishedVersion(snapshot.Home.PublishedVersionID),
			UpdatedAt:          time.Now().UTC(),
		}, "page", "current_version_id", "published_version_id", "published_at", "status", "updated_at"); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *PostgresStore) SyncPublishedContentPointers() error {
	return nil
}

func (s *PostgresStore) getHomeItem(ctx context.Context, includeDraft bool) (contentItemRow, error) {
	tableExpr, tableArgs := s.modelTableExpr("content_items")
	var item contentItemModel
	query := s.db.NewSelect().
		Model(&item).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("id", "type", "owner_id", "slug", "title", "summary", "cover_image", "status", "published_at", "current_version_id", "published_version_id", "created_at", "updated_at").
		Where("type = ?", "page").
		Where("slug = ?", homePageSlug)
	if !includeDraft {
		query = query.Where("status = ?", "published").Where("published_version_id IS NOT NULL")
	}
	if err := query.
		OrderExpr("updated_at DESC").
		Limit(1).
		Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return contentItemRow{}, ErrNotFound()
		}
		return contentItemRow{}, err
	}
	return contentItemRowFromModel(item), nil
}

func (s *PostgresStore) getHomeItemTx(ctx context.Context, tx bun.Tx) (contentItemRow, error) {
	tableExpr, tableArgs := s.modelTableExpr("content_items")
	var item contentItemModel
	if err := tx.NewSelect().
		Model(&item).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("id", "type", "owner_id", "slug", "title", "summary", "cover_image", "status", "published_at", "current_version_id", "published_version_id", "created_at", "updated_at").
		Where("type = ?", "page").
		Where("slug = ?", homePageSlug).
		OrderExpr("updated_at DESC").
		Limit(1).
		For("UPDATE").
		Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return contentItemRow{}, ErrNotFound()
		}
		return contentItemRow{}, err
	}
	return contentItemRowFromModel(item), nil
}

func homeSummary(data map[string]any) string {
	title := "Homepage"
	if data == nil {
		return title
	}
	if sections, ok := data["sections"].([]any); ok {
		for _, entry := range sections {
			section, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			if value, ok := section["title"].(string); ok && strings.TrimSpace(value) != "" {
				return strings.TrimSpace(value)
			}
		}
	}
	return title
}

func decodeMapBody(raw []byte) map[string]any {
	if len(raw) == 0 {
		return map[string]any{}
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err == nil && payload != nil {
		if content, ok := payload["content"]; ok {
			if nested, ok := content.(map[string]any); ok {
				return normalizeHomeData(nested)
			}
		}
		return normalizeHomeData(payload)
	}
	return map[string]any{}
}

func marshalHomeJSON(payload map[string]any) ([]byte, error) {
	if payload == nil {
		return []byte(`{}`), nil
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	if len(encoded) == 0 {
		return []byte(`{}`), nil
	}
	return encoded, nil
}

func statusFromPublishedVersion(versionID *string) string {
	if versionID == nil || strings.TrimSpace(*versionID) == "" {
		return StatusDraft
	}
	return StatusPublished
}

func (c contentItemRow) UpdatedAtPtr() *time.Time {
	value := c.UpdatedAt
	return &value
}
