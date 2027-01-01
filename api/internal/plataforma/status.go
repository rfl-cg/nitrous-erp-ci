package plataforma

// CD-19: página pública de status. O público só vê, por componente, «operacional», «degradado», «fora» ou «manutencao», e os
// incidentes que o dono escreve no console. Nada de empresa, versão, host, erro, contagem ou métrica.
//
// O estado vem do que a plataforma já sabe (CD-03: disco, memória e contêineres; CD-05: medidor de requisições; ping do banco;
// consulta do estado na nossa Evolution), medido por uma rotina própria e guardado em memória. A rota pública só lê essa memória:
// visitante anônimo nunca dispara verificação nem consulta ao banco, e a página responde mesmo com o banco fora.
//
// Regras: o que não dá para confirmar nunca aparece como «operacional» (fica «sem_informacao»); «instável» e «fora» só com duas
// rodadas ruins seguidas; com a página desligada a rotina só lê a publicação.
//
// A publicação e os incidentes ficam num documento JSON em plataforma_config (chave `status_pagina`). Desligada por padrão: 404.

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/whatsapp"
)

const (
	chaveStatus = "status_pagina"

	statusOperacional = "operacional"
	statusDegradado   = "degradado"
	statusFora        = "fora"
	statusManutencao  = "manutencao"
	// statusSemInfo: não foi possível confirmar o estado nesta rodada.
	statusSemInfo = "sem_informacao"

	compSistema  = "sistema"
	compBanco    = "banco"
	compWhatsApp = "whatsapp"

	statusIntervalo = 30 * time.Second
	// StatusValidade: medição mais velha que isto não é mostrada (nunca «operacional» com dado velho).
	StatusValidade = 3 * time.Minute

	statusHistorico      = 90 * 24 * time.Hour
	maxIncidentes        = 200
	maxAtualizacoes      = 50
	maxEncerradosPublico = 30
	// instabilidade por erros: no mínimo tantas falhas, em rotas diferentes (uma integração quebrada de uma empresa não derruba o status)
	statusMinFalhas = 10
	statusMinRotas  = 2
	// segundo gatilho: metade ou mais falhando, com este mínimo, no geral ou numa rota
	statusMinFalhasQuebra = 5
	// duas rodadas só são «seguidas» com pelo menos este intervalo (a da publicação pode cair junto da periódica)
	statusEntreRodadas    = 20 * time.Second
	statusTempoSondagem   = 2 * time.Second
	statusPrazoPublicacao = 15 * time.Second
)

// ordem fixa e nomes públicos dos componentes.
var statusNomes = []struct{ id, nome string }{
	{compSistema, "Sistema (site e aplicativo)"},
	{compBanco, "Banco de dados"},
	{compWhatsApp, "Mensagens por WhatsApp"},
}

// gravidade para juntar medição e incidente: a manutenção declarada pelo dono vale sobre o resto.
var statusPeso = map[string]int{statusOperacional: 0, statusSemInfo: 1, statusDegradado: 2, statusFora: 3, statusManutencao: 4}

func piorStatus(a, b string) string {
	if statusPeso[b] > statusPeso[a] {
		return b
	}
	return a
}

// ---------- Documento guardado ----------

type atualizacaoStatus struct {
	Em    time.Time `json:"em"`
	Texto string    `json:"texto"`
}

type incidenteStatus struct {
	ID           uuid.UUID           `json:"id"`
	Tipo         string              `json:"tipo"`
	Impacto      string              `json:"impacto"`
	Titulo       string              `json:"titulo"`
	Componentes  []string            `json:"componentes"`
	Inicio       time.Time           `json:"inicio"`
	Fim          *time.Time          `json:"fim,omitempty"`
	Atualizacoes []atualizacaoStatus `json:"atualizacoes"`
	// AvisoID é a faixa publicada no ERP por esta manutenção (CD-31); não vai para a página pública.
	AvisoID *uuid.UUID `json:"aviso_id,omitempty"`
	// AvisoAte é o fim anunciado na faixa: depois dele a manutenção deixa de sair da conta de disponibilidade.
	AvisoAte *time.Time `json:"aviso_ate,omitempty"`
}

type documentoStatus struct {
	// Revisao cresce a cada gravação do dono: uma rodada que leu o documento antes não passa por cima (CD-19).
	Revisao    int64             `json:"revisao"`
	Publicada  bool              `json:"publicada"`
	Incidentes []incidenteStatus `json:"incidentes"`
}

