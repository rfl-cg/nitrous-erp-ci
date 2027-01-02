package rotas

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/anexo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/ciclo"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/endereco"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/vendas"
)

// CRM de campo, fase 1. As regras de negócio ficam aqui; HTTP (crm_http.go) e MCP chamam estes mesmos métodos.

var intervaloFrequencia = map[string]int{"semanal": 7, "quinzenal": 14, "mensal": 30}

const (
	historicoDias = 180 // janela do histórico de compras para sugerir a frequência e achar o ciclo do cliente
	naoLevouDias  = 90
	atrasoMaxDias = 30 // visita atrasada há mais que isso deixa de rolar (o gestor remonta o roteiro)
)

// sugerirFrequencia escolhe a frequência pelo intervalo médio entre as compras (n datas distintas num intervalo de span dias).
func sugerirFrequencia(n, span int) string {
	if n < 2 {
		return "mensal"
	}
	media := float64(span) / float64(n-1)
	switch {
	case media <= 10:
		return "semanal"
	case media <= 21:
		return "quinzenal"
	}
	return "mensal"
}

// dataDe lê uma data AAAA-MM-DD que veio do banco ou já foi conferida (texto inválido dá a data zero).
func dataDe(s string) time.Time { return br.DataISOOu(s, time.Time{}) }

func fmtData(t time.Time) string { return t.Format("2006-01-02") }

// segundaDe devolve a segunda-feira da semana de t.
func segundaDe(t time.Time) time.Time {
	d := (int(t.Weekday()) + 6) % 7
	return t.AddDate(0, 0, -d)
}

func diasEntre(a, b string) int { return int(dataDe(a).Sub(dataDe(b)).Hours() / 24) }

// alvoVendedor resolve de qual vendedor é o pedido: vazio ou o próprio (rotas.visitar) ou outro (rotas.ver para ler, rotas.editar para mudar).
func alvoVendedor(ctx context.Context, tx pgx.Tx, informado uuid.UUID, escrita bool) (uuid.UUID, string, error) {
	outroPerm := PermVer + "|" + PermEditar
	if escrita {
		outroPerm = PermEditar
	}
	if informado == uuid.Nil {
		if err := perms.Require(ctx, PermVisitar); err != nil {
			return uuid.Nil, "", err
		}
		return vendedorDoPrincipal(ctx, tx)
	}
	if perms.Has(ctx, PermVisitar) {
		if own, nome, err := vendedorDoPrincipal(ctx, tx); err == nil && own == informado {
			return own, nome, nil
		}
	}
	if err := perms.Require(ctx, outroPerm); err != nil {
		return uuid.Nil, "", err
	}
	f := apperr.Fields{}
	if err := confere(ctx, tx, f, "vendedor_id", "funcionarios", informado); err != nil {
		return uuid.Nil, "", err
	}
	if err := f.Err(); err != nil {
		return uuid.Nil, "", err
	}
	nome, err := nomeVendedor(ctx, tx, informado)
	if err != nil {
		return uuid.Nil, "", err
	}
	return informado, nome, nil
}

// completarParada calcula o que não vem direto do banco: atraso, em andamento, duração.
func completarParada(p *ParadaRotaVisita, dataRota string, checkin *time.Time, dur *int) {
	if checkin != nil {
		h := checkin.UTC().Format(time.RFC3339)
		p.CheckinEm = &h
	}
	if dur != nil {
		m := (*dur + 30) / 60
		p.DuracaoMin = &m
	}
	p.EmAndamento = p.Resultado == "em_andamento"
	if p.DataOriginal != nil && *p.DataOriginal < dataRota && p.VisitaID == nil {
		p.Atrasada = true
		p.AtrasoDias = diasEntre(dataRota, *p.DataOriginal)
	}
}

// ---------- Frequência de visita ----------

type historicoCompra struct{ n, span int }

// historicoDe devolve, por cliente, quantas datas de venda houve nos últimos 180 dias e o intervalo entre a primeira e a última.
func historicoDe(ctx context.Context, tx pgx.Tx, hoje string, clientes []uuid.UUID) (map[uuid.UUID]historicoCompra, error) {
	out := map[uuid.UUID]historicoCompra{}
	rows, err := tx.Query(ctx, `SELECT cliente_id, count(DISTINCT data_venda)::int, (max(data_venda) - min(data_venda))::int FROM pedidos
		WHERE etapa = 'venda' AND deleted_at IS NULL AND cliente_id = ANY($1) AND data_venda >= $2::date - $3::int GROUP BY cliente_id`, clientes, hoje, historicoDias)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var h historicoCompra
		if err := rows.Scan(&id, &h.n, &h.span); err != nil {
			return nil, err
		}
		out[id] = h
	}
	return out, rows.Err()
}

func (s *Service) ListarFrequencias(ctx context.Context, fl FiltroFrequencias) (PaginaFrequencias, error) {
	if err := perms.Require(ctx, PermVer+"|"+PermEditar); err != nil {
		return PaginaFrequencias{}, err
	}
	var vend *uuid.UUID
	if fl.VendedorID != "" {
		id, err := uuid.Parse(fl.VendedorID)
		if err != nil {
			return PaginaFrequencias{}, apperr.Invalid(map[string]string{"vendedor_id": "Vendedor inválido."})
		}
		vend = &id
	}
	jan := db.NovaJanela(fl.Page, fl.PerPage, 50, 200)
	hoje := br.DataEm(s.agora())
	q := db.Contem(strings.ToLower(strings.TrimSpace(fl.Q)))
	out := PaginaFrequencias{Items: []FrequenciaCliente{}, Page: jan.Page, PerPage: jan.Per}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		limite, argsJ := jan.SQLParam(4)
		rows, err := tx.Query(ctx, `SELECT p.id, p.nome, coalesce(e.bairro, ''), coalesce(e.cidade, ''), f.id, f.nome, coalesce(fr.frequencia, ''), fr.dia_semana::int,
				(SELECT max(x.data_venda)::text FROM pedidos x WHERE x.cliente_id = p.id AND x.etapa = 'venda' AND x.deleted_at IS NULL),
				(SELECT max(v.dia)::text FROM visitas v WHERE v.pessoa_id = p.id), count(*) OVER ()
			FROM pessoas p
			`+endereco.Lateral("e", "p.id", endereco.Bairro, endereco.Cidade)+`
			LEFT JOIN funcionarios f ON f.id = p.vendedor_id
			LEFT JOIN cliente_visita_frequencia fr ON fr.pessoa_id = p.id
			WHERE p.papel = 'cliente' AND p.deleted_at IS NULL AND p.ativo AND ($1::uuid IS NULL OR p.vendedor_id = $1)
			  AND ($2 = '%%' OR lower(p.nome) LIKE $2 OR lower(coalesce(p.razao_social, '')) LIKE $2 OR coalesce(p.documento, '') LIKE $2) AND (NOT $3::boolean OR fr.id IS NULL)
			ORDER BY lower(p.nome), p.id`+limite, append([]any{vend, q, fl.SemFrequencia}, argsJ...)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		ids := []uuid.UUID{}
		for rows.Next() {
			var c FrequenciaCliente
			var vid *uuid.UUID
			var vnome *string
			if err := rows.Scan(&c.ClienteID, &c.Nome, &c.Bairro, &c.Cidade, &vid, &vnome, &c.Frequencia, &c.DiaSemana, &c.UltimaCompra, &c.UltimaVisita, &out.Total); err != nil {
				return err
			}
			if vid != nil {
				c.Vendedor = &IDNome{*vid, num.Str(vnome)}
			}
			out.Items = append(out.Items, c)
			ids = append(ids, c.ClienteID)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		h, err := historicoDe(ctx, tx, hoje, ids)
		if err != nil {
			return err
		}
		for i := range out.Items {
			x := h[out.Items[i].ClienteID]
			out.Items[i].Sugerida = sugerirFrequencia(x.n, x.span)
		}
		return nil
	})
	return out, err
}

func (s *Service) DefinirFrequencia(ctx context.Context, cliente uuid.UUID, in FrequenciaInput) (FrequenciaCliente, error) {
	if err := perms.Require(ctx, PermEditar); err != nil {
		return FrequenciaCliente{}, err
	}
	if _, ok := intervaloFrequencia[in.Frequencia]; !ok {
		return FrequenciaCliente{}, apperr.Invalid(map[string]string{"frequencia": "Escolha semanal, quinzenal ou mensal."})
	}
	var out FrequenciaCliente
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := clienteDaEmpresa(ctx, tx, cliente); err != nil {
			return err
		}
		h, err := historicoDe(ctx, tx, br.DataEm(s.agora()), []uuid.UUID{cliente})
		if err != nil {
			return err
		}
		sug := sugerirFrequencia(h[cliente].n, h[cliente].span)
		if _, err := tx.Exec(ctx, `INSERT INTO cliente_visita_frequencia (tenant_id, pessoa_id, frequencia, dia_semana, sugerida, updated_by) VALUES (app_tenant(), $1, $2, $3, $4, $5)
			ON CONFLICT (tenant_id, pessoa_id) DO UPDATE SET frequencia = $2, dia_semana = $3, sugerida = $4, updated_by = $5, updated_at = now()`,
			cliente, in.Frequencia, in.DiaSemana, sug, num.UUIDOuNil(authctx.Atual(ctx).AtorID())); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "cliente_visita_frequencia", cliente, "definir", map[string]any{"frequencia": in.Frequencia}); err != nil {
			return err
		}
		out = FrequenciaCliente{ClienteID: cliente, Frequencia: in.Frequencia, DiaSemana: in.DiaSemana, Sugerida: sug}
		out.Nome, _, err = db.NomeDe(ctx, tx, "pessoas", cliente)
		return err
	})
	return out, err
}

