package plataforma

// CD-19: página pública de status. O público só vê, por componente, «operacional», «degradado», «fora» ou «manutencao», e os
// incidentes que o dono escreve no console. Nada de empresa, versão, host, erro, contagem ou métrica.
//
// O estado vem do que a plataforma já coleta (CD-03: /proc do host e contêineres; CD-05: medidor de requisições; ping do banco;
// WA-03: conexão do WhatsApp da plataforma), medido por uma rotina própria e guardado em memória. A rota pública só lê essa memória:
// visitante anônimo nunca dispara verificação nem consulta ao banco, e a página responde mesmo com o banco fora.
//
// A publicação e os incidentes ficam num documento JSON em plataforma_config (chave `status_pagina`). Desligada por padrão: 404.

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/jobs"
)

const (
	chaveStatus = "status_pagina"

	statusOperacional = "operacional"
	statusDegradado   = "degradado"
	statusFora        = "fora"
	statusManutencao  = "manutencao"

	compSistema  = "sistema"
	compBanco    = "banco"
	compWhatsApp = "whatsapp"

	statusIntervalo = 30 * time.Second
	// StatusValidade: medição mais velha que isto não é mostrada (nunca «operacional» com dado velho).
	StatusValidade = 3 * time.Minute

	statusHistorico     = 90 * 24 * time.Hour
	maxIncidentes       = 200
	maxAtualizacoes     = 50
	statusMinReqs       = 20
	statusTempoBancoMax = 2 * time.Second
)

// ordem fixa e nomes públicos dos componentes.
var statusNomes = []struct{ id, nome string }{
	{compSistema, "Sistema (site e aplicativo)"},
	{compBanco, "Banco de dados"},
	{compWhatsApp, "Mensagens por WhatsApp"},
}

// gravidade para juntar medição e incidente: a manutenção declarada pelo dono vale sobre o resto.
var statusPeso = map[string]int{statusOperacional: 0, statusDegradado: 1, statusFora: 2, statusManutencao: 3}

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
}

type documentoStatus struct {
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
	return out
}

// ---------- Memória ----------

type memoriaStatus struct {
	mu          sync.Mutex
	carregada   bool
	doc         documentoStatus
	verificado  time.Time
	componentes map[string]string // id -> estado medido; só os componentes que existem nesta instalação
}

// ---------- Resposta pública ----------

type ComponentePublico struct {
	ID     string `json:"id" enum:"sistema,banco,whatsapp"`
	Nome   string `json:"nome"`
	Estado string `json:"estado" enum:"operacional,degradado,fora,manutencao"`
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
		return StatusPublico{}, apperr.Indisponivel("Ainda não há informação de status. Tente de novo em instantes.", 5*time.Second)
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
			p.Atualizacoes = append(p.Atualizacoes, AtualizacaoPublica{Em: a.Em, Texto: a.Texto})
		}
		out.Incidentes = append(out.Incidentes, p)
	}
	return out, nil
}

// ---------- Verificação automática ----------

// IniciarStatus mede os componentes já na subida e depois a cada 30 s.
func (s *Service) IniciarStatus(ctx context.Context) <-chan struct{} {
	return jobs.Periodica(ctx, jobs.Rotina{Rotulo: "console: status público", AtrasoInicial: time.Second, Intervalo: statusIntervalo}, s.VerificarStatus)
}

