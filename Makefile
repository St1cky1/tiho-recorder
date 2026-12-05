COMPOSE := docker compose -f deploy/compose.yml

.DEFAULT_GOAL := help
.PHONY: help up down ps logs psql nuke

help: ## Показать команды
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-8s\033[0m %s\n", $$1, $$2}'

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