func (s *Service) RemoverFrequencia(ctx context.Context, cliente uuid.UUID) error {
	if err := perms.Require(perms.SemPlano(ctx), PermEditar); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		// sem frequência o DELETE segue idempotente (204); cliente inexistente ou de outra empresa é 404
		if err := clienteDaEmpresa(ctx, tx, cliente); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM cliente_visita_frequencia WHERE pessoa_id = $1`, cliente); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "cliente_visita_frequencia", cliente, "remover", nil)
	})
}

// clienteDaEmpresa responde 404 quando o id não é um cliente vivo da empresa.
func clienteDaEmpresa(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	f := apperr.Fields{}
	if err := confere(ctx, tx, f, "cliente_id", "clientes", id); err != nil {
		return err
	}
	if f.Err() != nil {
		return apperr.NotFound("Cliente")
	}
	return nil
}

// AplicarSugestoes dá aos clientes da carteira que ainda não têm frequência a que o histórico de compras indica.
func (s *Service) AplicarSugestoes(ctx context.Context, in AplicarSugestoesInput) (AplicarSugestoesSaida, error) {
	if err := perms.Require(ctx, PermEditar); err != nil {
		return AplicarSugestoesSaida{}, err
	}
	var out AplicarSugestoesSaida
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		f := apperr.Fields{}
		if err := confere(ctx, tx, f, "vendedor_id", "funcionarios", in.VendedorID); err != nil {
			return err
		}
		if err := f.Err(); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT p.id FROM pessoas p WHERE p.vendedor_id = $1 AND p.papel = 'cliente' AND p.deleted_at IS NULL AND p.ativo
			AND NOT EXISTS (SELECT 1 FROM cliente_visita_frequencia fr WHERE fr.pessoa_id = p.id)`, in.VendedorID)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		h, err := historicoDe(ctx, tx, br.DataEm(s.agora()), ids)
		if err != nil {
			return err
		}
		for _, id := range ids {
			sug := sugerirFrequencia(h[id].n, h[id].span)
			if _, err := tx.Exec(ctx, `INSERT INTO cliente_visita_frequencia (tenant_id, pessoa_id, frequencia, sugerida, updated_by) VALUES (app_tenant(), $1, $2, $2, $3)
				ON CONFLICT (tenant_id, pessoa_id) DO NOTHING`, id, sug, num.UUIDOuNil(authctx.Atual(ctx).AtorID())); err != nil {
				return err
			}
			out.Aplicadas++
		}
		return audit.Log(ctx, tx, "cliente_visita_frequencia", in.VendedorID, "aplicar_sugestoes", map[string]any{"aplicadas": out.Aplicadas})
	})
	return out, err
}

// ---------- Roteiro: leitura ----------

type rotaDoDia struct {
	b      rotaBase
	origem string
}

func rotaDoDiaDe(ctx context.Context, tx pgx.Tx, vend, loja uuid.UUID, dia string) (*rotaDoDia, error) {
	var r rotaDoDia
	err := r.b.scan(tx.QueryRow(ctx, `SELECT `+rotaCols+` FROM rotas_visita r JOIN funcionarios f ON f.id = r.vendedor_id
		WHERE r.loja_id = $1 AND r.vendedor_id = $2 AND r.data = $3 AND r.cancelada_em IS NULL`, loja, vend, dia))
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := tx.QueryRow(ctx, `SELECT origem FROM rotas_visita WHERE id = $1`, r.b.id).Scan(&r.origem); err != nil {
		return nil, err
	}
	return &r, nil
}

func trecho(a, b ParadaRotaVisita) (float64, int) {
	if a.Lat == nil || a.Lng == nil || b.Lat == nil || b.Lng == nil {
		return 0, 0
	}
	km := math.Round(DistanciaM(Ponto{*a.Lat, *a.Lng}, Ponto{*b.Lat, *b.Lng})*1.3/100) / 10
	return km, int(math.Round(km / 30 * 60))
}

func (s *Service) diaRoteiro(ctx context.Context, tx pgx.Tx, vend, loja uuid.UUID, dia string, raio int) (DiaRoteiro, error) {
	d := DiaRoteiro{Data: dia, Paradas: []ParadaRoteiro{}}
	r, err := rotaDoDiaDe(ctx, tx, vend, loja, dia)
	if err != nil || r == nil {
		return d, err
	}
	return s.montarDia(ctx, tx, *r, raio)
}

func (s *Service) montarDia(ctx context.Context, tx pgx.Tx, r rotaDoDia, raio int) (DiaRoteiro, error) {
	id := r.b.id
	d := DiaRoteiro{Data: r.b.data, RotaID: &id, Origem: r.origem, Paradas: []ParadaRoteiro{}}
	ps, err := paradasDe(ctx, tx, id, r.b, raio)
	if err != nil {
		return d, err
	}
	hoje := br.DataEm(s.agora())
	var anterior *ParadaRotaVisita
	for i := range ps {
		p := ps[i]
		x := ParadaRoteiro{ParadaRotaVisita: p}
		if anterior != nil {
			x.TrechoKm, x.TrechoMin = trecho(*anterior, p)
		}
		d.Km += x.TrechoKm
		d.Minutos += x.TrechoMin + p.Minutos
		if p.UltimaCompra != nil {
			n := diasEntre(hoje, *p.UltimaCompra)
			x.DiasSemCompra = &n
		}
		if p.VisitaID != nil && !p.EmAndamento {
			d.Feitas++
		}
		if p.Atrasada {
			d.Atrasadas++
		}
		d.Paradas = append(d.Paradas, x)
		if p.Lat != nil && p.Lng != nil {
			anterior = &ps[i]
		}
	}
	d.Km = math.Round(d.Km*10) / 10
	d.Total = len(d.Paradas)
	return d, nil
}

func (s *Service) roteiroSemana(ctx context.Context, tx pgx.Tx, vend uuid.UUID, nome string, loja uuid.UUID, ref time.Time) (RoteiroSemana, error) {
	cfg, err := s.lerConfig(ctx, tx)
	if err != nil {
		return RoteiroSemana{}, err
	}
	seg := segundaDe(ref)
	out := RoteiroSemana{Vendedor: IDNome{vend, nome}, De: fmtData(seg), Ate: fmtData(seg.AddDate(0, 0, 6)), Hoje: br.DataEm(s.agora()), Dias: []DiaRoteiro{}}
	for i := 0; i < 7; i++ {
		dia := fmtData(seg.AddDate(0, 0, i))
		d, err := s.diaRoteiro(ctx, tx, vend, loja, dia, cfg.RaioPadraoM)
		if err != nil {
			return out, err
		}
		if i >= 5 && d.RotaID == nil {
			continue
		}
		out.Dias = append(out.Dias, d)
	}
	return out, nil
}

func (s *Service) Roteiro(ctx context.Context, fl FiltroRoteiro) (RoteiroSemana, error) {
	f := apperr.Fields{}
	ref := dataDe(br.DataEm(s.agora()))
	if fl.Semana != "" {
		ref = dataValida(f, "semana", fl.Semana)
	}
	var vid uuid.UUID
	if fl.VendedorID != "" {
		id, err := uuid.Parse(fl.VendedorID)
		if err != nil {
			f.Add("vendedor_id", "Vendedor inválido.")
		}
		vid = id
	}
	if err := f.Err(); err != nil {
		return RoteiroSemana{}, err
	}
	var out RoteiroSemana
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		vend, nome, err := alvoVendedor(ctx, tx, vid, false)
		if err != nil {
			return err
		}
		loja := authctx.Atual(ctx).LojaID
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		out, err = s.roteiroSemana(ctx, tx, vend, nome, loja, ref)
		return err
	})
	return out, err
}

// ---------- Roteiro: gerar pela frequência e rolar as atrasadas ----------

func reescreverOrdem(ctx context.Context, tx pgx.Tx, paradas []uuid.UUID) error {
	for i, id := range paradas {
		if _, err := tx.Exec(ctx, `UPDATE rotas_visita_paradas SET ordem = $2 WHERE id = $1`, id, i+1); err != nil {
			return err
		}
	}
	return nil
}

func criarRotaDoDia(ctx context.Context, tx pgx.Tx, vend, loja uuid.UUID, dia, origem string) (uuid.UUID, error) {
	id := uuid.Must(uuid.NewV7())
	_, err := tx.Exec(ctx, `INSERT INTO rotas_visita (id, tenant_id, loja_id, vendedor_id, data, origem, criada_por) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6)`,
		id, loja, vend, dia, origem, num.UUIDOuNil(authctx.Atual(ctx).AtorID()))
	return id, err
}

// visitados devolve os clientes que o vendedor já visitou no dia.
func visitadosNoDia(ctx context.Context, tx pgx.Tx, vend, loja uuid.UUID, dia string) (map[uuid.UUID]bool, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT pessoa_id FROM visitas WHERE vendedor_id = $1 AND loja_id = $2 AND dia = $3 AND resultado <> 'sem_checkout' AND NOT (resultado = 'em_andamento' AND dia < (now() AT TIME ZONE 'America/Sao_Paulo')::date)`, vend, loja, dia)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	m := map[uuid.UUID]bool{}
	for _, id := range ids {
		m[id] = true
	}
	return m, err
}

// fecharEmAndamentoAntigos fecha como «sem_checkout» as visitas que ficaram em andamento até o dia acabar: não contam como
// visita feita nem como positivação, e o supervisor vê a contagem.
func fecharEmAndamentoAntigos(ctx context.Context, tx pgx.Tx, vend uuid.UUID, hoje string) error {
	_, err := tx.Exec(ctx, `UPDATE visitas SET resultado = 'sem_checkout', motivo_sem_pedido = 'Sem check-out' WHERE vendedor_id = $1 AND resultado = 'em_andamento' AND dia < $2::date`, vend, hoje)
	return err
}

// temFrequencia: o vendedor tem cliente com frequência de visita. Sem isso o CRM não mexe nas rotas (quem monta à mão fica como sempre foi).
func temFrequencia(ctx context.Context, tx pgx.Tx, vend uuid.UUID) (bool, error) {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM cliente_visita_frequencia fr JOIN pessoas p ON p.id = fr.pessoa_id WHERE p.vendedor_id = $1 AND p.papel = 'cliente' AND p.deleted_at IS NULL AND p.ativo)`, vend).Scan(&ok)
	return ok, err
}

