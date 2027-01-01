package plataforma

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/jobs"
)

// ---------- Detalhes de «Erros e desempenho» (CD-48): origem, versão, empresas afetadas, issue e pedido de correção ----------
// Tudo aqui complementa a lista de problemas (sentry.go), em rotas próprias: a tela base nunca espera por estas leituras. Cada
// fonte tem o próprio cache («último resultado bom» de guardado); 403 esconde só a coluna daquela fonte. Nada muda a rotina de
// alertas.

const (
	prazoComplementos = 8 * time.Second // quanto a resposta espera pelas leituras; o que passar disso fica para a próxima
	paralelosSentry   = 4
	guardadosSentry   = 300 // teto de entradas de cada cache
	diasDosErros      = 14
	pausaPadraoSentry = time.Minute
	pausaMaximaSentry = 10 * time.Minute
)

const (
	origemAPI       = "api"
	origemInterface = "interface"
	origemTarefas   = "tarefas"
)

type IssueLigada struct {
	Numero   int    `json:"numero"`
	URL      string `json:"url"`
	Situacao string `json:"situacao,omitempty" enum:"nova,em_construcao,em_producao,fechada" doc:"Vazio = não foi possível ler a issue no GitHub"`
}

type ProblemaErro struct {
	ProblemaSentry
	Origem   string       `json:"origem" enum:"api,interface,tarefas"`
	Versao   string       `json:"versao,omitempty" doc:"Versão em que o problema foi visto por último; ausente = não informada"`
	Empresas int          `json:"empresas,omitempty" doc:"Empresas com eventos deste problema; ausente = não informado"`
	Issue    *IssueLigada `json:"issue,omitempty"`

	EmpresasMais   bool       `json:"empresas_mais" doc:"Há mais empresas do que as contadas"`
	VersaoFalhou   bool       `json:"versao_falhou" doc:"A versão não pôde ser lida (diferente de não informada)"`
	EmpresasFalhou bool       `json:"empresas_falhou" doc:"As empresas não puderam ser lidas (diferente de não informadas)"`
	VersaoLidaEm   *time.Time `json:"versao_lida_em,omitempty" doc:"Presente quando a versão é de uma leitura anterior"`
	EmpresasLidaEm *time.Time `json:"empresas_lida_em,omitempty" doc:"Presente quando as empresas são de uma leitura anterior"`

	IssueNaoConsultada bool `json:"issue_nao_consultada" doc:"O vínculo com a issue não foi consultado: a ausência de issue não está confirmada"`
}

type ErrosProblemas struct {
	Configurado       bool           `json:"configurado"`
	Disponivel        bool           `json:"disponivel" doc:"Falso: o Sentry não respondeu; os problemas são os da última leitura"`
	Total             int            `json:"total" doc:"Problemas não resolvidos da origem escolhida"`
	Itens             []ProblemaErro `json:"itens"`
	VersaoVisivel     bool           `json:"versao_visivel" doc:"Falso: o token do Sentry não permite ler a versão"`
	EmpresasVisivel   bool           `json:"empresas_visivel" doc:"Falso: o token do Sentry não permite ler as empresas afetadas"`
	IssuesConfigurado bool           `json:"issues_configurado" doc:"Falso: falta NITROUS_GITHUB_ISSUES_TOKEN no servidor"`
	TarefasIncompleta bool           `json:"tarefas_incompleta" doc:"Verdadeiro: não foi possível separar os problemas de tarefas em segundo plano"`
}

type ErrosPorDia struct {
	Visivel      bool       `json:"visivel" doc:"Falso: sem configuração ou sem permissão no Sentry"`
	Disponivel   bool       `json:"disponivel" doc:"Falso: o Sentry não respondeu a alguma contagem"`
	AtualizadoEm *time.Time `json:"atualizado_em,omitempty" doc:"Quando a contagem mais antiga foi lida"`
	Dias         []string   `json:"dias" doc:"AAAA-MM-DD, no horário de Brasília"`
	API          []int      `json:"api,omitempty" doc:"Ausente = não informado"`
	Interface    []int      `json:"interface,omitempty" doc:"Ausente = não informado"`
}

