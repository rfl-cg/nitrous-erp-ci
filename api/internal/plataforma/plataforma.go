// Package plataforma é o console do dono do ERP (CD-00 a CD-07, docs/modulos/console-dono.md): o que acontece na plataforma inteira,
// fora do ERP das empresas. Só o dono entra (lista NITROUS_ADMIN_PRODUTO_EMAILS, com verificação em duas etapas e sessão curta).
//
// Toda leitura entre empresas usa o papel nitrous_sys (sem superusuário e sem BYPASSRLS), só nas colunas e tabelas que a migration 0270
// liberou e só de forma agregada: os dados de clientes finais das empresas (nomes, CPFs, vendas detalhadas) não aparecem aqui.
// Toda ação grava no registro de auditoria do console (plataforma_auditoria), na mesma transação.
package plataforma

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cupons"
	"nitrous/api/internal/iam"
	"nitrous/api/internal/mensalidades"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/registro"
	"nitrous/api/internal/platform/rotuloslog"
	"nitrous/api/internal/platform/segredo"
	"nitrous/api/internal/platform/storage"
	"nitrous/api/internal/platform/texto"
	"nitrous/api/internal/platform/webpush"
	"nitrous/api/internal/platform/whatsapp"
	"nitrous/api/internal/registros"
)

// EnviadorSenha envia o link de redefinição de senha (que também é o convite do administrador) e cria empresa com convite; o iam.Service cumpre.
type EnviadorSenha interface {
	EnviarLinkSenha(ctx context.Context, email string) error
	// CriarEmpresaConvidada cria a empresa com o administrador convidado por e-mail (EMP-03), tudo ou nada.
	CriarEmpresaConvidada(ctx context.Context, in iam.ConviteEmpresa) (iam.EmpresaCriada, error)
}

// WhatsApp é o que o console sabe do WhatsApp (Evolution). A integração real (WA-01) vive em outro branch: enquanto ninguém
// registra um provedor, o console mostra «não configurado».
type WhatsApp interface {
	Status(ctx context.Context) (WhatsAppStatus, error)
}

type WhatsAppStatus struct {
	Conectado bool   `json:"conectado"`
	Detalhe   string `json:"detalhe,omitempty"`
}

// Telegram é o que o console sabe do bot da plataforma (CON-11); o serviço do Telegram cumpre (por um adaptador na montagem).
type Telegram interface {
	Status(ctx context.Context) (TelegramStatus, error)
}

type TelegramStatus struct {
	Configurado bool   `json:"configurado"`
	Conectado   bool   `json:"conectado"`
	Bot         string `json:"bot"`
	WebhookOK   bool   `json:"webhook_ok"`
	Detalhe     string `json:"detalhe,omitempty"`
}