// rolarAtrasadas copia para a rota de hoje as visitas dos dias anteriores que o vendedor não fez (a parada antiga fica marcada como
// «rolada»: a história do dia não muda). Vão para o começo da parte ainda por fazer, as mais antigas primeiro.
func (s *Service) rolarAtrasadas(ctx context.Context, tx pgx.Tx, vend, loja uuid.UUID, hoje string) (int, error) {
	rows, err := tx.Query(ctx, `SELECT p.id, p.pessoa_id, coalesce(p.data_original, r.data)::text, p.minutos FROM rotas_visita_paradas p JOIN rotas_visita r ON r.id = p.rota_id
		WHERE r.loja_id = $1 AND r.vendedor_id = $2 AND r.cancelada_em IS NULL AND r.data < $3::date AND r.data >= $3::date - $4::int AND p.rolada_em IS NULL
		  AND NOT EXISTS (SELECT 1 FROM visitas v WHERE v.vendedor_id = r.vendedor_id AND v.pessoa_id = p.pessoa_id AND v.dia >= r.data AND v.dia <= $3::date AND v.resultado <> 'sem_checkout' AND NOT (v.resultado = 'em_andamento' AND v.dia < $3::date))
		ORDER BY r.data, p.ordem`, loja, vend, hoje, atrasoMaxDias)
	if err != nil {
		return 0, err
	}
	type atr struct {
		parada, cliente uuid.UUID
		original        string
		minutos         int
	}
	var lista []atr
	for rows.Next() {
		var a atr
		if err := rows.Scan(&a.parada, &a.cliente, &a.original, &a.minutos); err != nil {
			rows.Close()
			return 0, err
		}
		lista = append(lista, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(lista) == 0 {
		return 0, nil
	}
	hojeRota, err := rotaDoDiaDe(ctx, tx, vend, loja, hoje)
	if err != nil {
		return 0, err
	}
	var rotaID uuid.UUID
	if hojeRota == nil {
		if rotaID, err = criarRotaDoDia(ctx, tx, vend, loja, hoje, "frequencia"); err != nil {
			return 0, err
		}
	} else {
		rotaID = hojeRota.b.id
	}
	feitos, err := visitadosNoDia(ctx, tx, vend, loja, hoje)
	if err != nil {
		return 0, err
	}
	atual, err := tx.Query(ctx, `SELECT id, pessoa_id FROM rotas_visita_paradas WHERE rota_id = $1 ORDER BY ordem, id`, rotaID)
	if err != nil {
		return 0, err
	}
	var feitasIDs, pendentes []uuid.UUID
	existe := map[uuid.UUID]uuid.UUID{} // cliente → parada de hoje
	for atual.Next() {
		var id, cli uuid.UUID
		if err := atual.Scan(&id, &cli); err != nil {
			atual.Close()
			return 0, err
		}
		existe[cli] = id
		if feitos[cli] {
			feitasIDs = append(feitasIDs, id)
		} else {
			pendentes = append(pendentes, id)
		}
	}
	atual.Close()
	if err := atual.Err(); err != nil {
		return 0, err
	}
	var novas []uuid.UUID
	rolou := 0
	for _, a := range lista {
		if _, err := tx.Exec(ctx, `UPDATE rotas_visita_paradas SET rolada_em = $2 WHERE id = $1`, a.parada, hoje); err != nil {
			return rolou, err
		}
		if id, ok := existe[a.cliente]; ok {
			if _, err := tx.Exec(ctx, `UPDATE rotas_visita_paradas SET data_original = least(coalesce(data_original, $2::date), $2::date) WHERE id = $1`, id, a.original); err != nil {
				return rolou, err
			}
			continue
		}
		id := uuid.Must(uuid.NewV7())
		if _, err := tx.Exec(ctx, `INSERT INTO rotas_visita_paradas (id, tenant_id, rota_id, pessoa_id, ordem, minutos, data_original) VALUES ($1, app_tenant(), $2, $3, 9999, $4, $5)`,
			id, rotaID, a.cliente, a.minutos, a.original); err != nil {
			return rolou, err
		}
		existe[a.cliente] = id
		novas = append(novas, id)
		rolou++
	}
	if len(novas) > 0 {
		ordem := append(append(append([]uuid.UUID{}, feitasIDs...), novas...), pendentes...)
		if err := reescreverOrdem(ctx, tx, ordem); err != nil {
			return rolou, err
		}
	}
	if rolou > 0 {
		if err := audit.Log(ctx, tx, "rota_visita", rotaID, "rolar_atrasadas", map[string]any{"visitas": rolou}); err != nil {
			return rolou, err
		}
	}
	return rolou, nil
}

type clienteFreq struct {
	id        uuid.UUID
	freq      string
	diaSemana *int
	ref       *string // a última visita ou o último dia planejado
}

// gerarSemana inclui no roteiro os clientes cuja frequência vence na semana. Rota montada à mão não recebe visitas novas (o vendedor
// ou o gestor as acrescenta). As rotas novas saem na melhor ordem do mapa; em rota já existente o cliente entra na melhor posição.
func (s *Service) gerarSemana(ctx context.Context, tx pgx.Tx, vend, loja uuid.UUID, seg time.Time, hoje string) (int, error) {
	rows, err := tx.Query(ctx, `SELECT p.id, fr.frequencia, fr.dia_semana::int,
			greatest((SELECT max(v.dia) FROM visitas v WHERE v.pessoa_id = p.id AND v.vendedor_id = $1),
			         (SELECT max(r.data) FROM rotas_visita_paradas pa JOIN rotas_visita r ON r.id = pa.rota_id
			           WHERE pa.pessoa_id = p.id AND r.vendedor_id = $1 AND r.loja_id = $2 AND r.cancelada_em IS NULL AND pa.rolada_em IS NULL))::text
		FROM pessoas p JOIN cliente_visita_frequencia fr ON fr.pessoa_id = p.id
		WHERE p.vendedor_id = $1 AND p.papel = 'cliente' AND p.deleted_at IS NULL AND p.ativo ORDER BY lower(p.nome)`, vend, loja)
	if err != nil {
		return 0, err
	}
	var clientes []clienteFreq
	for rows.Next() {
		var c clienteFreq
		if err := rows.Scan(&c.id, &c.freq, &c.diaSemana, &c.ref); err != nil {
			rows.Close()
			return 0, err
		}
		clientes = append(clientes, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	// os dias da semana que ainda aceitam visita (hoje em diante; seg a sex, sábado só com dia marcado) e a carga de cada um
	type diaAlvo struct {
		data   string
		carga  int
		rota   *rotaDoDia
		manual bool
	}
	dias := map[string]*diaAlvo{}
	for i := 0; i < 6; i++ {
		d := fmtData(seg.AddDate(0, 0, i))
		if d < hoje {
			continue
		}
		r, err := rotaDoDiaDe(ctx, tx, vend, loja, d)
		if err != nil {
			return 0, err
		}
		a := &diaAlvo{data: d, rota: r}
		if r != nil {
			a.manual = r.origem == "manual"
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM rotas_visita_paradas WHERE rota_id = $1`, r.b.id).Scan(&a.carga); err != nil {
				return 0, err
			}
		}
		dias[d] = a
	}
	domingo := fmtData(seg.AddDate(0, 0, 6))
	novos := map[string][]uuid.UUID{}
	total := 0
	for _, c := range clientes {
		due := fmtData(seg)
		if c.ref != nil {
			due = fmtData(dataDe(*c.ref).AddDate(0, 0, intervaloFrequencia[c.freq]))
		}
		if due > domingo {
			continue
		}
		piso := max(due, fmtData(seg), hoje)
		var escolhido *diaAlvo
		var candidatos []*diaAlvo
		for _, a := range dias {
			if a.data < piso || a.manual {
				continue
			}
			wd := int(dataDe(a.data).Weekday())
			if wd == 6 && (c.diaSemana == nil || *c.diaSemana != 6) {
				continue
			}
			candidatos = append(candidatos, a)
		}
		sort.Slice(candidatos, func(i, j int) bool { return candidatos[i].data < candidatos[j].data })
		if c.diaSemana != nil {
			for _, a := range candidatos {
				if int(dataDe(a.data).Weekday()) == *c.diaSemana%7 {
					escolhido = a
				}
			}
		}
		if escolhido == nil {
			for _, a := range candidatos {
				if escolhido == nil || a.carga < escolhido.carga {
					escolhido = a
				}
			}
		}
		if escolhido == nil {
			continue
		}
		escolhido.carga++
		novos[escolhido.data] = append(novos[escolhido.data], c.id)
		total++
	}
	datas := make([]string, 0, len(novos))
	for d := range novos {
		datas = append(datas, d)
	}
	sort.Strings(datas)
	for _, d := range datas {
		a := dias[d]
		if a.rota != nil {
			for _, cli := range novos[d] {
				if _, err := s.inserirVisita(ctx, tx, vend, loja, d, cli, "melhor"); err != nil {
					return 0, err
				}
			}
			continue
		}
		id, err := criarRotaDoDia(ctx, tx, vend, loja, d, "frequencia")
		if err != nil {
			return 0, err
		}
		for i, cli := range novos[d] {
			if _, err := tx.Exec(ctx, `INSERT INTO rotas_visita_paradas (tenant_id, rota_id, pessoa_id, ordem, minutos) VALUES (app_tenant(), $1, $2, $3, 30)`, id, cli, i+1); err != nil {
				return 0, err
			}
		}
		if _, err := s.otimizarRota(ctx, tx, id); err != nil {
			return 0, err
		}
		if err := audit.Log(ctx, tx, "rota_visita", id, "gerar_por_frequencia", map[string]any{"visitas": len(novos[d])}); err != nil {
			return 0, err
		}
	}
	return total, nil
}

func (s *Service) GerarRoteiro(ctx context.Context, in GerarRoteiroInput) (GerarRoteiroSaida, error) {
	f := apperr.Fields{}
	ref := dataDe(br.DataEm(s.agora()))
	if in.Semana != "" {
		ref = dataValida(f, "semana", in.Semana)
	}
	if err := f.Err(); err != nil {
		return GerarRoteiroSaida{}, err
	}
	var out GerarRoteiroSaida
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var vid uuid.UUID
		if in.VendedorID != nil {
			vid = *in.VendedorID
		}
		vend, nome, err := alvoVendedor(ctx, tx, vid, true)
		if err != nil {
			return err
		}
		loja := authctx.Atual(ctx).LojaID
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		hoje := br.DataEm(s.agora())
		usa, err := temFrequencia(ctx, tx, vend)
		if err != nil {
			return err
		}
		if !usa { // sem frequência cadastrada o roteiro não gera, não rola e não fecha nada
			out.Roteiro, err = s.roteiroSemana(ctx, tx, vend, nome, loja, ref)
			return err
		}
		if err := fecharEmAndamentoAntigos(ctx, tx, vend, hoje); err != nil {
			return err
		}
		if out.Roladas, err = s.rolarAtrasadas(ctx, tx, vend, loja, hoje); err != nil {
			return err
		}
		if out.Incluidas, err = s.gerarSemana(ctx, tx, vend, loja, segundaDe(ref), hoje); err != nil {
			return err
		}
		out.Roteiro, err = s.roteiroSemana(ctx, tx, vend, nome, loja, ref)
		return err
	})
	return out, err
}

// ---------- Roteiro: ordem, melhor posição, adicionar ----------

type paradaOrd struct {
	id, cliente uuid.UUID
	feita       bool
	ponto       *Ponto
}

func paradasOrdenadas(ctx context.Context, tx pgx.Tx, rota uuid.UUID, vend, loja uuid.UUID, dia string) ([]paradaOrd, error) {
	rows, err := tx.Query(ctx, `SELECT p.id, p.pessoa_id, a.lat::float8, a.lng::float8,
			EXISTS (SELECT 1 FROM visitas v WHERE v.vendedor_id = $2 AND v.loja_id = $3 AND v.dia = $4::date AND v.pessoa_id = p.pessoa_id AND v.resultado <> 'sem_checkout' AND NOT (v.resultado = 'em_andamento' AND v.dia < (now() AT TIME ZONE 'America/Sao_Paulo')::date))
		FROM rotas_visita_paradas p LEFT JOIN cliente_ancoras a ON a.pessoa_id = p.pessoa_id WHERE p.rota_id = $1 ORDER BY p.ordem, p.id`, rota, vend, loja, dia)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []paradaOrd
	for rows.Next() {
		var p paradaOrd
		var lat, lng *float64
		if err := rows.Scan(&p.id, &p.cliente, &lat, &lng, &p.feita); err != nil {
			return nil, err
		}
		if lat != nil && lng != nil {
			p.ponto = &Ponto{*lat, *lng}
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func pontoDoCliente(ctx context.Context, tx pgx.Tx, cli uuid.UUID) (*Ponto, error) {
	var lat, lng float64
	switch err := tx.QueryRow(ctx, `SELECT lat::float8, lng::float8 FROM cliente_ancoras WHERE pessoa_id = $1`, cli).Scan(&lat, &lng); err {
	case nil:
		return &Ponto{lat, lng}, nil
	case pgx.ErrNoRows:
		return nil, nil
	default:
		return nil, err
	}
}

// melhorPosicao devolve o índice (em ps) onde o ponto novo aumenta menos o caminho; só depois das visitas já feitas.
func melhorPosicao(ps []paradaOrd, novo Ponto) int {
	ini := 0
	for i, p := range ps {
		if p.feita {
			ini = i + 1
		}
	}
	// os pontos ainda por visitar, com o índice de cada um em ps
	var idx []int
	for i := ini; i < len(ps); i++ {
		if ps[i].ponto != nil {
			idx = append(idx, i)
		}
	}
	var antes *Ponto
	if ini > 0 {
		for i := ini - 1; i >= 0; i-- {
			if ps[i].ponto != nil {
				antes = ps[i].ponto
				break
			}
		}
	}
	if len(idx) == 0 {
		return len(ps)
	}
	melhor, custoMin := len(ps), math.MaxFloat64
	// inserir antes do primeiro, entre cada par, ou depois do último
	for k := 0; k <= len(idx); k++ {
		var a, b *Ponto
		pos := len(ps)
		if k == 0 {
			a = antes
		} else {
			a = ps[idx[k-1]].ponto
		}
		if k < len(idx) {
			b = ps[idx[k]].ponto
			pos = idx[k]
		}
		var custo float64
		switch {
		case a != nil && b != nil:
			custo = DistanciaM(*a, novo) + DistanciaM(novo, *b) - DistanciaM(*a, *b)
		case a != nil:
			custo = DistanciaM(*a, novo)
		case b != nil:
			custo = DistanciaM(novo, *b)
		}
		if custo < custoMin {
			melhor, custoMin = pos, custo
		}
	}
	return melhor
}

// inserirVisita põe o cliente na rota do dia (a cria se faltar) na melhor posição ou no fim.
func (s *Service) inserirVisita(ctx context.Context, tx pgx.Tx, vend, loja uuid.UUID, dia string, cliente uuid.UUID, posicao string) (uuid.UUID, error) {
	r, err := rotaDoDiaDe(ctx, tx, vend, loja, dia)
	if err != nil {
		return uuid.Nil, err
	}
	var rota uuid.UUID
	if r == nil {
		if rota, err = criarRotaDoDia(ctx, tx, vend, loja, dia, "frequencia"); err != nil {
			return uuid.Nil, err
		}
	} else {
		rota = r.b.id
	}
	ps, err := paradasOrdenadas(ctx, tx, rota, vend, loja, dia)
	if err != nil {
		return uuid.Nil, err
	}
	for _, p := range ps {
		if p.cliente == cliente {
			return uuid.Nil, apperr.Conflict("Este cliente já está na rota deste dia.")
		}
	}
	pos := len(ps)
	if posicao != "fim" {
		if pt, err := pontoDoCliente(ctx, tx, cliente); err != nil {
			return uuid.Nil, err
		} else if pt != nil {
			pos = melhorPosicao(ps, *pt)
		}
	}
	id := uuid.Must(uuid.NewV7())
	if _, err := tx.Exec(ctx, `INSERT INTO rotas_visita_paradas (id, tenant_id, rota_id, pessoa_id, ordem, minutos) VALUES ($1, app_tenant(), $2, $3, 9999, 30)`, id, rota, cliente); err != nil {
		return uuid.Nil, err
	}
	ordem := make([]uuid.UUID, 0, len(ps)+1)
	for i, p := range ps {
		if i == pos {
			ordem = append(ordem, id)
		}
		ordem = append(ordem, p.id)
	}
	if pos >= len(ps) {
		ordem = append(ordem, id)
	}
	return rota, reescreverOrdem(ctx, tx, ordem)
}

func (s *Service) AdicionarVisita(ctx context.Context, in AdicionarVisitaInput) (DiaRoteiro, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermEditar); err != nil {
		return DiaRoteiro{}, err
	}
	f := apperr.Fields{}
	dia := dataValida(f, "data", in.Data)
	if err := f.Err(); err != nil {
		return DiaRoteiro{}, err
	}
	hoje := br.DataEm(s.agora())
	if fmtData(dia) < hoje {
		return DiaRoteiro{}, apperr.Invalid(map[string]string{"data": "Escolha a data de hoje ou posterior."})
	}
	var out DiaRoteiro
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var vid uuid.UUID
		if in.VendedorID != nil {
			vid = *in.VendedorID
		}
		vend, _, err := alvoVendedor(ctx, tx, vid, true)
		if err != nil {
			return err
		}
		loja := authctx.Atual(ctx).LojaID
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		fl := apperr.Fields{}
		if err := confere(ctx, tx, fl, "cliente_id", "clientes", in.ClienteID); err != nil {
			return err
		}
		if err := fl.Err(); err != nil {
			return err
		}
		// o vendedor inclui só cliente da própria carteira; o gestor (rotas.editar) inclui qualquer um na rota de qualquer vendedor
		if ok, err := clienteVisivel(ctx, tx, in.ClienteID, true); err != nil {
			return err
		} else if !ok {
			return apperr.Invalid(map[string]string{"cliente_id": "Cliente fora da sua carteira."})
		}
		rota, err := s.inserirVisita(ctx, tx, vend, loja, in.Data, in.ClienteID, in.Posicao)
		if err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "rota_visita", rota, "adicionar_visita", map[string]any{"cliente_id": in.ClienteID, "posicao": in.Posicao}); err != nil {
			return err
		}
		cfg, err := s.lerConfig(ctx, tx)
		if err != nil {
			return err
		}
		out, err = s.diaRoteiro(ctx, tx, vend, loja, in.Data, cfg.RaioPadraoM)
		return err
	})
	return out, err
}

// rotaEditavel confere que a rota é do vendedor da conta (rotas.visitar) ou que quem chama pode editar rotas.
func (s *Service) rotaEditavel(ctx context.Context, tx pgx.Tx, id uuid.UUID) (rotaDoDia, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermEditar); err != nil {
		return rotaDoDia{}, err // sem permissão de rota, a rota nem «existe» nem «foi cancelada»: nada a revelar
	}
	b, err := s.rotaBase(ctx, tx, id)
	if err != nil {
		return rotaDoDia{}, err
	}
	if b.cancelada {
		return rotaDoDia{}, apperr.Conflict("Esta rota foi cancelada.")
	}
	if !perms.Has(ctx, PermEditar) {
		if err := perms.Require(ctx, PermVisitar); err != nil {
			return rotaDoDia{}, err
		}
		own, _, err := vendedorDoPrincipal(ctx, tx)
		if err != nil {
			return rotaDoDia{}, err
		}
		if own != b.vendedor {
			return rotaDoDia{}, apperr.Forbidden("Esta rota é de outro vendedor.")
		}
	}
	r := rotaDoDia{b: b}
	if err := tx.QueryRow(ctx, `SELECT origem FROM rotas_visita WHERE id = $1`, id).Scan(&r.origem); err != nil {
		return r, err
	}
	return r, nil
}

func (s *Service) ReordenarRota(ctx context.Context, id uuid.UUID, in OrdemRotaInput) (DiaRoteiro, error) {
	var out DiaRoteiro
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		r, err := s.rotaEditavel(ctx, tx, id)
		if err != nil {
			return err
		}
		ps, err := paradasOrdenadas(ctx, tx, id, r.b.vendedor, r.b.loja, r.b.data)
		if err != nil {
			return err
		}
		porCliente := map[uuid.UUID]paradaOrd{}
		for _, p := range ps {
			porCliente[p.cliente] = p
		}
		if len(in.ClienteIDs) != len(ps) {
			return apperr.Invalid(map[string]string{"cliente_ids": "A lista precisa ter todos os clientes da rota, cada um uma vez."})
		}
		vistos := map[uuid.UUID]bool{}
		for _, c := range in.ClienteIDs {
			if _, ok := porCliente[c]; !ok || vistos[c] {
				return apperr.Invalid(map[string]string{"cliente_ids": "A lista precisa ter todos os clientes da rota, cada um uma vez."})
			}
			vistos[c] = true
		}
		// as visitas já feitas ficam no começo, na ordem em que estavam; o resto segue a nova ordem
		var ordem []uuid.UUID
		for _, p := range ps {
			if p.feita {
				ordem = append(ordem, p.id)
			}
		}
		for _, c := range in.ClienteIDs {
			if !porCliente[c].feita {
				ordem = append(ordem, porCliente[c].id)
			}
		}
		if err := reescreverOrdem(ctx, tx, ordem); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "rota_visita", id, "reordenar", map[string]any{"paradas": len(ordem)}); err != nil {
			return err
		}
		cfg, err := s.lerConfig(ctx, tx)
		if err != nil {
			return err
		}
		out, err = s.montarDia(ctx, tx, r, cfg.RaioPadraoM)
		return err
	})
	return out, err
}

func (s *Service) OtimizarRota(ctx context.Context, id uuid.UUID) (DiaRoteiro, error) {
	var out DiaRoteiro
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		r, err := s.rotaEditavel(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := s.otimizarRota(ctx, tx, id); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "rota_visita", id, "otimizar", nil); err != nil {
			return err
		}
		cfg, err := s.lerConfig(ctx, tx)
		if err != nil {
			return err
		}
		out, err = s.montarDia(ctx, tx, r, cfg.RaioPadraoM)
		return err
	})
	return out, err
}

// otimizarRota reordena as paradas ainda por fazer pelo OSRM (sem ele, sempre o mais perto). As visitas já feitas ficam no começo e
// a primeira parada pendente continua sendo o ponto de partida. Quem não tem ponto no mapa vai para o fim.
func (s *Service) otimizarRota(ctx context.Context, tx pgx.Tx, rota uuid.UUID) (Otimizada, error) {
	var vend, loja uuid.UUID
	var dia string
	if err := tx.QueryRow(ctx, `SELECT vendedor_id, loja_id, data::text FROM rotas_visita WHERE id = $1`, rota).Scan(&vend, &loja, &dia); err != nil {
		return Otimizada{}, err
	}
	ps, err := paradasOrdenadas(ctx, tx, rota, vend, loja, dia)
	if err != nil {
		return Otimizada{}, err
	}
	var feitas, comPonto, semPonto []paradaOrd
	for _, p := range ps {
		switch {
		case p.feita:
			feitas = append(feitas, p)
		case p.ponto != nil:
			comPonto = append(comPonto, p)
		default:
			semPonto = append(semPonto, p)
		}
	}
	res := Otimizada{Provedor: "proximidade"}
	ordenadas := comPonto
	if len(comPonto) >= 2 {
		pontos := make([]Ponto, len(comPonto))
		for i, p := range comPonto {
			pontos[i] = *p.ponto
		}
		o, err := s.mapas.Otimizar(ctx, pontos)
		if err != nil || len(o.Ordem) != len(pontos) {
			ordem, km, min := ordemPorProximidade(pontos)
			o = Otimizada{Ordem: ordem, Km: km, Minutos: min, Provedor: "proximidade"}
		}
		res = o
		ordenadas = make([]paradaOrd, 0, len(comPonto))
		for _, i := range o.Ordem {
			ordenadas = append(ordenadas, comPonto[i])
		}
	}
	var ordem []uuid.UUID
	for _, grupo := range [][]paradaOrd{feitas, ordenadas, semPonto} {
		for _, p := range grupo {
			ordem = append(ordem, p.id)
		}
	}
	if err := reescreverOrdem(ctx, tx, ordem); err != nil {
		return res, err
	}
	if len(comPonto) >= 2 {
		if _, err := tx.Exec(ctx, `UPDATE rotas_visita SET km_previsto = $2, min_previsto = $3, updated_at = now() WHERE id = $1`, rota, res.Km, res.Minutos); err != nil {
			return res, err
		}
	}
	return res, nil
}

// ---------- Sugestões para «Adicionar visita» ----------

func (s *Service) SugestoesVisita(ctx context.Context, fl FiltroSugestoes) ([]SugestaoVisita, error) {
	f := apperr.Fields{}
	hoje := br.DataEm(s.agora())
	dia := hoje
	if fl.Data != "" {
		dataValida(f, "data", fl.Data)
		dia = fl.Data
	}
	var vid uuid.UUID
	if fl.VendedorID != "" {
		id, err := uuid.Parse(fl.VendedorID)
		if err != nil {
			f.Add("vendedor_id", "Vendedor inválido.")
		}
		vid = id
	}
	if err := f.Err(); err != nil {
		return nil, err
	}
	busca := strings.ToLower(strings.TrimSpace(fl.Q))
	q := db.Contem(busca)
	out := []SugestaoVisita{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		vend, _, err := alvoVendedor(ctx, tx, vid, false)
		if err != nil {
			return err
		}
		loja := authctx.Atual(ctx).LojaID
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT p.id, p.nome, coalesce(e.bairro, ''), coalesce(fr.frequencia, ''),
				(SELECT max(x.data_venda)::text FROM pedidos x WHERE x.cliente_id = p.id AND x.etapa = 'venda' AND x.deleted_at IS NULL),
				(SELECT max(v.dia)::text FROM visitas v WHERE v.pessoa_id = p.id AND v.vendedor_id = $1),
				(SELECT max(r.data)::text FROM rotas_visita_paradas pa JOIN rotas_visita r ON r.id = pa.rota_id
				  WHERE pa.pessoa_id = p.id AND r.vendedor_id = $1 AND r.loja_id = $2 AND r.cancelada_em IS NULL AND pa.rolada_em IS NULL)
			FROM pessoas p LEFT JOIN cliente_visita_frequencia fr ON fr.pessoa_id = p.id
			`+endereco.Lateral("e", "p.id", endereco.Bairro)+`
			WHERE p.vendedor_id = $1 AND p.papel = 'cliente' AND p.deleted_at IS NULL AND p.ativo
			  AND NOT EXISTS (SELECT 1 FROM rotas_visita_paradas pa JOIN rotas_visita r ON r.id = pa.rota_id WHERE pa.pessoa_id = p.id AND r.vendedor_id = $1 AND r.loja_id = $2 AND r.data = $3::date AND r.cancelada_em IS NULL)
			  AND (lower(p.nome) LIKE $4 OR coalesce(p.documento, '') LIKE $4)
			ORDER BY lower(p.nome) LIMIT 400`, vend, loja, dia, q)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var sg SugestaoVisita
			var compra, visita, planejada *string
			if err := rows.Scan(&sg.ClienteID, &sg.Nome, &sg.Bairro, &sg.Frequencia, &compra, &visita, &planejada); err != nil {
				return err
			}
			if compra != nil {
				n := diasEntre(hoje, *compra)
				sg.DiasSemCompra = &n
			}
			sg.UltimaVisita = visita
			var partes []string
			if sg.Frequencia != "" {
				ref := visita
				if planejada != nil && (ref == nil || *planejada > *ref) {
					ref = planejada
				}
				due := dia
				if ref != nil {
					due = fmtData(dataDe(*ref).AddDate(0, 0, intervaloFrequencia[sg.Frequencia]))
				}
				sg.Vence = due <= dia
				switch {
				case due == dia:
					partes = append(partes, "vence neste dia")
				case due < dia:
					partes = append(partes, fmt.Sprintf("venceu há %d dias", diasEntre(dia, due)))
				}
			}
			if sg.DiasSemCompra != nil && *sg.DiasSemCompra >= 30 {
				partes = append(partes, fmt.Sprintf("sem compra há %d dias", *sg.DiasSemCompra))
			}
			if sg.UltimaVisita != nil && len(partes) == 0 {
				partes = append(partes, "última visita "+dataDe(*sg.UltimaVisita).Format("02/01"))
			}
			sg.Motivo = strings.Join(partes, " · ")
			if busca == "" && !sg.Vence {
				continue
			}
			out = append(out, sg)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Vence != out[j].Vence {
			return out[i].Vence
		}
		return false
	})
	if len(out) > 40 {
		out = out[:40]
	}
	return out, nil
}

// ---------- Check-out ----------

// concluirVisita grava o check-out: a duração e a marca de «visita curta» (abaixo do mínimo da empresa; só avisa, nunca bloqueia).
func concluirVisita(ctx context.Context, tx pgx.Tx, cfg ConfigRotasVisita, id uuid.UUID, checkin, checkout time.Time, pedido *uuid.UUID) error {
	if checkout.Before(checkin) {
		checkout = checkin
	}
	seg := int(checkout.Sub(checkin).Seconds())
	if pedido != nil {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM pedidos pd JOIN visitas v ON v.pessoa_id = pd.cliente_id WHERE pd.id = $1 AND v.id = $2 AND pd.deleted_at IS NULL AND (pd.vendedor_id = v.vendedor_id OR pd.vendedor_id IS NULL)`, *pedido, id).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return apperr.Invalid(map[string]string{"pedido_id": "Pedido inválido, de outro cliente ou de outro vendedor."})
		}
	}
	if pedido != nil {
		// pedido sem vendedor feito por este vendedor: ao ligar à visita, passa a ser dele (a comissão e a positivação seguem o vendedor)
		if _, err := tx.Exec(ctx, `UPDATE pedidos SET vendedor_id = (SELECT vendedor_id FROM visitas WHERE id = $2) WHERE id = $1 AND vendedor_id IS NULL`, *pedido, id); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `UPDATE visitas SET checkout_em = $2, duracao_s = $3, curta = $4, pedido_id = $5 WHERE id = $1`,
		id, checkout.UTC(), seg, seg < cfg.VisitaCurtaMin*60, pedido)
	return err
}

// Checkout fecha uma visita que estava em andamento. É idempotente: o id da visita nasce no aparelho, e repetir o check-out devolve a visita como está.
func (s *Service) Checkout(ctx context.Context, id uuid.UUID, in CheckoutInput) (VisitaRegistro, error) {
	if err := perms.Require(ctx, PermVisitar); err != nil {
		return VisitaRegistro{}, err
	}
	f := apperr.Fields{}
	if in.Resultado == "sem_pedido" && strings.TrimSpace(in.MotivoSemPedido) == "" {
		f.Add("motivo_sem_pedido", "Informe por que não houve pedido.")
	}
	if in.ProximaVisita != nil {
		dataValida(f, "proxima_visita", *in.ProximaVisita)
	}
	if err := f.Err(); err != nil {
		return VisitaRegistro{}, err
	}
	out, _, err := idempotencia.Criar(ctx, s.db, func(tx pgx.Tx) (VisitaRegistro, error) {
		vend, _, err := vendedorDoPrincipal(ctx, tx)
		if err != nil {
			return VisitaRegistro{}, err
		}
		var dono uuid.UUID
		var checkin time.Time
		var feito *time.Time
		var antes string
		switch err := tx.QueryRow(ctx, `SELECT vendedor_id, checkin_em, checkout_em, resultado FROM visitas WHERE id = $1 FOR UPDATE`, id).Scan(&dono, &checkin, &feito, &antes); err {
		case nil:
		case pgx.ErrNoRows:
			return VisitaRegistro{}, apperr.NotFound("Visita")
		default:
			return VisitaRegistro{}, err
		}
		if dono != vend {
			return VisitaRegistro{}, apperr.NotFound("Visita")
		}
		if feito != nil {
			return scanVisita(tx.QueryRow(ctx, `SELECT `+visitaCols+` `+visitaFrom+` WHERE v.id = $1`, id))
		}
		cfg, err := s.lerConfig(ctx, tx)
		if err != nil {
			return VisitaRegistro{}, err
		}
		fim := in.CheckoutEm.UTC()
		if agora := s.agora(); fim.After(agora.Add(5 * time.Minute)) {
			fim = agora.UTC()
		}
		var prox any
		if in.ProximaVisita != nil {
			prox = *in.ProximaVisita
		}
		motivo := ""
		if in.Resultado == "sem_pedido" {
			motivo = strings.TrimSpace(in.MotivoSemPedido)
		}
		if _, err := tx.Exec(ctx, `UPDATE visitas SET resultado = $2, motivo_sem_pedido = $3, nota = $4, proxima_visita = $5, aguarda_pedido = false WHERE id = $1`,
			id, in.Resultado, motivo, strings.TrimSpace(in.Nota), prox); err != nil {
			return VisitaRegistro{}, err
		}
		if err := concluirVisita(ctx, tx, cfg, id, checkin, fim, in.PedidoID); err != nil {
			return VisitaRegistro{}, err
		}
		acao := "checkout"
		if antes == "sem_checkout" { // sincronia tardia do aparelho que ficou sem sinal: vale o check-out e some o «Sem check-out»
			acao = "checkout_tardio"
		}
		if err := audit.Log(ctx, tx, "visita", id, acao, map[string]any{"resultado": in.Resultado}); err != nil {
			return VisitaRegistro{}, err
		}
		return scanVisita(tx.QueryRow(ctx, `SELECT `+visitaCols+` `+visitaFrom+` WHERE v.id = $1`, id))
	})
	return out, err
}

// ---------- Cliente 360 ----------

// clienteDoVendedor: quem não tem rotas.ver nem rotas.editar só enxerga cliente da própria carteira ou que já está em rota sua
// (montada pelo gestor). Outro cliente responde como se não existisse.
func clienteDoVendedor(ctx context.Context, tx pgx.Tx, cliente uuid.UUID, soCarteira bool) error {
	ok, err := clienteVisivel(ctx, tx, cliente, soCarteira)
	if err != nil {
		return err
	}
	if !ok {
		return apperr.NotFound("Cliente")
	}
	return nil
}

// clienteVisivel diz se o cliente é da carteira (ou, sem soCarteira, está em rota) do vendedor; erro só para falha de verdade.
func clienteVisivel(ctx context.Context, tx pgx.Tx, cliente uuid.UUID, soCarteira bool) (bool, error) {
	pred, err := acesso.Escopo(ctx, tx, acesso.DomCarteiraCRM, acesso.OpVer)
	if err != nil {
		return false, err
	}
	if !pred.Restrito() {
		return true, nil
	}
	// o corte vale a própria carteira e, no escopo «equipe», a dos subordinados; sem funcionário ligado a resposta é a de sempre (403)
	vendedores := pred.Funcionarios()
	if len(vendedores) == 0 {
		_, _, err := vendedorDoPrincipal(ctx, tx)
		return false, err
	}
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pessoas p WHERE p.id = $1 AND p.papel = 'cliente' AND p.deleted_at IS NULL AND p.vendedor_id = ANY($2))
		OR (NOT $3::boolean AND EXISTS (SELECT 1 FROM rotas_visita_paradas pa JOIN rotas_visita r ON r.id = pa.rota_id WHERE pa.pessoa_id = $1 AND r.vendedor_id = ANY($2) AND r.cancelada_em IS NULL))`,
		cliente, vendedores, soCarteira).Scan(&ok); err != nil {
		return false, err
	}
	return ok, nil
}

func (s *Service) Cliente360(ctx context.Context, cliente uuid.UUID) (Cliente360, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermVer+"|"+PermEditar); err != nil {
		return Cliente360{}, err
	}
	var out Cliente360
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		if err = clienteDoVendedor(ctx, tx, cliente, false); err != nil {
			return err
		}
		if out, err = s.cliente360(ctx, tx, cliente); err != nil {
			return err
		}
		return preencherRepetir(ctx, tx, []*Cliente360{&out})
	})
	return out, err
}

