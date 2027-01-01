package plataforma

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/texto"
)

// ---------- Problemas do Sentry: a leitura e o aviso ao dono (CD-05, CD-18) ----------
// Tela que quebra para um usuário vira e-mail ao dono sem ninguém precisar reportar: cada problema novo não resolvido é um aviso de
// «atencao» com a chave igual ao código do Sentry; a rotina de alertas (resumo.go) manda o e-mail uma vez, e de novo se o problema
// voltar depois de resolvido. Esses avisos são só do e-mail: a visão geral e o resumo do dia mostram a contagem, não um item por
// problema. Se a leitura parar (ou, em produção, faltar a configuração), isso aparece como alerta: silêncio não pode parecer «tudo bem».

const (
	validadeSentry       = 5 * time.Minute
	problemasNaTela      = 10
	porPaginaSentry      = "100"
	paginasSentry        = 5
	tempoParaAvisarFalha = 30 * time.Minute
)

// cacheSentry é a última leitura de um projeto.
type cacheSentry struct {
	em         time.Time // última tentativa (recuada quando falha, para tentar de novo em 1 minuto)
	lidoEm     time.Time // última leitura boa
	dados      []issueSentry
	ok         bool      // a última tentativa deu certo
	completo   bool      // e trouxe tudo (não parou no limite de páginas)
	falhaDesde time.Time // primeira falha desde a última leitura boa (zero = a última deu certo)
	motivo     string    // da última falha, para o alerta
}

type issueSentry struct {
	ShortID       string    `json:"shortId"`
	Title         string    `json:"title"`
	Culprit       string    `json:"culprit"`
	Count         string    `json:"count"`
	UserCount     int       `json:"userCount"`
	FirstSeen     time.Time `json:"firstSeen"`
	LastSeen      time.Time `json:"lastSeen"`
	Permalink     string    `json:"permalink"`
	Level         string    `json:"level"`
	Type          string    `json:"type"`
	Logger        string    `json:"logger"`
	Substatus     string    `json:"substatus"`
	IssueCategory string    `json:"issueCategory"`
	Metadata      struct {
		Value json.RawMessage `json:"value"` // texto nos erros; outras categorias mandam outra coisa
	} `json:"metadata"`
}

// Regras de ruído (MEL-01): o mesmo arquivo que scripts/sentry-issues.sh lê. Uma lista só, sem cópia.
//
//go:embed sentry-ignorar.json
var regrasRuidoJSON []byte

type regraRuido struct{ titulo, culprit, mensagem *regexp.Regexp }

var regrasRuido = lerRegrasRuido(regrasRuidoJSON)

// lerRegrasRuido compila as regras. O arquivo vai dentro do binário: regra inválida é erro de quem a escreveu, e o teste pega.
func lerRegrasRuido(raw []byte) []regraRuido {
	var arq struct {
		Regras []struct {
			Titulo   string `json:"titulo"`
			Culprit  string `json:"culprit"`
			Mensagem string `json:"mensagem"`
		} `json:"regras"`
	}
	if err := json.Unmarshal(raw, &arq); err != nil {
		panic("sentry-ignorar.json: " + err.Error())
	}
	compilar := func(s string) *regexp.Regexp {
		if s == "" {
			return nil
		}
		return regexp.MustCompile(s)
	}
	out := make([]regraRuido, 0, len(arq.Regras))
	for _, r := range arq.Regras {
		out = append(out, regraRuido{titulo: compilar(r.Titulo), culprit: compilar(r.Culprit), mensagem: compilar(r.Mensagem)})
	}
	return out
}

// ruido diz se o problema casa com alguma regra: todas as chaves presentes na regra precisam casar (como no script).
func ruido(i issueSentry) bool {
	var valor string
	_ = json.Unmarshal(i.Metadata.Value, &valor) //json:ok resposta do Sentry: valor que não é texto não entra na comparação
	casa := func(re *regexp.Regexp, s string) bool { return re == nil || re.MatchString(s) }
	for _, r := range regrasRuido {
		if (r.titulo != nil || r.culprit != nil || r.mensagem != nil) &&
			casa(r.titulo, i.Title) && casa(r.culprit, i.Culprit) && casa(r.mensagem, valor+" "+i.Title) {
			return true
		}
	}
	return false
}

