package service

import (
	"context"
	"encoding/json"
	"time"

	"github.com/VsemoGosi-Adventure/events/internal/storage"
	"github.com/google/uuid"
)

func TimepadNotifications(ctx context.Context, event storage.NewTimepadEvent, radius int, lookup RecipientLookup) ([]storage.Notification, error) {
	interests := eventInterestSlugs(event.Tags)
	if !event.Active || event.Latitude == nil || event.Longitude == nil || len(interests) == 0 {
		return nil, nil
	}
	recipients, err := lookup(ctx, *event.Latitude, *event.Longitude, radius, interests)
	if err != nil {
		return nil, err
	}

	eventID := uuid.UUID(event.ID.Bytes)
	now := time.Now().UTC()
	messages := make([]storage.Notification, 0, len(recipients))
	seen := make(map[uuid.UUID]bool, len(recipients))
	for _, recipient := range recipients {
		if recipient == uuid.Nil || seen[recipient] {
			continue
		}
		seen[recipient] = true
		id := uuid.New()
		payload, err := json.Marshal(map[string]any{
			"schema_version": 1, "request_id": id, "recipient_user_id": recipient,
			"source": "events", "type": "nearby_event", "occurred_at": now,
			"title": "Новая встреча рядом", "body": event.Title,
			"payload": map[string]uuid.UUID{"event_id": eventID},
		})
		if err != nil {
			return nil, err
		}
		messages = append(messages, storage.Notification{ID: id, Recipient: recipient, Payload: payload})
	}
	return messages, nil
}
