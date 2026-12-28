package rotas

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

// Alertas do CRM antes da visita (fase 3): usam o mesmo mecanismo do Cliente 360 da fase 1 (Alerta360) e, por isso, também vão na rota
// baixada de manhã (abrem sem sinal). Três tipos: oportunidade com a próxima ação vencida ou para hoje, execução sem concluir e ruptura
// reportada na última execução no ponto de venda.

const (
	diasAlertaExecucao = 60
	diasAlertaRuptura  = 30
)

type crmCliente struct {
	Alertas []Alerta360
	Oport   []Oport360
	Ultima  *UltimaExecucao360
}

func listaCurta(nomes []string, max int) string {
	if len(nomes) <= max {
		return strings.Join(nomes, ", ")
	}
	return fmt.Sprintf("%s e mais %d", strings.Join(nomes[:max], ", "), len(nomes)-max)
}

// crmDosClientes junta, por cliente, as oportunidades abertas, a última execução e os alertas. O vendedor comum só vê as oportunidades dele.
func crmDosClientes(ctx context.Context, tx pgx.Tx, hoje string, clientes []uuid.UUID) (map[uuid.UUID]*crmCliente, error) {
	out := map[uuid.UUID]*crmCliente{}
	if len(clientes) == 0 {
		return out, nil
	}
	for _, c := range clientes {
		out[c] = &crmCliente{Alertas: []Alerta360{}, Oport: []Oport360{}}
	}
	var vend *uuid.UUID
	if !gestorCRM(ctx, tx) {
		own, _, err := vendedorDoPrincipal(ctx, tx)
		if err != nil {
			return nil, err
		}
		vend = &own
	}
	rows, err := tx.Query(ctx, `SELECT o.pessoa_id, o.id, o.titulo, e.nome, o.valor::text, o.previsao::text, o.proxima_acao, o.proxima_acao_em::text,
			coalesce(o.proxima_acao_em, o.previsao) IS NOT NULL AND coalesce(o.proxima_acao_em, o.previsao) < $2::date,
			coalesce(o.proxima_acao_em, o.previsao) IS NOT NULL AND coalesce(o.proxima_acao_em, o.previsao) <= $2::date,
			coalesce(o.proxima_acao_em, o.previsao) IS NOT NULL AND coalesce(o.proxima_acao_em, o.previsao) < $2::date AND o.proxima_acao_em IS NULL
		FROM crm_oportunidades o JOIN crm_oport_etapas e ON e.id = o.etapa_id
		WHERE o.pessoa_id = ANY($1) AND o.deleted_at IS NULL AND e.tipo = 'aberta' AND ($3::uuid IS NULL OR o.vendedor_id = $3)
		ORDER BY coalesce(o.proxima_acao_em, o.previsao) NULLS LAST, o.created_at`, clientes, hoje, vend)
	if err != nil {
		return nil, err
	}
	type pendente struct {
		titulo, texto string
		vencida       bool
	}
	pend := map[uuid.UUID][]pendente{}
	for rows.Next() {
		var cli uuid.UUID
		var o Oport360
		var venc, devida, soPrevisao bool
		if err := rows.Scan(&cli, &o.ID, &o.Titulo, &o.Etapa, &o.Valor, &o.Previsao, &o.ProximaAcao, &o.ProximaAcaoEm, &venc, &devida, &soPrevisao); err != nil {
			rows.Close()
			return nil, err
		}
		o.Vencida = venc
		out[cli].Oport = append(out[cli].Oport, o)
		if devida {
			t := fmt.Sprintf("«%s» (%s)", o.Titulo, brlTexto(o.Valor))
			switch {
			case soPrevisao:
				t = fmt.Sprintf("%s: a previsão de fechamento (%s) está vencida", t, dataBR(*o.Previsao))
			case venc:
				t = fmt.Sprintf("%s: a ação venceu em %s", t, dataBR(num.Str(o.ProximaAcaoEm)))
			default:
				t += ": ação para hoje"
			}
			if o.ProximaAcao != "" && !soPrevisao {
				t += " — " + o.ProximaAcao
			}
			pend[cli] = append(pend[cli], pendente{o.Titulo, t, venc})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for cli, l := range pend {
		nivel, textos := "info", []string{}
		for _, p := range l {
			if p.vencida {
				nivel = "warn"
			}
			textos = append(textos, p.texto)
		}
		prefixo := "Oportunidade em aberto com ação para hoje ou vencida. "
		if len(textos) > 1 {
			prefixo = fmt.Sprintf("%d oportunidades exigem ação. ", len(textos))
		}
		out[cli].Alertas = append(out[cli].Alertas, Alerta360{"oportunidade", nivel, prefixo + listaCurta(textos, 2) + "."})
	}

	// A última execução (com o estado dela e o id) é do próprio vendedor: o vendedor comum nunca vê rascunho nem contagem de outro vendedor.
	er, err := tx.Query(ctx, `SELECT DISTINCT ON (x.pessoa_id) x.pessoa_id, x.id, to_char(x.iniciada_em AT TIME ZONE 'America/Sao_Paulo', 'DD/MM'), c.nome, x.status, x.ausentes, x.pendentes,
			(SELECT count(*) FROM crm_exec_fotos z WHERE z.execucao_id = x.id)::int
		FROM crm_execucoes x JOIN crm_exec_campanhas c ON c.id = x.campanha_id
		WHERE x.pessoa_id = ANY($1) AND x.iniciada_em >= now() - make_interval(days => $2::int) AND ($3::uuid IS NULL OR x.vendedor_id = $3)
		ORDER BY x.pessoa_id, x.iniciada_em DESC`, clientes, diasAlertaExecucao, vend)
	if err != nil {
		return nil, err
	}
	type ultima struct {
		u       UltimaExecucao360
		dia     string
		cliente uuid.UUID
	}
	var ult []ultima
	for er.Next() {
		var u ultima
		if err := er.Scan(&u.cliente, &u.u.ID, &u.dia, &u.u.Campanha, &u.u.Status, &u.u.Ausentes, &u.u.Pendentes, &u.u.Fotos); err != nil {
			er.Close()
			return nil, err
		}
		u.u.Data = u.dia
		ult = append(ult, u)
	}
	er.Close()
	if err := er.Err(); err != nil {
		return nil, err
	}
	for _, u := range ult {
		c := out[u.cliente]
		x := u.u
		c.Ultima = &x
		switch {
		case x.Status == "rascunho":
			c.Alertas = append(c.Alertas, Alerta360{"execucao", "warn", fmt.Sprintf("A execução no ponto de venda do cliente de %s ficou em rascunho (%s). Conclua nesta visita.", u.dia, itensTexto(x.Pendentes, "item sem resposta", "itens sem resposta"))})
		case x.Pendentes > 0:
			c.Alertas = append(c.Alertas, Alerta360{"execucao", "warn", fmt.Sprintf("Na execução de %s, %s no checklist. Confira nesta visita.", u.dia, itensTexto(x.Pendentes, "item ficou sem resposta", "itens ficaram sem resposta"))})
		}
	}

	// Ruptura: a última execução concluída do cliente nos últimos 30 dias, de qualquer vendedor (o aviso vale para quem visita). O gestor
	// vê os itens; o vendedor comum só recebe o aviso com a data, sem id, campanha, contagem nem nomes (a execução é de outro vendedor).
	rr, err := tx.Query(ctx, `SELECT DISTINCT ON (x.pessoa_id) x.pessoa_id, x.id, to_char(x.iniciada_em AT TIME ZONE 'America/Sao_Paulo', 'DD/MM'), x.ausentes
		FROM crm_execucoes x WHERE x.pessoa_id = ANY($1) AND x.status = 'concluida' AND x.iniciada_em >= now() - make_interval(days => $2::int)
		ORDER BY x.pessoa_id, x.iniciada_em DESC`, clientes, diasAlertaRuptura)
	if err != nil {
		return nil, err
	}
	type ruptura struct {
		cli uuid.UUID
		id  uuid.UUID
		dia string
	}
	var rup []ruptura
	for rr.Next() {
		var r ruptura
		var aus int
		if err := rr.Scan(&r.cli, &r.id, &r.dia, &aus); err != nil {
			rr.Close()
			return nil, err
		}
		if aus > 0 {
			rup = append(rup, r)
		}
	}
	rr.Close()
	if err := rr.Err(); err != nil {
		return nil, err
	}
	ids := []uuid.UUID{}
	for _, r := range rup {
		ids = append(ids, r.id)
	}
	ausentes := map[uuid.UUID][]string{}
	if vend == nil && len(ids) > 0 {
		ar, err := tx.Query(ctx, `SELECT r.execucao_id, i.texto FROM crm_exec_respostas r JOIN crm_exec_itens i ON i.id = r.item_id WHERE r.execucao_id = ANY($1) AND r.presenca = 'ausente' ORDER BY i.ordem, i.id`, ids)
		if err != nil {
			return nil, err
		}
		for ar.Next() {
			var id uuid.UUID
			var t string
			if err := ar.Scan(&id, &t); err != nil {
				ar.Close()
				return nil, err
			}
			ausentes[id] = append(ausentes[id], t)
		}
		ar.Close()
		if err := ar.Err(); err != nil {
			return nil, err
		}
	}
	for _, r := range rup {
		texto := fmt.Sprintf("Ruptura registrada em %s. Verifique se o pedido inclui a reposição.", r.dia)
		if vend == nil {
			texto = fmt.Sprintf("Ruptura reportada em %s: %s. Verifique se o pedido inclui a reposição.", r.dia, listaCurta(ausentes[r.id], 3))
		}
		out[r.cli].Alertas = append(out[r.cli].Alertas, Alerta360{"ruptura", "danger", texto})
	}
	return out, nil
}

func itensTexto(n int, um, varios string) string {
	if n == 1 {
		return "1 " + um
	}
	return fmt.Sprintf("%d %s", n, varios)
}

func dataBR(iso string) string {
	if len(iso) < 10 {
		return iso
	}
	return iso[8:10] + "/" + iso[5:7]
}

func brlTexto(v string) string {
	d, err := decimal.NewFromString(v)
	if err != nil {
		return "R$ " + v
	}
	return br.Reais(d)
}
