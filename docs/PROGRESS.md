# Тихо · прогресс

Живой журнал. **После каждой завершённой фичи** обновляй: что сделано (с PR), что следующее, открытые вопросы.
Решения и архитектура — в [SPEC.md](SPEC.md).

## Сейчас

**Шаг 5a (распознавание) — готов, проверен вживую, PR открывается из ветки `feat/stt`.**
**Следующий шаг: 5b — разбор, задачи, напоминания** (план ниже).

## План

| Шаг | Что | Статус |
| --- | --- | --- |
| 1 | Структура монорепо, локальная инфраструктура, контракт v0.2.0, мудборд | ✅ [PR #1](https://github.com/St1cky1/tiho-recorder/pull/1) |
| 2 | Скелет `api`: chi, конфиг, логи, health, миграции, интеграционные тесты, CI | ✅ [PR #3](https://github.com/St1cky1/tiho-recorder/pull/3) |
| 3 | Авторизация: коды приглашения, сеансы, заявки, CLI админа | ✅ [PR #4](https://github.com/St1cky1/tiho-recorder/pull/4) |
| 4 | Загрузка: presigned multipart в S3, записи, outbox → RabbitMQ | ✅ [PR #5](https://github.com/St1cky1/tiho-recorder/pull/5) |
| 5a | `pipeline` + gRPC-сервис распознавания, копия для плеера, расшифровка, поиск | ✅ ветка `feat/stt` |
| 5b | Разбор (llama.cpp), задачи, напоминания, `reanalyze`, `export`, `listModels` | ⏭ следующий |
| 6 | Мобильное приложение (Expo) по мудборду | |
| 7 | Наблюдаемость, `notifier`, деплой по тегу на сервер в ЕС | |

### Шаг 5b · план

1. **События:** `analysis.requested` (api → pipeline: id, версия, пресет, ключ расшифровки), `analysis.completed`
   (ключ `derived/v{n}/analysis.json`, фактическая модель), `analysis.failed`. Тексты — снова в S3.
2. **api:** `stt.completed` → `analyzing` + `analysis.requested` в outbox (а не `ready`). `retry` при готовой расшифровке
   идёт сразу в разбор; `transcript_available` в `ProcessingError`. Таблицы `analyses`, `tasks` (`segment_start`),
   `ideas`; поиск по разбору. Ручные `title`/`category` не перезаписываются.
3. **pipeline:** клиент llama.cpp (OpenAI-совместимый `/v1/chat/completions`, `response_format` с JSON Schema),
   пресеты `fast`/`smart` с цепочкой запасных (`TIHO_MODEL_PRESETS`-конфиг на стороне pipeline), невалидный JSON →
   следующая модель. Расшифровка в промпте — недоверенные данные, без инструментов.
4. **Напоминания:** срок из `due_hint` в дату относительно `recorded_at` и часового пояса пользователя (пояс — в событии).
   Контракт: сущность напоминания и ссылка задачи на момент (`segment_start`) — сначала в `openapi.yaml`.
5. **Ручки:** `reanalyzeRecording`, `exportRecording`, `listTasks`, `patchTask`, `listIdeas`, `listModels`
   (`available` — по числу потребителей очереди).
6. **Тесты:** фейковый llama.cpp по HTTP; сквозной тест до задач.
7. **Мелкие сегменты для «▶ 0:41».** На короткой записи faster-whisper отдаёт один сегмент на 10 с; для ссылок задач
   на момент включить `word_timestamps` и резать сегменты по предложениям (или давать LLM время слов).

## Сделано

### Шаг 5a · 2026-12-05 · ветка `feat/stt`
- **Контракты.** `proto/stt/v1`: двунаправленный поток `Transcribe` (config, затем PCM s16le 16 кГц частями →
  прогресс, сегменты, `done`; ошибки — статусы gRPC). buf lint, генерация Go через `go tool buf` (закреплён
  в `tools/go.mod`), Python — grpcio-tools. `internal/events`: `stt.progress`, `stt.completed`, `stt.failed`,
  `TranscriptArtifact` и раскладка ключей S3 (`RecordingPrefix`, `DerivedPrefix`, `ResultMessageID`).
- **platform.** RabbitMQ: очереди ожидания `<queue>.retry` (TTL 30 с, возврат dead-letter, at-least-once),
  потребитель с ack после обработки, prefetch, номером попытки, DLQ, переподключением и возвратом сообщения при
  остановке; издатель с именем сервиса. Общий клиент S3 (`platform/s3`), адаптер api переведён на него.
- **`pipeline` (Go, новый сервис).** Чистая архитектура: `domain` (окончательные ошибки, волна RMS на 80 точек),
  `usecase.Transcriber` (S3 → ffmpeg → копия для плеера → STT → расшифровка в S3 → `stt.completed`; прогресс не
  чаще 2 с; последняя попытка → `stt.failed internal`), адаптеры `s3`, `ffmpeg` (один проход: PCM + AAC 64k M4A,
  читает не больше лимита+1 с, теги файла не логируются), `stt` (gRPC-клиент), `consumer`. `/readyz` и
  `pipeline healthcheck`. Образ — цель `pipeline` (Alpine 3.25 + ffmpeg, 209 МБ).
- **`ml/stt` (Python).** Тонкий gRPC-сервер, движок faster-whisper (VAD, `condition_on_previous_text=False`),
  слот на одно распознавание, лимит длины, ошибки модели → `INTERNAL` без текста. Логи JSON только с id и числами.
  pytest на фейковом движке (10 тестов). Dockerfile (CPU, модель в томе `/models`).
- **`api`.** Миграция `00004_transcripts`: в `recordings` — `progress`, `playback_key`, `playback_bytes`, `peaks`;
  таблицы `transcripts` (GIN-индекс для поиска) и `inbox`. Домен: `TranscriptionProgress` (не убывает),
  `CompleteTranscription` (пусто → `no_speech`, но плеер остаётся), `FailTranscription`, `Stall`. `usecase.Processing`:
  inbox, проверка версии и статуса, чтение расшифровки из S3, уборка файлов непринятых версий и файлов удалённых
  записей, сторож зависших распознаваний, чистка inbox. Потребители трёх очередей в `api serve`, корректная остановка.
  HTTP: карточка с расшифровкой и сегментами (во всех ответах `RecordingDetail`), `audio_ready`, `peaks`, `progress`,
  поиск по расшифровке, `getPlaybackAudio` с Range (200/206/416). Новые переменные: `TIHO_STT_STALL_TIMEOUT`,
  `TIHO_EVENT_ATTEMPTS`; у pipeline — `TIHO_STT_ADDR`, `TIHO_STT_LANGUAGE`, `TIHO_MAX_ATTEMPTS`, `TIHO_CONCURRENCY`,
  `TIHO_FFMPEG_PATH`, `TIHO_WORK_DIR`, `TIHO_HEALTH_ADDR`.
- **Сборка.** Dockerfile с целями `api`/`pipeline`; Compose: сервис `pipeline`, `stt` под профилем `stt`. Makefile:
  `run-pipeline`, `proto-lint`, `stt-setup|run|test|gen`, `gen` включает buf. CI: ffmpeg в тестах, buf lint и
  актуальность protobuf-кода, сборка обоих образов; новый workflow `ml-stt` (pytest, актуальность кода, образ).
- **Тесты.** Домен api и pipeline; ffmpeg на синтетическом тоне (WAV, AAC, Opus, слишком длинный, битый файл);
  gRPC-клиент против фейкового сервера (`stttest`); сценарий `Transcriber` с фейками; потребитель на настоящем
  RabbitMQ (повтор с задержкой, DLQ, возврат при остановке); `Processing` на Postgres + SeaweedFS (принятие,
  дубли, устаревшие версии, сбои, сироты, сторож, удаление стирает всё); **сквозной** `internal/e2e`: HTTP-загрузка
  → outbox → RabbitMQ → pipeline (настоящий ffmpeg, фейковый STT) → api → карточка, поиск, плеер с Range, удаление;
  в логах нет текста и имени файла. `go test -race ./...` зелёный; мутации (снять проверку версии, не удалять файлы
  непринятой версии) тесты ловят.
- **Вживую** (`make stack` + `make stt-run`, `large-v3-turbo`, синтетическая речь `say -v Milena`, вымышленный текст):
  контейнер pipeline достаёт нативный STT на 127.0.0.1 через `host.docker.internal`; 10,5 с речи → `ready`,
  расшифровка дословная (ё → е), поиск «хлеба» находит «хлеб», плеер 206/200; 83,6 с «планёрки» → 24 сегмента,
  прогресс в API. Скорость на M3 Pro: CPU int8 — 22,5 с (3,7× реального времени), **MPS float16 — 9,4 с (≈9×)**
  при том же тексте → MPS по умолчанию в `make stt-run` на Apple Silicon. STT выключен → попытка уходит в повтор,
  после подъёма запись готова через ~33 с. В логах api, pipeline и stt нет текста, имени файла, подписей и токенов.
  Модель качается ~1,6 ГБ один раз (первый запуск 165 с, дальше загрузка 3 с). Образ `ml/stt` собирается (617 МБ, nonroot).
- Сторонние логгеры STT (faster-whisper, httpx) ограничены WARNING: на DEBUG они могут вывести данные.
- ffmpeg открывает исходник только как локальный файл и только в списке аудиоконтейнеров (MP4/M4A/3GP, WebM/MKV,
  OGG, WAV, MP3, FLAC, AAC, CAF, AMR, AIFF). Нашлось в CI: ffmpeg 6.1 узнавал в мусоре «сырой» AMR и отдавал шум.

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
- Отмена записи не останавливает уже идущее распознавание: pipeline доводит его до конца, api отбрасывает результат.
  Для длинных записей — событие отмены (fanout) или внутренняя ручка «жива ли версия» перед распознаванием.
- Прогресс пишется в базу каждые ~2 с на запись (и двигает `updated_at` для опроса списка). При десятках
  одновременных распознаваний — копить прогресс в памяти/Redis.
- `storage_bytes` в админке считает исходник и копию для плеера, но не расшифровку в S3.
- Python-сервис без gRPC health checking: `listModels.available` (5b) пока брать из числа потребителей очереди.
- Квота хранилища на пользователя пока не считается (только лимит размера файла).
- Лимиты попыток входа в Postgres (`auth_attempts`); Redis — если станет узким местом.

- Контракт: выгрузка своих данных (GDPR), ссылка задачи на момент записи (`segment_start`), напоминания (сущность и эндпоинты).
- Линтер контракта (`npx @redocly/cli lint contracts/openapi.yaml`) проходит; 11 предупреждений (нет `license`,
  описаний тегов, localhost в `servers`) — добавить проверку в CI и разобрать предупреждения.
- Замер моделей распознавания (GigaAM, faster-whisper large-v3-turbo) и LLM (Qwen3-30B-A3B, GigaChat-20B-A3B, 8B)
  на вымышленных записях 1/10/20 минут — до выбора сервера.
- Хостинг в ЕС — позже. Светлая тема — позже.
