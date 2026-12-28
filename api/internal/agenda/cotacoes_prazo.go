package agenda

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/sqlcotacao"
)

// AG-09b: o prazo de recebimento das cotações (cotacoes.prazo) aparece na camada de Compras, um item por dia, enquanto a cotação não
// virou compra. Só para quem vê cotações; abre a cotação (ou a lista daquele dia e loja, se forem várias). Só leitura: o prazo muda
// na cotação.
// A camada é uma por chave (Registrar substitui), por isso quem chama é o provedor de Compras.
func prazosDeCotacao(ctx context.Context, tx pgx.Tx, f Filtro) ([]AgendaItem, error) {
	if !perms.Has(ctx, "estoque.cotacoes.ver") {
		return nil, nil
	}
	c := &consulta{}
	c.Raw("c.deleted_at IS NULL")
	c.Raw("NOT " + sqlcotacao.CompraGerada)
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
			FROM cotacao_fornecedores cf JOIN pessoas p ON p.id = cf.fornecedor_id WHERE cf.cotacao_id = c.id), ''), c.loja_id, l.nome
		FROM cotacoes c JOIN lojas l ON l.id = c.loja_id WHERE `+c.where()+` ORDER BY c.prazo, l.nome, c.loja_id, c.numero LIMIT `+strconv.Itoa(maxPorProvedor), c.Args...)
	if err != nil {
		return nil, err
	}
	type cotacao struct {
		Prazo        time.Time
		ID           uuid.UUID
		Numero       int64
		Fornecedores string
		LojaID       uuid.UUID
		Loja         string
	}
	todas, err := pgx.CollectRows(rows, pgx.RowToStructByPos[cotacao])
	if err != nil {
		return nil, err
	}
	hoje := br.Hoje()
	var out []AgendaItem
	lojasNoDia := map[string]map[uuid.UUID]bool{}
	for _, x := range todas {
		dia := x.Prazo.Format(time.DateOnly)
		if lojasNoDia[dia] == nil {
			lojasNoDia[dia] = map[uuid.UUID]bool{}
		}
		lojasNoDia[dia][x.LojaID] = true
	}
	// um item por dia e loja: a lista de cotações mostra uma loja por vez
	for i := 0; i < len(todas); {
		dia := todas[i].Prazo.Format(time.DateOnly)
		n := 1
		for i+n < len(todas) && todas[i+n].Prazo.Format(time.DateOnly) == dia && todas[i+n].LojaID == todas[i].LojaID {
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
			it.ID = "cotacoes:" + d + ":" + x.LojaID.String() + ":prazo"
			it.Titulo = fmt.Sprintf("%d prazos de cotação", n)
			it.Subtitulo = fmt.Sprintf("Cotações nº %d e mais %d", x.Numero, n-1)
			if len(lojasNoDia[dia]) > 1 {
				it.Subtitulo += " · " + x.Loja
			}
			it.Link += "?" + url.Values{"prazo": {dia}, "loja_id": {x.LojaID.String()}, "sem_compra": {"true"}}.Encode()
		}
		out = append(out, it)
	}
	return out, nil
}
