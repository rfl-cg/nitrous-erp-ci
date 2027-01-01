// Package atendente é o Assistente do ERP pelo WhatsApp (WA-02): a equipe escreve para o número da plataforma (o mesmo do WA-01) e
// consulta estoque, preços, pedidos e saldos em aberto, ou pede uma ação e a confirma respondendo SIM. NÃO é um assistente novo: chama
// o mesmo service do assistente interno (IA-01, pacote assistente), com as mesmas ferramentas, a mesma lista curta de ações com
// confirmação e o mesmo teto diário de gasto por empresa, só DeepSeek. Este pacote cuida do que é do canal: autenticar o webhook,
// dizer quem escreveu, escolher a empresa, limitar, confirmar com SIM e formatar a resposta.
package atendente

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/assistente"
	"nitrous/api/internal/conversa"
	"nitrous/api/internal/iagasto"
	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/whatsapp"
)

// Config do atendente (vem do ambiente).
type Config struct {
	Segredo   string // NITROUS_WHATSAPP_WEBHOOK_SEGREDO: vazio = o atendente fica desligado
	Instancia string // nome da instância da Evolution; eventos de outra instância são ignorados
	URLApp    string // endereço público do app: o único link que as respostas podem ter

	MensagensPorMinutoNumero int // padrão 8
	MensagensPorHoraEmpresa  int // padrão 120
	// NovosPorMinutoGlobal: consultas ao banco por minuto, na plataforma toda, para números ainda DESCONHECIDOS (padrão 60). Número que
	// já resolveu para alguém da equipe nos últimos 10 min (validadeConhecido) NÃO gasta este limite; para ele vale só o limite por número.
	NovosPorMinutoGlobal int
}

const (
	validadeEscolha    = 4 * time.Hour // quanto tempo vale a empresa escolhida no menu
	continuaConversa   = 4 * time.Hour // depois disso a conversa do Assistente recomeça
	validadeVisto      = 30 * time.Minute
	maxTexto           = 2000
	msgTeto            = "O limite diário de uso da IA da sua empresa foi atingido. O Assistente estará disponível novamente a partir da meia-noite."
	msgCanalForaPerfil = "O Assistente pelo WhatsApp não está liberado para o seu perfil. Fale com o administrador."
	msgSoTexto         = "No momento, apenas mensagens de texto são aceitas."
	msgIndisponivel    = "Não foi possível responder agora. Tente novamente em instantes."
	msgNadaConfirmar   = "Não há proposta aguardando a sua confirmação."
	maxIdadeMensagem   = 5 * time.Minute // mensagem mais velha que isto (messageTimestamp) é descartada: reenvio atrasado da Evolution
)

type escolha struct {
	tenant uuid.UUID
	menu   []uuid.UUID // ordem em que o menu foi mostrado (vazio = sem menu aberto)
	expira time.Time
}

type Service struct {
	db   *db.DB
	iam  *iam.Service
	ia   *assistente.Service
	prov whatsapp.Provedor
	cfg  Config
	conv *conversa.Service // CO-04: a conversa que opera o ERP (opcional)

	// Sincrono faz o webhook tratar a mensagem antes de responder (testes). Em produção o webhook responde 200 e trata em segundo plano.
	Sincrono bool
	Agora    func() time.Time

	limNumero  *limite.Limitador
	limEmpresa *limite.Limitador
	limGlobal  *limite.Limitador

	mu       sync.Mutex
	vistos   map[string]time.Time // ids de mensagem já tratados (primeira barreira; a segunda é o banco)
	escolhas map[string]*escolha
	// conhecidos: números que já resolveram para alguém da equipe há pouco. Eles não gastam o limite
	// global, que existe para a enxurrada de números desconhecidos (achado da revisão do WA-02).
	conhecidos map[string]time.Time
	pend       sync.WaitGroup
	mel        interface {
		Tentar(ctx context.Context, numero, texto string) (string, bool)
	}
	// CO-04: lista numerada que a última resposta mostrou e nota de voz esperando o «OK», por pessoa e empresa.
	menus  map[chavePessoa]*menuConversa
	audios map[chavePessoa]*audioPendente
	// PERM-37 (§23.12, Q34): último dia (AAAA-MM-DD em Brasília) em que cada número recebeu o aviso de WhatsApp fora do perfil.
	recusasDia map[string]string
}

