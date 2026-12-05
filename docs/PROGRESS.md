# Тихо · прогресс

Живой журнал. **После каждой завершённой фичи** обновляй: что сделано (с PR), что следующее, открытые вопросы.
Решения и архитектура — в [SPEC.md](SPEC.md).

## Сейчас

**Следующий шаг: 4 — загрузка записей.** Начинать с ветки от свежего `main` (после мерджа PR #4).

## План

| Шаг | Что | Статус |
| --- | --- | --- |
| 1 | Структура монорепо, локальная инфраструктура, контракт v0.2.0, мудборд | ✅ [PR #1](https://github.com/St1cky1/tiho-recorder/pull/1) |
| 2 | Скелет `api`: chi, конфиг, логи, health, миграции, интеграционные тесты, CI | ✅ [PR #3](https://github.com/St1cky1/tiho-recorder/pull/3) |
| 3 | Авторизация: коды приглашения, сеансы, заявки, CLI админа | ✅ [PR #4](https://github.com/St1cky1/tiho-recorder/pull/4) |
| 4 | Загрузка: presigned multipart в S3, записи, outbox → RabbitMQ | ⏭ следующий |
| 5 | `pipeline` + gRPC-сервис распознавания + llama.cpp, задачи и напоминания | |
| 6 | Мобильное приложение (Expo) по мудборду | |
| 7 | Наблюдаемость, `notifier`, деплой по тегу на сервер в ЕС | |

## Шаг 4 · что сделать

1. **Сначала контракт.** Заменить `uploadRecording` (сырые байты) на presigned multipart:
   `POST /uploads` (метаданные: имя, размер, тип, `recorded_at`, `source`) → `upload_id` и URL частей;
   `POST /uploads/{id}/complete` (ETag частей) → запись в `queued`; `DELETE /uploads/{id}` — отмена.
   Лимиты `max_upload_bytes` и `max_duration_seconds` проверяются при создании. Заодно уйдёт поломка генерации
   `uploadRecording` в oapi-codegen. Пересмотреть ручки записей (`list`, `get`, `patch`, `trash`, `cancel`, `retry`).
2. **Миграция:** `recordings` (владелец, статус, `version`, ключ в S3, размер, длительность, `recorded_at`, источник,
   `deleted_at`), `uploads` (multipart в процессе), `outbox` (событие пишется в той же транзакции).
3. **S3-адаптер** (aws-sdk-go-v2, path-style для SeaweedFS): presign частей, complete, abort, удаление объекта.
   Бакет и ключи — из конфига; ключ объекта без имени файла пользователя (`users/{uid}/recordings/{rid}`).
4. **Outbox-relay** в `api`: читает `outbox` (`FOR UPDATE SKIP LOCKED`), публикует в RabbitMQ (`stt.requested`)
   с publisher confirms, помечает отправленным. Топология очередей (DLX, повторы) объявляется при старте.
5. **Удаление** (GDPR): корзина → окончательное удаление стирает объект в S3 и все производные данные.
   Незавершённые multipart-загрузки старше суток отменяются уборкой.
6. `AdminUser.recordings_count` и `storage_bytes` — из таблицы записей (сейчас 0).
7. **Тесты:** интеграционные с SeaweedFS (или MinIO-совместимым контейнером) и RabbitMQ на testcontainers:
   загрузка частями → complete → событие в очереди; повтор complete идемпотентен; чужая загрузка — 404.

## Сделано

### Шаг 3 · 2026-12-05 · [PR #4](https://github.com/St1cky1/tiho-recorder/pull/4)
- Контракт 0.3.0 (только добавления): `400`/`404`/`409 cannot_modify_self` там, где их не хватало, атрибуты cookie,
  лимит заявок, `AdminRegistration` вынесен в схемы (JSON не изменился).
- Миграция `00002_auth`: `users`, `login_codes`, `sessions`, `registrations`, `auth_attempts`. Секреты только хэшами,
  IP — только HMAC.
- `domain` (пользователь, сеанс, код, заявка, ошибки и проверки полей), `usecase.Accounts` (вход, сеансы, заявки,
  профиль, админские действия, уборка), `adapter/postgres` на sqlc, 18 операций контракта в HTTP.
- Вход по коду: одноразовый, атомарный (гонка → один сеанс), новый код гасит старые, лимит 5 ошибок с IP за 5 минут
  (`429` + `Retry-After`). Сеанс: скользящие 30 дней, `session_expired` / `session_revoked` различаются.
- Админка: Bearer или cookie `tiho_session` (HttpOnly, SameSite=Strict, Secure из конфига); для cookie-изменений
  обязателен `Origin`. Запрет по умолчанию: публичны только health, вход и заявки.
- Заявки: `approval`-режим, опрос по `X-Poll-Secret`, токен выдаётся один раз при первом опросе после одобрения.
- `api admin ...`: create-user, issue-code, list-users, block/unblock, revoke, registrations, approve/reject.
  `make admin cmd="..."`, в контейнере `service admin ...`. Часовые пояса встроены в бинарник (`time/tzdata`).
- Тесты: домен; сценарии на настоящем Postgres (база на тест из шаблона, ~30 мс); сквозные HTTP: Bearer, cookie
  + Origin, 429, заявки, отсутствие кодов и токенов в логах. Проверено вживую в `make stack`.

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

- Лимит попыток считается по адресу TCP-соединения. За обратным прокси (шаг 7) нужен список доверенных прокси
  и `X-Forwarded-For` только от них — иначе все клиенты получат один адрес прокси.
- Глобального потолка неверных кодов нет (распределённый перебор с многих IP). Для закрытой группы терпимо;
  при открытии — добавить общий лимит и/или удлинить код.
- Смена `TIHO_AUTH_PEPPER` гасит выданные, но не использованные коды (сеансы не трогает). Ротация — вручную.
- oapi-codegen не генерирует `uploadRecording` (два сырых content-type → поле `Body` дважды). Уйдёт само на шаге 4,
  когда загрузка станет presigned multipart.
- Лимиты попыток входа в Postgres (`auth_attempts`); Redis — если станет узким местом.

- Контракт под шаг 4: заменить загрузку сырыми байтами на presigned multipart (`POST /uploads` → URL частей → `complete`).
- Контракт: выгрузка своих данных (GDPR), ссылка задачи на момент записи (`segment_start`), напоминания (сущность и эндпоинты).
- Прогнать линтер контракта: `npx @redocly/cli lint contracts/openapi.yaml`.
- Замер моделей распознавания (GigaAM, faster-whisper large-v3-turbo) и LLM (Qwen3-30B-A3B, GigaChat-20B-A3B, 8B)
  на вымышленных записях 1/10/20 минут — до выбора сервера.
- Хостинг в ЕС — позже. Светлая тема — позже.