type ProblemaDetalhe struct {
	ProblemaErro
	VersaoVisivel    bool       `json:"versao_visivel"`
	EmpresasVisivel  bool       `json:"empresas_visivel"`
	EmpresasNomes    []string   `json:"empresas_nomes"`
	EventoDisponivel bool       `json:"evento_disponivel" doc:"Falso: não foi possível ler o último evento"`
	EventoEm         *time.Time `json:"evento_em,omitempty"`
	RequisicaoID     string     `json:"requisicao_id,omitempty"`
	Tarefa           string     `json:"tarefa,omitempty" doc:"Tarefa em segundo plano que registrou o erro"`
}

type ErroCorrecaoEntrada struct {
	Motivo string `json:"motivo" minLength:"10" maxLength:"300" doc:"Fica no registro de auditoria do console"`
}

// ---------- cache ----------

type valoresTag struct {
	valores []string // o visto por último primeiro
	mais    bool
}

type linhaTag struct {
	Value    string    `json:"value"`
	LastSeen time.Time `json:"lastSeen"`
}

type pontoSentry struct {
	dia string
	n   int
}

// contagemPorDia guarda com os pontos o primeiro dia pedido: antes dele nada foi lido.
type contagemPorDia struct {
	desde  string
	pontos []pontoSentry
}

type eventoSentry struct {
	em   time.Time
	tags map[string]string
}

// memoriaErros é o que o Service guarda destas leituras.
type memoriaErros struct {
	mu      sync.Mutex
	vagas   chan struct{}
	pausa   time.Time // o Sentry pediu para esperar (429)
	tags    map[string]*guardado[valoresTag]
	tarefas map[string]*guardado[map[string]bool]
	porDia  map[string]*guardado[contagemPorDia]
	eventos map[string]*guardado[eventoSentry]
}

func guardadoDe[T any](mu *sync.Mutex, m *map[string]*guardado[T], chave string) *guardado[T] {
	mu.Lock()
	defer mu.Unlock()
	g := (*m)[chave]
	if g == nil {
		if *m == nil || len(*m) >= guardadosSentry {
			*m = map[string]*guardado[T]{}
		}
		g = &guardado[T]{}
		(*m)[chave] = g
	}
	return g
}

var idDeProblema = regexp.MustCompile(`^[0-9]{1,20}$`)

func (s *Service) caminhoDoProblema(id string) string {
	return "/api/0/organizations/" + url.PathEscape(s.cfg.SentryOrg) + "/issues/" + id
}

// valoresDaTag lê os valores de uma etiqueta de um problema («tenant_id», «release»). 404 = o problema não tem a etiqueta.
func (s *Service) valoresDaTag(ctx context.Context, id, etiqueta string) (valoresTag, error) {
	if !idDeProblema.MatchString(id) {
		return valoresTag{}, errors.New("problema do Sentry sem identificador")
	}
	var linhas []linhaTag
	h, err := s.sentryExtra(ctx, s.caminhoDoProblema(id)+"/tags/"+etiqueta+"/values/?sort=date", 2<<20, &linhas)
	if semEtiqueta(err) {
		return valoresTag{}, nil
	}
	if err != nil {
		return valoresTag{}, err
	}
	slices.SortStableFunc(linhas, func(a, b linhaTag) int { return b.LastSeen.Compare(a.LastSeen) })
	out := valoresTag{mais: proximaPagina.MatchString(h.Get("Link"))}
	for _, l := range linhas {
		if l.Value != "" {
			out.valores = append(out.valores, l.Value)
		}
	}
	return out, nil
}

// lerTag devolve os valores, quando foram lidos (nil = nunca) e o erro da última tentativa.
func (s *Service) lerTag(ctx context.Context, id, etiqueta string) (valoresTag, *time.Time, error) {
	g := guardadoDe(&s.detalhesErros.mu, &s.detalhesErros.tags, id+"/"+etiqueta)
	v, l, err := g.lerComErro(ctx, s.Now, validadeSentry, "Sentry "+etiqueta, func(c context.Context) (valoresTag, error) {
		return s.valoresDaTag(c, id, etiqueta)
	})
	return v, l.AtualizadoEm, err
}