// ComMelhorias liga o MEL-03: «ideia: …» e «bug: …» do dono do produto viram issue no GitHub (pacote melhoria).
func (s *Service) ComMelhorias(m interface {
	Tentar(ctx context.Context, numero, texto string) (string, bool)
}) {
	s.mel = m
}

func New(d *db.DB, i *iam.Service, ia *assistente.Service, prov whatsapp.Provedor, cfg Config) *Service {
	if cfg.MensagensPorMinutoNumero <= 0 {
		cfg.MensagensPorMinutoNumero = 8
	}
	if cfg.MensagensPorHoraEmpresa <= 0 {
		cfg.MensagensPorHoraEmpresa = 120
	}
	if cfg.NovosPorMinutoGlobal <= 0 {
		cfg.NovosPorMinutoGlobal = 60
	}
	lg := limite.NovoLimitador(cfg.NovosPorMinutoGlobal, time.Minute)
	ln := limite.NovoLimitador(cfg.MensagensPorMinutoNumero, time.Minute)
	ln.Teto = 5000
	return &Service{db: d, iam: i, ia: ia, prov: prov, cfg: cfg, Agora: time.Now,
		limNumero: ln, limEmpresa: limite.NovoLimitador(cfg.MensagensPorHoraEmpresa, time.Hour), limGlobal: lg,
		vistos: map[string]time.Time{}, escolhas: map[string]*escolha{}, conhecidos: map[string]time.Time{},
		menus: map[chavePessoa]*menuConversa{}, audios: map[chavePessoa]*audioPendente{}, recusasDia: map[string]string{}}
}

// Ativo: há segredo do webhook, nome da instância e provedor de WhatsApp. Sem o nome da instância não dá para conferir de onde veio o
// evento, então o atendente fica desligado.
func (s *Service) Ativo() bool {
	return s != nil && s.cfg.Segredo != "" && s.cfg.Instancia != "" && s.prov != nil
}

// Aguardar espera o fim das mensagens em andamento (testes e desligamento).
func (s *Service) Aguardar() { s.pend.Wait() }

// Receber trata uma mensagem recebida (já filtrada por Extrair), em segundo plano ou na hora (Sincrono). O ctx é o do webhook: o
// trabalho de fundo guarda os valores dele (observ, para o pânico ir ao Sentry) mas não o cancelamento nem o prazo da resposta.
func (s *Service) Receber(ctx context.Context, m Recebida) {
	ctx = context.WithoutCancel(ctx)
	if s.Sincrono {
		s.Tratar(ctx, m)
		return
	}
	s.pend.Add(1)
	jobs.Go(ctx, "atendente whatsapp: pânico ao tratar mensagem", func() {
		defer s.pend.Done()
		// o webhook já respondeu: o tratamento tem prazo próprio (a DeepSeek pode demorar)
		ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		defer cancel()
		s.Tratar(ctx, m)
	}, "numero", whatsapp.Mascarar(m.Numero))
}

func (s *Service) jaVisto(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	agora := s.Agora()
	if len(s.vistos) > 2000 {
		for k, t := range s.vistos {
			if agora.Sub(t) > validadeVisto {
				delete(s.vistos, k)
			}
		}
	}
	if t, ok := s.vistos[id]; ok && agora.Sub(t) < validadeVisto {
		return true
	}
	s.vistos[id] = agora
	return false
}

// esquecer desfaz a marca de «visto» de jaVisto: uma nova tentativa com o mesmo id não é descartada como repetida (o webhook já respondeu 200; quem reenvia é o provedor ou a pessoa).
func (s *Service) esquecer(id string) {
	s.mu.Lock()
	delete(s.vistos, id)
	s.mu.Unlock()
}

func (s *Service) responder(ctx context.Context, numero, texto string) {
	for _, parte := range dividir(paraWhatsApp(texto, s.cfg.URLApp)) {
		if _, err := s.prov.Enviar(ctx, whatsapp.Mensagem{Para: numero, Texto: parte, Referencia: "atendente"}); err != nil {
			// Evolution fora do ar ou número desconectado: nada de e-mail nem SMS no lugar (a pessoa só não recebe a resposta).
			slog.WarnContext(ctx, "atendente whatsapp: a resposta não foi enviada", "numero", whatsapp.Mascarar(numero), "erro", err.Error())
			return
		}
	}
}

