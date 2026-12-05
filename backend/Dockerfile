# Образ Go-сервиса «Тихо». Один Dockerfile на все сервисы модуля: --build-arg SERVICE=api|pipeline|notifier.
# Контекст сборки — папка backend/. Сгенерированный код (oapi, sqlc) лежит в git, генерация в образе не нужна.

FROM golang:1.27-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOFLAGS=-trimpath

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . .
ARG SERVICE=api
ARG VERSION=dev
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go build -ldflags "-s -w -X main.version=${VERSION}" -o /out/service ./cmd/${SERVICE}

# distroless/static: без shell и пакетного менеджера, пользователь nonroot (65532).
FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /out/service /usr/local/bin/service
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/service"]
