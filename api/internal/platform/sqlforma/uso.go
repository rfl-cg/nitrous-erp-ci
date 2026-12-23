// Package sqlforma diz onde uma forma de pagamento está em uso. É a mesma lista para as duas perguntas: «posso excluir esta
// forma?» (Vendas) e «a empresa já usou alguma forma?» (ONB-02, antes de sugerir o que desmarcar). Tabela nova que guarde a
// forma entra aqui.
package sqlforma

import "strings"

// guardam são as tabelas que a exclusão recusa (além de pedido_parcelas, que tem aviso próprio). boleto_configuracoes
// apagaria junto com a forma, por isso está na lista.
var guardam = []struct{ tabela, coluna string }{
	{"lancamentos", "forma_pagamento_id"},
	{"lancamento_baixas", "forma_id"},
	{"contas_fixas", "forma_pagamento_id"},
	{"boletos", "forma_pagamento_id"},
	{"boleto_configuracoes", "forma_pagamento_id"},
	{"boleto_remessas", "forma_pagamento_id"},
	{"boleto_retornos", "forma_pagamento_id"},
	{"conciliacao_regras", "forma_pagamento_id"},
}

// Guardada é a condição «a forma id está guardada em lançamento, baixa, conta fixa, boleto ou regra de conciliação».
// id é uma expressão SQL (parâmetro ou coluna).
func Guardada(id string) string {
	partes := make([]string, len(guardam))
	for i, g := range guardam {
		partes[i] = "EXISTS(SELECT 1 FROM " + g.tabela + " WHERE " + g.coluna + " = " + id + ")"
	}
	return strings.Join(partes, " OR ")
}

// Usada é a condição «a empresa já usou a forma id», para quem vai mexer nela sem a pessoa pedir: tudo o que Guardada vê,
// mais vendas, regras de venda por funcionário e notas. Não conta o que foi apagado nem os dados de exemplo (DEMO-01):
// quem só experimentou não usou. id é uma expressão SQL.
func Usada(id string) string {
	const lancamentoDeVerdade = `l.deleted_at IS NULL AND NOT EXISTS (SELECT 1 FROM dados_exemplo d WHERE d.lancamento_id = l.id OR (l.origem = 'venda' AND d.pedido_id = l.origem_id))`
	partes := []string{
		`EXISTS(SELECT 1 FROM pedido_parcelas pp JOIN pedidos p ON p.id = pp.pedido_id WHERE pp.forma_id = ` + id + ` AND p.deleted_at IS NULL AND NOT EXISTS (SELECT 1 FROM dados_exemplo d WHERE d.pedido_id = p.id))`,
		`EXISTS(SELECT 1 FROM funcionario_regras_venda WHERE forma_id = ` + id + `)`,
		`EXISTS(SELECT 1 FROM notas_fiscais n WHERE n.deleted_at IS NULL AND n.pagamentos @> jsonb_build_array(jsonb_build_object('forma_id', ` + id + `::text)))`,
	}
	for _, g := range guardam {
		switch g.tabela {
		case "lancamentos":
			partes = append(partes, `EXISTS(SELECT 1 FROM lancamentos l WHERE l.forma_pagamento_id = `+id+` AND `+lancamentoDeVerdade+`)`)
		case "lancamento_baixas":
			partes = append(partes, `EXISTS(SELECT 1 FROM lancamento_baixas b JOIN lancamentos l ON l.id = b.lancamento_id WHERE b.forma_id = `+id+` AND `+lancamentoDeVerdade+`)`)
		case "contas_fixas":
			partes = append(partes, `EXISTS(SELECT 1 FROM contas_fixas WHERE forma_pagamento_id = `+id+` AND deleted_at IS NULL)`)
		default:
			partes = append(partes, "EXISTS(SELECT 1 FROM "+g.tabela+" WHERE "+g.coluna+" = "+id+")")
		}
	}
	return "(" + strings.Join(partes, " OR ") + ")"
}