// Tratar é o caminho de uma mensagem: limites, identidade, empresa, acesso, confirmação (SIM/NÃO) ou conversa com o Assistente.
func (s *Service) Tratar(ctx context.Context, m Recebida) {
	mask := whatsapp.Mascarar(m.Numero)
	if s.jaVisto(m.ID) {
		return
	}
	if _, ok := s.limNumero.Permitir(m.Numero); !ok {
		slog.WarnContext(ctx, "atendente whatsapp: número acima do limite", "numero", mask)
		return
	}
	if s.mel != nil && m.Texto != "" {
		if resp, ok := s.mel.Tentar(ctx, m.Numero, m.Texto); ok {
			s.responder(ctx, m.Numero, resp)
			return
		}
	}
	cands, err := s.candidatos(ctx, m.Numero)
	if err != nil {
		s.esquecer(m.ID) // falha do banco: a mensagem não foi tratada: uma nova tentativa com o mesmo id não pode ser descartada (ROB-04)
		slog.ErrorContext(ctx, "atendente whatsapp: falha ao buscar quem escreveu", "numero", mask, "erro", err.Error())
		return
	}
	if len(cands) == 0 {
		// Número desconhecido, sem aceite, com a chave da empresa desligada ou em carência: SILÊNCIO. Qualquer resposta (até «não conheço
		// você») confirmaria que o número existe em alguma empresa, e responder a desconhecidos gasta o número da plataforma.
		slog.InfoContext(ctx, "atendente whatsapp: número sem acesso ao Assistente", "numero", mask)
		return
	}
	cand, texto, pergunta := s.escolherEmpresa(m, cands)
	if pergunta != "" {
		s.responder(ctx, m.Numero, pergunta)
		return
	}
	if cand == nil {
		return
	}
	s.atender(ctx, m, *cand, texto)
}

// candidato é uma empresa em que o número tem acesso, com o nome para o menu.
type candidato struct {
	iam.CandidatoAtendente
	Empresa string
}

func (s *Service) candidatos(ctx context.Context, numero string) ([]candidato, error) {
	if !s.conhecido(numero) {
		if _, ok := s.limGlobal.Permitir("consulta"); !ok {
			return nil, nil // enxurrada de números desconhecidos: não vamos ao banco (silêncio)
		}
	}
	todos, err := s.iam.CandidatosDoCelular(ctx, numero)
	if err != nil {
		return nil, err
	}
	if len(todos) > 0 {
		s.marcarConhecido(numero)
	}
	var out []candidato
	for _, c := range todos {
		// a chave da empresa e o nome só se leem DENTRO da empresa (RLS): o nitrous_sys não enxerga ia_config
		tctx := authctx.With(ctx, authctx.Principal{TenantID: c.TenantID, UserID: c.UserID, Tipo: "usuario"})
		var ligado bool
		var nome string
		err := s.db.Tx(tctx, func(tx pgx.Tx) error {
			e := tx.QueryRow(tctx, `SELECT coalesce((SELECT whatsapp_ligado AND ia_ligada FROM ia_config), false), (SELECT nome FROM tenants WHERE id = app_tenant())`).Scan(&ligado, &nome)
			return e
		})
		if err != nil {
			return nil, err
		}
		if ligado {
			out = append(out, candidato{CandidatoAtendente: c, Empresa: nome})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Empresa != out[j].Empresa {
			return out[i].Empresa < out[j].Empresa
		}
		return out[i].TenantID.String() < out[j].TenantID.String()
	})
	return out, nil
}

