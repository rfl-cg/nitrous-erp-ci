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
			switch campos[acesso.ClasseDaColuna(k)] {
			case "":
			case acesso.CampoOcultar:
				delete(l, k)
			default:
				l[k] = acesso.Mascarar(k, v)
			}
		}
	}
}

func semCusto(campos map[string]string) bool {
	return campos[acesso.ClasseCusto] == acesso.CampoOcultar
}

// semValorDeCompra tira das linhas e dos cartões o dinheiro das compras de quem tem o campo «custo» oculto (custo-58). As colunas
// saem em colunasVisiveis; aqui saem os valores, que a consulta traz de qualquer jeito.
func semValorDeCompra(campos map[string]string, cols []RelatorioColuna, out *Saida) {
	if !semCusto(campos) {
		return
	}
	linhas := slices.Clone(out.Linhas)
	for _, g := range out.Grupos {
		linhas = append(linhas, g.Linhas...)
	}
	for _, e := range out.Extras {
		linhas = append(linhas, e.Linhas...)
	}
	for _, c := range cols {
		if c.ValorCompra {
			for _, l := range linhas {
				delete(l, c.ID)
			}
		}
	}
	out.Cartoes = slices.DeleteFunc(slices.Clone(out.Cartoes), func(c RelatorioCartao) bool { return c.ValorCompra })
}

// recusarFiltroProtegido impede procurar por um dado que a pessoa não vê.
func recusarFiltroProtegido(campos, filtros map[string]string) error {
	for _, k := range slices.Sorted(maps.Keys(filtros)) {
		if filtros[k] != "" && campos[acesso.ClasseDaColuna(k)] != "" {
			return apperr.Invalid(map[string]string{k: "O seu acesso não mostra este dado: não é possível filtrar por ele."})
		}
	}
	return nil
}
