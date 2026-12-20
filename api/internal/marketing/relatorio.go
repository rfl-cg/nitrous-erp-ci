package marketing

import (
	"context"
	"net/url"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/vendas"
)

// A consulta lateral recebe o pedido no alias p e busca o clique anterior à conversão.
const ultimoCliqueCampanhaSQL = `(
				SELECT m.campanha_id FROM mk_eventos e JOIN mk_envios m ON m.id=e.envio_id
				WHERE m.cliente_id=p.cliente_id AND e.tipo='click' AND e.url<>'' AND
				e.ocorrido_em < coalesce(p.convertido_em,p.created_at) AND e.ocorrido_em >= coalesce(p.convertido_em,p.created_at)-interval '7 days'
				ORDER BY e.ocorrido_em DESC,e.id DESC LIMIT 1
			) origem`

type FiltrosRelatorioMarketing struct {
	httpapi.ListParams
	Situacao string `query:"situacao" enum:"fila,enviado,entregue,devolvido,recusado,erro,aberto,clicado,descadastrado,spam"`
}

type DestinatarioRelatorioMarketing struct {
	ID              uuid.UUID  `json:"id"`
	Email           string     `json:"email" sensivel:"contato"`
	Situacao        string     `json:"situacao"`
	EnviadoEm       *time.Time `json:"enviado_em,omitempty"`
	AbertoEm        *time.Time `json:"aberto_em,omitempty"`
	ClicadoEm       *time.Time `json:"clicado_em,omitempty"`
	DescadastradoEm *time.Time `json:"descadastrado_em,omitempty"`
	SpamEm          *time.Time `json:"spam_em,omitempty"`
}

type DiaAberturaMarketing struct {
	Dia   string `json:"dia"`
	Total int    `json:"total"`
}

type LinkRelatorioMarketing struct {
	URL   string `json:"url"`
	Total int    `json:"total"`
}

type RelatorioCampanhaMarketing struct {
	Total          int                                          `json:"total"`
	Enviados       int                                          `json:"enviados"`
	Entregues      int                                          `json:"entregues"`
	Abertos        int                                          `json:"abertos"`
	Clicados       int                                          `json:"clicados"`
	Devolvidos     int                                          `json:"devolvidos"`
	Descadastrados int                                          `json:"descadastrados"`
	Spam           int                                          `json:"spam"`
	Vendas         int                                          `json:"vendas"`
	ValorVendas    string                                       `json:"valor_vendas"`
	Funil          ContagemPublicoMarketing                     `json:"funil"`
	Aberturas      []DiaAberturaMarketing                       `json:"aberturas"`
	Links          []LinkRelatorioMarketing                     `json:"links"`
	Destinatarios  httpapi.Page[DestinatarioRelatorioMarketing] `json:"destinatarios"`
}

func (s *Service) RelatorioCampanha(ctx context.Context, id uuid.UUID, f FiltrosRelatorioMarketing) (out RelatorioCampanhaMarketing, err error) {
	if _, err = s.Campanha(ctx, id); err != nil {
		return
	}
	jan := paginaJanela(f.ListParams)
	out.Destinatarios.Page, out.Destinatarios.PerPage = jan.Page, jan.Per
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT funil FROM mk_campanhas WHERE id=$1`, id).Scan(&out.Funil); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*),count(enviado_em),count(*) FILTER(WHERE situacao='entregue'),
			count(aberto_em),count(clicado_em),count(*) FILTER(WHERE situacao='devolvido'),count(descadastrado_em),count(spam_em)
			FROM mk_envios WHERE campanha_id=$1`, id).Scan(&out.Total, &out.Enviados, &out.Entregues, &out.Abertos, &out.Clicados, &out.Devolvidos, &out.Descadastrados, &out.Spam); err != nil {
			return err
		}
		var err error
		out.Aberturas, err = coletar[DiaAberturaMarketing](ctx, tx, `SELECT (aberto_em AT TIME ZONE 'America/Sao_Paulo')::date::text,count(*)
			FROM mk_envios WHERE campanha_id=$1 AND aberto_em IS NOT NULL GROUP BY 1 ORDER BY 1`, id)
		if err != nil {
			return err
		}
		out.Links, err = coletar[LinkRelatorioMarketing](ctx, tx, `SELECT url,count(DISTINCT envio_id) total FROM mk_eventos e JOIN mk_envios m ON m.id=e.envio_id
			WHERE m.campanha_id=$1 AND e.tipo='click' AND e.url<>'' GROUP BY e.url ORDER BY total DESC,url LIMIT 100`, id)
		if err != nil {
			return err
		}
		for i, link := range out.Links {
			if _, err := url.ParseRequestURI(link.URL); err != nil {
				out.Links[i].URL = ""
			}
		}
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		// Cada venda entra uma vez e pertence ao clique de campanha mais recente dos últimos sete dias.
		err = tx.QueryRow(ctx, `SELECT count(*),coalesce(sum(p.total),0)::text FROM pedidos p
			JOIN mk_campanhas c ON c.id=$1 AND c.tenant_id=p.tenant_id
			JOIN situacoes_pedido s ON s.id=p.situacao_venda_id AND s.lanca_financeiro
			JOIN LATERAL `+ultimoCliqueCampanhaSQL+` ON origem.campanha_id=$1
            LEFT JOIN roi_campanhas rc ON rc.id=p.campanha_roi_id
			WHERE p.deleted_at IS NULL
            AND (p.campanha_roi_id IS NULL OR rc.email_campanha_id=$1)
			AND coalesce(p.convertido_em,p.created_at) BETWEEN c.iniciada_em AND coalesce(c.concluida_em,now())+interval '7 days'
			AND `+vendas.CondicaoEtapaVendaSQL+` AND (NOT $2 OR p.loja_id=ANY($3))`, id, restrito, lojas).Scan(&out.Vendas, &out.ValorVendas)
		if err != nil {
			return err
		}
		const filtro = ` FROM mk_envios WHERE campanha_id=$1 AND ($2='' OR situacao=$2 OR
			($2='aberto' AND aberto_em IS NOT NULL) OR ($2='clicado' AND clicado_em IS NOT NULL) OR
			($2='descadastrado' AND descadastrado_em IS NOT NULL) OR ($2='spam' AND spam_em IS NOT NULL))
			AND ($3='' OR strpos(email,lower($3))>0)`
		if err := tx.QueryRow(ctx, "SELECT count(*)"+filtro, id, f.Situacao, f.Q).Scan(&out.Destinatarios.Total); err != nil {
			return err
		}
		limite, argsJ := jan.SQLParam(4)
		out.Destinatarios.Items, err = coletar[DestinatarioRelatorioMarketing](ctx, tx, `SELECT id,email,situacao,enviado_em,aberto_em,clicado_em,descadastrado_em,spam_em`+filtro+
			" ORDER BY email,id"+limite, append([]any{id, f.Situacao, f.Q}, argsJ...)...)
		return err
	})
	return
}

func coletar[T any](ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]T, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[T])
}