// escolherEmpresa decide a empresa da mensagem. Com uma só, é ela. Com várias, pergunta por um menu numerado (a resposta da pessoa é o
// número) e lembra da escolha por 4 horas; «trocar» reabre o menu. Devolve o candidato e o texto a tratar, ou a pergunta a enviar.
func (s *Service) escolherEmpresa(m Recebida, cands []candidato) (*candidato, string, string) {
	if len(cands) == 1 {
		s.limparEscolha(m.Numero)
		return &cands[0], m.Texto, ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	agora := s.Agora()
	for k, e := range s.escolhas {
		if agora.After(e.expira) {
			delete(s.escolhas, k)
		}
	}
	menu := func() string {
		var b strings.Builder
		b.WriteString("Você usa o Nitrous em mais de uma empresa. Responda com o número da empresa:\n")
		for i, c := range cands {
			b.WriteString(strconv.Itoa(i+1) + ") " + limpa(c.Empresa) + "\n")
		}
		return strings.TrimSpace(b.String())
	}
	abrirMenu := func() {
		ids := make([]uuid.UUID, len(cands))
		for i, c := range cands {
			ids[i] = c.TenantID
		}
		s.escolhas[m.Numero] = &escolha{menu: ids, expira: agora.Add(validadeEscolha)}
	}
	e := s.escolhas[m.Numero]
	t := normaliza(m.Texto)
	if e != nil && e.tenant == uuid.Nil && len(e.menu) > 0 {
		// menu aberto: a resposta tem de ser um número do menu
		if n, err := strconv.Atoi(t); err == nil && n >= 1 && n <= len(cands) && sameMenu(e.menu, cands) {
			e.tenant, e.expira = cands[n-1].TenantID, agora.Add(validadeEscolha)
			return nil, "", "Certo: vou usar *" + limpa(cands[n-1].Empresa) + "*. Pode perguntar. (Para trocar de empresa, envie *trocar*.)"
		}
		abrirMenu()
		return nil, "", menu()
	}
	if e != nil && e.tenant != uuid.Nil && t != "trocar" && t != "trocar empresa" {
		for i := range cands {
			if cands[i].TenantID == e.tenant {
				return &cands[i], m.Texto, ""
			}
		}
	}
	abrirMenu() // sem escolha, escolha vencida, empresa que saiu da lista ou pedido de troca
	return nil, "", menu()
}

func sameMenu(menu []uuid.UUID, cands []candidato) bool {
	if len(menu) != len(cands) {
		return false
	}
	for i := range menu {
		if menu[i] != cands[i].TenantID {
			return false
		}
	}
	return true
}

func (s *Service) limparEscolha(numero string) {
	s.mu.Lock()
	delete(s.escolhas, numero)
	s.mu.Unlock()
}

type resultadoTurno struct {
	tipo      string // consulta, confirmacao, cancelamento, recusa, teto, erro
	conversa  uuid.UUID
	resposta  string
	propostas []uuid.UUID
}

// atender roda a mensagem COMO A PESSOA (as permissões do grupo e a loja dela), depois de a reservar no banco (dedupe durável).
func (s *Service) atender(ctx context.Context, m Recebida, c candidato, texto string) {
	mask := whatsapp.Mascarar(m.Numero)
	pr, err := s.iam.AcessoDoAtendente(ctx, c.TenantID, c.UserID)
	if e, ok := apperr.As(err); ok && e.Kind == apperr.KindUnavailable {
		// banco fora não é «acesso recusado» (ROB-04): a mensagem não pode ficar como tratada: uma nova tentativa com o mesmo id não é descartada. A queda já foi
		// registrada e enviada ao Sentry uma vez por AcessoDoAtendente (IndisponivelSeInfra); aqui só o aviso da mensagem perdida.
		s.esquecer(m.ID)
		slog.WarnContext(ctx, "atendente whatsapp: banco indisponível ao montar o acesso; mensagem não tratada", "numero", mask)
		return
	}
	if err != nil {
		slog.InfoContext(ctx, "atendente whatsapp: acesso da pessoa recusado", "numero", mask, "motivo", errMsg(err))
		return
	}
	pctx := acesso.ComCanalIA(authctx.With(ctx, pr), acesso.CanalIAWhatsApp)
	if err := acesso.ExigirCanalIA(pctx, acesso.CanalIAWhatsApp); err != nil {
		s.recusarCanal(pctx, ctx, m, c, mask)
		return
	}
	if _, ok := s.limEmpresa.Permitir(c.TenantID.String()); !ok {
		slog.WarnContext(ctx, "atendente whatsapp: empresa acima do limite", "numero", mask)
		return
	}
	var r Resposta
	var ok bool
	if m.Audio {
		r, ok = s.turno(pctx, "whatsapp", c.UserID, m.ID, mask, func(uuid.UUID) resultadoTurno { return s.turnoAudio(pctx, c, m) })
	} else {
		r, ok = s.Turno(pctx, "whatsapp", c.UserID, m.ID, texto, mask)
	}
	if !ok {
		return // o mesmo webhook de novo
	}
	s.responder(ctx, m.Numero, r.Texto)
}

// recusarCanal trata o WhatsApp fora do perfil de IA (PERM-37, §23.12, Q34): registra o turno recusado e audita «negado» sem chamar
// nenhum provedor (LLM ou STT), e envia a resposta padrão no máximo uma vez por dia por número (fuso de Brasília).
func (s *Service) recusarCanal(pctx, ctx context.Context, m Recebida, c candidato, mask string) {
	turno := uuid.Must(uuid.NewV7())
	novo := false
	err := s.db.Tx(pctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(pctx, `INSERT INTO whatsapp_turnos (id, tenant_id, user_id, mensagem_id, tipo, canal) VALUES ($1, app_tenant(), $2, $3, 'recusa', 'whatsapp') ON CONFLICT (tenant_id, mensagem_id) DO NOTHING`, turno, c.UserID, m.ID)
		if err != nil {
			return err
		}
		novo = tag.RowsAffected() == 1
		if !novo {
			return nil
		}
		return audit.Log(pctx, tx, "whatsapp_atendente", turno, "negado", map[string]any{"numero": mask, "canal": "whatsapp", "motivo": "canal_ia"})
	})
	if err != nil {
		s.esquecer(m.ID)
		slog.ErrorContext(ctx, "atendente whatsapp: falha ao registrar recusa do canal", "numero", mask, "erro", err.Error())
		return
	}
	if !novo {
		return
	}
	if s.deveAvisarRecusaDia(m.Numero) {
		s.responder(ctx, m.Numero, msgCanalForaPerfil)
	}
}