// empresasDe separa os identificadores de empresa dos demais valores.
func empresasDe(valores []string) (ids []uuid.UUID) {
	for _, v := range valores {
		if id, err := uuid.Parse(v); err == nil && id != uuid.Nil {
			ids = append(ids, id)
		}
	}
	return ids
}

var valorTecnico = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,80}$`)

// tecnico devolve o valor só se tiver cara de identificador; o resto (texto livre) não vai para a tela.
func tecnico(v string) string {
	if !valorTecnico.MatchString(v) {
		return ""
	}
	return v
}

// versaoCurta encurta o código de uma versão (SHA) para a tabela.
func versaoCurta(v string) string {
	if v = tecnico(v); len(v) == 40 && strings.Trim(v, "0123456789abcdef") == "" {
		return v[:7]
	}
	return v
}

// ---------- lista ----------

func (s *Service) problemasLidos(ctx context.Context) (todos []problemaDoProjeto, disponivel bool) {
	disponivel = true
	for _, p := range s.projetosSentry() {
		c := s.lerSentry(ctx, p)
		disponivel = disponivel && c.ok
		for _, i := range c.dados {
			todos = append(todos, problemaDoProjeto{p, i})
		}
	}
	maisNovosPrimeiro(todos)
	return todos, disponivel
}

func origemDe(x problemaDoProjeto, tarefas map[string]bool) string {
	switch {
	case tarefas[x.i.ShortID], x.i.IssueCategory == "cron", strings.HasPrefix(x.i.Title, "Cron failure"):
		return origemTarefas
	case strings.Contains(x.projeto, "web"):
		return origemInterface
	}
	return origemAPI
}

// noPrazo roda as leituras em paralelo e espera por elas até o prazo. A que passar segue e fica guardada para a próxima consulta.
func noPrazo(prazo context.Context, leituras ...func()) {
	var wg sync.WaitGroup
	segue := context.WithoutCancel(prazo)
	for _, f := range leituras {
		wg.Add(1)
		jobs.Go(segue, "console: detalhes do Sentry", func() {
			defer wg.Done()
			f()
		})
	}
	fim := make(chan struct{})
	jobs.Go(segue, "console: detalhes do Sentry", func() { wg.Wait(); close(fim) })
	select {
	case <-fim:
	case <-prazo.Done():
	}
}

// codigosDeTarefas lê os problemas registrados por tarefas em segundo plano (etiqueta «consumidor»). incompleta = alguma leitura
// falhou ou não chegou no prazo.
func (s *Service) codigosDeTarefas(prazo context.Context) (map[string]bool, bool) {
	var mu sync.Mutex
	codigos, lidas := map[string]bool{}, 0
	projetos := s.projetosSentry()
	var leituras []func()
	for _, p := range projetos {
		leituras = append(leituras, func() {
			g := guardadoDe(&s.detalhesErros.mu, &s.detalhesErros.tarefas, p)
			achados, l, _ := g.lerComErro(prazo, s.Now, validadeSentry, "Sentry tarefas", func(c context.Context) (map[string]bool, error) {
				lista, _, err := s.buscarSentryCom(c, s.sentryExtra, p, "is:unresolved has:consumidor", 1)
				if err != nil {
					return nil, err
				}
				m := make(map[string]bool, len(lista))
				for _, i := range lista {
					m[i.ShortID] = true
				}
				return m, nil
			})
			mu.Lock()
			defer mu.Unlock()
			if l.Disponivel {
				lidas++
			}
			maps.Copy(codigos, achados)
		})
	}
	noPrazo(prazo, leituras...)
	mu.Lock()
	defer mu.Unlock()
	return maps.Clone(codigos), lidas < len(projetos)
}

// ErrosProblemas é a lista de problemas da origem escolhida com a versão, as empresas afetadas e a issue de cada um.
func (s *Service) ErrosProblemas(ctx context.Context, origem string) (ErrosProblemas, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return ErrosProblemas{}, err
	}
	out := ErrosProblemas{Itens: []ProblemaErro{}, VersaoVisivel: true, EmpresasVisivel: true, IssuesConfigurado: s.gh.console.Configurado()}
	if len(s.faltando(s.projetosSentry())) > 0 {
		return out, nil
	}
	s.auditarLeitura(ctx, d, "erros")
	out.Configurado = true
	todos, disponivel := s.problemasLidos(ctx)
	out.Disponivel = disponivel
	prazo, cancela := context.WithTimeout(ctx, prazoComplementos)
	defer cancela()
	tarefas, incompleta := s.codigosDeTarefas(prazo)
	out.TarefasIncompleta = incompleta
	var escolhidos []problemaDoProjeto
	for _, x := range todos {
		o := origemDe(x, tarefas)
		if origem == "" || origem == "todos" || origem == o {
			out.Total++
			if len(escolhidos) < problemasNaTela {
				escolhidos = append(escolhidos, x)
				out.Itens = append(out.Itens, ProblemaErro{ProblemaSentry: problemaDaTela(x.i), Origem: o})
			}
		}
	}
	s.complementar(prazo, escolhidos, &out)
	return out, nil
}

// complementar preenche a versão, as empresas e a issue de cada linha, dentro do prazo, e devolve os identificadores de empresa
// de cada uma. `outras` são leituras de quem chama, no mesmo prazo.
func (s *Service) complementar(prazo context.Context, escolhidos []problemaDoProjeto, out *ErrosProblemas, outras ...func()) [][]uuid.UUID {
	type linha struct {
		versao                   string
		versaoEm, empresasEm     *time.Time
		versaoLida, empresasLida bool
		ids                      []uuid.UUID
		mais                     bool
	}
	var mu sync.Mutex
	linhas := make([]linha, len(escolhidos))
	var semVersao, semEmpresas bool
	var issues map[string]*IssueLigada
	var vinculosLidos bool
	leitura := context.WithoutCancel(prazo)
	leituras := outras
	for k, x := range escolhidos {
		leituras = append(leituras, func() {
			v, em, err := s.lerTag(leitura, x.i.ID, "release")
			mu.Lock()
			defer mu.Unlock()
			if semPermissao(err) {
				semVersao = true
			} else if em != nil {
				linhas[k].versaoLida = true
				if len(v.valores) > 0 {
					linhas[k].versao = versaoCurta(v.valores[0])
				}
				if err != nil {
					linhas[k].versaoEm = em
				}
			}
		}, func() {
			v, em, err := s.lerTag(leitura, x.i.ID, "tenant_id")
			mu.Lock()
			defer mu.Unlock()
			if semPermissao(err) {
				semEmpresas = true
			} else if em != nil {
				linhas[k].empresasLida, linhas[k].ids, linhas[k].mais = true, empresasDe(v.valores), v.mais
				if err != nil {
					linhas[k].empresasEm = em
				}
			}
		})
	}
	if len(escolhidos) > 0 {
		leituras = append(leituras, func() {
			codigos := make([]string, len(escolhidos))
			for k, x := range escolhidos {
				codigos[k] = x.i.ShortID
			}
			numeros, err := s.vinculosDosProblemas(leitura, codigos)
			if err != nil {
				return
			}
			mu.Lock()
			issues, vinculosLidos = s.issuesLigadas(numeros, nil), true
			mu.Unlock()
			if len(numeros) == 0 {
				return
			}
			completas := s.issuesLigadas(numeros, s.situacoesDasIssues(leitura))
			mu.Lock()
			defer mu.Unlock()
			issues = completas
		})
	}
	noPrazo(prazo, leituras...)
	mu.Lock()
	defer mu.Unlock()
	out.VersaoVisivel, out.EmpresasVisivel = !semVersao, !semEmpresas
	ids := make([][]uuid.UUID, len(escolhidos))
	for k := range out.Itens {
		l, item := linhas[k], &out.Itens[k]
		if !semVersao {
			item.Versao, item.VersaoLidaEm, item.VersaoFalhou = l.versao, l.versaoEm, !l.versaoLida
		}
		if !semEmpresas {
			ids[k] = l.ids
			item.Empresas, item.EmpresasMais, item.EmpresasLidaEm, item.EmpresasFalhou = len(l.ids), l.mais, l.empresasEm, !l.empresasLida
		}
		item.Issue, item.IssueNaoConsultada = issues[item.Codigo], !vinculosLidos
	}
	return ids
}

// vinculosDosProblemas devolve o número da issue registrada para cada código (plataforma_issues_vinculos).
func (s *Service) vinculosDosProblemas(ctx context.Context, codigos []string) (map[string]int, error) {
	numeros := map[string]int{}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT chave, numero FROM plataforma_issues_vinculos WHERE origem = 'sentry' AND numero IS NOT NULL AND chave = ANY($1)`, codigos)
		if err != nil {
			return err
		}
		var chave string
		var numero int
		_, err = pgx.ForEachRow(rows, []any{&chave, &numero}, func() error { numeros[chave] = numero; return nil })
		return err
	})
	if err != nil {
		slog.WarnContext(ctx, "console: issues dos problemas", "err", err)
	}
	return numeros, err
}

