package store

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"strings"
	"time"

	internalid "github.com/hyunbridge/website/backend/internal/id"
	"github.com/uptrace/bun"
)

func (s *PostgresStore) ListPostDTOs(includeDraft bool) []PostDTO {
	return s.ListPostDTOsFiltered(includeDraft, 0, 0, "")
}

func (s *PostgresStore) ListPostDTOsFiltered(includeDraft bool, page int, pageSize int, tagID string) []PostDTO {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	query := `
SELECT id, type, owner_id, slug, title, summary, cover_image, status, published_at, current_version_id, published_version_id, created_at, updated_at
FROM {{content_items}}
WHERE type='post'
`
	args := []any{}
	if !includeDraft {
		query += ` AND status='published' AND published_version_id IS NOT NULL`
	}
	query += ` ORDER BY published_at DESC NULLS LAST, created_at DESC`

	rows, err := s.query(ctx, query, args...)
	if err != nil {
		return []PostDTO{}
	}
	defer rows.Close()

	items := make([]contentItemRow, 0)
	for rows.Next() {
		var item contentItemRow
		if scanErr := rows.Scan(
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
		); scanErr != nil {
			continue
		}
		items = append(items, item)
	}

	if strings.TrimSpace(tagID) != "" {
		filtered := make([]contentItemRow, 0, len(items))
		for _, item := range items {
			tags, tagErr := s.getTagsByContentID(ctx, []string{item.ID})
			if tagErr != nil {
				continue
			}
			matched := false
			for _, tag := range tags[item.ID] {
				if tag.ID == strings.TrimSpace(tagID) {
					matched = true
					break
				}
			}
			if matched {
				filtered = append(filtered, item)
			}
		}
		items = filtered
	}

	dtos, err := s.hydratePosts(ctx, items, includeDraft)
	if err != nil {
		return []PostDTO{}
	}
	return paginatePostsDTO(dtos, page, pageSize)
}

func (s *PostgresStore) GetPostDTOByID(id string) (PostDTO, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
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

func (s *PostgresStore) GetPostDTOBySlug(slug string, includeDraft bool) (PostDTO, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	query := `
SELECT id, type, owner_id, slug, title, summary, cover_image, status, published_at, current_version_id, published_version_id, created_at, updated_at
FROM {{content_items}}
WHERE type='post' AND slug=$1
`
	if !includeDraft {
		query += ` AND status='published' AND published_version_id IS NOT NULL`
	}
	row := s.queryRow(ctx, query, strings.TrimSpace(slug))
	item, err := scanContentItem(row)
	if err != nil {
		return PostDTO{}, err
	}
	dtos, err := s.hydratePosts(ctx, []contentItemRow{item}, includeDraft)
	if err != nil || len(dtos) == 0 {
		if err != nil {
			return PostDTO{}, err
		}
		return PostDTO{}, ErrNotFound()
	}
	return dtos[0], nil
}

func (s *PostgresStore) CreatePost(authorID, title, slug, summary string) (persistedPost, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	now := time.Now().UTC()
	itemID := internalid.NewPersistentID()
	versionID := internalid.NewPersistentID()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return persistedPost{}, err
	}
	defer func() { _ = tx.Rollback() }()

	_, err = s.txExec(ctx, tx, `
INSERT INTO {{content_items}} (
  id, type, owner_id, slug, title, summary, cover_image, status, published_at,
  current_version_id, published_version_id, source, created_at, updated_at
) VALUES ($1,'post',$2,$3,$4,$5,NULL,'draft',NULL,NULL,NULL,'postgres',$6,$7)
`, itemID, normalizeOptionalString(strPtr(authorID)), strings.TrimSpace(slug), strings.TrimSpace(title), strings.TrimSpace(summary), now, now)
	if err != nil {
		return persistedPost{}, err
	}

	_, err = s.txExec(ctx, tx, `
INSERT INTO {{post_contents}} (content_item_id, enable_comments)
VALUES ($1,$2)
`, itemID, true)
	if err != nil {
		return persistedPost{}, err
	}

	initialBody, _ := encodePostSnapshot(postVersionSnapshot{
		Content:        "",
		EnableComments: true,
		TagIDs:         []string{},
	})
	_, err = s.txExec(ctx, tx, `
INSERT INTO {{content_versions}} (
  id, content_item_id, version_number, snapshot_status, body_format, title, summary, body_json, created_by, change_description, created_at
) VALUES ($1,$2,1,'draft','json',$3,$4,$5,$6,$7,$8)
`, versionID, itemID, strings.TrimSpace(title), strings.TrimSpace(summary), initialBody, normalizeOptionalString(strPtr(authorID)), "Initial draft", now)
	if err != nil {
		return persistedPost{}, err
	}

	_, err = s.txExec(ctx, tx, `
UPDATE {{content_items}}
SET current_version_id=$2, published_version_id=NULL, status='draft', published_at=NULL, updated_at=$3
WHERE id=$1
`, itemID, versionID, now)
	if err != nil {
		return persistedPost{}, err
	}
	if err := tx.Commit(); err != nil {
		return persistedPost{}, err
	}
	return persistedPost{
		ID:               itemID,
		CreatedAt:        now.Format(time.RFC3339),
		UpdatedAt:        now.Format(time.RFC3339),
		Title:            strings.TrimSpace(title),
		Slug:             strings.TrimSpace(slug),
		Content:          "",
		AuthorID:         "",
		Summary:          strings.TrimSpace(summary),
		EnableComments:   true,
		CurrentVersionID: &versionID,
		DraftDirty:       false,
	}, nil
}

