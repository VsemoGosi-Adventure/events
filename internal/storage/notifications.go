package storage

import (
	"context"
	"errors"
	"time"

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
	ping, err := s.Queries.WithTx(tx).CreatePing(ctx, args)
	if err != nil {
		return db.EventsPing{}, err
	}
	messages, err := prepare(ping)
	if err != nil {
		return db.EventsPing{}, err
	}
	for _, message := range messages {
		if _, err := tx.Exec(ctx, "INSERT INTO events.notification_outbox (request_id, recipient_id, payload) VALUES ($1, $2, $3)",
			message.ID, message.Recipient, message.Payload); err != nil {
			return db.EventsPing{}, err
		}
	}
	return ping, tx.Commit(ctx)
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
	err = tx.QueryRow(ctx, `SELECT request_id, recipient_id, payload FROM events.notification_outbox
		ORDER BY created_at, request_id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&message.ID, &message.Recipient, &message.Payload)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := publish(ctx, message.Recipient.String(), message.Payload); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM events.notification_outbox WHERE request_id = $1", message.ID); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}
