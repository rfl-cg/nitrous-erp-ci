// Package painel entrega o Painel (dashboard): catálogo de widgets, layouts salvos por usuário e o motor que calcula os
// dados dos widgets. Os widgets só chamam serviços e consultas que já existem (relatórios, financeiro, vendas, itens),
// para os números serem os mesmos das telas de origem.
package painel

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"nitrous/api/internal/agenda"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/texto"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/estoque"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/token"
	"nitrous/api/internal/relatorios"
)

const (
	cacheMax        = 2000
	maxWidgetsDados = 40
	paralelismo     = 4 // D-10: no máximo 4 widgets ao mesmo tempo por requisição (o pool do banco é compartilhado)
	tempoWidget     = 25 * time.Second
	permTodasVendas = "vendas.comissoes.todos"
)

type Service struct {
	db         *db.DB
	rel        *relatorios.Service
	fin        *financeiro.Service
	ite        *itens.Service
	est        *estoque.Service
	agenda     *agenda.Service // widget «Agenda de hoje» (AG-06); nil: o widget vem vazio
	cacheMu    sync.Mutex
	cache      map[string]entradaCache
	agora      func() time.Time
	ttl        time.Duration // 0 = sem cache (o padrão: o painel mostra o que acabou de ser gravado)
	execucoes  int64         // widgets calculados de fato (os testes conferem o cache)
	execucoesM sync.Mutex
	hoje       func() time.Time // o dia de Brasília dos aniversariantes; os testes trocam com DefinirHoje
}

type entradaCache struct {
	expira time.Time
	res    PainelResultado
}

func NewService(d *db.DB, rel *relatorios.Service, fin *financeiro.Service, ite *itens.Service, est *estoque.Service) *Service {
	return &Service{db: d, rel: rel, fin: fin, ite: ite, est: est, cache: map[string]entradaCache{}, agora: time.Now, hoje: hoje}
}

// DefinirHoje troca o dia que o widget de aniversariantes vê (só os testes usam, para cobrir a virada do ano).
func (s *Service) DefinirHoje(f func() time.Time) { s.hoje = f }

// ComAgenda liga o widget «Agenda de hoje» ao serviço da Agenda.
func (s *Service) ComAgenda(a *agenda.Service) *Service {
	s.agenda = a
	return s
}

// ComCache liga um cache em memória por processo com a validade informada. Desligado por padrão: o painel precisa
// mostrar na hora o que acabou de ser gravado (uma venda feita agora), e sem cache o custo medido é baixo.
func (s *Service) ComCache(ttl time.Duration) *Service {
	s.ttl = ttl
	return s
}

// Execucoes devolve quantos widgets foram calculados (fora do cache). Serve aos testes.
func (s *Service) Execucoes() int64 {
	s.execucoesM.Lock()
	defer s.execucoesM.Unlock()
	return s.execucoes
}

type PainelWidgetPedido struct {
	UID    string            `json:"uid" minLength:"1" maxLength:"40" doc:"Identificador que volta na resposta"`
	Tipo   string            `json:"tipo" doc:"Tipo do catálogo"`
	Opcoes map[string]string `json:"opcoes,omitempty" required:"false" doc:"Opções do widget (período próprio, métrica, top N…)"`
}

type PainelDadosEntrada struct {
	De       string               `json:"de,omitempty" required:"false" doc:"Início do período (AAAA-MM-DD). Padrão: o mês atual"`
	Ate      string               `json:"ate,omitempty" required:"false" doc:"Fim do período (AAAA-MM-DD)"`
	Comparar string               `json:"comparar,omitempty" required:"false" enum:"nenhum,anterior,ano_passado," doc:"Comparação global; cada widget pode sobrescrever"`
	Lojas    []string             `json:"lojas,omitempty" maxItems:"200" required:"false" doc:"Lojas. Vazio: todas a que a pessoa tem acesso"`
	Widgets  []PainelWidgetPedido `json:"widgets" maxItems:"40"`
}

