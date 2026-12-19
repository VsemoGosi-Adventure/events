-- name: GetNearbyEvents :many
SELECT 
    e.id, e.location_id, e.title, e.description, e.starts_at, e.ends_at, e.max_participants, e.status, e.is_crawled, e.external_url, e.created_at, e.updated_at,
    l.id AS loc_id, l.name AS loc_name, l.address AS loc_address, e.tags,
    ST_Y(l.coordinates::geometry)::float8 AS loc_lat,
    ST_X(l.coordinates::geometry)::float8 AS loc_lng,
    ST_Distance(l.coordinates, ST_MakePoint(@user_lng::float8, @user_lat::float8)::geography)::float8 AS distance_meters,
    COALESCE(COUNT(DISTINCT ep.id) FILTER (WHERE ep.status = 'joined'), 0)::int AS current_members,
    cardinality(ARRAY(
        SELECT unnest(e.tags) INTERSECT SELECT unnest(sqlc.arg(interest_tags)::text[])
    ))::int AS interest_matches
FROM events.events e
JOIN events.locations l ON e.location_id = l.id
LEFT JOIN events.event_participants ep ON e.id = ep.event_id AND ep.status = 'joined'
WHERE e.status = 'active'
  AND COALESCE(e.ends_at, e.starts_at + INTERVAL '12 hours') > NOW()
  AND ST_DWithin(l.coordinates, ST_MakePoint(@user_lng::float8, @user_lat::float8)::geography, @radius_meters::float8)
  AND (cardinality(sqlc.arg(filter_interest_tags)::text[]) = 0 OR e.tags && sqlc.arg(filter_interest_tags)::text[])
  AND (
      cardinality(sqlc.arg(category_tags)::text[]) = 0
      OR e.tags && sqlc.arg(category_tags)::text[]
      OR (sqlc.arg(include_uncategorized)::boolean AND NOT EXISTS (
          SELECT 1 FROM unnest(e.tags) AS tag WHERE tag LIKE 'category:%'
      ))
  )
GROUP BY e.id, l.id
ORDER BY CASE WHEN sqlc.arg(sort_by_time)::boolean THEN e.starts_at END ASC,
    interest_matches DESC, distance_meters ASC, e.starts_at ASC, e.id ASC
LIMIT @limit_val::int OFFSET @offset_val::int;


-- name: GetEventByID :one
SELECT 
    e.id, e.location_id, e.title, e.description, e.starts_at, e.ends_at, e.max_participants, e.status, e.is_crawled, e.external_url, e.created_at, e.updated_at,
    l.id AS loc_id, l.name AS loc_name, l.address AS loc_address, e.tags,
    COALESCE(ST_Y(l.coordinates::geometry), 0)::float8 AS loc_lat,
    COALESCE(ST_X(l.coordinates::geometry), 0)::float8 AS loc_lng,
    (l.coordinates IS NOT NULL)::boolean AS has_coordinates,
    COALESCE(COUNT(DISTINCT ep.id) FILTER (WHERE ep.status = 'joined'), 0)::int AS current_members
FROM events.events e
JOIN events.locations l ON e.location_id = l.id
LEFT JOIN events.event_participants ep ON e.id = ep.event_id AND ep.status = 'joined'
WHERE e.id = @event_id::uuid
GROUP BY e.id, l.id;


-- name: GetMyEvents :many
SELECT 
    e.id, e.location_id, e.title, e.description, e.starts_at, e.ends_at, e.max_participants, e.status, e.is_crawled, e.external_url, e.created_at, e.updated_at,
    l.id AS loc_id, l.name AS loc_name, l.address AS loc_address, e.tags,
    COALESCE(ST_Y(l.coordinates::geometry), 0)::float8 AS loc_lat,
    COALESCE(ST_X(l.coordinates::geometry), 0)::float8 AS loc_lng,
    (l.coordinates IS NOT NULL)::boolean AS has_coordinates,
    COALESCE(COUNT(DISTINCT ep_all.id) FILTER (WHERE ep_all.status = 'joined'), 0)::int AS current_members
