package entregas

// ENT-05: o acompanhamento do dia para o gestor. Mostra as cargas do dia com o andamento de cada uma (feitas, pendentes, não entregues),
// a chegada prevista contra a real e a linha do tempo de cada parada. Só usa o que o entregador já registrou (saída, «cheguei», entrega,
// falha): não há rastreamento contínuo. Também cuida dos avisos ao cliente («saiu para entrega» e «entregue») pela fila da mensageria.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// ComMensageria liga os avisos ao cliente. Sem ele (ou com o aviso desligado na empresa) nada é enfileirado.
func (s *Service) ComMensageria(m *mensageria.Service) *Service {
	s.mensagens = m
	return s
}

// ---------- Tipos ----------

type FiltroAcompanhamento struct {
	Dia    string `query:"dia" doc:"AAAA-MM-DD (fuso de Brasília). Padrão: hoje"`
	LojaID string `query:"loja_id" doc:"Padrão: loja atual"`
}

type EventoParadaAcomp struct {
	Tipo   string    `json:"tipo" enum:"prevista,chegou,entregue,nao_entregue,adiada"`
	Rotulo string    `json:"rotulo"`
	Em     time.Time `json:"em"`
	Real   bool      `json:"real" doc:"Falso: é a chegada prevista pela rota (ainda não aconteceu)"`
}

type ParadaAcompanhamento struct {
	ID          uuid.UUID           `json:"id"`
	PedidoID    uuid.UUID           `json:"pedido_id"`
	NumeroVenda int64               `json:"numero_venda"`
	Ordem       int                 `json:"ordem"`
	Status      string              `json:"status" enum:"pendente,chegou,entregue,nao_entregue,adiada"`
	ClienteNome string              `json:"cliente_nome"`
	Endereco    string              `json:"endereco" sensivel:"contato"`
	Lat         *float64            `json:"lat" doc:"Ponto no mapa: o da rota, o da entrega ou o ponto salvo da porta, nesta ordem"`
	Lng         *float64            `json:"lng"`
	PrevistaEm  *time.Time          `json:"prevista_em" doc:"Chegada prevista pela rota otimizada"`
	EtaAtualEm  *time.Time          `json:"eta_atual_em" doc:"Chegada prevista corrigida pelo atraso (ou adiantamento) das paradas já realizadas. Só nas paradas em aberto"`
	ChegouEm    *time.Time          `json:"chegou_em"`
	ConcluidaEm *time.Time          `json:"concluida_em"`
	Motivo      string              `json:"motivo"`
	Eventos     []EventoParadaAcomp `json:"eventos" doc:"Linha do tempo da parada, da mais antiga para a mais nova"`
}

type ProgressoCarga struct {
	Total        int `json:"total"`
	Entregues    int `json:"entregues"`
	NaoEntregues int `json:"nao_entregues"`
	NoLocal      int `json:"no_local" doc:"O entregador já chegou e ainda não concluiu"`
	Adiadas      int `json:"adiadas"`
	Pendentes    int `json:"pendentes" doc:"Ainda por fazer: a entregar, no local ou adiadas"`
	Percentual   int `json:"percentual" doc:"Paradas concluídas (entregues ou não entregues) sobre o total, de 0 a 100"`
}

type CargaAcompanhamento struct {
	ID             uuid.UUID              `json:"id"`
	Numero         int64                  `json:"numero"`
	Status         string                 `json:"status" enum:"separando,pronta,em_rota,concluida,cancelada"`
	LojaNome       string                 `json:"loja_nome"`
	EntregadorNome string                 `json:"entregador_nome"`
	SaiuEm         *time.Time             `json:"saiu_em"`
	ConcluidaEm    *time.Time             `json:"concluida_em"`
	UltimoEventoEm *time.Time             `json:"ultimo_evento_em" doc:"A última saída, chegada ou conclusão registrada pelo entregador"`
	AtrasoMin      *int                   `json:"atraso_min" doc:"Minutos de atraso (positivo) ou adiantamento (negativo) da última parada realizada em relação à rota prevista. Vazio: sem rota otimizada ou nenhuma parada realizada"`
	PrevisaoFimEm  *time.Time             `json:"previsao_fim_em" doc:"Chegada prevista da última parada em aberto, já corrigida pelo atraso"`
	RotaKm         *float64               `json:"rota_km"`
	RotaMin        *int                   `json:"rota_min"`
	OrigemLat      *float64               `json:"origem_lat"`
	OrigemLng      *float64               `json:"origem_lng"`
	Progresso      ProgressoCarga         `json:"progresso"`
	Paradas        []ParadaAcompanhamento `json:"paradas"`
}