type Service struct {
	db                          *db.DB
	cfg                         config.Console
	donos                       []string // NITROUS_ADMIN_PRODUTO_EMAILS
	env                         string
	Now                         func() time.Time
	mail                        mail.Sender
	senh                        EnviadorSenha
	passos                      PassosDaImplantacao // CD-39: o checklist do ERP (ComImplantacao)
	cadastroFechadoPeloServidor bool                // CD-40: NITROUS_CADASTRO_ABERTO=false
	// identidade é o que a passkey do console usa do iam (veja passkey.go).
	identidade Identidade
	appURL,
	versao string
	// WhatsApp é opcional (WA-01).
	WhatsApp WhatsApp
	// Telegram é opcional (CON-11).
	Telegram Telegram
	// WA-03: operação do WhatsApp da plataforma (veja whatsapp_operacao.go).
	instanciaWA    string
	retencaoCodDia int
	provWA         whatsapp.Provedor // estado ao vivo para o painel; opcional
	envioRealWA    bool              // CD-36: as empresas enviam de verdade neste servidor
	tetoNumerosWA  int               // CD-36: teto de números de empresas; 0 = o padrão da mensageria
	flapJanela     time.Duration
	// Sincrono faz o e-mail de aviso sair antes de RegistrarConexao voltar (testes).
	Sincrono bool

	mu                       sync.Mutex
	vistas                   map[uuid.UUID]bool // famílias de sessão que já têm linha em plataforma_sessoes
	bloqueadas               map[uuid.UUID]estadoEmpresa
	bloqueadasT              time.Time
	termos                   *termoVigente // CD-46: versão vigente (cache)
	termosT                  time.Time
	ips                      *BloqueioIP // CD-45: bloqueio de endereço
	emergenciaLigada         bool        // CD-45: somente leitura de emergência (cache)
	emergenciaT              time.Time
	leiturasEmergencia       atomic.Int64
	leituras                 map[string]time.Time // última auditoria de leitura por sessão e tela
	avisando                 bool                 // a rotina do resumo e dos alertas (CD-18) está rodando
	alertasEm                time.Time            // última vez que a rotina conferiu os alertas
	detectando               bool                 // REG-07: a conferência dos padrões está rodando
	detectadoEm              time.Time
	rotinas                  map[string]*rotinaProgramada // ALE-71A: as rotinas que este servidor programou
	push                     webpush.Enviador             // CD-43: nil = notificação não configurada
	fones                    TelefonesDosDonos
	tamCache                 cacheTamanhos
	sentry                   map[string]cacheSentry // por projeto
	saldoCache               cacheSaldo
	deepseekKey, deepseekURL string
	req                      *contadorReq
	cofreMed                 *segredo.Medidor // SEG-16: segredos por chave do cofre
	col                      coletor
	status                   memoriaStatus  // CD-19: página pública de status
	github                   memoriaGitHub  // tela «GitHub» do console
	dom                      memoriaDominio // CD-30 (dominio.go)
	statusURL                string         // NITROUS_STATUS_URL; vazio = <app>/status
	httpCli                  httpDoer
	detalhesErros            memoriaErros       // tela «Erros e desempenho» (CD-48)
	gh                       issuesEstado       // CD-47: issues do GitHub (issues.go)
	lotes                    memoriaLotes       // tela «Lotes e publicações»
	atualizacoes             estadoAtualizacoes // atualizacoes.go
	registros                *registros.Service
	cupons                   *cupons.Service
	arquivos                 storage.Storage                                                                                   // anexos das ideias
	mensalidades             *mensalidades.Service                                                                             // SAAS-06 e SAAS-08
	cortesia                 func(ctx context.Context, empresa uuid.UUID, servico string, ate *time.Time, motivo string) error // ComCortesia
	// AoMudarPlano é avisada depois de cada gravação de plano, catálogo ou contrato (ligada na montagem do app).
	AoMudarPlano func()
}

func NewService(d *db.DB, cfg config.Config, mailer mail.Sender, senh EnviadorSenha, versao string) *Service {
	s := &Service{db: d, cfg: cfg.Console, donos: cfg.AdminProdutoEmails, env: cfg.Env, Now: time.Now, mail: mailer, senh: senh, appURL: cfg.AppURL, versao: versao,
		vistas: map[uuid.UUID]bool{}, req: novoContadorReq(), httpCli: clienteHTTP()}
	s.dom.resolvedor = net.DefaultResolver
	s.instanciaWA, s.retencaoCodDia, s.flapJanela = cfg.WhatsAppInstancia, cfg.WhatsAppCodigosRetencaoDias, time.Duration(cfg.WhatsAppQuedaJanelaMin)*time.Minute
	s.envioRealWA, s.tetoNumerosWA = cfg.EnvioRealWhatsApp(), cfg.MensageriaMaxInstancias
	s.col.cfg = cfg.Console
	s.col.uploadDir, s.col.storageDriver = cfg.UploadDir, cfg.StorageDriver // espaço em disco (CD-27)
	s.statusURL = cfg.Console.StatusURL
	s.deepseekKey, s.deepseekURL = cfg.AI.DeepSeekKey, cfg.AI.DeepSeekBaseURL
	return s
}