type PainelPeriodo struct {
	De  string `json:"de"`
	Ate string `json:"ate"`
}

type PainelResultado struct {
	Status     string         `json:"status" enum:"ok,proibido,erro"`
	Mensagem   string         `json:"mensagem,omitempty"`
	Escopo     string         `json:"escopo,omitempty" enum:"proprio," doc:"«proprio»: apenas as vendas do próprio usuário"`
	Periodo    *PainelPeriodo `json:"periodo,omitempty"`
	Comparacao *PainelPeriodo `json:"comparacao,omitempty"`
	Dados      any            `json:"dados,omitempty" doc:"Formato conforme o catálogo (kpi, serie, ranking, funil, fluxo, lista, cadastros, atalhos, metas, implantacao)"`
}

// contexto é o que um widget recebe: filtros globais já resolvidos, opções e escopo do usuário.
type contexto struct {
	ctx         context.Context
	def         *widgetDef
	de, ate     string
	cmpDe       string // vazio = sem comparação
	cmpAte      string
	lojas       []uuid.UUID
	filtrar     bool
	opc         map[string]string
	funcionario *uuid.UUID // funcionário ligado ao usuário
	proprio     bool       // só as vendas do próprio usuário (widgets de venda)
	todos       bool       // vendas.comissoes.todos: vê todos os vendedores
	verCustos   bool
}

func (c *contexto) esc() *financeiro.EscopoLojas {
	return &financeiro.EscopoLojas{IDs: c.lojas, Filtrar: c.filtrar}
}

// vendedor é o filtro de vendedor dos widgets de venda ("" = todos).
func (c *contexto) vendedor() string {
	if c.proprio && c.funcionario != nil {
		return c.funcionario.String()
	}
	return ""
}

// resumosAtivos diz se os widgets de venda leem o resumo por dia (D-10). O resumo é da empresa inteira e não guarda quem lançou o pedido:
// para quem tem o escopo de registro das vendas restrito (PERM-05), os totais saem dos pedidos, filtrados pelo escopo.
func (c *contexto) resumosAtivos(tx pgx.Tx) (bool, error) {
	ativo, err := db.ResumosAtivos(c.ctx, tx)
	if err != nil || !ativo {
		return false, err
	}
	pred, err := acesso.Escopo(c.ctx, tx, acesso.DomVendas, acesso.OpVer)
	return !pred.Restrito(), err
}

func (c *contexto) opt(k, padrao string) string {
	if v := c.opc[k]; v != "" {
		return v
	}
	return padrao
}

func dataValida(v string) bool {
	_, ok := br.DataISO(v)
	return ok
}

func hoje() time.Time {
	t := br.HojeData()
	return t
}

func mesAtual() (string, string) {
	h := hoje()
	ini := br.InicioMesEm(h, time.UTC)
	return ini.Format("2006-01-02"), br.FimMes(ini).Format("2006-01-02")
}

// comparacao calcula o período de comparação no servidor (o MCP dá o mesmo resultado que a tela).
func comparacao(modo, de, ate string) (string, string) { return relatorios.Comparacao(modo, de, ate) }

// maxDiasPeriodo limita o período do painel e o de cada widget (5 anos): sem teto, um período de milênios geraria
// milhões de pontos de série por widget.
const maxDiasPeriodo = 366 * 5

func periodoLongo(de, ate string) bool {
	return parseData(ate).Sub(parseData(de)).Hours()/24 > maxDiasPeriodo
}

func parseData(s string) time.Time {
	t, _ := br.DataISO(s)
	return t
}

