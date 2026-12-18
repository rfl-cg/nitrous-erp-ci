package estoque

import (
	"context"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/perms"
)

// YT-10: regras comuns da conferência cega. Em loja com a opção ligada, a compra de produtos que ainda espera mercadoria não mostra
// quantidades nem valores a quem recebe. Quem tem estoque.auxiliares.editar (gerência, a permissão que liga a opção) vê tudo.

const permGerenciaCega = "estoque.auxiliares.editar"

// compraCegaOculta diz se a compra deve esconder quantidades e valores de quem lê. Confere a permissão antes de ler a configuração.
func compraCegaOculta(ctx context.Context, tx pgx.Tx, c Compra) (bool, error) {
	if c.Tipo != "produto" || c.EstoqueLancado || c.Recebimento == "recebida" || perms.Has(ctx, permGerenciaCega) {
		return false, nil
	}
	cfg, err := lerConfig(ctx, tx)
	if err != nil {
		return false, err
	}
	return cfg.cegaNaLoja(c.LojaID), nil
}

// ExcluirComprasCegasSQL devolve a condição SQL (alias `c` da tabela compras) que tira dos relatórios as compras que a conferência cega
// esconde. Vazia para a gerência e para quem tem alguma das permissões extras (as do Financeiro, que seguem vendo os valores).
func ExcluirComprasCegasSQL(ctx context.Context, extras ...string) string {
	if perms.Has(ctx, permGerenciaCega) {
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
