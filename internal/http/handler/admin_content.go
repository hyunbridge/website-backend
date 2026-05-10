package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"

	custommiddleware "github.com/hyunbridge/website/backend/internal/http/middleware"
	"github.com/hyunbridge/website/backend/internal/store"
	"github.com/labstack/echo/v4"
)

type countStore interface {
	CountPosts(ctx context.Context, includeDraft bool) (int, error)
	CountProjects(ctx context.Context, includeDraft bool) (int, error)
}

type AdminContentHandler struct {
	store  store.EditorialAdminStore
	counts countStore
}

const maxListPageSize = 100

func NewAdminContentHandler(appStore store.EditorialAdminStore) AdminContentHandler {
	return AdminContentHandler{store: appStore, counts: appStore}
}

func requireAdminActorID(c echo.Context) (string, error) {
	actor, ok := custommiddleware.AdminActorFromContext(c)
	if !ok || strings.TrimSpace(actor.UserID) == "" {
		return "", c.JSON(http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
	}
	return strings.TrimSpace(actor.UserID), nil
}

func (h AdminContentHandler) ListPosts(c echo.Context) error {
	includeDraft := c.QueryParam("includeDraft") == "true"
	page, pageSize, err := parseListPagination(c.QueryParam("page"), c.QueryParam("pageSize"))
	if err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
	}
	tagID := c.QueryParam("tagId")
	posts, err := h.store.ListPostDTOsFiltered(c.Request().Context(), includeDraft, page, pageSize, tagID)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed_to_load_posts"})
	}
	return c.JSON(http.StatusOK, posts)
}

func (h AdminContentHandler) GetPostByID(c echo.Context) error {
	post, err := h.store.GetPostDTOByID(c.Request().Context(), c.Param("id"))
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "post_not_found"})
	}
	return c.JSON(http.StatusOK, post)
}

func (h AdminContentHandler) CreatePost(c echo.Context) error {
	var req struct {
		Title   string `json:"title"`
		Slug    string `json:"slug"`
		Summary string `json:"summary"`
	}
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
	}
	actorID, actorErr := requireAdminActorID(c)
	if actorErr != nil {
		return actorErr
	}
	post, err := h.store.CreatePost(c.Request().Context(), actorID, req.Title, req.Slug, req.Summary)
	if err != nil {
		if store.IsInvalidInput(err) {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		}
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed_to_create_post"})
	}
	dto, err := h.store.GetPostDTOByID(c.Request().Context(), post.ID)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed_to_load_post"})
	}
	return c.JSON(http.StatusCreated, dto)
}

func (h AdminContentHandler) PatchPost(c echo.Context) error {
	var patch store.PostPatch
	if err := c.Bind(&patch); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
	}
	post, err := h.store.PatchPost(c.Request().Context(), c.Param("id"), patch)
	if err != nil {
		if store.IsInvalidInput(err) {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		}
		return c.JSON(http.StatusNotFound, map[string]string{"error": "post_not_found"})
	}
	return c.JSON(http.StatusOK, post)
}

func (h AdminContentHandler) ListProjects(c echo.Context) error {
	includeDraft := c.QueryParam("includeDraft") == "true"
	projects, err := h.store.ListProjectDTOs(c.Request().Context(), includeDraft)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed_to_load_projects"})
	}
	return c.JSON(http.StatusOK, projects)
}

func (h AdminContentHandler) GetProjectByID(c echo.Context) error {
	project, err := h.store.GetProjectDTOByID(c.Request().Context(), c.Param("id"))
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "project_not_found"})
	}
	return c.JSON(http.StatusOK, project)
}

func (h AdminContentHandler) CreateProject(c echo.Context) error {
	var req struct {
		Title   string `json:"title"`
		Slug    string `json:"slug"`
		Summary string `json:"summary"`
	}
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
	}
	actorID, actorErr := requireAdminActorID(c)
	if actorErr != nil {
		return actorErr
	}
	project, err := h.store.CreateProject(c.Request().Context(), actorID, req.Title, req.Slug, req.Summary)
	if err != nil {
		if store.IsInvalidInput(err) {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		}
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed_to_create_project"})
	}
	dto, err := h.store.GetProjectDTOByID(c.Request().Context(), project.ID)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed_to_load_project"})
	}
	return c.JSON(http.StatusCreated, dto)
}

