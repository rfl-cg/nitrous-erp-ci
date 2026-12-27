// Package webhooks é o canal «webhooks de saída» da base de eventos (W-03): a empresa cadastra um endereço HTTPS e os
// tipos de evento que quer receber; o consumidor «webhooks» do despachante envia cada evento assinado com HMAC-SHA256,
// repete com espera crescente, guarda o histórico de cada entrega e desliga o webhook depois de muitas falhas.
//
// O segredo é cifrado no cofre e só aparece uma vez (ao criar e ao girar). A proteção contra SSRF vem de platform/rede,
// a mesma do SMTP próprio. Plano: docs/modulos/eventos-webhooks.md (W-03).
package webhooks

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/token"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/segredo"
)

const (
	// Nome do consumidor no despachante de eventos.
	Nome = "webhooks"

	permissao = "config.webhooks"
	// permissaoVer só lê (webhooks, tipos de evento e entregas, sem o segredo); entra no escopo mcp:read (MCP-37).
	permissaoVer = "config.webhooks.ver"

	// LimiteEnvio é o tempo máximo de uma chamada ao destino (conexão, resposta e leitura).
	LimiteEnvio = 10 * time.Second
	// FalhasParaDesligar: entregas desistidas seguidas (sem nenhum sucesso no meio) que desligam o webhook.
	FalhasParaDesligar = 20
	// DiasSoFalha: tempo só com falha (sem nenhum sucesso) que desliga o webhook.
	DiasSoFalha = 3
	// ValidadeSegredoAntigo: depois de girar, o segredo antigo continua assinando por este tempo.
	ValidadeSegredoAntigo = 24 * time.Hour

	// OrigemManual é o webhook cadastrado na tela; as outras origens são da automação aberta (automacao.go).
	OrigemManual = "manual"

	maxWebhooks    = 50
	maxEventos     = 200
	tamTrecho      = 2000
	limiteResposta = 64 << 10
	maxCorpo       = 256 << 10
	testesMax      = 10
	testesJanela   = 10 * time.Minute
	autoMax        = 60 // assinaturas (e, à parte, exemplos) por empresa a cada 10 minutos
)

// Service cadastra e consulta os webhooks da empresa. Handler HTTP e ferramentas MCP chamam estes mesmos métodos.
type Service struct {
	db     *db.DB
	cofre  *segredo.Cofre
	mail   mail.Sender
	appURL string
	testes *limite.Limitador
	auto   *limite.Limitador // CON-06: assinar e enviar exemplo, por empresa

	mu           sync.RWMutex
	politica     rede.Politica
	permitirHTTP bool
	limiteEnvio  time.Duration
	cliente      *http.Client

	desp *eventos.Despachante
	// Agora existe para os testes (relógio das regras de «3 dias só com falha»).
	Agora func() time.Time
}

// New monta o serviço. Fora de produção (producao=false) aceita http e endereços locais; metadados de nuvem ficam sempre
// proibidos. mail e appURL servem ao aviso de desligamento (pode ser nil: só não avisa por e-mail).
func New(d *db.DB, cofre *segredo.Cofre, m mail.Sender, appURL string, producao bool) *Service {
	s := &Service{limiteEnvio: LimiteEnvio, db: d, cofre: cofre, mail: m, appURL: strings.TrimRight(appURL, "/"), testes: limite.NovoLimitador(testesMax, testesJanela), auto: limite.NovoLimitador(autoMax, testesJanela), Agora: time.Now}
	s.Configurar(producao)
	return s
}

// Configurar liga ou desliga o modo de produção (só https e só endereço público). Os testes alternam o modo.
func (s *Service) Configurar(producao bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.politica = rede.Politica{PermitirLocal: !producao}
	s.permitirHTTP = !producao
	s.cliente = s.politica.Cliente(s.limiteEnvio)
}

// DefinirLimite troca o tempo máximo de uma chamada ao destino (só os testes).
func (s *Service) DefinirLimite(d time.Duration) {
	s.mu.Lock()
	s.limiteEnvio = d
	s.mu.Unlock()
	s.mu.RLock()
	producao := !s.politica.PermitirLocal
	s.mu.RUnlock()
	s.Configurar(producao)
}

// ComDespachante liga o «reenviar» ao despachante de eventos.
func (s *Service) ComDespachante(d *eventos.Despachante) { s.desp = d }

// maxTentativas é o limite de tentativas do despachante (o que o histórico mostra como «3 de 10»).
func (s *Service) maxTentativas() int {
	if s.desp != nil {
		return s.desp.Cfg.MaxTentativas
	}
	return eventos.ConfigPadrao().MaxTentativas
}

func (s *Service) modo() (rede.Politica, bool, *http.Client, time.Duration) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.politica, s.permitirHTTP, s.cliente, s.limiteEnvio
}

// ---------- tipos da API ----------

