-- name: CreateUser :one
INSERT INTO users (display_name, role, timezone, locale, default_model_preset)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetUser :one
SELECT * FROM users WHERE id = $1;

-- name: GetUserForUpdate :one
SELECT * FROM users WHERE id = $1 FOR UPDATE;

-- name: UpdateUser :one
UPDATE users SET
    display_name         = coalesce(sqlc.narg('display_name'), display_name),
    role                 = coalesce(sqlc.narg('role'), role),
    status               = coalesce(sqlc.narg('status'), status),
    timezone             = coalesce(sqlc.narg('timezone'), timezone),
    locale               = coalesce(sqlc.narg('locale'), locale),
    default_model_preset = coalesce(sqlc.narg('default_model_preset'), default_model_preset)
WHERE id = sqlc.arg('id')
RETURNING *;

-- name: ListUsers :many
SELECT * FROM users ORDER BY created_at;

-- Метаданные для админки собираются из трёх запросов: в группировке нет NULL, типы строгие.
-- Число записей и объём появятся с таблицей записей (шаг 4).

-- name: SessionStats :many
SELECT user_id,
       max(last_used_at)::timestamptz AS last_seen_at,
       (count(*) FILTER (WHERE revoked_at IS NULL AND expires_at > sqlc.arg('now')))::int AS active_sessions
FROM sessions
WHERE sqlc.narg('user_id')::uuid IS NULL OR user_id = sqlc.narg('user_id')
GROUP BY user_id;

-- name: PendingCodeStats :many
SELECT user_id, max(expires_at)::timestamptz AS expires_at
FROM login_codes
WHERE used_at IS NULL AND revoked_at IS NULL AND expires_at > sqlc.arg('now')
  AND (sqlc.narg('user_id')::uuid IS NULL OR user_id = sqlc.narg('user_id'))
GROUP BY user_id;
