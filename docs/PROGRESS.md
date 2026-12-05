# Тихо · прогресс

Живой журнал. **После каждой завершённой фичи** обновляй: что сделано (с PR), что следующее, открытые вопросы.
Решения и архитектура — в [SPEC.md](SPEC.md).

## Сейчас

**Следующий шаг: 2 — скелет сервиса `api`.** Начинать с ветки от свежего `main`.

## План

| Шаг | Что | Статус |
| --- | --- | --- |
| 1 | Структура монорепо, локальная инфраструктура, контракт v0.2.0, мудборд | ✅ [PR #1](https://github.com/St1cky1/tiho-recorder/pull/1) |
| 2 | Скелет `api`: chi, конфиг, логи, health, миграции, интеграционные тесты, CI | ⏭ следующий |
| 3 | Авторизация: коды приглашения, сеансы, заявки, CLI админа | |
| 4 | Загрузка: presigned multipart в S3, записи, outbox → RabbitMQ | |
| 5 | `pipeline` + gRPC-сервис распознавания + llama.cpp, задачи и напоминания | |
| 6 | Мобильное приложение (Expo) по мудборду | |
| 7 | Наблюдаемость, `notifier`, деплой по тегу на сервер в ЕС | |

## Шаг 2 · что сделать

- `backend/go.mod`, модуль `github.com/St1cky1/tiho-recorder/backend`, Go 1.27.
- `cmd/api/main.go`: только связывание зависимостей и запуск.
- `internal/api/{domain,usecase,adapter/http,adapter/postgres}` по чистой архитектуре; общие вещи (конфиг, логгер,
  подключение к БД) — в `internal/platform/`.
- Конфиг из переменных окружения (без глобальных синглтонов), логи через `log/slog` в JSON, корректная остановка
  по SIGTERM (`http.Server.Shutdown`).
- chi: request id, recoverer, таймауты, лимит размера тела; проверка `Host` по списку из конфига; CORS не открывать.
- `GET /api/v1/health` по контракту (`status`, `api_version`, `registration_mode`, лимиты) и отдельный readiness
  с проверкой Postgres (для Compose/оркестратора).
- Миграции goose, встроенные в бинарник (`embed`), команда `migrate`; sqlc с конфигом (первая таблица может подождать до шага 3).
- Сервер из OpenAPI через oapi-codegen (strict server под chi) — сразу или на шаге 3, когда появятся реальные ручки.
- Тесты: unit + интеграционный на testcontainers-go (настоящий Postgres).
- `golangci-lint`, цели Makefile: `run`, `test`, `lint`, `migrate`, `gen`.
- `Dockerfile` для `api` (многоэтапная сборка, distroless/scratch) и сервис в `deploy/compose.yml`.
- CI в GitHub Actions: `go vet`, `golangci-lint`, `go test` на каждый PR.

## Сделано

### Шаг 1 · 2026-12-05 · [PR #1](https://github.com/St1cky1/tiho-recorder/pull/1)
- Удалён прототип (Python-сервер, веб, старое Expo-приложение). Он остаётся в истории git.
- `contracts/openapi.yaml` v0.2.0: без HTTP-API воркера, код из 8 цифр, `timezone`/`locale`.
- `deploy/compose.yml`: Postgres 18.7, RabbitMQ 4.4.1 (UI на :15672), SeaweedFS 4.56 (S3 на :8333, бакет
  `tiho-recordings`), healthcheck, идемпотентное создание бакета. `Makefile`: up/down/ps/logs/psql/nuke.
- Проверено: presigned PUT/GET и multipart в SeaweedFS работают; S3 без ключей → `AccessDenied`.
- `docs/design/moodboard.html` принят. README, AGENTS.md переписаны. Добавлены SPEC.md и PROGRESS.md.

## Открытые вопросы и бэклог

- Контракт под шаг 4: заменить загрузку сырыми байтами на presigned multipart (`POST /uploads` → URL частей → `complete`).
- Контракт: выгрузка своих данных (GDPR), ссылка задачи на момент записи (`segment_start`), напоминания (сущность и эндпоинты).
- Прогнать линтер контракта: `npx @redocly/cli lint contracts/openapi.yaml`.
- Замер моделей распознавания (GigaAM, faster-whisper large-v3-turbo) и LLM (Qwen3-30B-A3B, GigaChat-20B-A3B, 8B)
  на вымышленных записях 1/10/20 минут — до выбора сервера.
- Хостинг в ЕС — позже. Светлая тема — позже.