func (h AdminContentHandler) PatchProject(c echo.Context) error {
	var patch store.ProjectPatch
	if err := c.Bind(&patch); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
	}
	project, err := h.store.PatchProject(c.Request().Context(), c.Param("id"), patch)
	if err != nil {
		if store.IsInvalidInput(err) {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		}
		return c.JSON(http.StatusNotFound, map[string]string{"error": "project_not_found"})
	}
	return c.JSON(http.StatusOK, project)
}

func (h AdminContentHandler) DeletePost(c echo.Context) error {
	assetKeys, err := h.store.DeletePostWithAssets(c.Request().Context(), c.Param("id"))
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "post_not_found"})
	}
	return c.JSON(http.StatusOK, assetKeys)
}

func (h AdminContentHandler) GetPostVersionState(c echo.Context) error {
	item, currentVersion, latestVersion, err := h.store.GetPostVersionState(c.Request().Context(), c.Param("id"))
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "post_not_found"})
	}
	return c.JSON(http.StatusOK, map[string]any{
		"item":           item,
		"currentVersion": currentVersion,
		"latestVersion":  latestVersion,
	})
}

func (h AdminContentHandler) UpdatePostVersion(c echo.Context) error {
	var req struct {
		Title             string  `json:"title"`
		Summary           string  `json:"summary"`
		Content           string  `json:"content"`
		ChangeDescription *string `json:"change_description"`
	}
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
	}
	actorID, actorErr := requireAdminActorID(c)
	if actorErr != nil {
		return actorErr
	}
	versionID, err := h.store.UpdatePostVersion(c.Request().Context(), c.Param("versionId"), req.Title, req.Summary, req.Content, actorID, req.ChangeDescription)
	if err != nil {
		if store.IsInvalidInput(err) {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		}
		if errors.Is(err, store.ErrImmutablePublishedVersion()) {
			return c.JSON(http.StatusConflict, map[string]string{"error": "post_published_version_immutable"})
		}
		return c.JSON(http.StatusNotFound, map[string]string{"error": "post_version_not_found"})
	}
	return c.JSON(http.StatusOK, map[string]any{"ok": true, "id": versionID})
}

func (h AdminContentHandler) CreatePostVersion(c echo.Context) error {
	var req struct {
		PostID            string  `json:"postId"`
		Title             string  `json:"title"`
		Content           string  `json:"content"`
		Summary           string  `json:"summary"`
		ChangeDescription *string `json:"changeDescription"`
	}
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
	}
	actorID, actorErr := requireAdminActorID(c)
	if actorErr != nil {
		return actorErr
	}
	versionID, err := h.store.CreatePostVersion(c.Request().Context(), req.PostID, req.Title, req.Summary, req.Content, actorID, req.ChangeDescription)
	if err != nil {
		if store.IsInvalidInput(err) {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		}
		return c.JSON(http.StatusNotFound, map[string]string{"error": "post_not_found"})
	}
	return c.JSON(http.StatusCreated, map[string]string{"id": versionID})
}

func (h AdminContentHandler) SetPostCurrentVersion(c echo.Context) error {
	var req struct {
		VersionID string `json:"versionId"`
		Title     string `json:"title"`
		Summary   string `json:"summary"`
	}
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
	}
	if err := h.store.SetPostCurrentVersion(c.Request().Context(), c.Param("id"), req.VersionID, req.Title, req.Summary); err != nil {
		if store.IsInvalidInput(err) {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		}
		return c.JSON(http.StatusNotFound, map[string]string{"error": "post_not_found"})
	}
	return c.JSON(http.StatusOK, map[string]bool{"ok": true})
}

func (h AdminContentHandler) ListPostVersions(c echo.Context) error {
	versions, err := h.store.ListPostVersions(c.Request().Context(), c.Param("id"))
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "post_not_found"})
	}
	return c.JSON(http.StatusOK, versions)
}

func (h AdminContentHandler) GetPostVersion(c echo.Context) error {
	version, err := h.store.GetPostVersionByID(c.Request().Context(), c.Param("versionId"))
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "post_version_not_found"})
	}
	return c.JSON(http.StatusOK, version)
}