// Webhook é o cadastro como a API mostra. Não tem o segredo: só os 4 últimos caracteres, para reconhecê-lo.
type Webhook struct {
	ID                 uuid.UUID  `json:"id"`
	Nome               string     `json:"nome"`
	URL                string     `json:"url"`
	LojaID             *uuid.UUID `json:"loja_id,omitempty" doc:"Vazio: eventos de todas as lojas"`
	LojaNome           string     `json:"loja_nome,omitempty"`
	Versao             int        `json:"versao" doc:"Versão do formato da carga que esta assinatura recebe"`
	Eventos            []string   `json:"eventos" doc:"Tipos exatos (nota.autorizada), grupos (nota.*) ou * (todos)"`
	Ativo              bool       `json:"ativo"`
	Origem             string     `json:"origem" enum:"manual,zapier,make,n8n,outro" doc:"manual: cadastrado na tela de Webhooks; as outras: criado pela automação aberta (CON-06)"`
	Situacao           string     `json:"situacao" enum:"ativo,com_falhas,pausado,desligado" doc:"desligado = o sistema desativou o webhook após muitas falhas"`
	DesligadoEm        *time.Time `json:"desligado_em,omitempty"`
	DesligadoMotivo    string     `json:"desligado_motivo,omitempty"`
	SegredoDica        string     `json:"segredo_dica" doc:"Os 4 últimos caracteres do segredo (o segredo em si nunca é devolvido)"`
	SegredoAnteriorAte *time.Time `json:"segredo_anterior_ate,omitempty" doc:"Até quando o segredo anterior continua assinando"`
	FalhasSeguidas     int        `json:"falhas_seguidas"`
	DesligaEm          int        `json:"desliga_em" doc:"Entregas abandonadas consecutivas que desativam o webhook"`
	UltimoSucessoEm    *time.Time `json:"ultimo_sucesso_em,omitempty"`
	UltimaEntregaEm    *time.Time `json:"ultima_entrega_em,omitempty"`
	Entregas7d         int        `json:"entregas_7d" doc:"Entregas com pelo menos uma tentativa nos últimos 7 dias (sem os testes)"`
	Sucesso7dPct       *int       `json:"sucesso_7d_pct,omitempty" doc:"% entregue nos últimos 7 dias; vazio quando não houve entrega"`
	LatenciaMediaMs    *int       `json:"latencia_media_ms,omitempty"`
	Canceladas         int        `json:"canceladas" doc:"Entregas canceladas (webhook pausado ou desativado) que o reenvio em lote devolve à fila"`
	CriadoPorNome      string     `json:"criado_por_nome,omitempty"`
	CriadoEm           time.Time  `json:"criado_em"`
	AtualizadoEm       time.Time  `json:"atualizado_em"`
}

// WebhookInput é o que se grava (cadastro e edição).
type WebhookInput struct {
	Nome    string     `json:"nome" minLength:"1" maxLength:"120"`
	URL     string     `json:"url" minLength:"1" maxLength:"2000" doc:"Endereço HTTPS público que recebe os eventos"`
	LojaID  *uuid.UUID `json:"loja_id,omitempty" doc:"Só eventos desta loja (vazio: todas)"`
	Versao  int        `json:"versao,omitempty" minimum:"0" maximum:"99" doc:"Versão do formato da carga (padrão 1)"`
	Eventos []string   `json:"eventos" minItems:"1" maxItems:"200" doc:"Tipos exatos, grupos (nota.*) ou * (todos); veja GET /webhooks/eventos"`
}

// WebhookCriado devolve o cadastro e o segredo, que só aparece nesta resposta.
type WebhookCriado struct {
	Webhook Webhook `json:"webhook"`
	Segredo string  `json:"segredo" doc:"Copie agora: o segredo não será exibido novamente. A rotação gera outro."`
}

// ---------- validação ----------

// Tipos devolve os tipos de evento que um webhook pode assinar (o catálogo sem os tipos internos).
func (s *Service) Tipos(ctx context.Context) ([]eventos.TipoEvento, error) {
	if err := perms.Require(ctx, permissao+"|"+permissaoVer); err != nil {
		return nil, err
	}
	return selecionaveis(), nil
}

func interno(tipo string) bool {
	return tipo == eventos.CobrancaPasso || tipo == eventos.SatisfacaoDevida || tipo == eventos.SatisfacaoNotaBaixa || tipo == eventos.AssinaturaLembrete || tipo == eventos.WebhookDesligado || tipo == eventos.IntegracaoReconectar || tipo == eventos.EstoqueSaldoAlterado || tipo == eventos.CanalPrivacidadeDados || strings.HasPrefix(tipo, "webhook.") || strings.HasPrefix(tipo, "exportacao_empresa.")
}

func selecionaveis() []eventos.TipoEvento {
	var out []eventos.TipoEvento
	for _, t := range eventos.Catalogo() {
		if !interno(t.Tipo) {
			out = append(out, t)
		}
	}
	return out
}

// casa diz se uma assinatura (tipo exato, grupo.* ou *) cobre o tipo de evento.
func casa(assinatura, tipo string) bool {
	switch {
	case assinatura == "*":
		return true
	case strings.HasSuffix(assinatura, ".*"):
		return strings.HasPrefix(tipo, strings.TrimSuffix(assinatura, "*"))
	}
	return assinatura == tipo
}

