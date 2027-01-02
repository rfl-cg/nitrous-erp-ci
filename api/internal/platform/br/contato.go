package br

// SQLCelularOuTelefone devolve a expressão SQL da regra «celular, senão telefone» (DUP-37): o celular quando
// preenchido, senão o telefone, senão texto vazio (nunca NULL). Recebe só nomes de coluna fixos do código
// (ex.: "p.celular", "p.telefone"); nunca interpole texto do usuário aqui.
func SQLCelularOuTelefone(celular, telefone string) string {
	return "coalesce(nullif(" + celular + ", ''), nullif(" + telefone + ", ''), '')"
}

// CelularOuTelefoneFunc é a mesma regra em Go, para quando o destino precisa passar por uma normalização (ex.: número
// de WhatsApp válido): devolve normaliza(celular) se não ficar vazio, senão normaliza(telefone).
func CelularOuTelefoneFunc(normaliza func(string) string, celular, telefone string) string {
	if v := normaliza(celular); v != "" {
		return v
	}
	return normaliza(telefone)
}
