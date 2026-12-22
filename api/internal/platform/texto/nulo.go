package texto

// Nulo devolve nil para texto vazio (coluna NULL) e o endereço de s nos demais casos. Não apara: " " vira um ponteiro para
// " ". Quem quer aparar antes usa num.Nz (DUP-103).
func Nulo(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