func normalizarEventos(f apperr.Fields, bruto []string) []string {
	if len(bruto) == 0 {
		f.Add("eventos", "Escolha pelo menos um evento.")
		return nil
	}
	if len(bruto) > maxEventos {
		f.Add("eventos", "Muitos eventos; use os grupos (venda.*) ou * para todos.")
		return nil
	}
	set := map[string]bool{}
	for _, e := range bruto {
		e = strings.ToLower(strings.TrimSpace(e))
		ok := false
		switch {
		case e == "*":
			ok = true
		case strings.HasSuffix(e, ".*"):
			for _, t := range selecionaveis() {
				ok = ok || casa(e, t.Tipo)
			}
		default:
			t, achou := eventos.Definir(e)
			ok = achou && !interno(t.Tipo)
		}
		if !ok {
			f.Add("eventos", fmt.Sprintf("O evento %q não existe no catálogo.", e))
			return nil
		}
		set[e] = true
	}
	if set["*"] {
		return []string{"*"}
	}
	out := make([]string, 0, len(set))
	for e := range set {
		out = append(out, e)
	}
	slices.Sort(out)
	return out
}

// portasInternas: serviços que nunca são um webhook (SSH, bancos, caches, SMTP…). Só valem em produção.
var portasInternas = map[string]bool{"21": true, "22": true, "23": true, "25": true, "53": true, "110": true, "111": true, "135": true, "139": true, "143": true,
	"445": true, "465": true, "587": true, "993": true, "995": true, "1433": true, "1521": true, "2049": true, "2375": true, "2376": true, "3306": true,
	"3389": true, "5432": true, "5984": true, "6379": true, "9200": true, "11211": true, "27017": true}

// semControle: a URL não leva caractere de controle (o detector comum, apperr.TemControle) nem espaço.
func semControle(v string) bool {
	return !apperr.TemControle(v) && !strings.ContainsFunc(v, unicode.IsSpace)
}

// validarURL confere o destino: HTTPS (http só fora de produção), sem usuário, nome ou IP público (em produção, com DNS).
// A conferência volta a ser feita a cada tentativa de entrega, com a conexão presa ao IP validado.
func (s *Service) validarURL(ctx context.Context, bruto string) (string, error) {
	bruto = strings.TrimSpace(bruto)
	f := apperr.Fields{}
	pol, http_, _, _ := s.modo()
	u, motivo := rede.ValidarURL(bruto, rede.Regras{SoHTTPS: !http_, ExigeHost: true, SemUsuario: true, SemFragmento: true, MaxBytes: 2000})
	switch {
	case motivo == rede.URLInvalida || motivo == rede.URLSemHost || !semControle(bruto):
		f.Add("url", "Informe um endereço completo, como https://exemplo.com/hooks/nitrous.")
	case motivo == rede.URLEsquema:
		f.Add("url", "O endereço deve começar com https://.")
	case motivo == rede.URLUsuario:
		f.Add("url", "O endereço não pode conter usuário e senha.")
	case motivo == rede.URLFragmento:
		f.Add("url", "O endereço não pode ter «#».")
	case motivo == rede.URLLonga:
		f.Add("url", "Endereço longo demais.")
	}
	if len(f) > 0 {
		return "", f.Err()
	}
	host := u.Hostname()
	if ip, err := netip.ParseAddr(host); err == nil {
		if pol.Proibido(ip) {
			f.Add("url", "Este endereço é interno e não é permitido (rede privada, localhost ou metadados de nuvem).")
		}
	} else if !pol.PermitirLocal {
		h := strings.ToLower(strings.TrimSuffix(host, "."))
		if h == "localhost" || strings.HasSuffix(h, ".localhost") || strings.HasSuffix(h, ".internal") || strings.HasSuffix(h, ".local") || !strings.Contains(h, ".") {
			f.Add("url", "Este endereço é interno e não é permitido.")
		} else if _, err := pol.Resolver(ctx, h); err != nil {
			f.Add("url", texto.Capitalizar(err.Error())+".")
		}
	}
	if !pol.PermitirLocal && portasInternas[u.Port()] {
		f.Add("url", "Esta porta não é permitida.")
	}
	if len(f) > 0 {
		return "", f.Err()
	}
	return u.String(), nil
}

// ---------- segredo ----------

func contextoSegredo(tenant, id uuid.UUID) string {
	return "webhook:" + tenant.String() + ":" + id.String()
}

func novoSegredo() (string, error) {
	return "whsec_" + token.Hex(24), nil
}

func dica(segredo string) string {
	if len(segredo) < 4 {
		return segredo
	}
	return segredo[len(segredo)-4:]
}

// ---------- acesso ----------

// exigir confere a permissão. Webhook é configuração da empresa toda: quem tem acesso só a algumas lojas não gerencia.
func (s *Service) exigir(ctx context.Context, tx pgx.Tx) error {
	return s.exigirCom(ctx, tx, permissao)
}

// exigirVer é o exigir das leituras: aceita também config.webhooks.ver, a permissão de só ver que o escopo mcp:read leva (MCP-37).
func (s *Service) exigirVer(ctx context.Context, tx pgx.Tx) error {
	return s.exigirCom(ctx, tx, permissao+"|"+permissaoVer)
}

func (s *Service) exigirCom(ctx context.Context, tx pgx.Tx, quais string) error {
	if err := perms.Require(ctx, quais); err != nil {
		return err
	}
	falta, err := perms.FaltaAlgumaLoja(ctx, tx)
	if err != nil {
		return err
	}
	if falta {
		return apperr.Forbidden("Webhooks são de toda a empresa: solicite a um usuário com acesso a todas as lojas.")
	}
	return nil
}