// visiveis são os incidentes que aparecem: os abertos (inclusive manutenção marcada para depois) e os encerrados há menos de 90 dias,
// do mais novo para o mais antigo.
func (d documentoStatus) visiveis(agora time.Time) []incidenteStatus {
	out := []incidenteStatus{}
	for _, i := range d.Incidentes {
		if i.Fim == nil || agora.Sub(*i.Fim) <= statusHistorico {
			out = append(out, i)
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Inicio.After(out[b].Inicio) })
	// os abertos vão todos; dos encerrados, só os mais recentes (a resposta pública não cresce sem limite)
	encerrados := 0
	return slices.DeleteFunc(out, func(i incidenteStatus) bool {
		if i.Fim == nil {
			return false
		}
		encerrados++
		return encerrados > maxEncerradosPublico
	})
}

// ---------- Memória ----------

type memoriaStatus struct {
	mu          sync.Mutex
	carregada   bool
	doc         documentoStatus
	verificado  time.Time
	componentes map[string]string // id -> estado confirmado; só os componentes que existem nesta instalação

	// rodada serializa as verificações; o que segue só é tocado com ela fechada.
	rodada    sync.Mutex
	ruim      map[string]observacaoRuim
	temNumero bool // o número de WhatsApp da plataforma já conectou alguma vez
}

type observacaoRuim struct {
	estado string
	em     time.Time
}

// aplicar troca o documento em memória, menos por um mais velho que o que já está lá. Chamada com mu fechado.
func (m *memoriaStatus) aplicar(d documentoStatus) {
	if !m.carregada || d.Revisao >= m.doc.Revisao {
		m.doc, m.carregada = d, true
	}
}

// confirmar aplica a regra das duas rodadas: uma observação ruim isolada vale «primeira» (nunca o que ela acusa); duas seguidas
// (separadas por statusEntreRodadas) valem a menos grave das duas. Observação desconhecida é «sem informação» e zera a contagem.
func (m *memoriaStatus) confirmar(id, obs, primeira string, agora time.Time) string {
	antes, havia := m.ruim[id]
	delete(m.ruim, id)
	switch obs {
	case statusOperacional, statusSemInfo:
		return obs
	}
	if m.ruim == nil {
		m.ruim = map[string]observacaoRuim{}
	}
	if havia && agora.Sub(antes.em) < statusEntreRodadas {
		m.ruim[id] = antes // perto demais da anterior: continua sendo a primeira
		return primeira
	}
	m.ruim[id] = observacaoRuim{obs, agora}
	if !havia {
		return primeira
	}
	if statusPeso[antes.estado] < statusPeso[obs] {
		return antes.estado
	}
	return obs
}

// ---------- Resposta pública ----------

type ComponentePublico struct {
	ID     string `json:"id" enum:"sistema,banco,whatsapp"`
	Nome   string `json:"nome"`
	Estado string `json:"estado" enum:"operacional,degradado,fora,manutencao,sem_informacao"`
}

type AtualizacaoPublica struct {
	Em    time.Time `json:"em"`
	Texto string    `json:"texto"`
}

type IncidentePublico struct {
	Tipo         string               `json:"tipo" enum:"incidente,manutencao"`
	Impacto      string               `json:"impacto" enum:"degradado,fora,manutencao"`
	Titulo       string               `json:"titulo"`
	Componentes  []string             `json:"componentes" nullable:"false" doc:"Nomes públicos dos componentes afetados"`
	Inicio       time.Time            `json:"inicio"`
	Fim          *time.Time           `json:"fim,omitempty"`
	Atualizacoes []AtualizacaoPublica `json:"atualizacoes" nullable:"false"`
}

type StatusPublico struct {
	VerificadoEm *time.Time          `json:"verificado_em,omitempty" doc:"Última verificação automática; ausente enquanto não houve nenhuma"`
	Componentes  []ComponentePublico `json:"componentes" nullable:"false" doc:"Vazio quando a última verificação é antiga demais"`
	Incidentes   []IncidentePublico  `json:"incidentes" nullable:"false"`
}

func nomesDe(ids []string) []string {
	out := []string{}
	for _, c := range statusNomes {
		if slices.Contains(ids, c.id) {
			out = append(out, c.nome)
		}
	}
	return out
}