// situacoesDasIssues lê no GitHub a situação das issues; vazio quando não há leitura.
func (s *Service) situacoesDasIssues(ctx context.Context) map[int]string {
	situacoes := map[int]string{}
	if s.gh.console.Configurado() {
		lista, _, _, _ := s.gh.console.Instantaneo(ctx)
		for _, i := range lista {
			situacoes[i.Numero] = classificarIssue(i).Situacao
		}
	}
	return situacoes
}

func (s *Service) issuesLigadas(numeros map[string]int, situacoes map[int]string) map[string]*IssueLigada {
	out := make(map[string]*IssueLigada, len(numeros))
	for c, n := range numeros {
		out[c] = &IssueLigada{Numero: n, Situacao: situacoes[n], URL: s.urlDaIssue(n)}
	}
	return out
}

// problemaPorCodigo acha o problema na leitura em cache: um código qualquer não vira chamada ao Sentry.
func (s *Service) problemaPorCodigo(ctx context.Context, codigo string) (problemaDoProjeto, error) {
	if len(s.faltando(s.projetosSentry())) == 0 {
		todos, _ := s.problemasLidos(ctx)
		for _, x := range todos {
			if x.i.ShortID == codigo {
				return x, nil
			}
		}
	}
	return problemaDoProjeto{}, apperr.NotFound("Problema")
}

