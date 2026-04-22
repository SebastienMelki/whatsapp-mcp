-- name: CreateWebhook :exec
INSERT INTO webhook_registrations
  (id, url, secret, event_types, active, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: UpsertWebhook :exec
INSERT INTO webhook_registrations (id, url, secret, event_types, active, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
  url = excluded.url,
  secret = excluded.secret,
  event_types = excluded.event_types,
  active = excluded.active,
  updated_at = excluded.updated_at;

-- name: GetWebhook :one
SELECT id, url, secret, event_types, active, created_at, updated_at
FROM webhook_registrations
WHERE id = ?;

-- name: ListWebhooks :many
SELECT id, url, secret, event_types, active, created_at, updated_at
FROM webhook_registrations
ORDER BY created_at DESC;

-- name: ListActiveWebhooks :many
SELECT id, url, secret, event_types, active, created_at, updated_at
FROM webhook_registrations
WHERE active = 1
ORDER BY created_at DESC;

-- name: UpdateWebhook :execrows
UPDATE webhook_registrations
SET url = ?, secret = ?, event_types = ?, active = ?, updated_at = ?
WHERE id = ?;

-- name: DeleteWebhook :execrows
DELETE FROM webhook_registrations WHERE id = ?;

-- name: RecordDelivery :exec
INSERT INTO webhook_deliveries
  (webhook_id, payload_id, event_type, attempt_number, status_code, success, error, attempted_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetDeliveryStats :one
SELECT
  COUNT(*) AS total,
  SUM(CASE WHEN success = 1 THEN 1 ELSE 0 END) AS successful,
  SUM(CASE WHEN success = 0 THEN 1 ELSE 0 END) AS failed,
  MAX(CASE WHEN attempted_at > 0 THEN attempted_at ELSE NULL END) AS last_delivery,
  MAX(CASE WHEN success = 0 AND attempted_at > 0 THEN attempted_at ELSE NULL END) AS last_failure
FROM webhook_deliveries
WHERE webhook_id = ? AND attempted_at >= ?;
