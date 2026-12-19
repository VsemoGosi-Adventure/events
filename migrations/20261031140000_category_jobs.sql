-- +goose Up
CREATE TABLE events.category_jobs (
    event_id UUID PRIMARY KEY REFERENCES events.events(id) ON DELETE CASCADE,
    input_key TEXT NOT NULL,
    available_at TIMESTAMPTZ DEFAULT NOW(),
    lease_token UUID
);
CREATE INDEX category_jobs_available_idx ON events.category_jobs (available_at, event_id)
WHERE available_at IS NOT NULL;

-- +goose Down
DROP TABLE events.category_jobs;