type ResumoAcompanhamento struct {
	Cargas       int `json:"cargas"`
	NaRua        int `json:"na_rua"`
	Concluidas   int `json:"concluidas"`
	Paradas      int `json:"paradas"`
	Entregues    int `json:"entregues"`
	NaoEntregues int `json:"nao_entregues"`
	Pendentes    int `json:"pendentes"`
	Atrasadas    int `json:"atrasadas" doc:"Cargas com 15 minutos ou mais de atraso"`
}

type Acompanhamento struct {
	Dia          string                `json:"dia"`
	AtualizadoEm time.Time             `json:"atualizado_em"`
	Resumo       ResumoAcompanhamento  `json:"resumo"`
	Cargas       []CargaAcompanhamento `json:"cargas"`
	TilesURL     string                `json:"tiles_url"`
	PMTilesURL   string                `json:"pmtiles_url"`
	Atribuicao   string                `json:"atribuicao"`
}

// ---------- Contas (puras, testáveis) ----------

func concluida(status string) bool { return status == ParadaEntregue || status == ParadaNaoEntregue }

// calcularProgresso conta as paradas por situação. O percentual conta entregues e não entregues como feitas.
func calcularProgresso(status []string) ProgressoCarga {
	p := ProgressoCarga{Total: len(status)}
	for _, s := range status {
		switch s {
		case ParadaEntregue:
			p.Entregues++
		case ParadaNaoEntregue:
			p.NaoEntregues++
		case ParadaChegou:
			p.NoLocal++
			p.Pendentes++
		case ParadaAdiada:
			p.Adiadas++
			p.Pendentes++
		default:
			p.Pendentes++
		}
	}
	if p.Total > 0 {
		p.Percentual = (p.Entregues + p.NaoEntregues) * 100 / p.Total
	}
	return p
}

type paradaTempo struct {
	status   string
	etaMin   *int
	chegouEm *time.Time
	feitaEm  *time.Time
}

// calcularAtraso compara a última parada já alcançada (a de maior ordem, com chegada prevista) com a rota: minutos de atraso (positivo)
// ou adiantamento (negativo). Usa a chegada do entregador e, se ele não apertou «cheguei», a conclusão. Sem saída, sem rota ou sem
// parada alcançada, devolve nil.
func calcularAtraso(saiuEm *time.Time, ps []paradaTempo) *int {
	if saiuEm == nil {
		return nil
	}
	var atraso *int
	for _, p := range ps { // ps já vem na ordem da rota; vale a última parada alcançada
		if p.etaMin == nil {
			continue
		}
		real := p.chegouEm
		if real == nil {
			real = p.feitaEm
		}
		if real == nil {
			continue
		}
		prevista := saiuEm.Add(time.Duration(*p.etaMin) * time.Minute)
		d := int(real.Sub(prevista).Round(time.Minute) / time.Minute)
		atraso = &d
	}
	return atraso
}

// linhaDoTempo monta os eventos da parada: a chegada prevista, a chegada real e o desfecho.
func linhaDoTempo(status string, prevista, chegouEm, concluidaEm *time.Time) []EventoParadaAcomp {
	ev := []EventoParadaAcomp{}
	if prevista != nil {
		ev = append(ev, EventoParadaAcomp{Tipo: "prevista", Rotulo: "Chegada prevista", Em: *prevista})
	}
	if chegouEm != nil {
		ev = append(ev, EventoParadaAcomp{Tipo: "chegou", Rotulo: "Entregador chegou", Em: *chegouEm, Real: true})
	}
	if concluidaEm != nil {
		switch status {
		case ParadaEntregue:
			ev = append(ev, EventoParadaAcomp{Tipo: "entregue", Rotulo: "Entregue", Em: *concluidaEm, Real: true})
		case ParadaNaoEntregue:
			ev = append(ev, EventoParadaAcomp{Tipo: "nao_entregue", Rotulo: "Não entregue", Em: *concluidaEm, Real: true})
		case ParadaAdiada:
			ev = append(ev, EventoParadaAcomp{Tipo: "adiada", Rotulo: "Adiada", Em: *concluidaEm, Real: true})
		}
	}
	sort.SliceStable(ev, func(i, j int) bool { return ev[i].Em.Before(ev[j].Em) })
	return ev
}

