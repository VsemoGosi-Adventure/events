-- +goose Up
CREATE TABLE events.notification_outbox (
    request_id UUID PRIMARY KEY,
    recipient_id UUID NOT NULL,
    payload JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE events.notification_outbox;
