package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/VsemoGosi-Adventure/events/internal/consumer"
	"github.com/jackc/pgx/v5/pgtype"
)

// UpsertCrawledEvent saves a crawled event and its location atomically.
func (s *Storage) UpsertCrawledEvent(ctx context.Context, event consumer.CrawledEventMessage) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin crawled event transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	// The payload has no location ID. A stable event-based key lets re-deliveries
	// update the same location without creating orphan rows.
	key := sha256.Sum256([]byte(event.ExternalSource + "\x00" + event.ExternalSourceID))
	locationKey := "crawled:" + hex.EncodeToString(key[:])

	var locationID pgtype.UUID
	err = tx.QueryRow(ctx, `
INSERT INTO events.locations (name, address, coordinates, external_source_id)
VALUES ($1, $2, ST_SetSRID(ST_MakePoint($4::float8, $3::float8), 4326)::geography, $5)
ON CONFLICT (external_source_id) DO UPDATE SET
    name = EXCLUDED.name,
    address = EXCLUDED.address,
    coordinates = EXCLUDED.coordinates,
    updated_at = NOW()
RETURNING id`, event.Location.Name, event.Location.Address,
		event.Location.Latitude, event.Location.Longitude, locationKey).Scan(&locationID)
	if err != nil {
		return fmt.Errorf("upsert crawled event location: %w", err)
	}

	var newTimepad bool
	if s.notifyNewTimepad && strings.EqualFold(event.ExternalSource, "timepad") {
		// The location upsert serializes imports of the same source event.
		err = tx.QueryRow(ctx, `
SELECT NOT EXISTS (
    SELECT 1 FROM events.events WHERE external_source = $1 AND external_source_id = $2
)`, event.ExternalSource, event.ExternalSourceID).Scan(&newTimepad)
		if err != nil {
			return fmt.Errorf("check whether Timepad event is new: %w", err)
		}
	}

	tags := event.Tags
	if tags == nil {
		tags = []string{}
	}
	var eventID pgtype.UUID
	err = tx.QueryRow(ctx, `
INSERT INTO events.events
    (location_id, title, description, starts_at, ends_at, max_participants,
     external_url, external_source, external_source_id, join_policy, tags)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
ON CONFLICT (external_source, external_source_id) DO UPDATE SET
    location_id = EXCLUDED.location_id,
    title = EXCLUDED.title,
    description = EXCLUDED.description,
    starts_at = EXCLUDED.starts_at,
    ends_at = EXCLUDED.ends_at,
    max_participants = EXCLUDED.max_participants,
    external_url = EXCLUDED.external_url,
    join_policy = EXCLUDED.join_policy,
    updated_at = NOW()
RETURNING id`,
		locationID, event.Title, nullableText(event.Description), event.StartsAt,
		event.EndsAt, event.MaxParticipants, nullableText(event.ExternalURL),
		event.ExternalSource, event.ExternalSourceID, event.JoinPolicy, tags).Scan(&eventID)
	if err != nil {
		return fmt.Errorf("upsert crawled event: %w", err)
	}
	// The upsert now holds the event lock. A new statement sees any completed
	// classification that committed while the upsert was waiting for that lock.
	_, err = tx.Exec(ctx, `
UPDATE events.events e SET tags = $2
WHERE e.id = $1 AND e.tags IS DISTINCT FROM $2 AND NOT EXISTS (
    SELECT 1 FROM events.category_jobs j
    WHERE j.event_id = e.id AND j.input_key = $3 AND j.available_at IS NULL
)`, eventID, tags, event.CategoryInputKey)
	if err != nil {
		return fmt.Errorf("refresh crawled event tags: %w", err)
	}
	if event.CategoryInputKey == "" {
		_, err = tx.Exec(ctx, "DELETE FROM events.category_jobs WHERE event_id = $1", eventID)
	} else {
		_, err = tx.Exec(ctx, `
INSERT INTO events.category_jobs (event_id, input_key) VALUES ($1, $2)
ON CONFLICT (event_id) DO UPDATE SET input_key = EXCLUDED.input_key, available_at = NOW(), lease_token = NULL
WHERE events.category_jobs.input_key <> EXCLUDED.input_key`, eventID, event.CategoryInputKey)
	}
	if err != nil {
		return fmt.Errorf("update event category job: %w", err)
	}
	if newTimepad {
		if _, err := tx.Exec(ctx, "INSERT INTO events.new_timepad_notifications (event_id) VALUES ($1)", eventID); err != nil {
			return fmt.Errorf("enqueue new Timepad event notification: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit crawled event: %w", err)
	}
	return nil
}

func nullableText(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}