func maxTempo(ts ...*time.Time) *time.Time {
	var m *time.Time
	for _, t := range ts {
		if t != nil && (m == nil || t.After(*m)) {
			m = t
		}
	}
	return m
}

const atrasoAlerta = 15

// ---------- Leitura ----------

// Acompanhamento devolve as cargas do dia (menos as canceladas) com o andamento. Hoje, inclui também toda carga que ainda está na rua,
// mesmo que tenha sido montada ontem.
func (s *Service) Acompanhamento(ctx context.Context, f FiltroAcompanhamento) (Acompanhamento, error) {
	if err := perms.Require(ctx, "vendas.entregas.ver"); err != nil {
		return Acompanhamento{}, err
	}
	hojeBR := time.Now().In(br.Local()).Format("2006-01-02")
	dia := strings.TrimSpace(f.Dia)
	if dia == "" {
		dia = hojeBR
	}
	if _, ok := br.DataISO(dia); !ok {
		return Acompanhamento{}, apperr.Invalid(map[string]string{"dia": br.MsgDataCurta})
	}
	out := Acompanhamento{Dia: dia, AtualizadoEm: time.Now().UTC(), Cargas: []CargaAcompanhamento{}}
	if s.mapas != nil {
		out.TilesURL, out.Atribuicao = s.mapas.DadosDoMapa()
		out.PMTilesURL = s.mapas.PMTilesDoMapa()
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		ids, filtrar, err := perms.FiltroLojas(ctx, tx, f.LojaID)
		if err != nil {
			return err
		}
		ps := db.NovasCondicoes().ComArgs(dia, dia == hojeBR)
		w := `e.status <> 'cancelada' AND (` + cargaDoDiaSQL("$1") + ` OR ($2 AND e.status = 'em_rota'))`
		if filtrar {
			w += " AND e.loja_id = ANY(" + ps.Param(ids) + ")"
		}
		pred, err := acesso.Escopo(ctx, tx, acesso.DomEntregas, acesso.OpVer)
		if err != nil {
			return err
		}
		if cond := pred.SQL("e", ps.Param); cond != "" {
			w += " AND " + cond
		}
		// x:ok sql: where/cond montado só com fragmentos literais e placeholders $n (valores em args)
		rows, err := tx.Query(ctx, `SELECT e.id, e.numero, e.status, l.nome, coalesce(fu.nome, ''), e.saiu_em, e.concluida_em, e.rota_km::float8, e.rota_min, e.origem_lat, e.origem_lng
			FROM entregas e JOIN lojas l ON l.id = e.loja_id LEFT JOIN funcionarios fu ON fu.id = e.entregador_id WHERE `+w+` ORDER BY (e.status = 'em_rota') DESC, e.numero`, ps.Args...)
		if err != nil {
			return err
		}
		pos := map[uuid.UUID]int{}
		var cargaIDs []uuid.UUID
		for rows.Next() {
			var c CargaAcompanhamento
			if err := rows.Scan(&c.ID, &c.Numero, &c.Status, &c.LojaNome, &c.EntregadorNome, &c.SaiuEm, &c.ConcluidaEm, &c.RotaKm, &c.RotaMin, &c.OrigemLat, &c.OrigemLng); err != nil {
				rows.Close()
				return err
			}
			c.Paradas = []ParadaAcompanhamento{}
			pos[c.ID] = len(out.Cargas)
			cargaIDs = append(cargaIDs, c.ID)
			out.Cargas = append(out.Cargas, c)
		}
		rows.Close()
		if err := rows.Err(); err != nil || len(cargaIDs) == 0 {
			return err
		}
		prows, err := tx.Query(ctx, `SELECT pa.entrega_id, pa.id, pa.pedido_id, coalesce(p.numero_venda, 0), pa.ordem, pa.status, coalesce(c.razao_social, c.nome, ''),
				p.endereco_entrega, coalesce(en.logradouro, ''), coalesce(en.numero, ''), coalesce(en.bairro, ''), coalesce(en.cidade, ''), coalesce(en.uf, ''),
				pa.chegou_em, pa.concluida_em, pa.motivo, pa.eta_min, coalesce(pa.rota_lat, pa.lat, po.lat), coalesce(pa.rota_lng, pa.lng, po.lng)
			FROM entrega_paradas pa JOIN pedidos p ON p.id = pa.pedido_id LEFT JOIN pessoas c ON c.id = p.cliente_id
			`+lateralEnderecoCadastro+`
			LEFT JOIN entrega_portas po ON po.pessoa_id = p.cliente_id
			WHERE pa.entrega_id = ANY($1) ORDER BY pa.entrega_id, pa.ordem`, cargaIDs)
		if err != nil {
			return err
		}
		tempos := map[uuid.UUID][]paradaTempo{}
		for prows.Next() {
			var entregaID uuid.UUID
			var p ParadaAcompanhamento
			var endJSON []byte
			var lg, nu, ba, ci, uf string
			var eta *int
			if err := prows.Scan(&entregaID, &p.ID, &p.PedidoID, &p.NumeroVenda, &p.Ordem, &p.Status, &p.ClienteNome, &endJSON, &lg, &nu, &ba, &ci, &uf,
				&p.ChegouEm, &p.ConcluidaEm, &p.Motivo, &eta, &p.Lat, &p.Lng); err != nil {
				prows.Close()
				return err
			}
			end, _ := enderecoDaParada(endJSON, enderecoParada{Logradouro: lg, Numero: nu, Bairro: ba, Cidade: ci, UF: uf})
			p.Endereco = montarEndereco(end.Logradouro, end.Numero, end.Bairro, end.Cidade, end.UF)
			c := &out.Cargas[pos[entregaID]]
			if c.SaiuEm != nil && eta != nil {
				t := c.SaiuEm.Add(time.Duration(*eta) * time.Minute)
				p.PrevistaEm = &t
			}
			tempos[entregaID] = append(tempos[entregaID], paradaTempo{status: p.Status, etaMin: eta, chegouEm: p.ChegouEm, feitaEm: p.ConcluidaEm})
			c.Paradas = append(c.Paradas, p)
		}
		prows.Close()
		return prows.Err()
	})
	if err != nil {
		return Acompanhamento{}, err
	}
	for i := range out.Cargas {
		c := &out.Cargas[i]
		status := make([]string, len(c.Paradas))
		tempos := make([]paradaTempo, len(c.Paradas))
		ultimo := maxTempo(c.SaiuEm, c.ConcluidaEm)
		for j := range c.Paradas {
			p := &c.Paradas[j]
			status[j] = p.Status
			var eta *int
			if p.PrevistaEm != nil && c.SaiuEm != nil {
				m := int(p.PrevistaEm.Sub(*c.SaiuEm) / time.Minute)
				eta = &m
			}
			tempos[j] = paradaTempo{status: p.Status, etaMin: eta, chegouEm: p.ChegouEm, feitaEm: p.ConcluidaEm}
			ultimo = maxTempo(ultimo, p.ChegouEm, p.ConcluidaEm)
		}
		c.UltimoEventoEm = ultimo
		c.Progresso = calcularProgresso(status)
		c.AtrasoMin = calcularAtraso(c.SaiuEm, tempos)
		for j := range c.Paradas {
			p := &c.Paradas[j]
			if p.PrevistaEm != nil && !concluida(p.Status) {
				t := *p.PrevistaEm
				if c.AtrasoMin != nil {
					t = t.Add(time.Duration(*c.AtrasoMin) * time.Minute)
				}
				p.EtaAtualEm = &t
				c.PrevisaoFimEm = maxTempo(c.PrevisaoFimEm, &t)
			}
			p.Eventos = linhaDoTempo(p.Status, p.PrevistaEm, p.ChegouEm, p.ConcluidaEm)
		}
		r := &out.Resumo
		r.Cargas++
		switch c.Status {
		case StatusEmRota:
			r.NaRua++
		case StatusConcluida:
			r.Concluidas++
		}
		r.Paradas += c.Progresso.Total
		r.Entregues += c.Progresso.Entregues
		r.NaoEntregues += c.Progresso.NaoEntregues
		r.Pendentes += c.Progresso.Pendentes
		if c.AtrasoMin != nil && *c.AtrasoMin >= atrasoAlerta && c.Status == StatusEmRota {
			r.Atrasadas++
		}
	}
	return out, nil
}