// assinaSQL é a condição «o webhook w recebe o evento» (versão, loja e tipos assinados): a mesma no envio e no reenvio das
// canceladas. Os argumentos são expressões SQL escritas no código (parâmetros ou colunas), nunca dado de fora.
func assinaSQL(versao, loja, tipo string) string {
	return `w.versao = ` + versao + ` AND (w.loja_id IS NULL OR w.loja_id = ` + loja + `)
		AND ('*' = ANY(w.eventos) OR ` + tipo + ` = ANY(w.eventos) OR (split_part(` + tipo + `, '.', 1) || '.*') = ANY(w.eventos))`
}

// canceladasSQL são as entregas canceladas do webhook w que o reenvio em lote devolve à fila: as que ainda existem (dentro da
// retenção) e que o webhook continua assinando.
var canceladasSQL = `FROM webhook_entregas d JOIN eventos ev ON ev.id = d.evento_id
	WHERE d.webhook_id = w.id AND d.estado = 'cancelada' AND NOT d.teste AND ` + assinaSQL("ev.versao", "ev.loja_id", "ev.tipo")

var colunasWebhook = `w.id, w.nome, w.url, w.loja_id, coalesce(l.nome, ''), w.versao, w.eventos, w.ativo, w.origem, w.desligado_auto_em, coalesce(w.desligado_motivo, ''),
	w.segredo_dica, CASE WHEN w.segredo_anterior_ate > now() THEN w.segredo_anterior_ate END, w.falhas_seguidas, w.ultimo_sucesso_em, w.ultima_entrega_em,
	w.criado_por_nome, w.criado_em, w.atualizado_em, coalesce(e.total, 0), coalesce(e.ok, 0), e.lat,
	EXISTS (SELECT 1 FROM webhook_entregas d WHERE d.webhook_id = w.id AND NOT d.teste AND ((d.estado = 'pendente' AND d.tentativas > 0)
	        OR (d.estado = 'falhou' AND d.ultima_tentativa_em > now() - interval '24 hours'))),
	(SELECT count(*) ` + canceladasSQL + `)`

const origemWebhook = `FROM webhooks w LEFT JOIN lojas l ON l.id = w.loja_id
	LEFT JOIN LATERAL (SELECT count(*) FILTER (WHERE d.tentativas > 0 AND d.estado <> 'cancelada') AS total, count(*) FILTER (WHERE d.estado = 'entregue') AS ok,
	        avg(d.latencia_ms) FILTER (WHERE d.estado = 'entregue') AS lat
	    FROM webhook_entregas d WHERE d.webhook_id = w.id AND NOT d.teste AND d.criado_em > now() - interval '7 days') e ON true`

func lerWebhook(r pgx.CollectableRow) (Webhook, error) {
	var w Webhook
	var total, ok int
	var lat *float64
	var falhando bool
	err := r.Scan(&w.ID, &w.Nome, &w.URL, &w.LojaID, &w.LojaNome, &w.Versao, &w.Eventos, &w.Ativo, &w.Origem, &w.DesligadoEm, &w.DesligadoMotivo,
		&w.SegredoDica, &w.SegredoAnteriorAte, &w.FalhasSeguidas, &w.UltimoSucessoEm, &w.UltimaEntregaEm,
		&w.CriadoPorNome, &w.CriadoEm, &w.AtualizadoEm, &total, &ok, &lat, &falhando, &w.Canceladas)
	if err != nil {
		return w, err
	}
	w.DesligaEm = FalhasParaDesligar
	w.Entregas7d = total
	if total > 0 {
		p := (ok*100 + total/2) / total
		w.Sucesso7dPct = &p
	}
	if lat != nil {
		m := int(*lat + 0.5)
		w.LatenciaMediaMs = &m
	}
	switch {
	case w.DesligadoEm != nil:
		w.Situacao = "desligado"
	case !w.Ativo:
		w.Situacao = "pausado"
	case w.FalhasSeguidas > 0 || falhando:
		w.Situacao = "com_falhas"
	default:
		w.Situacao = "ativo"
	}
	return w, nil
}

// enderecoVisivel é o endereço do destino como quem lê pode vê-lo: inteiro para quem tem config.webhooks; só o esquema e o servidor para
// quem lê apenas com config.webhooks.ver (o escopo mcp:read), porque o caminho e a consulta do receptor às vezes levam um token (MCP-37).
func enderecoVisivel(ctx context.Context, url string) string {
	if perms.Has(ctx, permissao) {
		return url
	}
	return rede.MascararURL(url)
}

func lerWebhooks(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]Webhook, error) {
	rows, err := tx.Query(ctx, `SELECT `+colunasWebhook+` `+origemWebhook+` WHERE ($1::uuid IS NULL OR w.id = $1) ORDER BY w.criado_em DESC, w.id`,
		num.UUIDOuNil(id))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, lerWebhook)
}

// ---------- operações ----------

// Listar devolve os webhooks da empresa, com a taxa de sucesso dos últimos 7 dias.
func (s *Service) Listar(ctx context.Context) ([]Webhook, error) {
	var out []Webhook
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := s.exigirVer(ctx, tx); err != nil {
			return err
		}
		var err error
		out, err = lerWebhooks(ctx, tx, uuid.Nil)
		if out == nil {
			out = []Webhook{}
		}
		for i := range out {
			out[i].URL = enderecoVisivel(ctx, out[i].URL)
		}
		return err
	})
	return out, err
}