// ComMensalidades liga o motor de cobrança (assinaturas, receita e nota no console).
func (s *Service) ComMensalidades(m *mensalidades.Service) *Service {
	s.mensalidades = m
	return s
}

// ComHTTP troca o cliente HTTP das consultas externas (Docker, Sentry, DeepSeek): os testes usam servidores falsos.
func (s *Service) ComHTTP(c httpDoer) *Service { s.httpCli = c; return s }

// ---------- Acesso do dono (CD-00) ----------

// Dono é quem passou por todas as conferências do console.
type Dono struct {
	UserID  uuid.UUID
	Email   string
	Nome    string
	Familia uuid.UUID
	Entrou  time.Time // início da sessão (o login), de onde conta a duração máxima
	Expira  time.Time
	Papel   string // PapelDono, ou o papel da pessoa da equipe do console (CD-44)
}

func naoEncontrado() error { return apperr.NotFound("Recurso") }

func (s *Service) sessaoMax() time.Duration {
	h := s.cfg.SessaoHoras
	if h < 1 {
		h = 8
	}
	return time.Duration(h) * time.Hour
}

func (s *Service) ehDono(email string) bool {
	email = texto.NormalizarEmail(email)
	for _, e := range s.donos {
		if e == email {
			return true
		}
	}
	return false
}

// Dono confere, a cada requisição, que o principal pode usar o console: usuário (nunca chave de API) cujo e-mail está na lista de donos,
// ou, com NITROUS_CONSOLE_EQUIPE ligada, pessoa da equipe do console numa rota que o papel dela alcança (equipe_acesso.go); em ambos, com
// a verificação em duas etapas ligada e a sessão dentro do prazo. Quem não passa recebe 404, igual a uma rota que não existe.
// A primeira requisição de cada sessão registra a entrada na auditoria e manda o aviso por e-mail.
func (s *Service) Dono(ctx context.Context) (Dono, error) {
	return s.donoDe(ctx)
}

func (s *Service) donoDe(ctx context.Context) (Dono, error) {
	const tipo = "usuario"
	p, ok := authctx.From(ctx)
	if !ok || p.Tipo != tipo || p.UserID == uuid.Nil || len(s.donos) == 0 {
		return Dono{}, naoEncontrado()
	}
	if p.EmailNaoConfirmado {
		return Dono{}, apperr.EmailNaoConfirmado()
	}
	d := Dono{UserID: p.UserID, Nome: p.Nome, Familia: p.FamiliaSessao, Papel: PapelDono}
	var ativo, doisFatores bool
	var entrou *time.Time
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT email, ativo, nome FROM users WHERE id = $1`, p.UserID).Scan(&d.Email, &ativo, &d.Nome); err != nil {
			return err
		}
		if !s.ehDono(d.Email) {
			// CD-44: a equipe só passa com a chave ligada, na conta ativa e na rota do papel dela
			d.Papel = ""
			operacao := operacaoDoConsole(ctx)
			if !s.cfg.Equipe || !ativo || operacao == "" {
				return nil
			}
			papel, err := s.papelNaEquipe(ctx, tx, p.UserID)
			if err != nil || !equipeAlcanca(papel, operacao) {
				return err
			}
			// com o Cloudflare Access conferido, liberar o e-mail de uma pessoa não a deixa entrar na conta de outra
			if s.accessConferido() && !strings.EqualFold(authctx.EmailDoAccess(ctx), d.Email) {
				return nil
			}
			d.Papel = papel
		} else if e := authctx.EmailDoAccess(ctx); e != "" && !strings.EqualFold(e, d.Email) {
			slog.WarnContext(ctx, "console: o e-mail do Cloudflare Access difere do e-mail da conta do dono", "user", p.UserID)
		}
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM usuario_2fa WHERE user_id = $1 AND ativada_em IS NOT NULL)`, p.UserID).Scan(&doisFatores); err != nil {
			return err
		}
		if tipo == "usuario" && p.FamiliaSessao != uuid.Nil {
			// a família do refresh token tem o id do primeiro token: o created_at dele é a hora do login
			e := tx.QueryRow(ctx, `SELECT created_at FROM refresh_tokens WHERE id = $1`, p.FamiliaSessao).Scan(&entrou)
			if e != nil && !errors.Is(e, pgx.ErrNoRows) {
				return e
			}
		}
		return nil
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Dono{}, naoEncontrado()
	}
	if err != nil {
		return Dono{}, err
	}
	if !ativo || d.Papel == "" {
		return Dono{}, naoEncontrado()
	}
	if !doisFatores {
		return Dono{}, apperr.ForbiddenCode("duas-etapas-necessaria", "O console exige a verificação em duas etapas. Ative-a na sua conta do ERP e entre novamente.")
	}
	if tipo == "usuario" {
		if entrou == nil {
			return Dono{}, apperr.Unauthorized("Sua sessão no console expirou. Entre novamente.")
		}
		d.Entrou = *entrou
		d.Expira = entrou.Add(s.sessaoMax())
		if !s.Now().Before(d.Expira) {
			return Dono{}, apperr.UnauthorizedCode("sessao-console-expirada", "Sua sessão no console expirou. Entre novamente.")
		}
		s.registrarEntrada(ctx, d)
	}
	return d, nil
}

