package handler

import (
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/hyunbridge/website/backend/internal/config"
	custommiddleware "github.com/hyunbridge/website/backend/internal/http/middleware"
	internalid "github.com/hyunbridge/website/backend/internal/id"
	"github.com/hyunbridge/website/backend/internal/platform/notion"
	"github.com/hyunbridge/website/backend/internal/platform/objectstorage"
	"github.com/hyunbridge/website/backend/internal/store"
	"github.com/labstack/echo/v4"
)

type InfrastructureHandler struct {
	cfg     config.Config
	storage objectstorage.Client
	notion  notion.Client
	assets  store.AssetAdminStore
}

func NewInfrastructureHandler(cfg config.Config, assets store.AssetAdminStore) InfrastructureHandler {
	return InfrastructureHandler{
		cfg:     cfg,
		storage: objectstorage.New(cfg),
		notion:  notion.New(),
		assets:  assets,
	}
}

const maxAssetDeleteKeys = 100

var allowedAssetUploadContentTypes = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
	"image/gif":  ".gif",
	"image/avif": ".avif",
}

func (h InfrastructureHandler) CreatePresignedUpload(c echo.Context) error {
	var req struct {
		ResourceType string `json:"resourceType"`
		ResourceID   string `json:"resourceId"`
		Filename     string `json:"filename"`
		ContentType  string `json:"contentType"`
	}
	if err := c.Bind(&req); err != nil || req.ContentType == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
	}
	contentType, extension, err := resolveAssetUploadContentType(req.ContentType, req.Filename)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_content_type"})
	}

	objectKey, err := buildAssetObjectKey(c, req.ResourceType, req.ResourceID, extension)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": err.Error()})
	}

	upload, err := h.storage.PresignPostObject(c.Request().Context(), objectKey, contentType, h.cfg.AssetMaxUploadBytes, time.Hour)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed_to_presign_upload"})
	}

	return c.JSON(http.StatusOK, map[string]any{
		"url":          upload.URL,
		"method":       http.MethodPost,
		"fields":       upload.Fields,
		"maxBytes":     h.cfg.AssetMaxUploadBytes,
		"contentType":  contentType,
		"fileUrl":      h.storage.PublicURL(objectKey),
		"key":          objectKey,
		"objectKey":    objectKey,
		"uploadMethod": http.MethodPost,
	})
}

func (h InfrastructureHandler) CompleteAssetUpload(c echo.Context) error {
	var req struct {
		ResourceType string `json:"resourceType"`
		ResourceID   string `json:"resourceId"`
		ObjectKey    string `json:"objectKey"`
	}
	if err := c.Bind(&req); err != nil || strings.TrimSpace(req.ObjectKey) == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
	}
	expectedPrefix, err := expectedAssetObjectKeyPrefix(c, req.ResourceType, req.ResourceID)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": err.Error()})
	}
	objectKey, err := validateAssetObjectKey(req.ObjectKey)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_object_key"})
	}
	if !strings.HasPrefix(objectKey, expectedPrefix) {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_object_key"})
	}
	metadata, err := h.storage.HeadObject(c.Request().Context(), objectKey)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "asset_not_found"})
	}
	if metadata.ContentLength <= 0 || metadata.ContentLength > h.cfg.AssetMaxUploadBytes {
		_ = h.storage.DeleteObjects(c.Request().Context(), []string{objectKey})
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "asset_size_not_allowed"})
	}
	if err := validateCompletedAssetContentType(metadata.ContentType, objectKey); err != nil {
		_ = h.storage.DeleteObjects(c.Request().Context(), []string{objectKey})
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "asset_content_type_not_allowed"})
	}

	switch strings.TrimSpace(req.ResourceType) {
	case "post":
		if strings.TrimSpace(req.ResourceID) == "" || h.assets == nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		}
		if err := h.assets.AddPostAsset(c.Request().Context(), req.ResourceID, objectKey); err != nil {
			return c.JSON(http.StatusNotFound, map[string]string{"error": "post_not_found"})
		}
	case "project":
		if strings.TrimSpace(req.ResourceID) == "" || h.assets == nil {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		}
		if err := h.assets.AddProjectAsset(c.Request().Context(), req.ResourceID, objectKey); err != nil {
			return c.JSON(http.StatusNotFound, map[string]string{"error": "project_not_found"})
		}
	case "avatar":
		// Avatar uploads are referenced from the profile document and do not need asset tracking.
	default:
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
	}

	return c.JSON(http.StatusOK, map[string]bool{"ok": true})
}