func (h AdminContentHandler) RestorePostVersion(c echo.Context) error {
	var req struct {
		VersionNumber int `json:"versionNumber"`
	}
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
	}
	actorID, actorErr := requireAdminActorID(c)
	if actorErr != nil {
		return actorErr
	}
	if err := h.store.RestorePostVersion(c.Request().Context(), c.Param("id"), req.VersionNumber, actorID); err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "post_version_not_found"})
	}
	return c.JSON(http.StatusOK, map[string]bool{"ok": true})
}

func (h AdminContentHandler) PublishPostCurrentVersion(c echo.Context) error {
	actorID, actorErr := requireAdminActorID(c)
	if actorErr != nil {
		return actorErr
	}
	if err := h.store.PublishPostCurrentVersion(c.Request().Context(), c.Param("id"), actorID); err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "post_current_version_not_found"})
	}
	return c.JSON(http.StatusOK, map[string]bool{"ok": true})
}

func (h AdminContentHandler) UnpublishPost(c echo.Context) error {
	actorID, actorErr := requireAdminActorID(c)
	if actorErr != nil {
		return actorErr
	}
	if err := h.store.UnpublishPost(c.Request().Context(), c.Param("id"), actorID); err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "post_not_found"})
	}
	return c.JSON(http.StatusOK, map[string]bool{"ok": true})
}

func (h AdminContentHandler) DeleteProject(c echo.Context) error {
	assetKeys, err := h.store.DeleteProjectWithAssets(c.Request().Context(), c.Param("id"))
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "project_not_found"})
	}
	return c.JSON(http.StatusOK, assetKeys)
}

func (h AdminContentHandler) GetProjectVersionState(c echo.Context) error {
	item, currentVersion, latestVersion, err := h.store.GetProjectVersionState(c.Request().Context(), c.Param("id"))
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "project_not_found"})
	}
	return c.JSON(http.StatusOK, map[string]any{
		"item":           item,
		"currentVersion": currentVersion,
		"latestVersion":  latestVersion,
	})
}

func (h AdminContentHandler) UpdateProjectVersion(c echo.Context) error {
	var req struct {
		Title             string                 `json:"title"`
		Summary           string                 `json:"summary"`
		Content           string                 `json:"content"`
		Links             []store.ProjectLinkDTO `json:"links"`
		ChangeDescription *string                `json:"change_description"`
	}
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
	}
	actorID, actorErr := requireAdminActorID(c)
	if actorErr != nil {
		return actorErr
	}
	versionID, err := h.store.UpdateProjectVersion(c.Request().Context(), c.Param("versionId"), req.Title, req.Summary, req.Content, req.Links, actorID, req.ChangeDescription)
	if err != nil {
		if store.IsInvalidInput(err) {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		}
		if errors.Is(err, store.ErrImmutablePublishedVersion()) {
			return c.JSON(http.StatusConflict, map[string]string{"error": "project_published_version_immutable"})
		}
		return c.JSON(http.StatusNotFound, map[string]string{"error": "project_version_not_found"})
	}
	return c.JSON(http.StatusOK, map[string]any{"ok": true, "id": versionID})
}

func (h AdminContentHandler) CreateProjectVersion(c echo.Context) error {
	var req struct {
		ProjectID         string                 `json:"projectId"`
		Title             string                 `json:"title"`
		Content           string                 `json:"content"`
		Summary           string                 `json:"summary"`
		Links             []store.ProjectLinkDTO `json:"links"`
		ChangeDescription *string                `json:"changeDescription"`
	}
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
	}
	actorID, actorErr := requireAdminActorID(c)
	if actorErr != nil {
		return actorErr
	}
	versionID, err := h.store.CreateProjectVersion(c.Request().Context(), req.ProjectID, req.Title, req.Summary, req.Content, req.Links, actorID, req.ChangeDescription)
	if err != nil {
		if store.IsInvalidInput(err) {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		}
		return c.JSON(http.StatusNotFound, map[string]string{"error": "project_not_found"})
	}
	return c.JSON(http.StatusCreated, map[string]string{"id": versionID})
}

func (h AdminContentHandler) SetProjectCurrentVersion(c echo.Context) error {
	var req struct {
		VersionID string `json:"versionId"`
		Title     string `json:"title"`
		Summary   string `json:"summary"`
	}
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
	}
	if err := h.store.SetProjectCurrentVersion(c.Request().Context(), c.Param("id"), req.VersionID, req.Title, req.Summary); err != nil {
		if store.IsInvalidInput(err) {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		}
		return c.JSON(http.StatusNotFound, map[string]string{"error": "project_not_found"})
	}
	return c.JSON(http.StatusOK, map[string]bool{"ok": true})
}

