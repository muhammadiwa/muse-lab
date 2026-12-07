// Package migrations embeds the ordered SQL migration files. The files follow
// the golang-migrate convention (`-- +migrate Up` / `-- +migrate Down`).
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