// ErroProblema é o detalhe de um problema: último evento (identificador da requisição), versão, empresas afetadas e issue.
func (s *Service) ErroProblema(ctx context.Context, codigo string) (ProblemaDetalhe, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return ProblemaDetalhe{}, err
	}
	x, err := s.problemaPorCodigo(ctx, codigo)
	if err != nil {
		return ProblemaDetalhe{}, err
	}
	s.auditarLeitura(ctx, d, "erros")
	prazo, cancela := context.WithTimeout(ctx, prazoComplementos)
	defer cancela()
	tarefas, _ := s.codigosDeTarefas(prazo)
	linha := ErrosProblemas{Itens: []ProblemaErro{{ProblemaSentry: problemaDaTela(x.i), Origem: origemDe(x, tarefas)}}}
	var mu sync.Mutex
	var evento eventoSentry
	var lido bool
	ids := s.complementar(prazo, []problemaDoProjeto{x}, &linha, func() {
		g := guardadoDe(&s.detalhesErros.mu, &s.detalhesErros.eventos, x.i.ID)
		ev, l, err := g.lerComErro(prazo, s.Now, validadeSentry, "Sentry último evento", func(c context.Context) (eventoSentry, error) {
			return s.ultimoEvento(c, x.i.ID)
		})
		mu.Lock()
		defer mu.Unlock()
		evento, lido = ev, l.AtualizadoEm != nil && !semPermissao(err)
	})
	out := ProblemaDetalhe{ProblemaErro: linha.Itens[0], VersaoVisivel: linha.VersaoVisivel, EmpresasVisivel: linha.EmpresasVisivel, EmpresasNomes: []string{}}
	if len(ids[0]) > 0 {
		if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `SELECT nome FROM app_console_tenants() WHERE id = ANY($1) ORDER BY nome`, ids[0])
			if err != nil {
				return err
			}
			out.EmpresasNomes, err = pgx.CollectRows(rows, pgx.RowTo[string])
			return err
		}); err != nil {
			return ProblemaDetalhe{}, err
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if lido {
		out.EventoDisponivel = true
		if !evento.em.IsZero() {
			em := evento.em
			out.EventoEm = &em
		}
		out.RequisicaoID, out.Tarefa = tecnico(evento.tags["request_id"]), tecnico(evento.tags["consumidor"])
	}
	return out, nil
}

