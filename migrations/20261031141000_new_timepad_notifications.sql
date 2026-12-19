-- +goose Up
CREATE TABLE events.new_timepad_notifications (
    event_id UUID PRIMARY KEY REFERENCES events.events(id) ON DELETE CASCADE,
    available_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX new_timepad_notifications_available_idx
    ON events.new_timepad_notifications (available_at, event_id);

-- +goose Down
DROP TABLE events.new_timepad_notifications;