func linkWhatsApp(celular, telefone string) string {
	// o celular manda quando preenchido (mesmo inválido), como na regra «celular, senão telefone»
	if br.Digits(celular) == "" {
		celular = telefone
	}
	if n := br.NumeroWhatsApp(celular); n != "" {
		return "https://wa.me/" + n
	}
	return ""
}

func (s *Service) cliente360(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Cliente360, error) {
	hoje := br.DataEm(s.agora())
	out := Cliente360{ClienteID: id, Alertas: []Alerta360{}, TitulosVencidos: []Titulo360{}, NaoLevou: []ItemNaoLevou{}, UltimasCompras: []Compra360{}, Oportunidades: []Oport360{}, GeradoEm: s.agora().UTC(), TotalVencido: "0.00"}
	var nasc *time.Time
	var email, tel, cel, resp, obs string
	err := tx.QueryRow(ctx, `SELECT p.nome, coalesce(p.responsavel, ''), coalesce(p.email, ''), coalesce(p.telefone, ''), coalesce(p.celular, ''), p.data_nascimento, coalesce(p.observacoes, ''), coalesce(fr.frequencia, '')
		FROM pessoas p LEFT JOIN cliente_visita_frequencia fr ON fr.pessoa_id = p.id WHERE p.id = $1 AND p.papel = 'cliente' AND p.deleted_at IS NULL`, id).
		Scan(&out.Nome, &resp, &email, &tel, &cel, &nasc, &obs, &out.Frequencia)
	if err == pgx.ErrNoRows {
		return out, apperr.NotFound("Cliente")
	}
	if err != nil {
		return out, err
	}
	out.Responsavel, out.Email, out.NotasFixas = resp, email, obs
	out.Telefone = cel
	if out.Telefone == "" {
		out.Telefone = tel
	}
	out.WhatsAppURL = linkWhatsApp(cel, tel)

	// compras: as datas distintas de venda (mais recentes primeiro)
	rows, err := tx.Query(ctx, `SELECT DISTINCT data_venda::text FROM pedidos WHERE cliente_id = $1 AND etapa = 'venda' AND deleted_at IS NULL AND data_venda IS NOT NULL ORDER BY 1 DESC LIMIT 40`, id)
	if err != nil {
		return out, err
	}
	datas, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return out, err
	}
	if len(datas) > 0 {
		out.UltimaCompra = &datas[0]
		n := diasEntre(hoje, datas[0])
		out.DiasSemCompra = &n
		var janela []time.Time
		for _, d := range datas {
			if diasEntre(hoje, d) <= historicoDias {
				janela = append(janela, dataDe(d))
			}
		}
		if len(janela) >= 3 {
			c := int(ciclo.Media(ciclo.IntervalosDias(janela)))
			out.CicloMedioDias = &c
		}
	}
	if out.DiasSemCompra != nil {
		d := *out.DiasSemCompra
		switch {
		case out.CicloMedioDias != nil && d >= *out.CicloMedioDias*3/2 && d >= *out.CicloMedioDias+7:
			out.Alertas = append(out.Alertas, Alerta360{"sem_compra", "warn", fmt.Sprintf("Sem comprar há %d dias. Frequência habitual: a cada %d dias. Verifique o motivo.", d, *out.CicloMedioDias)})
		case out.CicloMedioDias == nil && d >= 45:
			out.Alertas = append(out.Alertas, Alerta360{"sem_compra", "warn", fmt.Sprintf("Sem comprar há %d dias. Verifique o motivo.", d)})
		}
	}
	if nasc != nil {
		h := dataDe(hoje)
		prox := time.Date(h.Year(), nasc.Month(), nasc.Day(), 0, 0, 0, 0, time.UTC)
		if prox.Before(h) {
			prox = prox.AddDate(1, 0, 0)
		}
		// PERM-17: o aviso traz o dia e o mês do nascimento
		if dias := int(prox.Sub(h).Hours() / 24); dias <= 7 && !acesso.Restrito(ctx, acesso.ClassePessoal) {
			quando := fmt.Sprintf("em %d dias", dias)
			switch dias {
			case 0:
				quando = "hoje"
			case 1:
				quando = "amanhã"
			}
			out.Alertas = append(out.Alertas, Alerta360{"aniversario", "info", fmt.Sprintf("Aniversário %s (%s). Envie um cumprimento.", quando, nasc.Format("02/01"))})
		}
	}

	// títulos vencidos (das lojas que a pessoa enxerga)
	lojas, restrito, err := perms.Restrito(ctx, tx)
	if err != nil {
		return out, err
	}
	var filtroLojas any
	if restrito {
		filtroLojas = lojas
	}
	trows, err := tx.Query(ctx, `SELECT coalesce(nullif(l.descricao, ''), 'Título ' || l.numero), l.vencimento::text, greatest(l.valor + l.juros - l.desconto - l.valor_pago, 0), ($2::date - l.vencimento)::int
		FROM lancamentos l JOIN situacoes_financeiro sf ON sf.id = l.situacao_id
		WHERE l.pessoa_id = $1 AND l.tipo = 'receber' AND l.deleted_at IS NULL AND l.cancelado_em IS NULL AND NOT sf.quitado AND l.vencimento < $2::date
		  AND ($3::uuid[] IS NULL OR l.loja_id = ANY($3)) ORDER BY l.vencimento LIMIT 20`, id, hoje, filtroLojas)
	if err != nil {
		return out, err
	}
	// PERM-17: quem não vê o crédito não recebe os títulos, o total nem o aviso
	semCredito := acesso.Restrito(ctx, acesso.ClasseCredito)
	total := decimal.Zero
	for trows.Next() {
		var t Titulo360
		var v decimal.Decimal
		if err := trows.Scan(&t.Descricao, &t.Vencimento, &v, &t.DiasAtraso); err != nil {
			trows.Close()
			return out, err
		}
		t.Valor = v.StringFixed(2)
		total = total.Add(v)
		out.TitulosVencidos = append(out.TitulosVencidos, t)
	}
	trows.Close()
	if err := trows.Err(); err != nil {
		return out, err
	}
	out.TotalVencido = total.StringFixed(2)
	if semCredito {
		out.TitulosVencidos, out.TotalVencido = []Titulo360{}, ""
	}
	if n := len(out.TitulosVencidos); n > 0 {
		t := "título vencido"
		if n > 1 {
			t = "títulos vencidos"
		}
		out.Alertas = append(out.Alertas, Alerta360{"titulos_vencidos", "danger", fmt.Sprintf("%d %s, %s no total. O mais antigo está vencido há %d dias.", n, t, br.Reais(total), out.TitulosVencidos[0].DiasAtraso)})
	}

	// crédito
	cr, err := cadastros.CreditoDoCliente(ctx, tx, id, nil)
	if err != nil {
		return out, err
	}
	usado := cr.EmUso.Add(cr.Comprometido)
	out.Credito.EmUso = usado.StringFixed(2)
	zero, err := cadastros.LimiteZeroVale(ctx, tx, cr)
	if err != nil {
		return out, err
	}
	if zero {
		cr.Limite = &decimal.Zero
	}
	if cr.Limite != nil {
		l := cr.Limite.StringFixed(2)
		out.Credito.Limite = &l
		disp := cr.Limite.Sub(usado)
		if disp.IsNegative() {
			disp = decimal.Zero
		}
		d := disp.StringFixed(2)
		out.Credito.Disponivel = &d
		if cr.Limite.IsPositive() { // limite zero não tem percentual
			pct := int(usado.Div(*cr.Limite).Mul(decimal.NewFromInt(100)).Round(0).IntPart())
			out.Credito.UsoPct = &pct
		}
		if disp.IsZero() && !semCredito {
			out.Alertas = append(out.Alertas, Alerta360{"credito_esgotado", "warn", "Limite de crédito esgotado. Novos pedidos seguem a regra da empresa."})
		}
	}

	// costuma levar e não levou
	nrows, err := tx.Query(ctx, `WITH ped AS (SELECT id, data_venda FROM pedidos WHERE cliente_id = $1 AND etapa = 'venda' AND deleted_at IS NULL AND data_venda >= $2::date - $3::int
				AND `+vendas.PedidoNaoCanceladoSQL("pedidos")+`),
			ult AS (SELECT id FROM pedidos WHERE cliente_id = $1 AND etapa = 'venda' AND deleted_at IS NULL AND `+vendas.PedidoNaoCanceladoSQL("pedidos")+`
				ORDER BY data_venda DESC, created_at DESC LIMIT 1)
		SELECT pi.item_id, i.nome, coalesce(max(pi.unidade), ''), count(DISTINCT pi.pedido_id)::int, round(avg(pi.quantidade), 1)::text, max(p.data_venda)::text, coalesce(i.pai_id, i.id), avg(pi.quantidade), i.possui_composicao AND NOT i.estoque_proprio_kit, `+anexo.FotoItem("i.id", "i.pai_id")+`
		FROM pedido_itens pi JOIN ped p ON p.id = pi.pedido_id JOIN itens i ON i.id = pi.item_id
		WHERE pi.item_id IS NOT NULL AND i.ativo
		GROUP BY pi.item_id, i.nome, i.pai_id, i.id
		HAVING count(DISTINCT pi.pedido_id) >= 2
		   AND NOT EXISTS (SELECT 1 FROM pedido_itens z WHERE z.pedido_id = (SELECT id FROM ult) AND z.item_id = pi.item_id)
		ORDER BY count(DISTINCT pi.pedido_id) DESC, max(p.data_venda) DESC, i.nome LIMIT 5`, id, hoje, naoLevouDias)
	if err != nil {
		return out, err
	}
	for nrows.Next() {
		var x ItemNaoLevou
		var media decimal.Decimal
		if err := nrows.Scan(&x.ItemID, &x.Nome, &x.Unidade, &x.Vezes, &x.QtdMedia, &x.UltimaVez, &x.PaiID, &media, &x.KitSemEstoque, &x.FotoID); err != nil {
			nrows.Close()
			return out, err
		}
		x.Quantidade = qtdTxt(arredondaQtd(media)) // VU-18: «Pôr N», a mesma conta da sugestão
		out.NaoLevou = append(out.NaoLevou, x)
	}
	nrows.Close()
	if err := nrows.Err(); err != nil {
		return out, err
	}

	// últimas compras
	crows, err := tx.Query(ctx, `SELECT pd.id, coalesce(pd.numero_venda, 0), pd.data_venda::text, pd.total::text, (SELECT count(*) FROM pedido_itens z WHERE z.pedido_id = pd.id)::int
		FROM pedidos pd WHERE pd.cliente_id = $1 AND pd.etapa = 'venda' AND pd.deleted_at IS NULL AND pd.data_venda IS NOT NULL ORDER BY pd.data_venda DESC, pd.created_at DESC LIMIT 3`, id)
	if err != nil {
		return out, err
	}
	for crows.Next() {
		var c Compra360
		c.Linhas = []vendas.LinhaRepetir{}
		if err := crows.Scan(&c.PedidoID, &c.Numero, &c.Data, &c.Total, &c.Itens); err != nil {
			crows.Close()
			return out, err
		}
		out.UltimasCompras = append(out.UltimasCompras, c)
	}
	crows.Close()
	if err := crows.Err(); err != nil {
		return out, err
	}

	// última visita
	var uv UltimaVisita360
	var dur *int
	switch err := tx.QueryRow(ctx, `SELECT v.id, v.dia::text, f.nome, v.resultado, v.motivo_sem_pedido, v.duracao_s, v.nota FROM visitas v JOIN funcionarios f ON f.id = v.vendedor_id
		WHERE v.pessoa_id = $1 ORDER BY v.checkin_em DESC LIMIT 1`, id).Scan(&uv.VisitaID, &uv.Data, &uv.Vendedor, &uv.Resultado, &uv.Motivo, &dur, &uv.Nota); err {
	case nil:
		if dur != nil {
			m := (*dur + 30) / 60
			uv.DuracaoMin = &m
		}
		out.UltimaVisita = &uv
	case pgx.ErrNoRows:
	default:
		return out, err
	}

	// CRM de campo, fase 3: oportunidades abertas, última execução no ponto de venda e os alertas delas
	crm, err := crmDosClientes(ctx, tx, hoje, []uuid.UUID{id})
	if err != nil {
		return out, err
	}
	if c := crm[id]; c != nil {
		out.Oportunidades, out.UltimaExecucao = c.Oport, c.Ultima
		out.Alertas = append(out.Alertas, c.Alertas...)
	}
	return out, nil
}

