// Package casar é o único comparador de permissões com curinga do Nitrous. Fica numa folha (sem imports do projeto) para que o
// authctx.Principal.Can e o motor de acesso usem exatamente a mesma regra, sem ciclo de importação.
package casar

import "strings"

// Prefixo diz se a concessão é um curinga de módulo («cadastros.*») e devolve o prefixo («cadastros.»).
func Prefixo(g string) (string, bool) {
	if strings.HasSuffix(g, ".*") {
		return strings.TrimSuffix(g, "*"), true
	}
	return "", false
}

// Concessao diz se uma concessão cobre a ação: «*» cobre tudo, «x.*» cobre o que começa por «x.», o resto só a chave igual.
func Concessao(g, acao string) bool {
	if g == "*" || g == acao {
		return true
	}
	pre, ok := Prefixo(g)
	return ok && strings.HasPrefix(acao, pre)
}