func (h InfrastructureHandler) DeleteObjects(c echo.Context) error {
	var req struct {
		Keys []string `json:"keys"`
	}
	if err := c.Bind(&req); err != nil || len(req.Keys) == 0 || len(req.Keys) > maxAssetDeleteKeys {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
	}
	safeKeys, err := h.filterAllowedDeleteKeys(c, req.Keys)
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_keys"})
	}
	if len(safeKeys) == 0 {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_keys"})
	}
	if err := h.storage.DeleteObjects(c.Request().Context(), safeKeys); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed_to_delete_objects"})
	}

	return c.JSON(http.StatusOK, map[string]bool{"success": true})
}

func (h InfrastructureHandler) VerifyProtectedEmail(c echo.Context) error {
	var req struct {
		Token string `json:"token"`
	}
	if err := c.Bind(&req); err != nil || req.Token == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
	}
	if err := verifyTurnstile(c.Request().Context(), h.cfg, req.Token, c.RealIP()); err != nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "captcha_verification_failed"})
	}
	token, err := h.issueProtectedEmailToken()
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed_to_issue_token"})
	}
	return c.JSON(http.StatusOK, map[string]any{
		"success": true,
		"token":   token,
		"email":   h.cfg.ProtectedEmail,
	})
}

func (h InfrastructureHandler) CheckProtectedEmail(c echo.Context) error {
	if h.cfg.ProtectedEmailTokenSecret == "" {
		return c.JSON(http.StatusOK, map[string]any{"success": false, "verified": false})
	}
	token := tokenFromAuthorization(c)
	if token == "" {
		return c.JSON(http.StatusBadRequest, map[string]any{"success": false})
	}
	claims := jwt.MapClaims{}
	parsed, err := jwt.ParseWithClaims(token, claims, func(token *jwt.Token) (interface{}, error) {
		return []byte(h.cfg.ProtectedEmailTokenSecret), nil
	},
		jwt.WithAudience(h.cfg.ProtectedEmailTokenAudience),
		jwt.WithIssuer(h.cfg.ProtectedEmailTokenIssuer),
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
	)
	if err != nil || !parsed.Valid {
		return c.JSON(http.StatusOK, map[string]any{"success": false, "verified": false})
	}
	verified, _ := claims["verified"].(bool)
	email, _ := claims["email"].(string)
	subject, _ := claims["sub"].(string)
	if !verified || strings.TrimSpace(email) != strings.TrimSpace(h.cfg.ProtectedEmail) || strings.TrimSpace(subject) != "protected-email" {
		return c.JSON(http.StatusOK, map[string]any{"success": false, "verified": false})
	}

	return c.JSON(http.StatusOK, map[string]any{
		"success":  true,
		"verified": true,
		"email":    strings.TrimSpace(email),
	})
}

func (h InfrastructureHandler) GetCVContent(c echo.Context) error {
	payload, err := h.loadCVPayload(c.Request())
	if err != nil {
		return c.JSON(http.StatusBadGateway, map[string]string{"error": "failed_to_load_cv"})
	}

	return c.JSON(http.StatusOK, payload)
}

func (h InfrastructureHandler) issueProtectedEmailToken() (string, error) {
	if h.cfg.ProtectedEmailTokenSecret == "" {
		return "", echo.NewHTTPError(http.StatusInternalServerError, "protected email token secret is not configured")
	}
	now := time.Now().UTC()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub":      "protected-email",
		"jti":      internalid.NewPersistentID(),
		"iss":      h.cfg.ProtectedEmailTokenIssuer,
		"aud":      h.cfg.ProtectedEmailTokenAudience,
		"iat":      now.Unix(),
		"exp":      now.Add(h.cfg.ProtectedEmailTokenTTL).Unix(),
		"verified": true,
		"email":    strings.TrimSpace(h.cfg.ProtectedEmail),
	})
	return token.SignedString([]byte(h.cfg.ProtectedEmailTokenSecret))
}