// Obter devolve um webhook.
func (s *Service) Obter(ctx context.Context, id uuid.UUID) (Webhook, error) {
	var out Webhook
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := s.exigirVer(ctx, tx); err != nil {
			return err
		}
		var err error
		out, err = obter(ctx, tx, id)
		out.URL = enderecoVisivel(ctx, out.URL)
		return err
	})
	return out, err
}

func obter(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Webhook, error) {
	l, err := lerWebhooks(ctx, tx, id)
	if err != nil {
		return Webhook{}, err
	}
	if len(l) == 0 {
		return Webhook{}, apperr.NotFound("Webhook")
	}
	return l[0], nil
}

type valida struct {
	Nome    string
	URL     string
	LojaID  *uuid.UUID
	Versao  int
	Eventos []string
}

// validar confere o formulário inteiro e devolve os campos já limpos. A loja é conferida na empresa (o RLS a esconde das outras).
func (s *Service) validar(ctx context.Context, tx pgx.Tx, in WebhookInput) (valida, error) {
	f := apperr.Fields{}
	v := valida{Nome: strings.TrimSpace(in.Nome), LojaID: in.LojaID, Versao: in.Versao}
	if v.Nome == "" || utf8.RuneCountInString(v.Nome) > 120 || apperr.TemControle(v.Nome) {
		f.Add("nome", "Informe o nome (até 120 caracteres).")
	}
	if v.Versao == 0 {
		v.Versao = 1
	}
	if v.Versao < 1 {
		f.Add("versao", "Versão inválida.")
	}
	v.Eventos = normalizarEventos(f, in.Eventos)
	if in.LojaID != nil {
		ok, err := db.ExistemTodos(ctx, tx, db.Lojas, []uuid.UUID{*in.LojaID})
		if err != nil {
			return v, err
		}
		if !ok {
			f.Add("loja_id", "Loja não encontrada.")
		}
	}
	u, err := s.validarURL(ctx, in.URL)
	if err != nil {
		if ae, ok := apperr.As(err); ok && ae.Kind == apperr.KindInvalid {
			for k, m := range ae.Fields {
				f.Add(k, m)
			}
		} else {
			return v, err
		}
	}
	v.URL = u
	return v, f.Err()
}

// Criar cadastra o webhook e devolve o segredo, mostrado só desta vez.
func (s *Service) Criar(ctx context.Context, in WebhookInput) (WebhookCriado, error) {
	return s.criar(ctx, in, OrigemManual)
}

func (s *Service) criar(ctx context.Context, in WebhookInput, origem string) (WebhookCriado, error) {
	p, err := perms.Principal(ctx)
	if err != nil {
		return WebhookCriado{}, err
	}
	var out WebhookCriado
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := s.exigir(ctx, tx); err != nil {
			return err
		}
		v, err := s.validar(ctx, tx, in)
		if err != nil {
			return err
		}
		var n, automaticos int
		if err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE origem <> $1) FROM webhooks`, OrigemManual).Scan(&n, &automaticos); err != nil {
			return err
		}
		if origem != OrigemManual && automaticos >= maxAssinaturasAutomacao {
			return apperr.Conflict(fmt.Sprintf("Limite de %d assinaturas de automação por empresa. Cancele as que não são mais utilizadas.", maxAssinaturasAutomacao))
		}
		if n >= maxWebhooks {
			return apperr.Conflict(fmt.Sprintf("Limite de %d webhooks por empresa. Exclua os que não são mais utilizados.", maxWebhooks))
		}
		id := uuid.Must(uuid.NewV7())
		seg, err := novoSegredo()
		if err != nil {
			return err
		}
		cif, err := s.cofre.Cifrar([]byte(seg), contextoSegredo(p.TenantID, id))
		if err != nil {
			return apperr.Conflict("A chave de criptografia do servidor não está configurada; contate o suporte.")
		}
		var ator *uuid.UUID
		if a := p.AtorID(); a != uuid.Nil {
			ator = &a
		}
		if _, err := tx.Exec(ctx, `INSERT INTO webhooks (id, tenant_id, nome, url, loja_id, versao, eventos, segredo_cifrado, segredo_dica, criado_por_id, criado_por_nome, origem)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`, id, v.Nome, v.URL, v.LojaID, v.Versao, v.Eventos, cif, dica(seg), ator, p.Nome, origem); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "webhook", id, "criado", map[string]any{"nome": v.Nome, "url": v.URL, "eventos": v.Eventos, "origem": origem}); err != nil {
			return err
		}
		w, err := obter(ctx, tx, id)
		out = WebhookCriado{Webhook: w, Segredo: seg}
		return err
	})
	return out, err
}

// Atualizar troca nome, endereço, loja, versão e eventos. O segredo e a situação não mudam aqui.
func (s *Service) Atualizar(ctx context.Context, id uuid.UUID, in WebhookInput, versao *time.Time) (Webhook, error) {
	var out Webhook
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := s.exigir(ctx, tx); err != nil {
			return err
		}
		if _, err := obter(ctx, tx, id); err != nil {
			return err
		}
		if err := edicao.ConferirLinha(ctx, tx, versao, "Webhook", `SELECT atualizado_em FROM webhooks WHERE id=$1 FOR UPDATE`, id); err != nil {
			return err
		}
		v, err := s.validar(ctx, tx, in)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE webhooks SET nome = $2, url = $3, loja_id = $4, versao = $5, eventos = $6, atualizado_em = greatest(clock_timestamp(), atualizado_em + interval '1 microsecond') WHERE id = $1`,
			id, v.Nome, v.URL, v.LojaID, v.Versao, v.Eventos); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "webhook", id, "atualizado", map[string]any{"nome": v.Nome, "url": v.URL, "eventos": v.Eventos}); err != nil {
			return err
		}
		out, err = obter(ctx, tx, id)
		return err
	})
	return out, err
}