// Tetos do que vai para o celular para repetir pedido: por compra (acima disso se monta pelo catálogo ou se refaz no computador) e no total
// de uma resposta (a rota baixada leva até 40 clientes com 3 compras cada, e cada linha confere saldo). Dentro do total entram primeiro as
// compras mais novas de cada cliente.
const (
	maxLinhasRepetir      = 200
	maxLinhasRepetirTotal = 2000
)

// preencherRepetir põe em cada «última compra» as linhas que dá para repetir hoje (VU-21), em uma consulta só para todos os clientes.
// Só vai para quem pode criar pedido: é a única coisa que se faz com elas.
func preencherRepetir(ctx context.Context, tx pgx.Tx, clientes []*Cliente360) error {
	if !perms.Has(ctx, "vendas.orcamentos.criar") {
		return nil
	}
	todos := []uuid.UUID{}
	for _, c := range clientes {
		for _, p := range c.UltimasCompras {
			todos = append(todos, p.PedidoID)
		}
	}
	lojas, restrito, err := perms.Restrito(ctx, tx)
	if err != nil {
		return err
	}
	var filtroLojas any
	if restrito {
		filtroLojas = lojas
	}
	// o pedido que não se repete (cancelado ou de outra loja) conta zero: nunca é «grande demais»
	rows, err := tx.Query(ctx, `SELECT pi.pedido_id, count(*) FROM pedido_itens pi JOIN pedidos p ON p.id = pi.pedido_id
		WHERE pi.pedido_id = ANY($1) AND ($2::uuid[] IS NULL OR p.loja_id = ANY($2)) AND `+vendas.PedidoNaoCanceladoSQL("p")+`
		GROUP BY pi.pedido_id`, todos, filtroLojas)
	if err != nil {
		return err
	}
	tamanho := map[uuid.UUID]int{}
	var id uuid.UUID
	var n int
	if _, err := pgx.ForEachRow(rows, []any{&id, &n}, func() error { tamanho[id] = n; return nil }); err != nil {
		return err
	}
	ids, total := []uuid.UUID{}, 0
	for i, mais := 0, true; mais; i++ {
		mais = false
		for _, c := range clientes {
			if i >= len(c.UltimasCompras) {
				continue
			}
			mais = true
			p := &c.UltimasCompras[i]
			switch n := tamanho[p.PedidoID]; {
			case n > maxLinhasRepetir:
				p.LinhasOmitidas = "grande"
			case total+n > maxLinhasRepetirTotal:
				p.LinhasOmitidas = "rota"
			default:
				total += n
				ids = append(ids, p.PedidoID)
			}
		}
	}
	linhas, err := vendas.LinhasParaRepetir(ctx, tx, ids)
	if err != nil {
		return err
	}
	for _, c := range clientes {
		for i := range c.UltimasCompras {
			// a opcional que o cliente não aceitou não foi comprada
			for _, l := range linhas[c.UltimasCompras[i].PedidoID] {
				if !l.NaoAceita {
					c.UltimasCompras[i].Linhas = append(c.UltimasCompras[i].Linhas, l)
				}
			}
		}
	}
	return nil
}

