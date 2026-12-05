// Package migrations embeds the SQL schema migrations into the binary.
//
// Files are applied in order by golang-migrate: NNNN_name.up.sql / NNNN_name.down.sql.
// Migrations are additive: never edit a committed migration, add a new one.
package migrations

import "embed"

// FS holds all *.sql migration files.
//
//go:embed *.sql
var FS embed.FS