// VerificarStatus mede os componentes e relê o documento. Com o banco fora, o banco fica «fora» e a última publicação conhecida vale.
func (s *Service) VerificarStatus(ctx context.Context) error {
	agora := s.Now()
	comp := map[string]string{compSistema: s.estadoSistema(ctx, agora), compBanco: statusOperacional}

	pctx, cancela := context.WithTimeout(ctx, statusTempoBancoMax)
	defer cancela()
	var doc documentoStatus
	var waEstado string
	var waQueda, waConectou bool
	err := s.db.Ping(pctx)
	if err == nil {
		err = s.db.SysTx(pctx, func(tx pgx.Tx) error {
			var err error
			if doc, err = lerDocumentoStatus(pctx, tx, false); err != nil {
				return err
			}
			err = tx.QueryRow(pctx, `SELECT estado, em_queda, conectou_antes FROM plataforma_whatsapp_estado WHERE da_plataforma ORDER BY atualizado_em DESC LIMIT 1`).Scan(&waEstado, &waQueda, &waConectou)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			return err
		})
	}
	bancoOK := err == nil
	if !bancoOK {
		comp[compBanco] = statusFora
	}
	// o WhatsApp só aparece onde a plataforma tem um número que já conectou
	if waConectou {
		switch {
		case waEstado == "open":
			comp[compWhatsApp] = statusOperacional
		case waEstado == "close" || waQueda:
			comp[compWhatsApp] = statusFora
		default:
			comp[compWhatsApp] = statusDegradado
		}
	}
	// contêineres do próprio produto (a VPS é dividida: os de outros projetos não contam)
	if cs, ok := s.conteineres(pctx); ok {
		for _, c := range cs {
			id := ""
			switch c.Nome {
			case "nitrous-postgres":
				id = compBanco
			case "nitrous-evolution":
				id = compWhatsApp
			}
			if _, existe := comp[id]; !existe {
				continue
			}
			switch c.Saudavel {
			case "critico":
				comp[id] = piorStatus(comp[id], statusFora)
			case "atencao":
				comp[id] = piorStatus(comp[id], statusDegradado)
			}
		}
	}

	s.status.mu.Lock()
	defer s.status.mu.Unlock()
	if bancoOK {
		s.status.doc, s.status.carregada = doc, true
	} else if antes, ok := s.status.componentes[compWhatsApp]; ok {
		comp[compWhatsApp] = antes
	}
	s.status.componentes, s.status.verificado = comp, agora
	return nil
}

// estadoSistema: se este código roda, a API está no ar; fica «degradado» com muitos erros 5xx no último minuto fechado (CD-05) ou
// com a VPS sem folga de disco ou de memória (CD-03).
func (s *Service) estadoSistema(ctx context.Context, agora time.Time) string {
	a := s.req.UltimaFechada()
	if a.Reqs >= statusMinReqs && a.Erros5xx*20 >= a.Reqs { // 5% ou mais
		return statusDegradado
	}
	if v := s.col.Coletar(ctx, agora); v.Disponivel && (v.DiscoPct() >= 95 || v.MemPct() >= 92) {
		return statusDegradado
	}
	return statusOperacional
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
}

type ComponenteConsole struct {
	ID     string `json:"id"`
	Nome   string `json:"nome"`
	Estado string `json:"estado" enum:"operacional,degradado,fora,manutencao,sem_medicao"`
}

type StatusConsole struct {
	Publicada    bool                `json:"publicada"`
	Endereco     string              `json:"endereco" doc:"Endereço público da página (NITROUS_STATUS_URL ou <app>/status)"`
	VerificadoEm *time.Time          `json:"verificado_em,omitempty"`
	Componentes  []ComponenteConsole `json:"componentes" nullable:"false"`
	Incidentes   []IncidenteConsole  `json:"incidentes" nullable:"false"`
}

func (s *Service) enderecoStatus() string {
	if s.statusURL != "" {
		return s.statusURL
	}
	return strings.TrimRight(s.appURL, "/") + "/status"
}

func (s *Service) statusConsole(doc documentoStatus) StatusConsole {
	agora := s.Now()
	out := StatusConsole{Publicada: doc.Publicada, Endereco: s.enderecoStatus(), Componentes: []ComponenteConsole{}, Incidentes: []IncidenteConsole{}}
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
			c.Atualizacoes = append(c.Atualizacoes, AtualizacaoPublica{Em: a.Em, Texto: a.Texto})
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
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var err error
		doc, err = lerDocumentoStatus(ctx, tx, false)
		return err
	}); err != nil {
		return StatusConsole{}, err
	}
	return s.statusConsole(doc), nil
}

