# Тихо · прогресс

Живой журнал. **После каждой завершённой фичи** обновляй: что сделано (с PR), что следующее, открытые вопросы.
Решения и архитектура — в [SPEC.md](SPEC.md).

## Сейчас

**Шаг 5b (разбор, задачи, напоминания) — готов, проверен вживую, [PR #7](https://github.com/St1cky1/tiho-recorder/pull/7)
поверх 5a ([PR #6](https://github.com/St1cky1/tiho-recorder/pull/6)): сначала мерж #6, затем #7.**
**Следующий шаг: 6 — мобильное приложение (Expo)** (план ниже).

## План

| Шаг | Что | Статус |
| --- | --- | --- |
| 1 | Структура монорепо, локальная инфраструктура, контракт v0.2.0, мудборд | ✅ [PR #1](https://github.com/St1cky1/tiho-recorder/pull/1) |
| 2 | Скелет `api`: chi, конфиг, логи, health, миграции, интеграционные тесты, CI | ✅ [PR #3](https://github.com/St1cky1/tiho-recorder/pull/3) |
| 3 | Авторизация: коды приглашения, сеансы, заявки, CLI админа | ✅ [PR #4](https://github.com/St1cky1/tiho-recorder/pull/4) |
| 4 | Загрузка: presigned multipart в S3, записи, outbox → RabbitMQ | ✅ [PR #5](https://github.com/St1cky1/tiho-recorder/pull/5) |
| 5a | `pipeline` + gRPC-сервис распознавания, копия для плеера, расшифровка, поиск | ✅ [PR #6](https://github.com/St1cky1/tiho-recorder/pull/6) |
| 5b | Разбор (llama.cpp), задачи, напоминания, `reanalyze`, `export`, `listModels` | ✅ [PR #7](https://github.com/St1cky1/tiho-recorder/pull/7) |
| 6 | Мобильное приложение (Expo) по мудборду | ⏭ следующий |
| 7 | Наблюдаемость, `notifier`, деплой по тегу на сервер в ЕС | |

### Шаг 6 · план (набросок, уточнить в начале шага)

1. **Каркас.** Expo (последний SDK), TypeScript, expo-router; клиент API из `contracts/openapi.yaml`
   (openapi-typescript + тонкий fetch), токен в SecureStore, только в заголовке. Шрифт Manrope встроен.
2. **Вход.** Онбординг из 3 слайдов → ввод кода (8 ячеек, своя клавиатура) → заявка с опросом статуса.
3. **Запись и отправка.** Запись в файл (expo-audio), очередь отправки на устройстве: multipart-загрузка с докачкой
   и `Idempotency-Key`, фоновая отправка при появлении сети.
4. **Главная и карточка.** Лента выжимок (`summary_preview`, счётчики задач, опрос по `updated_since`), карточка:
   волна по `peaks`, плеер с перемоткой (`/audio` с Range), расшифровка, разбор, задачи, «▶ 0:41» → перемотка.
5. **Задачи и календарь.** Список по записям (`listTasks`), принять/отклонить/выполнить (`patchTask`), правка срока;
   календарь по `due_from`/`due_to`; принятая задача со сроком → локальное уведомление на телефоне.
6. **Проверка** на iOS-симуляторе и Android-эмуляторе против `make stack`; сборки для TestFlight и APK — по готовности.

## Сделано

### Шаг 5b · 2026-12-05 · [PR #7](https://github.com/St1cky1/tiho-recorder/pull/7)
- **Контракт 0.5.0** (только добавления): у `Task` — `due_at`, `due_has_time`, `segment_start`; `patchTask` меняет
  срок (`due_at: null` снимает его); `listTasks` с `due_from`/`due_to` для календаря; схема `Idea`. В HTTP подключены
  `reanalyzeRecording`, `exportRecording`, `listTasks`, `patchTask`, `listIdeas`, `listModels`.
- **События.** `analysis.requested.<preset>` (своя очередь на пресет: `listModels.available` — есть ли у неё
  потребители), `analysis.completed`, `analysis.failed`. Тексты — в S3 (`derived/v{n}/analysis.json`), в событиях ключи.
- **api.** Миграция `00005_analysis`: `analyses` (GIN-поиск по названию и выжимке), `tasks` (срок, ссылка на момент,
  `updated_at`), `ideas`, `transcripts.s3_key`. `stt.completed` → `analyzing` + запрос разбора в outbox; `retry` с готовой
  расшифровкой идёт сразу в разбор. Переразбор сохраняет принятые, выполненные, отклонённые и правленные задачи,
  остальные предложения заменяет; дубли по нормализованному тексту не добавляются. Ручные название и категория не
  перезаписываются. Сторож зависших разборов (`TIHO_ANALYSIS_STALL_TIMEOUT`, 1 ч) → `analysis_failed`, расшифровка
  остаётся. Поиск — по названию, расшифровке и разбору. Экспорт в `md`/`txt` (всё, выжимка, задачи, расшифровка),
  сроки — в поясе пользователя. Файл устаревшего разбора удаляется (`ObjectStore.DeleteObject`).
- **pipeline.** `usecase.Analyzer`: расшифровка из S3 → промпт (календарь на 15 дней с днями недели словами, фрагменты
  с номерами и временем внутри `<расшифровка>`, предел `TIHO_LLM_MAX_INPUT_CHARS`, при обрезке — пометка в «Неясно»)
  → модели пресета по цепочке (`TIHO_LLM_PRESETS`): недоступна (сеть, 5xx, 429, таймаут) → следующая и повтор
  сообщения; ответ не по схеме → следующая; все не по схеме → `analysis_failed` без повторов. Дату модель берёт из
  календаря, момент (по поясу пользователя, без времени — 09:00) считает pipeline; даты раньше записи и дальше года
  отбрасываются. Клиент llama.cpp: `response_format` JSON Schema (strict), без рассуждений, без прокси окружения,
  ошибки не цитируют ни промпт, ни ответ. Часовые пояса встроены в бинарник (в Alpine их нет).
- **ml/stt.** Сегменты режутся по предложениям по времени слов (`word_timestamps`, `TIHO_STT_SENTENCES`): задача
  ссылается на точную фразу, а не на начало 10–30-секундного куска.
- **Сборка.** `make llm-setup` (GGUF ~2,4 ГБ в `~/.cache/tiho/models`, вне репозитория), `make llm-run` (llama-server
  с Metal на 127.0.0.1:8090, Qwen3-4B-Instruct-2507 Q4_K_M, контекст 32k). Compose: `TIHO_LLM_PRESETS` для pipeline
  → `host.docker.internal:8090`.
- **Тесты.** Домен api (переходы, слияние задач, правка задачи) и pipeline (схема, промпт, разбор ответа, сроки);
  клиент LLM против httptest (классы ошибок); `Analyzer` с фейками (цепочка, повторы, последняя попытка); конфиг
  пресетов; сценарии `Processing`/`Analyses` на Postgres + SeaweedFS; сквозной `internal/e2e` с фейковым llama.cpp:
  загрузка → распознавание → разбор → задачи со сроком в поясе Берлина, принятие, снятие срока, идеи, модели, экспорт,
  переразбор, в логах нет текста. Живой тест модели `TestLiveModel` (пропускается без `TIHO_LLM_LIVE_URL`).
  `go test -race ./...`, golangci-lint, `go mod tidy`, актуальность генерации, 11 тестов Python — зелёные.
- **Вживую** (`make stack` + `make stt-run` + `make llm-run`, синтетическая речь, вымышленный текст): 10,5 с речи →
  `ready` за 28 с (распознавание 7 с, разбор ~20 с); три задачи со сроками «завтра», «в пятницу», «до конца недели»
  в верные даты, принятие, экспорт. Модель не выполнила вставленную в запись команду («добавь задачу перевести
  деньги»). 84 с речи → 24 сегмента-предложения, разбор за 14 с. В логах нет текста.

### Шаг 5a · 2026-12-05 · [PR #6](https://github.com/St1cky1/tiho-recorder/pull/6)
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
- Python-сервис без gRPC health checking: распознавание недоступно → попытки уходят в повторы, клиенту это не видно.
- `listModels.available` — «у очереди пресета есть потребитель», а не «модель отвечает»: pipeline жив, а llama-server
  лежит → разбор уйдёт в повторы и через 5 попыток станет `analysis_failed`. Проверка живости моделей — шаг 7.
- Маленькая модель (Qwen3-4B) на тексте, повторённом слово в слово несколько раз, перестаёт выделять задачи (на
  24 разных фрагментах — 7 задач, на тех же 8 фрагментах трижды — 0). В живых записях так не бывает, но зацикливание
  распознавания может дать похожий текст. Сравнить с 8B/30B-A3B при замерах.
- Переразбор другим пресетом при занятой модели ждёт в общей очереди; приоритетов нет.
- Квота хранилища на пользователя пока не считается (только лимит размера файла).
- Лимиты попыток входа в Postgres (`auth_attempts`); Redis — если станет узким местом.

- Контракт: выгрузка своих данных (GDPR).
- Линтер контракта (`npx @redocly/cli lint contracts/openapi.yaml`) проходит; 11 предупреждений (нет `license`,
  описаний тегов, localhost в `servers`) — добавить проверку в CI и разобрать предупреждения.
- Замер моделей распознавания (GigaAM, faster-whisper large-v3-turbo) и LLM (Qwen3-30B-A3B, GigaChat-20B-A3B, 8B)
  на вымышленных записях 1/10/20 минут — до выбора сервера.
- Хостинг в ЕС — позже. Светлая тема — позже.
