# Тихо · прогресс

Живой журнал. **После каждой завершённой фичи** обновляй: что сделано (с PR), что следующее, открытые вопросы.
Решения и архитектура — в [SPEC.md](SPEC.md).

## Сейчас

**Следующий шаг: 3 — авторизация.** Начинать с ветки от свежего `main` (после мерджа PR #3).

## План

| Шаг | Что | Статус |
| --- | --- | --- |
| 1 | Структура монорепо, локальная инфраструктура, контракт v0.2.0, мудборд | ✅ [PR #1](https://github.com/St1cky1/tiho-recorder/pull/1) |
| 2 | Скелет `api`: chi, конфиг, логи, health, миграции, интеграционные тесты, CI | ✅ [PR #3](https://github.com/St1cky1/tiho-recorder/pull/3) |
| 3 | Авторизация: коды приглашения, сеансы, заявки, CLI админа | ⏭ следующий |
| 4 | Загрузка: presigned multipart в S3, записи, outbox → RabbitMQ | |
| 5 | `pipeline` + gRPC-сервис распознавания + llama.cpp, задачи и напоминания | |
| 6 | Мобильное приложение (Expo) по мудборду | |
| 7 | Наблюдаемость, `notifier`, деплой по тегу на сервер в ЕС | |

## Шаг 3 · что сделать

1. **Сначала контракт.** Пройтись по `auth/*`, `me`, `me/sessions`, `admin/users/*` в `contracts/openapi.yaml`:
   поля, коды ошибок, лимиты. Правки — до кода.
2. **Миграции** (uuidv7 из Postgres 18): `users` (display_name, role, status, timezone, locale,
   default_model_preset), `login_codes` (хэш, срок, used_at), `sessions` (хэш токена, client, device_name, platform,
   last_used_at, expires_at со скользящим продлением, revoked_at), `registrations`, `auth_attempts` (для лимита по IP).
3. **Секреты в базе только хэшами.** Токен сеанса — 32 случайных байта, в базе SHA-256. Код из 8 цифр слабый,
   поэтому HMAC-SHA256 с перцем из `TIHO_AUTH_PEPPER` + лимит 5 неверных попыток с IP за 5 минут (`429`).
   Новый код гасит прежние неиспользованные коды пользователя.
4. `domain` (User, Session, LoginCode, ошибки), `usecase/auth` с портами (репозитории, часы, генератор случайных
   значений), `adapter/postgres` на sqlc (первые запросы → `make gen` начнёт генерировать sqlc).
5. **HTTP:** middleware авторизации (Bearer для приложения, cookie `tiho_session` для админки), для cookie-запросов,
   изменяющих данные, `Origin` обязателен. Роль admin для `/admin/*`. Добавить operationId в `oapi/config.yaml`.
6. **CLI админа** `cmd/tiho`: создать пользователя, выдать код, список, отозвать доступ. Работает через те же usecase.
7. **Тесты:** unit для usecase на фейках (сроки, повторное использование кода, отзыв, лимит), интеграционные для
   репозиториев и полного входа: код → сеанс → `/me` → отзыв → `401 session_revoked`.

## Сделано

### Шаг 2 · 2026-12-05 · [PR #3](https://github.com/St1cky1/tiho-recorder/pull/3)
- `backend/`: Go-модуль, `cmd/api` (`serve`, `migrate up|down|status`, `healthcheck`), чистая архитектура
  `internal/api/{domain,usecase,adapter/http,config}`, общее в `internal/platform/{config,logger,postgres,migrate}`.
- Конфиг из `TIHO_*` (все ошибки сразу, без синглтонов), логи slog JSON без содержимого и query, остановка по SIGTERM.
- chi: request id (`X-Request-Id`), журнал по шаблону маршрута, recoverer, срок запроса, лимит тела 1 МиБ,
  проверка `Host` и `Origin` по списку, CORS закрыт, ошибки в формате контракта.
- `GET /api/v1/health` из контракта через oapi-codegen (strict server), `/readyz` с проверкой Postgres.
- goose: миграции встроены в бинарник, `00001_baseline` (функция `set_updated_at`). `sqlc.yaml` готов, запросов пока нет.
- Тесты: unit роутера и конфига; интеграционные на testcontainers (Postgres 18.7): миграции up → down → up,
  health/readiness, отказ базы → `503 not_ready`.
- `golangci-lint` v2, инструменты в `backend/tools/go.mod`. Makefile: `run stack migrate test test-unit lint fmt gen build`.
- `backend/Dockerfile` (distroless, 23 МБ), в Compose `api-migrate` → `api` с healthcheck. CI: vet, lint, tidy,
  актуальность сгенерированного кода, тесты с `-race`, сборка образа.
- Контракт 0.2.1: описаны общие коды ошибок и `/readyz` (только описания).

### Шаг 1 · 2026-12-05 · [PR #1](https://github.com/St1cky1/tiho-recorder/pull/1)
- Удалён прототип (Python-сервер, веб, старое Expo-приложение). Он остаётся в истории git.
- `contracts/openapi.yaml` v0.2.0: без HTTP-API воркера, код из 8 цифр, `timezone`/`locale`.
- `deploy/compose.yml`: Postgres 18.7, RabbitMQ 4.4.1 (UI на :15672), SeaweedFS 4.56 (S3 на :8333, бакет
  `tiho-recordings`), healthcheck, идемпотентное создание бакета. `Makefile`: up/down/ps/logs/psql/nuke.
- Проверено: presigned PUT/GET и multipart в SeaweedFS работают; S3 без ключей → `AccessDenied`.
- `docs/design/moodboard.html` принят. README, AGENTS.md переписаны. Добавлены SPEC.md и PROGRESS.md.

## Открытые вопросы и бэклог

- oapi-codegen не генерирует `uploadRecording` (два сырых content-type → поле `Body` дважды). Уйдёт само на шаге 4,
  когда загрузка станет presigned multipart.
- Лимиты попыток входа пока в Postgres (`auth_attempts`); Redis — если станет узким местом.

- Контракт под шаг 4: заменить загрузку сырыми байтами на presigned multipart (`POST /uploads` → URL частей → `complete`).
- Контракт: выгрузка своих данных (GDPR), ссылка задачи на момент записи (`segment_start`), напоминания (сущность и эндпоинты).
- Прогнать линтер контракта: `npx @redocly/cli lint contracts/openapi.yaml`.
- Замер моделей распознавания (GigaAM, faster-whisper large-v3-turbo) и LLM (Qwen3-30B-A3B, GigaChat-20B-A3B, 8B)
  на вымышленных записях 1/10/20 минут — до выбора сервера.
- Хостинг в ЕС — позже. Светлая тема — позже.
