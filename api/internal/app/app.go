// Package app monta o servidor completo: API HTTP (/v1), MCP (/mcp) e health checks.
package app

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/adquirentes"
	"nitrous/api/internal/adquirentes/cielo"
	"nitrous/api/internal/adquirentes/getnet"
	"nitrous/api/internal/adquirentes/mercadopoint"
	"nitrous/api/internal/adquirentes/pagseguro"
	"nitrous/api/internal/adquirentes/rede"
	"nitrous/api/internal/adquirentes/stone"
	"nitrous/api/internal/agenda"
	"nitrous/api/internal/ai"
	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/aprovacaomcp"
	"nitrous/api/internal/assistente"
	"nitrous/api/internal/atendente"
	"nitrous/api/internal/atendimentoia"
	"nitrous/api/internal/avisos"
	"nitrous/api/internal/buscaglobal"
	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/canais"
	"nitrous/api/internal/canais/amazon"
	"nitrous/api/internal/canais/magalu"
	"nitrous/api/internal/canais/ml"
	"nitrous/api/internal/canais/nuvemshop"
	"nitrous/api/internal/canais/shopee"
	"nitrous/api/internal/canais/shopify"
	"nitrous/api/internal/canais/tray"
	"nitrous/api/internal/catalogo"
	"nitrous/api/internal/cobranca"
	"nitrous/api/internal/comunicados"
	"nitrous/api/internal/concorrentes"
	"nitrous/api/internal/condicoes"
	"nitrous/api/internal/consultas"
	"nitrous/api/internal/contabilidade"
	"nitrous/api/internal/conversa"
	"nitrous/api/internal/cupons"
	"nitrous/api/internal/dadosexemplo"
	"nitrous/api/internal/emailconfig"
	"nitrous/api/internal/entradaxml"
	"nitrous/api/internal/entregas"
	"nitrous/api/internal/equipes"
	"nitrous/api/internal/estoque"
	"nitrous/api/internal/estoque/reserva"
	"nitrous/api/internal/exportacao"
	"nitrous/api/internal/fechamento"
	"nitrous/api/internal/fidelidade"
	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/fiscal/calendario"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/notasservico"
	"nitrous/api/internal/fiscal/pacote"
	"nitrous/api/internal/flex"
	"nitrous/api/internal/frete"
	"nitrous/api/internal/google"
	"nitrous/api/internal/iagasto"
	"nitrous/api/internal/iam"
	"nitrous/api/internal/iaresumo"
	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/integracoes/asaas"
	"nitrous/api/internal/integracoes/correios"
	"nitrous/api/internal/integracoes/emailoauth"
	"nitrous/api/internal/integracoes/jadlog"
	"nitrous/api/internal/integracoes/melhorenvio"
	"nitrous/api/internal/integracoes/mercadopago"
	"nitrous/api/internal/integracoes/whatsappoficial"
	"nitrous/api/internal/itens"
	"nitrous/api/internal/liberacao"
	"nitrous/api/internal/marketing"
	"nitrous/api/internal/mcpserver"
	"nitrous/api/internal/melhoria"
	"nitrous/api/internal/mensalidades"
	"nitrous/api/internal/migracao"
	"nitrous/api/internal/notificacoes"
	"nitrous/api/internal/numeracao"
	"nitrous/api/internal/onboarding"
	"nitrous/api/internal/painel"
	"nitrous/api/internal/planos"
	dono "nitrous/api/internal/plataforma"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/linkpublico"
	"nitrous/api/internal/platform/mail"
	"nitrous/api/internal/platform/mensageria"
	"nitrous/api/internal/platform/metricas"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/perms"
	redeplat "nitrous/api/internal/platform/rede" // apelido: o pacote adquirentes/rede já se chama rede aqui
	"nitrous/api/internal/platform/registro"
	"nitrous/api/internal/platform/segredo"
	"nitrous/api/internal/platform/storage"
	"nitrous/api/internal/platform/turnstile"
	"nitrous/api/internal/platform/webpush"
	"nitrous/api/internal/platform/webstatic"
	"nitrous/api/internal/platform/whatsapp"
	"nitrous/api/internal/platform/whatsapp/graph"
	"nitrous/api/internal/platform/whatsapp/receptor"
	"nitrous/api/internal/portal"
	"nitrous/api/internal/preferencias"
	"nitrous/api/internal/prospeccao"
	"nitrous/api/internal/registros"
	"nitrous/api/internal/relatorios"
	"nitrous/api/internal/relatorios/agendados"
	"nitrous/api/internal/rotas"
	"nitrous/api/internal/satisfacao"
	"nitrous/api/internal/seguranca"
	"nitrous/api/internal/telegram"
	"nitrous/api/internal/vendas"
	"nitrous/api/internal/webhooks"
)

type App struct {
	Cofre            *segredo.Medidor // SEG-16: contagem de segredos por chave (testes trocam o Pool)
	IA               *assistente.Service
	IAResumo         *iaresumo.Service
	Entregas         *entregas.Service         // ENT-10: o job de retomar avisos de saída sobe no main
	Integracoes      *integracoes.Service      // INT-00: Central de integrações
	MercadoPagoFalso *mercadopago.Falso        // MP-01: só fora de produção (NITROUS_MP_FALSO)
	Mensalidades     *mensalidades.Service     // SAAS-06: cobrança das mensalidades; cmd/nitrous chama Iniciar
	AsaasFalso       *asaas.Falso              // SAAS-06: só fora de produção (NITROUS_ASAAS_FALSO)
	MelhorEnvioFalso *melhorenvio.Falso        // ME-01: só fora de produção (NITROUS_ME_FALSO)
	CorreiosFalso    *correios.Falso           // CON-03a: só fora de produção (NITROUS_CORREIOS_FALSO)
	JadlogFalso      *jadlog.Falso             // CON-03b: só fora de produção (NITROUS_JADLOG_FALSO)
	GraphFalso       *graph.FalsoGraph         // WhatsApp oficial: Graph API de mentira, só fora de produção (NITROUS_WHATSAPP_GRAPH_FALSO)
	Frete            *frete.Service            // ME-01/CON-03a: cotação de frete (os testes ajustam o prazo)
	EmailOAuth       *emailconfig.Transporte   // CON-09: e-mails pelo Gmail/Outlook da empresa
	EmailOAuthFalso  *emailoauth.ProvedorFalso // CON-09: só fora de produção (NITROUS_EMAIL_OAUTH_FALSO)
	Google           *google.Service           // CON-08: Google Agenda e Planilhas
	GoogleFalso      *google.Falso             // CON-08: só fora de produção, no mesmo endereço do falso do e-mail
	Router           http.Handler
	API              huma.API
	IAM              *iam.Service
	Cadastros        *cadastros.Service
	Consultas        *consultas.Service
	Estoque          *estoque.Service
	Aprovacao        *aprovacao.Service
	Vendas           *vendas.Service
	Financeiro       *financeiro.Service
	Fiscal           *notas.Service
	NFSe             *notasservico.Service
	Mail             mail.Sender // servidor de e-mail da plataforma (os da empresa saem pelo Roteador dos services)
	EmailConfig      *emailconfig.Service
	Avisos           *avisos.Service
	Notificacoes     *notificacoes.Service
	Pacote           *pacote.Service        // pacote do contador (YT-05); cmd/nitrous chama Iniciar
	Exportacao       *exportacao.Service    // exportação de todos os dados da empresa (EXP-01); cmd/nitrous chama Iniciar
	Contabilidade    *contabilidade.Service // portal do contador (CT-01 a CT-07)
	Cobranca         *cobranca.Service
	Portal           *portal.Service     // portal do cliente (CLI-01)
	Satisfacao       *satisfacao.Service // NPS-01: pesquisa de satisfação pós-venda
	Condicoes        *condicoes.Service
	Equipes          *equipes.Service // PERM-04
	Relatorios       *relatorios.Service
	RelAgendados     *agendados.Service
	Painel           *painel.Service
	Eventos          *eventos.Despachante // distribui os eventos aos canais; cmd/nitrous chama Iniciar
	Webhooks         *webhooks.Service
	Marketing        *marketing.Service
	Agenda           *agenda.Service            // AG-01..AG-06; cmd/nitrous chama Iniciar (lembretes)
	Rotas            *rotas.Service             // LX-05; cmd/nitrous chama Iniciar (retenção dos pontos de check-in)
	Liberacao        *liberacao.Service         // SAAS-02: cmd/nitrous chama Iniciar (grava as observações)
	Mensageria       *mensageria.Service        // V-04: canais, consentimento e fila de WhatsApp/Telegram; cmd/nitrous chama Iniciar
	AtendimentoIA    *atendimentoia.Service     // CH-IA: respostas automáticas de IA aos clientes no WhatsApp (desligado por padrão em cada empresa)
	MensageriaFake   *mensageria.Fake           // só fora de produção: o que o provedor falso recebeu
	Canais           *canais.Service            // CV-01: contas de canais de venda; cmd/nitrous chama Iniciar
	Seguranca        *seguranca.Service         // alertas de segurança (S-09)
	Sensor           *seguranca.Sensor          // sensores de login e de rotas negadas
	Atendente        *atendente.Service         // WA-02: Assistente pelo WhatsApp (webhook da Evolution)
	WhatsApp         *whatsapp.Simulado         // só com NITROUS_WHATSAPP_PROVEDOR=simulado: o que o provedor simulado recebeu
	Plataforma       *dono.Service              // console do dono (CD-00..CD-07); cmd/nitrous chama Iniciar (coleta de métricas)
	EntradaXML       *entradaxml.Service        // CON-10: XML de compras por e-mail (rota pública assinada, chamada pelo Worker do Cloudflare)
	Concorrentes     *concorrentes.Service      // monitor de preços dos concorrentes (LX-09)
	MCPDeps          mcpserver.Deps             // as dependências do /mcp: o teste de paridade API x MCP (MCP-01) monta as ferramentas com elas
	Telegram         *telegram.Service          // CON-11: Telegram (bot da plataforma ou próprio); cmd/nitrous chama Iniciar
	TelegramFalso    *telegram.ServidorFalso    // só com NITROUS_TELEGRAM_FALSO=1 fora de produção: o Telegram de mentira
	Catalogo         *catalogo.Service          // catálogo público em PDF e link (CAT-01)
	Comunicados      *comunicados.Service       // LX-12
	PushFalso        *webpush.PushFalsoEnviador // LX-12: só em teste/E2E: o que o enviador de push falso recebeu
}

func New(cfg config.Config, d *db.DB) *App {
	return NewComObservabilidade(cfg, d, nil)
}