// ---------- Avisos ao cliente ----------

const (
	textoAvisoSaida    = "Olá, [nome_cliente]. O seu pedido nº [numero_venda] da [nome_empresa] saiu para entrega com [entregador].[previsao]"
	textoAvisoEntregue = "Olá, [nome_cliente]. O seu pedido nº [numero_venda] da [nome_empresa] foi entregue. Agradecemos a preferência."
)

type AvisosEntrega struct {
	SaidaAtivo     bool   `json:"saida_ativo" doc:"Avisar o cliente por WhatsApp quando a carga sai para entrega. Desativado por padrão"`
	SaidaTexto     string `json:"saida_texto" doc:"Texto do aviso de saída. Vazio: o texto padrão"`
	EntregueAtivo  bool   `json:"entregue_ativo" doc:"Avisar o cliente por WhatsApp quando a entrega é feita. Desativado por padrão"`
	EntregueTexto  string `json:"entregue_texto" doc:"Texto do aviso de entrega feita. Vazio: o texto padrão"`
	PadraoSaida    string `json:"padrao_saida"`
	PadraoEntregue string `json:"padrao_entregue"`
	Variaveis      string `json:"variaveis" doc:"Tags aceitas nos textos"`
}

type AvisosEntregaInput struct {
	SaidaAtivo    bool   `json:"saida_ativo" doc:"Avisar o cliente por WhatsApp quando a carga sai para entrega"`
	SaidaTexto    string `json:"saida_texto" maxLength:"1000" doc:"Texto do aviso de saída. Vazio: o texto padrão"`
	EntregueAtivo bool   `json:"entregue_ativo" doc:"Avisar o cliente por WhatsApp quando a entrega é feita"`
	EntregueTexto string `json:"entregue_texto" maxLength:"1000" doc:"Texto do aviso de entrega feita. Vazio: o texto padrão"`
}