// gravarStatus é o único caminho de escrita: dono, motivo, linha travada, auditoria na mesma transação e memória atualizada depois.
func (s *Service) gravarStatus(ctx context.Context, motivo string, mudar func(*documentoStatus, time.Time) (Acao, error)) (StatusConsole, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return StatusConsole{}, err
	}
	motivo, err = motivoObrigatorio(motivo)
	if err != nil {
		return StatusConsole{}, err
	}
	var doc documentoStatus
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var err error
		if doc, err = lerDocumentoStatus(ctx, tx, true); err != nil {
			return err
		}
		acao, err := mudar(&doc, s.Now())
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
	s.status.doc, s.status.carregada = doc, true
	semMedicao := s.status.verificado.IsZero()
	s.status.mu.Unlock()
	if semMedicao { // logo após a subida: a tela do dono não fica em branco
		if err := s.VerificarStatus(ctx); err != nil {
			return StatusConsole{}, err
		}
	}
	return s.statusConsole(doc), nil
}

type PublicarStatusEntrada struct {
	Publicada bool   `json:"publicada"`
	Motivo    string `json:"motivo" minLength:"10" maxLength:"300"`
}

func (s *Service) PublicarStatus(ctx context.Context, in PublicarStatusEntrada) (StatusConsole, error) {
	return s.gravarStatus(ctx, in.Motivo, func(d *documentoStatus, _ time.Time) (Acao, error) {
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
	Impacto     string   `json:"impacto,omitempty" required:"false" enum:"degradado,fora" doc:"Só para incidente; manutenção sempre fica «manutencao»"`
	Titulo      string   `json:"titulo" minLength:"3" maxLength:"120" doc:"Texto público"`
	Texto       string   `json:"texto" minLength:"3" maxLength:"1000" doc:"Texto público"`
	Componentes []string `json:"componentes" minItems:"1" maxItems:"3" enum:"sistema,banco,whatsapp" nullable:"false"`
	Inicio      string   `json:"inicio,omitempty" required:"false" doc:"AAAA-MM-DDTHH:MM no horário de Brasília; vazio = agora"`
	Motivo      string   `json:"motivo" minLength:"10" maxLength:"300"`
}

func (s *Service) CriarIncidente(ctx context.Context, in IncidenteEntrada) (StatusConsole, error) {
	return s.gravarStatus(ctx, in.Motivo, func(d *documentoStatus, agora time.Time) (Acao, error) {
		titulo, texto := strings.TrimSpace(in.Titulo), strings.TrimSpace(in.Texto)
		campos := map[string]string{}
		if len(titulo) < 3 {
			campos["titulo"] = "Informe o título."
		}
		if len(texto) < 3 {
			campos["texto"] = "Descreva o que está acontecendo."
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
	return s.gravarStatus(ctx, in.Motivo, func(d *documentoStatus, agora time.Time) (Acao, error) {
		i := slices.IndexFunc(d.Incidentes, func(x incidenteStatus) bool { return x.ID == id })
		if i < 0 {
			return Acao{}, apperr.NotFound("Incidente")
		}
		inc := &d.Incidentes[i]
		texto := strings.TrimSpace(in.Texto)
		if len(texto) < 3 {
			return Acao{}, apperr.Invalid(map[string]string{"texto": "Escreva a atualização."})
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
		}
		return Acao{Nome: "status.incidente_atualizar", AlvoNome: inc.Titulo, Dados: map[string]any{"id": id, "texto": texto, "encerrado": in.Encerrar}}, nil
	})
}

type ApagarIncidenteEntrada struct {
	Motivo string `json:"motivo" minLength:"10" maxLength:"300"`
}

func (s *Service) ApagarIncidente(ctx context.Context, id uuid.UUID, in ApagarIncidenteEntrada) (StatusConsole, error) {
	return s.gravarStatus(ctx, in.Motivo, func(d *documentoStatus, _ time.Time) (Acao, error) {
		i := slices.IndexFunc(d.Incidentes, func(x incidenteStatus) bool { return x.ID == id })
		if i < 0 {
			return Acao{}, apperr.NotFound("Incidente")
		}
		inc := d.Incidentes[i]
		d.Incidentes = slices.Delete(d.Incidentes, i, i+1)
		return Acao{Nome: "status.incidente_apagar", AlvoNome: inc.Titulo, Dados: inc}, nil
	})
}