// Os registros da montagem não têm requisição nem empresa: ficam sem contexto, dentro do teto de check-registro (REG-06).
func NewComObservabilidade(cfg config.Config, d *db.DB, obs *observ.Observ) *App {
	r := chi.NewRouter()
	medidor := dono.NovoMedidor()
	bloqueioIP := dono.NovoBloqueioIP(d, cfg.Console) // CD-45: vem logo depois do ClientIP, que resolve o endereço atrás do proxy
	r.Use(httpapi.Nosniff, httpapi.LinkSigiloso(satisfacao.PrefixoPublico), httpapi.HSTS(cfg.CookieSecure), httpapi.RequestID, httpapi.ClientIP(cfg.TrustedProxies), requestLog, middleware.Recoverer, bloqueioIP.Middleware, obs.HTTP, httpapi.CorpoInterrompido, medidor.Middleware, soNoHostDoConsole(cfg.Console.Host), exigeCFAccess(cfg.Console.Host, cfAccessDe(cfg)))
	if cfg.Env == "prod" && strings.TrimSpace(cfg.TrustedProxies) == "" {
		slog.Warn("NITROUS_TRUSTED_PROXIES vazio em produção: o limite de tentativas por IP vai contar o IP do proxy (todos os usuários dividem um contador)")
	}
	ipPorMin := padrao(cfg.LimiteIPPorMin, config.LimiteIPPorMinPadrao)
	r.Use(limite.IPComTetos(ipPorMin, tetosLimiteIPDe(ipPorMin), time.Minute, grupoLimitadoPorIP))
	// Feed iCal da agenda (AGE-01): os servidores de calendário (Google, Apple, Outlook) buscam de IPs compartilhados, então o teto por IP
	// é alto; o freio de verdade é o limite por link no service.
	r.Use(limite.IP(limiteIPIcalPorMin, time.Minute, grupoIcalPorIP))
	// EMP-01: teto por hora, por IP, no cadastro público e nos envios de código de confirmação (o cadastro segue aberto).
	r.Use(limite.IP(padrao(cfg.LimiteCadastroIPHora, config.LimiteCadastroIPHoraPadrao), time.Hour, grupoCadastroPorHora))
	r.Use(limite.IP(limiteFotosCatalogoPorMin, time.Minute, grupoFotoCatalogo))

	acesso.ForcarCompat(cfg.AcessoForcarCompat) // NITROUS_ACESSO_FORCAR_COMPAT: o motor ignora acesso_config (PERM-02)
	iamSvc := iam.NewService(d, cfg.JWTSecret)
	janelaJWT := time.Duration(cfg.JWTCompatMin) * time.Minute
	iamSvc.JanelaCompat(time.Now(), janelaJWT)
	iamSvc.AssinaturaLegada(cfg.AssinaturaLegada)
	iamSvc.LimitarLogin(cfg.LimiteLoginEmail)
	iamSvc.CadastroAberto = !cfg.CadastroFechado
	iamSvc.LimitarCadastro(padrao(cfg.LimiteCadastroEmail, config.LimiteCadastroEmailPadrao), padrao(cfg.LimiteCadastroCNPJ, config.LimiteCadastroCNPJPadrao))
	if (cfg.TurnstileSiteKey == "") != (cfg.TurnstileSecret == "") {
		slog.Warn("Turnstile desligado: NITROUS_TURNSTILE_SITE_KEY e NITROUS_TURNSTILE_SECRET precisam vir juntos")
	}
	iamSvc.Turnstile = turnstile.Novo(cfg.TurnstileSiteKey, cfg.TurnstileSecret)
	if iamSvc.Turnstile != nil {
		if u, err := url.Parse(cfg.AppURL); err == nil {
			iamSvc.Turnstile.Hostname = u.Hostname() // vazio (sem NITROUS_APP_URL): só a ação é conferida
		}
	}
	registroIA := ai.FromConfig(cfg.AI)
	iamSvc.IA = registroIA
	iamSvc.ComRazao = func(p ai.Provider) ai.Provider { // CD-41: a sugestão de permissões passa pelo razão
		return assistente.ProvedorComTeto(p, iagasto.New(d), iagasto.OrigemPermissoes)
	}
	iam.LimitarArgon2(cfg.Argon2Simultaneas)
	iam.AquecerHashFalso(context.Background()) // o 1º login com e-mail inexistente não calcula o hash falso (SEG-27)
	oauth := iam.NewOAuth(iamSvc, cfg.PublicURL, cfg.AppURL)
	oauth.RegisterPublic(r)
	cadSvc := cadastros.NewService(d)
	cadSvc.Convites = iamSvc
	cadSvc.Confirmacao = iamSvc
	consSvc := consultas.New(cfg.ConsultasFake)
	st, err := storage.FromConfig(cfg)
	if err != nil {
		panic("armazenamento: " + err.Error())
	}
	itensSvc := itens.NewService(d, st)
	plataforma, supressoes := mail.NovaPlataforma(cfg, d)
	marketingSvc := marketing.New(d, supressoes, cfg.JWTSecret, cfg.AppURL)
	marketingSvc.AssinaturaLegada(cfg.AssinaturaLegada)
	marketingSvc.ComArquivos(st)
	cadSvc.Marketing = marketingSvc
	if cfg.SMTPBrevoWebhookSecret != "" && redeplat.EhHTTPS(cfg.PublicURL) && redeplat.EhHTTPS(cfg.AppURL) {
		marketingSvc.ConfigurarEnvio(mail.BrevoAPI{Chave: cfg.SMTPBrevoAPIKey, De: cfg.SMTPFrom}, cfg.PublicURL)
	}
	if cfg.MarketingMailpit && (cfg.Env == "dev" || cfg.Env == "test" || cfg.Env == "ci") {
		marketingSvc.ConfigurarEnvio(mail.PromocaoSMTP{SMTP: plataforma}, cfg.PublicURL)
	}
	if cfg.SMTPBrevoAPIKey != "" {
		plataforma.RegistrarEntrega = marketingSvc.RegistrarEmailSistema
	}
	var mailer mail.Sender = plataforma
	if cfg.Env == "test" {
		mailer = &mail.Memoria{}
	}
	// Os e-mails de segurança (esqueci a senha, convites) saem sempre pelo servidor da plataforma. Os demais (pedido, nota,
	// link público, cobrança) saem pelo SMTP da empresa, quando ela configurou um (CF-08), ou pela plataforma.
	if cfg.Env != "test" {
		iamSvc.ConfigurarConfirmacao(mailer, cfg.AppURL)
		iamSvc.ExigirConfirmacaoEmail(cfg.Env != "dev")
	}
	iamSvc.ConfigurarRecuperacao(mailer, cfg.AppURL, cfg.Env != "prod", cfg.LimiteEsqueciEmail)
	// Códigos por WhatsApp (Evolution API própria da plataforma) ou e-mail. Sem provedor, só e-mail.
	var whatsappSim *whatsapp.Simulado
	var provWhatsApp whatsapp.Provedor
	switch cfg.WhatsAppProvedor {
	case "simulado":
		if !config.EmissorSimuladoPermitido(cfg.Env) {
			// Fatal: o simulado em produção "enviaria" códigos que ninguém recebe e travaria quem depende do WhatsApp.
			panic("whatsapp: o provedor simulado só é permitido nos ambientes dev, test e ci (NITROUS_ENV=" + cfg.Env + ")")
		}
		whatsappSim = &whatsapp.Simulado{}
		provWhatsApp = whatsappSim
	case "evolution":
		provWhatsApp = &whatsapp.Evolution{URL: cfg.WhatsAppEvolutionURL, Chave: cfg.WhatsAppEvolutionKey, Instancia: cfg.WhatsAppInstancia, WebhookURL: cfg.WhatsAppWebhookURL, WebhookSegredo: cfg.WhatsAppWebhookSegredo}
	}
	iamSvc.ConfigurarCodigos(provWhatsApp, cfg.WhatsAppLimiteEmpresa, cfg.WhatsAppLimiteGlobal, time.Duration(cfg.WhatsAppCarenciaTrocaH)*time.Hour, cfg.WhatsAppLimiteIPHora)
	iamSvc.ConfigurarAdminProduto(cfg.AdminProdutoEmails)
	plataformaSvc := dono.NewService(d, cfg, mailer, iamSvc, observ.Release()).ComMedidor(medidor).ComIdentidade(iamSvc).ComBloqueios(bloqueioIP)
	// Um só cliente do GitHub para as duas pontas de melhoria: MEL-03 (ideia/bug pelo WhatsApp) e MEL-02 (tela «Melhorias» do console).
	var ghIssues *melhoria.ClienteGitHub
	if cfg.GitHubIssuesToken != "" {
		ghIssues = &melhoria.ClienteGitHub{Token: cfg.GitHubIssuesToken, Repo: cfg.GitHubIssuesRepo, Base: cfg.GitHubAPIURL, PermitirLocal: cfg.Env != "prod"}
	}
	var ghConsole melhoria.ClienteConsole
	if ghIssues != nil {
		ghConsole = ghIssues
	}
	linkConsole := cfg.AppURL
	if cfg.Console.Host != "" {
		linkConsole = "https://" + cfg.Console.Host
	}
	melhoriasConsole := melhoria.NewConsole(ghConsole, st, cfg.GitHubIssuesRepo, linkConsole, func(ctx context.Context) error { _, err := plataformaSvc.Dono(ctx); return err })
	plataformaSvc.ComIssues(melhoriasConsole) // CD-47: o mesmo cache e o mesmo cliente do GitHub
	plataformaSvc.ComProvedorWhatsApp(provWhatsApp)
	iamSvc.EmpresaBloqueada = plataformaSvc.EmpresaBloqueada // empresa suspensa ou cancelada pelo dono não entra (CD-02)
	// SAAS-02: liberação de serviços, só observando (nada é bloqueado): conta o que seria, a partir do perms.Require.
	liberacaoSvc := liberacao.NewService(d, plataformaSvc)
	liberacaoSvc.Agora = func() time.Time { return plataformaSvc.Now() }
	plataformaSvc.AoMudarPlano = liberacaoSvc.Invalidar
	perms.AoExigir(liberacaoSvc.Observar)
	liberacaoSvc.Codigo = iamSvc
	// SAAS-03: com o bloqueio ativado (nasce desativado), o principal de cada autenticação leva o que o plano não cobre. Leitura (GET e
	// HEAD) nunca é marcada; no MCP, o transporte é sempre POST e quem decide é a permissão.
	comPlano := func(base func(context.Context, string) (authctx.Principal, error)) func(context.Context, string) (authctx.Principal, error) {
		return func(ctx context.Context, token string) (authctx.Principal, error) {
			p, err := base(ctx, token)
			if err != nil || httpapi.EhLeitura(ctx) {
				return p, err
			}
			return liberacaoSvc.Aplicar(ctx, p), nil
		}
	}
	planosSvc := planos.NewService(d)
	planosSvc.Now = func() time.Time { return plataformaSvc.Now() } // um só relógio (os testes o adiantam)
	registrosSvc := registros.NewService(d)
	registrosSvc.Now = planosSvc.Now
	cuponsSvc := cupons.NewService(d)
	cuponsSvc.Now = planosSvc.Now
	iamSvc.ComCupom(cuponsSvc)
	plataformaSvc.ComRegistros(registrosSvc).ComCupons(cuponsSvc).ComArquivos(st)
	// Guarda das gravações por MCP e Assistente: loja atual ativa e empresa que não está com o teste vencido (EMP-04). O HTTP usa as
	// mesmas duas funções, separadas, porque cada rota pode se isentar de uma sem se isentar da outra (ver httpapi.GuardaPlano).
	guardaSessao := func(ctx context.Context) error {
		if err := iamSvc.ChecarLojaAtual(ctx); err != nil {
			return err
		}
		return plataformaSvc.ChecarSomenteLeitura(ctx)
	}
	if cfg.FiscalEmissor == "simulado" && !config.EmissorSimuladoPermitido(cfg.Env) {
		// Fatal: ligar o simulado fora dos ambientes de teste emitiria notas sem valor fiscal sem ninguém perceber.
		panic("fiscal: o emissor simulado só é permitido nos ambientes dev, test e ci (NITROUS_ENV=" + cfg.Env + ")")
	}
	cofre, err := segredo.DaConfiguracaoAnel(cfg.ChavesCofre(), cfg.Env == "prod", cfg.JWTSecret)
	if err != nil {
		slog.Error("fiscal: certificados indisponíveis", "err", err)
	}
	cofreMedidor := segredo.NovoMedidor(cofre, cfg.DatabaseAdminURL) // SEG-16: quantos segredos ainda estão em chave anterior
	plataformaSvc.ComCofre(cofreMedidor)
	iamSvc.ComCofre(cofre)
	iamSvc.AvisarCofreAusente(context.Background())
	emailSvc := emailconfig.NewService(d, cofre, cfg.Env == "prod")
	envio := &mail.Roteador{Plataforma: mailer, Resolver: emailSvc.Resolver}
	avisosSvc := avisos.New(d, envio).ComArquivos(st)
	fechamentoSvc := fechamento.NewService(d)
	aprovacaoSvc := aprovacao.NewService(d)
	aprovacaoSvc.Prova = iamSvc.ProvarAprovacao
	aprovacaoSvc.Mail, aprovacaoSvc.AppURL = envio, cfg.AppURL // links de aprovação por e-mail (desligados por empresa; PERM-15)
	aprovacaoSvc.ColetarMetricas()
	aprovacaoMCPSvc := aprovacaomcp.NewService(d, cfg.MCPModoPadrao)
	aprovacaoMCPSvc.Alcada = aprovacaoSvc // Q14: liberar o limite no clique de aprovar
	assistenteSvc := assistente.New(d, registroIA, aprovacaoMCPSvc)
	assistenteSvc.ValorProposta = map[string]func(context.Context, pgx.Tx, json.RawMessage) (decimal.Decimal, error){
		"fazer_ajuste_estoque": estoque.ValorAjuste, "lancar_compra": estoque.ValorCompra, "baixar_lancamento": financeiro.ValorBaixa}
	atendenteSvc := atendente.New(d, iamSvc, assistenteSvc, provWhatsApp, atendente.Config{Segredo: cfg.WhatsAppWebhookSegredo, Instancia: cfg.WhatsAppInstancia, URLApp: cfg.AppURL})
	iamSvc.ConfigurarAtendente(atendenteSvc.Ativo())
	{ // MEL-03: ideia/bug do dono pelo WhatsApp vira issue no GitHub
		var gh melhoria.GitHub
		if ghIssues != nil {
			gh = ghIssues
		}
		atendenteSvc.ComMelhorias(melhoria.New(gh, iamSvc, cfg.GitHubIssuesRepo))
	}
	iaResumoSvc := iaresumo.New(d, registroIA, assistenteSvc.Ledger(), envio, cfg.AppURL)
	notificacoesSvc := notificacoes.NewService(d).ComEmail(envio, cfg.AppURL, st)
	aprovacaoSvc.Push = func(ctx context.Context, pessoa uuid.UUID, link string) bool {
		return notificacoesSvc.EmpurrarPara(ctx, pessoa, notificacoes.Empurrao{Categoria: notificacoes.CatCompras, Titulo: "Pedido de aprovação", Texto: "Abra na sua conta em até 15 minutos.", Link: link})
	}
	// LX-12: Web Push. Nos testes e no E2E (NITROUS_PUSH_FALSO) o enviador é o falso, que só guarda o que receberia; em produção,
	// só com o par VAPID configurado (sem ele, o push fica desligado e o sino segue normal).
	var pushFalso *webpush.PushFalsoEnviador
	var enviadorPush webpush.Enviador
	switch {
	case cfg.Env != "prod" && (cfg.PushFalso || cfg.Env == "test"):
		pushFalso = webpush.NovoFalso()
		enviadorPush = pushFalso
		notificacoesSvc.ComPush(pushFalso)
	case cfg.VapidPublic != "":
		if c, err := webpush.Novo(cfg.VapidPublic, cfg.VapidPrivate, cfg.VapidSubject); err != nil {
			slog.Error("push desligado: chaves VAPID inválidas", "err", err)
		} else {
			hosts := webpush.HostsConhecidos // produção só fala com os serviços de push dos navegadores
			if cfg.PushHosts != "" {
				hosts = strings.Split(cfg.PushHosts, ",")
			} else if cfg.Env != "prod" {
				hosts = nil
			}
			enviadorPush = c.ComHosts(hosts)
			notificacoesSvc.ComPush(enviadorPush)
		}
	}
	plataformaSvc.ComAlertas(enviadorPush, iamSvc) // CD-43: mesmo enviador do ERP; sem VAPID o canal fica indisponível
	comunicadosSvc := comunicados.NewService(d, notificacoesSvc)
	cadSvc.GestaoDeAnexo = map[string]func(context.Context, pgx.Tx, uuid.UUID) (bool, error){"comunicado": comunicados.PodeGerir}
	agendaSvc := agenda.New(d, envio).ComIcal(cfg.PublicURL, iamSvc.AcessoDoCalendario).ComAppURL(cfg.AppURL)
	segurancaSvc := seguranca.New(d, envio, cfg.AppURL)
	sensor := seguranca.NovoSensor(segurancaSvc)
	segurancaSvc.ComProvaApp(iamSvc) // PERM-26: a emergência exige o código do aplicativo autenticador
	segurancaSvc.ColetarMetricas()   // PERM-31: nitrous_emergencia_ativa
	iamSvc.Sensor = sensor
	// LINK-01: um motor só de validade e cancelamento para os links públicos dos módulos.
	linksMotor := linkpublico.Novo(cofre)
	estoqueSvc := estoque.NewService(d, st, envio, cfg.AppURL, cofre)
	estoqueSvc.ComLinks(linksMotor)
	vendasSvc := vendas.NewService(d, envio, cfg.AppURL)
	vendasSvc.ComLinks(linksMotor)
	vendasSvc.Aprovacoes = aprovacaoSvc
	cadSvc.Gerente = vendasSvc                          // CAD-04: tirar o bloqueio de um cliente pede o código de gerente
	estoqueSvc.Gerente = vendasSvc                      // PERM-12: o mesmo código libera o teto mensal de compras
	estoqueSvc.ComReservas(vendasSvc.ReavaliarReservas) // OE-32
	fidelidadeSvc := fidelidade.New(d, vendas.EmitirValeTx, envio, marketingSvc.URLDescadastro)
	if cfg.FidelidadeAvisoFila { // FID-02: o aviso de pontos sai pelo caminho das promoções (janela, cota, bloqueios e link)
		fidelidadeSvc.ComFila(func(ctx context.Context, chave string, cliente uuid.UUID, msg mail.Msg) error {
			return marketingSvc.EnviarAviso(ctx, time.Now(), chave, cliente, msg)
		})
	}
	mensageriaSvc := mensageria.New(d, cofre)
	iamSvc.ConfigurarConviteWhatsApp(mensageriaSvc) // ONB-02
	agendaSvc.ComMensageria(mensageriaSvc)          // AG-13
	aprovacaoSvc.Mensagens = mensageriaSvc          // links de aprovação pelo WhatsApp
	notificacoesSvc.ComMensageria(mensageriaSvc)    // PERM-13b
	mensageriaSvc.RegistrarProvedor(mensageria.WhatsmeowEsqueleto{})
	var mensageriaFake *mensageria.Fake
	if cfg.Env != "prod" {
		mensageriaFake = &mensageria.Fake{}
		mensageriaSvc.RegistrarProvedor(mensageriaFake)
	}
	mensageriaSvc.MaxInstancias = cfg.MensageriaMaxInstancias
	mensageriaSvc.ApagarArquivo = st.Delete //storage:ok a retenção dos PDFs trata o erro e tenta de novo na próxima passada
	mensageriaSvc.Arquivos = st             // L5: o que o cliente manda pelo WhatsApp
	mensageriaSvc.AoFaltarEspaco = func(ctx context.Context, tx pgx.Tx, evento uuid.UUID, mensagem string) error {
		_, err := notificacoes.AvisarEmpresaTx(ctx, tx, notificacoes.NovoAviso{Tipo: notificacoes.ArquivosConversas, EventoID: evento,
			Titulo: "Arquivos das conversas", Texto: mensagem, Link: "/vendas/conversas"})
		return err
	}
	if cfg.EnvioRealWhatsApp() {
		// CH: envio real, desligado por padrão. Um número (uma instância) por empresa; os documentos saem do armazenamento.
		mensageriaSvc.RegistrarProvedor(&mensageria.Evolution{URL: cfg.WhatsAppEvolutionURL, Chave: cfg.WhatsAppEvolutionKey,
			WebhookURL: cfg.WhatsAppWebhookURL, Segredo: cfg.WhatsAppWebhookSegredo, Arquivos: st.Get})
	}
	atendimentoIASvc := atendimentoia.New(d, registroIA, assistenteSvc.Ledger(), mensageriaSvc)
	// CH-IA: empresa suspensa, cancelada ou com o teste vencido não gasta IA respondendo clientes (a mesma regra da guarda de sessão).
	atendimentoIASvc.EmpresaLiberada = func(ctx context.Context, tenant uuid.UUID) bool {
		return !plataformaSvc.EmpresaBloqueada(ctx, tenant) && plataformaSvc.ChecarSomenteLeitura(ctx) == nil
	}
	vendasSvc.ComMensageria(mensageriaSvc, cfg.MensageriaSituacao)
	if cfg.MensageriaSituacao {
		estoqueSvc.ComMensageria(mensageriaSvc) // COM-01: pedido de compra por WhatsApp, atrás da mesma chave geral
	}
	financeiroSvc := financeiro.NewService(d).ComEmail(envio).ComArquivos(st).ComIA(registroIA, assistenteSvc.Ledger())
	financeiroSvc.Gerente = vendasSvc // PERM-12: o mesmo código libera o teto de pagamentos do dia
	financeiroSvc.ComLimiteEnvioBoleto(cfg.BoletoEnvioPorHora)
	if cfg.MensageriaSituacao {
		financeiroSvc.ComMensageria(mensageriaSvc) // BOL-01: WhatsApp do «Enviar boleto» atrás da mesma chave geral
	}
	entregasSvc := entregas.NewService(d, vendasSvc, financeiroSvc)
	if cfg.MensageriaSituacao { // mesma chave geral da automação das situações (V-04): desligada, nenhum aviso de entrega é enfileirado
		entregasSvc.ComMensageria(mensageriaSvc)
	}
	if cfg.Env == "prod" && cfg.BancosAPISimulado {
		slog.Error("bancos api: NITROUS_BANCOS_API_SIMULADO ignorado em produção")
	}
	configBancos := financeiro.ConfigBancosAPI{Cofre: cofre, URLPublica: cfg.PublicURL, Producao: cfg.Env == "prod",
		Simulado: cfg.Env != "prod" && cfg.BancosAPISimulado, PermitirLocal: cfg.Env != "prod"}
	for codigo, u := range map[string]string{"077": cfg.BancoInterURL, "341": cfg.BancoItauURL, "336": cfg.BancoC6URL, "001": cfg.BancoBBURL, "756": cfg.BancoSicoobURL, "237": cfg.BancoBradescoURL, "748": cfg.BancoSicrediURL} {
		if u != "" {
			if configBancos.URLs == nil {
				configBancos.URLs = map[string]string{}
			}
			configBancos.URLs[codigo] = u
		}
	}
	if cfg.BancoBBPixURL != "" {
		configBancos.PixURLs = map[string]string{"001": cfg.BancoBBPixURL}
	}
	financeiroSvc.ComBancosAPI(configBancos)
	vendasSvc.ComFinanceiro(financeiroSvc)
	numeracaoSvc := numeracao.NewService(d)
	cobrancaSvc := cobranca.New(d, envio).ComMensageria(mensageriaSvc)
	satisfacaoSvc := satisfacao.New(d, envio, supressoes, marketingSvc, cfg.AppURL, cfg.JWTSecret)
	webhooksSvc := webhooks.New(d, cofre, mailer, cfg.AppURL, cfg.Env == "prod")
	canaisCofre, err := canais.NovoCofre(cofre)
	if err != nil {
		// Sem a chave mestra o cofre dos canais fica indisponível (conectar conta e renovar token falham com erro claro), como os certificados fiscais; a subida não cai.
		slog.Error("canais: credenciais indisponíveis", "err", err)
		canaisCofre = nil
	}
	integCofre, err := integracoes.NovoCofre(cofre)
	if err != nil {
		slog.Error("integracoes: credenciais indisponíveis", "err", err)
		integCofre = nil
	}
	integracoesSvc := integracoes.New(d, integCofre)
	integracoesSvc.DefinirAdminsProduto(cfg.AdminProdutoEmails)
	integracoesSvc.ConfigurarOAuth(cfg.PublicURL, cfg.AppURL)
	// Mercado Pago (MP-01). Fora de produção, NITROUS_MP_FALSO=1 liga um Mercado Pago de mentira montado em /v1/teste/mp.
	if cfg.Env == "prod" && (cfg.MPFalso || cfg.MPAPIURL != "" || cfg.MPAuthURL != "") {
		slog.Error("mercado pago: NITROUS_MP_FALSO e os endereços trocados foram ignorados em produção")
	}
	mpCfg := mercadopago.Config{ClientID: cfg.MPClientID, ClientSecret: cfg.MPClientSecret, WebhookSecret: cfg.MPWebhookSecret, APIURL: cfg.MPAPIURL, AuthURL: cfg.MPAuthURL, Producao: cfg.Env == "prod"}
	var mpFalso *mercadopago.Falso
	if cfg.MPFalso && cfg.Env != "prod" {
		if mpCfg.ClientID == "" {
			mpCfg.ClientID, mpCfg.ClientSecret = "e2e-client", "e2e-secret"
		}
		if mpCfg.WebhookSecret == "" {
			mpCfg.WebhookSecret = "e2e-webhook"
		}
		mpFalso = mercadopago.NovoFalso(mpCfg.ClientID, mpCfg.ClientSecret, mpCfg.WebhookSecret)
		mpFalso.Base, mpFalso.BaseURL, mpFalso.EntregarEm = "/v1/teste/mp", cfg.PublicURL, cfg.MPFalsoEntrega
		mpFalso.PointAviso = strings.TrimRight(cfg.PublicURL, "/") + "/v1/publico/integracoes/mp-point"
	}
	// Sem o aplicativo do Nitrous configurado (client id e secret) o cartão fica «em preparo», como no INT-00.
	if mpCfg.ClientID != "" {
		mpConector := mercadopago.Novo(mpCfg)
		integracoesSvc.Registrar(mpConector)
		financeiroSvc.ComMercadoPago(financeiro.ConfigMP{Integracoes: integracoesSvc, Conector: mpConector, Producao: cfg.Env == "prod", Simulado: mpFalso != nil || cfg.Env == "test"})
	}
	// Melhor Envio (ME-01): o conector sempre existe; sem client id/secret o cartão da Central mostra «aguardando credenciais».
	// Fora de produção, NITROUS_ME_FALSO=1 liga um Melhor Envio de mentira montado em /v1/teste/me.
	if cfg.Env == "prod" && (cfg.MEFalso || cfg.MEAPIURL != "" || cfg.MEAuthURL != "") {
		slog.Error("melhor envio: NITROUS_ME_FALSO e os endereços trocados foram ignorados em produção")
	}
	meCfg := melhorenvio.Config{ClientID: cfg.MEClientID, ClientSecret: cfg.MEClientSecret, SandboxClientID: cfg.MESandboxClientID, SandboxClientSecret: cfg.MESandboxClientSecret,
		SandboxURL: cfg.MESandboxURL, APIURL: cfg.MEAPIURL, AuthURL: cfg.MEAuthURL, UserAgent: userAgentME(cfg.MEContato), Producao: cfg.Env == "prod"}
	var meFalso *melhorenvio.Falso
	if cfg.MEFalso && cfg.Env != "prod" {
		if meCfg.ClientID == "" {
			meCfg.ClientID, meCfg.ClientSecret = "e2e-me-client", "e2e-me-secret"
		}
		meFalso = melhorenvio.NovoFalso(meCfg.ClientID, meCfg.ClientSecret)
	}
	meConector := melhorenvio.Novo(meCfg)
	integracoesSvc.Registrar(meConector)
	// Correios (CON-03a): conexão por chaves do contrato de cada empresa (nada do ambiente). O falso só liga fora de produção.
	if cfg.Env == "prod" && (cfg.CorreiosFalso || cfg.CorreiosAPIURL != "") {
		slog.Error("correios: NITROUS_CORREIOS_FALSO e NITROUS_CORREIOS_API_URL foram ignorados em produção")
	}
	var correiosFalso *correios.Falso
	if cfg.CorreiosFalso && cfg.Env != "prod" {
		correiosFalso = correios.NovoFalso()
	}
	correiosConector := correios.Novo(correios.Config{APIURL: cfg.CorreiosAPIURL, UserAgent: userAgentME(cfg.MEContato), Producao: cfg.Env == "prod"})
	integracoesSvc.Registrar(correiosConector)
	// Jadlog (CON-03b): idem, token e contrato de cada empresa na Central.
	if cfg.Env == "prod" && (cfg.JadlogFalso || cfg.JadlogAPIURL != "") {
		slog.Error("jadlog: NITROUS_JADLOG_FALSO e NITROUS_JADLOG_API_URL foram ignorados em produção")
	}
	var jadlogFalso *jadlog.Falso
	if cfg.JadlogFalso && cfg.Env != "prod" {
		jadlogFalso = jadlog.NovoFalso()
	}
	jadlogConector := jadlog.Novo(jadlog.Config{APIURL: cfg.JadlogAPIURL, UserAgent: userAgentME(cfg.MEContato), Producao: cfg.Env == "prod"})
	integracoesSvc.Registrar(jadlogConector)
	// WhatsApp oficial (Meta, Cloud API): segundo transporte do WhatsApp. Desligado por padrão (em produção só com NITROUS_WHATSAPP_OFICIAL=1; fora
	// dela só com o endereço do falso). A conta de cada empresa fica na Central de integrações; o motor de mensagens é o de sempre.
	if cfg.Env == "prod" && cfg.WhatsAppGraphFalso {
		slog.Error("whatsapp oficial: NITROUS_WHATSAPP_GRAPH_FALSO foi ignorado em produção")
	}
	var graphFalso *graph.FalsoGraph
	if cfg.WhatsAppGraphFalso && cfg.Env != "prod" {
		graphFalso = graph.NovoFalso()
	}
	graphURL, graphLigado := cfg.GraphWhatsApp()
	if graphLigado {
		graphCli := &graph.Cliente{URL: graphURL, PermitirLocal: graphFalso != nil}
		integracoesSvc.Registrar(whatsappoficial.Novo(graphCli))
		mensageriaSvc.RegistrarProvedor(&mensageria.MetaCloud{Cliente: graphCli, Arquivos: st.Get})
		mensageriaSvc.URLWebhookOficial = strings.TrimRight(cfg.PublicURL, "/") + "/v1" + mensageria.CaminhoWebhookOficial
		mensageriaSvc.Credenciais = func(ctx context.Context, provedor, numero string) (map[string]string, error) {
			cs, err := integracoesSvc.ConexoesAtivas(ctx, provedor)
			if err != nil {
				return nil, err
			}
			// numero vazio: a conexão mais antiga; com número (o do aviso da Meta ou o do canal), só a conexão dele
			var escolhida *integracoes.ConexaoInfo
			for i := range cs {
				if numero == "" || cs[i].ExtContaID == numero {
					escolhida = &cs[i]
					break
				}
			}
			if escolhida == nil {
				return nil, mensageria.ErroSemConexao
			}
			t, err := integracoesSvc.Token(ctx, escolhida.ID)
			if err != nil {
				if errors.Is(err, integracoes.ErrReconectar) {
					return nil, mensageria.ErroSemConexao
				}
				return nil, err
			}
			return map[string]string(t.Credenciais), nil
		}
	}
	freteSvc := frete.New(d, integracoesSvc, melhorenvio.Cotador{C: meConector}, correios.Cotador{C: correiosConector, Cache: frete.NovoCache(2*time.Minute, 1000)}, jadlog.Cotador{C: jadlogConector, Cache: frete.NovoCache(2*time.Minute, 1000)})
	// Stone (CON-01): conecta por chave do lojista (cofre da Central), sem aplicativo do Nitrous: o cartão fica sempre disponível.
	// Fora de produção, NITROUS_STONE_FALSO=1 liga uma Stone de mentira em /v1/teste/stone (ela mesma é a API usada pelo conector).
	if cfg.Env == "prod" && (cfg.StoneFalso || cfg.StoneAPIURL != "") {
		slog.Error("stone: NITROUS_STONE_FALSO e NITROUS_STONE_API_URL foram ignorados em produção")
	}
	adquirentes.Registrar(stone.Adaptador{})
	adquirentes.Registrar(cielo.Adaptador{})        // Cielo (CON-01b): só por arquivo, sem conector (a API do EDI é para empresas de conciliação credenciadas)
	adquirentes.Registrar(mercadopoint.Adaptador{}) // Point (MP-04): sem arquivo, as vendas entram pela API
	adquirentes.Registrar(rede.Adaptador{})         // Rede (CON-01c): só por arquivo, sem conector (os extratos chegam por VAN homologada; não há API aberta ao lojista)
	adquirentes.Registrar(getnet.Adaptador{})       // Getnet (CON-01e): só por arquivo, sem conector (o Extrato Eletrônico chega na caixa postal da Getnet; não há API aberta ao lojista)
	adquirentes.Registrar(pagseguro.Adaptador{})    // PagSeguro/PagBank (CON-01d): só por arquivo (resposta JSON da API do Extrato EDI baixada pelo lojista; sem conector)
	stoneCfg := stone.Config{APIURL: cfg.StoneAPIURL, Producao: cfg.Env == "prod"}
	var stoneFalso *stone.Falso
	if cfg.StoneFalso && cfg.Env != "prod" {
		stoneFalso = stone.NovoFalso("e2e-stone-key")
		if stoneCfg.APIURL == "" && cfg.PublicURL != "" {
			stoneCfg.APIURL = strings.TrimRight(cfg.PublicURL, "/") + "/v1/teste/stone"
		}
	}
	stoneConector := stone.Novo(stoneCfg)
	integracoesSvc.Registrar(stoneConector)
	financeiroSvc.ComCartoes(financeiro.ConfigCartoes{Integracoes: integracoesSvc, Conectores: []financeiro.ConectorCartao{stoneConector}})
	// E-mails pela conta Gmail/Outlook da empresa (CON-09). Sem client id/secret o cartão do provedor fica «em preparo».
	if cfg.Env == "prod" && (cfg.EmailOAuthURL != "" || cfg.EmailOAuthAuthURL != "" || cfg.EmailOAuthFalso) {
		slog.Error("e-mail oauth: NITROUS_EMAIL_OAUTH_FALSO e os endereços trocados foram ignorados em produção")
	}
	emailOAuthSvc := emailconfig.NewTransporte(d, integracoesSvc, func(ctx context.Context, titulo, texto, link string, chave uuid.UUID) error {
		return notificacoesSvc.AvisarEmpresa(ctx, notificacoes.NovoAviso{Tipo: notificacoes.EmailEnvioFalhou, SoSino: true, EventoID: chave, Titulo: titulo, Texto: texto, Link: link})
	})
	envio.Externo = emailOAuthSvc
	var emailOAuthFalso *emailoauth.ProvedorFalso
	googleURLTeste := "" // CON-08: raiz do Google falso (a mesma do e-mail, em /google); vazio em produção
	msURLTeste := ""     // CRM-G14: raiz do Outlook falso (a mesma do e-mail, em /ms); vazio em produção
	{
		gCfg := emailoauth.Config{ClientID: cfg.GoogleOAuthClientID, ClientSecret: cfg.GoogleOAuthClientSecret, Producao: cfg.Env == "prod"}
		mCfg := emailoauth.Config{ClientID: cfg.MSOAuthClientID, ClientSecret: cfg.MSOAuthClientSecret, Tenant: cfg.MSOAuthTenant, Producao: cfg.Env == "prod"}
		base := strings.TrimRight(cfg.EmailOAuthURL, "/")
		if cfg.EmailOAuthFalso && cfg.Env != "prod" {
			if base == "" {
				base = strings.TrimRight(cfg.PublicURL, "/") + "/v1/teste/email-oauth"
			}
			if gCfg.ClientID == "" {
				gCfg.ClientID, gCfg.ClientSecret = "e2e-google", "e2e-google-secret"
			}
			if mCfg.ClientID == "" {
				mCfg.ClientID, mCfg.ClientSecret = "e2e-ms", "e2e-ms-secret"
			}
			emailOAuthFalso = emailoauth.NovoFalso(gCfg.ClientID, gCfg.ClientSecret)
			emailOAuthFalso.ClientIDMS, emailOAuthFalso.ClientSecretMS = mCfg.ClientID, mCfg.ClientSecret
		}
		if base != "" && cfg.Env != "prod" {
			// a página de autorização abre no navegador, que pode alcançar o falso por outro endereço (pilha em contêiner)
			auth := strings.TrimRight(cfg.EmailOAuthAuthURL, "/")
			if auth == "" {
				auth = base
			}
			gCfg.AuthURL, gCfg.TokenURL, gCfg.UserinfoURL = auth+"/google", base+"/google", base+"/google"
			googleURLTeste = base + "/google"
			msURLTeste = base + "/ms"
			mCfg.AuthURL, mCfg.TokenURL, mCfg.UserinfoURL = auth+"/ms", base+"/ms", base+"/ms"
			emailOAuthSvc.GmailURL, emailOAuthSvc.GraphURL = base+"/google", base+"/ms"
		}
		if gCfg.ClientID != "" {
			integracoesSvc.Registrar(emailoauth.NovoGmail(gCfg))
		}
		if mCfg.ClientID != "" {
			integracoesSvc.Registrar(emailoauth.NovoOutlook(mCfg))
		}
		// CON-08: o mesmo aplicativo do Google, outros escopos. O conector sempre existe: sem client id/secret o cartão da Central mostra
		// «aguardando credenciais» e o recurso fica desligado.
		integracoesSvc.Registrar(google.NovoConector(gCfg))
		// CRM-G14: o mesmo aplicativo do Azure do e-mail Outlook, escopo de calendário. Sem client id/secret: «aguardando credenciais».
		integracoesSvc.Registrar(google.NovoConectorMicrosoft(mCfg))
	}
	canaisSvc := canais.New(d, canaisCofre, canais.Config{RetornoBase: cfg.PublicURL, AppURL: cfg.AppURL, JanelaEstoque: 5 * time.Second})
	if cfg.MLClientID != "" {
		mlc, err := ml.Novo(ml.Config{ClientID: cfg.MLClientID, ClientSecret: cfg.MLClientSecret, APIURL: cfg.MLAPIURL, AuthURL: cfg.MLAuthURL, Producao: cfg.Env == "prod"}, nil)
		if err != nil {
			panic("canais: Mercado Livre: " + err.Error())
		}
		canaisSvc.Registrar(mlc)
	}
	if cfg.ShopeePartnerID != "" {
		pushURL := cfg.ShopeePushURL
		if pushURL == "" {
			pushURL = strings.TrimRight(cfg.PublicURL, "/") + "/v1/canais/avisos/shopee"
		}
		sh, err := shopee.Novo(shopee.Config{PartnerID: cfg.ShopeePartnerID, PartnerKey: cfg.ShopeePartnerKey, PushKey: cfg.ShopeePushKey, PushURL: pushURL,
			APIURL: cfg.ShopeeAPIURL, AuthURL: cfg.ShopeeAuthURL, Producao: cfg.Env == "prod"}, nil)
		if err != nil {
			panic("canais: Shopee: " + err.Error())
		}
		canaisSvc.Registrar(sh)
	}
	if cfg.NuvemshopAppID != "" {
		avisos := cfg.NuvemshopAvisosURL
		if avisos == "" {
			avisos = strings.TrimRight(cfg.PublicURL, "/") + "/v1/canais/avisos/nuvemshop"
		}
		ns, err := nuvemshop.Novo(nuvemshop.Config{AppID: cfg.NuvemshopAppID, ClientSecret: cfg.NuvemshopClientSecret, AvisosURL: avisos,
			APIURL: cfg.NuvemshopAPIURL, SiteURL: cfg.NuvemshopSiteURL, TokenURL: cfg.NuvemshopTokenURL, Producao: cfg.Env == "prod"}, nil)
		if err != nil {
			panic("canais: Nuvemshop: " + err.Error())
		}
		canaisSvc.Registrar(ns)
	}
	if cfg.ShopifyClientID != "" {
		avisos := cfg.ShopifyAvisosURL
		if avisos == "" {
			avisos = strings.TrimRight(cfg.PublicURL, "/") + "/v1/canais/avisos/shopify"
		}
		sf, err := shopify.Novo(shopify.Config{ClientID: cfg.ShopifyClientID, ClientSecret: cfg.ShopifyClientSecret, AvisosURL: avisos,
			BaseURL: cfg.ShopifyBaseURL, SiteURL: cfg.ShopifySiteURL, Producao: cfg.Env == "prod"}, nil)
		if err != nil {
			panic("canais: Shopify: " + err.Error())
		}
		canaisSvc.Registrar(sf)
	}
	if cfg.TrayConsumerKey != "" {
		tr, err := tray.Novo(tray.Config{ConsumerKey: cfg.TrayConsumerKey, ConsumerSecret: cfg.TrayConsumerSecret, AvisosSegredo: cfg.TrayAvisosSegredo, AppCode: cfg.TrayAppCode,
			BaseURL: cfg.TrayBaseURL, SiteURL: cfg.TraySiteURL, Producao: cfg.Env == "prod"}, nil)
		if err != nil {
			panic("canais: Tray: " + err.Error())
		}
		canaisSvc.Registrar(tr)
	}
	// Sem client id e secret o Magalu não liga: o card da Central e o de Canais mostram «aguardando credenciais» (CON-05).
	if cfg.MagaluClientID != "" {
		mg, err := magalu.Novo(magalu.Config{ClientID: cfg.MagaluClientID, ClientSecret: cfg.MagaluClientSecret, WebhookSecret: cfg.MagaluWebhookSecret,
			APIURL: cfg.MagaluAPIURL, AuthURL: cfg.MagaluAuthURL, TokenURL: cfg.MagaluTokenURL, Producao: cfg.Env == "prod"}, nil)
		if err != nil {
			panic("canais: Magalu: " + err.Error())
		}
		canaisSvc.Registrar(mg)
	}
	// Sem application_id, client id e secret a Amazon não liga (CON-05b); sem avisos HTTP: os pedidos entram por consulta periódica.
	if cfg.AmazonClientID != "" {
		az, err := amazon.Novo(amazon.Config{AppID: cfg.AmazonAppID, ClientID: cfg.AmazonClientID, ClientSecret: cfg.AmazonClientSecret, Rascunho: cfg.AmazonRascunho,
			APIURL: cfg.AmazonAPIURL, AuthURL: cfg.AmazonAuthURL, TokenURL: cfg.AmazonTokenURL, Producao: cfg.Env == "prod"}, nil)
		if err != nil {
			panic("canais: Amazon: " + err.Error())
		}
		canaisSvc.Registrar(az)
	}
	integracoesSvc.ComCanais(func(canal string) bool { _, ok := canaisSvc.Conectores().Obter(canal); return ok })
	condicoesSvc := condicoes.New(d)
	equipesSvc := equipes.New(d)                       // PERM-04
	acesso.UsarSubordinados(equipesSvc.SubordinadosDe) // PERM-05: o escopo «equipe» alcança os subordinados
	acesso.RegistrarConfirmador(iamSvc)                // PERM-19: desafios e provas da confirmação reforçada das ações perigosas (só vale com o módulo em «ativo»)
	iamSvc.ComSegundaPessoa(vendasSvc)                 // PERM-19: método «segunda_pessoa» = o código de gerente de outra pessoa
	sttProvedor, errSTT := conversa.NovoTranscritorCom(conversa.STTConfig{Provedor: cfg.STTProvedor, URL: cfg.STTURL, Chave: cfg.STTChave, Modelo: cfg.STTModelo, CustoSegMicro: cfg.STTCustoSegMicro})
	// O transcritor simulado nunca liga em produção: ele inventa o texto e ainda cobraria o gasto de áudio.
	if cfg.Env == "prod" && cfg.STTProvedor == "simulado" {
		slog.Error("transcrição de voz: NITROUS_STT_PROVEDOR=simulado ignorado em produção")
		sttProvedor, errSTT = nil, nil
	}
	if errSTT != nil {
		slog.Error("transcrição de voz desligada", "erro", errSTT)
	}
	conversaSvc := conversa.New(d, vendasSvc, itensSvc, cadSvc, condicoesSvc, registroIA, assistenteSvc.Ledger(), sttProvedor).ComModulos(assistenteSvc, financeiroSvc, estoqueSvc, agendaSvc)
	conversaSvc.ComLeitor(leitorPedido(cfg, registroIA, assistenteSvc.Ledger())) // CRM-G07: «Ler pedido» (foto e PDF)
	conversaSvc.ClienteDoArquivo = mensageriaSvc.ClienteDoArquivo                // L6: o cliente do arquivo é o da conversa
	atendenteSvc.ComConversa(conversaSvc)                                        // CO-04: a conversa que opera o ERP também pelo WhatsApp
	// Telegram (CON-11): bot da plataforma ou bot próprio da empresa; espelho do sino, Assistente, conversa que vende e avisos ao cliente.
	telegramURL := cfg.TelegramAPIURL
	var telegramFalso *telegram.ServidorFalso
	if cfg.Env == "prod" && (cfg.TelegramAPIURL != "" || cfg.TelegramFalso) {
		slog.Error("telegram: NITROUS_TELEGRAM_API_URL e NITROUS_TELEGRAM_FALSO foram ignorados em produção")
		telegramURL = ""
	} else if cfg.TelegramFalso {
		telegramFalso = telegram.NovoFalso(nil)
		telegramFalso.Aberto = true
		if telegramURL == "" {
			telegramURL = strings.TrimRight(cfg.PublicURL, "/") + "/v1/teste/telegram"
		}
	}
	telegramSvc := telegram.New(d, telegram.Config{TokenPlataforma: cfg.TelegramBotToken, SegredoWebhook: cfg.TelegramWebhookSegredo, PublicURL: cfg.PublicURL, AppURL: cfg.AppURL,
		SegredoApp: cfg.JWTSecret, Producao: cfg.Env == "prod", AvisoClientes: cfg.MensageriaSituacao}, telegram.NovoCliente(telegramURL), mensageriaSvc, iamSvc, atendenteSvc, conversaSvc, aprovacaoSvc, aprovacaoMCPSvc)
	mensageriaSvc.RegistrarProvedor(telegramSvc.Adaptador())
	notificacoesSvc.AposAvisar(telegramSvc.Espelhar)
	plataformaSvc.Telegram = telegramConsole{telegramSvc}
	fiscalSvc := notas.NewService(d, cofre, cadSvc, itensSvc)
	fiscalSvc.ComLinks(linksMotor)
	// O emissor simulado nunca liga em produção, nem por NITROUS_NFSE_SIMULADO: as notas dele não têm validade fiscal.
	if cfg.Env == "prod" && cfg.NFSeSimulado {
		slog.Error("nfse: NITROUS_NFSE_SIMULADO ignorado em produção")
	}
	segredoEntradaXML := []byte(cfg.EntradaXMLSegredo)
	if cfg.EntradaXMLSegredoArquivo != "" {
		var err error
		if segredoEntradaXML, err = config.LerSegredoArquivo(cfg.EntradaXMLSegredoArquivo); err != nil {
			slog.Error("entrada de XML por e-mail desligada", "erro", err)
		}
	}
	nfseSvc := notasservico.NewService(d, fiscalSvc, cfg.Env != "prod" && (cfg.Env == "test" || cfg.NFSeSimulado))
	entradaXMLSvc := entradaxml.New(d, fiscalSvc, nfseSvc, entradaxml.Config{Segredo: segredoEntradaXML, Dominio: cfg.EntradaXMLDominio})
	vendasSvc.ComArquivos(st)
	fiscalSvc.ComArquivos(st)
	nfseSvc.ComArquivos(st)
	nfseSvc.ComRecebimentos(financeiroSvc)
	// SAAS-06: mensalidades do Nitrous (Asaas), desligadas sem NITROUS_COBRANCA, chave e token. A nota da mensalidade é do próprio ERP (CD-33).
	mensalidadesSvc, asaasFalso := montarMensalidades(d, cfg, mailer)
	mensalidadesSvc.ComNotas(mensalidades.NovoNotas(d, mensalidades.ConfigNotas{Modo: cfg.CobrancaNFSe, Emissora: cfg.CobrancaEmissora}, cadSvc, financeiroSvc, nfseSvc))
	mensalidadesSvc.Now = planosSvc.Now
	plataformaSvc.ComMensalidades(mensalidadesSvc)
	// CD-32: a cortesia do console é a liberação manual de sempre
	plataformaSvc.ComCortesia(func(ctx context.Context, empresa uuid.UUID, servico string, ate *time.Time, motivo string) error {
		_, err := liberacaoSvc.Conceder(ctx, liberacao.ConcederLiberacaoEntrada{EmpresaID: empresa, Servico: servico, Origem: "manual", Ate: ate, Motivo: motivo})
		return err
	})
	planosSvc.CobrancaLigada = mensalidadesSvc.Ligada
	mensalidadesSvc.AoMudarAcesso = func() { // restrição e reativação valem já na próxima requisição (R12)
		plataformaSvc.InvalidarAcesso()
		liberacaoSvc.Invalidar()
	}
	nfseSvc.ComLinks(linksMotor, cmp.Or(cfg.PublicURL, cfg.AppURL))
	migracaoSvc := migracao.NewService(d, cadSvc, itensSvc, financeiroSvc)
	migracaoSvc.ConfigurarGestaoClick(cofre, cfg.GestaoClickURL, time.Duration(cfg.GestaoClickIntervaloMs)*time.Millisecond)
	migracaoSvc.PermitirFotosLocais(cfg.Env != "prod")
	migracaoSvc.ConfigurarConferencia(st, estoqueSvc)
	relatoriosSvc := relatorios.NewService(d)
	estoqueSvc.ClasseABC = relatorios.ClassesABCProdutos // EST-01: a contagem cíclica usa a mesma Curva ABC do relatório
	onboardingSvc := onboarding.NewService(d, func(ctx context.Context, acao string) error {
		return iamSvc.EncerrarPrimeiroAcesso(ctx, iam.EncerrarPrimeiroAcessoInput{Acao: acao})
	})
	dadosExemploSvc := dadosexemplo.NewService(d, cadSvc, itensSvc, vendasSvc, financeiroSvc) // DEMO-01
	// sem banco (comando openapi) fica 0, o mínimo da busca geral
	var conexoes int32
	if d.App != nil {
		conexoes = d.App.Config().MaxConns
	}
	buscaSvc := buscaglobal.New(cadSvc, itensSvc, vendasSvc, estoqueSvc, financeiroSvc, fiscalSvc, nfseSvc, conexoes)
	painelSvc := painel.NewService(d, relatoriosSvc, financeiroSvc, itensSvc, estoqueSvc).ComAgenda(agendaSvc)
	// CD-39 e CD-40: o console lê o checklist do ERP e respeita o teto do ambiente no cadastro público.
	plataformaSvc.ComImplantacao(passosDoConsole(painelSvc)).ComCadastroFechadoPeloServidor(cfg.CadastroFechado)
	relAgendadosSvc := agendados.New(d, relatoriosSvc, painelSvc, envio, cfg.AppURL)
	// CON-08: Google Agenda (a agenda da pessoa no Google e o «Ocupado» de volta) e Planilhas (destino extra dos relatórios agendados)
	googleSvc := google.New(d, integracoesSvc, agendaSvc, google.NovoCliente(google.Config{Producao: cfg.Env == "prod", URLTeste: googleURLTeste}), cfg.AppURL)
	googleSvc.ComMicrosoft(google.NovoClienteGraph(google.Config{Producao: cfg.Env == "prod", URLTeste: msURLTeste})) // CRM-G14: Outlook no mesmo motor
	googleSvc.ComAgendamentos(relAgendadosSvc)
	relAgendadosSvc.ComDestino(googleSvc)
	var googleFalso *google.Falso
	if emailOAuthFalso != nil {
		googleFalso = google.NovoFalso(emailOAuthFalso)
	}
	eventosSvc := eventos.NewService(d)
	vendasSvc.SetNotaServico(nfseSvc)
	simulado := cfg.FiscalEmissor == "simulado"
	if simulado {
		slog.Warn("fiscal: emissor SIMULADO ligado; nenhuma nota vai à SEFAZ")
	}
	qrVersaoTravada, _ := strconv.Atoi(cfg.FiscalQRVersao)
	fiscalSvc.ConfigurarEmissao(notas.ConfigEmissao{Simulado: simulado, DiretorioSchemas: cfg.FiscalSchemas, XMLLint: cfg.FiscalXMLLint, NFCeQRVersaoTravada: qrVersaoTravada, Mail: envio, AppURL: cfg.AppURL, PrazoCancelamento: time.Duration(cfg.FiscalPrazoCanc) * time.Hour})
	vendasSvc.ConfigurarNotas(fiscalSvc)
	canaisSvc.ComPedidos(canais.Parceiros{Vendas: vendasSvc, Clientes: cadSvc, Notas: fiscalSvc, Consultas: consSvc})
	canaisSvc.ComArquivos(st)
	canaisSvc.ComFinanceiro(financeiroSvc)
	pacoteSvc := pacote.New(d, st, envio, cfg.JWTSecret, cfg.PublicURL)
	pacoteSvc.AssinaturaLegada(cfg.AssinaturaLegada)
	obrigacoesSvc := calendario.NewService(d)                                     // FIS-03: calendário de obrigações fiscais (Agenda, Painel e MCP)
	agendaSvc.ComFiscal(fiscalSvc.PrazoCancelamento, pacoteSvc.ProximoParaAgenda) // AG-09b: camada «Fiscal» com as regras do motor
	portalSvc := portal.New(d, envio, cfg.AppURL).ComDanfe(fiscalSvc)
	portalSvc.ComLinks(linksMotor)
	linksSvc := linkpublico.NovoServico(d, linksMotor)
	linksSvc.Registrar(vendasSvc.AlvosLink()...)
	linksSvc.Registrar(fiscalSvc.AlvosLink()...)
	linksSvc.Registrar(nfseSvc.AlvoLink())
	linksSvc.Registrar(estoqueSvc.AlvoLink(), pacoteSvc.AlvoLink(), marketingSvc.AlvoLink(linksMotor))
	if cfg.MensageriaSituacao {
		portalSvc.ComMensageria(mensageriaSvc) // WhatsApp só com a chave geral ligada, como as situações (V-04)
	}
	exportacaoSvc := exportacao.New(d, st, envio, iamSvc, cadSvc, itensSvc, cfg.AppURL, exportacao.Opcoes{Teto: int64(cfg.ExportacaoTetoGB) << 30, Global: int64(cfg.ExportacaoGlobalGB) << 30,
		TmpDir: filepath.Join(filepath.Dir(filepath.Clean(cfg.UploadDir)), "tmp-exportacao"), Segredo: cfg.JWTSecret})
	contabSvc := contabilidade.NewService(d, cfg.JWTSecret, cofre, mailer, cfg.AppURL, st, pacoteSvc)
	contabSvc.JanelaCompat(time.Now(), janelaJWT)
	contabSvc.ComAnexos(cadSvc)
	verificarContador := func(base func(context.Context, string) (authctx.Principal, error)) func(context.Context, string) (authctx.Principal, error) {
		return func(ctx context.Context, token string) (authctx.Principal, error) {
			if strings.HasPrefix(token, contabilidade.PrefixoToken) {
				return contabSvc.Verify(ctx, token)
			}
			return base(ctx, token)
		}
	}
	mapas, tilesURL := rotas.NovosMapas(rotas.ConfigMapas{NominatimURL: cfg.NominatimURL, OSRMURL: cfg.OSRMURL, TilesURL: cfg.TilesURL, UserAgent: cfg.MapasUserAgent, Falso: cfg.MapasFake, Roteador: cfg.Roteador, Geocodificador: cfg.Geocodificador, ValhallaURL: cfg.ValhallaURL, PhotonURL: cfg.PhotonURL})
	rotasSvc := rotas.New(d, mapas, tilesURL).ComPMTiles(cfg.PMTilesURL).ComArquivos(st).ComClassesABC(relatorios.ClassesABCClientes).ComMensageria(mensageriaSvc) // CRM-G04: o passo de mensagem das cadências só enfileira quando o vendedor confirma; G06: G06: a curva ABC do relatório (relatorios importa rotas)
	entregasSvc.ComMapas(rotasSvc)
	prospeccaoSvc := prospeccao.New(d, cadSvc, tilesURL).ComPMTiles(cfg.PMTilesURL).ComLeitor(leitorFachada(cfg, registroIA, assistenteSvc.Ledger())).ComURLApp(cfg.AppURL).ComLimiteIP(cfg.LimiteCadastroIPHora).ComTurnstile(func() *turnstile.Verificador { return iamSvc.Turnstile })
	flexSvc := flex.NewService(d)
	mensageriaSvc.AoContatoNovo = prospeccaoSvc.LeadDoWhatsApp // CRM-G10: número novo no WhatsApp vira lead (se a empresa ligou)
	concorrentesSvc := concorrentes.NewService(d, st, leitorConcorrentes(cfg, registroIA, assistenteSvc.Ledger()))
	catalogoSvc := catalogo.NewService(d, st, cfg.AppURL)

	r.Method(http.MethodGet, "/metrics", metricas.Handler(cfg.MetricasToken)) // PERM-31: desligado (404) enquanto NITROUS_METRICAS_TOKEN não existir
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	r.Get("/readyz", func(w http.ResponseWriter, req *http.Request) {
		ctx, cancel := context.WithTimeout(req.Context(), 2*time.Second)
		defer cancel()
		if err := d.Ping(ctx); err != nil {
			http.Error(w, "banco indisponível", http.StatusServiceUnavailable)
			return
		}
		// MAPA-03: com o Photon ligado, informa se ele responde, sem reprovar o /readyz (o Nominatim é o plano B).
		if c, is := mapas.(interface {
			Saude(context.Context) (bool, error)
		}); is && cfg.Geocodificador == "photon" {
			if medido, serr := c.Saude(ctx); medido && serr != nil {
				w.Write([]byte("ok (degradado: photon indisponível, usando nominatim)"))
				return
			}
		}
		w.Write([]byte("ok"))
		// SEG-16: quantos segredos ainda estão em chave anterior (para saber quando a chave antiga pode sair). Só informa; não derruba o pronto.
		if st, err := cofreMedidor.Situacao(ctx); err == nil && (st.EmAnterior > 0 || len(st.Ausentes) > 0) {
			fmt.Fprintf(w, "\nsegredos_em_chave_anterior=%d chaves_ausentes=%d", st.EmAnterior, len(st.Ausentes))
		}
	})

	observWeb := observ.ConfigurarWeb(cfg.Env)
	var api huma.API
	r.Route("/v1", func(v1 chi.Router) {
		v1.Use(httpapi.SemCache)
		v1.Use(httpapi.MarcarLeitura)                    // SAAS-03: ler nunca é bloqueado pelo plano
		v1.Use(linkpublico.Pagina)                       // LINK-01: link de arquivo cancelado ou vencido aberto no navegador vira página
		v1.Use(httpapi.CookieAparelho(cfg.CookieSecure)) // PERM-20: reconhece o navegador da sessão
		verificarXML := func(ctx context.Context, token string) (authctx.Principal, error) {
			if strings.HasPrefix(token, "nko_") || strings.HasPrefix(token, "nk_") {
				return oauth.Verificar(ctx, token)
			}
			return iamSvc.Verify(ctx, token)
		}
		verificarXML = verificarContador(verificarXML)
		// CD-17: o token do acesso de suporte tem verificador próprio nas rotas HTTP (a regra do que ele pode fica em httpapi.SuportePermite)
		comSuporte := func(base func(context.Context, string) (authctx.Principal, error)) func(context.Context, string) (authctx.Principal, error) {
			return func(ctx context.Context, token string) (authctx.Principal, error) {
				if dono.TemPrefixoSuporte(token) {
					return plataformaSvc.VerificarSuporte(ctx, token)
				}
				return base(ctx, token)
			}
		}
		verificarXML = comSuporte(verificarXML)
		verificarXML = comPlano(verificarXML)
		porChaveOuSessao := map[string]httpapi.Verifier{notas.OperacaoEntradaXML: verificarXML}
		for _, op := range webhooks.OperacoesAutomacao { // CON-06: Zapier, Make e n8n chamam com chave de API
			porChaveOuSessao[op] = verificarXML
		}
		api = httpapi.NewComRejeicoes(v1, comPlano(comSuporte(verificarContador(iamSvc.Verify))), porChaveOuSessao, sensor.Negado,
			httpapi.GuardaLoja(iamSvc.ChecarLojaAtual), httpapi.GuardaPlano(plataformaSvc.ChecarSomenteLeitura))
		api.UseMiddleware(idempotencia.Middleware(api)) // depois da autenticação: precisa do principal
		observWeb.Registrar(api)
		supressoes.RegistrarHTTP(api, marketingSvc.RegistrarEventoBrevo)
		marketingSvc.Register(api)
		fidelidadeSvc.Register(api)
		iamSvc.Register(api, cfg.CookieSecure)
		avisosSvc.Register(api)
		fechamentoSvc.Register(api)
		aprovacaoSvc.Register(api)
		aprovacaoMCPSvc.Register(api)
		notificacoesSvc.Register(api)
		notificacoesSvc.RegisterPush(api)
		comunicadosSvc.Register(api)
		agendaSvc.Register(api)
		segurancaSvc.Register(api)
		if cfg.Env == "test" || cfg.Env == "dev" {
			avisosSvc.RegisterTeste(api)
			satisfacaoSvc.RegisterTeste(api)
		}
		if whatsappSim != nil {
			iamSvc.RegisterTesteWhatsApp(api, whatsappSim)
		}
		oauth.Register(api)
		cadSvc.Register(api, st)
		consSvc.Register(api)
		itensSvc.Register(api)
		estoqueSvc.Register(api)
		vendasSvc.Register(api)
		vendasSvc.RegisterFotos(api, st)
		financeiroSvc.Register(api)
		entregasSvc.Register(api)
		cobrancaSvc.Register(api)
		portalSvc.Register(api)
		satisfacaoSvc.Register(api)
		condicoesSvc.Register(api)
		equipesSvc.Register(api)
		fiscalSvc.Register(api)
		nfseSvc.Register(api)
		pacoteSvc.Register(api)
		linksSvc.Register(api)
		exportacaoSvc.Register(api)
		contabSvc.Register(api)
		rotasSvc.Register(api)
		prospeccaoSvc.Register(api)
		concorrentesSvc.Register(api)
		catalogoSvc.Register(api)
		flexSvc.Register(api)
		if cfg.RotasTeste && cfg.Env != "prod" {
			pacoteSvc.RegisterTeste(api)
		}
		migracaoSvc.Register(api)
		relatoriosSvc.Register(api)
		relAgendadosSvc.Register(api)
		googleSvc.Register(api)
		painelSvc.Register(api)
		preferencias.NewService(d).Register(api)
		onboardingSvc.Register(api)
		dadosExemploSvc.Register(api)
		numeracaoSvc.Register(api)
		eventosSvc.Register(api)
		webhooksSvc.Register(api)
		webhooksSvc.RegisterAutomacao(api)
		mensageriaSvc.Register(api)
		atendimentoIASvc.Register(api)
		emailSvc.Register(api, mailer)
		emailOAuthSvc.Register(api)
		if googleFalso != nil { // o falso do Google (e-mail, Agenda e Planilhas) em um endereço só
			v1.Mount("/teste/email-oauth", http.StripPrefix("/v1/teste/email-oauth", googleFalso))
		}
		canaisSvc.Register(api)
		integracoesSvc.Register(api)
		if stoneFalso != nil {
			v1.Mount("/teste/stone", http.StripPrefix("/v1/teste/stone", stoneFalso))
		}
		if mpFalso != nil {
			v1.Mount("/teste/mp", http.StripPrefix("/v1/teste/mp", mpFalso))
		}
		if meFalso != nil {
			v1.Mount("/teste/me", http.StripPrefix("/v1/teste/me", meFalso))
		}
		if correiosFalso != nil {
			v1.Mount("/teste/correios", http.StripPrefix("/v1/teste/correios", correiosFalso))
		}
		if jadlogFalso != nil {
			v1.Mount("/teste/jadlog", http.StripPrefix("/v1/teste/jadlog", jadlogFalso))
		}
		if graphFalso != nil {
			v1.Mount("/teste/whatsapp-graph", http.StripPrefix("/v1/teste/whatsapp-graph", graphFalso))
		}
		freteSvc.Register(api)
		plataformaSvc.Register(api)
		liberacaoSvc.Register(api)
		plataformaSvc.RegistrarPasskey(api, cfg.CookieSecure)
		plataformaSvc.RegisterEmpresa(api)
		melhoriasConsole.Register(api)
		planosSvc.Register(api)
		mensalidadesSvc.Register(api)
		mensalidadesSvc.RegistrarWebhook(api)
		if asaasFalso != nil {
			v1.Mount("/teste/asaas", http.StripPrefix("/v1/teste/asaas", asaasFalso))
		}
		registrosSvc.Historicos = historicosDosRegistros(itensSvc, cadSvc, vendasSvc, estoqueSvc, financeiroSvc, fiscalSvc, nfseSvc)
		registrosSvc.Register(api)
		cuponsSvc.Register(api)
		buscaSvc.Register(api)
		_, ferramentas := mcpserver.Build(mcpserver.Deps{Liberacao: liberacaoSvc, Registros: registrosSvc, Busca: buscaSvc, Comunicados: comunicadosSvc, Catalogo: catalogoSvc, Flex: flexSvc, Satisfacao: satisfacaoSvc, Fidelidade: fidelidadeSvc, Links: linksSvc, Marketing: marketingSvc, Avisos: avisosSvc, Planos: planosSvc, IAM: iamSvc, Cadastros: cadSvc, Consultas: consSvc, Itens: itensSvc, Estoque: estoqueSvc, Vendas: vendasSvc, Financeiro: financeiroSvc, Fiscal: fiscalSvc, NotasServico: nfseSvc, Pacote: pacoteSvc, Contabilidade: contabSvc, Migracao: migracaoSvc, Numeracao: numeracaoSvc, Eventos: eventosSvc, Relatorios: relatoriosSvc, RelAgendados: relAgendadosSvc, Painel: painelSvc, Cobranca: cobrancaSvc, Portal: portalSvc, Condicoes: condicoesSvc, Equipes: equipesSvc, Entregas: entregasSvc, Aprovacao: aprovacaoSvc, AprovacaoMCP: aprovacaoMCPSvc, Notificacoes: notificacoesSvc, Webhooks: webhooksSvc, Rotas: rotasSvc, Agenda: agendaSvc, Obrigacoes: obrigacoesSvc, Conversa: conversaSvc, Seguranca: segurancaSvc, Prospeccao: prospeccaoSvc, Concorrentes: concorrentesSvc, Canais: canaisSvc, Integracoes: integracoesSvc, Frete: freteSvc, IA: assistenteSvc, IAResumo: iaResumoSvc, Mensalidades: mensalidadesSvc, Onboarding: onboardingSvc, DadosExemplo: dadosExemploSvc, Google: googleSvc, EntradaXML: entradaXMLSvc})
		assistenteSvc.UsarFerramentas(ferramentas, guardaSessao)
		assistenteSvc.Register(api)
		// Rota única do webhook da Evolution (WA-02 e CH): o nome da instância diz o dono.
		receptorWhatsApp := receptor.Rota{Segredo: cfg.WhatsAppWebhookSegredo, Instancia: cfg.WhatsAppInstancia, Empresas: mensageriaSvc.WebhookEmpresas, Conexao: plataformaSvc.RegistrarConexao}
		if atendenteSvc.Ativo() {
			receptorWhatsApp.Plataforma = atendenteSvc.Webhook
		}
		receptorWhatsApp.Register(api)
		if graphLigado {
			mensageriaSvc.RegisterWebhookOficial(api) // WhatsApp oficial: verificação e avisos da Meta (rota pública, assinada)
		}
		entradaXMLSvc.Register(api)
		entradaXMLSvc.RegisterPublico(api)
		telegramSvc.Register(api)
		telegramSvc.RegisterAPI(api)
		if telegramFalso != nil {
			v1.Mount("/teste/telegram", http.StripPrefix("/v1/teste/telegram", telegramFalso))
		}
		iaResumoSvc.Register(api)
		if cfg.Env == "test" || cfg.Env == "dev" {
			mensageriaSvc.RegisterTeste(api)
			iaResumoSvc.RegisterTeste(api)
		}
		conversaSvc.Register(api)
	})
	acesso.AplicarMetadados(api) // ação exigida de cada rota (platform/acesso/rotas_acoes.go); depois de todas as rotas registradas
	acesso.AnotarSensiveis(api)  // PERM-17: x-sensivel nos esquemas
	mcpDeps := mcpserver.Deps{Liberacao: liberacaoSvc, Registros: registrosSvc, Busca: buscaSvc, Comunicados: comunicadosSvc, Catalogo: catalogoSvc, Flex: flexSvc, Satisfacao: satisfacaoSvc, Fidelidade: fidelidadeSvc, Links: linksSvc, Planos: planosSvc, Fechamento: fechamentoSvc, EmailConfig: emailSvc, EmailTransporte: emailOAuthSvc, Frete: freteSvc, Onboarding: onboardingSvc, DadosExemplo: dadosExemploSvc, Google: googleSvc, Marketing: marketingSvc, Avisos: avisosSvc, IAM: iamSvc, Cadastros: cadSvc, Consultas: consSvc, Itens: itensSvc, Estoque: estoqueSvc, Vendas: vendasSvc, Financeiro: financeiroSvc, Fiscal: fiscalSvc, NotasServico: nfseSvc, Pacote: pacoteSvc, Contabilidade: contabSvc, Migracao: migracaoSvc, Numeracao: numeracaoSvc, Eventos: eventosSvc, Relatorios: relatoriosSvc, RelAgendados: relAgendadosSvc, Painel: painelSvc, Cobranca: cobrancaSvc, Portal: portalSvc, Condicoes: condicoesSvc, Equipes: equipesSvc, Aprovacao: aprovacaoSvc, AprovacaoMCP: aprovacaoMCPSvc, Notificacoes: notificacoesSvc, Telegram: telegramSvc, Webhooks: webhooksSvc, Rotas: rotasSvc, Agenda: agendaSvc, Obrigacoes: obrigacoesSvc, Conversa: conversaSvc, Mensageria: mensageriaSvc, Entregas: entregasSvc, Seguranca: segurancaSvc, Prospeccao: prospeccaoSvc, Concorrentes: concorrentesSvc, Canais: canaisSvc, Integracoes: integracoesSvc, IA: assistenteSvc, IAResumo: iaResumoSvc, EntradaXML: entradaXMLSvc, Guarda: guardaSessao, Verify: comPlano(semSuporte(verificarContador(oauth.Verificar))), ResourceMetadataURL: oauth.PublicURL + "/.well-known/oauth-protected-resource/mcp"}
	r.Handle("/mcp", httpapi.SemCache(mcpserver.Handler(mcpDeps)))

	// Produção: a mesma API entrega o app web (mesmo domínio, sem CORS). Registrado por último: só pega o que nenhuma rota da API atendeu.
	// O console do dono (CD-00) é outro app, em outro host (NITROUS_CONSOLE_HOST): o ERP nunca é entregue nesse host, nem o console no do ERP.
	var erp, console http.Handler
	if cfg.WebDir != "" {
		if !webstatic.Existe(cfg.WebDir) {
			slog.Error("web: index.html não encontrado em NITROUS_WEB_DIR; o app web não será servido", "dir", cfg.WebDir)
		} else {
			// MAPA-01: o mapa vetorial lê o PMTiles (R2) por fetch; a origem dele entra no connect-src junto da do Sentry
			erp = webstatic.HandlerComOpcoes(cfg.WebDir, cfg.CookieSecure, webstatic.Opcoes{OrigemIngestao: strings.TrimSpace(observWeb.OrigemIngestao() + " " + cfg.OrigemPMTiles()), URLRelatorio: observWeb.URLRelatorioCSP(), OrigensImg: webstatic.OrigemDe(tilesURL), Turnstile: iamSvc.Turnstile.Ligado()})
		}
	}
	if cfg.Console.Dir != "" && cfg.Console.Host != "" {
		if !webstatic.Existe(cfg.Console.Dir) {
			slog.Error("console: index.html não encontrado em NITROUS_CONSOLE_DIR; o console não será servido", "dir", cfg.Console.Dir)
		} else {
			console = webstatic.HandlerComOpcoes(cfg.Console.Dir, cfg.CookieSecure, webstatic.Opcoes{OrigemIngestao: observWeb.OrigemIngestao(), URLRelatorio: observWeb.URLRelatorioCSP(), Midia: true})
		}
	}
	if erp != nil || console != nil {
		r.NotFound(func(w http.ResponseWriter, req *http.Request) {
			emConsole := cfg.Console.Host != "" && hostSemPorta(req.Host) == cfg.Console.Host
			switch {
			case emConsole && console != nil:
				console.ServeHTTP(w, req)
			case !emConsole && erp != nil:
				erp.ServeHTTP(w, req)
			default:
				http.NotFound(w, req)
			}
		})
	}

	despachante := eventos.NovoDespachante(d, eventos.Config{})
	despachante.ComVarredura(func(ctx context.Context, tx pgx.Tx, dia string) error {
		_, err := reserva.Vencer(ctx, tx, dia)
		return err
	}) // OE-32
	despachante.Arquivos = st
	despachante.Registrar(cobrancaSvc.Consumidor())
	despachante.Registrar(satisfacaoSvc.Consumidor())
	despachante.Registrar(vendasSvc.ConsumidorAssinaturas())
	despachante.Registrar(notificacoesSvc.Consumidor())
	despachante.Registrar(segurancaSvc.Consumidor())
	despachante.Registrar(webhooksSvc.Consumidor())
	despachante.Registrar(canaisSvc.Consumidor())
	despachante.Registrar(fidelidadeSvc.Consumidor())
	webhooksSvc.ComDespachante(despachante)
	satisfacaoSvc.ComPublicador(despachante.PublicarSatisfacaoAgora)
	if asaasFalso != nil {
		asaasFalso.Destino = r // os avisos do Asaas falso chegam pelo próprio roteador
	}
	return &App{Mensalidades: mensalidadesSvc, AsaasFalso: asaasFalso, Liberacao: liberacaoSvc, Aprovacao: aprovacaoSvc, Comunicados: comunicadosSvc, PushFalso: pushFalso, Catalogo: catalogoSvc, Satisfacao: satisfacaoSvc, Telegram: telegramSvc, TelegramFalso: telegramFalso, EntradaXML: entradaXMLSvc, Cofre: cofreMedidor, MelhorEnvioFalso: meFalso, CorreiosFalso: correiosFalso, JadlogFalso: jadlogFalso, GraphFalso: graphFalso, Frete: freteSvc, MCPDeps: mcpDeps, Atendente: atendenteSvc, Plataforma: plataformaSvc, WhatsApp: whatsappSim, MercadoPagoFalso: mpFalso, EmailOAuth: emailOAuthSvc, EmailOAuthFalso: emailOAuthFalso, Google: googleSvc, GoogleFalso: googleFalso, Integracoes: integracoesSvc, IA: assistenteSvc, IAResumo: iaResumoSvc, Entregas: entregasSvc, Agenda: agendaSvc, Rotas: rotasSvc, Seguranca: segurancaSvc, Sensor: sensor, Concorrentes: concorrentesSvc, Canais: canaisSvc, Mensageria: mensageriaSvc, MensageriaFake: mensageriaFake, AtendimentoIA: atendimentoIASvc, Marketing: marketingSvc, Webhooks: webhooksSvc, Cobranca: cobrancaSvc, Portal: portalSvc, Condicoes: condicoesSvc, Equipes: equipesSvc, Avisos: avisosSvc, Notificacoes: notificacoesSvc, Pacote: pacoteSvc, Contabilidade: contabSvc, Router: r, API: api, IAM: iamSvc, Cadastros: cadSvc, Consultas: consSvc, Estoque: estoqueSvc, Vendas: vendasSvc, Financeiro: financeiroSvc, Fiscal: fiscalSvc, NFSe: nfseSvc, Relatorios: relatoriosSvc, RelAgendados: relAgendadosSvc, Painel: painelSvc, Mail: mailer, EmailConfig: emailSvc, Eventos: despachante, Exportacao: exportacaoSvc}
}

