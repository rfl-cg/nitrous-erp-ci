package marketing

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/itens"
)

type PrecoProdutoCampanhaMarketing struct {
	De  string `json:"de" jsonschema:"preço antigo em reais, texto decimal (vírgula também é aceita; no máximo 2 casas)"`
	Por string `json:"por" jsonschema:"preço novo em reais, texto decimal (vírgula também é aceita; no máximo 2 casas)"`
}

// precoProdutoCampanhaSQL são as colunas «de» e «por» do produto na loja da campanha; na loja com preço próprio, as duas seguem o
// preço dela (gestaoclick-63).
func precoProdutoCampanhaSQL(ctx context.Context, tx pgx.Tx, loja *uuid.UUID, args []any) (string, []any, error) {
	var propria *uuid.UUID
	if loja != nil {
		var err error
		if propria, err = itens.TabelaPropriaTx(ctx, tx, *loja); err != nil {
			return "", nil, err
		}
	}
	por := `coalesce((SELECT p.valor FROM item_precos p JOIN tabelas_preco t ON t.id=p.tabela_id
		WHERE p.item_id=i.id AND t.ativo ORDER BY t.padrao DESC,t.id LIMIT 1),i.valor_venda,0)`
	de, comDe := itens.PrecoNaLojaSQL(propria, "i.id", "coalesce(i.valor_venda,0)", args)
	por, _ = itens.PrecoNaLojaSQL(propria, "i.id", por, args)
	return `app_casas(` + de + `,2)::text,app_casas(` + por + `,2)::text`, comDe, nil
}

// Os preços enviados pelo cliente nunca entram no snapshot.
func snapshotPrecos(ctx context.Context, tx pgx.Tx, loja *uuid.UUID, blocos, anteriores []BlocoCampanhaMarketing) error {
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
			colunas, args, err := precoProdutoCampanhaSQL(ctx, tx, loja, []any{id})
			if err != nil {
				return err
			}
			err = tx.QueryRow(ctx, `SELECT `+colunas+` FROM itens i WHERE i.id=$1`, args...).Scan(&preco.De, &preco.Por)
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
	colunas, args, err := precoProdutoCampanhaSQL(ctx, tx, loja, []any{id, b.OcultarSemEstoque, loja})
	if err != nil {
		return
	}
	err = tx.QueryRow(ctx, `SELECT i.nome,`+colunas+`
		FROM itens i WHERE i.id=$1 AND i.ativo AND i.deleted_at IS NULL AND i.tipo='produto' AND
		(NOT $2 OR EXISTS(SELECT FROM item_lojas il WHERE il.item_id=i.id AND il.loja_id=$3 AND il.atual>0))`,
		args...).Scan(&out.Nome, &preco.De, &preco.Por)
	if p, ok := b.PrecosCongelados[id.String()]; b.CongelarPreco && ok {
		preco = p
	}
	out.Por = preco.Por
	if b.ExibirDePor && preco.De != preco.Por && preco.De != "0" && preco.De != "0.00" {
		out.De = preco.De
	}
	return
}