func (s *PostgresStore) PatchPost(id string, patch PostPatch) (PostDTO, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, nil)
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
		nextTitle = strings.TrimSpace(*patch.Title)
	}
	nextSlug := deref(item.Slug, "")
	if patch.Slug != nil {
		nextSlug = strings.TrimSpace(*patch.Slug)
	}
	nextSummary := deref(item.Summary, "")
	if patch.Summary != nil {
		nextSummary = strings.TrimSpace(*patch.Summary)
	}
	nextCover := cloneOptionalString(item.CoverImage)
	if patch.CoverImage != nil {
		nextCover = normalizeOptionalString(patch.CoverImage)
	}
	nextPublishedAt := toRFC3339Ptr(item.PublishedAt)
	if patch.PublishedAt != nil {
		nextPublishedAt = normalizeOptionalString(patch.PublishedAt)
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
			var nextVersionNumber int
			if err := s.txQueryRow(ctx, tx, `
SELECT COALESCE(MAX(version_number), 0) + 1
FROM {{content_versions}}
WHERE content_item_id=$1
`, item.ID).Scan(&nextVersionNumber); err != nil {
				return PostDTO{}, err
			}
			targetVersionID = internalid.NewPersistentID()
			_, err = s.txExec(ctx, tx, `
INSERT INTO {{content_versions}} (
  id, content_item_id, version_number, snapshot_status, body_format, title, summary, body_json, created_by, change_description, created_at
) VALUES ($1,$2,$3,'draft','json',$4,$5,$6,NULL,NULL,$7)
`, targetVersionID, item.ID, nextVersionNumber, nextTitle, nextSummary, bodyJSON, now)
			if err != nil {
				return PostDTO{}, err
			}
		} else {
			_, err = s.txExec(ctx, tx, `
UPDATE {{content_versions}}
SET title=$2, summary=$3, body_json=$4
WHERE id=$1
`, version.ID, nextTitle, nextSummary, bodyJSON)
			if err != nil {
				return PostDTO{}, err
			}
		}
	}

	now := time.Now().UTC()
	_, err = s.txExec(ctx, tx, `
UPDATE {{content_items}}
SET title=$2, slug=$3, summary=$4, cover_image=$5, current_version_id=$6, status=$7, published_at=$8, updated_at=$9
WHERE id=$1
`, item.ID, nextTitle, nextSlug, nextSummary, nextCover, targetVersionID, statusFromPublishedVersion(item.PublishedVersionID), nextPublishedAtTime, now)
	if err != nil {
		return PostDTO{}, err
	}
	if patch.EnableComments != nil {
		_, err = s.txExec(ctx, tx, `
INSERT INTO {{post_contents}} (content_item_id, enable_comments)
VALUES ($1,$2)
ON CONFLICT (content_item_id)
DO UPDATE SET enable_comments = EXCLUDED.enable_comments
`, item.ID, snapshot.EnableComments)
		if err != nil {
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
	return s.GetPostDTOByID(id)
}

func (s *PostgresStore) DeletePostWithAssets(id string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	assetKeys, err := s.listAssetKeysByContentIDTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	commandTag, err := s.txExec(ctx, tx, `DELETE FROM {{content_items}} WHERE id=$1 AND type='post'`, strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	rowsAffected, err := commandTag.RowsAffected()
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

func (s *PostgresStore) GetPostVersionState(id string) (VersionStateItemDTO, VersionStateVersionDTO, *VersionStateVersionDTO, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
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
				Summary:           cloneOptionalString(currentVersion.Summary),
				BodyMarkdown:      snapshot.Content,
				ChangeDescription: cloneOptionalString(currentVersion.ChangeDescription),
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
			Summary:           cloneOptionalString(latest.Summary),
			BodyMarkdown:      snapshot.Content,
			ChangeDescription: cloneOptionalString(latest.ChangeDescription),
		}
	}
	if strings.TrimSpace(current.ID) == "" {
		current = VersionStateVersionDTO{
			ID:            deref(item.CurrentVersionID, ""),
			Title:         item.Title,
			Summary:       cloneOptionalString(item.Summary),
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
			Summary:            cloneOptionalString(item.Summary),
			CurrentVersionID:   cloneOptionalString(item.CurrentVersionID),
			PublishedVersionID: cloneOptionalString(item.PublishedVersionID),
			Status:             status,
		},
		current,
		latestDTO,
		nil
}

func (s *PostgresStore) UpdatePostVersion(versionID string, title string, summary string, content string, actorID string, changeDescription *string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()

	normalizedVersionID := strings.TrimSpace(versionID)
	var itemID string
	err = s.txQueryRow(ctx, tx, `
SELECT id
FROM {{content_items}}
WHERE type='post' AND current_version_id=$1
FOR UPDATE
`, normalizedVersionID).Scan(&itemID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrNotFound()
		}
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

	_ = actorID
	snapshot := decodePostSnapshot(version.BodyJSON)
	snapshot.Content = content
	bodyJSON, err := encodePostSnapshot(snapshot)
	if err != nil {
		return "", err
	}
	_, err = s.txExec(ctx, tx, `
UPDATE {{content_versions}}
SET title=$2, summary=$3, body_json=$4, change_description=$5
WHERE id=$1
`, normalizedVersionID, strings.TrimSpace(title), strings.TrimSpace(summary), bodyJSON, normalizeOptionalString(changeDescription))
	if err != nil {
		return "", err
	}

	now := time.Now().UTC()
	_, err = s.txExec(ctx, tx, `
UPDATE {{content_items}}
SET title=$2, summary=$3, status=$4, updated_at=$5
WHERE id=$1
`, item.ID, strings.TrimSpace(title), strings.TrimSpace(summary), statusFromPublishedVersion(item.PublishedVersionID), now)
	if err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return normalizedVersionID, nil
}

func (s *PostgresStore) CreatePostVersion(postID string, title string, summary string, content string, actorID string, changeDescription *string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, nil)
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

func (s *PostgresStore) SetPostCurrentVersion(postID, versionID, title, summary string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, nil)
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

func (s *PostgresStore) PublishPostCurrentVersion(postID, userID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, nil)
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
	_, err = s.txExec(ctx, tx, `
UPDATE {{content_items}}
SET title=$2, summary=$3, cover_image=$4, published_version_id=$5, status='published', published_at=$6, updated_at=$6
WHERE id=$1
`, item.ID, titleValue, summaryValue, snapshot.CoverImage, currentVersionID, now)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *PostgresStore) UnpublishPost(postID, userID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	item, err := s.getPostItemByIDTx(ctx, tx, postID)
	if err != nil {
		return err
	}

	_ = userID
	now := time.Now().UTC()
	_, err = s.txExec(ctx, tx, `
UPDATE {{content_items}}
SET published_version_id=NULL, status='draft', published_at=NULL, updated_at=$2
WHERE id=$1
`, item.ID, now)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *PostgresStore) ListPostVersions(postID string) ([]PostVersionDTO, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	item, err := s.getPostItemByID(ctx, postID)
	if err != nil {
		return nil, err
	}
	rows, err := s.query(ctx, `
SELECT id, content_item_id, version_number, title, summary, body_json, change_description, created_at, created_by
FROM {{content_versions}}
WHERE content_item_id=$1
ORDER BY version_number DESC
`, item.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	versions := make([]PostVersionDTO, 0)
	for rows.Next() {
		var version versionRow
		if scanErr := rows.Scan(
			&version.ID,
			&version.ContentItemID,
			&version.VersionNumber,
			&version.Title,
			&version.Summary,
			&version.BodyJSON,
			&version.ChangeDescription,
			&version.CreatedAt,
			&version.CreatedBy,
		); scanErr != nil {
			continue
		}
		snapshot := decodePostSnapshot(version.BodyJSON)
		tags := []TagDTO{}
		if len(snapshot.TagIDs) > 0 {
			if tagsByID, tagErr := s.getTagsByIDs(ctx, snapshot.TagIDs); tagErr == nil {
				for _, tagID := range snapshot.TagIDs {
					if tag, ok := tagsByID[tagID]; ok {
						tags = append(tags, tag)
					}
				}
			}
		}
		versions = append(versions, PostVersionDTO{
			ID:                version.ID,
			VersionNumber:     version.VersionNumber,
			PostID:            item.ID,
			Title:             version.Title,
			Slug:              deref(item.Slug, ""),
			Content:           snapshot.Content,
			Summary:           deref(version.Summary, ""),
			PublishedAt:       cloneOptionalString(snapshot.PublishedAt),
			CoverImage:        cloneOptionalString(snapshot.CoverImage),
			EnableComments:    snapshot.EnableComments,
			Tags:              tags,
			ChangeDescription: cloneOptionalString(version.ChangeDescription),
			CreatedAt:         version.CreatedAt.UTC().Format(time.RFC3339),
			CreatedBy:         deref(version.CreatedBy, ""),
		})
	}
	return versions, nil
}

func (s *PostgresStore) GetPostVersionByID(versionID string) (PostVersionDTO, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	version, err := s.getVersionByID(ctx, versionID)
	if err != nil {
		return PostVersionDTO{}, err
	}
	item, err := s.getPostItemByID(ctx, version.ContentItemID)
	if err != nil {
		return PostVersionDTO{}, err
	}
	versions, err := s.ListPostVersions(item.ID)
	if err != nil {
		return PostVersionDTO{}, err
	}
	for _, candidate := range versions {
		if candidate.ID == version.ID {
			return candidate, nil
		}
	}
	return PostVersionDTO{}, ErrNotFound()
}

func (s *PostgresStore) GetPublishedPostVersionByID(versionID string) (PostVersionDTO, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var itemID string
	err := s.queryRow(ctx, `
SELECT id
FROM {{content_items}}
WHERE type='post' AND status='published' AND published_version_id=$1
`, strings.TrimSpace(versionID)).Scan(&itemID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return PostVersionDTO{}, ErrNotFound()
		}
		return PostVersionDTO{}, err
	}
	return s.GetPostVersionByID(versionID)
}

func (s *PostgresStore) RestorePostVersion(postID string, versionNumber int, userID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, nil)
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
	row := s.queryRow(ctx, `
SELECT id, type, owner_id, slug, title, summary, cover_image, status, published_at, current_version_id, published_version_id, created_at, updated_at
FROM {{content_items}}
WHERE id=$1 AND type='post'
`, strings.TrimSpace(id))
	return scanContentItem(row)
}

