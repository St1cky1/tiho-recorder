# Тихо · прогресс

Живой журнал. **После каждой завершённой фичи** обновляй: что сделано (с PR), что следующее, открытые вопросы.
Решения и архитектура — в [SPEC.md](SPEC.md).

## Сейчас

**Следующий шаг: 5 — конвейер обработки.** Начинать с ветки от свежего `main` (после мерджа PR #5).

## План

| Шаг | Что | Статус |
| --- | --- | --- |
| 1 | Структура монорепо, локальная инфраструктура, контракт v0.2.0, мудборд | ✅ [PR #1](https://github.com/St1cky1/tiho-recorder/pull/1) |
| 2 | Скелет `api`: chi, конфиг, логи, health, миграции, интеграционные тесты, CI | ✅ [PR #3](https://github.com/St1cky1/tiho-recorder/pull/3) |
| 3 | Авторизация: коды приглашения, сеансы, заявки, CLI админа | ✅ [PR #4](https://github.com/St1cky1/tiho-recorder/pull/4) |
| 4 | Загрузка: presigned multipart в S3, записи, outbox → RabbitMQ | ✅ [PR #5](https://github.com/St1cky1/tiho-recorder/pull/5) |
| 5 | `pipeline` + gRPC-сервис распознавания + llama.cpp, задачи и напоминания | ⏭ следующий |
| 6 | Мобильное приложение (Expo) по мудборду | |
| 7 | Наблюдаемость, `notifier`, деплой по тегу на сервер в ЕС | |

## Шаг 5 · что сделать

Большой шаг; делить на две PR: **5a — распознавание**, **5b — разбор, задачи, напоминания**.

1. **Контракты.** `proto/stt/v1`: потоковый `Transcribe` (ключ S3 или поток байтов → сегменты с прогрессом).
   В `internal/events`: `stt.completed` / `stt.failed`, `analysis.requested` / `analysis.completed` / `analysis.failed`
   (только идентификаторы, версия, ключи S3; тексты — в S3 или в теле `*.completed` для `api`, решить в начале шага).
2. **`pipeline` (Go):** потребитель `stt.requested` (prefetch=1, ack после обработки, повтор с задержкой, после N
   попыток — DLQ), inbox по `message_id`. Запись удалена или `version` устарела → сообщение подтверждается и
   отбрасывается (так уже будет с событием, опубликованным до удаления записи).
3. **ffmpeg:** нормализация в 16 кГц моно для распознавания, копия для плеера (`audio_ready`) и `peaks` для волны,
   точная длительность и проверка `max_duration_seconds` (`audio_too_long`).
4. **`ml/stt` (Python):** тонкий gRPC-сервис, GigaAM или faster-whisper; локально — нативно на Mac (Metal/CPU).
5. **`api`:** потребитель `*.completed` / `*.failed`: статусы `transcribing` → `analyzing` → `ready` / `error`,
   сегменты и расшифровка в базе, поиск по расшифровке и разбору (расширить индекс `to_tsvector`).
   Ручки `getPlaybackAudio`, `reanalyzeRecording`, `exportRecording`, `listTasks`, `patchTask`, `listIdeas`, `listModels`.
6. **Разбор (5b):** llama.cpp по JSON Schema, пресеты `fast`/`smart` с запасными; задачи со ссылкой на момент
   (`segment_start`), напоминания относительно `recorded_at` и часового пояса. Ручные `title`/`category` не трогать.
7. **Тесты:** конвейер на вымышленных синтетических записях (TTS или тон), фейковый STT-сервер по gRPC в тестах.

## Сделано

### Шаг 4 · 2026-12-05 · [PR #5](https://github.com/St1cky1/tiho-recorder/pull/5)
- Контракт 0.4.0: `POST /uploads`, `GET`/`DELETE /uploads/{id}`, `POST /uploads/{id}/complete`; убраны
  `uploadRecording` и `UploadResult`; исходник — `302` на подписанный URL. Несовместимая правка до шага 6 —
  записана в журнал решений. Заодно убран дубль ключа `404` в `adminDeleteSession` (контракт не проходил линтер).
- Миграция `00003_recordings`: `recordings` (статус, `version`, ручные title/category, корзина, русский поиск
  по названию), `uploads` (multipart, `Idempotency-Key`, срок), `outbox`.
- `domain`: запись и её переходы (cancel/retry/trash/restore, удаление только из корзины), проверка загрузки
  (только `audio/*`, лимиты, имя файла без пути и управляющих символов, размер части под 10 000 частей).
- `usecase.Recordings`: загрузка с докачкой (свежие URL и отметки принятых частей), идемпотентные create и
  complete, дедупликация по `sha256`, архив с курсором и фильтрами, `updated_since` с запасом 30 с,
  уборка брошенных загрузок. `usecase.OutboxRelay` + `relayLoop` в `api` (backoff до 30 с, порядок сохраняется).
- Адаптеры: `adapter/s3` (aws-sdk-go-v2, path-style, отдельный публичный адрес для подписи — для телефона в LAN),
  `platform/rabbitmq` (топология с DLQ, издатель с подтверждениями и переподключением), Postgres на sqlc.
- `AdminUser.recordings_count` и `storage_bytes` считаются из записей. `/readyz` проверяет и S3.
- 13 операций контракта в HTTP. Новые переменные: `TIHO_S3_*`, `TIHO_RABBITMQ_URL`, `TIHO_UPLOAD_TTL`.
- Тесты: домен; сценарии на Postgres + SeaweedFS (загрузка частями, обрыв и докачка, повторы, дубль, отмена,
  истечение, изоляция пользователей, жизненный цикл, удаление стирает файлы и загрузки, поиск «встреча» → «Встречи»);
  relay с отказом брокера; HTTP end-to-end со скачиванием через `302`; публикация в настоящий RabbitMQ.
  Мутационная проверка: без события в outbox и без удаления из S3 тесты падают. Проверено вживую в `make stack`:
  6 МБ двумя частями, дубль, скачивание совпадает по sha256, событие в `stt.requested`, после удаления — 404 из S3,
  в логах нет имени файла, токена и подписей.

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
- `server_time` в списке записей — по часам `api`, а `updated_at` — по часам базы. Расхождение часов покрывает
  запас 30 с; если серверы разъедутся сильнее, брать `now()` из базы.
- Дедупликация по `sha256` не защищена от гонки: два одновременных `complete` одного файла с разными ключами
  создадут две записи. Для закрытой группы терпимо.
- Сообщение в очереди может пережить удаление записи (опубликовано раньше): `pipeline` должен молча его отбросить.
- Квота хранилища на пользователя пока не считается (только лимит размера файла).
- Лимиты попыток входа в Postgres (`auth_attempts`); Redis — если станет узким местом.

- Контракт: выгрузка своих данных (GDPR), ссылка задачи на момент записи (`segment_start`), напоминания (сущность и эндпоинты).
- Линтер контракта (`npx @redocly/cli lint contracts/openapi.yaml`) проходит; 11 предупреждений (нет `license`,
  описаний тегов, localhost в `servers`) — добавить проверку в CI и разобрать предупреждения.
- Замер моделей распознавания (GigaAM, faster-whisper large-v3-turbo) и LLM (Qwen3-30B-A3B, GigaChat-20B-A3B, 8B)
  на вымышленных записях 1/10/20 минут — до выбора сервера.
- Хостинг в ЕС — позже. Светлая тема — позже.