// tituloCSP são os títulos que o Sentry dá aos relatórios da política de segurança de conteúdo (SEG-05): «Blocked 'script' from …».
var tituloCSP = regexp.MustCompile(`^Blocked (?:unsafe [^']*|inline )?'`)

// avisavel: erro de verdade (tela que quebrou ou erro de servidor). Ficam de fora avisos (warning), desempenho, relatos, os
// relatórios de CSP que o navegador manda, monitores de tarefas agendadas e o ruído conhecido.
func avisavel(i issueSentry) bool {
	switch {
	case i.ShortID == "",
		i.Level != "" && i.Level != "error" && i.Level != "fatal",
		i.IssueCategory != "" && i.IssueCategory != "error",
		i.Type == "csp", i.Logger == "csp", tituloCSP.MatchString(i.Title),
		strings.HasPrefix(i.Title, "Cron failure"):
		return false
	}
	return !ruido(i)
}

var consultaNaURL = regexp.MustCompile(`\?[^\s?]*=[^\s]*`)

// limparSentry prepara um texto vindo do Sentry para o e-mail: uma linha, sem parâmetros de URL, mascarado e curto.
func limparSentry(s string, n int) string {
	return texto.Reticencias(observ.Mascarar(consultaNaURL.ReplaceAllString(texto.UmaLinha(s), "")), n)
}

func avisoDoProblema(projeto string, i issueSentry) Alerta {
	titulo := "Erro no servidor"
	if strings.Contains(projeto, "web") {
		titulo = "Tela com erro"
	}
	if local := limparSentry(i.Culprit, 100); local != "" {
		titulo += ": " + local
	}
	titulo += " (" + i.ShortID + ")"

	regrediu := i.Substatus == "regressed"
	partes := []string{}
	if regrediu {
		partes = append(partes, "voltou a ocorrer após resolvido")
	}
	if t := limparSentry(i.Title, 140); t != "" {
		partes = append(partes, t)
	}
	pessoas := "o Sentry não informou quantas pessoas"
	if i.UserCount > 0 {
		pessoas = texto.Plural(i.UserCount, "pessoa afetada", "pessoas afetadas")
	}
	if n, err := strconv.Atoi(i.Count); err == nil && n > 0 {
		pessoas += ", " + texto.Plural(n, "ocorrência", "ocorrências")
	}
	partes = append(partes, pessoas)
	switch {
	case !i.FirstSeen.IsZero() && !i.LastSeen.IsZero():
		partes = append(partes, "primeira vez em "+br.DataHoraBREm(i.FirstSeen)+" e última em "+br.DataHoraBREm(i.LastSeen))
	case !i.LastSeen.IsZero():
		partes = append(partes, "última vez em "+br.DataHoraBREm(i.LastSeen))
	}
	detalhe := strings.Join(partes, "; ") + "."
	if link := texto.UmaLinha(i.Permalink); rede.EhHTTPS(link) {
		detalhe += " " + link
	}
	return Alerta{Nivel: "atencao", Area: "erros", Titulo: titulo, Detalhe: detalhe, codigo: i.ShortID, regrediu: regrediu}
}

const (
	tituloLeituraParada = "A leitura de erros parou"
	tituloAvisoSemSetup = "Aviso de erro novo desativado"
	chaveFalhaSentry    = "sentry_falha:" // + projeto, em plataforma_config: quando a leitura começou a falhar (vazio = lendo)
)

// alertaSemSetup guarda em Chave o título antigo, pelo mesmo motivo de alertaPlanoPrejuizo.
func alertaSemSetup(falta []string) Alerta {
	return Alerta{Nivel: "atencao", Area: "erros", Titulo: tituloAvisoSemSetup, Chave: "Aviso de erro novo desligado",
		Detalhe: "Falta configurar no servidor: " + strings.Join(falta, ", ") + ". Enquanto isso, erro novo não gera aviso."}
}

// faltando lista as variáveis sem as quais nenhum erro é lido.
func (s *Service) faltando(projetos []string) (nomes []string) {
	if s.cfg.SentryToken == "" {
		nomes = append(nomes, "NITROUS_SENTRY_API_TOKEN")
	}
	if s.cfg.SentryOrg == "" {
		nomes = append(nomes, "NITROUS_SENTRY_ORG")
	}
	if len(projetos) == 0 {
		nomes = append(nomes, "NITROUS_SENTRY_PROJECT")
	}
	return nomes
}