const variaveisAviso = "[nome_cliente], [nome_empresa], [numero_venda], [entregador], [previsao]"

func (s *Service) ObterAvisos(ctx context.Context) (AvisosEntrega, error) {
	if err := perms.Require(ctx, "vendas.entregas.ver"); err != nil {
		return AvisosEntrega{}, err
	}
	out := AvisosEntrega{PadraoSaida: textoAvisoSaida, PadraoEntregue: textoAvisoEntregue, Variaveis: variaveisAviso}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT aviso_saida_ativo, aviso_saida_texto, aviso_entregue_ativo, aviso_entregue_texto FROM entrega_config`).
			Scan(&out.SaidaAtivo, &out.SaidaTexto, &out.EntregueAtivo, &out.EntregueTexto)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	})
	return out, err
}

func (s *Service) SalvarAvisos(ctx context.Context, in AvisosEntregaInput) (AvisosEntrega, error) {
	if err := perms.Require(ctx, "vendas.auxiliares.editar|vendas.entregas.avisos"); err != nil {
		return AvisosEntrega{}, err
	}
	in.SaidaTexto, in.EntregueTexto = strings.TrimSpace(in.SaidaTexto), strings.TrimSpace(in.EntregueTexto)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO entrega_config (tenant_id, aviso_saida_ativo, aviso_saida_texto, aviso_entregue_ativo, aviso_entregue_texto)
			VALUES (app_tenant(), $1, $2, $3, $4)
			ON CONFLICT (tenant_id) DO UPDATE SET aviso_saida_ativo = EXCLUDED.aviso_saida_ativo, aviso_saida_texto = EXCLUDED.aviso_saida_texto,
				aviso_entregue_ativo = EXCLUDED.aviso_entregue_ativo, aviso_entregue_texto = EXCLUDED.aviso_entregue_texto, updated_at = now()`,
			in.SaidaAtivo, in.SaidaTexto, in.EntregueAtivo, in.EntregueTexto); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "entrega_config", uuid.Nil, "avisos", map[string]any{"saida": in.SaidaAtivo, "entregue": in.EntregueAtivo})
	})
	if err != nil {
		return AvisosEntrega{}, err
	}
	return s.ObterAvisos(ctx)
}

// preencherAviso troca as tags numa passada só, em ordem fixa: o que veio dentro de um valor (um cliente chamado «[entregador]») nunca é expandido.
func preencherAviso(t string, vars map[string]string) string {
	return strings.TrimSpace(texto.PreencherTags(t, vars))
}

type avisoAlvo struct {
	paradaID uuid.UUID
	telefone string
	vars     map[string]string
}

