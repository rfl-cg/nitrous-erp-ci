package rotuloslog

import "strings"

// Nome devolve o rótulo em português de um registro do audit_log («Venda ou orçamento · Cancelado»), com a mesma ordem de
// preferência da consulta no banco: a ação da entidade, a ação genérica e, sem rótulo, a chave.
func Nome(entidade, acao string) string {
	e, ok := entidades[entidade]
	if !ok {
		e = entidade
	}
	a, ok := porAcao[entidade+":"+acao]
	if !ok {
		if a, ok = porAcao[acao]; !ok {
			a = acao
		}
	}
	return e + " · " + a
}

// Procurar devolve os códigos cujo nome em português casa: entidades, pares «entidade.ação» e ações genéricas. Serve à busca por
// texto, que olha só códigos e rótulos, nunca o conteúdo do registro.
func Procurar(casa func(nome string) bool) (objetos, pares, genericas []string) {
	for k, v := range entidades {
		if casa(v) {
			objetos = append(objetos, k)
		}
	}
	for k, v := range porAcao {
		if !casa(v) {
			continue
		}
		if ent, acao, ok := strings.Cut(k, ":"); ok {
			pares = append(pares, ent+"."+acao)
		} else {
			genericas = append(genericas, k)
		}
	}
	return objetos, pares, genericas
}
