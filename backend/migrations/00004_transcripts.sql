-- Результаты распознавания: копия для плеера, волна, прогресс, расшифровка; inbox для событий конвейера.

-- +goose Up

ALTER TABLE recordings
    ADD COLUMN progress       real CHECK (progress BETWEEN 0 AND 1), -- пока идёт распознавание
    ADD COLUMN playback_key   text,                                  -- AAC в M4A для плеера; NULL — ещё нет
    ADD COLUMN playback_bytes bigint CHECK (playback_bytes > 0),
    ADD COLUMN peaks          real[] NOT NULL DEFAULT '{}';          -- до 80 значений громкости 0..1

-- Сторож зависших распознаваний ищет записи, давно не менявшиеся в transcribing.
CREATE INDEX recordings_transcribing ON recordings (updated_at) WHERE status = 'transcribing';

-- Расшифровка — отдельно от записи: список записей её не читает. Удаляется вместе с записью.
CREATE TABLE transcripts (
    recording_id uuid        PRIMARY KEY REFERENCES recordings (id) ON DELETE CASCADE,
    text         text        NOT NULL,                -- сегменты одной строкой, для показа и поиска
    language     text        NOT NULL DEFAULT '',
    model        text        NOT NULL DEFAULT '',
    segments     jsonb       NOT NULL DEFAULT '[]',   -- [{start, end, text}]
    created_at   timestamptz NOT NULL DEFAULT now()
);

-- Полнотекстовый поиск с русской морфологией по расшифровке (по названию — индекс recordings_search).
CREATE INDEX transcripts_search ON transcripts USING gin (to_tsvector('russian', text));

-- Inbox: обработанные события конвейера. Повторная доставка того же message_id не применяется дважды.
CREATE TABLE inbox (
    message_id   text        PRIMARY KEY,
    topic        text        NOT NULL,
    processed_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX inbox_processed ON inbox (processed_at);

-- +goose Down
DROP TABLE inbox;
DROP TABLE transcripts;
DROP INDEX recordings_transcribing;
ALTER TABLE recordings
    DROP COLUMN peaks,
    DROP COLUMN playback_bytes,
    DROP COLUMN playback_key,
    DROP COLUMN progress;