// avisosPendentes lê a configuração e as paradas a avisar. Devolve nil quando o aviso está desligado.
func (s *Service) avisosPendentes(ctx context.Context, entregaID uuid.UUID, paradaID *uuid.UUID, saida bool) (texto string, alvos []avisoAlvo, ok bool) {
	if s.mensagens == nil {
		return "", nil, true
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var ativo bool
		var tpl string
		col := `aviso_entregue_ativo, aviso_entregue_texto`
		if saida {
			col = `aviso_saida_ativo, aviso_saida_texto`
		}
		if err := tx.QueryRow(ctx, `SELECT `+col+` FROM entrega_config`).Scan(&ativo, &tpl); err != nil || !ativo {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			return err
		}
		if strings.TrimSpace(tpl) == "" {
			tpl = textoAvisoEntregue
			if saida {
				tpl = textoAvisoSaida
			}
		}
		texto = tpl
		var empresa, entregador string
		var saiu *time.Time
		if err := tx.QueryRow(ctx, `SELECT (SELECT nome FROM tenants), coalesce(fu.nome, ''), e.saiu_em FROM entregas e LEFT JOIN funcionarios fu ON fu.id = e.entregador_id WHERE e.id = $1`, entregaID).
			Scan(&empresa, &entregador, &saiu); err != nil {
			return err
		}
		filtro, args := ``, []any{entregaID}
		if paradaID != nil {
			filtro, args = ` AND pa.id = $2`, append(args, *paradaID)
		}
		if saida {
			filtro += ` AND pa.status IN ('pendente', 'chegou', 'adiada')`
		} else {
			filtro += ` AND pa.status = 'entregue'`
		}
		rows, err := tx.Query(ctx, `SELECT pa.id, coalesce(p.numero_venda, 0), coalesce(c.nome, c.razao_social, ''), `+br.SQLCelularOuTelefone("c.celular", "c.telefone")+`, pa.eta_min
			FROM entrega_paradas pa JOIN pedidos p ON p.id = pa.pedido_id LEFT JOIN pessoas c ON c.id = p.cliente_id WHERE pa.entrega_id = $1`+filtro+` ORDER BY pa.ordem`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a avisoAlvo
			var nv int64
			var nome string
			var eta *int
			if err := rows.Scan(&a.paradaID, &nv, &nome, &a.telefone, &eta); err != nil {
				return err
			}
			previsao := ""
			if saida && saiu != nil && eta != nil {
				previsao = " Previsão de chegada: por volta das " + saiu.Add(time.Duration(*eta)*time.Minute).In(br.Local()).Format("15:04") + "."
			}
			a.vars = map[string]string{"nome_cliente": nome, "nome_empresa": empresa, "numero_venda": fmt.Sprint(nv), "entregador": entregador, "previsao": previsao}
			if strings.TrimSpace(a.telefone) != "" {
				alvos = append(alvos, a)
			}
		}
		return rows.Err()
	})
	if err != nil {
		slog.WarnContext(ctx, "entregas: não leu os avisos ao cliente", "entrega", entregaID, "err", err)
		return "", nil, false
	}
	return texto, alvos, true
}

var vagasAvisos = make(chan struct{}, 4) // no máximo 4 cargas enfileirando avisos ao mesmo tempo

const prazoAvisos = 30 * time.Second

// enfileirarAvisosDepois enfileira o aviso de saída em segundo plano (carga grande não atrasa a resposta do entregador). Dá no máximo 30 s
// (esperar a vaga conta). A marca `aviso_saida_pendente`, gravada na saída, só é limpa quando deu certo: o resto o acompanhamento retoma.
func (s *Service) enfileirarAvisosDepois(ctx context.Context, entregaID uuid.UUID) {
	if s.mensagens == nil {
		return
	}
	jobs.Go(ctx, "entregas: avisos de saída", func() {
		bg, cancela := context.WithTimeout(context.WithoutCancel(ctx), prazoAvisos)
		defer cancela()
		select {
		case vagasAvisos <- struct{}{}:
			defer func() { <-vagasAvisos }()
		case <-bg.Done():
			slog.WarnContext(ctx, "entregas: aviso de saída sem vaga a tempo; o acompanhamento tenta novamente", "entrega", entregaID)
			return
		}
		s.avisarSaida(bg, entregaID)
	}, "entrega", entregaID)
}

