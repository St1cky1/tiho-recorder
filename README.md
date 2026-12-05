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
RabbitMQ ─ stt.requested ──────▶ pipeline (Go) ─gRPC─▶ stt (Python: GigaAM / faster-whisper)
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
backend/                 Go-сервисы: api (шаг 2), pipeline, notifier
proto/                   gRPC-контракты                  (шаг 5)
ml/stt/                  сервис распознавания на Python   (шаг 5)
mobile/                  Expo-приложение                 (шаг 6)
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
Запись встаёт в `queued`, событие `stt.requested` уходит в RabbitMQ через outbox (его обработает `pipeline` на шаге 5).
Инструменты (oapi-codegen, sqlc, golangci-lint) закреплены в `backend/tools/go.mod` и ставятся сами при первом вызове.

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
