-- name: QueueEventReminders :exec
WITH due AS (
    SELECT e.id AS event_id, p.user_id, e.title, e.starts_at
    FROM events.events e
    JOIN events.event_participants p ON p.event_id = e.id AND p.status = 'joined'
    WHERE e.status = 'active'
      AND e.starts_at > NOW() AND e.starts_at <= NOW() + INTERVAL '30 minutes'
      AND COALESCE(e.ends_at, e.starts_at + INTERVAL '12 hours') > NOW()
      AND NOT EXISTS (
          SELECT 1 FROM events.event_reminders r WHERE r.event_id = e.id AND r.user_id = p.user_id
      )
    ORDER BY e.starts_at, e.id, p.user_id
    LIMIT 500 FOR SHARE OF e, p SKIP LOCKED
), recorded AS (
    INSERT INTO events.event_reminders (event_id, user_id)
    SELECT event_id, user_id FROM due
    ON CONFLICT DO NOTHING
    RETURNING event_id, user_id
), messages AS (
    SELECT gen_random_uuid() AS request_id, due.*
    FROM due JOIN recorded USING (event_id, user_id)
)
INSERT INTO events.notification_outbox (request_id, recipient_id, payload)
SELECT request_id, user_id, jsonb_build_object(
    'schema_version', 1,
    'request_id', request_id,
    'recipient_user_id', user_id,
    'source', 'events',
    'type', 'event_reminder',
    'occurred_at', NOW(),
    'title', 'Встреча скоро начнётся',
    'body', title,
    'payload', jsonb_build_object('event_id', event_id, 'starts_at', starts_at)
)
FROM messages;
