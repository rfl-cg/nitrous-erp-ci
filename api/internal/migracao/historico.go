package migracao

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/perms"
)

// ListarHistoricoGC lista o histórico importado, com a nota ligada pela chave quando o XML já foi importado no Fiscal.
func (s *Service) ListarHistoricoGC(ctx context.Context, f FiltroHistoricoGC) (httpapi.Page[HistoricoGC], error) {
	out := httpapi.Page[HistoricoGC]{Items: []HistoricoGC{}, Page: max(f.Page, 1), PerPage: f.PerPage}
	if err := perms.Require(ctx, "migracao.executar"); err != nil {
		return out, err
	}
	jan := db.NovaJanela(out.Page, out.PerPage, 50, 200)
	out.Page, out.PerPage = jan.Page, jan.Per
	c := db.NovasCondicoes("true")
	if f.Tipo != "" {
		c.Add("h.tipo = ?", f.Tipo)
	}
	campos := apperr.Fields{}
	if id, ok := db.IDFiltro(campos, "pessoa_id", f.PessoaID); ok {
		c.Add("h.pessoa_id = ?", id)
	}
	if err := campos.Err(); err != nil {
		return out, err
	}
	for _, d := range []struct {
		v, cond, campo string
	}{{f.De, "h.data >= ?::date", "de"}, {f.Ate, "h.data <= ?::date", "ate"}} {
		if d.v == "" {
			continue
		}
		if _, ok := br.DataISO(d.v); !ok {
			return out, apperr.Invalid(map[string]string{d.campo: br.MsgDataCurta})
		}
		c.Add(d.cond, d.v)
	}
	if q := strings.TrimSpace(f.Q); q != "" {
		c.Add("(h.numero ILIKE ? OR h.pessoa_nome ILIKE ? OR h.chave LIKE ?)", db.Contem(q)) // os três ? viram o mesmo parâmetro
	}
	ordem := "h.data DESC NULLS LAST, h.created_at DESC"
	switch f.Sort {
	case "valor_total":
		ordem = "h.valor_total " + db.DirecaoDe(f.Order) + ", h.id"
	case "numero":
		ordem = "h.numero " + db.DirecaoDe(f.Order) + ", h.id"
	case "data":
		ordem = "h.data " + db.DirecaoDe(f.Order) + " NULLS LAST, h.id"
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		if restrito { // o histórico sem loja é da empresa toda
			c.Add("(h.loja_id IS NULL OR h.loja_id = ANY(?))", lojas)
		}
		w := strings.Join(c.Onde, " AND ")
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM migracao_gc_historico h WHERE `+w, c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := jan.SQLParam(c.Proximo())
		a := append(c.Args, argsJ...)
		// x:ok sql: ordem escolhida entre literais (direção só ASC/DESC); w com $n; limite/janela por inteiros (db.Janela/SQLJanela), nunca texto
		rows, err := tx.Query(ctx, fmt.Sprintf(`SELECT h.id, h.tipo, h.externo_id, h.loja_id, coalesce(l.nome, ''), h.pessoa_id, h.pessoa_nome, h.numero, to_char(h.data, 'YYYY-MM-DD'),
			h.valor_total::text, h.situacao, h.chave, h.descricao,
			CASE WHEN h.chave <> '' THEN (SELECT n.id FROM notas_fiscais n WHERE n.chave = h.chave LIMIT 1) END,
			CASE WHEN h.chave <> '' THEN (SELECT c.id FROM notas_compras c WHERE c.chave = h.chave LIMIT 1) END
			FROM migracao_gc_historico h LEFT JOIN lojas l ON l.id = h.loja_id WHERE %s ORDER BY %s`, w, ordem)+limite, a...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (HistoricoGC, error) {
			var h HistoricoGC
			err := r.Scan(&h.ID, &h.Tipo, &h.ExternoID, &h.LojaID, &h.LojaNome, &h.PessoaID, &h.PessoaNome, &h.Numero, &h.Data, &h.ValorTotal, &h.Situacao, &h.Chave, &h.Descricao, &h.NotaID, &h.NotaCompraID)
			return h, err
		})
		return err
	})
	if out.Items == nil {
		out.Items = []HistoricoGC{}
	}
	return out, err
}
