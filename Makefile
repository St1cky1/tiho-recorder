COMPOSE := docker compose -f deploy/compose.yml
# Инструменты (oapi-codegen, sqlc, golangci-lint) закреплены в backend/tools/go.mod.
TOOL    := go tool -modfile=tools/go.mod
# Для `make run` и `make migrate`: api нативно, база из `make up`. Переопределяется окружением.
export TIHO_DATABASE_URL ?= postgres://tiho:tiho-dev@localhost:5432/tiho?sslmode=disable
export TIHO_AUTH_PEPPER  ?= local-dev-pepper-not-a-secret-0123456789
export TIHO_COOKIE_SECURE ?= false
export TIHO_S3_ACCESS_KEY ?= tiho-dev-access-key
export TIHO_S3_SECRET_KEY ?= tiho-dev-secret-key-local-only
export TIHO_RABBITMQ_URL ?= amqp://tiho:tiho-dev@localhost:5672/

.DEFAULT_GOAL := help
.PHONY: help up down ps logs psql nuke stack run migrate admin test test-unit lint fmt gen build

help: ## Показать команды
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-10s\033[0m %s\n", $$1, $$2}'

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

stack: ## Инфраструктура + api в контейнерах (сборка образа, миграции, запуск)
	$(COMPOSE) up -d --build --wait postgres rabbitmq seaweedfs api
	$(COMPOSE) up seaweedfs-init
	@echo "  api           http://localhost:8080/api/v1/health"

run: ## Запустить api нативно (нужен make up)
	cd backend && go run ./cmd/api migrate up && go run ./cmd/api serve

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

gen: ## Сгенерировать код из contracts/openapi.yaml (oapi-codegen) и SQL (sqlc)
	cd backend && go generate ./...
	@cd backend && if ls internal/api/adapter/postgres/queries/*.sql >/dev/null 2>&1; then \
		$(TOOL) sqlc generate; else echo "sqlc: запросов пока нет, пропускаю"; fi

build: ## Собрать бинарники в backend/bin
	cd backend && CGO_ENABLED=0 go build -trimpath -o bin/ ./cmd/...
