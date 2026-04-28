package store

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/hyunbridge/website/backend/internal/domain"
	internalid "github.com/hyunbridge/website/backend/internal/id"
	"github.com/uptrace/bun"
)

func (s *PostgresStore) GetHome() domain.HomePayload {
	return domain.HomePayload{}
}

func (s *PostgresStore) GetHomeDocument(ctx context.Context) HomeDocumentDTO {
	ctx, cancel := operationContext(ctx, 10*time.Second)
	defer cancel()
	item, err := s.getHomeItem(ctx, true)
	if err != nil {
		return HomeDocumentDTO{
			ID:                 "",
			OwnerID:            "",
			Status:             "draft",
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
	tx, err := s.db.BeginTx(ctx, nil)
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
		_, err = s.txExec(ctx, tx, `
INSERT INTO {{content_items}} (
  id, type, owner_id, slug, title, summary, status, published_at, current_version_id, published_version_id, source, created_at, updated_at
) VALUES ($1,'page',NULL,$2,$3,$4,'published',$5,NULL,NULL,'postgres',$5,$6)
`, itemID, homePageSlug, "Homepage", summary, now, now)
		if err != nil {
			return HomeDocumentDTO{}, err
		}
		_, err = s.txExec(ctx, tx, `
INSERT INTO {{page_contents}} (content_item_id, is_singleton)
VALUES ($1, true)
ON CONFLICT (content_item_id) DO NOTHING
`, itemID)
		if err != nil {
			return HomeDocumentDTO{}, err
		}
		payload := mustMarshalJSON(data)
		_, err = s.txExec(ctx, tx, `
INSERT INTO {{content_versions}} (
  id, content_item_id, version_number, snapshot_status, body_format, title, summary, body_json, created_by, change_description, created_at
) VALUES ($1,$2,1,'draft','json','Homepage',$3,$4,$5,$6,$7)
`, versionID, itemID, summary, payload, normalizeOptionalString(strPtr(userID)), normalizeOptionalString(strPtr(changeDescription)), now)
		if err != nil {
			return HomeDocumentDTO{}, err
		}
		_, err = s.txExec(ctx, tx, `UPDATE {{content_items}} SET current_version_id=$2, published_version_id=$2, status='published', published_at=$3, updated_at=$3 WHERE id=$1`, itemID, versionID, now)
		if err != nil {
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
			var nextVersionNumber int
			if err := s.txQueryRow(ctx, tx, `SELECT COALESCE(MAX(version_number), 0) + 1 FROM {{content_versions}} WHERE content_item_id=$1`, item.ID).Scan(&nextVersionNumber); err != nil {
				return HomeDocumentDTO{}, err
			}
			versionID := internalid.NewPersistentID()
			payload := mustMarshalJSON(data)
			summary := homeSummary(data)
			_, err = s.txExec(ctx, tx, `
INSERT INTO {{content_versions}} (
  id, content_item_id, version_number, snapshot_status, body_format, title, summary, body_json, created_by, change_description, created_at
) VALUES ($1,$2,$3,'draft','json','Homepage',$4,$5,$6,$7,$8)
`, versionID, item.ID, nextVersionNumber, summary, payload, normalizeOptionalString(strPtr(userID)), normalizeOptionalString(strPtr(changeDescription)), now)
			if err != nil {
				return HomeDocumentDTO{}, err
			}
			_, err = s.txExec(ctx, tx, `
UPDATE {{content_items}}
SET title='Homepage', summary=$2, current_version_id=$3, status=$4, updated_at=$5
WHERE id=$1
`, item.ID, summary, versionID, statusFromPublishedVersion(item.PublishedVersionID), now)
			if err != nil {
				return HomeDocumentDTO{}, err
			}
		} else {
			payload := mustMarshalJSON(data)
			summary := homeSummary(data)
			_, err = s.txExec(ctx, tx, `
UPDATE {{content_versions}}
SET title='Homepage', summary=$2, body_json=$3
WHERE id=$1
`, currentVersionID, summary, payload)
			if err != nil {
				return HomeDocumentDTO{}, err
			}
			_, err = s.txExec(ctx, tx, `
UPDATE {{content_items}}
SET title='Homepage', summary=$2, status=$3, updated_at=$4
WHERE id=$1
`, item.ID, summary, statusFromPublishedVersion(item.PublishedVersionID), now)
			if err != nil {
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
	tx, err := s.db.BeginTx(ctx, nil)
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
	var nextVersionNumber int
	if err := s.txQueryRow(ctx, tx, `SELECT COALESCE(MAX(version_number), 0) + 1 FROM {{content_versions}} WHERE content_item_id=$1`, item.ID).Scan(&nextVersionNumber); err != nil {
		return HomeDocumentDTO{}, err
	}
	versionID := internalid.NewPersistentID()
	now := time.Now().UTC()
	_, err = s.txExec(ctx, tx, `
INSERT INTO {{content_versions}} (
  id, content_item_id, version_number, snapshot_status, body_format, title, summary, body_json, created_by, change_description, created_at
) VALUES ($1,$2,$3,'draft','json',$4,$5,$6,$7,$8,$9)
`, versionID, item.ID, nextVersionNumber, currentVersion.Title, currentVersion.Summary, currentVersion.BodyJSON, normalizeOptionalString(strPtr(userID)), normalizeOptionalString(strPtr(changeDescription)), now)
	if err != nil {
		return HomeDocumentDTO{}, err
	}
	_, err = s.txExec(ctx, tx, `
UPDATE {{content_items}}
SET title='Homepage', summary=$2, current_version_id=$3, status=$4, updated_at=$5
WHERE id=$1
`, item.ID, deref(currentVersion.Summary, "Homepage"), versionID, statusFromPublishedVersion(item.PublishedVersionID), now)
	if err != nil {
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
	rows, err := s.query(ctx, `
SELECT id, content_item_id, version_number, title, summary, body_json, change_description, created_at, created_by
FROM {{content_versions}}
WHERE content_item_id=$1
ORDER BY version_number DESC
`, item.ID)
	if err != nil {
		return []HomeVersionDTO{}
	}
	defer rows.Close()

	versions := make([]HomeVersionDTO, 0)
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
	tx, err := s.db.BeginTx(ctx, nil)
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
	_, err = s.txExec(ctx, tx, `
UPDATE {{content_items}}
SET title='Homepage', summary=$2, published_version_id=$3, status='published', published_at=$4, updated_at=$4
WHERE id=$1
`, item.ID, deref(version.Summary, "Homepage"), currentVersionID, now)
	if err != nil {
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
	tx, err := s.db.BeginTx(ctx, nil)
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
	_, err = s.txExec(ctx, tx, `
UPDATE {{content_items}}
SET title='Homepage', summary=$2, current_version_id=$3, status=$4, updated_at=$5
WHERE id=$1
`, item.ID, deref(version.Summary, "Homepage"), version.ID, statusFromPublishedVersion(item.PublishedVersionID), now)
	if err != nil {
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
	postRows, err := s.query(ctx, `
SELECT id, current_version_id, published_version_id, published_at
FROM {{content_items}}
WHERE type='post'
`)
	if err == nil {
		defer postRows.Close()
		for postRows.Next() {
			var state PublishPointerState
			var publishedAt *time.Time
			if scanErr := postRows.Scan(&state.ID, &state.CurrentVersionID, &state.PublishedVersionID, &publishedAt); scanErr != nil {
				continue
			}
			state.PublishedAt = toRFC3339Ptr(publishedAt)
			snapshot.Posts = append(snapshot.Posts, state)
		}
	}

	projectRows, err := s.query(ctx, `
SELECT id, current_version_id, published_version_id, published_at
FROM {{content_items}}
WHERE type='project'
`)
	if err == nil {
		defer projectRows.Close()
		for projectRows.Next() {
			var state PublishPointerState
			var publishedAt *time.Time
			if scanErr := projectRows.Scan(&state.ID, &state.CurrentVersionID, &state.PublishedVersionID, &publishedAt); scanErr != nil {
				continue
			}
			state.PublishedAt = toRFC3339Ptr(publishedAt)
			snapshot.Projects = append(snapshot.Projects, state)
		}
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
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	for _, state := range snapshot.Posts {
		_, err := s.txExec(ctx, tx, `
UPDATE {{content_items}}
SET current_version_id=$2, published_version_id=$3, published_at=$4, status=$5, updated_at=$6
WHERE id=$1 AND type='post'
`,
			state.ID,
			state.CurrentVersionID,
			state.PublishedVersionID,
			fromRFC3339Ptr(state.PublishedAt),
			statusFromPublishedVersion(state.PublishedVersionID),
			time.Now().UTC(),
		)
		if err != nil {
			return err
		}
	}

	for _, state := range snapshot.Projects {
		_, err := s.txExec(ctx, tx, `
UPDATE {{content_items}}
SET current_version_id=$2, published_version_id=$3, published_at=$4, status=$5, updated_at=$6
WHERE id=$1 AND type='project'
`,
			state.ID,
			state.CurrentVersionID,
			state.PublishedVersionID,
			fromRFC3339Ptr(state.PublishedAt),
			statusFromPublishedVersion(state.PublishedVersionID),
			time.Now().UTC(),
		)
		if err != nil {
			return err
		}
	}

	if strings.TrimSpace(snapshot.Home.ID) != "" {
		_, err := s.txExec(ctx, tx, `
UPDATE {{content_items}}
SET current_version_id=$2, published_version_id=$3, published_at=$4, status=$5, updated_at=$6
WHERE id=$1 AND type='page'
`,
			snapshot.Home.ID,
			snapshot.Home.CurrentVersionID,
			snapshot.Home.PublishedVersionID,
			fromRFC3339Ptr(snapshot.Home.PublishedAt),
			statusFromPublishedVersion(snapshot.Home.PublishedVersionID),
			time.Now().UTC(),
		)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *PostgresStore) SyncPublishedContentPointers() error {
	return nil
}

func (s *PostgresStore) getHomeItem(ctx context.Context, includeDraft bool) (contentItemRow, error) {
	query := `
SELECT id, type, owner_id, slug, title, summary, cover_image, status, published_at, current_version_id, published_version_id, created_at, updated_at
FROM {{content_items}}
WHERE type='page' AND slug=$1
`
	if !includeDraft {
		query += ` AND status='published' AND published_version_id IS NOT NULL`
	}
	query += ` ORDER BY updated_at DESC LIMIT 1`
	return scanContentItem(s.queryRow(ctx, query, homePageSlug))
}

func (s *PostgresStore) getHomeItemTx(ctx context.Context, tx bun.Tx) (contentItemRow, error) {
	query := `
SELECT id, type, owner_id, slug, title, summary, cover_image, status, published_at, current_version_id, published_version_id, created_at, updated_at
FROM {{content_items}}
WHERE type='page' AND slug=$1
ORDER BY updated_at DESC LIMIT 1
FOR UPDATE
`
	return scanContentItem(s.txQueryRow(ctx, tx, query, homePageSlug))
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

func mustMarshalJSON(payload map[string]any) []byte {
	if payload == nil {
		payload = map[string]any{}
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return []byte(`{}`)
	}
	return encoded
}

func statusFromPublishedVersion(versionID *string) string {
	if versionID == nil || strings.TrimSpace(*versionID) == "" {
		return "draft"
	}
	return "published"
}

func (c contentItemRow) UpdatedAtPtr() *time.Time {
	value := c.UpdatedAt
	return &value
}