// clientes360Do monta o Cliente 360 das paradas dos dois primeiros dias, para o aparelho abrir sem sinal.
func (s *Service) clientes360Do(ctx context.Context, tx pgx.Tx, dias []DiaCampo) ([]Cliente360, error) {
	out := []Cliente360{}
	visto := map[uuid.UUID]bool{}
	for i, d := range dias {
		if i >= 2 {
			break
		}
		for _, p := range d.Paradas {
			if visto[p.ClienteID] || len(out) >= 40 {
				continue
			}
			visto[p.ClienteID] = true
			c, err := s.cliente360(ctx, tx, p.ClienteID)
			if err != nil {
				return nil, err
			}
			out = append(out, c)
		}
	}
	ponteiros := make([]*Cliente360, len(out))
	for i := range out {
		ponteiros[i] = &out[i]
	}
	return out, preencherRepetir(ctx, tx, ponteiros)
}

// ---------- Positivação e cobertura ----------

func (s *Service) periodoPositivacao(fl FiltroPositivacao) (de, ate string, vend *uuid.UUID, err error) {
	f := apperr.Fields{}
	ate = br.DataEm(s.agora())
	if fl.Ate != "" {
		ate = fl.Ate
	}
	de = fmtData(dataDe(ate).AddDate(0, 0, -30))
	if fl.De != "" {
		de = fl.De
	}
	dataValida(f, "de", de)
	dataValida(f, "ate", ate)
	if de > ate {
		f.Add("de", "A data inicial é posterior à final.")
	}
	if fl.VendedorID != "" {
		id, e := uuid.Parse(fl.VendedorID)
		if e != nil {
			f.Add("vendedor_id", "Vendedor inválido.")
		}
		vend = &id
	}
	return de, ate, vend, f.Err()
}

