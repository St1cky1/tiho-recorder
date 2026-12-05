-- Записи, загрузки в S3 (presigned multipart) и outbox для событий в RabbitMQ.

-- +goose Up

-- Запись создаётся, когда загрузка завершена. Файл лежит в S3 по ключу без имени файла пользователя.
CREATE TABLE recordings (
    id               uuid        PRIMARY KEY,
    user_id          uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    status           text        NOT NULL DEFAULT 'queued'
                     CHECK (status IN ('queued', 'transcribing', 'analyzing', 'ready', 'error', 'canceled')),
    -- Растёт при отмене, повторе и переразборе; результат обработки со старой версией отбрасывается.
    version          integer     NOT NULL DEFAULT 1,
    title            text        NOT NULL CHECK (char_length(title) BETWEEN 1 AND 180),
    title_manual     boolean     NOT NULL DEFAULT false, -- пользователь задал сам: разбор не перезаписывает
    category         text        NOT NULL DEFAULT '',
    category_manual  boolean     NOT NULL DEFAULT false,
    favorite         boolean     NOT NULL DEFAULT false,
    source           text        NOT NULL CHECK (source IN ('app_recording', 'import', 'share')),
    filename         text        NOT NULL CHECK (char_length(filename) BETWEEN 1 AND 255),
    content_type     text        NOT NULL,
    bytes            bigint      NOT NULL CHECK (bytes > 0),
    sha256           bytea,
    duration_seconds real,
    recorded_at      timestamptz,
    model_preset     text        NOT NULL,
    s3_key           text        NOT NULL UNIQUE,
    error_code       text,
    error_message    text,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    deleted_at       timestamptz -- в корзине
);

CREATE TRIGGER recordings_set_updated_at BEFORE UPDATE ON recordings
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX recordings_user_created ON recordings (user_id, created_at DESC, id DESC);
CREATE INDEX recordings_user_updated ON recordings (user_id, updated_at);
-- Полнотекстовый поиск с русской морфологией по названию. С шага 5 добавятся расшифровка и разбор.
CREATE INDEX recordings_search ON recordings USING gin (to_tsvector('russian', title));
-- Поиск дубля файла у пользователя. Не уникальный: дедупликация — удобство, а не инвариант
-- (тот же файл можно загрузить, пока прежняя запись в корзине, и потом восстановить обе).
CREATE INDEX recordings_user_sha256 ON recordings (user_id, sha256) WHERE sha256 IS NOT NULL;

-- Незавершённые и завершённые загрузки. recording_id выдаётся заранее: он входит в ключ объекта в S3.
-- Загрузка-дубль (тот же sha256 уже есть) указывает на существующую запись и duplicate = true.
CREATE TABLE uploads (
    id               uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id          uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    idempotency_key  uuid        NOT NULL,
    recording_id     uuid        NOT NULL,
    duplicate        boolean     NOT NULL DEFAULT false,
    s3_key           text        NOT NULL,
    s3_upload_id     text        NOT NULL, -- пусто у дубля: в S3 ничего не создаётся
    filename         text        NOT NULL CHECK (char_length(filename) BETWEEN 1 AND 255),
    content_type     text        NOT NULL,
    bytes            bigint      NOT NULL CHECK (bytes > 0),
    part_size        bigint      NOT NULL CHECK (part_size > 0),
    sha256           bytea,
    duration_seconds real,
    recorded_at      timestamptz,
    source           text        NOT NULL CHECK (source IN ('app_recording', 'import', 'share')),
    model_preset     text        NOT NULL,
    status           text        NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'completed', 'aborted')),
    created_at       timestamptz NOT NULL DEFAULT now(),
    expires_at       timestamptz NOT NULL,
    closed_at        timestamptz,
    UNIQUE (user_id, idempotency_key)
);

CREATE INDEX uploads_open_expiry ON uploads (expires_at) WHERE status = 'open';
CREATE INDEX uploads_recording ON uploads (recording_id);

-- Outbox: событие пишется в той же транзакции, что и данные; relay публикует его в RabbitMQ.
-- В payload только идентификаторы и ключи S3, без содержимого записей.
CREATE TABLE outbox (
    id           bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    topic        text        NOT NULL,
    payload      jsonb       NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    published_at timestamptz,
    attempts     integer     NOT NULL DEFAULT 0,
    last_error   text
);

CREATE INDEX outbox_unpublished ON outbox (id) WHERE published_at IS NULL;

-- +goose Down
DROP TABLE outbox;
DROP TABLE uploads;
DROP TABLE recordings;