// avisarSaida enfileira o aviso de saída e, se deu certo, limpa a marca de pendência.
func (s *Service) avisarSaida(ctx context.Context, entregaID uuid.UUID) {
	if !s.enfileirarAvisos(ctx, entregaID, nil, true) {
		return
	}
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE entregas SET aviso_saida_pendente = false WHERE id = $1`, entregaID)
		return err
	}); err != nil {
		slog.WarnContext(ctx, "entregas: não limpou a marca do aviso de saída", "entrega", entregaID, "err", err)
	}
}

// intervaloRetomada é de quanto em quanto tempo o job procura avisos de saída que não terminaram.
const intervaloRetomada = time.Minute

// IniciarRetomadas liga o job que retoma os avisos de saída perdidos (motor comum platform/jobs), sem depender de ninguém abrir a tela.
func (s *Service) IniciarRetomadas(ctx context.Context) <-chan struct{} {
	return jobs.Iniciar(ctx, intervaloRetomada, "entregas: retomar avisos de saída", func(c context.Context) error { return s.RetomarAvisos(c, time.Now()) })
}

// RetomarAvisos processa as empresas com aviso pendente. O papel nitrous_sys só enxerga os ids (função SECURITY DEFINER); o resto roda sob RLS.
func (s *Service) RetomarAvisos(ctx context.Context, agora time.Time) error {
	if s.mensagens == nil {
		return nil
	}
	return jobs.PorEmpresa(ctx, s.db.Sys, `SELECT tenant_id FROM app_entregas_avisos_pendentes($1)`, agora, "entregas: retomar avisos de saída", "Avisos de entrega",
		func(c context.Context) error { s.retomarAvisosSaida(c); return nil })
}

// retomarAvisosSaida tenta de novo os avisos de saída que não terminaram (processo caiu, tempo estourou) de uma empresa: cargas que saíram
// há mais de um minuto e menos de um dia, no máximo 3 por rodada. Quem chama é o job, já com a empresa no contexto.
func (s *Service) retomarAvisosSaida(ctx context.Context) {
	if s.mensagens == nil {
		return
	}
	var ids []uuid.UUID
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id FROM entregas WHERE aviso_saida_pendente AND saiu_em < now() - interval '1 minute' AND saiu_em > now() - interval '1 day' ORDER BY saiu_em LIMIT 3`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return rows.Err()
	})
	if err != nil || len(ids) == 0 {
		return
	}
	for _, id := range ids {
		s.enfileirarAvisosDepois(ctx, id)
	}
}

// enfileirarAvisos põe os avisos na fila da mensageria. Uma mensagem por parada e tipo (chave de idempotência): repetir a saída, o reenvio
// da fila offline ou desfazer e entregar de novo não manda de novo. A fila confere o consentimento: sem ele a mensagem fica «bloqueada».
// Falha só vai para o log: nunca desfaz a saída nem a entrega.
func (s *Service) enfileirarAvisos(ctx context.Context, entregaID uuid.UUID, paradaID *uuid.UUID, saida bool) (feito bool) {
	if s.mensagens == nil {
		return true
	}
	texto, alvos, ok := s.avisosPendentes(ctx, entregaID, paradaID, saida)
	if !ok {
		return false
	}
	if len(alvos) == 0 {
		return true
	}
	if ativo, err := s.mensagens.CanalAtivo(ctx, mensageria.CanalWhatsApp); err != nil {
		return false
	} else if !ativo {
		return true
	}
	tipo := "entregue"
	if saida {
		tipo = "saiu"
	}
	feito = true
	for _, a := range alvos {
		id := a.paradaID
		_, err := s.mensagens.Enfileirar(ctx, mensageria.Entrada{Canal: mensageria.CanalWhatsApp, Finalidade: mensageria.FinalidadeCliente, Tipo: mensageria.TipoTexto,
			Destino: a.telefone, Texto: preencherAviso(texto, a.vars), Origem: "entrega_" + tipo, OrigemID: &id, Chave: fmt.Sprintf("entrega:%s:%s:whatsapp", tipo, id)})
		if err != nil && !errors.Is(err, mensageria.ErroCanalInativo) {
			slog.WarnContext(ctx, "entregas: não enfileirou o aviso ao cliente", "parada", id, "tipo_detalhe", tipo, "err", err)
			feito = false
		}
	}
	return feito
}