// componentesAgora junta a medição (se for recente) com os incidentes abertos e já começados.
func (m *memoriaStatus) componentesAgora(agora time.Time) []ComponentePublico {
	out := []ComponentePublico{}
	if m.verificado.IsZero() || agora.Sub(m.verificado) > StatusValidade {
		return out
	}
	for _, c := range statusNomes {
		estado, ok := m.componentes[c.id]
		if !ok {
			continue
		}
		for _, i := range m.doc.Incidentes {
			if i.Fim == nil && !i.Inicio.After(agora) && slices.Contains(i.Componentes, c.id) {
				estado = piorStatus(estado, i.Impacto)
			}
		}
		out = append(out, ComponentePublico{ID: c.id, Nome: c.nome, Estado: estado})
	}
	return out
}

// StatusPublico é a resposta da rota pública, só da memória. Página desligada: 404, como uma rota que não existe.
func (s *Service) StatusPublico(ctx context.Context) (StatusPublico, error) {
	s.status.mu.Lock()
	defer s.status.mu.Unlock()
	if !s.status.carregada {
		return StatusPublico{}, apperr.IndisponivelPrevisto("Ainda não há informação de status. Tente novamente em instantes.", 5*time.Second)
	}
	if !s.status.doc.Publicada {
		return StatusPublico{}, naoEncontrado()
	}
	agora := s.Now()
	out := StatusPublico{Componentes: s.status.componentesAgora(agora), Incidentes: []IncidentePublico{}}
	if !s.status.verificado.IsZero() {
		v := s.status.verificado.In(br.Local())
		out.VerificadoEm = &v
	}
	for _, i := range s.status.doc.visiveis(agora) {
		p := IncidentePublico{Tipo: i.Tipo, Impacto: i.Impacto, Titulo: i.Titulo, Componentes: nomesDe(i.Componentes), Inicio: i.Inicio, Fim: i.Fim, Atualizacoes: []AtualizacaoPublica{}}
		for _, a := range i.Atualizacoes {
			p.Atualizacoes = append(p.Atualizacoes, AtualizacaoPublica(a))
		}
		out.Incidentes = append(out.Incidentes, p)
	}
	return out, nil
}

// ---------- Verificação automática ----------

// IniciarStatus roda já na subida e depois a cada 30 s.
func (s *Service) IniciarStatus(ctx context.Context) <-chan struct{} {
	return jobs.Periodica(ctx, jobs.Rotina{Rotulo: "console: status público", AtrasoInicial: time.Second, Intervalo: statusIntervalo}, s.VerificarStatus)
}

// VerificarStatus é uma rodada: lê a publicação e, só com a página publicada, mede os componentes. Sem conseguir ler, vale a última
// publicação conhecida.
func (s *Service) VerificarStatus(ctx context.Context) error {
	m := &s.status
	m.rodada.Lock()
	defer m.rodada.Unlock()

	var doc documentoStatus
	err := s.sondar(ctx, func(ctx context.Context) error {
		return s.db.SysTx(ctx, func(tx pgx.Tx) error {
			var err error
			doc, err = lerDocumentoStatus(ctx, tx, false)
			return err
		})
	})
	m.mu.Lock()
	if err == nil {
		m.aplicar(doc)
	} else {
		slog.WarnContext(ctx, "status público: não leu a publicação", "err", err)
	}
	publicada := m.carregada && m.doc.Publicada
	if !publicada {
		m.componentes, m.verificado = nil, time.Time{}
	}
	m.mu.Unlock()
	if !publicada {
		m.ruim = nil
		return nil
	}

	comp := s.medirComponentes(ctx)

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.doc.Publicada { // o dono pode ter retirado a página durante a rodada
		m.componentes, m.verificado = comp, s.Now()
	}
	return nil
}

func (s *Service) sondar(ctx context.Context, fn func(context.Context) error) error {
	ctx, cancela := context.WithTimeout(ctx, statusTempoSondagem)
	defer cancela()
	return fn(ctx)
}