// DefinirAtivo pausa ou religa. Religar também limpa o desligamento automático e a contagem de falhas.
// Ao pausar, as entregas que esperavam nova tentativa são canceladas (dá para reenviar depois de religar).
func (s *Service) DefinirAtivo(ctx context.Context, id uuid.UUID, ativo bool) (Webhook, error) {
	var out Webhook
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := s.exigir(ctx, tx); err != nil {
			return err
		}
		if _, err := obter(ctx, tx, id); err != nil {
			return err
		}
		if ativo {
			_, err := tx.Exec(ctx, `UPDATE webhooks SET ativo = true, desligado_auto_em = NULL, desligado_motivo = NULL, falhas_seguidas = 0, primeira_falha_em = NULL, atualizado_em = greatest(clock_timestamp(), atualizado_em + interval '1 microsecond') WHERE id = $1`, id)
			if err != nil {
				return err
			}
		} else {
			if _, err := tx.Exec(ctx, `UPDATE webhooks SET ativo = false, atualizado_em = greatest(clock_timestamp(), atualizado_em + interval '1 microsecond') WHERE id = $1`, id); err != nil {
				return err
			}
			if err := cancelarPendentes(ctx, tx, id, "Webhook pausado."); err != nil {
				return err
			}
		}
		acao := "pausado"
		if ativo {
			acao = "religado"
		}
		if err := audit.Log(ctx, tx, "webhook", id, acao, nil); err != nil {
			return err
		}
		var err error
		out, err = obter(ctx, tx, id)
		return err
	})
	return out, err
}

func cancelarPendentes(ctx context.Context, tx pgx.Tx, id uuid.UUID, motivo string) error {
	_, err := tx.Exec(ctx, `UPDATE webhook_entregas SET estado = 'cancelada', proxima_em = NULL, erro = $2 WHERE webhook_id = $1 AND estado = 'pendente'`, id, motivo)
	return err
}

// Excluir apaga o webhook e o histórico dele.
func (s *Service) Excluir(ctx context.Context, id uuid.UUID) error {
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := s.exigir(ctx, tx); err != nil {
			return err
		}
		w, err := obter(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM webhooks WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "webhook", id, "excluido", map[string]any{"nome": w.Nome, "url": w.URL})
	})
}

// GirarSegredo gera outro segredo e o devolve (só desta vez). O anterior continua assinando por 24 horas, para trocar no
// receptor sem perder entregas: nesse período o cabeçalho leva as duas assinaturas.
func (s *Service) GirarSegredo(ctx context.Context, id uuid.UUID) (WebhookCriado, error) {
	p, err := perms.Principal(ctx)
	if err != nil {
		return WebhookCriado{}, err
	}
	var out WebhookCriado
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := s.exigir(ctx, tx); err != nil {
			return err
		}
		if _, err := obter(ctx, tx, id); err != nil {
			return err
		}
		seg, err := novoSegredo()
		if err != nil {
			return err
		}
		cif, err := s.cofre.Cifrar([]byte(seg), contextoSegredo(p.TenantID, id))
		if err != nil {
			return apperr.Conflict("A chave de criptografia do servidor não está configurada; contate o suporte.")
		}
		if _, err := tx.Exec(ctx, `UPDATE webhooks SET segredo_anterior_cifrado = segredo_cifrado, segredo_anterior_ate = now() + $2::interval,
			segredo_cifrado = $3, segredo_dica = $4, segredo_girado_em = now(), atualizado_em = greatest(clock_timestamp(), atualizado_em + interval '1 microsecond') WHERE id = $1`,
			id, fmt.Sprintf("%d seconds", int(ValidadeSegredoAntigo.Seconds())), cif, dica(seg)); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "webhook", id, "segredo_girado", nil); err != nil {
			return err
		}
		w, err := obter(ctx, tx, id)
		out = WebhookCriado{Webhook: w, Segredo: seg}
		return err
	})
	return out, err
}

// ---------- histórico ----------

// Entrega é uma linha do histórico: o evento, quantas tentativas houve e o resultado da última.
type Entrega struct {
	ID              uuid.UUID  `json:"id"`
	EventoID        *uuid.UUID `json:"evento_id,omitempty" doc:"Vazio nos envios de teste"`
	EventoTipo      string     `json:"evento_tipo"`
	Estado          string     `json:"estado" enum:"pendente,entregue,falhou,cancelada" doc:"pendente = espera nova tentativa"`
	Tentativas      int        `json:"tentativas"`
	MaxTentativas   int        `json:"max_tentativas"`
	RespostaStatus  *int       `json:"resposta_status,omitempty" doc:"Código HTTP da última tentativa; vazio quando não houve resposta"`
	LatenciaMs      *int       `json:"latencia_ms,omitempty"`
	RespostaTrecho  string     `json:"resposta_trecho,omitempty" doc:"Começo da resposta do destino"`
	Erro            string     `json:"erro,omitempty"`
	Teste           bool       `json:"teste"`
	ProximaEm       *time.Time `json:"proxima_em,omitempty"`
	UltimaTentativa *time.Time `json:"ultima_tentativa_em,omitempty"`
	CriadoEm        time.Time  `json:"criado_em"`
}

