package agenda

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
)

// AG-09b: o prazo de recebimento das cotações (cotacoes.prazo) aparece na camada de Compras, um item por dia, enquanto a cotação não
// virou compra. Só para quem vê cotações; abre a cotação (ou a lista, se o dia tiver várias). Só leitura: o prazo muda na cotação.
// A camada é uma por chave (Registrar substitui), por isso quem chama é o provedor de Compras.
func prazosDeCotacao(ctx context.Context, tx pgx.Tx, f Filtro) ([]AgendaItem, error) {
	if !perms.Has(ctx, "estoque.cotacoes.ver") {
		return nil, nil
	}
	c := &consulta{}
	c.Raw("c.deleted_at IS NULL")
	// «compra gerada»: a mesma condição de estoque.SituacaoCotacaoSQL, que não dá para importar daqui (o estoque já depende da Agenda: ciclo)
	c.Raw("NOT EXISTS (SELECT 1 FROM cotacao_fornecedores g WHERE g.cotacao_id = c.id AND g.compra_id IS NOT NULL)")
	c.intervalo("c.prazo", f)
	c.lojas("c.loja_id", f)
	pred, err := acesso.Escopo(ctx, tx, acesso.DomCotacoes, acesso.OpVer)
	if err != nil {
		return nil, err
	}
	if cond := pred.SQL("c", c.Param); cond != "" {
		c.Raw(cond)
	}
	rows, err := tx.Query(ctx, `SELECT c.prazo, c.id, c.numero, coalesce((SELECT string_agg(coalesce(p.razao_social, p.nome, ''), ', ' ORDER BY p.nome)
			FROM cotacao_fornecedores cf JOIN pessoas p ON p.id = cf.fornecedor_id WHERE cf.cotacao_id = c.id), '')
		FROM cotacoes c WHERE `+c.where()+` ORDER BY c.prazo, c.numero LIMIT `+strconv.Itoa(maxPorProvedor), c.Args...)
	if err != nil {
		return nil, err
	}
	type cotacao struct {
		Prazo        time.Time
		ID           uuid.UUID
		Numero       int64
		Fornecedores string
	}
	todas, err := pgx.CollectRows(rows, pgx.RowToStructByPos[cotacao])
	if err != nil {
		return nil, err
	}
	hoje := br.Hoje()
	var out []AgendaItem
	for i := 0; i < len(todas); {
		dia := todas[i].Prazo.Format(time.DateOnly)
		n := 1
		for i+n < len(todas) && todas[i+n].Prazo.Format(time.DateOnly) == dia {
			n++
		}
		x := todas[i]
		i += n
		ini, d := diaTodo(br.DataISOOu(dia, time.Time{}))
		it := AgendaItem{Tipo: "cotacao_prazo", Inicio: ini, DiaTodo: true, Dia: d, Quantidade: n, Atrasado: d < hoje, Link: "/estoque/cotacoes"}
		if n == 1 {
			it.ID = "cotacao:" + x.ID.String() + ":prazo"
			it.Titulo = fmt.Sprintf("Prazo da cotação nº %d", x.Numero)
			it.Subtitulo = x.Fornecedores
			it.Link += "/" + x.ID.String()
		} else {
			it.ID = "cotacoes:" + d + ":prazo"
			it.Titulo = fmt.Sprintf("%d prazos de cotação", n)
			it.Subtitulo = fmt.Sprintf("Cotações nº %d e mais %d", x.Numero, n-1)
		}
		out = append(out, it)
	}
	return out, nil
}
