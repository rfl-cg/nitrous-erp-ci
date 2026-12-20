// Package migrations embute os arquivos SQL no binário da API.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
