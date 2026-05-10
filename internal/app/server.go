// Package app wires together all server dependencies and provides the
// application entry point for the API server including background workers.
package app

import (
	"context"
	"log/slog"

	"github.com/hyunbridge/website/backend/internal/auth"
	"github.com/hyunbridge/website/backend/internal/config"
	httpx "github.com/hyunbridge/website/backend/internal/http"
	"github.com/hyunbridge/website/backend/internal/http/handler"
	"github.com/hyunbridge/website/backend/internal/platform/objectstorage"
	"github.com/hyunbridge/website/backend/internal/publiccontent"
	"github.com/hyunbridge/website/backend/internal/store"
	"github.com/labstack/echo/v4"
)

func NewServer(cfg config.Config, logger *slog.Logger) (*echo.Echo, func() error, error) {
	postgresStore, err := store.NewPostgresStoreWithOptions(
		context.Background(),
		cfg.PostgresDSN,
		cfg.PostgresSchema,
		store.PostgresOptions{
			AutoMigrate:     cfg.PostgresAutoMigrate,
			MaxOpenConns:    cfg.PostgresMaxOpenConns,
			MaxIdleConns:    cfg.PostgresMaxIdleConns,
			ConnMaxLifetime: cfg.PostgresConnMaxLifetime,
		},
	)
	if err != nil {
		return nil, nil, err
	}

	var workspaceStore store.WorkspaceStore = postgresStore
	publicService := publiccontent.NewService(workspaceStore, nil, nil)
	tokenService := auth.NewTokenService(cfg)
	storageClient := objectstorage.New(cfg)

	var identityProfileStore store.IdentityProfileStore
	if typedStore, ok := workspaceStore.(store.IdentityProfileStore); ok {
		identityProfileStore = typedStore
	}
	var assetAdminStore store.AssetAdminStore
	if typedStore, ok := workspaceStore.(store.AssetAdminStore); ok {
		assetAdminStore = typedStore
	}

	stopAssetDeleteGCWorker := startAssetDeleteGCWorker(cfg, logger, postgresStore, storageClient)
	router := httpx.NewRouter(cfg, logger, httpx.RouterDependencies{
		HealthHandler:           handler.NewHealthHandler(cfg, postgresStore),
		ContentHandler:          handler.NewContentHandler(publicService),
		AuthHandler:             handler.NewAuthHandler(cfg, tokenService, workspaceStore, workspaceStore),
		AdminContentHandler:     handler.NewAdminContentHandler(workspaceStore),
		AdminHomeHandler:        handler.NewAdminHomeHandler(workspaceStore),
		PublicHomeHandler:       handler.NewPublicHomeHandler(publicService),
		PublicSiteExportHandler: handler.NewPublicSiteExportHandler(publicService),
		AdminProfileHandler:     handler.NewAdminProfileHandler(workspaceStore, identityProfileStore),
		InfrastructureHandler:   handler.NewInfrastructureHandler(cfg, assetAdminStore),
	})

	shutdown := func() error {
		stopAssetDeleteGCWorker()
		postgresStore.Close()
		return nil
	}

	return router, shutdown, nil
}
