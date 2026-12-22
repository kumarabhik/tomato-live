// Package migrations embeds the versioned SQL migration files.
package migrations

import "embed"

// FS contains NNNN_name.sql files applied in ascending version order.
//
//go:embed *.sql
var FS embed.FS