// Dados calcula os widgets pedidos. A falha de um não derruba os outros.
func (s *Service) Dados(ctx context.Context, in PainelDadosEntrada) (map[string]PainelResultado, error) {
	p, err := perms.Principal(ctx)
	if err != nil {
		return nil, err
	}
	f := apperr.Fields{}
	if !texto.CabeLista(f, "lojas", len(in.Lojas), texto.MaxLojas, "A lista de lojas") {
		return nil, f.Err()
	}
	de, ate := in.De, in.Ate
	if de != "" && !dataValida(de) {
		f.Add("de", br.MsgDataFormato)
	}
	if ate != "" && !dataValida(ate) {
		f.Add("ate", br.MsgDataFormato)
	}
	if len(in.Widgets) > maxWidgetsDados {
		f.Add("widgets", fmt.Sprintf("Solicite no máximo %d widgets por vez.", maxWidgetsDados))
	}
	if de == "" && ate == "" {
		de, ate = mesAtual()
	} else if de == "" {
		de = ate
	} else if ate == "" {
		ate = de
	}
	if de > ate {
		f.Add("ate", "A data final não pode ser anterior à inicial.")
	} else if dataValida(de) && dataValida(ate) && periodoLongo(de, ate) {
		f.Add("ate", "O período máximo do painel é de 5 anos.")
	}
	vistos := map[string]bool{}
	for i, w := range in.Widgets {
		campo := fmt.Sprintf("widgets[%d]", i)
		if w.UID == "" {
			f.Add(campo+".uid", "Informe o identificador.")
		} else if vistos[w.UID] {
			f.Add(campo+".uid", "Identificador repetido.")
		}
		vistos[w.UID] = true
		if d, ok := porTipo[w.Tipo]; ok {
			d.validarOpcoes(campo+".opcoes", w.Opcoes, f)
		}
	}
	if err := f.Err(); err != nil {
		return nil, err
	}

	// lojas e vínculo do usuário com um funcionário: uma transação para todos os widgets
	var lojas []uuid.UUID
	var filtrar bool
	var func_ *uuid.UUID
	var comissoesRestritas bool
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if lojas, filtrar, err = resolverLojas(ctx, tx, in.Lojas); err != nil {
			return err
		}
		id, ok, err := acesso.FuncionarioDoPrincipal(ctx, tx)
		if err != nil {
			return err
		}
		if ok {
			func_ = &id
		}
		// PERM-06: a empresa que liga o escopo «comissões» e deixa a pessoa em «só os meus» (mesmo com vendas.comissoes.todos) também
		// restringe os widgets de comissão por vendedor. Sem regra o corte é o da permissão, como sempre.
		pred, err := acesso.Escopo(ctx, tx, acesso.DomComissoes, acesso.OpVer)
		comissoesRestritas = pred.Restrito()
		return err
	})
	if err != nil {
		return nil, err
	}
	proprio := !perms.Has(ctx, permTodasVendas)
	verCustos := perms.PodeVerCustos(ctx)
	permsKey := permissoesKey(p)

	out := make(map[string]PainelResultado, len(in.Widgets))
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, paralelismo)
	for _, w := range in.Widgets {
		d, ok := porTipo[w.Tipo]
		if !ok {
			mu.Lock() // os widgets anteriores ainda escrevem em out
			out[w.UID] = PainelResultado{Status: "erro", Mensagem: "Este widget não existe mais."}
			mu.Unlock()
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		jobs.Go(ctx, "painel: widget", func() {
			defer wg.Done()
			defer func() { <-sem }()
			c := &contexto{ctx: ctx, def: d, de: de, ate: ate, lojas: lojas, filtrar: filtrar, opc: w.Opcoes, funcionario: func_, proprio: d.Vendas && proprio, todos: !proprio && !comissoesRestritas, verCustos: verCustos}
			if c.opc == nil {
				c.opc = map[string]string{}
			}
			modo := in.Comparar
			if d.Periodo {
				if v := c.opc["de"]; v != "" {
					c.de = v
					c.ate = c.opt("ate", v)
				} else if v := c.opc["ate"]; v != "" {
					c.de, c.ate = v, v
				}
				if v := c.opc["comparar"]; v != "" && v != "herdar" {
					modo = v
				}
				c.cmpDe, c.cmpAte = comparacao(modo, c.de, c.ate)
			}
			res := s.calcular(c, p, permsKey)
			mu.Lock()
			out[w.UID] = res
			mu.Unlock()
		}, "tipo_detalhe", d.Tipo)
	}
	wg.Wait()
	return out, nil
}