// EntregaDetalhe acrescenta o corpo enviado e o destino. O segredo nunca está aqui.
type EntregaDetalhe struct {
	Entrega
	Destino string `json:"destino"`
	Corpo   string `json:"corpo" doc:"O envelope enviado (JSON)"`
}

// PaginaEntregas é a lista paginada do histórico.
type PaginaEntregas struct {
	Items   []Entrega `json:"items"`
	Total   int       `json:"total"`
	Page    int       `json:"page"`
	PerPage int       `json:"per_page"`
}

// FiltroEntregas filtra o histórico. Tipo aceita o tipo inteiro (nota.autorizada) ou o grupo (nota).
type FiltroEntregas struct {
	ApenasFalhas bool
	Tipo         string
	De, Ate      string // AAAA-MM-DD (horário de Brasília)
	Page         int
	PerPage      int
}

const colunasEntrega = `d.id, d.evento_id, d.evento_tipo, d.estado, d.tentativas, d.resposta_status, d.latencia_ms, coalesce(d.resposta_trecho, ''), coalesce(d.erro, ''),
	d.teste, d.proxima_em, d.ultima_tentativa_em, d.criado_em`

func lerEntrega(r pgx.Row, max int, e *Entrega, extra ...any) error {
	dest := append([]any{&e.ID, &e.EventoID, &e.EventoTipo, &e.Estado, &e.Tentativas, &e.RespostaStatus, &e.LatenciaMs, &e.RespostaTrecho, &e.Erro,
		&e.Teste, &e.ProximaEm, &e.UltimaTentativa, &e.CriadoEm}, extra...)
	if err := r.Scan(dest...); err != nil {
		return err
	}
	e.MaxTentativas = max
	return nil
}

