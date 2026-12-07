// Package migrations embeds the SQL migration files so the API binary can
// apply them without the migrations directory at runtime. The same files are
// used by the local golang-migrate CLI.
package migrations

import "embed"

// FS holds every *.sql migration file.
//
//go:embed *.sql
var FS embed.FS