// registrarEntrada grava a primeira requisição de cada sessão: linha em plataforma_sessoes, auditoria e e-mail de aviso ao dono.
func (s *Service) registrarEntrada(ctx context.Context, d Dono) {
	s.mu.Lock()
	visto := s.vistas[d.Familia]
	s.mu.Unlock()
	if visto || d.Familia == uuid.Nil {
		return
	}
	ip, ua := authctx.IP(ctx), authctx.UserAgent(ctx)
	var nova bool
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO plataforma_sessoes (familia_id, user_id, email, ip, navegador) VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`,
			d.Familia, d.UserID, d.Email, ip, ua)
		if err != nil {
			return err
		}
		if nova = tag.RowsAffected() == 1; nova {
			return s.auditarTx(ctx, tx, d, Acao{Nome: "console.entrada", AlvoTipo: "sessao", AlvoNome: d.Email})
		}
		return nil
	})
	if err != nil {
		slog.ErrorContext(ctx, "console: registro da entrada", "err", err)
		return
	}
	s.mu.Lock()
	s.vistas[d.Familia] = true
	s.mu.Unlock()
	if nova {
		s.avisarEntrada(ctx, d, ip, ua)
	}
}

func (s *Service) avisarEntrada(ctx context.Context, d Dono, ip, ua string) {
	quando := "Quando: " + br.DataHoraBRDe(s.Now()) + "\nIP: " + ip + "\nNavegador: " + ua + "\n\n"
	s.enviarAviso(ctx, []string{d.Email}, "console: aviso de entrada", "Nova entrada no console do Nitrous",
		"Olá, "+d.Nome+".\n\nHouve uma entrada nova no console do dono do Nitrous ERP.\n\n"+quando+
			"Se não foi você, altere a sua senha imediatamente e encerre as sessões abertas. O registro de auditoria do console mantém todas as ações realizadas.\n")
	if d.Papel == PapelDono {
		return
	}
	// CD-44: a entrada de uma pessoa da equipe também chega aos donos
	s.enviarAviso(ctx, s.donos, "console: aviso de entrada da equipe", "Entrada da equipe no console do Nitrous",
		d.Nome+" ("+d.Email+"), "+nomeDoPapel(d.Papel)+", entrou no console do Nitrous ERP.\n\n"+quando+
			"Para encerrar o acesso, abra «Equipe do console» e remova a pessoa.\n")
}

// enviarAviso é o envio comum dos avisos do console por e-mail: em segundo plano (na hora, com s.Sincrono); sem SMTP, nada sai.
func (s *Service) enviarAviso(ctx context.Context, para []string, tarefa, assunto, corpo string) {
	if s.mail == nil || !s.mail.Ativo() || len(para) == 0 {
		return
	}
	ctx = context.WithoutCancel(ctx)
	enviar := func(ctx context.Context) {
		for _, p := range para {
			if err := s.mail.Enviar(ctx, mail.Msg{Para: p, Assunto: assunto, Corpo: corpo}); err != nil {
				slog.ErrorContext(ctx, tarefa+" por e-mail", "err", err)
			}
		}
	}
	if s.Sincrono {
		enviar(ctx)
		return
	}
	jobs.Go(ctx, tarefa, func() {
		ctx, cancela := context.WithTimeout(ctx, 30*time.Second)
		defer cancela()
		enviar(ctx)
	})
}

// ---------- Auditoria do console ----------

// Acao descreve o que o dono fez.
type Acao struct {
	Nome      string // ex.: empresa.suspender
	AlvoTipo  string // empresa, config, sessao...
	EmpresaID uuid.UUID
	AlvoNome  string
	Motivo    string
	Dados     any
}

func (s *Service) auditarTx(ctx context.Context, tx pgx.Tx, d Dono, a Acao) error {
	var dados []byte
	if a.Dados != nil {
		dados, _ = json.Marshal(a.Dados)
	}
	var emp *uuid.UUID
	if a.EmpresaID != uuid.Nil {
		emp = &a.EmpresaID
	}
	ua := authctx.UserAgent(ctx)
	_, err := tx.Exec(ctx, `INSERT INTO plataforma_auditoria (id, ator_id, ator_email, acao, alvo_tipo, empresa_id, alvo_nome, motivo, dados, ip, navegador, operacao_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,NULLIF($12,''))`,
		uuid.Must(uuid.NewV7()), d.UserID, d.Email, a.Nome, a.AlvoTipo, emp, a.AlvoNome, a.Motivo, dados, authctx.IP(ctx), ua, registro.IDOperacao(ctx))
	return err
}

type RegistroAuditoria struct {
	ID        uuid.UUID       `json:"id"`
	Quando    time.Time       `json:"quando"`
	Quem      string          `json:"quem"`
	Acao      string          `json:"acao"`
	AcaoNome  string          `json:"acao_nome" doc:"Nome da ação em português"`
	AlvoTipo  string          `json:"alvo_tipo"`
	EmpresaID *uuid.UUID      `json:"empresa_id,omitempty"`
	Alvo      string          `json:"alvo"`
	Motivo    string          `json:"motivo"`
	Dados     json.RawMessage `json:"dados,omitempty"`
	IP        string          `json:"ip"`
}

type AuditoriaPagina struct {
	Itens  []RegistroAuditoria `json:"itens"`
	Total  int                 `json:"total"`
	Pagina int                 `json:"pagina"`
	PorPag int                 `json:"por_pagina"`
}

func (s *Service) Auditoria(ctx context.Context, pagina, porPagina int) (AuditoriaPagina, error) {
	if _, err := s.Dono(ctx); err != nil {
		return AuditoriaPagina{}, err
	}
	// SysTx: fora do tenant, padrão fixo.
	jan := db.NovaJanela(pagina, porPagina, 50, 200)
	pagina, porPagina = jan.Page, jan.Per
	out := AuditoriaPagina{Itens: []RegistroAuditoria{}, Pagina: pagina, PorPag: porPagina}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM plataforma_auditoria`).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := jan.SQLParam(1)
		rows, err := tx.Query(ctx, `SELECT id, ocorrido_em, ator_email, acao, alvo_tipo, empresa_id, alvo_nome, motivo, dados, ip
			FROM plataforma_auditoria ORDER BY ocorrido_em DESC, id DESC`+limite, argsJ...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r RegistroAuditoria
			var dados []byte
			if err := rows.Scan(&r.ID, &r.Quando, &r.Quem, &r.Acao, &r.AlvoTipo, &r.EmpresaID, &r.Alvo, &r.Motivo, &dados, &r.IP); err != nil {
				return err
			}
			r.Dados = dados
			r.AcaoNome = rotuloslog.NomeConsole(r.Acao)
			out.Itens = append(out.Itens, r)
		}
		return rows.Err()
	})
	return out, err
}