// medirComponentes observa e confirma cada componente. Chamada com a rodada fechada.
func (s *Service) medirComponentes(ctx context.Context) map[string]string {
	m := &s.status
	// se este código roda, a API está no ar: só a falta de folga da VPS (duas rodadas) ou os erros (dois minutos) a deixam instável
	sistema := statusOperacional
	if s.semFolga() {
		sistema = statusDegradado
	}
	obsBanco := statusOperacional
	if err := s.sondar(ctx, s.db.Ping); err != nil {
		slog.WarnContext(ctx, "status público: o banco não respondeu", "err", err)
		obsBanco = statusFora
	}

	if obsBanco == statusOperacional {
		var conectou bool
		err := s.sondar(ctx, func(ctx context.Context) error {
			return s.db.SysTx(ctx, func(tx pgx.Tx) error {
				return tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM plataforma_whatsapp_estado WHERE da_plataforma AND conectou_antes)`).Scan(&conectou)
			})
		})
		if err != nil {
			slog.WarnContext(ctx, "status público: não leu o número do WhatsApp", "err", err)
		} else {
			m.temNumero = conectou
		}
	}
	// o estado do número vem da Evolution (só leitura); o que o webhook gravou pode estar velho e não serve de prova
	obsWA := statusSemInfo
	if m.temNumero && s.provWA != nil {
		var est whatsapp.Estado
		err := s.sondar(ctx, func(ctx context.Context) error {
			var err error
			est, err = s.provWA.Estado(ctx)
			return err
		})
		switch {
		case err != nil:
			slog.WarnContext(ctx, "status público: não consultou o WhatsApp", "err", err)
		case est.Conectado:
			obsWA = statusOperacional
		case est.Situacao == "conectando":
			obsWA = statusDegradado
		default:
			obsWA = statusFora
		}
	}

	// contêineres do próprio produto (a VPS é dividida: os de outros projetos não contam)
	_ = s.sondar(ctx, func(ctx context.Context) error {
		cs, _ := s.conteineres(ctx)
		for _, c := range cs {
			ruim := ""
			switch c.Saudavel {
			case "critico":
				ruim = statusFora
			case "atencao":
				ruim = statusDegradado
			default:
				continue
			}
			switch c.Nome {
			case "nitrous-postgres":
				obsBanco = piorStatus(obsBanco, ruim)
			case "nitrous-evolution":
				obsWA = piorStatus(obsWA, ruim)
			}
		}
		return nil
	})

	agora := s.Now()
	sistema = m.confirmar(compSistema, sistema, statusOperacional, agora)
	if s.req.Instavel(time.Now()) {
		sistema = piorStatus(sistema, statusDegradado)
	}
	comp := map[string]string{compSistema: sistema, compBanco: m.confirmar(compBanco, obsBanco, statusSemInfo, agora)}
	if m.temNumero && s.provWA != nil { // sem provedor configurado o componente não existe
		comp[compWhatsApp] = m.confirmar(compWhatsApp, obsWA, statusSemInfo, agora)
	}
	return comp
}

// semFolga lê só o disco e a memória. Não usa o coletor do CD-03: ele guarda a leitura anterior para calcular CPU e rede, e uma
// leitura extra estragaria a amostra de um minuto que o console grava.
func (s *Service) semFolga() bool {
	if s.cfg.ProcDir == "" {
		return false
	}
	var a AmostraVPS
	if total, disp, err := lerMeminfo(s.cfg.ProcDir); err == nil {
		a.MemTotal, a.MemUsada = total, total-disp
	}
	if total, usado, ok := medirDisco(s.cfg.DiscoPath); ok {
		a.DiscoTotal, a.DiscoUsado = total, usado
	}
	return a.DiscoPct() >= 95 || a.MemPct() >= 92
}

func lerDocumentoStatus(ctx context.Context, tx pgx.Tx, travar bool) (documentoStatus, error) {
	d := documentoStatus{Incidentes: []incidenteStatus{}}
	q := `SELECT valor FROM plataforma_config WHERE chave = $1`
	if travar {
		// cria a linha antes de travar: duas primeiras gravações ao mesmo tempo esperam uma pela outra
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_config (chave, valor) VALUES ($1, '{}') ON CONFLICT (chave) DO NOTHING`, chaveStatus); err != nil {
			return d, err
		}
		q += ` FOR UPDATE`
	}
	var v string
	err := tx.QueryRow(ctx, q, chaveStatus).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, nil
	}
	if err != nil {
		return d, err
	}
	if err := json.Unmarshal([]byte(v), &d); err != nil {
		return d, err
	}
	if d.Incidentes == nil {
		d.Incidentes = []incidenteStatus{}
	}
	return d, nil
}

// ---------- Console (só o dono) ----------

type IncidenteConsole struct {
	ID           uuid.UUID            `json:"id"`
	Tipo         string               `json:"tipo" enum:"incidente,manutencao"`
	Impacto      string               `json:"impacto" enum:"degradado,fora,manutencao"`
	Titulo       string               `json:"titulo"`
	Componentes  []string             `json:"componentes" nullable:"false"`
	Inicio       time.Time            `json:"inicio"`
	Fim          *time.Time           `json:"fim,omitempty"`
	Atualizacoes []AtualizacaoPublica `json:"atualizacoes" nullable:"false"`
	AvisoNoERP   bool                 `json:"aviso_no_erp" doc:"Há uma faixa desta manutenção em vigor no ERP"`
}

type ComponenteConsole struct {
	ID     string `json:"id"`
	Nome   string `json:"nome"`
	Estado string `json:"estado" enum:"operacional,degradado,fora,manutencao,sem_informacao,sem_medicao"`
}

type StatusConsole struct {
	Publicada    bool                `json:"publicada"`
	Link         string              `json:"link" doc:"Onde a página pública abre (NITROUS_STATUS_URL ou <app>/status)"`
	VerificadoEm *time.Time          `json:"verificado_em,omitempty"`
	Componentes  []ComponenteConsole `json:"componentes" nullable:"false"`
	Incidentes   []IncidenteConsole  `json:"incidentes" nullable:"false"`
	// CD-31
	Disponibilidade []DisponibilidadeMensal `json:"disponibilidade" nullable:"false" doc:"Por mês, do mais novo para o mais antigo; só na leitura da tela"`
}

func (s *Service) linkStatus() string {
	if s.statusURL != "" {
		return s.statusURL
	}
	return strings.TrimRight(s.appURL, "/") + "/status"
}

func (s *Service) statusConsole(doc documentoStatus) StatusConsole {
	agora := s.Now()
	out := StatusConsole{Publicada: doc.Publicada, Link: s.linkStatus(), Componentes: []ComponenteConsole{}, Incidentes: []IncidenteConsole{}, Disponibilidade: []DisponibilidadeMensal{}}
	s.status.mu.Lock()
	estados := map[string]string{}
	for _, c := range s.status.componentesAgora(agora) {
		estados[c.ID] = c.Estado
	}
	if !s.status.verificado.IsZero() {
		v := s.status.verificado
		out.VerificadoEm = &v
	}
	s.status.mu.Unlock()
	for _, c := range statusNomes {
		e := estados[c.id]
		if e == "" {
			e = "sem_medicao"
		}
		out.Componentes = append(out.Componentes, ComponenteConsole{ID: c.id, Nome: c.nome, Estado: e})
	}
	todos := slices.Clone(doc.Incidentes)
	sort.SliceStable(todos, func(a, b int) bool { return todos[a].Inicio.After(todos[b].Inicio) })
	for _, i := range todos {
		c := IncidenteConsole{ID: i.ID, Tipo: i.Tipo, Impacto: i.Impacto, Titulo: i.Titulo, Componentes: i.Componentes, Inicio: i.Inicio, Fim: i.Fim, Atualizacoes: []AtualizacaoPublica{}}
		for _, a := range i.Atualizacoes {
			c.Atualizacoes = append(c.Atualizacoes, AtualizacaoPublica(a))
		}
		out.Incidentes = append(out.Incidentes, c)
	}
	return out
}

// Status é a tela do console. Só lê a memória e o documento: não mede nada.
func (s *Service) Status(ctx context.Context) (StatusConsole, error) {
	if _, err := s.Dono(ctx); err != nil {
		return StatusConsole{}, err
	}
	var doc documentoStatus
	var meses []DisponibilidadeMensal
	var noAr []uuid.UUID
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var err error
		if doc, err = lerDocumentoStatus(ctx, tx, false); err != nil {
			return err
		}
		if meses, err = s.disponibilidadeMensal(ctx, tx, doc); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT id FROM plataforma_avisos WHERE encerrado_em IS NULL AND termina_em > $1`, s.Now())
		if err != nil {
			return err
		}
		noAr, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		return err
	}); err != nil {
		return StatusConsole{}, err
	}
	out := s.statusConsole(doc)
	out.Disponibilidade = meses
	for i := range out.Incidentes {
		for _, d := range doc.Incidentes {
			if d.ID == out.Incidentes[i].ID && d.AvisoID != nil {
				out.Incidentes[i].AvisoNoERP = slices.Contains(noAr, *d.AvisoID)
			}
		}
	}
	return out, nil
}

// gravarStatus é o único caminho de escrita: dono, motivo, linha travada, auditoria na mesma transação e memória atualizada depois.
func (s *Service) gravarStatus(ctx context.Context, motivo string, mudar func(pgx.Tx, *documentoStatus, time.Time) (Acao, error)) (StatusConsole, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return StatusConsole{}, err
	}
	motivo, err = motivoObrigatorio(motivo)
	if err != nil {
		return StatusConsole{}, err
	}
	var doc documentoStatus
	var publicadaAntes bool
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var err error
		if doc, err = lerDocumentoStatus(ctx, tx, true); err != nil {
			return err
		}
		publicadaAntes = doc.Publicada
		doc.Revisao++
		acao, err := mudar(tx, &doc, s.Now())
		if err != nil {
			return err
		}
		b, err := json.Marshal(doc)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE plataforma_config SET valor = $2, atualizado_em = now() WHERE chave = $1`, chaveStatus, string(b)); err != nil {
			return err
		}
		acao.AlvoTipo, acao.Motivo = "status", motivo
		return s.auditarTx(ctx, tx, d, acao)
	})
	if err != nil {
		return StatusConsole{}, err
	}
	s.status.mu.Lock()
	s.status.aplicar(doc)
	if !s.status.doc.Publicada {
		s.status.componentes, s.status.verificado = nil, time.Time{}
	}
	s.status.mu.Unlock()
	if doc.Publicada && !publicadaAntes { // acabou de publicar: já mede, para a página não abrir vazia
		// contexto próprio: o dono fechar a tela não pode virar «fora» por sondagem cancelada
		rctx, cancela := context.WithTimeout(context.WithoutCancel(ctx), statusPrazoPublicacao)
		defer cancela()
		if err := s.VerificarStatus(rctx); err != nil {
			slog.WarnContext(ctx, "status público: verificação depois de publicar", "err", err)
		}
	}
	return s.statusConsole(doc), nil
}