// deveAvisarRecusaDia devolve true na primeira recusa do número no dia atual (America/Sao_Paulo) e false nas repetições do mesmo dia.
func (s *Service) deveAvisarRecusaDia(numero string) bool {
	dia := br.DiaEmBrasilia(s.Agora()).Format("2006-01-02")
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.recusasDia[numero] == dia {
		return false
	}
	if len(s.recusasDia) > 5000 {
		for k, d := range s.recusasDia {
			if d != dia {
				delete(s.recusasDia, k)
			}
		}
	}
	s.recusasDia[numero] = dia
	return true
}

// Resposta é o que um turno devolve ao canal: o texto (ainda em formato de WhatsApp: use TextoSimples para outro canal) e as propostas
// de escrita feitas neste turno, que o canal pode oferecer como botões.
type Resposta struct {
	Texto     string
	Propostas []uuid.UUID
}

// Turno é o miolo de uma mensagem DE TEXTO de uma pessoa já identificada e autorizada pelo canal (WhatsApp ou Telegram): registra o
// turno (dedupe durável por mensagemID, por empresa), continua a conversa recente do canal, confirma ou cancela uma proposta
// (SIM/NÃO) ou conversa com o Assistente, e audita. O ctx já leva o acesso da pessoa (iam.AcessoDoAtendente). ok=false: a mensagem já
// tinha sido tratada (ou o banco falhou) e nada deve ser respondido. mask é o contato mascarado para o log.
func (s *Service) Turno(ctx context.Context, canal string, uid uuid.UUID, mensagemID, texto, mask string) (Resposta, bool) {
	return s.turno(ctx, canal, uid, mensagemID, mask, func(conversa uuid.UUID) resultadoTurno {
		if texto == "" {
			return resultadoTurno{tipo: "recusa", resposta: msgSoTexto}
		}
		return s.responderTurno(ctx, canal, uid, texto, conversa)
	})
}

