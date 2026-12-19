package relatorios

// Campos sensíveis nos relatórios (PERM-17, §13.3): a classe de uma coluna sai do nome dela (os relatórios usam os mesmos nomes). A coluna
// de classe oculta não aparece (nem no arquivo), a mascarada vem mascarada, e não se filtra pelo que não se vê. O custo continua pela
// marca Custo da coluna, que já passa por perms.PodeVerCustos.

import (
	"maps"
	"slices"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
)

var classeDasColunas = map[string]string{
	"cpf": acesso.ClassePessoal, "documento": acesso.ClassePessoal, "rg": acesso.ClassePessoal, "nascimento": acesso.ClassePessoal,
	"telefone": acesso.ClasseContato, "celular": acesso.ClasseContato, "celular2": acesso.ClasseContato, "telefone_celular": acesso.ClasseContato,
	"email": acesso.ClasseContato, "fax": acesso.ClasseContato, "cep": acesso.ClasseContato, "endereco": acesso.ClasseContato, "complemento": acesso.ClasseContato,
	"comissao":            acesso.ClasseComissao,
	"situacao_financeira": acesso.ClasseCredito, "limite_credito": acesso.ClasseCredito,
}

// restricoes é o argumento opcional das funções de coluna (nil = sem restrição de campo).
func restricoes(r []map[string]string) map[string]string {
	if len(r) == 0 {
		return nil
	}
	return r[0]
}

// protegerLinhas aplica às linhas o modo de cada classe (as linhas são montadas a cada consulta: podem ser alteradas).
func protegerLinhas(campos map[string]string, linhas []map[string]string) {
	if len(campos) == 0 {
		return
	}
	for _, l := range linhas {
		for k, v := range l {
			switch campos[classeDasColunas[k]] {
			case "":
			case acesso.CampoOcultar:
				delete(l, k)
			default:
				l[k] = acesso.Mascarar(k, v)
			}
		}
	}
}

// recusarFiltroProtegido impede procurar por um dado que a pessoa não vê.
func recusarFiltroProtegido(campos, filtros map[string]string) error {
	for _, k := range slices.Sorted(maps.Keys(filtros)) {
		if filtros[k] != "" && campos[classeDasColunas[k]] != "" {
			return apperr.Invalid(map[string]string{k: "O seu acesso não mostra este dado: não é possível filtrar por ele."})
		}
	}
	return nil
}
