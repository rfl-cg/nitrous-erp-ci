package rotas

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/vendas"
)

// Painel do supervisor (CRM de campo, fase 2): o dia ao vivo. Só mostra os pontos de check-in (um por visita) e os endereços das visitas
// ainda pendentes; nunca o trajeto nem a posição contínua (LGPD, regra da LX-05). Alerta marca para conversar, nunca bloqueia.

const painelPedidosMax = 30

func horaDe(t time.Time) string { return t.In(br.Local()).Format("15:04") }

func (s *Service) PainelSupervisor(ctx context.Context, fl FiltroPainel) (PainelSupervisor, error) {
	if err := perms.Require(ctx, PermVer+"|"+PermEditar); err != nil {
		return PainelSupervisor{}, err
	}
	f := apperr.Fields{}
	dia := br.DataEm(s.agora())
	if fl.Data != "" {
		dia = fl.Data
	}
	dataValida(f, "data", dia)
	if err := f.Err(); err != nil {
		return PainelSupervisor{}, err
	}
	out := PainelSupervisor{Data: dia, Vendedores: []VendedorPainel{}, Pontos: []PontoPainel{}, Alertas: []AlertaPainel{}, Pedidos: []PedidoPainel{}}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		cfg, err := s.lerConfig(ctx, tx)
		if err != nil {
			return err
		}
		out.VisitaCurtaMin = cfg.VisitaCurtaMin
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		agora := s.agora()

		// vendedores com rota ou visita no dia
		por := map[uuid.UUID]*VendedorPainel{}
		var ordem []uuid.UUID
		get := func(id uuid.UUID, nome string) *VendedorPainel {
			if v, ok := por[id]; ok {
				return v
			}
			v := &VendedorPainel{Vendedor: IDNome{id, nome}, PedidosValor: "0.00"}
			por[id] = v
			ordem = append(ordem, id)
			return v
		}
		rows, err := tx.Query(ctx, `SELECT f.id, f.nome, count(pa.id) FILTER (WHERE pa.rolada_em IS NULL)::int
			FROM rotas_visita r JOIN funcionarios f ON f.id = r.vendedor_id LEFT JOIN rotas_visita_paradas pa ON pa.rota_id = r.id
			WHERE r.data = $1 AND r.cancelada_em IS NULL AND (NOT $2::boolean OR r.loja_id = ANY($3)) GROUP BY f.id, f.nome`, dia, restrito, lojas)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id uuid.UUID
			var nome string
			var n int
			if err := rows.Scan(&id, &nome, &n); err != nil {
				rows.Close()
				return err
			}
			get(id, nome).Planejadas = n
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}

		// visitas do dia (um ponto de check-in cada)
		vrows, err := tx.Query(ctx, `SELECT v.id, f.id, f.nome, c.nome, v.resultado, v.status, v.curta, v.checkin_em, v.lat::float8, v.lng::float8, v.distancia_m, v.raio_m, v.duracao_s, v.revisao
			FROM visitas v JOIN funcionarios f ON f.id = v.vendedor_id JOIN pessoas c ON c.id = v.pessoa_id
			WHERE v.dia = $1 AND (NOT $2::boolean OR v.loja_id = ANY($3)) ORDER BY v.checkin_em`, dia, restrito, lojas)
		if err != nil {
			return err
		}
		for vrows.Next() {
			var id, fid uuid.UUID
			var vend, cli, res, status string
			var curta bool
			var em time.Time
			var lat, lng *float64
			var distancia *int
			var raio int
			var dur *int
			var revisao *string
			if err := vrows.Scan(&id, &fid, &vend, &cli, &res, &status, &curta, &em, &lat, &lng, &distancia, &raio, &dur, &revisao); err != nil {
				vrows.Close()
				return err
			}
			v := get(fid, vend)
			hora := horaDe(em)
			ultimo := hora
			v.UltimoCheckin = &ultimo
			estado := "feita"
			switch res {
			case "em_andamento":
				v.EmAndamento++
				out.Kpis.EmAndamento++
				estado = "em_andamento"
				c, min := cli, int(agora.Sub(em).Minutes())
				v.EmVisita, v.EmVisitaMin = &c, &min
			case "sem_checkout":
				v.SemCheckout++
				out.Kpis.SemCheckout++
				out.Alertas = append(out.Alertas, AlertaPainel{Tipo: "sem_checkout", VisitaID: id, Vendedor: vend, VendedorID: fid, Cliente: cli, Texto: fmt.Sprintf("%s: check-in às %s sem check-out. Não conta como visita realizada.", cli, hora)})
			default:
				v.Feitas++
				out.Kpis.VisitasFeitas++
			}
			if status == "contestada" && revisao == nil {
				v.Contestadas++
				out.Kpis.Contestadas++
				estado = "contestada"
				txt := cli + ": visita contestada."
				if distancia != nil {
					txt = fmt.Sprintf("%s: check-in a %d m do endereço (limite %d m). Visita contestada, não bloqueada.", cli, *distancia, raio)
				}
				out.Alertas = append(out.Alertas, AlertaPainel{Tipo: "contestada", VisitaID: id, Vendedor: vend, VendedorID: fid, Cliente: cli, Texto: txt})
			}
			if curta {
				v.Curtas++
				out.Kpis.Curtas++
				min := 0
				if dur != nil {
					min = *dur / 60
				}
				out.Alertas = append(out.Alertas, AlertaPainel{Tipo: "curta", VisitaID: id, Vendedor: vend, VendedorID: fid, Cliente: cli, Texto: fmt.Sprintf("%s: %d min (esperado a partir de %d min).", cli, min, cfg.VisitaCurtaMin)})
			}
			if lat != nil && lng != nil && res != "sem_checkout" {
				out.Pontos = append(out.Pontos, PontoPainel{ID: id.String(), VendedorID: fid, Vendedor: vend, Cliente: cli, Estado: estado, Hora: &hora, Lat: *lat, Lng: *lng, Curta: curta})
			}
		}
		vrows.Close()
		if err := vrows.Err(); err != nil {
			return err
		}

		// visitas ainda pendentes (o endereço do cliente no mapa)
		prows, err := tx.Query(ctx, `SELECT pa.id, f.id, f.nome, c.nome, a.lat::float8, a.lng::float8
			FROM rotas_visita r JOIN rotas_visita_paradas pa ON pa.rota_id = r.id JOIN funcionarios f ON f.id = r.vendedor_id JOIN pessoas c ON c.id = pa.pessoa_id
			LEFT JOIN cliente_ancoras a ON a.pessoa_id = pa.pessoa_id
			WHERE r.data = $1 AND r.cancelada_em IS NULL AND pa.rolada_em IS NULL AND (NOT $2::boolean OR r.loja_id = ANY($3))
			  AND NOT EXISTS (SELECT 1 FROM visitas v WHERE v.vendedor_id = r.vendedor_id AND v.pessoa_id = pa.pessoa_id AND v.dia = r.data)`, dia, restrito, lojas)
		if err != nil {
			return err
		}
		for prows.Next() {
			var id, fid uuid.UUID
			var vend, cli string
			var lat, lng *float64
			if err := prows.Scan(&id, &fid, &vend, &cli, &lat, &lng); err != nil {
				prows.Close()
				return err
			}
			if lat != nil && lng != nil {
				out.Pontos = append(out.Pontos, PontoPainel{ID: id.String(), VendedorID: fid, Vendedor: vend, Cliente: cli, Estado: "pendente", Lat: *lat, Lng: *lng})
			}
		}
		prows.Close()
		if err := prows.Err(); err != nil {
			return err
		}

		// pedidos do dia (vendas) por vendedor e a lista
		total := decimal.Zero
		porRows, err := tx.Query(ctx, `SELECT p.vendedor_id, f.nome, count(*)::int, coalesce(sum(p.total), 0)::text
			FROM pedidos p JOIN situacoes_pedido s ON s.id = p.situacao_venda_id JOIN funcionarios f ON f.id = p.vendedor_id
			WHERE `+vendas.CondicaoVendaContaMetaSQL+` AND p.data_venda = $1 AND (NOT $2::boolean OR p.loja_id = ANY($3)) GROUP BY p.vendedor_id, f.nome`, dia, restrito, lojas)
		if err != nil {
			return err
		}
		for porRows.Next() {
			var id uuid.UUID
			var nome, valor string
			var n int
			if err := porRows.Scan(&id, &nome, &n, &valor); err != nil {
				porRows.Close()
				return err
			}
			v := get(id, nome)
			v.Pedidos, v.PedidosValor = n, valor
			total = total.Add(num.DecOuZero(valor))
			out.Kpis.Pedidos += n
		}
		porRows.Close()
		if err := porRows.Err(); err != nil {
			return err
		}
		out.Kpis.PedidosValor = num.S2(total)
		out.Kpis.Ticket = "0.00"
		if out.Kpis.Pedidos > 0 {
			out.Kpis.Ticket = num.S2(total.Div(decimal.NewFromInt(int64(out.Kpis.Pedidos))))
		}
		lrows, err := tx.Query(ctx, `SELECT p.id, coalesce(p.numero_venda, 0), c.nome, f.nome, p.created_at, (SELECT count(*) FROM pedido_itens z WHERE z.pedido_id = p.id)::int, p.total::text
			FROM pedidos p JOIN situacoes_pedido s ON s.id = p.situacao_venda_id JOIN funcionarios f ON f.id = p.vendedor_id LEFT JOIN pessoas c ON c.id = p.cliente_id
			WHERE `+vendas.CondicaoVendaContaMetaSQL+` AND p.data_venda = $1 AND (NOT $2::boolean OR p.loja_id = ANY($3))
			ORDER BY p.created_at DESC LIMIT $4`, dia, restrito, lojas, painelPedidosMax)
		if err != nil {
			return err
		}
		for lrows.Next() {
			var p PedidoPainel
			var cli *string
			var em time.Time
			if err := lrows.Scan(&p.PedidoID, &p.Numero, &cli, &p.Vendedor, &em, &p.Itens, &p.Total); err != nil {
				lrows.Close()
				return err
			}
			p.Cliente, p.Hora = num.Str(cli), horaDe(em)
			out.Pedidos = append(out.Pedidos, p)
		}
		lrows.Close()
		if err := lrows.Err(); err != nil {
			return err
		}

		for _, id := range ordem {
			out.Vendedores = append(out.Vendedores, *por[id])
			out.Kpis.VisitasPlanejadas += por[id].Planejadas
		}
		sortVendedores(out.Vendedores)
		if out.Kpis.VisitasPlanejadas < out.Kpis.VisitasFeitas {
			out.Kpis.VisitasPlanejadas = out.Kpis.VisitasFeitas
		}
		out.Kpis.VisitasPct = pct(out.Kpis.VisitasFeitas, out.Kpis.VisitasPlanejadas)

		out.Ranking, err = s.metasRanking(ctx, tx, br.InicioMes(dataDe(dia)))
		return err
	})
	if err != nil {
		return out, err
	}
	// positivação e cobertura do mês até o dia (mesmo cálculo da aba Cobertura)
	pos, err := s.Positivacao(ctx, FiltroPositivacao{De: dia[:7] + "-01", Ate: dia, SemCompraDias: 45, SemVisitaDias: 30})
	if err != nil {
		return out, err
	}
	out.Positivacao = pos
	return out, nil
}

func sortVendedores(v []VendedorPainel) {
	for i := 1; i < len(v); i++ {
		for j := i; j > 0 && strings.ToLower(v[j].Vendedor.Nome) < strings.ToLower(v[j-1].Vendedor.Nome); j-- {
			v[j], v[j-1] = v[j-1], v[j]
		}
	}
}
