package store

import (
	"context"
	"strings"
	"time"

	internalid "github.com/hyunbridge/website/backend/internal/id"
	"github.com/uptrace/bun"
)

func (s *PostgresStore) ListTags(ctx context.Context) []TagDTO {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	tableExpr, tableArgs := s.modelTableExpr("content_tags")
	rows := make([]contentTagModel, 0)
	if err := s.db.NewSelect().
		Model(&rows).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("id", "name", "slug").
		OrderExpr("name ASC, slug ASC").
		Scan(ctx); err != nil {
		return []TagDTO{}
	}
	items := make([]TagDTO, 0, len(rows))
	for _, row := range rows {
		items = append(items, TagDTO{ID: row.ID, Name: row.Name, Slug: row.Slug})
	}
	return items
}

func (s *PostgresStore) CreateTag(ctx context.Context, name, slug string) (persistedTag, error) {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	name, err := validateTagName(name)
	if err != nil {
		return persistedTag{}, err
	}
	slug, err = validateSlug(slug)
	if err != nil {
		return persistedTag{}, err
	}
	id := internalid.NewPersistentID()
	item := persistedTag{
		ID:   id,
		Name: name,
		Slug: slug,
	}
	tableExpr, tableArgs := s.modelTableExpr("content_tags")
	row := contentTagModel{
		ID:        item.ID,
		Name:      item.Name,
		Slug:      item.Slug,
		CreatedAt: time.Now().UTC(),
	}
	if _, err := s.db.NewInsert().
		Model(&row).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("id", "name", "slug", "created_at").
		Exec(ctx); err != nil {
		return persistedTag{}, err
	}
	return item, nil
}

func (s *PostgresStore) UpdateTag(ctx context.Context, id, name, slug string) (persistedTag, error) {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	name, err := validateTagName(name)
	if err != nil {
		return persistedTag{}, err
	}
	slug, err = validateSlug(slug)
	if err != nil {
		return persistedTag{}, err
	}
	tableExpr, tableArgs := s.modelTableExpr("content_tags")
	row := contentTagModel{Name: name, Slug: slug}
	commandTag, err := s.db.NewUpdate().
		Model(&row).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("name", "slug").
		Where("id = ?", strings.TrimSpace(id)).
		Exec(ctx)
	if err != nil {
		return persistedTag{}, err
	}
	rowsAffected, err := commandTag.RowsAffected()
	if err != nil {
		return persistedTag{}, err
	}
	if rowsAffected == 0 {
		return persistedTag{}, ErrNotFound()
	}
	return persistedTag{
		ID:   strings.TrimSpace(id),
		Name: name,
		Slug: slug,
	}, nil
}

func (s *PostgresStore) DeleteTag(ctx context.Context, id string) error {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	tableExpr, tableArgs := s.modelTableExpr("content_tags")
	commandTag, err := s.db.NewDelete().
		Model((*contentTagModel)(nil)).
		ModelTableExpr(tableExpr, tableArgs...).
		Where("id = ?", strings.TrimSpace(id)).
		Exec(ctx)
	if err != nil {
		return err
	}
	rowsAffected, err := commandTag.RowsAffected()
	if err != nil {
		return err
	}
	if rowsAffected == 0 {
		return ErrNotFound()
	}
	return nil
}

func (s *PostgresStore) getTagsByContentID(ctx context.Context, contentIDs []string) (map[string][]TagDTO, error) {
	if len(contentIDs) == 0 {
		return map[string][]TagDTO{}, nil
	}
	var rows []struct {
		ContentItemID string `bun:"content_item_id"`
		ID            string `bun:"id"`
		Name          string `bun:"name"`
		Slug          string `bun:"slug"`
	}
	if err := s.db.NewSelect().
		TableExpr("? AS cit", s.tableIdent("content_item_tags")).
		ColumnExpr("cit.content_item_id").
		ColumnExpr("t.id").
		ColumnExpr("t.name").
		ColumnExpr("t.slug").
		Join("JOIN ? AS t ON t.id = cit.tag_id", s.tableIdent("content_tags")).
		Where("cit.content_item_id IN (?)", bun.In(contentIDs)).
		OrderExpr("t.name ASC, t.slug ASC").
		Scan(ctx, &rows); err != nil {
		return nil, err
	}
	grouped := make(map[string][]TagDTO, len(contentIDs))
	for _, row := range rows {
		grouped[row.ContentItemID] = append(grouped[row.ContentItemID], TagDTO{
			ID:   row.ID,
			Name: row.Name,
			Slug: row.Slug,
		})
	}
	return grouped, nil
}

func (s *PostgresStore) getTagsByIDs(ctx context.Context, tagIDs []string) (map[string]TagDTO, error) {
	if len(tagIDs) == 0 {
		return map[string]TagDTO{}, nil
	}
	tableExpr, tableArgs := s.modelTableExpr("content_tags")
	rows := make([]contentTagModel, 0, len(tagIDs))
	if err := s.db.NewSelect().
		Model(&rows).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("id", "name", "slug").
		Where("id IN (?)", bun.In(tagIDs)).
		Scan(ctx); err != nil {
		return nil, err
	}
	result := make(map[string]TagDTO, len(tagIDs))
	for _, row := range rows {
		result[row.ID] = TagDTO{ID: row.ID, Name: row.Name, Slug: row.Slug}
	}
	return result, nil
}

func (s *PostgresStore) replaceContentTags(ctx context.Context, tx bun.Tx, contentItemID string, tagIDs []string) error {
	tableExpr, tableArgs := s.modelTableExpr("content_item_tags")
	if _, err := tx.NewDelete().
		Model((*contentItemTagModel)(nil)).
		ModelTableExpr(tableExpr, tableArgs...).
		Where("content_item_id = ?", contentItemID).
		Exec(ctx); err != nil {
		return err
	}
	if len(tagIDs) == 0 {
		return nil
	}
	rows := make([]contentItemTagModel, 0, len(tagIDs))
	now := time.Now().UTC()
	for _, tagID := range uniqueStrings(tagIDs) {
		if strings.TrimSpace(tagID) == "" {
			continue
		}
		rows = append(rows, contentItemTagModel{
			ContentItemID: contentItemID,
			TagID:         strings.TrimSpace(tagID),
			CreatedAt:     now,
		})
	}
	if len(rows) == 0 {
		return nil
	}
	_, err := tx.NewInsert().
		Model(&rows).
		ModelTableExpr(tableExpr, tableArgs...).
		Column("content_item_id", "tag_id", "created_at").
		Exec(ctx)
	return err
}
