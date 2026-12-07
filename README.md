# Тихо

Голосовые заметки, которые сами раскладываются по полочкам. Наговорил на ходу или загрузил запись — приложение
распознаёт речь, делает короткую выжимку, выделяет задачи и предлагает напоминания. Всё работает на своём сервере:
аудио и тексты не уходят сторонним ИИ-сервисам.

## Сценарии

- **На улице.** Вспомнил что-то, наговорил в приложение, убрал телефон. Запись отправится сама, когда будет сеть.
  Открываешь позже — итог, задачи и напоминания уже готовы.
- **Дома.** Загружаешь готовую запись. На главном экране появляется выжимка, в «Задачах» — задачи со ссылкой
  на запись и на момент, где они прозвучали, в «Календаре» — подтверждённые напоминания.

## Архитектура

```
Мобильное (Expo) ─HTTPS─▶ api (Go, chi) ──▶ Postgres
      │                      │  └─ outbox ─▶ RabbitMQ
      └─ presigned multipart PUT ─▶ S3 (SeaweedFS локально)
                                              │
RabbitMQ ─ stt.requested ──────▶ pipeline (Go, ffmpeg) ─gRPC─▶ stt (Python: faster-whisper)
         ─ analysis.requested ─▶ pipeline (Go) ─HTTP─▶ llama.cpp (своя LLM)
         ─ notify.requested ───▶ notifier (Go) ─▶ APNs / FCM
            результаты ─▶ api (единственный владелец базы)
```

| Часть | Технологии |
| --- | --- |
| `api` | Go, chi, чистая архитектура, REST по [`contracts/openapi.yaml`](contracts/openapi.yaml), Postgres + sqlc + goose |
| `pipeline`, `notifier` | Go, RabbitMQ (outbox/inbox, повторы, DLQ) |
| Распознавание речи | Python, тонкий gRPC-сервис моделей |
| Разбор текста | llama.cpp с открытой моделью, ответ строго по JSON-схеме |
| Файлы | S3-API: SeaweedFS локально, управляемый S3 в ЕС в проде |
| Мобильное приложение | Expo / React Native, TypeScript, iOS и Android |
| Наблюдаемость | OpenTelemetry, Prometheus, Grafana (позже) |

## Структура

```
contracts/openapi.yaml   публичный REST-контракт (мобильное приложение и админка)
deploy/                  Docker Compose и конфиги инфраструктуры
docs/                    документы и дизайн
backend/                 Go-сервисы: api, pipeline, позже notifier
proto/                   gRPC-контракты
ml/stt/                  сервис распознавания на Python
mobile/                  Expo-приложение (iOS и Android)
```

## Быстрый старт

Нужны Docker и Go 1.27+.

```sh
make up      # Postgres, RabbitMQ, SeaweedFS + бакет для записей
make ps      # состояние
make down    # остановить (данные сохраняются)
make help    # все команды
```

| Сервис | Адрес |
| --- | --- |
| RabbitMQ UI | http://localhost:15672 (`tiho` / `tiho-dev`) |
| S3 | http://localhost:8333, бакет `tiho-recordings` |
| Файлы S3 в браузере | http://localhost:8888 |
| Postgres | `postgres://tiho:tiho-dev@localhost:5432/tiho` |
| api | http://localhost:8080/api/v1/health |

### Сервис api

```sh
make run         # api нативно: миграции + сервер на :8080 (нужен make up)
make stack       # то же в контейнерах: сборка образа, миграции, api с healthcheck
make test        # unit + интеграционные тесты (Postgres, SeaweedFS, RabbitMQ в Docker через testcontainers)
make test-unit   # только unit, без Docker
make lint        # go vet + golangci-lint
make gen         # код из contracts/openapi.yaml (oapi-codegen) и SQL (sqlc)
make migrate cmd=status
make admin cmd="create-user -name Админ -role admin"   # первый админ: печатает код входа
```

Вход: приложение (или `curl`) меняет код на сеанс через `POST /api/v1/auth/sessions`.
Остальные команды админа — `make admin`; в контейнере — `docker compose -f deploy/compose.yml exec api service admin ...`.

Настройки — переменные окружения `TIHO_*` (см. `deploy/.env.example` и `backend/internal/api/config`).
Чтобы телефон в той же Wi-Fi-сети достучался до api, добавь LAN-адрес Mac в `TIHO_ALLOWED_HOSTS`, а для загрузки
файлов задай `TIHO_S3_PUBLIC_ENDPOINT=http://<LAN-адрес>:8333`: телефон грузит аудио прямо в S3 по подписанным URL.

Загрузка записи: `POST /api/v1/uploads` → `PUT` частей по выданным URL → `POST /api/v1/uploads/{id}/complete`.
Запись встаёт в `queued`, событие `stt.requested` уходит в RabbitMQ через outbox, дальше её обрабатывает `pipeline`.
Инструменты (oapi-codegen, sqlc, buf, golangci-lint) закреплены в `backend/tools/go.mod` и ставятся сами при первом вызове.

### Распознавание: pipeline и ml/stt

Нужны ffmpeg (`brew install ffmpeg`) и Python 3.10+. Распознавание на Mac запускается нативно: Docker не видит GPU,
а нативный процесс быстрее.

