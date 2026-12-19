package main

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/VsemoGosi-Adventure/events/internal/repo/db"
	"github.com/VsemoGosi-Adventure/events/internal/storage"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/segmentio/kafka-go"
)

func runEventLifecycle(ctx context.Context, store *storage.Storage, writer *kafka.Writer) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		if err := store.Queries.FinishExpiredEvents(ctx); err != nil {
			slog.Error("finish expired events", "error", err)
		}
		for range 250 {
			err := publishFinishedEvent(ctx, store, writer)
			if errors.Is(err, pgx.ErrNoRows) {
				break
			}
			if err != nil {
				slog.Error("publish finished event", "error", err)
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func publishFinishedEvent(ctx context.Context, store *storage.Storage, writer *kafka.Writer) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return store.InTransaction(ctx, func(q *db.Queries) error {
		id, err := q.NextFinishedEvent(ctx)
		if err != nil {
			return err
		}
		key := uuid.UUID(id.Bytes).String()
		if err := writer.WriteMessages(ctx, kafka.Message{Key: []byte(key), Value: []byte(key)}); err != nil {
			return err
		}
		return q.AckFinishedEvent(ctx, id)
	})
}