FROM events.event_participants ep
JOIN events.events e ON ep.event_id = e.id
JOIN events.locations l ON e.location_id = l.id
LEFT JOIN events.event_participants ep_all ON e.id = ep_all.event_id AND ep_all.status = 'joined'
WHERE ep.user_id = @user_id::uuid 
  AND ep.status = 'joined'
GROUP BY e.id, l.id
ORDER BY e.starts_at ASC
LIMIT @limit_val::int OFFSET @offset_val::int;

-- name: LockEvent :one
SELECT id FROM events.events WHERE id = $1 FOR UPDATE;


-- name: UpsertParticipant :exec
INSERT INTO events.event_participants (event_id, user_id, status, joined_at, updated_at)
VALUES (@event_id::uuid, @user_id::uuid, 'joined', NOW(), NOW())
ON CONFLICT (event_id, user_id) 
DO UPDATE SET status = 'joined', updated_at = NOW();


-- name: LeaveParticipant :exec
UPDATE events.event_participants
SET status = 'left', updated_at = NOW()
WHERE event_id = @event_id::uuid AND user_id = @user_id::uuid;


-- name: GetParticipantStatus :one
SELECT status FROM events.event_participants
WHERE event_id = @event_id::uuid AND user_id = @user_id::uuid;


-- name: ListEventParticipants :many
SELECT id, event_id, user_id, status, joined_at, updated_at
FROM events.event_participants
WHERE event_id = @event_id::uuid AND status = 'joined';


-- name: CreatePing :one
INSERT INTO events.pings (id, event_id, author_id, message, radius_meters, expires_at, created_at)
VALUES (gen_random_uuid(), @event_id::uuid, @author_id::uuid, @message::text, @radius_meters::int, @expires_at::timestamptz, NOW())
RETURNING id, event_id, author_id, message, radius_meters, expires_at, created_at;


-- name: GetNearbyPings :many
SELECT 
    p.id, p.event_id, p.author_id, p.message, p.radius_meters, p.expires_at, p.created_at,
    e.title AS event_title,
    ST_Y(l.coordinates::geometry)::float8 AS lat,
    ST_X(l.coordinates::geometry)::float8 AS lng,
    ST_Distance(l.coordinates, ST_MakePoint(@user_lng::float8, @user_lat::float8)::geography)::float8 AS distance_meters
FROM events.pings p
JOIN events.events e ON p.event_id = e.id
JOIN events.locations l ON e.location_id = l.id
WHERE p.expires_at > NOW()
  AND e.status = 'active'
  AND COALESCE(e.ends_at, e.starts_at + INTERVAL '12 hours') > NOW()
  AND ST_DWithin(l.coordinates, ST_MakePoint(@user_lng::float8, @user_lat::float8)::geography, p.radius_meters::float8)
ORDER BY p.created_at DESC
LIMIT @limit_val::int OFFSET @offset_val::int;

-- name: FinishExpiredEvents :exec
WITH expired AS (
    SELECT id FROM events.events
    WHERE status = 'active' AND COALESCE(ends_at, starts_at + INTERVAL '12 hours') <= NOW()
    ORDER BY COALESCE(ends_at, starts_at + INTERVAL '12 hours'), id
    LIMIT 250 FOR UPDATE SKIP LOCKED
), finished AS (
    UPDATE events.events e SET status = 'finished', updated_at = NOW()
    FROM expired WHERE e.id = expired.id
    RETURNING e.id
)
INSERT INTO events.finished_outbox (event_id)
SELECT id FROM finished
ON CONFLICT DO NOTHING;

-- name: NextFinishedEvent :one
SELECT event_id FROM events.finished_outbox
ORDER BY queued_at, event_id LIMIT 1 FOR UPDATE SKIP LOCKED;

-- name: AckFinishedEvent :exec
DELETE FROM events.finished_outbox WHERE event_id = $1;