func (s *PostgresStore) getPostItemByIDTx(ctx context.Context, tx bun.Tx, id string) (contentItemRow, error) {
	row := s.txQueryRow(ctx, tx, `
SELECT id, type, owner_id, slug, title, summary, cover_image, status, published_at, current_version_id, published_version_id, created_at, updated_at
FROM {{content_items}}
WHERE id=$1 AND type='post'
FOR UPDATE
`, strings.TrimSpace(id))
	return scanContentItem(row)
}

func (s *PostgresStore) hydratePosts(ctx context.Context, items []contentItemRow, includeDraft bool) ([]PostDTO, error) {
	if len(items) == 0 {
		return []PostDTO{}, nil
	}
	contentIDs := make([]string, 0, len(items))
	for _, item := range items {
		contentIDs = append(contentIDs, item.ID)
	}
	tagMap, _ := s.getTagsByContentID(ctx, contentIDs)
	postSettings := make(map[string]bool, len(items))
	setRows, err := s.query(ctx, `
SELECT content_item_id, enable_comments
FROM {{post_contents}}
WHERE content_item_id = ANY($1)
`, contentIDs)
	if err == nil {
		defer setRows.Close()
		for setRows.Next() {
			var contentID string
			var enableComments bool
			if scanErr := setRows.Scan(&contentID, &enableComments); scanErr != nil {
				continue
			}
			postSettings[contentID] = enableComments
		}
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
		version, versionErr := s.getVersionByID(ctx, versionID)
		if versionErr != nil {
			continue
		}
		snapshot := decodePostSnapshot(version.BodyJSON)
		tags := []TagDTO{}
		if includeDraft {
			tags = tagMap[item.ID]
		}
		if len(snapshot.TagIDs) > 0 {
			tagsByID, tagErr := s.getTagsByIDs(ctx, snapshot.TagIDs)
			if tagErr == nil {
				ordered := make([]TagDTO, 0, len(snapshot.TagIDs))
				for _, tagID := range snapshot.TagIDs {
					if tag, ok := tagsByID[tagID]; ok {
						ordered = append(ordered, tag)
					}
				}
				tags = ordered
			}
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
		coverImage := cloneOptionalString(item.CoverImage)
		if !includeDraft {
			coverImage = cloneOptionalString(snapshot.CoverImage)
			currentVersionID := strings.TrimSpace(deref(item.CurrentVersionID, ""))
			publishedVersionID := strings.TrimSpace(deref(item.PublishedVersionID, ""))
			if coverImage == nil && currentVersionID != "" && currentVersionID == publishedVersionID {
				coverImage = cloneOptionalString(item.CoverImage)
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
			Author:         s.authorDTO(),
		})
	}
	return result, nil
}

func (s *PostgresStore) createPostVersionTx(ctx context.Context, tx bun.Tx, postID string, title string, summary string, content string, actorID string, changeDescription *string) (string, error) {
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
	snapshot.CoverImage = cloneOptionalString(item.CoverImage)
	snapshot.PublishedAt = toRFC3339Ptr(item.PublishedAt)
	currentTagIDs, tagErr := s.listTagIDsForContentTx(ctx, tx, item.ID)
	if tagErr == nil {
		snapshot.TagIDs = currentTagIDs
	}
	enableComments := true
	if postContentErr := s.txQueryRow(ctx, tx, `SELECT enable_comments FROM {{post_contents}} WHERE content_item_id=$1`, item.ID).Scan(&enableComments); postContentErr == nil {
		snapshot.EnableComments = enableComments
	}
	bodyJSON, err := encodePostSnapshot(snapshot)
	if err != nil {
		return "", err
	}
	var nextVersionNumber int
	if err := s.txQueryRow(ctx, tx, `
SELECT COALESCE(MAX(version_number), 0) + 1
FROM {{content_versions}}
WHERE content_item_id=$1
`, item.ID).Scan(&nextVersionNumber); err != nil {
		return "", err
	}
	versionID := internalid.NewPersistentID()
	now := time.Now().UTC()
	_, err = s.txExec(ctx, tx, `
INSERT INTO {{content_versions}} (
  id, content_item_id, version_number, snapshot_status, body_format, title, summary, body_json, created_by, change_description, created_at
) VALUES ($1,$2,$3,'draft','json',$4,$5,$6,$7,$8,$9)
`, versionID, item.ID, nextVersionNumber, strings.TrimSpace(title), strings.TrimSpace(summary), bodyJSON, normalizeOptionalString(strPtr(actorID)), normalizeOptionalString(changeDescription), now)
	if err != nil {
		return "", err
	}
	_, err = s.txExec(ctx, tx, `
UPDATE {{content_items}}
SET title=$2, summary=$3, current_version_id=$4, status=$5, updated_at=$6
WHERE id=$1
`, item.ID, strings.TrimSpace(title), strings.TrimSpace(summary), versionID, statusFromPublishedVersion(item.PublishedVersionID), now)
	if err != nil {
		return "", err
	}
	return versionID, nil
}

func (s *PostgresStore) applyPostVersionSnapshotTx(ctx context.Context, tx bun.Tx, item contentItemRow, version versionRow, title string, summary string) error {
	snapshot := decodePostSnapshot(version.BodyJSON)
	now := time.Now().UTC()
	_, err := s.txExec(ctx, tx, `
UPDATE {{content_items}}
SET title=$2, summary=$3, current_version_id=$4, status=$5, cover_image=$6, updated_at=$7
WHERE id=$1
`, item.ID, strings.TrimSpace(title), strings.TrimSpace(summary), version.ID, statusFromPublishedVersion(item.PublishedVersionID), snapshot.CoverImage, now)
	if err != nil {
		return err
	}
	_, err = s.txExec(ctx, tx, `
INSERT INTO {{post_contents}} (content_item_id, enable_comments)
VALUES ($1,$2)
ON CONFLICT (content_item_id)
DO UPDATE SET enable_comments = EXCLUDED.enable_comments
`, item.ID, snapshot.EnableComments)
	if err != nil {
		return err
	}
	if err := s.replaceContentTags(ctx, tx, item.ID, snapshot.TagIDs); err != nil {
		return err
	}
	return nil
}

func (s *PostgresStore) getVersionByID(ctx context.Context, versionID string) (versionRow, error) {
	row := s.queryRow(ctx, `
SELECT id, content_item_id, version_number, title, summary, body_json, change_description, created_at, created_by
FROM {{content_versions}}
WHERE id=$1
`, strings.TrimSpace(versionID))
	return scanVersionRow(row)
}

func (s *PostgresStore) getVersionByIDTx(ctx context.Context, tx bun.Tx, versionID string) (versionRow, error) {
	row := s.txQueryRow(ctx, tx, `
SELECT id, content_item_id, version_number, title, summary, body_json, change_description, created_at, created_by
FROM {{content_versions}}
WHERE id=$1
`, strings.TrimSpace(versionID))
	return scanVersionRow(row)
}

func (s *PostgresStore) getLatestVersionByContentID(ctx context.Context, contentItemID string) (versionRow, error) {
	row := s.queryRow(ctx, `
SELECT id, content_item_id, version_number, title, summary, body_json, change_description, created_at, created_by
FROM {{content_versions}}
WHERE content_item_id=$1
ORDER BY version_number DESC
LIMIT 1
`, strings.TrimSpace(contentItemID))
	return scanVersionRow(row)
}

func (s *PostgresStore) getVersionByNumberTx(ctx context.Context, tx bun.Tx, contentItemID string, versionNumber int) (versionRow, error) {
	row := s.txQueryRow(ctx, tx, `
SELECT id, content_item_id, version_number, title, summary, body_json, change_description, created_at, created_by
FROM {{content_versions}}
WHERE content_item_id=$1 AND version_number=$2
LIMIT 1
`, strings.TrimSpace(contentItemID), versionNumber)
	return scanVersionRow(row)
}

func (s *PostgresStore) listTagIDsForContentTx(ctx context.Context, tx bun.Tx, contentItemID string) ([]string, error) {
	rows, err := s.txQuery(ctx, tx, `
SELECT tag_id
FROM {{content_item_tags}}
WHERE content_item_id=$1
ORDER BY created_at ASC
`, contentItemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tagIDs := make([]string, 0)
	for rows.Next() {
		var tagID string
		if scanErr := rows.Scan(&tagID); scanErr != nil {
			continue
		}
		tagIDs = append(tagIDs, tagID)
	}
	return tagIDs, nil
}

func paginatePostsDTO(posts []PostDTO, page int, pageSize int) []PostDTO {
	if len(posts) == 0 {
		return []PostDTO{}
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = len(posts)
	}
	start := (page - 1) * pageSize
	if start >= len(posts) {
		return []PostDTO{}
	}
	end := start + pageSize
	if end > len(posts) {
		end = len(posts)
	}
	return append([]PostDTO{}, posts[start:end]...)
}

func (s *PostgresStore) authorDTO() AuthorDTO {
	profile := s.GetAdminProfile()
	return AuthorDTO{
		FullName:  displayName(profile),
		AvatarURL: cloneOptionalString(profile.AvatarURL),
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

func sortPostVersionsByNumber(versions []PostVersionDTO) {
	sort.Slice(versions, func(i, j int) bool {
		return versions[i].VersionNumber > versions[j].VersionNumber
	})
}
