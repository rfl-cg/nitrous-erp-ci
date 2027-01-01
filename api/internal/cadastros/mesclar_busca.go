package cadastros

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/br"
)

// BuscaPessoa é o texto de busca com os dados do cliente que os documentos guardam (nome ou razão social, fantasia e documento).
// Usado ao gravar o pedido e ao refazer a busca depois de uma mesclagem.
func BuscaPessoa(razaoOuNome, fantasia, doc string) string {
	return br.Normalize(fmt.Sprintf("%s %s %s", razaoOuNome, fantasia, doc))
}

// tabelasComBusca são os documentos que guardam o nome do cliente ou fornecedor no texto de busca. Ao religar, a busca é refeita
// com os dados do cadastro que ficou, com a mesma fórmula de quem grava cada um (vendas/pedidos.go, estoque/compras.go,
// vendas/devolucoes.go, vendas/vales.go).
var tabelasComBusca = []struct {
	tabela, coluna string
	papel          Papel
}{
	{"pedidos", "cliente_id", Cliente},
	{"devolucoes", "cliente_id", Cliente},
	{"vales_compra", "cliente_id", Cliente},
	{"compras", "fornecedor_id", Fornecedor},
}

// idsParaBusca guarda, antes de religar, os ids dos documentos que vão para o destino e têm busca.
func idsParaBusca(ctx context.Context, tx pgx.Tx, papel Papel, origem uuid.UUID) (map[string][]uuid.UUID, error) {
	out := map[string][]uuid.UUID{}
	for _, t := range tabelasComBusca {
		if t.papel != papel {
			continue
		}
		// x:ok sql: tabela e coluna vêm da lista fechada tabelasComBusca; o id vai em $1
		rows, err := tx.Query(ctx, fmt.Sprintf(`SELECT id FROM %s WHERE %s = $1`, t.tabela, t.coluna), origem)
		if err != nil {
			return nil, err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return nil, err
		}
		out[t.tabela] = ids
	}
	return out, nil
}

// refrescarBusca refaz a busca dos documentos religados com o nome e o documento do cadastro que ficou.
func refrescarBusca(ctx context.Context, tx pgx.Tx, destino uuid.UUID, movidos map[string][]uuid.UUID) error {
	var nome, fantasia, doc string
	if err := tx.QueryRow(ctx, `SELECT coalesce(razao_social, nome), nome, coalesce(documento, '') FROM pessoas WHERE id = $1`, destino).Scan(&nome, &fantasia, &doc); err != nil {
		return err
	}
	cliente := BuscaPessoa(nome, fantasia, doc)
	nomes := br.Normalize(nome + " " + fantasia)
	sqls := map[string]struct {
		sql string
		arg string
	}{
		"pedidos":      {`UPDATE pedidos SET busca = $1 || ' ' || coalesce(numero_orcamento::text, '') || ' ' || coalesce(numero_venda::text, '') WHERE id = ANY($2)`, cliente},
		"compras":      {`UPDATE compras SET busca = numero::text || ' ' || $1 || ' ' || coalesce(nfe_numero, '') WHERE id = ANY($2)`, nomes},
		"devolucoes":   {`UPDATE devolucoes d SET busca = $1 || ' ' || d.codigo::text || ' ' || coalesce(p.numero_venda, p.numero_orcamento)::text FROM pedidos p WHERE p.id = d.pedido_id AND d.id = ANY($2)`, nomes},
		"vales_compra": {`UPDATE vales_compra SET busca = codigo || ' ' || $1 WHERE id = ANY($2)`, br.Normalize(nome)},
	}
	for _, tabela := range slices.Sorted(maps.Keys(movidos)) {
		ids := movidos[tabela]
		if len(ids) == 0 {
			continue
		}
		q := sqls[tabela]
		if _, err := tx.Exec(ctx, q.sql, q.arg, ids); err != nil {
			return fmt.Errorf("refazer a busca de %s: %w", tabela, err)
		}
	}
	return nil
}