// leitorConcorrentes escolhe quem lê os encartes (LX-09): a camada de IA do sistema. Com NITROUS_AI_MONITOR_FALSO (só fora de
// produção), um leitor falso que nunca chama IA, para o E2E; sem nenhuma IA configurada, a leitura fica indisponível e os preços
// entram à mão.
func leitorConcorrentes(cfg config.Config, reg *ai.Registry, ledger *iagasto.Ledger) concorrentes.Leitor {
	if cfg.AI.MonitorFalso {
		if cfg.Env == "prod" {
			slog.Error("monitor de preços: NITROUS_AI_MONITOR_FALSO ignorado em produção")
		} else {
			return concorrentes.LeitorFalso{}
		}
	}
	if !reg.Configurado() {
		return nil
	}
	return concorrentes.LeitorIA{Reg: reg, Ledger: ledger, Provedor: cfg.AI.MonitorProvedor}
}

// hostSemPorta devolve o host da requisição em minúsculas, sem a porta.
func hostSemPorta(h string) string {
	if i := strings.LastIndex(h, ":"); i >= 0 && !strings.HasSuffix(h, "]") {
		h = h[:i]
	}
	return strings.ToLower(h)
}

// plataformaNoHostDoErp (SEG-43) é o conjunto EXATO das rotas /v1/plataforma que existem também fora do host do console: a tela do
// WhatsApp da plataforma (WA-01), de quem administra o produto, protegida pela lista NITROUS_ADMIN_PRODUTO_EMAILS (404 para os
// demais) e não pelo host. É igualdade, nunca prefixo: uma rota nova com o mesmo começo (/v1/plataforma/whatsapp-x) nasceria aberta
// no host do ERP, sem o Cloudflare Access. Rota nova do WhatsApp da plataforma tem de entrar aqui de propósito; o
// TestPlataformaNoHostDoErpBateComOOpenAPI reprova a lista que ficou para trás. Sem «/» no fim: o chi não as aceita assim (404).
var plataformaNoHostDoErp = map[string]bool{
	"/v1/plataforma/whatsapp":             true,
	"/v1/plataforma/whatsapp/conectar":    true,
	"/v1/plataforma/whatsapp/desconectar": true,
}

