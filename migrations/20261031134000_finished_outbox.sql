-- +goose Up
CREATE TABLE events.finished_outbox (
    event_id UUID PRIMARY KEY REFERENCES events.events(id) ON DELETE CASCADE,
    queued_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- +goose Down
DROP TABLE events.finished_outbox;