// vendedorDaPositivacao: quem não tem rotas.ver só enxerga a própria carteira.
func vendedorDaPositivacao(ctx context.Context, tx pgx.Tx, pedido *uuid.UUID) (*uuid.UUID, error) {
	if gestorCRM(ctx, tx) {
		return pedido, nil
	}
	if err := perms.Require(ctx, PermVisitar); err != nil {
		return nil, err
	}
	own, _, err := vendedorDoPrincipal(ctx, tx)
	if err != nil {
		return nil, err
	}
	if pedido != nil && *pedido != own {
		return nil, apperr.Forbidden("Você tem acesso apenas à sua carteira.")
	}
	return &own, nil
}

func pct(a, b int) int {
	if b == 0 {
		return 0
	}
	return int(math.Round(float64(a) * 100 / float64(b)))
}

// carteiraPositivacaoSQL: a carteira (cart), a última compra (comp) e a última visita (vis) de cada cliente no período, para a
// positivação e os clientes não cobertos. $1 vendedor (ou nulo), $2 e $3 o período, $4 e $5 a restrição de lojas de perms.Restrito.
const carteiraPositivacaoSQL = `WITH cart AS (SELECT p.id, p.nome, p.vendedor_id FROM pessoas p WHERE p.papel = 'cliente' AND p.deleted_at IS NULL AND p.ativo AND p.vendedor_id IS NOT NULL AND ($1::uuid IS NULL OR p.vendedor_id = $1)),
		comp AS (SELECT cliente_id, max(data_venda) u, bool_or(data_venda BETWEEN $2::date AND $3::date) no_periodo FROM pedidos WHERE etapa = 'venda' AND deleted_at IS NULL AND (NOT $4::boolean OR loja_id = ANY($5)) AND cliente_id IN (SELECT id FROM cart) GROUP BY cliente_id),
		vis AS (SELECT pessoa_id, max(dia) u, bool_or(dia BETWEEN $2::date AND $3::date) no_periodo FROM visitas WHERE resultado NOT IN ('em_andamento', 'sem_checkout') AND (NOT $4::boolean OR loja_id = ANY($5)) AND pessoa_id IN (SELECT id FROM cart) GROUP BY pessoa_id)`