// ---------- Quem sou eu ----------

type Eu struct {
	Email    string    `json:"email"`
	Nome     string    `json:"nome"`
	Ambiente string    `json:"ambiente" doc:"dev, test, ci ou prod"`
	Host     string    `json:"host"`
	Expira   time.Time `json:"sessao_expira_em"`
	Versao   string    `json:"versao"`
	Papel    string    `json:"papel" enum:"dono,suporte,financeiro,leitura"`
	Telas    []string  `json:"telas,omitempty" doc:"Telas que a pessoa da equipe vê; vazio para o dono, que vê todas"`
}

func (s *Service) Eu(ctx context.Context) (Eu, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return Eu{}, err
	}
	eu := Eu{Email: d.Email, Nome: d.Nome, Ambiente: s.env, Host: s.cfg.Host, Expira: d.Expira, Versao: s.versao, Papel: d.Papel}
	if d.Papel != PapelDono {
		eu.Telas = telasDoPapel(d.Papel)
	}
	return eu, nil
}

// accessConferido diz se a API confere o JWT do Cloudflare Access nas rotas do console (mesma condição de app.exigeCFAccess).
func (s *Service) accessConferido() bool {
	return s.cfg.Host != "" && s.cfg.CFAccessTeam != "" && s.cfg.CFAccessAUD != ""
}