// turno é o Turno com a resposta por conta de quem chama: o texto passa por responderTurno e a nota de voz do WhatsApp (CO-03), por
// turnoAudio. O registro e a auditoria do turno são os mesmos.
func (s *Service) turno(ctx context.Context, canal string, uid uuid.UUID, mensagemID, mask string, responder func(conversa uuid.UUID) resultadoTurno) (Resposta, bool) {
	turno := uuid.Must(uuid.NewV7())
	var conversa uuid.UUID
	novo := false
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO whatsapp_turnos (id, tenant_id, user_id, mensagem_id, tipo, canal) VALUES ($1, app_tenant(), $2, $3, 'consulta', $4) ON CONFLICT (tenant_id, mensagem_id) DO NOTHING`, turno, uid, mensagemID, canal)
		if err != nil {
			return err
		}
		novo = tag.RowsAffected() == 1
		if !novo {
			return nil
		}
		// continua a última conversa deste canal desta pessoa, se for recente
		e := tx.QueryRow(ctx, `SELECT conversa_id FROM whatsapp_turnos WHERE user_id = $1 AND canal = $3 AND conversa_id IS NOT NULL AND criado_em > now() - make_interval(secs => $2) ORDER BY criado_em DESC LIMIT 1`, uid, continuaConversa.Seconds(), canal).Scan(&conversa)
		if errors.Is(e, pgx.ErrNoRows) {
			return nil
		}
		return e
	})
	if err != nil {
		s.esquecer(mensagemID) // o Tx desfez a reserva: a marca em memória não pode ficar (ROB-04)
		slog.ErrorContext(ctx, "atendente: falha ao registrar a mensagem", "canal_detalhe", canal, "contato", mask, "erro", err.Error())
		return Resposta{}, false
	}
	if !novo {
		return Resposta{}, false
	}
	r := responder(conversa)
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		var cv any
		if r.conversa != uuid.Nil {
			cv = r.conversa
		}
		if _, err := tx.Exec(ctx, `UPDATE whatsapp_turnos SET tipo = $2, conversa_id = $3 WHERE id = $1`, turno, r.tipo, cv); err != nil {
			return err
		}
		// só o tipo e o contato mascarado: o conteúdo da conversa já fica em ia_mensagens/ia_acoes
		return audit.Log(ctx, tx, "whatsapp_atendente", turno, r.tipo, map[string]any{"numero": mask, "canal": canal})
	})
	if err != nil {
		slog.ErrorContext(ctx, "atendente: falha ao auditar o turno", "canal_detalhe", canal, "contato", mask, "erro", err.Error())
	}
	return Resposta{Texto: r.resposta, Propostas: r.propostas}, true
}

func errMsg(err error) string {
	if e, ok := apperr.As(err); ok {
		return e.Msg
	}
	return "erro"
}

// responderTurno decide entre confirmar/cancelar uma proposta (resposta curta SIM/NÃO) e conversar com o Assistente.
func (s *Service) responderTurno(ctx context.Context, canal string, uid uuid.UUID, texto string, conversa uuid.UUID) resultadoTurno {
	// CO-03/CO-04: só o WhatsApp tem nota de voz e a conversa que opera o ERP (o Telegram tem a dele, em telegram/).
	pessoa := candidato{CandidatoAtendente: iam.CandidatoAtendente{TenantID: authctx.Atual(ctx).TenantID, UserID: uid}}
	if canal == "whatsapp" {
		// nota de voz esperando conferência: «OK» executa o texto ouvido, «NÃO» descarta, outro texto vale no lugar.
		if exec, resp, tratou := s.confereAudio(chaveDe(pessoa), texto); tratou {
			if resp != "" {
				return resultadoTurno{tipo: "cancelamento", resposta: resp}
			}
			texto = exec
		}
	}
	t := normaliza(texto)
	palavra, resto, _ := strings.Cut(t, " ")
	// «s» sozinho NÃO confirma (digitação solta); «n» continua cancelando, que é o lado seguro.
	sim := eSim(palavra, resto)
	nao := (t == "nao" || t == "n" || t == "cancelar" || t == "cancela")
	if sim || nao {
		pend, err := s.pendentes(ctx, canal, uid, uuid.Nil)
		if err != nil {
			return resultadoTurno{tipo: "erro", resposta: msgIndisponivel}
		}
		if len(pend) > 0 {
			if nao {
				return s.cancelar(ctx, pend)
			}
			return s.confirmar(ctx, pend, resto)
		}
		// nada esperando: «sim» é só uma resposta comum ao Assistente (ex.: «quer que eu proponha?»)
	}
	if canal == "whatsapp" {
		if r, ok := s.tentarConversa(ctx, pessoa, texto); ok {
			r.conversa = conversa
			return r
		}
	}
	if n := len([]rune(texto)); n > maxTexto {
		texto = string([]rune(texto)[:maxTexto])
	}
	in := assistente.ConversarInput{Mensagem: texto, Canal: canal}
	if conversa != uuid.Nil {
		in.ConversaID = conversa.String()
	}
	out, err := s.ia.Conversar(ctx, in)
	if err != nil {
		return s.erroDoAssistente(ctx, err, conversa)
	}
	cv, _ := uuid.Parse(out.ConversaID)
	partes := []string{strings.TrimSpace(out.Resposta)}
	var propostas []uuid.UUID
	if len(out.Acoes) > 0 {
		// O número do cartão é o da lista GLOBAL de propostas esperando (a mesma que «SIM n» usa em confirmar), não o do turno.
		pend, err := s.pendentes(ctx, canal, uid, cv)
		if err != nil {
			slog.WarnContext(ctx, "atendente whatsapp: não consegui listar as propostas para numerar os cartões", "erro", err.Error())
		}
		for i, a := range out.Acoes {
			idx, total := i+1, len(out.Acoes)
			if err == nil {
				if j := indiceDaProposta(pend, a.ID); j > 0 {
					idx, total = j, len(pend)
				}
			}
			partes = append(partes, cartaoEmTexto(a, idx, total))
			propostas = append(propostas, a.ID)
		}
	}
	return resultadoTurno{tipo: "consulta", conversa: cv, resposta: strings.Join(nonEmpty(partes), "\n\n"), propostas: propostas}
}

func nonEmpty(p []string) []string {
	var out []string
	for _, x := range p {
		if x != "" {
			out = append(out, x)
		}
	}
	return out
}

// eSim: só «sim», «confirmar» e «confirmo» (com ou sem número) confirmam.
func eSim(palavra, resto string) bool {
	return (palavra == "sim" || palavra == "confirmar" || palavra == "confirmo") && (resto == "" || isNumero(resto))
}

func isNumero(s string) bool { n, err := strconv.Atoi(s); return err == nil && n > 0 }

func (s *Service) erroDoAssistente(ctx context.Context, err error, conversa uuid.UUID) resultadoTurno {
	e, ok := apperr.As(err)
	if !ok {
		slog.ErrorContext(ctx, "atendente whatsapp: falha do assistente", "erro", err.Error())
		return resultadoTurno{tipo: "erro", conversa: conversa, resposta: msgIndisponivel}
	}
	switch {
	case e.Code == iagasto.CodigoTeto:
		return resultadoTurno{tipo: "teto", conversa: conversa, resposta: msgTeto}
	case e.Code == iagasto.CodigoDesligada: // o texto diz quem desligou: a empresa ou o sistema
		return resultadoTurno{tipo: "recusa", conversa: conversa, resposta: limpa(e.Msg)}
	case e.Code == iagasto.CodigoTetoPlataforma:
		return resultadoTurno{tipo: "teto", conversa: conversa, resposta: limpa(e.Msg)}
	case e.Kind == apperr.KindForbidden:
		return resultadoTurno{tipo: "recusa", conversa: conversa, resposta: "O seu grupo de acesso não usa o Assistente. Solicite o acesso a quem administra o Nitrous."}
	case e.Kind == apperr.KindTooManyRequests:
		return resultadoTurno{tipo: "recusa", conversa: conversa, resposta: "Muitas mensagens em sequência. Aguarde um minuto e tente novamente."}
	}
	return resultadoTurno{tipo: "erro", conversa: conversa, resposta: limpa(e.Msg)}
}

// pendentes são as propostas desta pessoa, ainda válidas, feitas numa conversa DESTE CANAL (WhatsApp ou Telegram). Uma proposta feita na tela
// do Nitrous, ou em outro canal, não se confirma por aqui (e o contrário também não): cada canal confirma o que mostrou.
// extra é uma conversa do WhatsApp ainda não registrada em whatsapp_turnos (a do turno em andamento).
func (s *Service) pendentes(ctx context.Context, canal string, uid, extra uuid.UUID) ([]assistente.IAAcao, error) {
	todas, err := s.ia.ListarAcoes(ctx, assistente.EstadoProposta)
	if err != nil {
		return nil, err
	}
	if len(todas) == 0 {
		return nil, nil
	}
	ids := map[uuid.UUID]bool{}
	if extra != uuid.Nil {
		ids[extra] = true
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT DISTINCT conversa_id FROM whatsapp_turnos WHERE user_id = $1 AND canal = $2 AND conversa_id IS NOT NULL`, uid, canal)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			ids[id] = true
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	var out []assistente.IAAcao
	for _, a := range todas {
		if a.ConversaID != nil && ids[*a.ConversaID] && a.ExpiraEm.After(s.Agora()) {
			out = append(out, a)
		}
	}
	// da mais antiga para a mais nova: «SIM 1» é a primeira que a pessoa viu
	sort.Slice(out, func(i, j int) bool { return out[i].CriadaEm.Before(out[j].CriadaEm) })
	return out, nil
}

