-- ─── коды входа

-- Совпадение хэша с чужим открытым кодом (1 к 10^8) не обрывает транзакцию: 0 строк, генерируем новый код.
-- name: CreateLoginCode :execrows
INSERT INTO login_codes (user_id, code_hash, expires_at) VALUES ($1, $2, $3)
ON CONFLICT (code_hash) WHERE used_at IS NULL AND revoked_at IS NULL DO NOTHING;

-- name: RevokeUserCodes :exec
UPDATE login_codes SET revoked_at = $2
WHERE user_id = $1 AND used_at IS NULL AND revoked_at IS NULL;

-- Гасит код атомарно: два одновременных входа с одним кодом не получат два сеанса.
-- name: UseLoginCode :one
UPDATE login_codes SET used_at = sqlc.arg('now')
WHERE code_hash = sqlc.arg('code_hash')
  AND used_at IS NULL AND revoked_at IS NULL AND expires_at > sqlc.arg('now')
RETURNING user_id;

-- ─── сеансы

-- name: CreateSession :one
INSERT INTO sessions (user_id, token_hash, client, device_name, platform, created_at, last_used_at, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $6, $7)
RETURNING *;

-- name: GetSessionByTokenHash :one
SELECT sqlc.embed(sessions), sqlc.embed(users)
FROM sessions JOIN users ON users.id = sessions.user_id
WHERE sessions.token_hash = $1;

-- name: TouchSession :exec
UPDATE sessions SET last_used_at = $2, expires_at = $3
WHERE id = $1 AND revoked_at IS NULL;

-- Отзыв одного сеанса. user_id задаётся, когда пользователь отключает своё устройство:
-- чужой сеанс так не найдётся (404, а не 403).
-- name: RevokeSession :execrows
UPDATE sessions SET revoked_at = sqlc.arg('now')
WHERE id = sqlc.arg('id') AND revoked_at IS NULL
  AND (sqlc.narg('user_id')::uuid IS NULL OR user_id = sqlc.narg('user_id'));

-- name: RevokeUserSessions :exec
UPDATE sessions SET revoked_at = $2 WHERE user_id = $1 AND revoked_at IS NULL;

-- name: ListActiveSessions :many
SELECT * FROM sessions
WHERE user_id = $1 AND revoked_at IS NULL AND expires_at > $2
ORDER BY last_used_at DESC;

-- ─── заявки

-- name: CreateRegistration :one
INSERT INTO registrations (display_name, device_name, platform, note, poll_secret_hash)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetRegistrationForPoll :one
SELECT * FROM registrations WHERE id = $1 AND poll_secret_hash = $2 FOR UPDATE;

-- name: GetRegistrationForUpdate :one
SELECT * FROM registrations WHERE id = $1 FOR UPDATE;

-- name: ListRegistrations :many
SELECT * FROM registrations WHERE status = $1 ORDER BY created_at;

-- name: DecideRegistration :exec
UPDATE registrations SET status = $2, user_id = $3, decided_at = $4 WHERE id = $1;

-- name: MarkRegistrationSessionIssued :exec
UPDATE registrations SET session_issued_at = $2 WHERE id = $1;

-- ─── попытки для лимитов

-- name: AddAuthAttempt :exec
INSERT INTO auth_attempts (kind, client_key, created_at) VALUES ($1, $2, $3);

-- name: RecentAuthAttempts :one
SELECT count(*)::int AS attempts, coalesce(min(created_at), sqlc.arg('since'))::timestamptz AS oldest
FROM auth_attempts
WHERE kind = sqlc.arg('kind') AND client_key = sqlc.arg('client_key') AND created_at > sqlc.arg('since');

-- ─── уборка

-- name: DeleteOldAuthAttempts :execrows
DELETE FROM auth_attempts WHERE created_at < $1;

-- name: DeleteOldLoginCodes :execrows
DELETE FROM login_codes
WHERE created_at < sqlc.arg('before')::timestamptz
  AND (used_at IS NOT NULL OR revoked_at IS NOT NULL OR expires_at < sqlc.arg('before')::timestamptz);

-- name: DeleteOldSessions :execrows
DELETE FROM sessions
WHERE revoked_at < sqlc.arg('before')::timestamptz OR expires_at < sqlc.arg('before')::timestamptz;