func (h InfrastructureHandler) cvPageID() (string, error) {
	for _, candidate := range []string{h.cfg.NotionCVPageID} {
		if candidate == "" {
			continue
		}
		pageID, err := notion.ParsePageID(candidate)
		if err == nil {
			return pageID, nil
		}
	}

	return "", echo.NewHTTPError(http.StatusServiceUnavailable, "notion cv page id is not configured")
}

func (h InfrastructureHandler) loadCVPayload(request *http.Request) (map[string]any, error) {
	pageID, err := h.cvPageID()
	if err != nil {
		return nil, err
	}

	recordMap, err := h.notion.GetPage(request.Context(), pageID)
	if err != nil {
		return nil, echo.NewHTTPError(http.StatusBadGateway, "failed_to_load_cv")
	}

	return map[string]any{
		"pageId":    pageID,
		"recordMap": recordMap,
	}, nil
}

func buildAssetObjectKey(c echo.Context, resourceType string, resourceID string, extension string) (string, error) {
	extension = strings.ToLower(strings.TrimSpace(extension))
	if extension == "" || !strings.HasPrefix(extension, ".") {
		return "", echo.NewHTTPError(http.StatusBadRequest, "invalid_file_extension")
	}
	prefix, err := expectedAssetObjectKeyPrefix(c, resourceType, resourceID)
	if err != nil {
		return "", err
	}
	return prefix + internalid.NewPersistentID() + extension, nil
}

func resolveAssetUploadContentType(contentType string, filename string) (string, string, error) {
	normalized := normalizeContentType(contentType)
	extension, ok := allowedAssetUploadContentTypes[normalized]
	if !ok {
		return "", "", echo.NewHTTPError(http.StatusBadRequest, "invalid_content_type")
	}

	normalizedFilename := strings.TrimSpace(filename)
	fileExt := strings.ToLower(strings.TrimSpace(filepath.Ext(normalizedFilename)))
	if fileExt != "" {
		if normalized == "image/jpeg" {
			if fileExt != ".jpg" && fileExt != ".jpeg" {
				return "", "", echo.NewHTTPError(http.StatusBadRequest, "invalid_file_extension")
			}
		} else if fileExt != extension {
			return "", "", echo.NewHTTPError(http.StatusBadRequest, "invalid_file_extension")
		}
	}

	return normalized, extension, nil
}

func normalizeContentType(value string) string {
	normalized := strings.ToLower(strings.TrimSpace(value))
	if semi := strings.IndexByte(normalized, ';'); semi >= 0 {
		normalized = strings.TrimSpace(normalized[:semi])
	}
	return normalized
}

func tokenFromAuthorization(c echo.Context) string {
	authHeader := strings.TrimSpace(c.Request().Header.Get(echo.HeaderAuthorization))
	if authHeader == "" {
		return ""
	}
	scheme, token, ok := strings.Cut(authHeader, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	if token == "" || token != strings.TrimSpace(token) || strings.ContainsAny(token, " \t\r\n") {
		return ""
	}
	return token
}

func normalizeObjectKey(value string) string {
	return strings.TrimPrefix(strings.TrimSpace(value), "/")
}

func validateAssetObjectKey(value string) (string, error) {
	normalized := normalizeObjectKey(value)
	if normalized == "" {
		return "", echo.NewHTTPError(http.StatusBadRequest, "invalid_object_key")
	}
	if strings.ContainsRune(normalized, '\\') {
		return "", echo.NewHTTPError(http.StatusBadRequest, "invalid_object_key")
	}
	for _, r := range normalized {
		if r < 32 || r == 127 {
			return "", echo.NewHTTPError(http.StatusBadRequest, "invalid_object_key")
		}
	}
	parts := strings.Split(normalized, "/")
	if len(parts) != 3 {
		return "", echo.NewHTTPError(http.StatusBadRequest, "invalid_object_key")
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return "", echo.NewHTTPError(http.StatusBadRequest, "invalid_object_key")
		}
	}
	if parts[0] != "assets" && parts[0] != "avatars" {
		return "", echo.NewHTTPError(http.StatusBadRequest, "invalid_object_key")
	}
	return normalized, nil
}

