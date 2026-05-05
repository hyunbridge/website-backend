package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/uptrace/bun"
)

func (s *PostgresStore) insertContentItemTx(ctx context.Context, tx bun.Tx, item contentItemModel) error {
	tableExpr, tableArgs := s.modelTableExpr("content_items")
	_, err := tx.NewInsert().
		Model(&item).
		ModelTableExpr(tableExpr, tableArgs...).
		Column(
			"id",
			"type",
			"owner_id",
			"slug",
			"title",
			"summary",
			"cover_image",
			"status",
			"published_at",
			"current_version_id",
			"published_version_id",
			"source",
			"created_at",
			"updated_at",
		).
		Exec(ctx)
	return err
}

func (s *PostgresStore) updateContentItemTx(ctx context.Context, tx bun.Tx, item contentItemModel, columns ...string) error {
	return s.updateContentItemByTypeTx(ctx, tx, item, "", columns...)
}

func (s *PostgresStore) updateContentItemByTypeTx(ctx context.Context, tx bun.Tx, item contentItemModel, contentType string, columns ...string) error {
	tableExpr, tableArgs := s.modelTableExpr("content_items")
	query := tx.NewUpdate().
		Model(&item).
		ModelTableExpr(tableExpr, tableArgs...).
		Column(columns...).
		Where("id = ?", strings.TrimSpace(item.ID))
	if strings.TrimSpace(contentType) != "" {
		query = query.Where("type = ?", strings.TrimSpace(contentType))
	}
	_, err := query.Exec(ctx)
	return err
}

func (s *PostgresStore) deleteContentItemByTypeTx(ctx context.Context, tx bun.Tx, id string, contentType string) (int64, error) {
	tableExpr, tableArgs := s.modelTableExpr("content_items")
	result, err := tx.NewDelete().
		Model((*contentItemModel)(nil)).
		ModelTableExpr(tableExpr, tableArgs...).
		Where("id = ?", strings.TrimSpace(id)).
		Where("type = ?", strings.TrimSpace(contentType)).
		Exec(ctx)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (s *PostgresStore) insertContentVersionTx(ctx context.Context, tx bun.Tx, version contentVersionModel) error {
	tableExpr, tableArgs := s.modelTableExpr("content_versions")
	_, err := tx.NewInsert().
		Model(&version).
		ModelTableExpr(tableExpr, tableArgs...).
		Column(
			"id",
			"content_item_id",
			"version_number",
			"snapshot_status",
			"body_format",
			"title",
			"summary",
			"body_json",
			"created_by",
			"change_description",
			"created_at",
		).
		Exec(ctx)
	return err
}

func (s *PostgresStore) updateContentVersionTx(ctx context.Context, tx bun.Tx, version contentVersionModel, columns ...string) error {
	tableExpr, tableArgs := s.modelTableExpr("content_versions")
	_, err := tx.NewUpdate().
		Model(&version).
		ModelTableExpr(tableExpr, tableArgs...).
		Column(columns...).
		Where("id = ?", strings.TrimSpace(version.ID)).
		Exec(ctx)
	return err
}

func (s *PostgresStore) nextVersionNumberTx(ctx context.Context, tx bun.Tx, contentItemID string) (int, error) {
	tableExpr, tableArgs := s.modelTableExpr("content_versions")
	var nextVersionNumber int
	err := tx.NewSelect().
		Model((*contentVersionModel)(nil)).
		ModelTableExpr(tableExpr, tableArgs...).
		ColumnExpr("COALESCE(MAX(version_number), 0) + 1").
		Where("content_item_id = ?", strings.TrimSpace(contentItemID)).
		Scan(ctx, &nextVersionNumber)
	return nextVersionNumber, err
}

func (s *PostgresStore) listVersionRowsByContentID(ctx context.Context, contentItemID string) ([]versionRow, error) {
	tableExpr, tableArgs := s.modelTableExpr("content_versions")
	rows := make([]contentVersionModel, 0)
	if err := s.db.NewSelect().
		Model(&rows).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("id", "content_item_id", "version_number", "title", "summary", "body_json", "change_description", "created_at", "created_by").
		Where("content_item_id = ?", strings.TrimSpace(contentItemID)).
		OrderExpr("version_number DESC").
		Scan(ctx); err != nil {
		return nil, err
	}

	versions := make([]versionRow, 0, len(rows))
	for _, row := range rows {
		versions = append(versions, versionRowFromModel(row))
	}
	return versions, nil
}

func (s *PostgresStore) getVersionByID(ctx context.Context, versionID string) (versionRow, error) {
	tableExpr, tableArgs := s.modelTableExpr("content_versions")
	var version contentVersionModel
	if err := s.db.NewSelect().
		Model(&version).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("id", "content_item_id", "version_number", "title", "summary", "body_json", "change_description", "created_at", "created_by").
		Where("id = ?", strings.TrimSpace(versionID)).
		Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return versionRow{}, ErrNotFound()
		}
		return versionRow{}, err
	}
	return versionRowFromModel(version), nil
}

