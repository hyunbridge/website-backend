package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	internalid "github.com/hyunbridge/website/backend/internal/id"
	"github.com/uptrace/bun"
)

func (s *PostgresStore) ListTags(ctx context.Context) []TagDTO {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	rows, err := s.query(ctx, `SELECT id, name, slug FROM {{content_tags}} ORDER BY name ASC, slug ASC`)
	if err != nil {
		return []TagDTO{}
	}
	defer rows.Close()

	items := make([]TagDTO, 0)
	for rows.Next() {
		var item TagDTO
		if scanErr := rows.Scan(&item.ID, &item.Name, &item.Slug); scanErr != nil {
			return []TagDTO{}
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return []TagDTO{}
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
	_, err = s.exec(ctx, `
INSERT INTO {{content_tags}} (id, name, slug, created_at)
VALUES ($1,$2,$3,$4)
`, item.ID, item.Name, item.Slug, time.Now().UTC())
	if err != nil {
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
	commandTag, err := s.exec(ctx, `
UPDATE {{content_tags}}
SET name=$2, slug=$3
WHERE id=$1
`, strings.TrimSpace(id), name, slug)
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
	commandTag, err := s.exec(ctx, `DELETE FROM {{content_tags}} WHERE id=$1`, strings.TrimSpace(id))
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
	rows, err := s.query(ctx, `
SELECT cit.content_item_id, t.id, t.name, t.slug
FROM {{content_item_tags}} cit
JOIN {{content_tags}} t ON t.id = cit.tag_id
WHERE cit.content_item_id = ANY($1)
ORDER BY t.name ASC, t.slug ASC
`, contentIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	grouped := make(map[string][]TagDTO, len(contentIDs))
	for rows.Next() {
		var contentID string
		var tag TagDTO
		if scanErr := rows.Scan(&contentID, &tag.ID, &tag.Name, &tag.Slug); scanErr != nil {
			return nil, scanErr
		}
		grouped[contentID] = append(grouped[contentID], tag)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return grouped, nil
}

func (s *PostgresStore) getTagsByIDs(ctx context.Context, tagIDs []string) (map[string]TagDTO, error) {
	if len(tagIDs) == 0 {
		return map[string]TagDTO{}, nil
	}
	rows, err := s.query(ctx, `
SELECT id, name, slug
FROM {{content_tags}}
WHERE id = ANY($1)
`, tagIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make(map[string]TagDTO, len(tagIDs))
	for rows.Next() {
		var tag TagDTO
		if scanErr := rows.Scan(&tag.ID, &tag.Name, &tag.Slug); scanErr != nil {
			return nil, scanErr
		}
		result[tag.ID] = tag
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

func (s *PostgresStore) replaceContentTags(ctx context.Context, tx bun.Tx, contentItemID string, tagIDs []string) error {
	if _, err := s.txExec(ctx, tx, `DELETE FROM {{content_item_tags}} WHERE content_item_id=$1`, contentItemID); err != nil {
		return err
	}
	if len(tagIDs) == 0 {
		return nil
	}
	for _, tagID := range uniqueStrings(tagIDs) {
		if strings.TrimSpace(tagID) == "" {
			continue
		}
		if _, err := s.txExec(ctx, tx, `
INSERT INTO {{content_item_tags}} (content_item_id, tag_id, created_at)
VALUES ($1,$2,$3)
`, contentItemID, strings.TrimSpace(tagID), time.Now().UTC()); err != nil {
			return err
		}
	}
	return nil
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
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

func scanContentItem(row rowScanner) (contentItemRow, error) {
	var item contentItemRow
	if err := row.Scan(
		&item.ID,
		&item.Type,
		&item.OwnerID,
		&item.Slug,
		&item.Title,
		&item.Summary,
		&item.CoverImage,
		&item.Status,
		&item.PublishedAt,
		&item.CurrentVersionID,
		&item.PublishedVersionID,
		&item.CreatedAt,
		&item.UpdatedAt,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return contentItemRow{}, ErrNotFound()
		}
		return contentItemRow{}, err
	}
	return item, nil
}

func scanVersionRow(row rowScanner) (versionRow, error) {
	var version versionRow
	if err := row.Scan(
		&version.ID,
		&version.ContentItemID,
		&version.VersionNumber,
		&version.Title,
		&version.Summary,
		&version.BodyJSON,
		&version.ChangeDescription,
		&version.CreatedAt,
		&version.CreatedBy,
	); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return versionRow{}, ErrNotFound()
		}
		return versionRow{}, err
	}
	return version, nil
}
