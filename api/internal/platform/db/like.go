package db

import "nitrous/api/internal/platform/busca"

// EscaparLike protege %, _ e \ de um texto digitado, para usar em LIKE/ILIKE.
func EscaparLike(s string) string { return busca.EscaparLike(s) }

// Contem monta o padrão `%texto%` de um LIKE/ILIKE com o texto digitado como literal.
func Contem(s string) string { return busca.Contem(s) }
