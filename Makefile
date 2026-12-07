COMPOSE := docker compose -f deploy/compose.yml
# Адрес Mac в домашней сети — для телефона (make stack-lan, make mobile-apk).
LAN_IP ?= $(shell ipconfig getifaddr en0 2>/dev/null || hostname -I 2>/dev/null | cut -d' ' -f1)
# Инструменты (oapi-codegen, sqlc, golangci-lint) закреплены в backend/tools/go.mod.
TOOL    := go tool -modfile=tools/go.mod
# Для `make run` и `make migrate`: api нативно, база из `make up`. Переопределяется окружением.
export TIHO_DATABASE_URL ?= postgres://tiho:tiho-dev@localhost:5432/tiho?sslmode=disable
export TIHO_AUTH_PEPPER  ?= local-dev-pepper-not-a-secret-0123456789
export TIHO_COOKIE_SECURE ?= false
export TIHO_S3_ACCESS_KEY ?= tiho-dev-access-key
export TIHO_S3_SECRET_KEY ?= tiho-dev-secret-key-local-only
export TIHO_RABBITMQ_URL ?= amqp://tiho:tiho-dev@localhost:5672/
# Сервис распознавания (make stt-run): модель и адрес.
export TIHO_STT_MODEL ?= large-v3-turbo
# На Apple Silicon — Metal (MPS) в float16: в 2,4 раза быстрее CPU на M3 Pro при том же тексте.
# Бэкенд экспериментальный: при сбоях — TIHO_STT_DEVICE=cpu TIHO_STT_COMPUTE_TYPE=int8 make stt-run.
ifeq ($(shell uname -sm),Darwin arm64)
export TIHO_STT_DEVICE ?= mps
export TIHO_STT_COMPUTE_TYPE ?= float16
endif
# Языковая модель разбора (make llm-setup, make llm-run): llama-server с Metal. Файл модели (~2,5 ГБ) — вне
# репозитория, в ~/.cache/tiho/models. Контекст — под 45 минут речи (TIHO_LLM_MAX_INPUT_CHARS у pipeline).
LLM_REPO ?= unsloth/Qwen3-4B-Instruct-2507-GGUF
LLM_FILE ?= Qwen3-4B-Instruct-2507-Q4_K_M.gguf
LLM_DIR  ?= $(HOME)/.cache/tiho/models
LLM_CTX  ?= 32768
STT_VENV := ml/stt/.venv
STT_PY   := $(STT_VENV)/bin/python

.DEFAULT_GOAL := help
.PHONY: help up down ps logs psql nuke stack run run-pipeline migrate admin test test-unit lint fmt gen proto-lint build \
	stt-setup stt-run stt-test stt-gen llm-setup llm-run \
	mobile-setup mobile-ios mobile-android mobile-start mobile-test mobile-gen