func permissoesKey(p authctx.Principal) string {
	ps := slices.Clone(p.Perms)
	sort.Strings(ps)
	return p.Tipo + "|" + strings.Join(ps, ",")
}

func (s *Service) calcular(c *contexto, p authctx.Principal, permsKey string) (res PainelResultado) {
	d := c.def
	if f := d.faltante(c.ctx); f != "" {
		return PainelResultado{Status: "proibido", Mensagem: "Você não tem permissão para ver este widget."}
	}
	chave := s.chaveCache(c, p, permsKey)
	if d.Tipo != "atalhos" && s.ttl > 0 {
		if r, ok := s.doCache(chave); ok {
			return r
		}
	}
	defer jobs.Proteger(c.ctx, "painel: widget falhou", func(any) {
		res = PainelResultado{Status: "erro", Mensagem: "Não foi possível carregar este widget."}
	}, "tipo_detalhe", d.Tipo)
	ctx, cancel := context.WithTimeout(c.ctx, tempoWidget)
	defer cancel()
	c.ctx = ctx
	res = PainelResultado{Status: "ok"}
	if d.Periodo {
		res.Periodo = &PainelPeriodo{De: c.de, Ate: c.ate}
		if c.cmpDe != "" {
			res.Comparacao = &PainelPeriodo{De: c.cmpDe, Ate: c.cmpAte}
		}
	}
	if c.proprio {
		res.Escopo = "proprio"
		if c.funcionario == nil && p.Tipo == "chave_api" {
			// SEG-17: a chave de leitura não vê vendas de todos e não carrega o usuário; zero com status ok seria lido como «sem vendas».
			return PainelResultado{Status: "proibido", Mensagem: "o criador da chave não está vinculado a um funcionário: não há vendas a exibir; use a tela ou uma sessão OAuth"}
		}
		if c.funcionario == nil {
			res.Mensagem = "Seu usuário não está vinculado a um funcionário: não há vendas suas a exibir."
			if d.Tipo == "metas" {
				res.Mensagem = "Para ver as metas de todos os vendedores, a pessoa precisa da permissão «Ver comissões de todos». Sem ela, o widget mostra apenas as metas do próprio funcionário, e seu usuário não está vinculado a um."
			}
			res.Dados = vazio(d.Formato)
			return res
		}
	}
	s.execucoesM.Lock()
	s.execucoes++
	s.execucoesM.Unlock()
	dados, err := d.Run(s, c)
	if err != nil {
		if e, ok := apperr.As(err); ok {
			switch e.Kind {
			case apperr.KindForbidden:
				return PainelResultado{Status: "proibido", Mensagem: "Você não tem permissão para ver este widget."}
			case apperr.KindInvalid, apperr.KindNotFound, apperr.KindConflict:
				return PainelResultado{Status: "erro", Mensagem: e.Msg}
			}
		}
		slog.ErrorContext(ctx, "painel: widget falhou", "tipo_detalhe", d.Tipo, "erro", err)
		return PainelResultado{Status: "erro", Mensagem: "Não foi possível carregar este widget."}
	}
	res.Dados = dados
	if d.Tipo != "atalhos" && s.ttl > 0 {
		s.guardar(chave, res)
	}
	return res
}

