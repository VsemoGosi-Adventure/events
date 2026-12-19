package main

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/VsemoGosi-Adventure/events/internal/config"
	"github.com/VsemoGosi-Adventure/events/internal/consumer"
	"github.com/VsemoGosi-Adventure/events/internal/storage"
	"github.com/VsemoGosi-Adventure/events/internal/storage/postgres"
	"github.com/jackc/pgx/v5"
)

func runCategoryWorker(ctx context.Context, cfg *config.Config) error {
	if strings.TrimSpace(cfg.CategoryURL) == "" || strings.TrimSpace(cfg.CategoryModel) == "" {
		return errors.New("CATEGORY_MODEL_URL and CATEGORY_MODEL are required for classify-timepad")
	}
	pool, err := postgres.OpenPostgresPool(ctx, cfg.PostgresConfig)
	if err != nil {
		return err
	}
	store := storage.NewStorage(pool)
	defer store.Close()
	categorizer := consumer.NewCategorizer(cfg.CategoryURL, cfg.CategoryModel)
	slog.Info("starting Timepad category worker")
	for ctx.Err() == nil {
		job, err := store.ClaimCategoryJob(ctx)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			waitForCategoryJobs(ctx, time.Second)
		case err != nil:
			slog.Warn("claim event category job", "error", err)
			waitForCategoryJobs(ctx, 5*time.Second)
		default:
			tags, err := categorizer.Classify(ctx, job.Event)
			if err != nil {
				slog.Warn("classify Timepad event", "error", err)
				if err := store.RetryCategoryJob(ctx, job, time.Minute); err != nil {
					slog.Warn("reschedule event category job", "error", err)
				}
				waitForCategoryJobs(ctx, 5*time.Second)
			} else if err := store.CompleteCategoryJob(ctx, job, tags); err != nil {
				slog.Warn("complete event category job", "error", err)
				waitForCategoryJobs(ctx, time.Second)
			}
		}
	}
	return nil
}

func waitForCategoryJobs(ctx context.Context, delay time.Duration) {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}