help: ## Показать команды
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-14s\033[0m %s\n", $$1, $$2}'

up: ## Поднять инфраструктуру (Postgres, RabbitMQ, SeaweedFS) и дождаться готовности
	$(COMPOSE) up -d --wait postgres rabbitmq seaweedfs
	$(COMPOSE) up seaweedfs-init
	@echo ""
	@echo "  RabbitMQ UI   http://localhost:15672  (tiho / tiho-dev)"
	@echo "  S3            http://localhost:8333   (bucket tiho-recordings)"
	@echo "  S3 файлы      http://localhost:8888"
	@echo "  Postgres      postgres://tiho:tiho-dev@localhost:5432/tiho"

down: ## Остановить контейнеры (данные сохраняются)
	$(COMPOSE) down

ps: ## Состояние контейнеров
	$(COMPOSE) ps

logs: ## Логи (make logs s=rabbitmq для одного сервиса)
	$(COMPOSE) logs -f --tail=100 $(s)

psql: ## Консоль Postgres
	$(COMPOSE) exec postgres psql -U tiho -d tiho

nuke: ## Удалить контейнеры И ВСЕ ЛОКАЛЬНЫЕ ДАННЫЕ (volumes)
	@read -p "Удалить все локальные данные Postgres, RabbitMQ и S3? [y/N] " ok && [ "$$ok" = "y" ]
	$(COMPOSE) down -v

# ─── backend

stack: ## Инфраструктура + api + pipeline в контейнерах (распознавание и модель — make stt-run и make llm-run рядом)
	$(COMPOSE) up -d --build --wait postgres rabbitmq seaweedfs api pipeline
	$(COMPOSE) up seaweedfs-init
	@echo "  api           http://localhost:8080/api/v1/health"
	@echo "  pipeline      ждёт распознавание на host.docker.internal:50051 (make stt-run)"
	@echo "                и языковую модель на host.docker.internal:8090 (make llm-run)"

run: ## Запустить api нативно (нужен make up)
	cd backend && go run ./cmd/api migrate up && go run ./cmd/api serve

run-pipeline: ## Запустить pipeline нативно (нужны make up, ffmpeg, make stt-run и make llm-run)
	cd backend && go run ./cmd/pipeline serve

migrate: ## Миграции нативно: make migrate cmd=up|down|status (по умолчанию up)
	cd backend && go run ./cmd/api migrate $(or $(cmd),up)

admin: ## Админ нативно: make admin cmd="create-user -name Маша -role admin" (make admin — справка)
	cd backend && go run ./cmd/api admin $(or $(cmd),help)

test: ## Все тесты, включая интеграционные (нужен Docker)
	cd backend && go test -race ./...

test-unit: ## Только unit-тесты, без Docker
	cd backend && go test -race -short ./...

lint: ## go vet + golangci-lint
	cd backend && go vet ./... && $(TOOL) golangci-lint run ./...

fmt: ## Отформатировать Go-код
	cd backend && $(TOOL) golangci-lint fmt ./...

gen: ## Сгенерировать Go-код: contracts/openapi.yaml (oapi-codegen), SQL (sqlc), proto/ (buf)
	cd backend && go generate ./...
	cd backend && $(TOOL) sqlc generate
	cd backend && $(TOOL) buf generate ../proto --template buf.gen.yaml

proto-lint: ## Проверить gRPC-контракты (buf lint)
	cd backend && $(TOOL) buf lint ../proto

build: ## Собрать бинарники в backend/bin
	cd backend && CGO_ENABLED=0 go build -trimpath -o bin/ ./cmd/...

# ─── распознавание речи (ml/stt, Python)

stt-setup: ## Окружение сервиса распознавания: venv, зависимости, faster-whisper
	python3 -m venv $(STT_VENV)
	$(STT_PY) -m pip install -q --upgrade pip
	$(STT_PY) -m pip install -q -e 'ml/stt[dev,whisper]'

stt-run: ## Запустить распознавание нативно на :50051 (модель скачается при первом запуске)
	cd ml/stt && .venv/bin/python -m tiho_stt

llm-setup: ## Скачать модель разбора (GGUF с Hugging Face) в ~/.cache/tiho/models
	@mkdir -p $(LLM_DIR)
	@test -s $(LLM_DIR)/$(LLM_FILE) || curl -fL --retry 3 -C - -# -o $(LLM_DIR)/$(LLM_FILE).part \
		https://huggingface.co/$(LLM_REPO)/resolve/main/$(LLM_FILE) && \
		{ test -s $(LLM_DIR)/$(LLM_FILE) || mv $(LLM_DIR)/$(LLM_FILE).part $(LLM_DIR)/$(LLM_FILE); }
	@ls -lh $(LLM_DIR)/$(LLM_FILE)

llm-run: ## Запустить языковую модель разбора (llama.cpp) нативно на :8090 (нужен make llm-setup)
	@command -v llama-server >/dev/null || { echo "нужен llama.cpp: brew install llama.cpp"; exit 1; }
	@test -s $(LLM_DIR)/$(LLM_FILE) || { echo "нет модели: make llm-setup"; exit 1; }
	llama-server -m $(LLM_DIR)/$(LLM_FILE) --host 127.0.0.1 --port 8090 -c $(LLM_CTX) -np 1 --jinja --no-ui

stt-test: ## Тесты сервиса распознавания (без модели)
	cd ml/stt && .venv/bin/python -m pytest -q

stt-gen: ## Сгенерировать Python-код из proto/ (grpcio-tools)
	cd ml/stt && .venv/bin/python -m grpc_tools.protoc -I ../../proto --python_out=. --pyi_out=. \
		--grpc_python_out=. ../../proto/stt/v1/stt.proto

# ─── мобильное приложение (mobile, Expo)

mobile-setup: ## Зависимости мобильного приложения (npm ci)
	cd mobile && npm ci

mobile-ios: ## Собрать и запустить на iOS-симуляторе (сборка для разработки; api — make stack)
	cd mobile && npx expo run:ios

mobile-android: ## Собрать и запустить на Android (эмулятор или телефон по USB; api — make stack)
	cd mobile && npx expo run:android

stack-lan: ## make stack + доступ с телефона в той же Wi-Fi: api и S3 по адресу Mac в сети (LAN_IP=… — свой адрес)
	TIHO_ALLOWED_HOSTS=localhost,127.0.0.1,$(LAN_IP) TIHO_S3_PUBLIC_ENDPOINT=http://$(LAN_IP):8333 \
		$(COMPOSE) up -d --build --wait postgres rabbitmq seaweedfs api pipeline
	$(COMPOSE) up seaweedfs-init
	@echo "api для телефона: http://$(LAN_IP):8080"

mobile-apk: ## Релизный APK для установки на Android вручную; сервер — http://LAN_IP:8080 (нужен make stack-lan)
	cd mobile && EXPO_PUBLIC_TIHO_API_URL=http://$(LAN_IP):8080 npx expo prebuild -p android --clean --no-install
	cd mobile/android && EXPO_PUBLIC_TIHO_API_URL=http://$(LAN_IP):8080 ./gradlew assembleRelease
	@echo "APK: mobile/android/app/build/outputs/apk/release/app-release.apk (сервер http://$(LAN_IP):8080)"

mobile-start: ## Только Metro для уже установленной сборки
	cd mobile && npx expo start --dev-client

mobile-test: ## Проверки мобильного: типы, линтер, тесты
	cd mobile && npm run typecheck && npm run lint && npm test

mobile-gen: ## Типы клиента API из contracts/openapi.yaml (openapi-typescript)
	cd mobile && npm run gen:api