func (s *PostgresStore) getVersionsByIDs(ctx context.Context, versionIDs []string) (map[string]versionRow, error) {
	versionIDs = uniqueStrings(versionIDs)
	if len(versionIDs) == 0 {
		return map[string]versionRow{}, nil
	}
	tableExpr, tableArgs := s.modelTableExpr("content_versions")
	rows := make([]contentVersionModel, 0, len(versionIDs))
	if err := s.db.NewSelect().
		Model(&rows).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("id", "content_item_id", "version_number", "title", "summary", "body_json", "change_description", "created_at", "created_by").
		Where("id IN (?)", bun.In(versionIDs)).
		Scan(ctx); err != nil {
		return nil, err
	}
	result := make(map[string]versionRow, len(versionIDs))
	for _, row := range rows {
		version := versionRowFromModel(row)
		result[version.ID] = version
	}
	return result, nil
}

func (s *PostgresStore) getVersionByIDTx(ctx context.Context, tx bun.Tx, versionID string) (versionRow, error) {
	tableExpr, tableArgs := s.modelTableExpr("content_versions")
	var version contentVersionModel
	if err := tx.NewSelect().
		Model(&version).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("id", "content_item_id", "version_number", "title", "summary", "body_json", "change_description", "created_at", "created_by").
		Where("id = ?", strings.TrimSpace(versionID)).
		Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return versionRow{}, ErrNotFound()
		}
		return versionRow{}, err
	}
	return versionRowFromModel(version), nil
}

func (s *PostgresStore) getLatestVersionByContentID(ctx context.Context, contentItemID string) (versionRow, error) {
	tableExpr, tableArgs := s.modelTableExpr("content_versions")
	var version contentVersionModel
	if err := s.db.NewSelect().
		Model(&version).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("id", "content_item_id", "version_number", "title", "summary", "body_json", "change_description", "created_at", "created_by").
		Where("content_item_id = ?", strings.TrimSpace(contentItemID)).
		OrderExpr("version_number DESC").
		Limit(1).
		Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return versionRow{}, ErrNotFound()
		}
		return versionRow{}, err
	}
	return versionRowFromModel(version), nil
}

func (s *PostgresStore) getVersionByNumberTx(ctx context.Context, tx bun.Tx, contentItemID string, versionNumber int) (versionRow, error) {
	tableExpr, tableArgs := s.modelTableExpr("content_versions")
	var version contentVersionModel
	if err := tx.NewSelect().
		Model(&version).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("id", "content_item_id", "version_number", "title", "summary", "body_json", "change_description", "created_at", "created_by").
		Where("content_item_id = ?", strings.TrimSpace(contentItemID)).
		Where("version_number = ?", versionNumber).
		Limit(1).
		Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return versionRow{}, ErrNotFound()
		}
		return versionRow{}, err
	}
	return versionRowFromModel(version), nil
}

func (s *PostgresStore) listTagIDsForContentTx(ctx context.Context, tx bun.Tx, contentItemID string) ([]string, error) {
	tableExpr, tableArgs := s.modelTableExpr("content_item_tags")
	rows := make([]contentItemTagModel, 0)
	if err := tx.NewSelect().
		Model(&rows).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("tag_id").
		Where("content_item_id = ?", strings.TrimSpace(contentItemID)).
		OrderExpr("created_at ASC").
		Scan(ctx); err != nil {
		return nil, err
	}
	tagIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		tagIDs = append(tagIDs, row.TagID)
	}
	return tagIDs, nil
}

func (s *PostgresStore) findItemIDByCurrentVersionTx(ctx context.Context, tx bun.Tx, contentType string, versionID string) (string, error) {
	tableExpr, tableArgs := s.modelTableExpr("content_items")
	var item contentItemModel
	if err := tx.NewSelect().
		Model(&item).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("id").
		Where("type = ?", strings.TrimSpace(contentType)).
		Where("current_version_id = ?", strings.TrimSpace(versionID)).
		For("UPDATE").
		Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrNotFound()
		}
		return "", err
	}
	return item.ID, nil
}