// ListarEntregas devolve o histórico do webhook, da mais nova para a mais antiga.
func (s *Service) ListarEntregas(ctx context.Context, id uuid.UUID, f FiltroEntregas) (PaginaEntregas, error) {
	jan := db.NovaJanela(f.Page, f.PerPage, 25, 200)
	f.Page, f.PerPage = jan.Page, jan.Per
	out := PaginaEntregas{Items: []Entrega{}, Page: f.Page, PerPage: f.PerPage}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := s.exigirVer(ctx, tx); err != nil {
			return err
		}
		if _, err := obter(ctx, tx, id); err != nil {
			return err
		}
		c := db.NovasCondicoes("d.webhook_id = $1").ComArgs(id)
		if f.ApenasFalhas {
			c.Raw(`(d.estado IN ('falhou', 'cancelada') OR (d.estado = 'pendente' AND d.tentativas > 0))`)
		}
		if f.Tipo != "" {
			if strings.Contains(f.Tipo, ".") {
				c.Add("d.evento_tipo = ?", f.Tipo)
			} else {
				c.Add("d.evento_tipo LIKE ?", db.EscaparLike(strings.TrimSuffix(f.Tipo, "*"))+".%")
			}
		}
		if f.De != "" {
			c.Add("d.criado_em::date >= ?::date", f.De)
		}
		if f.Ate != "" {
			c.Add("d.criado_em::date <= ?::date", f.Ate)
		}
		cond := strings.Join(c.Onde, " AND ")
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM webhook_entregas d WHERE `+cond, c.Args...).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := jan.SQLParam(c.Proximo())
		c.Args = append(c.Args, argsJ...)
		rows, err := tx.Query(ctx, `SELECT `+colunasEntrega+` FROM webhook_entregas d WHERE `+cond+` ORDER BY d.criado_em DESC, d.id`+limite, c.Args...)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Entrega, error) {
			var e Entrega
			return e, lerEntrega(r, s.maxTentativas(), &e)
		})
		return err
	})
	return out, err
}

// ObterEntrega devolve uma entrega com o corpo enviado.
func (s *Service) ObterEntrega(ctx context.Context, id, entregaID uuid.UUID) (EntregaDetalhe, error) {
	var out EntregaDetalhe
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := s.exigirVer(ctx, tx); err != nil {
			return err
		}
		err := lerEntrega(tx.QueryRow(ctx, `SELECT `+colunasEntrega+`, w.url, d.corpo FROM webhook_entregas d JOIN webhooks w ON w.id = d.webhook_id
			WHERE d.id = $1 AND d.webhook_id = $2`, entregaID, id), s.maxTentativas(), &out.Entrega, &out.Destino, &out.Corpo)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("Entrega")
		}
		out.Destino = enderecoVisivel(ctx, out.Destino)
		return err
	})
	return out, err
}

// Reenviar devolve a entrega à fila (tentativas zeradas): o despachante a envia de novo na próxima rodada, com o mesmo
// id de evento. Serve a entregas que falharam, foram canceladas, ainda esperam nova tentativa ou já deram certo.
func (s *Service) Reenviar(ctx context.Context, id, entregaID uuid.UUID) error {
	var eventoID uuid.UUID
	voltaram, err := s.reenviar(ctx, id, func(tx pgx.Tx) ([]uuid.UUID, []uuid.UUID, error) {
		var teste bool
		var evento *uuid.UUID
		err := tx.QueryRow(ctx, `SELECT evento_id, teste FROM webhook_entregas WHERE id = $1 AND webhook_id = $2 FOR UPDATE`, entregaID, id).Scan(&evento, &teste)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil, apperr.NotFound("Entrega")
		}
		if err != nil {
			return nil, nil, err
		}
		if teste || evento == nil {
			return nil, nil, apperr.InvalidMsg("O envio de teste não é reenviado: envie outro teste.")
		}
		eventoID = *evento
		return []uuid.UUID{entregaID}, []uuid.UUID{eventoID}, nil
	}, func(tx pgx.Tx, _ int) error {
		return audit.Log(ctx, tx, "webhook", id, "entrega_reenviada", map[string]any{"entrega_id": entregaID, "evento_id": eventoID})
	})
	if err == nil && voltaram == 0 {
		return apperr.Conflict("Esta entrega está sendo processada agora; aguarde alguns segundos e consulte o histórico.")
	}
	return err
}

// ReenvioCanceladas é o resultado do reenvio em lote.
type ReenvioCanceladas struct {
	Reenviadas int `json:"reenviadas" doc:"Quantas entregas voltaram à fila"`
}

// ReenviarCanceladas devolve à fila, de uma vez, as entregas canceladas do webhook religado (mesmo id de evento, tentativas
// zeradas). A fila segue a ordem dos eventos de cada registro; entre registros diferentes não há ordem. Repetir não reenvia de
// novo: o que já voltou à fila não está mais cancelado.
func (s *Service) ReenviarCanceladas(ctx context.Context, id uuid.UUID) (ReenvioCanceladas, error) {
	voltaram, err := s.reenviar(ctx, id, func(tx pgx.Tx) ([]uuid.UUID, []uuid.UUID, error) {
		if _, err := obter(ctx, tx, id); err != nil {
			return nil, nil, err
		}
		rows, err := tx.Query(ctx, `SELECT d.id, d.evento_id FROM webhooks w, LATERAL (SELECT d.id, d.evento_id, ev.seq `+canceladasSQL+` FOR UPDATE OF d) d
			WHERE w.id = $1 ORDER BY d.seq`, id)
		if err != nil {
			return nil, nil, err
		}
		var entregas, evs []uuid.UUID
		var entrega, evento uuid.UUID
		_, err = pgx.ForEachRow(rows, []any{&entrega, &evento}, func() error {
			entregas, evs = append(entregas, entrega), append(evs, evento)
			return nil
		})
		return entregas, evs, err
	}, func(tx pgx.Tx, n int) error {
		return audit.Log(ctx, tx, "webhook", id, "canceladas_reenviadas", map[string]any{"total": n})
	})
	return ReenvioCanceladas{Reenviadas: voltaram}, err
}

// reenviar é o caminho dos dois reenvios (uma entrega, ou as canceladas todas). Trava o webhook, deixa «escolher» travar as
// entregas, devolve os eventos à fila e só então grava as linhas, tudo antes de confirmar: se falhar ou for cortado no meio
// (cliente, proxy ou queda da API), nada fica em «pendente» sem evento na fila. O despachante que pegar o evento antes da
// confirmação espera na trava da linha (alvosDoEvento). Devolve quantas voltaram: fica de fora a de evento em processamento.
//
// São duas conexões porque nitrous_app não grava em evento_entregas. O ciclo que isso permite (o expurgo segura a linha da
// fila e espera a entrega, que esta transação segura) acaba no lock_timeout curto das duas, com «tente de novo».
func (s *Service) reenviar(ctx context.Context, id uuid.UUID, escolher func(pgx.Tx) (entregas, evs []uuid.UUID, err error), auditar func(pgx.Tx, int) error) (int, error) {
	if s.desp == nil {
		return 0, errors.New("webhooks: despachante não ligado")
	}
	var n int
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		n = 0
		if _, err := tx.Exec(ctx, `SELECT set_config('lock_timeout', $1, true)`, eventos.EsperaTravaReenvio); err != nil {
			return err
		}
		if err := s.exigir(ctx, tx); err != nil {
			return err
		}
		// o webhook primeiro, depois as entregas: a mesma ordem de quem grava o resultado, pausa e desliga. O que não existe
		// (ou é de outra empresa) quem responde é «escolher».
		var ativo bool
		if err := tx.QueryRow(ctx, `SELECT ativo FROM webhooks WHERE id = $1 FOR NO KEY UPDATE`, id).Scan(&ativo); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		entregas, evs, err := escolher(tx)
		if err != nil {
			return err
		}
		if !ativo {
			return apperr.Conflict("O webhook está desativado ou pausado: reative-o antes de reenviar.")
		}
		if len(entregas) == 0 {
			return nil
		}
		voltaram, err := s.desp.ReenviarLote(ctx, evs, Nome)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE webhook_entregas SET estado = 'pendente', tentativas = 0, proxima_em = now(), erro = NULL
			WHERE id = ANY($1) AND evento_id = ANY($2)`, entregas, voltaram)
		if err != nil {
			return err
		}
		if n = int(tag.RowsAffected()); n == 0 {
			return nil
		}
		return auditar(tx, n)
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}