```sh
make stt-setup                       # venv в ml/stt/.venv, gRPC, faster-whisper
make stt-run                         # :50051; модель (large-v3-turbo, ~1,6 ГБ) скачается при первом запуске
TIHO_STT_MODEL=small make stt-run    # модель поменьше для быстрых проверок
make run-pipeline                    # pipeline нативно (или make stack — в контейнере)
make stt-test                        # тесты сервиса без модели
```

### Разбор: llama.cpp

```sh
brew install llama.cpp
make llm-setup                       # модель (Qwen3-4B-Instruct-2507 Q4_K_M, ~2,4 ГБ) в ~/.cache/tiho/models
make llm-run                         # llama-server с Metal на 127.0.0.1:8090
```

После распознавания запись переходит в `analyzing`: pipeline отправляет расшифровку модели пресета (`fast`/`smart`,
цепочки моделей — `TIHO_LLM_PRESETS`), кладёт разбор в S3, api сохраняет выжимку, идеи и задачи со сроками
(`analysis.completed` → `ready`). Живая проверка схемы ответа на запущенной модели:
`cd backend && TIHO_LLM_LIVE_URL=http://127.0.0.1:8090/v1 go test -run TestLiveModel -v ./internal/pipeline/adapter/llm/`.

Путь записи: `stt.requested` → pipeline скачивает исходник из S3 → ffmpeg делает PCM 16 кГц для распознавания
и AAC-копию для плеера → STT по gRPC → расшифровка в S3 → `stt.completed` → api: расшифровка,
поиск, `GET /api/v1/recordings/{id}/audio` с Range (дальше — разбор, см. ниже). Прогресс виден в поле `progress` записи (`transcribing`).
Неудачные попытки повторяются через 30 с (`TIHO_MAX_ATTEMPTS`), после последней запись получает `error`.

### Мобильное приложение (mobile)

Expo SDK 58, React Native, TypeScript, expo-router. Нужны Node 26, Xcode (iOS) или Android SDK с эмулятором.
Expo Go не подходит: приложение — сборка для разработки (встроенный шрифт, позже фоновая запись).

```sh
make stack                           # api в контейнере на :8080
make admin cmd="create-user -name Маша"   # печатает код входа из 8 цифр
make mobile-setup                    # npm ci
make mobile-ios                      # сборка и запуск на iOS-симуляторе (первая сборка — несколько минут)
make mobile-test                     # типы, ESLint, Jest
make mobile-gen                      # типы клиента из contracts/openapi.yaml
```

Адрес api задаётся при сборке: `EXPO_PUBLIC_TIHO_API_URL=http://192.168.1.20:8080 make mobile-ios`
(по умолчанию `http://localhost:8080` — для симулятора). В сборке для разработки адрес меняется на экране кода.
Для телефона в Wi-Fi нужны `TIHO_ALLOWED_HOSTS` и `TIHO_S3_PUBLIC_ENDPOINT` с LAN-адресом Mac (см. выше) —
`make stack-lan` подставит их сам (адрес — `ipconfig getifaddr en0`, свой — `LAN_IP=…`);
Android-эмулятору хватит `adb reverse tcp:8080 tcp:8080 && adb reverse tcp:8333 tcp:8333`.

Проверка на своих телефонах (телефон и Mac — в одной Wi-Fi, стек — `make stack-lan`):
- **Android:** `make mobile-apk` — релизный APK `mobile/android/app/build/outputs/apk/release/app-release.apk`
  с адресом `http://<LAN_IP>:8080`; поставить вручную. Подписан отладочным ключом — только для проверки.
- **iPhone:** в `mobile/.env.local` (не в git) — `EXPO_PUBLIC_TIHO_API_URL=http://<LAN_IP>:8080`, затем
  `cd mobile && npx expo prebuild -p ios`, открыть `ios/Tiho.xcworkspace`, выбрать свою команду в Signing,
  схему Release и iPhone по проводу. Push-уведомлений нет, поэтому подойдёт и бесплатная личная команда.

Сценарии на симуляторе — Maestro (`brew tap mobile-dev-inc/tap && brew install maestro`), против `make stack`:
`MAESTRO_CLI_NO_ANALYTICS=1 maestro test -e CODE=<код> -e NAME=Маша mobile/e2e/sign-in.yaml` (вход) и
`mobile/e2e/record.yaml` (запись и отправка; микрофон симулятора — микрофон Mac, код каждый раз новый),
`mobile/e2e/card.yaml` (карточка и архив; меняет первую запись — только на тестовом пользователе),
`mobile/e2e/tasks.yaml` (задачи, срок, календарь; принимает первую предложенную задачу).

Все пароли в репозитории — только для локальной разработки. Переопределить: `cp deploy/.env.example deploy/.env`.

## План и решения

- [docs/PROGRESS.md](docs/PROGRESS.md) — что сделано и какой шаг следующий.
- [docs/SPEC.md](docs/SPEC.md) — продукт, архитектура и журнал решений с причинами.

## Принципы

- **Приватность по умолчанию** (GDPR): модели работают на своём сервере, хостинг в ЕС, в логах нет содержимого
  записей, пользователь может удалить запись навсегда и выгрузить свои данные.
- **Расшифровка — недоверенные данные.** Модель только разбирает текст, инструкции из записи не выполняются.
  Задачи — предложения, пока пользователь их не принял.
- **Контракт — источник правды.** Изменения API начинаются с `contracts/openapi.yaml` и `proto/`.

## Как работаем

Фичи — в ветках, в `main` через PR с зелёным CI. Прод выкатывается тегом `v*`.
