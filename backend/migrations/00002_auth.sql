-- Авторизация: пользователи, коды входа, сеансы устройств, заявки на доступ, попытки для лимитов.
-- Секреты (коды, токены, poll_secret) хранятся только хэшами. IP не хранится: только его HMAC для лимитов.

-- +goose Up

CREATE TABLE users (
    id                   uuid        PRIMARY KEY DEFAULT uuidv7(),
    display_name         text        NOT NULL CHECK (char_length(display_name) BETWEEN 1 AND 80),
    role                 text        NOT NULL DEFAULT 'user' CHECK (role IN ('user', 'admin')),
    status               text        NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'blocked')),
    timezone             text        NOT NULL,
    locale               text        NOT NULL,
    default_model_preset text        NOT NULL,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now()
);

CREATE TRIGGER users_set_updated_at BEFORE UPDATE ON users
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Одноразовые коды входа (8 цифр). code_hash = HMAC-SHA256(перец сервера, код).
CREATE TABLE login_codes (
    id         uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    code_hash  bytea       NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL,
    used_at    timestamptz,
    revoked_at timestamptz
);

-- Среди непогашенных кодов хэш уникален: код однозначно указывает на пользователя.
CREATE UNIQUE INDEX login_codes_open_hash ON login_codes (code_hash)
    WHERE used_at IS NULL AND revoked_at IS NULL;
CREATE INDEX login_codes_open_user ON login_codes (user_id)
    WHERE used_at IS NULL AND revoked_at IS NULL;

-- Сеансы устройств. token_hash = SHA-256(токен). Отозванные сеансы остаются строкой с revoked_at,
-- чтобы клиент получил 401 session_revoked, а не безликий unauthenticated; удаляются уборкой позже.
CREATE TABLE sessions (
    id           uuid        PRIMARY KEY DEFAULT uuidv7(),
    user_id      uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_hash   bytea       NOT NULL UNIQUE,
    client       text        NOT NULL CHECK (client IN ('native', 'web')),
    device_name  text        CHECK (char_length(device_name) <= 80),
    platform     text        CHECK (platform IN ('ios', 'android', 'web')),
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL,
    revoked_at   timestamptz
);

CREATE INDEX sessions_active_user ON sessions (user_id) WHERE revoked_at IS NULL;

-- Заявки на доступ (registration_mode=approval). poll_secret_hash = SHA-256(poll_secret).
CREATE TABLE registrations (
    id                uuid        PRIMARY KEY DEFAULT uuidv7(),
    display_name      text        NOT NULL CHECK (char_length(display_name) BETWEEN 1 AND 80),
    device_name       text        CHECK (char_length(device_name) <= 80),
    platform          text        CHECK (platform IN ('ios', 'android', 'web')),
    note              text        CHECK (char_length(note) <= 300),
    poll_secret_hash  bytea       NOT NULL,
    status            text        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected')),
    user_id           uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at        timestamptz NOT NULL DEFAULT now(),
    decided_at        timestamptz,
    session_issued_at timestamptz
);

CREATE INDEX registrations_status ON registrations (status, created_at);

-- Попытки для лимитов (неверный код, новая заявка). client_key = HMAC-SHA256(перец, IP):
-- сам адрес не хранится. Записи старше суток удаляет уборка.
CREATE TABLE auth_attempts (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind       text        NOT NULL CHECK (kind IN ('login_failed', 'registration')),
    client_key bytea       NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX auth_attempts_lookup ON auth_attempts (kind, client_key, created_at);

-- +goose Down
DROP TABLE auth_attempts;
DROP TABLE registrations;
DROP TABLE sessions;
DROP TABLE login_codes;
DROP TABLE users;
