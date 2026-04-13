package publiccontent

import (
	"context"
	"errors"
	"testing"

	"github.com/hyunbridge/website/backend/internal/store"
)

type stubPublishedContentStore struct{}

func (stubPublishedContentStore) GetPublishedHomeDocument() (store.HomeDocumentDTO, error) {
	return store.HomeDocumentDTO{ID: "home"}, nil
}

func (stubPublishedContentStore) ListPostDTOsFiltered(includeDraft bool, page int, pageSize int, tagID string) []store.PostDTO {
	return []store.PostDTO{
		{
			ID:    "post-1",
			Slug:  "first-post",
			Title: "First Post",
			Tags: []store.TagDTO{
				{ID: "tag-1", Name: "Go", Slug: "go"},
			},
		},
	}
}

func (stubPublishedContentStore) GetPostDTOBySlug(slug string, includeDraft bool) (store.PostDTO, error) {
	return store.PostDTO{}, store.ErrNotFound()
}

func (stubPublishedContentStore) GetPublishedPostVersionByID(versionID string) (store.PostVersionDTO, error) {
	return store.PostVersionDTO{}, store.ErrNotFound()
}

func (stubPublishedContentStore) ListTags() []store.TagDTO {
	return []store.TagDTO{
		{ID: "tag-1", Name: "Go", Slug: "go"},
		{ID: "tag-2", Name: "Astro", Slug: "astro"},
	}
}

func (stubPublishedContentStore) ListProjectDTOs(includeDraft bool) []store.ProjectDTO {
	return []store.ProjectDTO{
		{
			ID:    "project-1",
			Slug:  "first-project",
			Title: "First Project",
			Tags: []store.TagDTO{
				{ID: "tag-2", Name: "Astro", Slug: "astro"},
			},
		},
	}
}

func (stubPublishedContentStore) GetProjectDTOBySlug(slug string, includeDraft bool) (store.ProjectDTO, error) {
	return store.ProjectDTO{}, store.ErrNotFound()
}

func (stubPublishedContentStore) GetPublishedProjectVersionByID(versionID string) (store.ProjectVersionDTO, error) {
	return store.ProjectVersionDTO{}, store.ErrNotFound()
}

type countingSnapshotStore struct {
	postsCalls    int
	projectsCalls int
	homeCalls     int
}

func (s *countingSnapshotStore) ListPosts(ctx context.Context, commitSHA string, page int, pageSize int, tagID string) ([]store.PostDTO, error) {
	s.postsCalls++
	return []store.PostDTO{
		{
			ID:    "post-1",
			Slug:  "first-post",
			Title: "First Post",
			Tags: []store.TagDTO{
				{ID: "tag-1", Name: "Go", Slug: "go"},
			},
		},
	}, nil
}

func (s *countingSnapshotStore) ListProjects(ctx context.Context, commitSHA string) ([]store.ProjectDTO, error) {
	s.projectsCalls++
	return []store.ProjectDTO{
		{
			ID:    "project-1",
			Slug:  "first-project",
			Title: "First Project",
			Tags: []store.TagDTO{
				{ID: "tag-2", Name: "Astro", Slug: "astro"},
			},
		},
	}, nil
}

func (s *countingSnapshotStore) GetPublishedHome(ctx context.Context, commitSHA string) (store.HomeDocumentDTO, error) {
	s.homeCalls++
	return store.HomeDocumentDTO{ID: "home"}, nil
}

type testLiveStateStore struct {
	commit string
}

func (s *testLiveStateStore) GetLiveState() (*liveState, error) {
	return &liveState{LiveCommitSHA: s.commit}, nil
}

type failingLiveStateStore struct {
	err error
}

func (s *failingLiveStateStore) GetLiveState() (*liveState, error) {
	return nil, s.err
}

type notFoundSnapshotStore struct {
	postsCalls int
}

func (s *notFoundSnapshotStore) ListPosts(ctx context.Context, commitSHA string, page int, pageSize int, tagID string) ([]store.PostDTO, error) {
	s.postsCalls++
	return nil, store.ErrNotFound()
}

func (s *notFoundSnapshotStore) ListProjects(ctx context.Context, commitSHA string) ([]store.ProjectDTO, error) {
	return nil, store.ErrNotFound()
}

func (s *notFoundSnapshotStore) GetPublishedHome(ctx context.Context, commitSHA string) (store.HomeDocumentDTO, error) {
	return store.HomeDocumentDTO{}, store.ErrNotFound()
}

type failingHomePublishedContentStore struct {
	stubPublishedContentStore
}

func (f failingHomePublishedContentStore) GetPublishedHomeDocument() (store.HomeDocumentDTO, error) {
	return store.HomeDocumentDTO{}, errors.New("db unavailable")
}