type PublicarStatusEntrada struct {
	Publicada bool   `json:"publicada"`
	Motivo    string `json:"motivo" minLength:"10" maxLength:"300"`
}

func (s *Service) PublicarStatus(ctx context.Context, in PublicarStatusEntrada) (StatusConsole, error) {
	return s.gravarStatus(ctx, in.Motivo, func(_ pgx.Tx, d *documentoStatus, _ time.Time) (Acao, error) {
		d.Publicada = in.Publicada
		nome := "status.publicar"
		if !in.Publicada {
			nome = "status.despublicar"
		}
		return Acao{Nome: nome, AlvoNome: "página de status"}, nil
	})
}

type IncidenteEntrada struct {
	Tipo        string   `json:"tipo" enum:"incidente,manutencao"`
	Impacto     string   `json:"impacto,omitempty" required:"false" enum:"degradado,fora" doc:"Apenas para incidente; manutenção sempre é «manutencao»"`
	Titulo      string   `json:"titulo" minLength:"3" maxLength:"120" doc:"Texto público"`
	Texto       string   `json:"texto" minLength:"3" maxLength:"1000" doc:"Texto público"`
	Componentes []string `json:"componentes" minItems:"1" maxItems:"3" enum:"sistema,banco,whatsapp" nullable:"false"`
	Inicio      string   `json:"inicio,omitempty" required:"false" doc:"AAAA-MM-DDTHH:MM no horário de Brasília; vazio: agora"`
	Motivo      string   `json:"motivo" minLength:"10" maxLength:"300"`
}