// indiceDaProposta devolve o número (a partir de 1) da proposta na lista, ou 0.
func indiceDaProposta(pend []assistente.IAAcao, id uuid.UUID) int {
	for i, a := range pend {
		if a.ID == id {
			return i + 1
		}
	}
	return 0
}

// listaPropostas lista as propostas esperando, cada uma com o número do «SIM n» e o título.
func listaPropostas(pend []assistente.IAAcao) string {
	var b strings.Builder
	for i, a := range pend {
		b.WriteString(strconv.Itoa(i+1) + ") " + limpa(a.Cartao.Titulo) + "\n")
	}
	return strings.TrimSpace(b.String())
}

func msgEscolhaProposta(pend []assistente.IAAcao) string {
	return "Há mais de uma proposta aguardando confirmação:\n" + listaPropostas(pend) + "\nResponda *SIM 1*, *SIM 2*... para confirmar uma delas, ou *NÃO* para cancelar todas."
}

func (s *Service) cancelar(ctx context.Context, pend []assistente.IAAcao) resultadoTurno {
	n := 0
	for _, a := range pend {
		if _, err := s.ia.Cancelar(ctx, a.ID); err == nil {
			n++
		}
	}
	txt := "Cancelado. Nada foi gravado."
	if n > 1 {
		txt = fmt.Sprintf("Canceladas %d propostas. Nada foi gravado.", n)
	}
	return resultadoTurno{tipo: "cancelamento", resposta: txt}
}

