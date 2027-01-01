package estoque

import (
	"context"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/comprascegas"
	"nitrous/api/internal/platform/perms"
)

// YT-10: regras comuns da conferência cega. Em loja com a opção ligada, a compra de produtos que ainda espera mercadoria não mostra
// quantidades nem valores a quem recebe. Quem tem estoque.auxiliares.editar (gerência, a permissão que liga a opção) vê tudo.

const permGerenciaCega = comprascegas.PermGerencia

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
	return comprascegas.ForaSQL(ctx, extras...)
}