func (s *Service) Positivacao(ctx context.Context, fl FiltroPositivacao) (ResumoPositivacao, error) {
	de, ate, vend, err := s.periodoPositivacao(fl)
	if err != nil {
		return ResumoPositivacao{}, err
	}
	out := ResumoPositivacao{De: de, Ate: ate, Vendedores: []PositivacaoVendedor{}}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if vend, err = vendedorDaPositivacao(ctx, tx, vend); err != nil {
			return err
		}
		cfg, err := s.lerConfig(ctx, tx)
		if err != nil {
			return err
		}
		out.VisitaCurtaMin = cfg.VisitaCurtaMin
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, carteiraPositivacaoSQL+`
			SELECT f.id, f.nome, count(*)::int, count(*) FILTER (WHERE comp.no_periodo)::int, count(*) FILTER (WHERE vis.no_periodo)::int,
				count(*) FILTER (WHERE vis.u IS NULL OR vis.u < $3::date - $6::int)::int, count(*) FILTER (WHERE comp.u IS NULL OR comp.u < $3::date - $7::int)::int,
				(SELECT count(*) FROM visitas v WHERE v.vendedor_id = f.id AND v.curta AND v.dia BETWEEN $2::date AND $3::date AND (NOT $4::boolean OR v.loja_id = ANY($5)))::int,
				(SELECT count(*) FROM visitas v WHERE v.vendedor_id = f.id AND v.resultado = 'sem_checkout' AND v.dia BETWEEN $2::date AND $3::date AND (NOT $4::boolean OR v.loja_id = ANY($5)))::int
			FROM cart JOIN funcionarios f ON f.id = cart.vendedor_id LEFT JOIN comp ON comp.cliente_id = cart.id LEFT JOIN vis ON vis.pessoa_id = cart.id
			GROUP BY f.id, f.nome ORDER BY lower(f.nome)`, vend, de, ate, restrito, lojas, fl.SemVisitaDias, fl.SemCompraDias)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v PositivacaoVendedor
			if err := rows.Scan(&v.Vendedor.ID, &v.Vendedor.Nome, &v.Carteira, &v.Positivados, &v.Visitados, &v.SemVisita, &v.SemCompra, &v.VisitasCurtas, &v.SemCheckout); err != nil {
				return err
			}
			v.PositivadosPct, v.VisitadosPct = pct(v.Positivados, v.Carteira), pct(v.Visitados, v.Carteira)
			out.Vendedores = append(out.Vendedores, v)
			out.Equipe.Carteira += v.Carteira
			out.Equipe.Positivados += v.Positivados
			out.Equipe.Visitados += v.Visitados
			out.Equipe.SemVisita += v.SemVisita
			out.Equipe.SemCompra += v.SemCompra
			out.Equipe.VisitasCurtas += v.VisitasCurtas
			out.Equipe.SemCheckout += v.SemCheckout
		}
		out.Equipe.PositivadosPct, out.Equipe.VisitadosPct = pct(out.Equipe.Positivados, out.Equipe.Carteira), pct(out.Equipe.Visitados, out.Equipe.Carteira)
		out.Equipe.Vendedor = IDNome{Nome: "Equipe"}
		return rows.Err()
	})
	return out, err
}

func (s *Service) ClientesNaoCobertos(ctx context.Context, fl FiltroNaoCobertos) (PaginaNaoCobertos, error) {
	de, ate, vend, err := s.periodoPositivacao(fl.FiltroPositivacao)
	if err != nil {
		return PaginaNaoCobertos{}, err
	}
	jan := db.NovaJanela(fl.Page, fl.PerPage, 50, 200)
	out := PaginaNaoCobertos{Items: []ClienteNaoCoberto{}, Page: jan.Page, PerPage: jan.Per}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if vend, err = vendedorDaPositivacao(ctx, tx, vend); err != nil {
			return err
		}
		lojas, restrito, err := perms.Restrito(ctx, tx)
		if err != nil {
			return err
		}
		limite, argsJ := jan.SQLParam(9)
		rows, err := tx.Query(ctx, carteiraPositivacaoSQL+`,
				lista AS (SELECT cart.id, cart.nome, f.id fid, f.nome fnome, coalesce(fr.frequencia, '') freq, comp.u::text uc, vis.u::text uv, coalesce(comp.no_periodo, false) pos, coalesce(vis.no_periodo, false) vst,
					($3::date - comp.u)::int dsc, ($3::date - vis.u)::int dsv
					FROM cart JOIN funcionarios f ON f.id = cart.vendedor_id LEFT JOIN comp ON comp.cliente_id = cart.id LEFT JOIN vis ON vis.pessoa_id = cart.id
					LEFT JOIN cliente_visita_frequencia fr ON fr.pessoa_id = cart.id)
			SELECT id, nome, fid, fnome, freq, dsc, dsv, uc, uv, pos, vst, count(*) OVER ()::int FROM lista
			WHERE CASE $6::text WHEN 'sem_visita' THEN dsv IS NULL OR dsv > $7::int WHEN 'sem_compra' THEN dsc IS NULL OR dsc > $8::int ELSE NOT pos AND NOT vst END
			ORDER BY coalesce(dsc, 99999) DESC, lower(nome)`+limite,
			append([]any{vend, de, ate, restrito, lojas, fl.Situacao, fl.SemVisitaDias, fl.SemCompraDias}, argsJ...)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c ClienteNaoCoberto
			if err := rows.Scan(&c.ClienteID, &c.Nome, &c.Vendedor.ID, &c.Vendedor.Nome, &c.Frequencia, &c.DiasSemCompra, &c.DiasSemVisita, &c.UltimaCompra, &c.UltimaVisita, &c.Positivado, &c.Visitado, &out.Total); err != nil {
				return err
			}
			out.Items = append(out.Items, c)
		}
		return rows.Err()
	})
	return out, err
}