func TestServiceUsesLiveSnapshotForLiveContent(t *testing.T) {
	t.Parallel()

	snapshots := &countingSnapshotStore{}
	live := &testLiveStateStore{commit: "commit-a"}
	service := NewService(stubPublishedContentStore{}, snapshots, live)

	posts, err := service.ListPosts(context.Background(), "", 1, 10, "")
	if err != nil {
		t.Fatalf("ListPosts returned error: %v", err)
	}
	if len(posts) != 1 {
		t.Fatalf("expected 1 post, got %d", len(posts))
	}

	tags, err := service.ListTags(context.Background(), "")
	if err != nil {
		t.Fatalf("ListTags returned error: %v", err)
	}
	if len(tags) != 2 {
		t.Fatalf("expected 2 tags, got %d", len(tags))
	}

	if snapshots.postsCalls != 1 || snapshots.projectsCalls != 1 || snapshots.homeCalls != 1 {
		t.Fatalf("expected live content to use git snapshot once, got posts=%d projects=%d home=%d", snapshots.postsCalls, snapshots.projectsCalls, snapshots.homeCalls)
	}
}

func TestServiceLoadsExplicitSnapshotByCommit(t *testing.T) {
	t.Parallel()

	snapshots := &countingSnapshotStore{}
	live := &testLiveStateStore{commit: "commit-a"}
	service := NewService(stubPublishedContentStore{}, snapshots, live)

	posts, err := service.ListPosts(context.Background(), "commit-a", 1, 10, "")
	if err != nil {
		t.Fatalf("ListPosts returned error: %v", err)
	}
	if len(posts) != 1 {
		t.Fatalf("expected 1 post from snapshot, got %d", len(posts))
	}

	if snapshots.postsCalls != 1 {
		t.Fatalf("expected explicit snapshot post load, got %d", snapshots.postsCalls)
	}
}

func TestGetCurrentSiteSnapshotUsesLiveCommitSnapshot(t *testing.T) {
	t.Parallel()

	snapshots := &countingSnapshotStore{}
	live := &testLiveStateStore{commit: "commit-a"}
	service := NewService(stubPublishedContentStore{}, snapshots, live)

	snapshot, err := service.GetCurrentSiteSnapshot(context.Background())
	if err != nil {
		t.Fatalf("GetCurrentSiteSnapshot returned error: %v", err)
	}
	if snapshot == nil {
		t.Fatal("expected live site snapshot")
	}
	if snapshot.CommitSHA != "commit-a" {
		t.Fatalf("expected commit-a, got %q", snapshot.CommitSHA)
	}
	if snapshots.postsCalls != 1 || snapshots.projectsCalls != 1 || snapshots.homeCalls != 1 {
		t.Fatalf("expected live snapshot load, got posts=%d projects=%d home=%d", snapshots.postsCalls, snapshots.projectsCalls, snapshots.homeCalls)
	}
}

func TestServiceFallsBackToCurrentWhenLiveStateLookupFails(t *testing.T) {
	t.Parallel()

	snapshots := &countingSnapshotStore{}
	live := &failingLiveStateStore{err: errors.New("live state unavailable")}
	service := NewService(stubPublishedContentStore{}, snapshots, live)

	posts, err := service.ListPosts(context.Background(), "", 1, 10, "")
	if err != nil {
		t.Fatalf("ListPosts returned error: %v", err)
	}
	if len(posts) != 1 {
		t.Fatalf("expected fallback post list, got %d", len(posts))
	}
	if snapshots.postsCalls != 0 {
		t.Fatalf("expected no snapshot call when live state lookup fails, got %d", snapshots.postsCalls)
	}
}

func TestServiceFallsBackToCurrentWhenLiveSnapshotIsMissing(t *testing.T) {
	t.Parallel()

	snapshots := &notFoundSnapshotStore{}
	live := &testLiveStateStore{commit: "missing-commit"}
	service := NewService(stubPublishedContentStore{}, snapshots, live)

	posts, err := service.ListPosts(context.Background(), "", 1, 10, "")
	if err != nil {
		t.Fatalf("ListPosts returned error: %v", err)
	}
	if len(posts) != 1 {
		t.Fatalf("expected fallback post list, got %d", len(posts))
	}
	if snapshots.postsCalls != 1 {
		t.Fatalf("expected one snapshot attempt, got %d", snapshots.postsCalls)
	}
}

func TestServiceReturnsNotFoundForExplicitMissingSnapshot(t *testing.T) {
	t.Parallel()

	snapshots := &notFoundSnapshotStore{}
	service := NewService(stubPublishedContentStore{}, snapshots, nil)

	_, err := service.ListPosts(context.Background(), "missing-commit", 1, 10, "")
	if !errors.Is(err, store.ErrNotFound()) {
		t.Fatalf("expected store.ErrNotFound, got %v", err)
	}
}

func TestGetHomeReturnsFallbackDocumentWhenPublishedHomeLoadFails(t *testing.T) {
	t.Parallel()

	service := NewService(failingHomePublishedContentStore{}, nil, nil)

	document, err := service.GetHome(context.Background(), "")
	if err != nil {
		t.Fatalf("GetHome returned error: %v", err)
	}
	if document.Status != "draft" {
		t.Fatalf("expected draft fallback document, got %q", document.Status)
	}
	if len(document.Notices) == 0 {
		t.Fatal("expected fallback notice")
	}
	if document.Notices[0]["code"] != "failed-to-load-home" {
		t.Fatalf("expected failed-to-load-home notice, got %q", document.Notices[0]["code"])
	}
}