func (s *Service) CriarIncidente(ctx context.Context, in IncidenteEntrada) (StatusConsole, error) {
	return s.gravarStatus(ctx, in.Motivo, func(_ pgx.Tx, d *documentoStatus, agora time.Time) (Acao, error) {
		titulo, texto := strings.TrimSpace(in.Titulo), strings.TrimSpace(in.Texto)
		campos := map[string]string{}
		if utf8.RuneCountInString(titulo) < 3 {
			campos["titulo"] = "Informe o título."
		}
		if utf8.RuneCountInString(texto) < 3 {
			campos["texto"] = "Descreva o ocorrido."
		}
		impacto := in.Impacto
		if in.Tipo == statusManutencao {
			impacto = statusManutencao
		} else if impacto == "" {
			impacto = statusDegradado
		}
		comp := []string{}
		for _, c := range statusNomes {
			if slices.Contains(in.Componentes, c.id) {
				comp = append(comp, c.id)
			}
		}
		if len(comp) == 0 {
			campos["componentes"] = "Escolha ao menos um componente."
		}
		inicio := agora
		if v := strings.TrimSpace(in.Inicio); v != "" {
			t, err := time.ParseInLocation("2006-01-02T15:04", v, br.Local())
			if err != nil {
				campos["inicio"] = "Data e hora inválidas."
			} else if t.Before(agora.AddDate(-1, 0, 0)) || t.After(agora.AddDate(1, 0, 0)) {
				campos["inicio"] = "Use uma data a menos de um ano de hoje."
			}
			inicio = t
		}
		if len(campos) > 0 {
			return Acao{}, apperr.Invalid(campos)
		}
		// o documento não cresce sem limite: sai o encerrado mais antigo
		for len(d.Incidentes) >= maxIncidentes {
			velho := slices.IndexFunc(d.Incidentes, func(i incidenteStatus) bool { return i.Fim != nil })
			if velho < 0 {
				return Acao{}, apperr.Conflict("Há incidentes abertos demais. Encerre algum antes de abrir outro.")
			}
			d.Incidentes = slices.Delete(d.Incidentes, velho, velho+1)
		}
		inc := incidenteStatus{ID: uuid.Must(uuid.NewV7()), Tipo: in.Tipo, Impacto: impacto, Titulo: titulo, Componentes: comp, Inicio: inicio, Atualizacoes: []atualizacaoStatus{{Em: agora, Texto: texto}}}
		d.Incidentes = append(d.Incidentes, inc)
		return Acao{Nome: "status.incidente_criar", AlvoNome: titulo, Dados: inc}, nil
	})
}

