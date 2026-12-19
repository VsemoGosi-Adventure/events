package storage

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type NewTimepadEvent struct {
	ID        pgtype.UUID
	Title     string
	Tags      []string
	Latitude  *float64
	Longitude *float64
	UpdatedAt time.Time
	Active    bool
}

func (s *Storage) NextTimepadNotification(ctx context.Context) (NewTimepadEvent, error) {
	var event NewTimepadEvent
	err := s.pool.QueryRow(ctx, `
SELECT e.id, e.title, e.tags, ST_Y(l.coordinates::geometry), ST_X(l.coordinates::geometry), e.updated_at,
       e.status = 'active' AND COALESCE(e.ends_at, e.starts_at + INTERVAL '12 hours') > NOW() AS active
FROM events.new_timepad_notifications n
JOIN events.events e ON e.id = n.event_id
JOIN events.locations l ON l.id = e.location_id
LEFT JOIN events.category_jobs c ON c.event_id = e.id
WHERE n.available_at <= NOW()
  AND (c.available_at IS NULL OR e.status <> 'active'
       OR COALESCE(e.ends_at, e.starts_at + INTERVAL '12 hours') <= NOW())
ORDER BY n.available_at, n.event_id LIMIT 1`).Scan(
		&event.ID, &event.Title, &event.Tags, &event.Latitude, &event.Longitude, &event.UpdatedAt, &event.Active,
	)
	return event, err
}

func (s *Storage) RetryTimepadNotification(ctx context.Context, event NewTimepadEvent) error {
	_, err := s.pool.Exec(ctx, `
UPDATE events.new_timepad_notifications SET available_at = NOW() + INTERVAL '1 minute'
WHERE event_id = $1`, event.ID)
	return err
}

func (s *Storage) CompleteTimepadNotification(ctx context.Context, event NewTimepadEvent, messages []Notification) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var active bool
	err = tx.QueryRow(ctx, `
SELECT status = 'active' AND COALESCE(ends_at, starts_at + INTERVAL '12 hours') > NOW()
FROM events.events WHERE id = $1 AND updated_at = $2 FOR UPDATE`, event.ID, event.UpdatedAt).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	result, err := tx.Exec(ctx, "DELETE FROM events.new_timepad_notifications WHERE event_id = $1", event.ID)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return nil
	}
	if active {
		if err := enqueueNotifications(ctx, tx, messages); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