func (s *Service) ultimoEvento(ctx context.Context, id string) (eventoSentry, error) {
	if !idDeProblema.MatchString(id) {
		return eventoSentry{}, errors.New("problema do Sentry sem identificador")
	}
	var ev struct {
		DateCreated time.Time `json:"dateCreated"`
		Tags        []struct {
			Key   string `json:"key"`
			Value string `json:"value"`
		} `json:"tags"`
	}
	if _, err := s.sentryExtra(ctx, s.caminhoDoProblema(id)+"/events/latest/", 4<<20, &ev); err != nil {
		return eventoSentry{}, err
	}
	out := eventoSentry{em: ev.DateCreated, tags: map[string]string{}}
	for _, t := range ev.Tags {
		out.tags[t.Key] = t.Value
	}
	return out, nil
}

// ---------- erros por dia ----------

// serieDoDia soma os projetos de uma origem. Só vale inteira: sem a contagem de um deles, ou sem ela alcançar o começo do período,
// o número é desconhecido, não zero.
type serieDoDia struct {
	projetos, lidos int
	desde           string // o primeiro dia que todos os projetos lidos alcançam
	porDia          map[string]int
}

func (s serieDoDia) valores(dias []string) []int {
	if s.projetos == 0 || s.lidos < s.projetos || s.desde > dias[0] {
		return nil
	}
	out := make([]int, len(dias))
	for k, d := range dias {
		out[k] = s.porDia[d]
	}
	return out
}