// ---------- Empresas bloqueadas (suspensa ou cancelada) e empresas só para leitura (teste vencido): usado pelo ERP ----------

const validadeBloqueadas = 20 * time.Second

// estadoEmpresa é o que o ERP precisa saber de uma empresa que não está «normal».
type estadoEmpresa struct {
	bloqueada, somenteLeitura bool
	restricao                 string // SAAS-06: mensalidades.RestricaoAtraso ou RestricaoCancelamento
}

func (s *Service) estadoDe(ctx context.Context, tenant uuid.UUID) estadoEmpresa {
	s.mu.Lock()
	if s.bloqueadas != nil && s.Now().Sub(s.bloqueadasT) < validadeBloqueadas {
		b := s.bloqueadas[tenant]
		s.mu.Unlock()
		return b
	}
	s.mu.Unlock()
	m := map[uuid.UUID]estadoEmpresa{}
	err := func() error {
		// direto no pool, sem transação: o login chama isto dentro de outra transação e não pode pedir uma segunda conexão presa
		rows, err := s.db.Sys.Query(ctx, `SELECT id, situacao IN ('suspensa', 'cancelada'), (situacao = 'teste' AND teste_ate IS NOT NULL AND teste_ate < $1)
			FROM app_console_tenants() WHERE situacao IN ('suspensa', 'cancelada') OR (situacao = 'teste' AND teste_ate IS NOT NULL AND teste_ate < $1)`, s.Now())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			var e estadoEmpresa
			if err := rows.Scan(&id, &e.bloqueada, &e.somenteLeitura); err != nil {
				return err
			}
			m[id] = e
		}
		if err := rows.Err(); err != nil {
			return err
		}
		return s.restricoesDeCobranca(ctx, m)
	}()
	if err != nil {
		slog.ErrorContext(ctx, "console: lista de empresas bloqueadas", "err", err)
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.bloqueadas[tenant] // falha do banco: mantém a última lista conhecida
	}
	s.mu.Lock()
	s.bloqueadas, s.bloqueadasT = m, s.Now()
	s.mu.Unlock()
	return m[tenant]
}

