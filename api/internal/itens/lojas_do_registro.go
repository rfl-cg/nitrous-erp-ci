package itens

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// Registro com lista de lojas (promoção, tabela de preço): alterar exige acesso a todas as lojas dele; sem lojas, é da empresa toda.

type listaDeLojas struct{ travar, ler string }

var (
	lojasDaPromocao    = listaDeLojas{`SELECT 1 FROM promocoes WHERE id = $1 FOR UPDATE`, `SELECT loja_id FROM promocao_lojas WHERE promocao_id = $1`}
	lojasDaTabelaPreco = listaDeLojas{`SELECT 1 FROM tabelas_preco WHERE id = $1 FOR UPDATE`, `SELECT loja_id FROM tabela_preco_lojas WHERE tabela_id = $1`}
)

// exigirLojasDe recusa (403) a escrita no registro sem acesso a todas as lojas dele: as já gravadas e, ao salvar, as
// novas. Trava a linha, para as lojas gravadas não mudarem até o fim da transação. id nulo = registro novo.
func exigirLojasDe(ctx context.Context, tx pgx.Tx, reg listaDeLojas, id uuid.UUID, novas []uuid.UUID) error {
	lojas := slices.Clone(novas)
	if id != uuid.Nil {
		if _, err := tx.Exec(ctx, reg.travar, id); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, reg.ler, id)
		if err != nil {
			return err
		}
		gravadas, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		lojas = append(lojas, gravadas...)
	}
	return perms.RequireLojas(ctx, tx, lojas)
}

type precoGravado struct{ valor, lucro decimal.Decimal }

// precosDeOutrasLojas devolve os preços do item em tabelas que quem salva não pode alterar (falta alguma loja): o salvar
// do item os deixa como estão. permitidas/todas vêm de perms.Lojas.
func precosDeOutrasLojas(ctx context.Context, tx pgx.Tx, item uuid.UUID, permitidas []uuid.UUID, todas bool) (map[uuid.UUID]precoGravado, error) {
	out := map[uuid.UUID]precoGravado{}
	if todas {
		return out, nil
	}
	rows, err := tx.Query(ctx, `SELECT p.tabela_id, p.valor, p.lucro_pct, coalesce(array_agg(tl.loja_id) FILTER (WHERE tl.loja_id IS NOT NULL), '{}')
		FROM item_precos p LEFT JOIN tabela_preco_lojas tl ON tl.tabela_id = p.tabela_id WHERE p.item_id = $1 GROUP BY p.tabela_id, p.valor, p.lucro_pct`, item)
	if err != nil {
		return nil, err
	}
	var tabela uuid.UUID
	var p precoGravado
	var lojas []uuid.UUID
	_, err = pgx.ForEachRow(rows, []any{&tabela, &p.valor, &p.lucro, &lojas}, func() error {
		if !perms.TodasNaLista(permitidas, todas, lojas) {
			out[tabela] = p
		}
		return nil
	})
	return out, err
}

// mudaPreco diz se o informado é um preço diferente do gravado (o valor tem prioridade sobre a margem, como em precoDe).
func mudaPreco(in *PrecoInput, gravado precoGravado, precisao num.Precisao) bool {
	casas := num.Casas(precisao.Valores, 2)
	switch {
	case in == nil:
		return false
	case in.Valor != nil && num.Str(in.Valor) != "":
		return !precisao.Unitario(apperr.Fields{}, "", *in.Valor).Round(casas).Equal(gravado.valor.Round(casas))
	case in.LucroPct != nil && num.Str(in.LucroPct) != "":
		return !num.Dec(apperr.Fields{}, "", *in.LucroPct).Round(4).Equal(gravado.lucro.Round(4))
	}
	return false
}