func (s *Service) confirmar(ctx context.Context, pend []assistente.IAAcao, indice string) resultadoTurno {
	alvo := 0
	switch {
	case indice != "":
		n, _ := strconv.Atoi(indice)
		if n < 1 || n > len(pend) {
			return resultadoTurno{tipo: "recusa", resposta: "Proposta não encontrada. " + msgEscolhaProposta(pend)}
		}
		alvo = n - 1
	case len(pend) > 1:
		return resultadoTurno{tipo: "recusa", resposta: msgEscolhaProposta(pend)}
	}
	a := pend[alvo]
	res, err := s.ia.Confirmar(ctx, a.ID)
	switch {
	case err != nil:
		return resultadoTurno{tipo: "erro", resposta: "Não foi possível executar: " + errMsg2(err)}
	case res.Mudou:
		return resultadoTurno{tipo: "recusa", resposta: "Os dados foram alterados após a proposta e nada foi executado. Confira novamente:\n\n" + cartaoEmTexto(res.Acao, 1, 1)}
	case !res.Executada:
		return resultadoTurno{tipo: "recusa", resposta: "Não executado: " + limpa(res.Acao.Erro)}
	}
	txt := "Ação concluída."
	if r := res.Acao.Resultado; r != nil {
		txt = "Feito: " + limpa(r.Texto)
		if r.Link != "" && s.cfg.URLApp != "" {
			txt += "\n" + strings.TrimRight(s.cfg.URLApp, "/") + r.Link
		}
	}
	if len(pend) > 1 {
		// os números mudam quando uma sai da fila: mostra os atuais
		resto := append(append([]assistente.IAAcao{}, pend[:alvo]...), pend[alvo+1:]...)
		txt += "\n\nAinda aguardando:\n" + listaPropostas(resto) + "\n(*SIM n* confirma, *NÃO* cancela.)"
	}
	return resultadoTurno{tipo: "confirmacao", resposta: txt}
}

func errMsg2(err error) string {
	if e, ok := apperr.As(err); ok {
		return limpa(e.Msg)
	}
	return "erro interno."
}

const validadeConhecido = 10 * time.Minute

func (s *Service) conhecido(numero string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.conhecidos[numero]
	return ok && s.Agora().Sub(t) < validadeConhecido
}

func (s *Service) marcarConhecido(numero string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	agora := s.Agora()
	if len(s.conhecidos) > 10000 {
		for n, t := range s.conhecidos {
			if agora.Sub(t) >= validadeConhecido {
				delete(s.conhecidos, n)
			}
		}
	}
	s.conhecidos[numero] = agora
}