// chaveCache: empresa, conjunto de permissões, escopo do usuário (só quando o dado depende dele), lojas, período,
// widget e opções. A permissão entra para nunca servir dado de quem pode mais a quem pode menos.
func (s *Service) chaveCache(c *contexto, p authctx.Principal, permsKey string) string {
	usuario := ""
	// PERM-05: com o motor de acesso fora do modo compatível, o escopo de registro faz duas pessoas com as mesmas permissões verem coisas
	// diferentes; o cache deixa de ser dividido entre elas (a empresa que não mexeu continua dividindo).
	if c.proprio || c.def.Usuario || p.AcessoModos != nil {
		usuario = p.DonoID().String()
		if c.funcionario != nil {
			usuario += "/" + c.funcionario.String() // o vínculo com o funcionário muda o que o usuário vê
		}
	}
	lojas := make([]string, len(c.lojas))
	for i, l := range c.lojas {
		lojas[i] = l.String()
	}
	sort.Strings(lojas)
	opc, _ := json.Marshal(c.opc) // json ordena as chaves do mapa
	b := fmt.Sprintf("%s|%s|%s|%t|%s|%v|%s|%s|%s|%s|%s|%s|%t", p.TenantID, permsKey, usuario, c.filtrar, strings.Join(lojas, ","), c.proprio, c.de, c.ate, c.cmpDe, c.cmpAte, c.def.Tipo, opc, c.verCustos)
	return token.HashHex(b)
}

func (s *Service) doCache(chave string) (PainelResultado, bool) {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	e, ok := s.cache[chave]
	if !ok || !s.agora().Before(e.expira) {
		delete(s.cache, chave)
		return PainelResultado{}, false
	}
	return e.res, true
}

func (s *Service) guardar(chave string, r PainelResultado) {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	if len(s.cache) >= cacheMax {
		agora := s.agora()
		for k, e := range s.cache {
			if !agora.Before(e.expira) {
				delete(s.cache, k)
			}
		}
		if len(s.cache) >= cacheMax {
			s.cache = map[string]entradaCache{}
		}
	}
	s.cache[chave] = entradaCache{expira: s.agora().Add(s.ttl), res: r}
}

// resolverLojas confere as lojas pedidas contra as do usuário. Vazio = todas as permitidas.
func resolverLojas(ctx context.Context, tx pgx.Tx, pedidas []string) ([]uuid.UUID, bool, error) {
	if len(pedidas) == 0 {
		return perms.Restrito(ctx, tx)
	}
	f := apperr.Fields{}
	var ids []uuid.UUID
	for i, v := range pedidas {
		id, err := uuid.Parse(v)
		if err != nil {
			f.Add(fmt.Sprintf("lojas[%d]", i), "Id inválido.")
			continue
		}
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if err := f.Err(); err != nil {
		return nil, false, err
	}
	for _, id := range ids {
		if err := perms.RequireLoja(ctx, tx, id); err != nil {
			return nil, false, err
		}
	}
	// DUP-67b: ids já vêm sem repetidos, então «todos os distintos» é o mesmo que a lista inteira de antes
	todas, err := db.ExistemTodos(ctx, tx, db.Lojas, ids)
	if err != nil {
		return nil, false, err
	}
	if !todas {
		return nil, false, apperr.Invalid(map[string]string{"lojas": "Loja inexistente."})
	}
	return ids, true, nil
}

// Catalogo lista todos os widgets; os que a pessoa não pode ver vêm com liberado=false e a permissão que falta.
func (s *Service) Catalogo(ctx context.Context) ([]PainelWidgetInfo, error) {
	if _, err := perms.Principal(ctx); err != nil {
		return nil, err
	}
	out := make([]PainelWidgetInfo, 0, len(listaCatalogo))
	for _, d := range listaCatalogo {
		out = append(out, d.info(ctx))
	}
	return out, nil
}

// AvancarRelogioParaTeste adianta o relógio do cache (só os testes usam).
func (s *Service) AvancarRelogioParaTeste(d time.Duration) {
	s.cacheMu.Lock()
	defer s.cacheMu.Unlock()
	antes := s.agora
	s.agora = func() time.Time { return antes().Add(d) }
}
