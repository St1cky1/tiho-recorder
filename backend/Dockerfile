# Образы Go-сервисов «Тихо». Один Dockerfile на все сервисы модуля, сервис выбирается целью сборки:
#   docker build --target api .        distroless/static: без shell и пакетного менеджера
#   docker build --target pipeline .   Alpine + ffmpeg (конвейеру нужен бинарник ffmpeg)
# Контекст сборки — папка backend/. Сгенерированный код (oapi, sqlc, protobuf) лежит в git, генерация в образе не нужна.

FROM golang:1.27-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOFLAGS=-trimpath

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . .
ARG VERSION=dev
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    for s in api pipeline; do go build -ldflags "-s -w -X main.version=${VERSION}" -o /out/$s ./cmd/$s || exit 1; done

FROM alpine:3.25 AS pipeline
# ffmpeg из Alpine: AAC, Opus, MP3, FLAC — всё, что присылают телефоны и мессенджеры.
RUN apk add --no-cache ffmpeg ca-certificates && adduser -D -H -u 65532 nonroot
COPY --from=build /out/pipeline /usr/local/bin/service
USER nonroot:nonroot
ENV TIHO_WORK_DIR=/tmp
EXPOSE 8081
ENTRYPOINT ["/usr/local/bin/service"]

# api — последняя цель: она собирается по умолчанию (docker build . без --target).
FROM gcr.io/distroless/static-debian13:nonroot AS api
COPY --from=build /out/api /usr/local/bin/service
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/service"]
