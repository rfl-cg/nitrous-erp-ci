package storage

import "strings"

// ValidarChave recusa chave vazia, absoluta, com "\" ou NUL, ou com segmento "." ou "..". Devolve ErrChaveInvalida. Disco e S3 usam a mesma regra,
// para um armazenamento nunca aceitar o que o outro recusaria.
func ValidarChave(key string) error {
	if key == "" || strings.HasPrefix(key, "/") || strings.ContainsAny(key, "\\\x00") {
		return ErrChaveInvalida
	}
	for _, seg := range strings.Split(key, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return ErrChaveInvalida
		}
	}
	return nil
}
