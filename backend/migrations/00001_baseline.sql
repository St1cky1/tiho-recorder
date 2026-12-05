-- Базовая миграция: общие объекты схемы. Таблицы появляются с шага 3 (пользователи, коды, сеансы).

-- +goose Up

-- Триггерная функция для колонок updated_at: подключается к таблице через
-- CREATE TRIGGER ... BEFORE UPDATE ... EXECUTE FUNCTION set_updated_at();
-- +goose StatementBegin
CREATE FUNCTION set_updated_at() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    NEW.updated_at := now();
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION set_updated_at();
