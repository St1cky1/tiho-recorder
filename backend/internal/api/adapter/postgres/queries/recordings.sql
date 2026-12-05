-- ─── записи

-- name: CreateRecording :one
INSERT INTO recordings (id, user_id, title, source, filename, content_type, bytes, sha256,
                        duration_seconds, recorded_at, model_preset, s3_key)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
RETURNING *;

-- name: GetRecording :one
SELECT * FROM recordings WHERE id = $1 AND user_id = $2;

-- name: GetRecordingForUpdate :one
SELECT * FROM recordings WHERE id = $1 AND user_id = $2 FOR UPDATE;

-- name: FindRecordingBySHA256 :one
SELECT * FROM recordings WHERE user_id = $1 AND sha256 = $2 AND deleted_at IS NULL
ORDER BY created_at LIMIT 1;

-- Страница архива. С updated_since приходят все изменённые записи, включая корзину (для дешёвого опроса).
-- Курсор — (created_at, id) последней записи предыдущей страницы.
-- name: ListRecordings :many
SELECT * FROM recordings
WHERE user_id = sqlc.arg('user_id')
  AND (sqlc.narg('updated_since')::timestamptz IS NOT NULL OR (deleted_at IS NOT NULL) = sqlc.arg('trash')::bool)
  AND (sqlc.narg('updated_since')::timestamptz IS NULL OR updated_at > sqlc.narg('updated_since'))
  AND (sqlc.narg('category')::text IS NULL OR category = sqlc.narg('category'))
  AND (sqlc.narg('favorite')::bool IS NULL OR favorite = sqlc.narg('favorite'))
  AND (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status'))
  AND (sqlc.narg('q')::text IS NULL
       OR to_tsvector('russian', title) @@ websearch_to_tsquery('russian', sqlc.narg('q'))
       OR EXISTS (SELECT 1 FROM transcripts t WHERE t.recording_id = recordings.id
                  AND to_tsvector('russian', t.text) @@ websearch_to_tsquery('russian', sqlc.narg('q'))))
  AND (sqlc.narg('cursor_created_at')::timestamptz IS NULL
       OR (created_at, id) < (sqlc.narg('cursor_created_at')::timestamptz, sqlc.narg('cursor_id')::uuid))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg('row_limit');

-- Сохраняет состояние записи, вычисленное доменом (переходы статусов проверяет domain.Recording).
-- name: SaveRecording :one
UPDATE recordings SET
    status          = sqlc.arg('status'),
    version         = sqlc.arg('version'),
    title           = sqlc.arg('title'),
    title_manual    = sqlc.arg('title_manual'),
    category        = sqlc.arg('category'),
    category_manual = sqlc.arg('category_manual'),
    favorite        = sqlc.arg('favorite'),
    error_code      = sqlc.narg('error_code'),
    error_message   = sqlc.narg('error_message'),
    deleted_at      = sqlc.narg('deleted_at'),
    duration_seconds = sqlc.narg('duration_seconds'),
    progress        = sqlc.narg('progress'),
    playback_key    = sqlc.narg('playback_key'),
    playback_bytes  = sqlc.narg('playback_bytes'),
    peaks           = sqlc.arg('peaks')
WHERE id = sqlc.arg('id')
RETURNING *;

-- Распознавания, которые давно не подают признаков жизни; SKIP LOCKED — копии api не мешают друг другу.
-- name: LockStalledTranscriptions :many
SELECT * FROM recordings WHERE status = 'transcribing' AND updated_at < $1
ORDER BY updated_at LIMIT $2 FOR UPDATE SKIP LOCKED;

-- ─── расшифровки

-- name: UpsertTranscript :exec
INSERT INTO transcripts (recording_id, text, language, model, segments)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (recording_id) DO UPDATE SET
    text = EXCLUDED.text, language = EXCLUDED.language, model = EXCLUDED.model,
    segments = EXCLUDED.segments, created_at = now();

-- name: GetTranscript :one
SELECT * FROM transcripts WHERE recording_id = $1;

-- ─── inbox

-- 0 строк — событие уже обработано.
-- name: InsertInbox :execrows
INSERT INTO inbox (message_id, topic) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: DeleteOldInbox :execrows
DELETE FROM inbox WHERE processed_at < $1;

-- name: DeleteRecording :execrows
DELETE FROM recordings WHERE id = $1 AND user_id = $2;

-- name: DeleteUploadsForRecording :exec
DELETE FROM uploads WHERE recording_id = $1 AND user_id = $2;

-- name: UserDefaultPreset :one
SELECT default_model_preset FROM users WHERE id = $1;

-- ─── загрузки

-- Повтор с тем же Idempotency-Key не создаёт вторую загрузку: 0 строк, вызывающий читает существующую.
-- name: CreateUpload :one
INSERT INTO uploads (user_id, idempotency_key, recording_id, s3_key, s3_upload_id, filename, content_type,
                     bytes, part_size, sha256, duration_seconds, recorded_at, source, model_preset, created_at,
                     expires_at, status, duplicate, closed_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19)
ON CONFLICT (user_id, idempotency_key) DO NOTHING
RETURNING *;

-- name: GetUploadByKey :one
SELECT * FROM uploads WHERE user_id = $1 AND idempotency_key = $2;

-- name: GetUpload :one
SELECT * FROM uploads WHERE id = $1 AND user_id = $2;

-- name: GetUploadForUpdate :one
SELECT * FROM uploads WHERE id = $1 AND user_id = $2 FOR UPDATE;

-- name: CloseUpload :exec
UPDATE uploads SET status = $2, recording_id = $3, duplicate = $4, closed_at = $5 WHERE id = $1;

-- Завершённые и отменённые загрузки хранят имя файла: удаляем их через неделю (минимизация данных).
-- name: DeleteClosedUploads :execrows
DELETE FROM uploads WHERE status <> 'open' AND closed_at < $1;

-- Просроченные открытые загрузки для уборки; SKIP LOCKED — копии api не мешают друг другу.
-- name: LockExpiredUploads :many
SELECT * FROM uploads WHERE status = 'open' AND expires_at < $1
ORDER BY expires_at LIMIT $2 FOR UPDATE SKIP LOCKED;

-- ─── outbox

-- name: InsertOutbox :exec
INSERT INTO outbox (topic, payload) VALUES ($1, $2);

-- name: LockUnpublishedOutbox :many
SELECT * FROM outbox WHERE published_at IS NULL ORDER BY id LIMIT $1 FOR UPDATE SKIP LOCKED;

-- name: MarkOutboxPublished :exec
UPDATE outbox SET published_at = sqlc.arg('now'), attempts = attempts + 1, last_error = NULL
WHERE id = ANY(sqlc.arg('ids')::bigint[]);

-- name: MarkOutboxFailed :exec
UPDATE outbox SET attempts = attempts + 1, last_error = $2 WHERE id = $1;

-- name: DeletePublishedOutbox :execrows
DELETE FROM outbox WHERE published_at < $1;

-- ─── метаданные для админки

-- name: RecordingStats :many
SELECT user_id, count(*)::int AS recordings, coalesce(sum(bytes + coalesce(playback_bytes, 0)), 0)::bigint AS bytes
FROM recordings
WHERE sqlc.narg('user_id')::uuid IS NULL OR user_id = sqlc.narg('user_id')
GROUP BY user_id;