// rotaDoConsole diz se o caminho é do console do dono (/v1/plataforma...) e, por isso, só vale no host do console: tudo o que
// começa por /v1/plataforma, menos as rotas exatas de plataformaNoHostDoErp. Usada pelo soNoHostDoConsole e pelo exigeCFAccess.
func rotaDoConsole(caminho string) bool {
	if caminho == dono.RotaEntrarPasskey { // console-55: sob /v1/auth pelo cookie do aparelho
		return true
	}
	return strings.HasPrefix(caminho, "/v1/plataforma") && !plataformaNoHostDoErp[caminho]
}

// soNoHostDoConsole faz as rotas do console (rotaDoConsole) existirem só no host dele (NITROUS_CONSOLE_HOST): nos outros, 404. Sem host
// configurado (dev e testes) a regra não vale. Assim a porta do console, protegida pelo Cloudflare Access, é a única entrada.
// A exceção é o conjunto exato plataformaNoHostDoErp (SEG-43).
func soNoHostDoConsole(host string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if host == "" {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if rotaDoConsole(r.URL.Path) && hostSemPorta(r.Host) != host {
				http.NotFound(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// cfAccessDe monta o verificador do Cloudflare Access. Em produção, com o host do console definido e sem time/AUD, avisa:
// o console fica protegido só pela checagem de IP do Cloudflare (qualquer conta Cloudflare passa por ela).
func cfAccessDe(cfg config.Config) *cfAccess {
	v := novoCFAccess(cfg.Console.CFAccessTeam, cfg.Console.CFAccessAUD)
	if v == nil && cfg.Console.Host != "" {
		slog.Warn("console: NITROUS_CONSOLE_CF_ACCESS_TEAM/NITROUS_CONSOLE_CF_ACCESS_AUD vazios: o Cf-Access-Jwt-Assertion não é conferido (veja docs/PRODUCAO.md)")
	}
	return v
}

// leitorFachada escolhe quem lê a foto da fachada na Prospecção (LX-06b): a camada de IA do sistema, com o teto diário de gasto. Com
// NITROUS_AI_MONITOR_FALSO (só fora de produção), um leitor falso para o E2E; sem IA configurada, o cadastro segue à mão.
func leitorFachada(cfg config.Config, reg *ai.Registry, ledger *iagasto.Ledger) prospeccao.Leitor {
	if cfg.AI.MonitorFalso && cfg.Env != "prod" {
		return prospeccao.LeitorFalso{}
	}
	if !reg.Configurado() {
		return nil
	}
	return prospeccao.LeitorIA{Reg: reg, Ledger: ledger, Provedor: cfg.AI.MonitorProvedor}
}

// leitorPedido escolhe quem lê a foto ou o PDF do pedido (CRM-G07): a camada de IA do sistema, com o teto diário de gasto. Com
// NITROUS_AI_MONITOR_FALSO (só fora de produção), um leitor falso para o E2E; sem IA configurada, só a planilha e o áudio funcionam.
func leitorPedido(cfg config.Config, reg *ai.Registry, ledger *iagasto.Ledger) conversa.LeitorLinhas {
	if cfg.AI.MonitorFalso && cfg.Env != "prod" {
		return conversa.LeitorFalso{}
	}
	if !reg.Configurado() {
		return nil
	}
	return conversa.LeitorIA{Reg: reg, Ledger: ledger, Provedor: cfg.AI.MonitorProvedor}
}

func padrao(v, def int) int {
	if v > 0 {
		return v
	}
	return def
}

const limiteIPIcalPorMin = 600

func grupoIcalPorIP(r *http.Request) string {
	if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/agenda/ical/") {
		return "agenda-ical"
	}
	return ""
}

// grupoLimitadoPorIP diz quais rotas têm limite de requisições por IP (cada grupo conta à parte).
func grupoLimitadoPorIP(r *http.Request) string {
	switch p := strings.TrimSuffix(r.URL.Path, "/"); {
	case r.Method == http.MethodPost && p == "/v1/auth/login":
		return "login"
	case r.Method == http.MethodPost && (p == "/v1/auth/2fa/verificar" || p == "/v1/auth/2fa/configurar" || p == "/v1/auth/2fa/configurar/confirmar"):
		return "duas-etapas"
	case r.Method == http.MethodPost && (p == "/v1/plataforma/passkey/entrar/iniciar" || p == dono.RotaEntrarPasskey):
		return "passkey-entrar" // entrada do console com passkey (sem sessão)
	case r.Method == http.MethodPost && p == "/v1/auth/suporte/entrar":
		return "suporte-entrar" // troca do código do acesso de suporte (CD-17)
	case r.Method == http.MethodPost && (p == "/v1/contador/login" || strings.HasPrefix(p, "/v1/contador/2fa/") || strings.HasPrefix(p, "/v1/contador/convites/")):
		return "contador-acesso"
	case r.Method == http.MethodPost && p == "/v1/auth/cadastro":
		return "cadastro"
	case r.Method == http.MethodPost && p == "/v1/auth/cupom":
		return "cupom" // prévia pública de cupom: à parte do cadastro, para a conferência não gastar as vagas dele
	case r.Method == http.MethodPost && p == "/v1/auth/email/reenviar":
		return "reenviar-codigo"
	case r.Method == http.MethodPost && p == "/v1/auth/senha/esqueci":
		return "senha-esqueci"
	case r.Method == http.MethodPost && p == "/v1/auth/senha/redefinir":
		return "senha-redefinir"
	case r.Method == http.MethodPost && p == "/v1/auth/email/trocar":
		return "trocar-email"
	case r.Method == http.MethodPost && (p == "/v1/auth/email/link" || p == "/v1/auth/email/cancelar"):
		return "confirmar-email"
	case r.Method == http.MethodPost && p == "/oauth/token":
		return "oauth-token"
	case r.Method == http.MethodPost && p == "/oauth/register":
		return "oauth-register"
	case p == "/mcp" || strings.HasPrefix(p, "/mcp/"):
		return "mcp"
	case r.Method == http.MethodPost && p == "/v1/publico/integracoes/mp-point":
		return "webhooks-provedor" // aviso da maquininha Point (MP-04): endereço único, sem segredo nele, por isso com teto
	case strings.HasPrefix(p, "/v1/publico/integracoes/"):
		return "" // avisos do Mercado Pago (MP-01): a proteção é o segredo no endereço, o x-signature e a consulta ao provedor antes de baixar
	case strings.HasPrefix(p, "/v1/publico/telegram/"):
		return "" // updates do Telegram (CON-11): a proteção é o secret_token do cabeçalho (conferido antes de ler o corpo) e o limite por chat
	case strings.HasPrefix(p, "/v1/publico/bancos/"):
		return "" // avisos do banco (F-20): vêm de poucos IPs do banco; a proteção é o segredo no endereço, o teto de itens e a consulta ao banco antes de baixar
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/v1/canais/retorno/"):
		return "canais-retorno"
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/v1/integracoes/retorno/"):
		return "integracoes-retorno" // volta do OAuth das integrações (decifra o state): irmã do canais-retorno
	case r.Method == http.MethodPost && p == "/v1/auth/refresh":
		return "auth-renovar" // uma renovação por carga de página e por aba: teto próprio (limite_mcp.go)
	case (r.Method == http.MethodPost && p == "/v1/auth/logout") || (r.Method == http.MethodGet && (p == "/v1/auth/opcoes" || p == "/v1/auth/planos" || p == "/v1/auth/codigos" || p == "/v1/plataforma/passkey")):
		return "auth-leve"
	case r.Method == http.MethodPost && (p == "/v1/publico/whatsapp/evolution" || p == "/v1/publico/whatsapp/oficial" || p == "/v1/publico/email/brevo-webhook" || p == "/v1/publico/cobranca/asaas"):
		return "webhooks-provedor" // webhooks da Evolution, da Meta (WhatsApp oficial), da Brevo (SEG-42) e do Asaas: tráfego de máquina, em rajada, de um IP só; teto próprio (limite_mcp.go)
	case isFotoCatalogo(p):
		return "" // as miniaturas do catálogo público têm limite próprio, bem maior (grupoFotoCatalogo): uma página abre dezenas delas de uma vez
	case strings.HasPrefix(p, "/v1/publico/"):
		return "publico"
	}
	return ""
}

// grupoCadastroPorHora diz quais rotas entram no teto por hora e por IP do cadastro público (EMP-01): o cadastro, o reenvio do
// código de confirmação e a troca do endereço pendente (os três mandam e-mail a quem o chamador escolher).
func grupoCadastroPorHora(r *http.Request) string {
	switch g := grupoLimitadoPorIP(r); g { // as rotas ficam num lugar só: o grupo por minuto
	case "cadastro", "reenviar-codigo", "trocar-email":
		return g + "-hora"
	}
	return ""
}

// limiteFotosCatalogoPorMin: miniaturas de um catálogo público por IP e minuto (a página pede uma por produto; o ETag evita repetir).
const limiteFotosCatalogoPorMin = 600

func isFotoCatalogo(p string) bool {
	return strings.HasPrefix(p, "/v1/publico/catalogo/") && strings.Contains(p, "/foto/")
}

func grupoFotoCatalogo(r *http.Request) string {
	if isFotoCatalogo(strings.TrimSuffix(r.URL.Path, "/")) {
		return "catalogo-foto"
	}
	return ""
}

// OpenAPI devolve o documento OpenAPI 3.1 (usado para gerar o cliente TypeScript).
func (a *App) OpenAPI() ([]byte, error) { return json.MarshalIndent(a.API.OpenAPI(), "", "  ") }

func requestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		r = r.WithContext(registro.Requisicao(r.Context(), r.UserAgent())) // REG-01: tipo, aparelho e, depois do login, quem é
		next.ServeHTTP(ww, r)
		ip := r.RemoteAddr // já resolvido por httpapi.ClientIP (proxies confiáveis); sem proxy, vem host:porta
		if h, _, err := net.SplitHostPort(ip); err == nil {
			ip = h
		}
		path := maskPath(r.URL.Path)
		rota := rotaEstavel(r)
		resultado := "ok"
		switch {
		case ww.Status() >= 500:
			resultado = "erro"
		case ww.Status() >= 400:
			resultado = "recusado"
		}
		attrs := []any{registro.Area, areaDaRota(rota), registro.Acao, r.Method + " " + rota, "method", r.Method, "path", path, "status", ww.Status(),
			registro.Resultado, resultado, registro.DuracaoMS, time.Since(start).Milliseconds(), "ip", ip}
		if ww.Status() >= 400 {
			attrs = append(attrs, registro.CodigoErro, strconv.Itoa(ww.Status()))
		}
		slog.InfoContext(r.Context(), "http", attrs...)
	})
}

