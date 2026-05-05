package app

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/hyunbridge/website/backend/internal/config"
	"github.com/hyunbridge/website/backend/internal/platform/objectstorage"
	"github.com/hyunbridge/website/backend/internal/store"
)

func startAssetDeleteGCWorker(cfg config.Config, logger *slog.Logger, postgresStore *store.PostgresStore, storage objectstorage.Client) func() {
	if postgresStore == nil {
		return func() {}
	}
	if !storage.IsConfigured() {
		logger.Info("asset gc worker disabled: object storage not configured")
		return func() {}
	}
	workerCtx, stop := context.WithCancel(context.Background())
	var wg sync.WaitGroup

	runCycle := func() {
		ctx, cancel := context.WithTimeout(workerCtx, 30*time.Second)
		defer cancel()

		result, err := postgresStore.ProcessAssetDeleteJobs(ctx, storage, cfg.AssetGCBatchSize, cfg.AssetGCMaxAttempts)
		if err != nil {
			logger.Warn("asset gc cycle failed", "error", err)
			return
		}
		if result.Attempted == 0 {
			return
		}
		logger.Info("asset gc cycle completed",
			"attempted", result.Attempted,
			"succeeded", result.Succeeded,
			"failed", result.Failed,
			"abandoned", result.Abandoned,
		)
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		runCycle()

		ticker := time.NewTicker(cfg.AssetGCInterval)
		defer ticker.Stop()
		for {
			select {
			case <-workerCtx.Done():
				return
			case <-ticker.C:
				// Deletions are retried out of band so request handlers can record intent
				// without blocking on object-storage availability.
				runCycle()
			}
		}
	}()

	return func() {
		stop()
		wg.Wait()
	}
}