func normalizeResourceID(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", echo.NewHTTPError(http.StatusBadRequest, "missing_resource_id")
	}
	for _, char := range trimmed {
		isUpperAlpha := char >= 'A' && char <= 'Z'
		isLowerAlpha := char >= 'a' && char <= 'z'
		isDigit := char >= '0' && char <= '9'
		if isUpperAlpha || isLowerAlpha || isDigit || char == '-' || char == '_' {
			continue
		}
		return "", echo.NewHTTPError(http.StatusBadRequest, "invalid_resource_id")
	}
	return trimmed, nil
}

func expectedAssetObjectKeyPrefix(c echo.Context, resourceType string, resourceID string) (string, error) {
	switch strings.TrimSpace(resourceType) {
	case "post", "project":
		normalizedResourceID, err := normalizeResourceID(resourceID)
		if err != nil {
			return "", err
		}
		return "assets/" + normalizedResourceID + "/", nil
	case "avatar":
		if actor, ok := custommiddleware.AdminActorFromContext(c); ok && strings.TrimSpace(actor.UserID) != "" {
			normalizedActorID, err := normalizeResourceID(actor.UserID)
			if err != nil {
				return "", err
			}
			return "avatars/" + normalizedActorID + "/", nil
		}
		normalizedResourceID, err := normalizeResourceID(resourceID)
		if err != nil {
			return "", err
		}
		return "avatars/" + normalizedResourceID + "/", nil
	default:
		return "", echo.NewHTTPError(http.StatusBadRequest, "invalid_resource_type")
	}
}

func (h InfrastructureHandler) filterAllowedDeleteKeys(c echo.Context, keys []string) ([]string, error) {
	result := make([]string, 0, len(keys))
	seen := make(map[string]struct{}, len(keys))
	actorAvatarPrefix := ""
	if actor, ok := custommiddleware.AdminActorFromContext(c); ok && strings.TrimSpace(actor.UserID) != "" {
		normalizedActorID, err := normalizeResourceID(actor.UserID)
		if err == nil {
			actorAvatarPrefix = "avatars/" + normalizedActorID + "/"
		}
	}
	for _, key := range keys {
		normalized, err := validateAssetObjectKey(key)
		if err != nil {
			return nil, err
		}
		if strings.HasPrefix(normalized, "assets/") {
			if h.assets == nil {
				continue
			}
			exists, err := h.assets.AssetKeyExists(c.Request().Context(), normalized)
			if err != nil {
				return nil, err
			}
			if !exists {
				continue
			}
		} else if strings.HasPrefix(normalized, "avatars/") {
			if actorAvatarPrefix == "" || !strings.HasPrefix(normalized, actorAvatarPrefix) {
				continue
			}
		}
		if _, exists := seen[normalized]; exists {
			continue
		}
		seen[normalized] = struct{}{}
		result = append(result, normalized)
	}
	return result, nil
}

func validateCompletedAssetContentType(contentType string, objectKey string) error {
	normalizedContentType := normalizeContentType(contentType)
	expectedExtension, ok := allowedAssetUploadContentTypes[normalizedContentType]
	if !ok {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid_content_type")
	}
	extension := strings.ToLower(strings.TrimSpace(filepath.Ext(objectKey)))
	if normalizedContentType == "image/jpeg" {
		if extension == ".jpg" || extension == ".jpeg" {
			return nil
		}
		return echo.NewHTTPError(http.StatusBadRequest, "invalid_file_extension")
	}
	if extension != expectedExtension {
		return echo.NewHTTPError(http.StatusBadRequest, "invalid_file_extension")
	}
	return nil
}