// rotaEstavel é o padrão da rota, nunca o endereço pedido (que leva ids): sem rota casada (recusa antes do roteamento,
// como o limite por IP, ou endereço desconhecido) é um código fixo.
func rotaEstavel(r *http.Request) string {
	if c := chi.RouteContext(r.Context()); c != nil {
		if padrao := c.RoutePattern(); padrao != "" {
			return padrao
		}
	}
	return "(sem rota)"
}

// areaDaRota é o primeiro trecho da rota depois de /v1 («/v1/vendas/{id}» → «vendas»).
func areaDaRota(rota string) string {
	switch rota {
	case "/*":
		return "tela"
	case "(sem rota)":
		return "sem_rota"
	}
	area, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(rota, "/v1"), "/"), "/")
	if area == "*" { // endereço desconhecido dentro de um subroteador montado
		return "sem_rota"
	}
	return area
}

// maskPath tira do log o segredo que viaja no endereço (descadastro, consentimento, avisos do banco...).
func maskPath(path string) string {
	if strings.HasPrefix(path, "/v1/agenda/ical/") {
		return "/v1/agenda/ical/{token}" // o feed iCal leva o segredo no endereço (AGE-01)
	}
	for _, prefixo := range []string{"/catalogo/", "/pesquisa/", "/lead/", "/cotacao/", "/p/", "/v1/publico/telegram/", "/v1/publico/bancos/", "/v1/publico/integracoes/", "/v1/publico/consentimento/", "/v1/publico/descadastro/", "/v1/publico/marketing/imagem/", "/v1/publico/marketing/logo/", "/v1/publico/marketing/mensagem/", "/v1/publico/pedidos-compra/", "/d/", "/portal/", "/consentimento/"} {
		if strings.HasPrefix(path, prefixo) {
			return prefixo + "{token}"
		}
	}
	// Qualquer outra rota pública leva o segredo (pedido, cotação, DANFE, pacote do contador...) depois do prefixo:
	// o log guarda só o primeiro trecho.
	if resto, ok := strings.CutPrefix(path, "/v1/publico/"); ok && resto != "" {
		seg, _, _ := strings.Cut(resto, "/")
		return "/v1/publico/" + seg + "/{token}"
	}
	return path
}

// userAgentME é o User-Agent que o Melhor Envio exige: «Aplicação (e-mail técnico)».
func userAgentME(contato string) string {
	if contato == "" {
		return "Nitrous ERP"
	}
	return "Nitrous ERP (" + contato + ")"
}

// telegramConsole adapta o serviço do Telegram ao que a Central do dono lê (plataforma.Telegram).
type telegramConsole struct{ s *telegram.Service }

func (t telegramConsole) Status(ctx context.Context) (dono.TelegramStatus, error) {
	h, err := t.s.SaudeDaPlataforma(ctx)
	return dono.TelegramStatus{Configurado: h.Configurado, Conectado: h.Conectado, Bot: h.Usuario, WebhookOK: h.WebhookOK, Detalhe: h.Detalhe}, err
}

// semSuporte recusa o acesso de suporte (CD-17) onde ele não entra: o MCP inteiro responde 403.
func semSuporte(base func(context.Context, string) (authctx.Principal, error)) func(context.Context, string) (authctx.Principal, error) {
	return func(ctx context.Context, token string) (authctx.Principal, error) {
		if dono.TemPrefixoSuporte(token) {
			return authctx.Principal{}, dono.SuporteRecusado()
		}
		return base(ctx, token)
	}
}