// ErrosPorDia conta os eventos que o Sentry recebeu em cada um dos últimos 14 dias de Brasília, por projeto. Pede por hora porque
// o dia do Sentry é o de UTC.
func (s *Service) ErrosPorDia(ctx context.Context) (ErrosPorDia, error) {
	if _, err := s.Dono(ctx); err != nil {
		return ErrosPorDia{}, err
	}
	out := ErrosPorDia{Dias: []string{}}
	projetos := s.projetosSentry()
	if len(s.faltando(projetos)) > 0 {
		return out, nil
	}
	ano, mes, dia := s.Now().In(br.Fuso).Date()
	inicio := time.Date(ano, mes, dia+1-diasDosErros, 0, 0, 0, 0, br.Fuso)
	api, web := serieDoDia{porDia: map[string]int{}}, serieDoDia{porDia: map[string]int{}}
	out.Visivel, out.Disponivel = true, true
	prazo, cancela := context.WithTimeout(ctx, prazoComplementos)
	defer cancela()
	var mu sync.Mutex
	var semAcesso bool
	var leituras []func()
	respostas := 0
	for _, p := range projetos {
		serie := &api
		if strings.Contains(p, "web") {
			serie = &web
		}
		serie.projetos++
		leituras = append(leituras, func() {
			g := guardadoDe(&s.detalhesErros.mu, &s.detalhesErros.porDia, p)
			lida, l, err := g.lerComErro(prazo, s.Now, validadeSentry, "Sentry eventos por dia", func(c context.Context) (contagemPorDia, error) {
				var bruto [][]float64 // [[instante em segundos, quantidade], …]
				if _, err := s.sentryExtra(c, s.caminhoDoProjeto(p)+"/stats/?stat=received&resolution=1h&since="+strconv.FormatInt(inicio.Unix(), 10)+
					"&until="+strconv.FormatInt(s.Now().Unix(), 10), 1<<20, &bruto); err != nil {
					return contagemPorDia{}, err
				}
				out := make([]pontoSentry, 0, len(bruto))
				for _, b := range bruto {
					if len(b) == 2 {
						out = append(out, pontoSentry{br.DataEm(time.Unix(int64(b[0]), 0)), int(b[1])})
					}
				}
				return contagemPorDia{desde: br.DataEm(inicio), pontos: out}, nil
			})
			mu.Lock()
			defer mu.Unlock()
			respostas++
			semAcesso = semAcesso || semPermissao(err)
			out.Disponivel = out.Disponivel && l.Disponivel
			if l.AtualizadoEm == nil {
				return
			}
			serie.lidos++
			if out.AtualizadoEm == nil || l.AtualizadoEm.Before(*out.AtualizadoEm) {
				out.AtualizadoEm = l.AtualizadoEm
			}
			serie.desde = max(serie.desde, lida.desde)
			for _, pt := range lida.pontos {
				serie.porDia[pt.dia] += pt.n
			}
		})
	}
	noPrazo(prazo, leituras...)
	mu.Lock()
	defer mu.Unlock()
	if semAcesso {
		return ErrosPorDia{Dias: []string{}}, nil
	}
	res := out
	res.Disponivel = out.Disponivel && respostas == len(projetos)
	if res.AtualizadoEm == nil {
		return res, nil
	}
	// contagem antiga: o período termina no dia em que foi lida, e não mostra zero nos dias que ela não alcançou
	ano, mes, dia = res.AtualizadoEm.In(br.Fuso).Date()
	var dias []string
	for k := range diasDosErros {
		dias = append(dias, time.Date(ano, mes, dia+1-diasDosErros+k, 0, 0, 0, 0, br.Fuso).Format(time.DateOnly))
	}
	res.API, res.Interface = api.valores(dias), web.valores(dias)
	if res.API != nil || res.Interface != nil {
		res.Dias = dias
	}
	return res, nil
}

// ---------- pedir correção ----------

// PedirCorrecao abre a issue do problema (uma só por problema, a mesma da regra automática) e registra na auditoria.
func (s *Service) PedirCorrecao(ctx context.Context, codigo string, in ErroCorrecaoEntrada) (IssueCriada, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return IssueCriada{}, err
	}
	motivo, err := motivoObrigatorio(in.Motivo)
	if err != nil {
		return IssueCriada{}, err
	}
	x, err := s.problemaPorCodigo(ctx, codigo)
	if err != nil {
		return IssueCriada{}, err
	}
	registrado := false
	registrar := func(tx pgx.Tx, n int) error {
		registrado = true
		return s.auditarTx(ctx, tx, d, Acao{Nome: "issue.abrir", AlvoTipo: "issue", AlvoNome: "nº " + strconv.Itoa(n), Motivo: motivo,
			Dados: map[string]any{"numero": n, "problema": x.i.ShortID}})
	}
	// título sem o texto do erro, que pode citar pessoas (o mesmo do aviso e da regra automática)
	numero, err := s.abrirIssue(ctx, pedidoDeIssue{origem: "sentry", chave: x.i.ShortID, titulo: avisoDoProblema(x.projeto, x.i).Titulo,
		corpo: corpoDoSentry("Correção pedida na tela «Erros e desempenho» do console do dono.", x.projeto, x.i), link: linkDoSentry(x.i),
		etiquetas: []string{"bug", "sentry"},
		aoSalvar:  registrar})
	if err == nil && !registrado { // o problema já tinha issue: o motivo deste pedido fica registrado do mesmo jeito
		err = s.db.SysTx(ctx, func(tx pgx.Tx) error { return registrar(tx, numero) })
	}
	if err != nil {
		return IssueCriada{}, err
	}
	return IssueCriada{Numero: numero, URL: s.urlDaIssue(numero)}, nil
}