// inicioDaFalha guarda no banco quando a leitura do projeto começou a falhar e devolve esse começo: reinício ou publicação não
// zera os 30 minutos. Sem o banco (ou nos testes sem ele), conta de agora.
func (s *Service) inicioDaFalha(ctx context.Context, projeto string, agora time.Time) time.Time {
	if s.db == nil {
		return agora
	}
	var v string
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO plataforma_config (chave, valor) VALUES ($1, $2)
			ON CONFLICT (chave) DO UPDATE SET valor = CASE WHEN plataforma_config.valor = '' THEN EXCLUDED.valor ELSE plataforma_config.valor END
			RETURNING valor`, chaveFalhaSentry+projeto, agora.UTC().Format(time.RFC3339Nano)).Scan(&v)
	})
	if err != nil {
		slog.WarnContext(ctx, "console: guardar a falha do Sentry", "err", err)
	} else if t, err := time.Parse(time.RFC3339Nano, v); err == nil && t.Before(agora) {
		return t
	}
	return agora
}

// fimDaFalha apaga o começo guardado quando a leitura volta.
func (s *Service) fimDaFalha(ctx context.Context, projeto string) {
	if s.db == nil {
		return
	}
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE plataforma_config SET valor = '', atualizado_em = now() WHERE chave = $1 AND valor <> ''`, chaveFalhaSentry+projeto)
		return err
	}); err != nil {
		slog.WarnContext(ctx, "console: excluir a falha do Sentry", "err", err)
	}
}

// erroHTTPSentry é a resposta recusada: o status diz ao dono se é o token (401/403), o projeto (404) ou o Sentry (5xx).
type erroHTTPSentry int

func (e erroHTTPSentry) Error() string { return "o Sentry respondeu HTTP " + strconv.Itoa(int(e)) }

func (s *Service) projetosSentry() []string {
	var out []string
	visto := map[string]bool{}
	for _, p := range strings.Split(s.cfg.SentryProj, ",") {
		if p = strings.TrimSpace(p); p != "" && !visto[p] {
			visto[p] = true
			out = append(out, p)
		}
	}
	return out
}

var proximaPagina = regexp.MustCompile(`rel="next";\s*results="true";\s*cursor="([^"]+)"`)

// buscarSentry lê os problemas não resolvidos de um projeto; completo = false quando parou no limite de páginas.
func (s *Service) buscarSentry(ctx context.Context, projeto string) (lista []issueSentry, completo bool, err error) {
	base := strings.TrimRight(s.cfg.SentryURL, "/") + "/api/0/projects/" + url.PathEscape(s.cfg.SentryOrg) + "/" + url.PathEscape(projeto) +
		"/issues/?query=is%3Aunresolved&statsPeriod=24h&limit=" + porPaginaSentry + "&sort=date"
	cursor := ""
	for range paginasSentry {
		u := base
		if cursor != "" { // só o cursor vem da resposta: o token nunca segue um endereço que o outro lado escolheu
			u += "&cursor=" + url.QueryEscape(cursor)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, false, err
		}
		req.Header.Set("Authorization", "Bearer "+s.cfg.SentryToken)
		res, err := s.httpCli.Do(req)
		if err != nil {
			return nil, false, err
		}
		var pagina []issueSentry
		if res.StatusCode != http.StatusOK {
			err = erroHTTPSentry(res.StatusCode)
		} else {
			err = rede.LerJSON(res.Body, 2<<20, &pagina)
		}
		link := res.Header.Get("Link")
		res.Body.Close()
		if err != nil {
			return nil, false, err
		}
		lista = append(lista, pagina...)
		m := proximaPagina.FindStringSubmatch(link)
		if m == nil {
			return lista, true, nil
		}
		cursor = m[1]
	}
	return lista, false, nil
}