func (s *PostgresStore) publishedItemExistsByVersion(ctx context.Context, contentType string, versionID string) (bool, error) {
	tableExpr, tableArgs := s.modelTableExpr("content_items")
	return s.db.NewSelect().
		Model((*contentItemModel)(nil)).
		ModelTableExpr(tableExpr, tableArgs...).
		Where("type = ?", strings.TrimSpace(contentType)).
		Where("status = ?", "published").
		Where("published_version_id = ?", strings.TrimSpace(versionID)).
		Exists(ctx)
}

func (s *PostgresStore) upsertPostContentTx(ctx context.Context, tx bun.Tx, contentItemID string, enableComments bool) error {
	tableExpr, tableArgs := s.modelTableExpr("post_contents")
	row := postContentModel{
		ContentItemID:  strings.TrimSpace(contentItemID),
		EnableComments: enableComments,
	}
	_, err := tx.NewInsert().
		Model(&row).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("content_item_id", "enable_comments").
		On("CONFLICT (content_item_id) DO UPDATE").
		Set("enable_comments = EXCLUDED.enable_comments").
		Exec(ctx)
	return err
}

func (s *PostgresStore) getPostContentEnableCommentsTx(ctx context.Context, tx bun.Tx, contentItemID string) (bool, bool, error) {
	tableExpr, tableArgs := s.modelTableExpr("post_contents")
	var row postContentModel
	if err := tx.NewSelect().
		Model(&row).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("enable_comments").
		Where("content_item_id = ?", strings.TrimSpace(contentItemID)).
		Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, false, nil
		}
		return false, false, err
	}
	return row.EnableComments, true, nil
}

func (s *PostgresStore) upsertProjectContentTx(ctx context.Context, tx bun.Tx, contentItemID string, sortOrder int, links any) error {
	linksJSON, err := marshalProjectContentLinks(links)
	if err != nil {
		return err
	}
	tableExpr, tableArgs := s.modelTableExpr("project_contents")
	row := projectContentModel{
		ContentItemID: strings.TrimSpace(contentItemID),
		SortOrder:     sortOrder,
		Links:         linksJSON,
	}
	_, err = tx.NewInsert().
		Model(&row).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("content_item_id", "sort_order", "links").
		On("CONFLICT (content_item_id) DO UPDATE").
		Set("sort_order = EXCLUDED.sort_order").
		Set("links = EXCLUDED.links").
		Exec(ctx)
	return err
}

func marshalProjectContentLinks(links any) ([]byte, error) {
	switch typed := links.(type) {
	case nil:
		return []byte(`[]`), nil
	case []byte:
		if len(typed) == 0 {
			return []byte(`[]`), nil
		}
		return typed, nil
	case string:
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return []byte(`[]`), nil
		}
		return []byte(trimmed), nil
	default:
		encoded, err := json.Marshal(typed)
		if err != nil {
			return nil, err
		}
		if len(encoded) == 0 {
			return []byte(`[]`), nil
		}
		return encoded, nil
	}
}

func (s *PostgresStore) getProjectSortOrderTx(ctx context.Context, tx bun.Tx, contentItemID string) (int, bool, error) {
	tableExpr, tableArgs := s.modelTableExpr("project_contents")
	var row projectContentModel
	if err := tx.NewSelect().
		Model(&row).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("sort_order").
		Where("content_item_id = ?", strings.TrimSpace(contentItemID)).
		Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, false, nil
		}
		return 0, false, err
	}
	return row.SortOrder, true, nil
}

func (s *PostgresStore) upsertPageContentTx(ctx context.Context, tx bun.Tx, contentItemID string) error {
	tableExpr, tableArgs := s.modelTableExpr("page_contents")
	row := pageContentModel{
		ContentItemID: strings.TrimSpace(contentItemID),
		IsSingleton:   true,
	}
	_, err := tx.NewInsert().
		Model(&row).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("content_item_id", "is_singleton").
		On("CONFLICT (content_item_id) DO NOTHING").
		Exec(ctx)
	return err
}

func (s *PostgresStore) listPointerStateRows(ctx context.Context, contentType string) ([]PublishPointerState, error) {
	tableExpr, tableArgs := s.modelTableExpr("content_items")
	rows := make([]contentItemModel, 0)
	if err := s.db.NewSelect().
		Model(&rows).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("id", "current_version_id", "published_version_id", "published_at").
		Where("type = ?", strings.TrimSpace(contentType)).
		Scan(ctx); err != nil {
		return nil, err
	}

	states := make([]PublishPointerState, 0, len(rows))
	for _, row := range rows {
		states = append(states, PublishPointerState{
			ID:                 row.ID,
			CurrentVersionID:   cloneOptionalString(row.CurrentVersionID),
			PublishedVersionID: cloneOptionalString(row.PublishedVersionID),
			PublishedAt:        toRFC3339Ptr(row.PublishedAt),
		})
	}
	return states, nil
}