func (h AdminContentHandler) ListProjectVersions(c echo.Context) error {
	versions, err := h.store.ListProjectVersions(c.Request().Context(), c.Param("id"))
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "project_not_found"})
	}
	return c.JSON(http.StatusOK, versions)
}

func (h AdminContentHandler) GetProjectVersion(c echo.Context) error {
	version, err := h.store.GetProjectVersionByID(c.Request().Context(), c.Param("versionId"))
	if err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "project_version_not_found"})
	}
	return c.JSON(http.StatusOK, version)
}

func (h AdminContentHandler) RestoreProjectVersion(c echo.Context) error {
	var req struct {
		VersionNumber int `json:"versionNumber"`
	}
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
	}
	actorID, actorErr := requireAdminActorID(c)
	if actorErr != nil {
		return actorErr
	}
	if err := h.store.RestoreProjectVersion(c.Request().Context(), c.Param("id"), req.VersionNumber, actorID); err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "project_version_not_found"})
	}
	return c.JSON(http.StatusOK, map[string]bool{"ok": true})
}

func (h AdminContentHandler) PublishProjectCurrentVersion(c echo.Context) error {
	actorID, actorErr := requireAdminActorID(c)
	if actorErr != nil {
		return actorErr
	}
	if err := h.store.PublishProjectCurrentVersion(c.Request().Context(), c.Param("id"), actorID); err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "project_current_version_not_found"})
	}
	return c.JSON(http.StatusOK, map[string]bool{"ok": true})
}

func (h AdminContentHandler) UnpublishProject(c echo.Context) error {
	actorID, actorErr := requireAdminActorID(c)
	if actorErr != nil {
		return actorErr
	}
	if err := h.store.UnpublishProject(c.Request().Context(), c.Param("id"), actorID); err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "project_not_found"})
	}
	return c.JSON(http.StatusOK, map[string]bool{"ok": true})
}

func (h AdminContentHandler) GetCounts(c echo.Context) error {
	posts, err := h.counts.CountPosts(c.Request().Context(), true)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed_to_load_posts"})
	}
	projects, err := h.counts.CountProjects(c.Request().Context(), true)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed_to_load_projects"})
	}
	return c.JSON(http.StatusOK, map[string]int{
		"postCount":    posts,
		"projectCount": projects,
	})
}

func (h AdminContentHandler) ListTags(c echo.Context) error {
	return c.JSON(http.StatusOK, h.store.ListTags(c.Request().Context()))
}

func (h AdminContentHandler) CreateTag(c echo.Context) error {
	var req struct {
		Name string `json:"name"`
		Slug string `json:"slug"`
	}
	if err := c.Bind(&req); err != nil || strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.Slug) == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
	}
	tag, err := h.store.CreateTag(c.Request().Context(), req.Name, req.Slug)
	if err != nil {
		if store.IsInvalidInput(err) {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		}
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed_to_create_tag"})
	}
	return c.JSON(http.StatusCreated, store.TagDTO{ID: tag.ID, Name: tag.Name, Slug: tag.Slug})
}

func (h AdminContentHandler) UpdateTag(c echo.Context) error {
	var req struct {
		Name string `json:"name"`
		Slug string `json:"slug"`
	}
	if err := c.Bind(&req); err != nil || strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.Slug) == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
	}
	tag, err := h.store.UpdateTag(c.Request().Context(), c.Param("id"), req.Name, req.Slug)
	if err != nil {
		if store.IsInvalidInput(err) {
			return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		}
		return c.JSON(http.StatusNotFound, map[string]string{"error": "tag_not_found"})
	}
	return c.JSON(http.StatusOK, store.TagDTO{ID: tag.ID, Name: tag.Name, Slug: tag.Slug})
}

func (h AdminContentHandler) DeleteTag(c echo.Context) error {
	if err := h.store.DeleteTag(c.Request().Context(), c.Param("id")); err != nil {
		return c.JSON(http.StatusNotFound, map[string]string{"error": "tag_not_found"})
	}
	return c.JSON(http.StatusOK, map[string]bool{"ok": true})
}
