package marketing

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type PrecoProdutoCampanhaMarketing struct {
	De  string `json:"de" jsonschema:"preço antigo em reais, texto decimal (vírgula também vale; no máximo 2 casas)"`
	Por string `json:"por" jsonschema:"preço novo em reais, texto decimal (vírgula também vale; no máximo 2 casas)"`
}

const precoProdutoCampanha = `app_casas(coalesce(i.valor_venda,0),2)::text,app_casas(coalesce(
	(SELECT p.valor FROM item_precos p JOIN tabelas_preco t ON t.id=p.tabela_id
	WHERE p.item_id=i.id AND t.ativo ORDER BY t.padrao DESC,t.id LIMIT 1),i.valor_venda,0),2)::text`

// Os preços enviados pelo cliente nunca entram no snapshot.
func snapshotPrecos(ctx context.Context, tx pgx.Tx, blocos, anteriores []BlocoCampanhaMarketing) error {
	for i := range blocos {
		b := &blocos[i]
		b.PrecosCongelados = nil
		if b.Tipo != "produtos" || !b.CongelarPreco {
			continue
		}
		if i < len(anteriores) && anteriores[i].CongelarPreco && slices.Equal(b.Produtos, anteriores[i].Produtos) && len(anteriores[i].PrecosCongelados) > 0 {
			b.PrecosCongelados = anteriores[i].PrecosCongelados
			continue
		}
		b.PrecosCongelados = make(map[string]PrecoProdutoCampanhaMarketing, len(b.Produtos))
		for _, id := range b.Produtos {
			var preco PrecoProdutoCampanhaMarketing
			err := tx.QueryRow(ctx, `SELECT `+precoProdutoCampanha+` FROM itens i WHERE i.id=$1`, id).Scan(&preco.De, &preco.Por)
			if err != nil {
				return err
			}
			b.PrecosCongelados[id.String()] = preco
		}
	}
	return nil
}

type produtoCampanhaRender struct {
	Nome, Link, De, Por string
}

func produtoDaCampanha(ctx context.Context, tx pgx.Tx, id uuid.UUID, b BlocoCampanhaMarketing, loja *uuid.UUID) (out produtoCampanhaRender, err error) {
	var preco PrecoProdutoCampanhaMarketing
	err = tx.QueryRow(ctx, `SELECT i.nome,`+precoProdutoCampanha+`
		FROM itens i WHERE i.id=$1 AND i.ativo AND i.deleted_at IS NULL AND i.tipo='produto' AND
		(NOT $2 OR EXISTS(SELECT FROM item_lojas il WHERE il.item_id=i.id AND il.loja_id=$3 AND il.atual>0))`,
		id, b.OcultarSemEstoque, loja).Scan(&out.Nome, &preco.De, &preco.Por)
	if p, ok := b.PrecosCongelados[id.String()]; b.CongelarPreco && ok {
		preco = p
	}
	out.Por = preco.Por
	if b.ExibirDePor && preco.De != preco.Por && preco.De != "0" && preco.De != "0.00" {
		out.De = preco.De
	}
	return
}
