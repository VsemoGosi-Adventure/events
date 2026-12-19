package storage

import (
	"context"
	"errors"
	"time"

	"github.com/VsemoGosi-Adventure/events/internal/domain"
	"github.com/VsemoGosi-Adventure/events/internal/repo/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type Notification struct {
	ID        uuid.UUID
	Recipient uuid.UUID
	Payload   []byte
}

func (s *Storage) StorePing(ctx context.Context, args db.CreatePingParams, prepare func(db.EventsPing) ([]Notification, error)) (db.EventsPing, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return db.EventsPing{}, err
	}
	defer tx.Rollback(ctx)
	q := s.Queries.WithTx(tx)
	// Serialize the final seat check with JoinEvent, after recipient lookup.
	if _, err := q.LockEvent(ctx, args.EventID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.EventsPing{}, domain.ErrEventNotFound
		}
		return db.EventsPing{}, err
	}
	event, err := q.GetEventByID(ctx, args.EventID)
	if err != nil {
		return db.EventsPing{}, err
	}
	if event.MaxParticipants.Valid && event.CurrentMembers >= event.MaxParticipants.Int32 {
		return db.EventsPing{}, domain.ErrEventFull
	}
	ping, err := q.CreatePing(ctx, args)
	if err != nil {
		return db.EventsPing{}, err
	}
	messages, err := prepare(ping)
	if err != nil {
		return db.EventsPing{}, err
	}
	if err := enqueueNotifications(ctx, tx, messages); err != nil {
		return db.EventsPing{}, err
	}
	return ping, tx.Commit(ctx)
}

func enqueueNotifications(ctx context.Context, tx pgx.Tx, messages []Notification) error {
	for _, message := range messages {
		if _, err := tx.Exec(ctx, "INSERT INTO events.notification_outbox (request_id, recipient_id, payload) VALUES ($1, $2, $3)",
			message.ID, message.Recipient, message.Payload); err != nil {
			return err
		}
	}
	return nil
}

func (s *Storage) PublishNotification(ctx context.Context, publish func(context.Context, string, []byte) error) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	var message Notification
	var deliver bool
	err = tx.QueryRow(ctx, `
SELECT o.request_id, o.recipient_id, o.payload,
    CASE WHEN o.payload->>'type' = 'event_reminder' THEN EXISTS (
        SELECT 1 FROM events.events e
        JOIN events.event_participants p ON p.event_id = e.id
        WHERE e.id = (o.payload #>> '{payload,event_id}')::uuid
          AND p.user_id = o.recipient_id AND p.status = 'joined'
          AND e.status = 'active' AND e.starts_at > NOW()
          AND e.starts_at = (o.payload #>> '{payload,starts_at}')::timestamptz
    ) ELSE TRUE END
FROM events.notification_outbox o ORDER BY o.created_at, o.request_id LIMIT 1 FOR UPDATE OF o SKIP LOCKED`).Scan(
		&message.ID, &message.Recipient, &message.Payload, &deliver,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if deliver {
		if err := publish(ctx, message.Recipient.String(), message.Payload); err != nil {
			return false, err
		}
	}
	if _, err := tx.Exec(ctx, "DELETE FROM events.notification_outbox WHERE request_id = $1", message.ID); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}
