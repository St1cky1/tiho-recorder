// Package migrations встраивает SQL-миграции goose в бинарник.
//
// Правила: файл NNNNN_name.sql с секциями -- +goose Up / -- +goose Down; миграция обратно совместима
// хотя бы на один релиз (прод выкатывается тегом, откат — на предыдущий тег). Схема также служит
// источником для sqlc (backend/sqlc.yaml).
package migrations

import "embed"

// FS содержит все *.sql из этой папки.
//
//go:embed *.sql
var FS embed.FS
