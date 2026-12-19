package storage

import (
	"context"
	"errors"
	"time"

	"github.com/VsemoGosi-Adventure/events/internal/consumer"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type CategoryJob struct {
	EventID pgtype.UUID
	Token   pgtype.UUID
	Event   consumer.CrawledEventMessage
}

func (s *Storage) ClaimCategoryJob(ctx context.Context) (CategoryJob, error) {
	job := CategoryJob{Token: pgtype.UUID{Bytes: uuid.New(), Valid: true}}
	err := s.pool.QueryRow(ctx, `
WITH candidate AS (
    SELECT event_id FROM events.category_jobs
    WHERE available_at <= NOW()
    ORDER BY available_at, event_id LIMIT 1 FOR UPDATE SKIP LOCKED
), claimed AS (
    UPDATE events.category_jobs j SET available_at = NOW() + INTERVAL '1 minute', lease_token = $1
    FROM candidate c WHERE j.event_id = c.event_id
    RETURNING j.event_id
)
SELECT e.id, e.title, COALESCE(e.description, ''), e.tags
FROM claimed c JOIN events.events e ON e.id = c.event_id`, job.Token).Scan(
		&job.EventID, &job.Event.Title, &job.Event.Description, &job.Event.Tags,
	)
	return job, err
}

func (s *Storage) RetryCategoryJob(ctx context.Context, job CategoryJob, delay time.Duration) error {
	_, err := s.pool.Exec(ctx, `
UPDATE events.category_jobs SET available_at = NOW() + $3::double precision * INTERVAL '1 second', lease_token = NULL
WHERE event_id = $1 AND lease_token = $2`, job.EventID, job.Token, delay.Seconds())
	return err
}

func (s *Storage) CompleteCategoryJob(ctx context.Context, job CategoryJob, tags []string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	// Match the import transaction's lock order. An updated card resets its lease.
	var eventID pgtype.UUID
	err = tx.QueryRow(ctx, "SELECT id FROM events.events WHERE id = $1 FOR UPDATE", job.EventID).Scan(&eventID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	result, err := tx.Exec(ctx, `
UPDATE events.category_jobs SET available_at = NULL, lease_token = NULL
WHERE event_id = $1 AND lease_token = $2`, eventID, job.Token)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, "UPDATE events.events SET tags = $2, updated_at = NOW() WHERE id = $1", eventID, tags); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