type AtualizarIncidenteEntrada struct {
	Texto    string `json:"texto" minLength:"3" maxLength:"1000" doc:"Texto público"`
	Encerrar bool   `json:"encerrar,omitempty" required:"false"`
	Motivo   string `json:"motivo" minLength:"10" maxLength:"300"`
}

func (s *Service) AtualizarIncidente(ctx context.Context, id uuid.UUID, in AtualizarIncidenteEntrada) (StatusConsole, error) {
	return s.gravarStatus(ctx, in.Motivo, func(tx pgx.Tx, d *documentoStatus, agora time.Time) (Acao, error) {
		i := slices.IndexFunc(d.Incidentes, func(x incidenteStatus) bool { return x.ID == id })
		if i < 0 {
			return Acao{}, apperr.NotFound("Incidente")
		}
		inc := &d.Incidentes[i]
		texto := strings.TrimSpace(in.Texto)
		if utf8.RuneCountInString(texto) < 3 {
			return Acao{}, apperr.Invalid(map[string]string{"texto": "Informe a atualização."})
		}
		if inc.Fim != nil {
			return Acao{}, apperr.Conflict("Este incidente já foi encerrado.")
		}
		if len(inc.Atualizacoes) >= maxAtualizacoes {
			if !in.Encerrar {
				return Acao{}, apperr.Conflict("Este incidente já tem atualizações demais. Encerre-o e abra outro.")
			}
			inc.Atualizacoes = inc.Atualizacoes[1:]
		}
		inc.Atualizacoes = append(inc.Atualizacoes, atualizacaoStatus{Em: agora, Texto: texto})
		if in.Encerrar {
			fim := agora
			if fim.Before(inc.Inicio) { // manutenção cancelada antes de começar
				fim = inc.Inicio
			}
			inc.Fim = &fim
			if err := encerrarAvisoDe(ctx, tx, inc.AvisoID); err != nil {
				return Acao{}, err
			}
		} else if inc.Tipo == statusManutencao {
			if err := atualizarAvisoDe(ctx, tx, inc.AvisoID, textoDaFaixa(*inc)); err != nil {
				return Acao{}, err
			}
		}
		return Acao{Nome: "status.incidente_atualizar", AlvoNome: inc.Titulo, Dados: map[string]any{"id": id, "texto": texto, "encerrado": in.Encerrar}}, nil
	})
}

