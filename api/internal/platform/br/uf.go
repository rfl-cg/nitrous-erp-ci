package br

import (
	"slices"
	"strings"
)

// Unidades da Federação: a lista, o código IBGE e o nome de cada uma num só lugar. O exterior («EX») não é UF: quem o aceita trata à parte.
//
// Os códigos de duas casas são os da Tabela de Códigos de Unidades da Federação do IBGE (Resolução IBGE, DTB/Divisão Territorial
// Brasileira), a mesma que o Manual de Orientação do Contribuinte da NF-e usa em cUF e nos dois primeiros dígitos da chave de acesso.

type ufInfo struct{ sigla, codigo, nome string }

var tabelaUF = []ufInfo{
	{"AC", "12", "Acre"}, {"AL", "27", "Alagoas"}, {"AM", "13", "Amazonas"}, {"AP", "16", "Amapá"}, {"BA", "29", "Bahia"},
	{"CE", "23", "Ceará"}, {"DF", "53", "Distrito Federal"}, {"ES", "32", "Espírito Santo"}, {"GO", "52", "Goiás"}, {"MA", "21", "Maranhão"},
	{"MG", "31", "Minas Gerais"}, {"MS", "50", "Mato Grosso do Sul"}, {"MT", "51", "Mato Grosso"}, {"PA", "15", "Pará"}, {"PB", "25", "Paraíba"},
	{"PE", "26", "Pernambuco"}, {"PI", "22", "Piauí"}, {"PR", "41", "Paraná"}, {"RJ", "33", "Rio de Janeiro"}, {"RN", "24", "Rio Grande do Norte"},
	{"RO", "11", "Rondônia"}, {"RR", "14", "Roraima"}, {"RS", "43", "Rio Grande do Sul"}, {"SC", "42", "Santa Catarina"}, {"SE", "28", "Sergipe"},
	{"SP", "35", "São Paulo"}, {"TO", "17", "Tocantins"},
}

// UFs são as 27 siglas, em ordem alfabética. Não altere o resultado: é compartilhado.
var UFs = func() []string {
	l := make([]string, len(tabelaUF))
	for i, u := range tabelaUF {
		l[i] = u.sigla
	}
	return l
}()

var (
	ufPorCodigo = func() map[string]string {
		m := make(map[string]string, len(tabelaUF))
		for _, u := range tabelaUF {
			m[u.codigo] = u.sigla
		}
		return m
	}()
	ufPorNome = func() map[string]string {
		m := make(map[string]string, len(tabelaUF))
		for _, u := range tabelaUF {
			m[SemAcento(strings.ToLower(u.nome))] = u.sigla
		}
		return m
	}()
)

// UFValida diz se é uma das 27 siglas (maiúsculas, sem espaço). «EX» não é UF.
func UFValida(uf string) bool { return slices.Contains(UFs, uf) }

// CodigoUF devolve o código IBGE de duas casas da UF ("BA" → "29"), ou vazio se não existir.
func CodigoUF(uf string) string {
	for _, u := range tabelaUF {
		if u.sigla == uf {
			return u.codigo
		}
	}
	return ""
}

// UFDeCodigo é o inverso de CodigoUF ("29" → "BA"), ou vazio se não existir.
func UFDeCodigo(cod string) string { return ufPorCodigo[cod] }

// UFDeNome devolve a sigla pelo nome do estado, sem diferenciar caixa nem acento e ignorando espaços nas pontas
// («São Paulo» → "SP"), ou vazio se não existir.
func UFDeNome(nome string) string {
	return ufPorNome[SemAcento(strings.ToLower(strings.TrimSpace(nome)))]
}
