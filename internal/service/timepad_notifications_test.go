package service

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/VsemoGosi-Adventure/events/internal/storage"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestTimepadNotificationsMatchEventInterests(t *testing.T) {
	eventID, recipient := uuid.New(), uuid.New()
	lat, lng := 55.76, 37.65
	event := storage.NewTimepadEvent{
		ID: pgtype.UUID{Bytes: eventID, Valid: true}, Title: "Квиз по кино",
		Tags:     []string{"category:Игры и квизы", "interest:cinema", "interest:quizzes"},
		Latitude: &lat, Longitude: &lng, Active: true,
	}
	calls := 0
	lookup := func(_ context.Context, latitude, longitude float64, radius int, interests []string) ([]uuid.UUID, error) {
		calls++
		if latitude != lat || longitude != lng || radius != 3000 ||
			!slices.Equal(interests, []string{"cinema", "quizzes"}) {
			t.Fatalf("unexpected lookup: %v, %v, %v, %v", latitude, longitude, radius, interests)
		}
		return []uuid.UUID{recipient, recipient}, nil
	}
	messages, err := TimepadNotifications(t.Context(), event, 3000, lookup)
	if err != nil || len(messages) != 1 || messages[0].Recipient != recipient {
		t.Fatalf("notifications = %v, error = %v", messages, err)
	}
	var payload struct {
		Type    string
		Body    string
		Payload map[string]uuid.UUID
	}
	if err := json.Unmarshal(messages[0].Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Type != "nearby_event" || payload.Body != event.Title || payload.Payload["event_id"] != eventID {
		t.Fatalf("unexpected notification payload: %+v", payload)
	}
	event.Tags = []string{"category:Кино"}
	messages, err = TimepadNotifications(t.Context(), event, 3000, lookup)
	if err != nil || len(messages) != 0 || calls != 1 {
		t.Fatalf("notifications without interest tags = %v, error = %v, lookups = %d", messages, err, calls)
	}
}
