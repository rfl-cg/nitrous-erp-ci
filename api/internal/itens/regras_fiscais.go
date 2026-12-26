package itens

import (
	"context"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// RegrasFiscaisEfetivasSQL é a expressão SQL das regras fiscais que valem para o item de apelido `a` na consulta: as do próprio
// produto; sem elas, as do grupo dele; sem elas, as «Regras por NCM» do NCM do produto (só com a chave fiscal_regras_ncm da
// empresa ligada). A nota e a antecipação de ICMS usam a mesma expressão.
func RegrasFiscaisEfetivasSQL(a string) string {
	proprias, doGrupo := a+".regras_fiscais", regrasDoGrupoSQL(a)
	doNCM := "(SELECT rn.regras FROM fiscal_regras_ncm rn WHERE rn.ncm = " + a + ".ncm AND coalesce((SELECT tc.fiscal_regras_ncm FROM tenant_config tc), false))"
	return "CASE WHEN " + proprias + " = '[]'::jsonb THEN coalesce(" + doGrupo + ", " + doNCM + ", '[]'::jsonb) ELSE " + proprias + " END"
}

func regrasDoGrupoSQL(a string) string {
	return "(SELECT nullif(gp.regras_fiscais, '[]'::jsonb) FROM grupos_produtos gp WHERE gp.id = " + a + ".grupo_id)"
}

// RegrasFiscaisOrigemSQL é a expressão SQL que diz de onde vêm as regras de RegrasFiscaisEfetivasSQL: vazio (do próprio produto),
// « (do grupo)» ou « (da regra por NCM)», para mostrar junto do valor. Só faz sentido quando há regra efetiva.
func RegrasFiscaisOrigemSQL(a string) string {
	return "CASE WHEN " + a + ".regras_fiscais <> '[]'::jsonb THEN '' WHEN " + regrasDoGrupoSQL(a) + " IS NOT NULL THEN ' (do grupo)' ELSE ' (da regra por NCM)' END"
}

// RegraDaNatureza escolhe a regra fiscal que vale para a natureza de operação: a segmentada para ela ganha da geral (sem natureza);
// entre iguais, a primeira. A comparação ignora maiúsculas e espaços nas pontas, como o editor. Natureza vazia: só as gerais.
// nil = nenhuma regra vale.
func RegraDaNatureza(regras []RegraFiscal, natureza string) *RegraFiscal {
	natureza = strings.TrimSpace(natureza)
	var escolhida *RegraFiscal
	for k := range regras {
		n := strings.TrimSpace(regras[k].Natureza)
		if n != "" && !strings.EqualFold(n, natureza) {
			continue
		}
		if escolhida == nil || (n != "" && strings.TrimSpace(escolhida.Natureza) == "") {
			escolhida = &regras[k]
		}
	}
	return escolhida
}

// RegraDeVenda escolhe a regra para estimar a saída quando não há natureza de operação (antecipação do ICMS na compra): a geral;
// sem geral, a primeira segmentada para uma das naturezas de venda. Regra só de transferência, devolução etc. não vale.
func RegraDeVenda(regras []RegraFiscal, naturezasDeVenda []string) *RegraFiscal {
	if r := RegraDaNatureza(regras, ""); r != nil {
		return r
	}
	for k := range regras {
		for _, n := range naturezasDeVenda {
			if RegraDaNatureza(regras[k:k+1], n) != nil {
				return &regras[k]
			}
		}
	}
	return nil
}

// CFOPDaRegra devolve o CFOP que o item leva: o da regra escolhida quando ela o informa e ou nomeia a natureza da operação ou o CFOP
// que seria trocado é de venda; senão o da natureza. Sem isso, uma regra geral com 5405 sairia na transferência, na devolução, na
// bonificação, na remessa e na compra. Chame uma vez para o CFOP interno e outra para o interestadual.
func CFOPDaRegra(regra RegraFiscal, daRegra, daNatureza string) string {
	if daRegra != "" && (strings.TrimSpace(regra.Natureza) != "" || CFOPDeVenda(daNatureza)) {
		return daRegra
	}
	return daNatureza
}

// CFOPDeVenda diz se o CFOP de saída (5, 6 ou 7) é de venda de mercadoria na tabela de CFOP do Convênio s/nº de 15/12/1970
// (Ajuste SINIEF 07/01, texto do CONFAZ): x.101 a x.125 e x.129; x.401 a x.405 (substituição tributária); x.651 a x.656 e x.667
// (combustíveis e lubrificantes). Transferência (x.15x, x.408/409, x.658/659), devolução (x.2xx, x.41x, x.660 a x.662), remessa
// (x.414/415, x.657, x.9xx) e venda de ativo (x.551) não entram.
func CFOPDeVenda(cfop string) bool {
	cfop = strings.TrimSpace(cfop)
	if len(cfop) != 4 || !strings.ContainsRune("567", rune(cfop[0])) {
		return false
	}
	g := cfop[1:]
	return (g >= "101" && g <= "125") || g == "129" || (g >= "401" && g <= "405") || (g >= "651" && g <= "656") || g == "667"
}

// AvisosDeGrupoDesconhecido avisa, sem bloquear, as regras novas que apontam para um grupo de tributação que não existe (a API, o
// MCP e a importação aceitam o nome livre). As que já estavam salvas não são avisadas.
func AvisosDeGrupoDesconhecido(ctx context.Context, tx pgx.Tx, novas, antigas []RegraFiscal) ([]string, error) {
	chave := func(r RegraFiscal) string { return strings.ToLower(strings.TrimSpace(r.GrupoTributacao)) }
	var nomes []string
	for _, r := range novas {
		if chave(r) != "" && !slices.ContainsFunc(antigas, func(a RegraFiscal) bool { return chave(a) == chave(r) }) {
			nomes = append(nomes, strings.TrimSpace(r.GrupoTributacao))
		}
	}
	if len(nomes) == 0 {
		return nil, nil
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT x FROM unnest($1::text[]) x
		WHERE NOT EXISTS(SELECT 1 FROM fiscal_grupos g WHERE lower(btrim(g.nome)) = lower(x)) ORDER BY x`, nomes)
	if err != nil {
		return nil, err
	}
	desconhecidos, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	var avisos []string
	for _, n := range desconhecidos {
		avisos = append(avisos, "O grupo de tributação «"+n+"» não está cadastrado: a regra não define os impostos até ele existir.")
	}
	return avisos, nil
}
