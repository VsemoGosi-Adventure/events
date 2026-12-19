package main

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/VsemoGosi-Adventure/events/internal/service"
	"github.com/VsemoGosi-Adventure/events/internal/storage"
	"github.com/jackc/pgx/v5"
)

func runTimepadNotifications(ctx context.Context, store *storage.Storage, radius int, lookup service.RecipientLookup) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for ctx.Err() == nil {
				event, err := store.NextTimepadNotification(ctx)
				if errors.Is(err, pgx.ErrNoRows) {
					break
				}
				if err != nil {
					slog.Error("read new Timepad event for notification", "error", err)
					break
				}
				messages, err := service.TimepadNotifications(ctx, event, radius, lookup)
				if err != nil {
					slog.Warn("match recipients for new Timepad event", "error", err)
					if err := store.RetryTimepadNotification(ctx, event); err != nil {
						slog.Error("reschedule new Timepad event notification", "error", err)
						break
					}
					continue
				}
				if err := store.CompleteTimepadNotification(ctx, event, messages); err != nil {
					slog.Error("enqueue new Timepad event notifications", "error", err)
					break
				}
			}
		}
	}
}
