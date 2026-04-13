package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"sort"
	"strings"
	"time"

	internalid "github.com/hyunbridge/website/backend/internal/id"
	"github.com/uptrace/bun"
)

func (s *PostgresStore) ListProjectDTOs(includeDraft bool) []ProjectDTO {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	query := `
SELECT id, type, owner_id, slug, title, summary, cover_image, status, published_at, current_version_id, published_version_id, created_at, updated_at
FROM {{content_items}}
WHERE type='project'
`
	if !includeDraft {
		query += ` AND status='published' AND published_version_id IS NOT NULL`
	}
	query += ` ORDER BY published_at DESC NULLS LAST, created_at DESC`
	rows, err := s.query(ctx, query)
	if err != nil {
		return []ProjectDTO{}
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
	dtos, err := s.hydrateProjects(ctx, items, includeDraft)
	if err != nil {
		return []ProjectDTO{}
	}
	sort.Slice(dtos, func(i, j int) bool {
		if dtos[i].SortOrder != dtos[j].SortOrder {
			return dtos[i].SortOrder < dtos[j].SortOrder
		}
		return dtos[i].CreatedAt > dtos[j].CreatedAt
	})
	return dtos
}

func (s *PostgresStore) GetProjectDTOByID(id string) (ProjectDTO, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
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

func (s *PostgresStore) GetProjectDTOBySlug(slug string, includeDraft bool) (ProjectDTO, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	query := `
SELECT id, type, owner_id, slug, title, summary, cover_image, status, published_at, current_version_id, published_version_id, created_at, updated_at
FROM {{content_items}}
WHERE type='project' AND slug=$1
`
	if !includeDraft {
		query += ` AND status='published' AND published_version_id IS NOT NULL`
	}
	item, err := scanContentItem(s.queryRow(ctx, query, strings.TrimSpace(slug)))
	if err != nil {
		return ProjectDTO{}, err
	}
	dtos, err := s.hydrateProjects(ctx, []contentItemRow{item}, includeDraft)
	if err != nil || len(dtos) == 0 {
		if err != nil {
			return ProjectDTO{}, err
		}
		return ProjectDTO{}, ErrNotFound()
	}
	return dtos[0], nil
}

func (s *PostgresStore) CreateProject(ownerID, title, slug, summary string) (persistedProject, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	now := time.Now().UTC()
	itemID := internalid.NewPersistentID()
	versionID := internalid.NewPersistentID()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return persistedProject{}, err
	}
	defer func() { _ = tx.Rollback() }()

	_, err = s.txExec(ctx, tx, `
INSERT INTO {{content_items}} (
  id, type, owner_id, slug, title, summary, cover_image, status, published_at,
  current_version_id, published_version_id, source, created_at, updated_at
) VALUES ($1,'project',$2,$3,$4,$5,NULL,'draft',NULL,NULL,NULL,'postgres',$6,$7)
`, itemID, normalizeOptionalString(strPtr(ownerID)), strings.TrimSpace(slug), strings.TrimSpace(title), strings.TrimSpace(summary), now, now)
	if err != nil {
		return persistedProject{}, err
	}
	_, err = s.txExec(ctx, tx, `
INSERT INTO {{project_contents}} (content_item_id, sort_order, links)
VALUES ($1,$2,$3)
`, itemID, 0, []byte(`[]`))
	if err != nil {
		return persistedProject{}, err
	}
	initialBody, _ := encodeProjectSnapshot(projectVersionSnapshot{
		Content:   "",
		SortOrder: 0,
		TagIDs:    []string{},
		Links:     []ProjectLinkDTO{},
	})
	_, err = s.txExec(ctx, tx, `
INSERT INTO {{content_versions}} (
  id, content_item_id, version_number, snapshot_status, body_format, title, summary, body_json, created_by, change_description, created_at
) VALUES ($1,$2,1,'draft','json',$3,$4,$5,$6,$7,$8)
`, versionID, itemID, strings.TrimSpace(title), strings.TrimSpace(summary), initialBody, normalizeOptionalString(strPtr(ownerID)), "Initial draft", now)
	if err != nil {
		return persistedProject{}, err
	}
	_, err = s.txExec(ctx, tx, `
UPDATE {{content_items}}
SET current_version_id=$2, published_version_id=NULL, status='draft', published_at=NULL, updated_at=$3
WHERE id=$1
`, itemID, versionID, now)
	if err != nil {
		return persistedProject{}, err
	}
	if err := tx.Commit(); err != nil {
		return persistedProject{}, err
	}
	return persistedProject{
		ID:               itemID,
		CreatedAt:        now.Format(time.RFC3339),
		UpdatedAt:        now.Format(time.RFC3339),
		Title:            strings.TrimSpace(title),
		Slug:             strings.TrimSpace(slug),
		Content:          "",
		OwnerID:          "",
		Summary:          strings.TrimSpace(summary),
		SortOrder:        0,
		Links:            []ProjectLink{},
		CurrentVersionID: &versionID,
	}, nil
}

func (s *PostgresStore) PatchProject(id string, patch ProjectPatch) (ProjectDTO, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, nil)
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
			var nextVersionNumber int
			if err := s.txQueryRow(ctx, tx, `
SELECT COALESCE(MAX(version_number), 0) + 1
FROM {{content_versions}}
WHERE content_item_id=$1
`, item.ID).Scan(&nextVersionNumber); err != nil {
				return ProjectDTO{}, err
			}
			targetVersionID = internalid.NewPersistentID()
			_, err = s.txExec(ctx, tx, `
INSERT INTO {{content_versions}} (
  id, content_item_id, version_number, snapshot_status, body_format, title, summary, body_json, created_by, change_description, created_at
) VALUES ($1,$2,$3,'draft','json',$4,$5,$6,NULL,NULL,$7)
`, targetVersionID, item.ID, nextVersionNumber, nextTitle, nextSummary, bodyJSON, now)
			if err != nil {
				return ProjectDTO{}, err
			}
		} else {
			_, err = s.txExec(ctx, tx, `
UPDATE {{content_versions}}
SET title=$2, summary=$3, body_json=$4
WHERE id=$1
`, version.ID, nextTitle, nextSummary, bodyJSON)
			if err != nil {
				return ProjectDTO{}, err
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
		return ProjectDTO{}, err
	}
	_, err = s.txExec(ctx, tx, `
INSERT INTO {{project_contents}} (content_item_id, sort_order, links)
VALUES ($1,$2,$3)
ON CONFLICT (content_item_id)
DO UPDATE SET sort_order = EXCLUDED.sort_order, links = EXCLUDED.links
`, item.ID, snapshot.SortOrder, snapshot.Links)
	if err != nil {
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
	return s.GetProjectDTOByID(id)
}

func (s *PostgresStore) DeleteProjectWithAssets(id string) ([]string, error) {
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
	commandTag, err := s.txExec(ctx, tx, `DELETE FROM {{content_items}} WHERE id=$1 AND type='project'`, strings.TrimSpace(id))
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

func (s *PostgresStore) GetProjectVersionState(id string) (VersionStateItemDTO, VersionStateVersionDTO, *VersionStateVersionDTO, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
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
				Summary:           cloneOptionalString(currentVersion.Summary),
				BodyMarkdown:      snapshot.Content,
				ChangeDescription: cloneOptionalString(currentVersion.ChangeDescription),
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

func (s *PostgresStore) UpdateProjectVersion(versionID string, title string, summary string, content string, links []ProjectLinkDTO, actorID string, changeDescription *string) (string, error) {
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
WHERE type='project' AND current_version_id=$1
FOR UPDATE
`, normalizedVersionID).Scan(&itemID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrNotFound()
		}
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

	_ = actorID
	snapshot := decodeProjectSnapshot(version.BodyJSON)
	snapshot.Content = content
	if len(links) > 0 {
		snapshot.Links = normalizeProjectLinksForSnapshot(links, item.ID)
	}
	if snapshot.SortOrder == 0 {
		_ = s.txQueryRow(ctx, tx, `SELECT sort_order FROM {{project_contents}} WHERE content_item_id=$1`, item.ID).Scan(&snapshot.SortOrder)
	}
	bodyJSON, err := encodeProjectSnapshot(snapshot)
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
	_, err = s.txExec(ctx, tx, `
INSERT INTO {{project_contents}} (content_item_id, sort_order, links)
VALUES ($1,$2,$3)
ON CONFLICT (content_item_id)
DO UPDATE SET sort_order = EXCLUDED.sort_order, links = EXCLUDED.links
`, item.ID, snapshot.SortOrder, snapshot.Links)
	if err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return normalizedVersionID, nil
}

func (s *PostgresStore) CreateProjectVersion(projectID string, title string, summary string, content string, links []ProjectLinkDTO, actorID string, changeDescription *string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, nil)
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

func (s *PostgresStore) SetProjectCurrentVersion(projectID, versionID, title, summary string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, nil)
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

func (s *PostgresStore) PublishProjectCurrentVersion(projectID, userID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, nil)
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

func (s *PostgresStore) UnpublishProject(projectID, userID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	item, err := s.getProjectItemByIDTx(ctx, tx, projectID)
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

func (s *PostgresStore) ListProjectVersions(projectID string) ([]ProjectVersionDTO, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	item, err := s.getProjectItemByID(ctx, projectID)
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

	versions := make([]ProjectVersionDTO, 0)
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
		snapshot := decodeProjectSnapshot(version.BodyJSON)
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
		versions = append(versions, ProjectVersionDTO{
			ID:                version.ID,
			VersionNumber:     version.VersionNumber,
			ProjectID:         item.ID,
			Title:             version.Title,
			Slug:              deref(item.Slug, ""),
			Content:           snapshot.Content,
			Summary:           deref(version.Summary, ""),
			PublishedAt:       cloneOptionalString(snapshot.PublishedAt),
			CoverImage:        cloneOptionalString(snapshot.CoverImage),
			SortOrder:         snapshot.SortOrder,
			Tags:              tags,
			Links:             snapshot.Links,
			ChangeDescription: cloneOptionalString(version.ChangeDescription),
			CreatedAt:         version.CreatedAt.UTC().Format(time.RFC3339),
			CreatedBy:         deref(version.CreatedBy, ""),
		})
	}
	return versions, nil
}

func (s *PostgresStore) GetProjectVersionByID(versionID string) (ProjectVersionDTO, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	version, err := s.getVersionByID(ctx, versionID)
	if err != nil {
		return ProjectVersionDTO{}, err
	}
	item, err := s.getProjectItemByID(ctx, version.ContentItemID)
	if err != nil {
		return ProjectVersionDTO{}, err
	}
	versions, err := s.ListProjectVersions(item.ID)
	if err != nil {
		return ProjectVersionDTO{}, err
	}
	for _, candidate := range versions {
		if candidate.ID == version.ID {
			return candidate, nil
		}
	}
	return ProjectVersionDTO{}, ErrNotFound()
}

func (s *PostgresStore) GetPublishedProjectVersionByID(versionID string) (ProjectVersionDTO, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var itemID string
	err := s.queryRow(ctx, `
SELECT id
FROM {{content_items}}
WHERE type='project' AND status='published' AND published_version_id=$1
`, strings.TrimSpace(versionID)).Scan(&itemID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ProjectVersionDTO{}, ErrNotFound()
		}
		return ProjectVersionDTO{}, err
	}
	return s.GetProjectVersionByID(versionID)
}

func (s *PostgresStore) RestoreProjectVersion(projectID string, versionNumber int, userID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, nil)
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
	row := s.queryRow(ctx, `
SELECT id, type, owner_id, slug, title, summary, cover_image, status, published_at, current_version_id, published_version_id, created_at, updated_at
FROM {{content_items}}
WHERE id=$1 AND type='project'
`, strings.TrimSpace(id))
	return scanContentItem(row)
}

func (s *PostgresStore) getProjectItemByIDTx(ctx context.Context, tx bun.Tx, id string) (contentItemRow, error) {
	row := s.txQueryRow(ctx, tx, `
SELECT id, type, owner_id, slug, title, summary, cover_image, status, published_at, current_version_id, published_version_id, created_at, updated_at
FROM {{content_items}}
WHERE id=$1 AND type='project'
FOR UPDATE
`, strings.TrimSpace(id))
	return scanContentItem(row)
}

func (s *PostgresStore) hydrateProjects(ctx context.Context, items []contentItemRow, includeDraft bool) ([]ProjectDTO, error) {
	if len(items) == 0 {
		return []ProjectDTO{}, nil
	}
	contentIDs := make([]string, 0, len(items))
	for _, item := range items {
		contentIDs = append(contentIDs, item.ID)
	}
	tagMap, _ := s.getTagsByContentID(ctx, contentIDs)
	projectContents := map[string]struct {
		SortOrder int
		Links     []ProjectLinkDTO
	}{}
	rows, err := s.query(ctx, `
SELECT content_item_id, sort_order, links
FROM {{project_contents}}
WHERE content_item_id = ANY($1)
`, contentIDs)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var contentID string
			var sortOrder int
			var linksJSON []byte
			if scanErr := rows.Scan(&contentID, &sortOrder, &linksJSON); scanErr != nil {
				continue
			}
			links := []ProjectLinkDTO{}
			_ = jsonUnmarshalLinks(linksJSON, &links)
			projectContents[contentID] = struct {
				SortOrder int
				Links     []ProjectLinkDTO
			}{SortOrder: sortOrder, Links: normalizeProjectLinksForSnapshot(links, contentID)}
		}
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
		version, versionErr := s.getVersionByID(ctx, versionID)
		if versionErr != nil {
			continue
		}
		snapshot := decodeProjectSnapshot(version.BodyJSON)
		projectContent := projectContents[item.ID]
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
		coverImage := cloneOptionalString(item.CoverImage)
		if !includeDraft {
			coverImage = cloneOptionalString(snapshot.CoverImage)
			currentVersionID := strings.TrimSpace(deref(item.CurrentVersionID, ""))
			publishedVersionID := strings.TrimSpace(deref(item.PublishedVersionID, ""))
			if coverImage == nil && currentVersionID != "" && currentVersionID == publishedVersionID {
				coverImage = cloneOptionalString(item.CoverImage)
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
			Owner:       s.authorDTO(),
		})
	}
	return result, nil
}

func (s *PostgresStore) createProjectVersionTx(ctx context.Context, tx bun.Tx, projectID string, title string, summary string, content string, links []ProjectLinkDTO, actorID string, changeDescription *string) (string, error) {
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
	snapshot.CoverImage = cloneOptionalString(item.CoverImage)
	snapshot.PublishedAt = toRFC3339Ptr(item.PublishedAt)
	currentTagIDs, tagErr := s.listTagIDsForContentTx(ctx, tx, item.ID)
	if tagErr == nil {
		snapshot.TagIDs = currentTagIDs
	}
	if len(links) > 0 {
		snapshot.Links = normalizeProjectLinksForSnapshot(links, item.ID)
	}
	if snapshot.SortOrder == 0 {
		_ = s.txQueryRow(ctx, tx, `SELECT sort_order FROM {{project_contents}} WHERE content_item_id=$1`, item.ID).Scan(&snapshot.SortOrder)
	}
	bodyJSON, err := encodeProjectSnapshot(snapshot)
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

func (s *PostgresStore) applyProjectVersionSnapshotTx(ctx context.Context, tx bun.Tx, item contentItemRow, version versionRow, title string, summary string) error {
	snapshot := decodeProjectSnapshot(version.BodyJSON)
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
INSERT INTO {{project_contents}} (content_item_id, sort_order, links)
VALUES ($1,$2,$3)
ON CONFLICT (content_item_id)
DO UPDATE SET sort_order = EXCLUDED.sort_order, links = EXCLUDED.links
`, item.ID, snapshot.SortOrder, snapshot.Links)
	if err != nil {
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
			LinkType:  normalizeOptionalString(link.LinkType),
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
	case "http", "https", "mailto", "tel":
		return parsed.String()
	default:
		return ""
	}
}

func strPtr(value string) *string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func jsonUnmarshalLinks(raw []byte, out *[]ProjectLinkDTO) error {
	if len(raw) == 0 {
		*out = []ProjectLinkDTO{}
		return nil
	}
	return json.Unmarshal(raw, out)
}
