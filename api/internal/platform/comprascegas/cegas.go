// Package comprascegas guarda a regra SQL da conferência cega (YT-10), usada pelo estoque e pela Agenda (que não pode importar o estoque).
package comprascegas

import (
	"context"

	"nitrous/api/internal/platform/perms"
)

// PermGerencia é quem vê as quantidades mesmo na loja com conferência cega (a mesma permissão que liga a opção).
const PermGerencia = "estoque.auxiliares.editar"

// ForaSQL (YT-10) devolve a condição SQL (alias `c` da tabela compras) que deixa de fora as compras que a conferência
// cega esconde. Vazia para a gerência e para quem tem alguma das permissões extras.
func ForaSQL(ctx context.Context, extras ...string) string {
	if perms.Has(ctx, PermGerencia) {
		return ""
	}
	for _, p := range extras {
		if perms.Has(ctx, p) {
			return ""
		}
	}
	return `NOT (c.tipo = 'produto' AND NOT c.estoque_lancado
		AND coalesce(jsonb_exists((SELECT config -> 'conferencia_cega_lojas' FROM estoque_config), c.loja_id::text), false)
		AND EXISTS (SELECT 1 FROM compra_itens cx WHERE cx.compra_id = c.id AND cx.tipo = 'produto' AND cx.quantidade > cx.qtd_recebida))`
}
