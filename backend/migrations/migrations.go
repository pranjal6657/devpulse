package migrations

import "embed"

// FS holds the versioned SQL files. They are applied in filename order, once each.
//
//go:embed *.sql
var FS embed.FS