type ApagarIncidenteEntrada struct {
	Motivo string `json:"motivo" minLength:"10" maxLength:"300"`
}

func (s *Service) ApagarIncidente(ctx context.Context, id uuid.UUID, in ApagarIncidenteEntrada) (StatusConsole, error) {
	return s.gravarStatus(ctx, in.Motivo, func(tx pgx.Tx, d *documentoStatus, _ time.Time) (Acao, error) {
		i := slices.IndexFunc(d.Incidentes, func(x incidenteStatus) bool { return x.ID == id })
		if i < 0 {
			return Acao{}, apperr.NotFound("Incidente")
		}
		inc := d.Incidentes[i]
		d.Incidentes = slices.Delete(d.Incidentes, i, i+1)
		if err := encerrarAvisoDe(ctx, tx, inc.AvisoID); err != nil {
			return Acao{}, err
		}
		return Acao{Nome: "status.incidente_apagar", AlvoNome: inc.Titulo, Dados: inc}, nil
	})
}

type AvisoDaManutencaoEntrada struct {
	TerminaEm string `json:"termina_em" doc:"Até quando a faixa fica no ERP: AAAA-MM-DDTHH:MM no horário de Brasília"`
	Motivo    string `json:"motivo" minLength:"10" maxLength:"300"`
}

// AvisarManutencao publica no ERP de todas as empresas a faixa de uma manutenção programada, uma vez (CD-31).
func (s *Service) AvisarManutencao(ctx context.Context, id uuid.UUID, in AvisoDaManutencaoEntrada) (StatusConsole, error) {
	dono, err := s.Dono(ctx)
	if err != nil {
		return StatusConsole{}, err
	}
	return s.gravarStatus(ctx, in.Motivo, func(tx pgx.Tx, d *documentoStatus, agora time.Time) (Acao, error) {
		i := slices.IndexFunc(d.Incidentes, func(x incidenteStatus) bool { return x.ID == id })
		if i < 0 {
			return Acao{}, apperr.NotFound("Incidente")
		}
		inc := &d.Incidentes[i]
		if inc.Tipo != statusManutencao {
			return Acao{}, apperr.Conflict("Só uma manutenção programada publica aviso no ERP.")
		}
		if inc.Fim != nil {
			return Acao{}, apperr.Conflict("Esta manutenção já foi encerrada.")
		}
		if inc.AvisoID != nil {
			var noAr bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM plataforma_avisos WHERE id = $1 AND encerrado_em IS NULL AND termina_em > $2)`, *inc.AvisoID, agora).Scan(&noAr); err != nil {
				return Acao{}, err
			}
			if noAr {
				return Acao{}, apperr.Conflict("O aviso desta manutenção já está no ERP.")
			}
		}
		fim, err := time.ParseInLocation("2006-01-02T15:04", strings.TrimSpace(in.TerminaEm), br.Local())
		if err != nil || !fim.After(inc.Inicio) {
			return Acao{}, apperr.Invalid(map[string]string{"termina_em": "Informe uma data e hora posteriores ao início da manutenção."})
		}
		aviso, entrada, err := s.prepararAviso(dono, AvisoEntrada{Titulo: inc.Titulo, Texto: textoDaFaixa(*inc), Nivel: "manutencao", TerminaEm: fim, Alvo: "todas", Motivo: in.Motivo})
		if err != nil {
			return Acao{}, err
		}
		if err := s.inserirAviso(ctx, tx, dono, aviso, entrada.Motivo); err != nil {
			return Acao{}, err
		}
		inc.AvisoID, inc.AvisoAte = &aviso.ID, &fim
		return Acao{Nome: "status.aviso_publicar", AlvoNome: inc.Titulo, Dados: map[string]any{"id": id, "aviso_id": aviso.ID}}, nil
	})
}

// textoDaFaixa é o texto da faixa no ERP: o início e a última atualização da manutenção.
func textoDaFaixa(inc incidenteStatus) string {
	texto := "Manutenção programada com início em " + br.DataHoraBREm(inc.Inicio) + "."
	if n := len(inc.Atualizacoes); n > 0 {
		texto += " " + inc.Atualizacoes[n-1].Texto
	}
	if r := []rune(texto); len(r) > 600 {
		texto = string(r[:599]) + "…"
	}
	return texto
}