// EmpresaBloqueada diz se a empresa foi suspensa ou cancelada. A lista vem de um cache de 20 s (e é renovada na hora quando o dono
// suspende ou reativa), para o login e cada requisição autenticada não pagarem uma consulta a mais.
func (s *Service) EmpresaBloqueada(ctx context.Context, tenant uuid.UUID) bool {
	return s.estadoDe(ctx, tenant).bloqueada
}

// MsgSomenteLeitura é o que a pessoa lê quando o teste da empresa acabou e ela tenta gravar.
const MsgSomenteLeitura = "O período de teste desta empresa terminou: o acesso está em modo somente consulta. Seus dados estão armazenados. Fale com o suporte do Nitrous para escolher um plano."

// ChecarSomenteLeitura é a guarda de sessão do teste vencido (EMP-04): recusa (409, «plano-somente-leitura») toda gravação de uma
// empresa cujo teste terminou. Vale para a API e para o MCP (a mesma guarda das duas). Nunca apaga nada. Mesmo cache curto do bloqueio.
// A somente leitura de emergência (CD-45) usa esta mesma guarda: não alcança login, leituras nem o console.
func (s *Service) ChecarSomenteLeitura(ctx context.Context) error {
	p, ok := authctx.From(ctx)
	if !ok || p.TenantID == uuid.Nil {
		return nil
	}
	if s.emergencia(ctx) {
		return apperr.ConflictCode("somente-leitura-emergencia", MsgSomenteLeituraGeral)
	}
	switch e := s.estadoDe(ctx, p.TenantID); {
	case e.restricao == mensalidades.RestricaoAtraso:
		return apperr.ConflictCode("plano-somente-leitura", MsgSomenteLeituraAtraso)
	case e.restricao == mensalidades.RestricaoCancelamento:
		return apperr.ConflictCode("plano-somente-leitura", MsgSomenteLeituraCancelamento)
	case e.somenteLeitura:
		return apperr.ConflictCode("plano-somente-leitura", MsgSomenteLeitura)
	}
	return nil
}

// Mensagens da somente consulta pela cobrança (SAAS-06), com o mesmo código da do teste vencido.
const (
	MsgSomenteLeituraAtraso       = "O acesso desta empresa está em modo somente consulta porque há uma mensalidade em atraso. Os dados estão armazenados. Regularize em Meu plano."
	MsgSomenteLeituraCancelamento = "O acesso desta empresa está em modo somente consulta porque a assinatura foi cancelada. Os dados estão armazenados. Contrate novamente em Meu plano."
)

// restricoesDeCobranca acrescenta as empresas restritas pela cobrança; com ela desligada, ninguém (R1).
func (s *Service) restricoesDeCobranca(ctx context.Context, m map[uuid.UUID]estadoEmpresa) error {
	if !s.mensalidades.Ligada() {
		return nil
	}
	rows, err := s.db.Sys.Query(ctx, `SELECT empresa_id, restricao_motivo FROM plataforma_assinaturas WHERE restrita_desde IS NOT NULL`)
	if err != nil {
		return err
	}
	var id uuid.UUID
	var motivo string
	_, err = pgx.ForEachRow(rows, []any{&id, &motivo}, func() error {
		e := m[id]
		e.restricao = motivo
		m[id] = e
		return nil
	})
	return err
}

// InvalidarAcesso faz a próxima requisição reler quem está bloqueado ou em somente consulta.
func (s *Service) InvalidarAcesso() { s.invalidarBloqueadas() }

func (s *Service) invalidarBloqueadas() {
	s.mu.Lock()
	s.bloqueadas = nil
	s.mu.Unlock()
}
