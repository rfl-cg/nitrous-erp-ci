package relatorios

import (
	"context"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/db"
)

// aplicarEscopo acrescenta às condições do relatório o escopo de registro da pessoa no domínio da fonte (PERM-05: «relatórios herdam da fonte»,
// permissoes-v2.md §9.1). alias é o da tabela dona na consulta (p em pedidos, l em lancamentos...). Sem restrição configurada não acrescenta
// nada e não consulta o banco.
func aplicarEscopo(ctx context.Context, tx pgx.Tx, b *db.Condicoes, dom acesso.Dominio, alias string) error {
	pred, err := acesso.Escopo(ctx, tx, dom, acesso.OpVer)
	if err != nil {
		return err
	}
	pred.Aplicar(b, alias)
	return nil
}