// lerSentry devolve a leitura do projeto, do cache (5 minutos) ou do Sentry. A falha guarda a tentativa por 1 minuto, para não
// martelar o Sentry, e mantém o último resultado bom.
func (s *Service) lerSentry(ctx context.Context, projeto string) cacheSentry {
	s.mu.Lock()
	c := s.sentry[projeto]
	s.mu.Unlock()
	if !c.em.IsZero() && s.Now().Sub(c.em) < validadeSentry {
		return c
	}
	dados, completo, err := s.buscarSentry(ctx, projeto)
	if err != nil && errors.Is(ctx.Err(), context.Canceled) {
		c.ok, c.completo = false, false // quem pediu desistiu: não conta como falha do Sentry
		return c
	}
	now := s.Now()
	var desde time.Time
	if err != nil {
		if desde = c.falhaDesde; desde.IsZero() {
			desde = s.inicioDaFalha(ctx, projeto, now)
		}
	} else if c.lidoEm.IsZero() || !c.falhaDesde.IsZero() { // a primeira leitura boa desde que subiu, ou a volta
		s.fimDaFalha(ctx, projeto)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sentry == nil {
		s.sentry = map[string]cacheSentry{}
	}
	c = s.sentry[projeto]
	if err != nil {
		slog.WarnContext(ctx, "console: Sentry indisponível", "projeto", projeto, "err", err)
		c.falhaDesde = desde
		c.motivo = "sem resposta válida"
		var recusa erroHTTPSentry
		if errors.As(err, &recusa) {
			c.motivo = "HTTP " + strconv.Itoa(int(recusa))
		}
		c.ok, c.completo = false, false
		c.em = now.Add(-validadeSentry + time.Minute)
	} else {
		c = cacheSentry{em: now, lidoEm: now, dados: dados, ok: true, completo: completo}
	}
	s.sentry[projeto] = c
	return c
}

// expirarSentry faz a próxima consulta ir ao Sentry: a rotina de alertas não se contenta com o cache que a tela deixou.
func (s *Service) expirarSentry() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for p, c := range s.sentry {
		c.em = time.Time{}
		s.sentry[p] = c
	}
}

// sentryProblemas junta os projetos de NITROUS_SENTRY_PROJECT (separados por vírgula): a falha de um não esconde os outros.
func (s *Service) sentryProblemas(ctx context.Context) SentryEstado {
	est := SentryEstado{Problemas: []ProblemaSentry{}}
	projetos := s.projetosSentry()
	if falta := s.faltando(projetos); len(falta) > 0 {
		if s.env == "prod" { // em desenvolvimento e teste, ficar sem Sentry é o normal
			est.avisos = []Alerta{alertaSemSetup(falta)}
		}
		return est
	}
	est.Configurado, est.Disponivel, est.completo = true, true, true
	type doProjeto struct {
		projeto string
		i       issueSentry
	}
	var todos []doProjeto
	var semResposta []string
	for _, p := range projetos {
		c := s.lerSentry(ctx, p)
		if !c.ok {
			est.Disponivel = false
			if !c.falhaDesde.IsZero() && s.Now().Sub(c.falhaDesde) > tempoParaAvisarFalha {
				semResposta = append(semResposta, p+" ("+c.motivo+")")
			}
		}
		if !c.completo {
			est.completo = false
		}
		if !c.lidoEm.IsZero() && (est.AtualizadoEm == nil || c.lidoEm.Before(*est.AtualizadoEm)) {
			t := c.lidoEm
			est.AtualizadoEm = &t
		}
		for _, i := range c.dados {
			todos = append(todos, doProjeto{p, i})
		}
	}
	sort.SliceStable(todos, func(a, b int) bool { return todos[a].i.LastSeen.After(todos[b].i.LastSeen) })
	est.total = len(todos)
	for _, x := range todos {
		i := x.i
		if len(est.Problemas) < problemasNaTela {
			n, _ := strconv.Atoi(i.Count)
			est.Problemas = append(est.Problemas, ProblemaSentry{Codigo: i.ShortID, Titulo: i.Title, Local: i.Culprit, Eventos: n, Usuarios: i.UserCount, VistoPorUltimo: i.LastSeen, Link: i.Permalink})
		}
		if avisavel(i) {
			est.porProblema = append(est.porProblema, avisoDoProblema(x.projeto, i))
		}
	}
	if len(semResposta) > 0 {
		est.avisos = append(est.avisos, Alerta{Nivel: "atencao", Area: "erros", Titulo: tituloLeituraParada, Chave: "sentry-leitura",
			Detalhe: "O Sentry não é lido há mais de 30 minutos: " + strings.Join(semResposta, ", ") + ". Enquanto isso, erro novo nesse projeto não gera aviso."})
	}
	return est
}
