-- Разбор записи: выжимка, задачи со сроками и моментом в записи, идеи.

-- +goose Up

-- Ключ расшифровки (TranscriptArtifact) в S3: pipeline читает её для разбора, тексты через брокер не идут.
ALTER TABLE transcripts ADD COLUMN s3_key text NOT NULL DEFAULT '';

-- Сторож зависших разборов (как recordings_transcribing для распознавания).
CREATE INDEX recordings_analyzing ON recordings (updated_at) WHERE status = 'analyzing';

-- Последний принятый разбор. При переразборе заменяется целиком, когда готов новый.
CREATE TABLE analyses (
    recording_id  uuid        PRIMARY KEY REFERENCES recordings (id) ON DELETE CASCADE,
    title         text        NOT NULL,
    category      text        NOT NULL,
    summary       text        NOT NULL,
    key_points    jsonb       NOT NULL DEFAULT '[]',
    uncertainties jsonb       NOT NULL DEFAULT '[]',
    model         text        NOT NULL, -- фактическая модель (с учётом запасных)
    model_preset  text        NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now()
);

-- Поиск по выжимке (вместе с названием записи и расшифровкой).
CREATE INDEX analyses_search ON analyses USING gin (to_tsvector('russian', title || ' ' || summary));

-- Задачи. Новый разбор заменяет только нетронутые предложения: принятые, выполненные, отклонённые
-- и отредактированные остаются. created_at задачи одного разбора убывает по порядку в разборе, чтобы лента
-- «новые сверху» показывала их в том же порядке.
CREATE TABLE tasks (
    id            uuid        PRIMARY KEY,
    recording_id  uuid        NOT NULL REFERENCES recordings (id) ON DELETE CASCADE,
    user_id       uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    text          text        NOT NULL CHECK (char_length(text) BETWEEN 1 AND 4000),
    evidence      text        NOT NULL DEFAULT '',
    due_hint      text        NOT NULL DEFAULT '',
    due_at        timestamptz,                             -- срок; NULL — не назван
    due_has_time  boolean     NOT NULL DEFAULT false,      -- false — только дата (напоминание в 09:00)
    segment_start real        CHECK (segment_start >= 0), -- момент записи, где сказано о задаче
    status        text        NOT NULL DEFAULT 'suggested'
                  CHECK (status IN ('suggested', 'accepted', 'dismissed', 'done')),
    edited        boolean     NOT NULL DEFAULT false,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TRIGGER tasks_set_updated_at BEFORE UPDATE ON tasks
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE INDEX tasks_user_created ON tasks (user_id, created_at DESC, id DESC);
CREATE INDEX tasks_recording ON tasks (recording_id);
CREATE INDEX tasks_user_due ON tasks (user_id, due_at) WHERE due_at IS NOT NULL;

-- Идеи последнего разбора: заменяются вместе с ним. Порядок — как у задач.
CREATE TABLE ideas (
    id           uuid        PRIMARY KEY,
    recording_id uuid        NOT NULL REFERENCES recordings (id) ON DELETE CASCADE,
    user_id      uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    text         text        NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX ideas_user_created ON ideas (user_id, created_at DESC, id DESC);
CREATE INDEX ideas_recording ON ideas (recording_id);

-- +goose Down
DROP TABLE ideas;
DROP TABLE tasks;
DROP TABLE analyses;
DROP INDEX recordings_analyzing;
ALTER TABLE transcripts DROP COLUMN s3_key;
