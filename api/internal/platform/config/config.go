// Package config carrega a configuração da API a partir de variáveis de ambiente.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/segredo"
)

type Config struct {
	TrustedProxies   string // CIDRs dos proxies autorizados a informar o IP do cliente
	Env              string // dev, test, ci ou prod (qualquer outro valor recusa a subida)
	HTTPAddr         string
	DatabaseURL      string // papel da aplicação (sujeito a RLS)
	DatabaseAdminURL string // superusuário: só migrations e a senha do papel nitrous_sys, na subida
	DatabaseSysURL   string // papel nitrous_sys (sem superusuário, sujeito ao RLS): login, OAuth, chaves de API e links públicos
	JWTSecret        string
	// JWTCompatMin é a janela, em minutos desde a subida, em que o token assinado com a chave antiga (a NITROUS_JWT_SECRET pura) ainda
	// vale, para o deploy da chave por finalidade não derrubar sessão aberta (SEG-13). 0 desliga. Padrão 20.
	JWTCompatMin int
	// FiscalKeyID e FiscalKeysAnteriores completam a NITROUS_FISCAL_KEY para a rotação da chave do cofre (SEG-16): o id da chave atual
	// (1 se vazio) e as antigas («id=base64», separadas por vírgula), que só abrem. AssinaturaLegada mantém aceita, por esta versão, a
	// assinatura antiga dos endereços de webhook de banco (HMAC direto da chave); desligue (0) quando eles tiverem sido regenerados.
	FiscalKeyID          int
	FiscalKeysAnteriores string
	AssinaturaLegada     bool
	UploadDir            string
	// STO-01: onde ficam fotos e anexos. «disk» (padrão) usa UploadDir; «s3» usa um bucket S3/R2 (chaves só por arquivo 600).
	StorageDriver        string // NITROUS_STORAGE_DRIVER: disk|s3
	S3Endpoint           string // NITROUS_S3_ENDPOINT
	S3Bucket             string // NITROUS_S3_BUCKET
	S3Regiao             string // NITROUS_S3_REGION (padrão auto)
	S3Prefixo            string // NITROUS_S3_PREFIX (pasta dentro do bucket)
	S3CredenciaisArquivo string // NITROUS_S3_CREDENCIAIS_FILE: arquivo 600 com AWS_ACCESS_KEY_ID e AWS_SECRET_ACCESS_KEY
	S3PermitirLocal      bool   // NITROUS_S3_PERMITIR_LOCAL: MinIO local; ignorado em produção
	WebDir               string // build do app web (index.html + assets); vazio = a API não serve a web (dev: o Vite serve)
	ConsultasFake        bool   // usa dados fixos para CNPJ/CEP (testes)
	STTProvedor          string // CO-01: transcrição de voz no servidor (NITROUS_STT_PROVEDOR): vazio = desligada; «simulado» = testes e E2E
	STTURL               string // CO-03: base do serviço de transcrição (NITROUS_STT_URL; padrão https://api.openai.com/v1)
	STTChave             string // CO-03: chave do serviço (NITROUS_STT_CHAVE); nunca registrada em log
	STTModelo            string // CO-03: modelo (NITROUS_STT_MODELO; padrão whisper-1)
	STTCustoSegMicro     int64  // CO-03: custo por segundo de áudio em micro-dólares, para o teto diário (NITROUS_STT_CUSTO_SEG_MICRO; padrão 100)
	MapasFake            bool   // LX-05: geocodificação e melhor ordem sem rede (testes e E2E); nunca em produção
	NominatimURL         string // LX-05: geocodificação (padrão: o serviço público do OpenStreetMap; troque por um servidor próprio)
	OSRMURL              string // LX-05: melhor ordem de visita (padrão: o serviço público)
	TilesURL             string // LX-05: peças do mapa, com {z}/{x}/{y} (padrão: OpenStreetMap)
	PMTilesURL           string // MAPA-01: arquivo PMTiles do Brasil (R2) do mapa vetorial; vazio = mapa raster como sempre (NITROUS_PMTILES_URL)
	Roteador             string // MAPA-02: «osrm» (padrão) ou «valhalla» (NITROUS_ROTEADOR)
	Geocodificador       string // MAPA-03: «nominatim» (padrão) ou «photon» (NITROUS_GEOCODER)
	ValhallaURL          string // MAPA-02: servidor Valhalla próprio (NITROUS_VALHALLA_URL)
	PhotonURL            string // MAPA-03: servidor Photon próprio (NITROUS_PHOTON_URL)
	MapasUserAgent       string // LX-05: como o aplicativo se apresenta aos serviços de mapa (sem dado pessoal)
	AI                   ai.Config
	CookieSecure         bool
	// LX-12: Web Push (VAPID). Sem as duas chaves o push fica desligado (o sino e os comunicados seguem normais).
	VapidPublic  string // NITROUS_VAPID_PUBLIC (base64url, 65 bytes)
	VapidPrivate string // NITROUS_VAPID_PRIVATE (base64url, 32 bytes)
	VapidSubject string // NITROUS_VAPID_SUBJECT (mailto: ou https; padrão mailto:suporte@nitrous.com.br)
	PushHosts    string // NITROUS_PUSH_HOSTS: serviços de push aceitos, separados por vírgula («*.exemplo.com»); vazio = os dos navegadores em produção
	PushFalso    bool   // NITROUS_PUSH_FALSO: enviador falso (testes e E2E; nunca em produção). Env «test» também usa o falso
	// MCPModoPadrao: «liberar» faz a escrita dos agentes (MCP) passar sem aprovação onde a empresa não definiu regra (P-01b), mas
	// nunca abre as classes bloqueadas por padrão (emitir/cancelar nota fiscal). Vazio (o padrão do produto): tudo que grava pede
	// aprovação e a nota fiscal fica bloqueada. NITROUS_MCP_MODO_PADRAO.
	MCPModoPadrao   string
	CadastroFechado bool   // NITROUS_CADASTRO_ABERTO=false: POST /auth/cadastro devolve 403 (padrão: aberto; a produção fecha depois de criar a empresa do dono)
	PublicURL       string // endereço público da API (issuer e audience OAuth)
	AppURL          string // endereço público do app web (links enviados por e-mail)

	SMTPAddr               string // host:porta; vazio desliga o envio de e-mail
	SMTPFrom               string
	SMTPUser               string
	SMTPPass               string
	SMTPReplyTo            string
	SMTPMessageIDDomain    string
	SMTPStartTLS           bool
	SMTPBrevoWebhookSecret string
	SMTPBrevoAPIKey        string
	MarketingMailpit       bool // somente dev/test/ci, endereços @nitrous.test
	FidelidadeAvisoFila    bool // FID-02: aviso de pontos a vencer pelo caminho das promoções; desligado por padrão
	RotasTeste             bool // NITROUS_ROTAS_TESTE=1: liga as rotas que só existem para os testes (nunca em produção)
	MensageriaSituacao     bool // V-04: a automação das situações também enfileira WhatsApp (desligado por padrão)
	// CH: o envio REAL de WhatsApp aos clientes das empresas (provedor Evolution, um número por empresa). Desligado por padrão: sem
	// esta chave o provedor «evolution» nem é registrado e nada sai para cliente nenhum (regra 9 do AGENTS.md). Usa a mesma Evolution
	// (NITROUS_WHATSAPP_EVOLUTION_URL e _KEY), o mesmo segredo e o mesmo endereço de webhook (NITROUS_WHATSAPP_WEBHOOK_URL) da plataforma.
	MensageriaEnvioReal     bool // NITROUS_MENSAGERIA_ENVIO_REAL
	MensageriaMaxInstancias int  // NITROUS_MENSAGERIA_MAX_INSTANCIAS: teto de números de WhatsApp conectados na plataforma (padrão 20)
	BoletoEnvioPorHora      int  // BOL-01: cota de boletos enviados por hora, por empresa (padrão 300)

	// Telegram pela Bot API oficial (CON-11). Sem token do bot da plataforma, só funcionam os bots próprios das empresas.
	TelegramBotToken       string // NITROUS_TELEGRAM_BOT_TOKEN: token do bot da plataforma (@BotFather); nunca vai para log
	TelegramWebhookSegredo string // NITROUS_TELEGRAM_WEBHOOK_SECRET: o Telegram o repete em X-Telegram-Bot-Api-Secret-Token (1 a 256 caracteres: letras, números, _ e -)
	TelegramAPIURL         string // NITROUS_TELEGRAM_API_URL: troca o endereço da Bot API (dev e testes; ignorado em produção)
	TelegramFalso          bool   // NITROUS_TELEGRAM_FALSO=1: monta o Telegram de mentira em /v1/teste/telegram e aponta o cliente para ele (nunca em produção)

	FiscalKey         string // base64 de 32 bytes: chave AES-GCM do certificado A1 e do CSC (vazio só vale fora de produção)
	NFSeSimulado      bool   // NFS-e pelo emissor simulado (sem Sefin, sem validade fiscal): testes, E2E e desenvolvimento sem certificado
	BancosAPISimulado bool   // bancos por API (F-20) em memória, sem rede: dev, CI e testes; recusado em produção
	BancoInterURL     string // endereço do Inter no lugar do oficial (dev e testes; ignorado em produção)
	BancoItauURL      string // idem para o Itaú (F-21)
	BancoC6URL        string // idem para o C6 (F-21)
	BancoBBURL        string // idem para o Banco do Brasil (CON-02)
	BancoBBPixURL     string // servidor Pix do Banco do Brasil (separado do da Cobrança)
	BancoSicoobURL    string // idem para o Sicoob (CON-02b)
	BancoBradescoURL  string // idem para o Bradesco (CON-02c)
	BancoSicrediURL   string // idem para o Sicredi (CON-02d)
	FiscalEmissor     string // "sefaz" (padrão: motor próprio) ou "simulado" (nada vai à SEFAZ; só testes e demonstração; recusado em produção)
	FiscalSchemas     string // opcional: pasta que sobrepõe o pacote oficial de XSD da NF-e embutido no binário (a validação é obrigatória antes de transmitir)
	FiscalQRVersao    string // trava do QR da NFC-e: vazio (padrão), "2" ou "3"
	FiscalXMLLint     string // caminho do xmllint; vazio = o do PATH
	FiscalPrazoCanc   int    // sobrescrita em horas do prazo de cancelamento (zero usa o padrão)
	DFeIntervaloMin   int    // minutos entre as rodadas da consulta automática das notas de compras (padrão 60; 0 desliga)
	// ROB-23: limites do banco, em segundos (0 desliga). Padrões: 60, 60 e 15.
	DBStatementTimeoutS int
	DBIdleTxTimeoutS    int
	DBLockTimeoutS      int
	ExportacaoTetoGB    int    // NITROUS_EXPORTACAO_TETO_GB: tamanho máximo do ZIP de exportação dos dados da empresa (EXP-01; padrão 1)
	ExportacaoGlobalGB  int    // NITROUS_EXPORTACAO_GLOBAL_GB: máximo de ZIP de exportação guardados somando as empresas (padrão 10)
	AcessoForcarCompat  bool   // NITROUS_ACESSO_FORCAR_COMPAT=true: o motor de acesso ignora acesso_config (modo sombra/ativo) e responde só pelas regras de hoje; só operação (permissoes-v2 §25.6)
	MetricasToken       string // PERM-31: token do /metrics (Prometheus/Alloy); vazio = o ponto de coleta responde 404
	AcessoLogExpurgoH   int    // horas entre as rodadas do expurgo por partição da trilha de acesso (PERM-27; padrão 0 = desligado até a plataforma decidir)
	AuditExpurgoH       int    // horas entre as rodadas do expurgo do audit_log (padrão 24; 0 desliga)

	GestaoClickURL         string // I-21: endereço da API oficial do GestãoClick (vazio = https://api.gestaoclick.com)
	GestaoClickIntervaloMs int    // I-21: intervalo mínimo entre requisições ao GestãoClick, em ms (0 = padrão de 350 ms; negativo = sem intervalo, só testes)
	// Mercado Livre (CV-03): credenciais do aplicativo do Nitrous no DevCenter. Vazios = o canal não liga. Os endereços só existem
	// para servidores falsos de teste e são recusados em produção.
	MLClientID     string
	MLClientSecret string
	MLAPIURL       string
	MLAuthURL      string
	// Mercado Pago (MP-01): aplicativo do Nitrous em «Suas integrações». Sem client id/secret só vale o token colado. A «assinatura
	// secreta» confere o x-signature dos avisos. Os endereços e o servidor falso só existem fora de produção.
	MPClientID      string
	MPClientSecret  string
	MPWebhookSecret string
	MPAPIURL        string
	MPAuthURL       string
	MPFalso         bool   // NITROUS_MP_FALSO=1: monta o Mercado Pago de mentira em /v1/teste/mp (dev, CI e E2E)
	MPFalsoEntrega  string // onde o falso entrega os avisos (endereço interno da API, no contêiner do E2E)
	// Cobrança das mensalidades do Nitrous pelo Asaas (SAAS-06). Vazia = desligada: sem webhook, sem rotina, sem contratar. A chave é da
	// plataforma e fica só no ambiente do servidor (docs/PRODUCAO.md).
	CobrancaModo      string // NITROUS_COBRANCA: vazio, «sandbox» ou «producao»
	AsaasChave        string // NITROUS_ASAAS_API_KEY: só em desenvolvimento e teste
	AsaasChaveArquivo string // NITROUS_ASAAS_API_KEY_ARQUIVO: arquivo com a chave, modo 0600
	AsaasTokenWebhook string // NITROUS_ASAAS_WEBHOOK_TOKEN: 32 a 255 caracteres, diferente da chave
	AsaasAPIURL       string // NITROUS_ASAAS_API_URL: só fora de produção
	AsaasFalso        bool   // NITROUS_ASAAS_FALSO=1: Asaas de mentira (dev, CI e E2E)
	CobrancaNFSe      string // NITROUS_COBRANCA_NFSE: vazio, «rascunho» ou «emitir» (CD-33)
	CobrancaEmissora  string // NITROUS_COBRANCA_EMISSORA: empresa e loja que emitem a nota da mensalidade
	// Melhor Envio (ME-01): aplicativo do Nitrous em «Gerenciar aplicativos» (um para produção e outro para o sandbox, cada um com o próprio
	// client id/secret). Vazios = o cartão da Central fica «aguardando credenciais». O endereço do sandbox é configurável; os do servidor
	// falso (API, autorização e NITROUS_ME_FALSO) só existem fora de produção.
	MEClientID            string
	MEClientSecret        string
	MESandboxClientID     string
	MESandboxClientSecret string
	MESandboxURL          string
	MEContato             string // e-mail técnico que o Melhor Envio exige no User-Agent
	MEAPIURL              string
	MEAuthURL             string
	MEFalso               bool // NITROUS_ME_FALSO=1: monta o Melhor Envio de mentira em /v1/teste/me (dev, CI e E2E)
	// Correios (CON-03a): cada empresa usa o próprio contrato (guardado cifrado na Central), então nada vem do ambiente além do servidor
	// falso de teste, que só existe fora de produção.
	CorreiosAPIURL string
	CorreiosFalso  bool // NITROUS_CORREIOS_FALSO=1: monta os Correios de mentira em /v1/teste/correios (dev, CI e E2E)
	// Jadlog (CON-03b): idem, cada empresa informa o token e o contrato na Central.
	JadlogAPIURL string
	JadlogFalso  bool // NITROUS_JADLOG_FALSO=1: monta a Jadlog de mentira em /v1/teste/jadlog (dev, CI e E2E)
	// Stone (CON-01): a chave é do lojista (cofre da Central), não do Nitrous. O endereço da API e o servidor falso só existem fora de produção.
	StoneAPIURL string
	StoneFalso  bool // NITROUS_STONE_FALSO=1: monta a Stone de mentira em /v1/teste/stone (dev, CI e E2E)

	// E-mails pela conta Gmail/Outlook da empresa (CON-09): aplicativos do Nitrous no Google Cloud e no Azure (docs/modulos/email-oauth.md).
	// Sem client id/secret o cartão do provedor fica «em preparo». Os endereços e o falso só valem fora de produção.
	GoogleOAuthClientID     string
	GoogleOAuthClientSecret string
	MSOAuthClientID         string
	MSOAuthClientSecret     string
	MSOAuthTenant           string // padrão «common» (contas pessoais e de qualquer organização)
	EmailOAuthURL           string // NITROUS_EMAIL_OAUTH_URL: base do servidor falso (/google e /ms)
	EmailOAuthAuthURL       string // NITROUS_EMAIL_OAUTH_AUTH_URL: a mesma base como o navegador a alcança (vazio = EmailOAuthURL)
	EmailOAuthFalso         bool   // NITROUS_EMAIL_OAUTH_FALSO=1: monta o Google e a Microsoft de mentira em /v1/teste/email-oauth (dev, CI e E2E)
	// Shopee (CV-07): aplicativo do Nitrous na Open Platform. Vazios = o canal não liga. Os endereços (API e autorização) só existem
	// para a Shopee falsa de teste e são recusados em produção; a URL do push pode ser informada em qualquer ambiente.
	ShopeePartnerID  string
	ShopeePartnerKey string
	ShopeePushKey    string
	ShopeePushURL    string
	ShopeeAPIURL     string
	ShopeeAuthURL    string
	// Nuvemshop (CON-04): aplicativo do Nitrous no painel de parceiros. Vazios = o canal não liga. Os endereços (API, site e token) só
	// existem para a Nuvemshop falsa de teste e são recusados em produção; a URL dos avisos pode ser informada em qualquer ambiente.
	NuvemshopAppID        string
	NuvemshopClientSecret string
	NuvemshopAvisosURL    string
	NuvemshopAPIURL       string
	NuvemshopSiteURL      string
	NuvemshopTokenURL     string
	// Shopify (CON-04b): aplicativo do Nitrous no painel de parceiros da Shopify. Vazios = o canal não liga. BaseURL e SiteURL só existem
	// para a Shopify falsa de teste e são recusados em produção; a URL dos avisos pode ser informada em qualquer ambiente.
	ShopifyClientID     string
	ShopifyClientSecret string
	ShopifyAvisosURL    string
	ShopifyBaseURL      string
	ShopifySiteURL      string
	// Tray (CON-04c): aplicativo do Nitrous na Tray (partners.tray.com.br). Vazios = o canal não liga. A Tray não assina os avisos: a chave
	// em TrayAvisosSegredo (mínimo de 32 caracteres) vai na URL cadastrada na Tray e é a prova de origem. BaseURL e SiteURL só existem para a
	// Tray falsa de teste e são recusados em produção.
	TrayConsumerKey    string
	TrayConsumerSecret string
	TrayAvisosSegredo  string
	TrayAppCode        string
	TrayBaseURL        string
	TraySiteURL        string
	// Magalu (CON-05): aplicativo do Nitrous na Magalu Open API (ID Magalu). Vazios = o canal não liga («aguardando credenciais»).
	// Os três endereços só existem para o Magalu falso de teste e são recusados em produção.
	MagaluClientID      string
	MagaluClientSecret  string
	MagaluWebhookSecret string
	MagaluAPIURL        string
	MagaluAuthURL       string
	MagaluTokenURL      string
	// Amazon (CON-05b): aplicativo do Nitrous no SP-API (application_id da solução e client id/secret do Login with Amazon). Vazios = o
	// canal não liga. AmazonRascunho liga version=beta na URL de consentimento (aplicativo ainda em rascunho). Os três endereços só
	// existem para a Amazon falsa de teste e são recusados em produção.
	AmazonAppID        string
	AmazonClientID     string
	AmazonClientSecret string
	AmazonRascunho     bool
	AmazonAPIURL       string
	AmazonAuthURL      string
	AmazonTokenURL     string

	// Proteção contra força bruta (em memória, uma instância só). Zero = padrão.
	LimiteLoginEmail  int // tentativas de login sem acerto por e-mail em 15 minutos (padrão 10)
	LimiteIPPorMin    int // requisições por IP e por minuto em login, cadastro, /oauth/token e /publico/* (padrão 30)
	Argon2Simultaneas int // hashes Argon2id ao mesmo tempo; os demais esperam (padrão 4)

	// WhatsApp por uma Evolution API própria (WA-01): códigos de verificação, recuperação de senha e segundo fator. É uma
	// conexão da PLATAFORMA (um número só, do dono do produto, para todas as empresas), por isso fica no ambiente e não numa
	// tabela. Vazio = WhatsApp desligado (os códigos seguem por e-mail).
	WhatsAppProvedor       string   // NITROUS_WHATSAPP_PROVEDOR: "evolution" ou "simulado" (o simulado é recusado em produção)
	WhatsAppEvolutionURL   string   // NITROUS_WHATSAPP_EVOLUTION_URL: endereço interno da Evolution (ex.: http://nitrous-evolution:8080)
	WhatsAppEvolutionKey   string   // NITROUS_WHATSAPP_EVOLUTION_KEY: chave global da Evolution; nunca é registrada em log
	WhatsAppInstancia      string   // NITROUS_WHATSAPP_INSTANCIA: nome da instância na Evolution (padrão nitrous)
	AdminProdutoEmails     []string // NITROUS_ADMIN_PRODUTO_EMAILS: e-mails (separados por vírgula) de quem administra a plataforma
	WhatsAppLimiteEmpresa  int      // NITROUS_WHATSAPP_LIMITE_EMPRESA_DIA: WhatsApp por empresa em 24 h (padrão 50)
	WhatsAppLimiteGlobal   int      // NITROUS_WHATSAPP_LIMITE_GLOBAL_DIA: WhatsApp da plataforma inteira em 24 h (padrão 500)
	WhatsAppLimiteIPHora   int      // NITROUS_WHATSAPP_LIMITE_IP_HORA: pedidos de WhatsApp sem sessão por IP em 1 hora (padrão 20)
	WhatsAppCarenciaTrocaH int      // NITROUS_WHATSAPP_CARENCIA_TROCA_HORAS: horas depois de trocar o número até ele valer para recuperar a senha (padrão 24)
	// WA-02: o Assistente pelo WhatsApp. Sem o segredo o atendente fica desligado (a rota do webhook responde 404).
	WhatsAppCodigosRetencaoDias int    // WA-03: NITROUS_WHATSAPP_CODIGOS_RETENCAO_DIAS: dias que os códigos e os registros de envio ficam guardados (padrão 30, aprovado pelo Rafael em 02/12/2026; mínimo 2; 0 desliga o expurgo)
	WhatsAppQuedaJanelaMin      int    // WA-03: NITROUS_WHATSAPP_QUEDA_JANELA_MIN: minutos em que uma nova queda do número não gera outro aviso (oscilação; padrão 10; 0 avisa toda queda, só o E2E usa)
	EntradaXMLSegredoArquivo    string // NITROUS_ENTRADA_XML_SEGREDO_ARQUIVO: arquivo (modo 0600) com o segredo HMAC (mín. 32 caracteres) do Worker de e-mail (CON-10); vazio = rota desligada
	EntradaXMLSegredo           string // NITROUS_ENTRADA_XML_SEGREDO: só dev, teste e CI (em prod é recusado): o mesmo segredo, direto no ambiente
	EntradaXMLDominio           string // NITROUS_ENTRADA_XML_DOMINIO: domínio dos endereços xml-<código>@... (padrão entrada.nitrouserp.com)
	WhatsAppWebhookSegredo      string // NITROUS_WHATSAPP_WEBHOOK_SEGREDO: segredo (mín. 32 caracteres) que a Evolution envia em Authorization: Bearer
	// WhatsApp OFICIAL (Meta, Cloud API): segundo transporte do WhatsApp, ligado por empresa na Central de integrações. Em produção só liga com
	// NITROUS_WHATSAPP_OFICIAL=1 e o endereço padrão é graph.facebook.com; fora dela só liga com o falso (NITROUS_WHATSAPP_GRAPH_FALSO=1) ou com
	// NITROUS_WHATSAPP_GRAPH_URL apontando para um servidor de teste, e nunca para graph.facebook.com (nenhum teste envia mensagem de verdade).
	WhatsAppOficial    bool   // NITROUS_WHATSAPP_OFICIAL: liga o transporte oficial em produção (desligado por padrão)
	WhatsAppGraphURL   string // NITROUS_WHATSAPP_GRAPH_URL: endereço da Graph API (em produção, padrão https://graph.facebook.com)
	WhatsAppGraphFalso bool   // NITROUS_WHATSAPP_GRAPH_FALSO=1: monta a Graph API de mentira em /v1/teste/whatsapp-graph (dev, CI e E2E)
	WhatsAppWebhookURL string // NITROUS_WHATSAPP_WEBHOOK_URL: endereço que a Evolution chama (ex.: http://nitrous-api:8080/v1/publico/whatsapp/evolution)

	// MEL-03: «ideia: …» / «bug: …» do dono pelo WhatsApp vira issue no GitHub. Sem o token o dono recebe «configuração pendente».
	GitHubIssuesToken string // NITROUS_GITHUB_ISSUES_TOKEN: token fino com Issues read/write SÓ nesse repositório; nunca registrado em log
	GitHubIssuesRepo  string // NITROUS_GITHUB_ISSUES_REPO: dono/repositório (padrão rfl-cg/nitrous-erp)
	GitHubAPIURL      string // NITROUS_GITHUB_API_URL: só para testes (padrão https://api.github.com)

	LimiteEsqueciEmail int // pedidos de "esqueci a senha" por e-mail em 1 hora (padrão 5)

	// EMP-01: proteção do cadastro público (o cadastro segue aberto). Zero = padrão.
	LimiteCadastroIPHora int // cadastros e reenvios de código por IP em 1 hora (padrão 20)
	LimiteCadastroEmail  int // cadastros por e-mail em 1 hora (padrão 5)
	LimiteCadastroCNPJ   int // cadastros por CNPJ em 1 hora (padrão 3)
	// Cloudflare Turnstile: com os dois preenchidos o cadastro exige o desafio; vazios, a conferência fica desligada.
	TurnstileSiteKey string // NITROUS_TURNSTILE_SITE_KEY: chave pública (vai para a tela e para a CSP)
	TurnstileSecret  string // NITROUS_TURNSTILE_SECRET: segredo da conferência no servidor; nunca vai para log nem para a tela

	Console Console // CD-00..CD-07: console do dono da plataforma
}

// Console é a configuração do console do dono (docs/modulos/console-dono.md). Tudo é opcional: sem NITROUS_ADMIN_PRODUTO_EMAILS ninguém
// é dono e as rotas /v1/plataforma respondem 404 para todos.
type Console struct {
	CFAccessTeam string // NITROUS_CONSOLE_CF_ACCESS_TEAM (ex.: meutime.cloudflareaccess.com) e AUD abaixo: a API confere o Cf-Access-Jwt-Assertion nas rotas do console; vazio = não confere (dev e testes)
	CFAccessAUD  string // NITROUS_CONSOLE_CF_ACCESS_AUD: «Application Audience (AUD) Tag» da aplicação no Cloudflare Access
	Host         string // NITROUS_CONSOLE_HOST (ex.: console.nitrouserp.com): o console só existe neste host; vazio = qualquer host (dev e testes)
	Dir          string // NITROUS_CONSOLE_DIR: build do app do console (apps/console/dist); vazio = a API não serve o console
	SessaoHoras  int    // NITROUS_CONSOLE_SESSAO_HORAS: duração máxima da sessão no console, contada do login (padrão 8; mínimo 1)
	Equipe       bool   // NITROUS_CONSOLE_EQUIPE=1 libera a equipe do console (CD-44); vazio = só o dono, como sempre
	ProcDir      string // NITROUS_CONSOLE_PROC_DIR: /proc do host montado só para leitura (ex.: /host/proc); vazio = VPS «indisponível»
	DiscoPath    string // NITROUS_CONSOLE_DISCO_PATH: ponto de montagem medido (padrão /)
	DockerURL    string // NITROUS_CONSOLE_DOCKER_URL: docker-socket-proxy só leitura (ex.: http://nitrous-docker-proxy:2375); vazio = contêineres «indisponíveis»
	// BloqueioIPDesligado: NITROUS_BLOQUEIO_IP_DESLIGADO=1 desativa o bloqueio de endereços do console, mesmo com endereços gravados (CD-45).
	BloqueioIPDesligado bool
	BackupDir           string // NITROUS_CONSOLE_BACKUP_DIR: pasta dos backups locais, montada só para leitura (ex.: /backups)
	SentryToken         string // NITROUS_SENTRY_API_TOKEN: token de leitura da API do Sentry (escopo project:read e event:read); vazio = «não configurado»
	SentryOrg           string // NITROUS_SENTRY_ORG
	SentryProj          string // NITROUS_SENTRY_PROJECT: um ou mais projetos, separados por vírgula
	SentryURL           string // NITROUS_SENTRY_API_URL (padrão https://sentry.io; região UE: https://de.sentry.io; nos testes, um servidor falso)
	StatusURL           string // NITROUS_STATUS_URL: endereço público da página de status (CD-19), ex.: https://status.nitrouserp.com/status; vazio = <NITROUS_APP_URL>/status
	BrevoCota           int    // NITROUS_BREVO_COTA_DIARIA: e-mails por dia do plano da Brevo (padrão 300, o plano gratuito)

	// Telas de desenvolvimento do console. Tudo vazio = «não configurado». Os tokens nunca entram em log, resposta nem tela.
	GitHubReadToken string   // NITROUS_GITHUB_READ_TOKEN: token fino de leitura (Contents, Pull requests, Actions) do repositório
	GitHubCIRepos   []string // NITROUS_GITHUB_CI_REPOS: repositórios de teste (dono/repositório), separados por vírgula
	GitHubCIToken   string   // NITROUS_GITHUB_CI_TOKEN: Actions read/write só nos repositórios de teste (repetir o que falhou)
	GitHubPlacar    string   // NITROUS_GITHUB_PLACAR: «ramo:caminho» do JSON do placar dos lotes
	BackupGitHubDir string   // NITROUS_CONSOLE_BACKUP_GITHUB_DIR: pasta da cópia de segurança do GitHub, montada só para leitura
	PedidosDir      string   // NITROUS_CONSOLE_PEDIDOS_DIR: pasta dos pedidos de backup e de teste de restauração (CD-29); vazio = desligado
	DNS             bool     // NITROUS_CONSOLE_DNS: liga a conferência de DNS, e-mail e registro do domínio (CD-30)
	Dominio         string   // NITROUS_CONSOLE_DOMINIO: o domínio conferido, sem «https://»
	DKIMSeletores   []string // NITROUS_CONSOLE_DKIM_SELETORES: seletores DKIM conferidos (padrão brevo1,brevo2,mail)
	Versoes         bool     // NITROUS_CONSOLE_VERSOES: liga a conferência diária de versões novas nos registros públicos
	GitHubRepo      string   // cópia de NITROUS_GITHUB_ISSUES_REPO (o repositório principal)
	// cópia de NITROUS_GITHUB_ISSUES_TOKEN (abrir issues pelo console); nunca entra em log, resposta nem tela
	GitHubIssuesToken string
	GitHubAPIURL      string // cópia de NITROUS_GITHUB_API_URL (só para testes)
}

// Padrões da proteção contra força bruta.
const (
	LimiteLoginEmailPadrao = 10
	LimiteIPPorMinPadrao   = 30

	LimiteCadastroIPHoraPadrao = 20
	LimiteCadastroEmailPadrao  = 5
	LimiteCadastroCNPJPadrao   = 3
	Argon2SimultaneasPadrao    = 4
)

// DFeIntervaloMinPadrao: a SEFAZ só atende uma consulta por hora quando não há documento novo (cStat 137).
const DFeIntervaloMinPadrao = 60

// jwtSecretDev é o valor padrão de desenvolvimento (público no repositório): jamais vale em produção.
const jwtSecretDev = "dev-secret-troque-em-producao-0123456789"

// LoadDe é o Load lendo as variáveis de busca em vez do ambiente do processo (o conferir-config usa).
func LoadDe(busca func(string) string) Config { return loadCom(busca) }

// Load lê a configuração do ambiente do processo.
func Load() Config { return loadCom(os.Getenv) }

func loadCom(busca func(string) string) Config {
	get := func(k, def string) string {
		if v := strings.TrimSpace(busca(k)); v != "" {
			return v
		}
		return def
	}
	getInt := func(k string, def int) int {
		if n, err := strconv.Atoi(get(k, "")); err == nil && n > 0 {
			return n
		}
		return def
	}
	getIntOuZero := func(k string, def int) int {
		if n, err := strconv.Atoi(get(k, "")); err == nil && n >= 0 {
			return n
		}
		return def
	}

	c := Config{
		TrustedProxies:       get("NITROUS_TRUSTED_PROXIES", ""),
		Env:                  get("NITROUS_ENV", "dev"),
		HTTPAddr:             get("NITROUS_HTTP_ADDR", ":8080"),
		DatabaseURL:          get("NITROUS_DATABASE_URL", "postgres://nitrous_app:nitrous_app@localhost:5433/nitrous?sslmode=disable"),
		DatabaseAdminURL:     get("NITROUS_DATABASE_ADMIN_URL", "postgres://nitrous:nitrous@localhost:5433/nitrous?sslmode=disable"),
		DatabaseSysURL:       get("NITROUS_DATABASE_SYS_URL", "postgres://nitrous_sys:nitrous_sys@localhost:5433/nitrous?sslmode=disable"),
		JWTSecret:            get("NITROUS_JWT_SECRET", jwtSecretDev),
		JWTCompatMin:         getIntOuZero("NITROUS_JWT_COMPAT_MIN", 20),
		UploadDir:            get("NITROUS_UPLOAD_DIR", "./data/uploads"),
		StorageDriver:        strings.ToLower(get("NITROUS_STORAGE_DRIVER", "disk")),
		S3Endpoint:           get("NITROUS_S3_ENDPOINT", ""),
		S3Bucket:             get("NITROUS_S3_BUCKET", ""),
		S3Regiao:             get("NITROUS_S3_REGION", ""),
		S3Prefixo:            get("NITROUS_S3_PREFIX", ""),
		S3CredenciaisArquivo: get("NITROUS_S3_CREDENCIAIS_FILE", ""),
		S3PermitirLocal:      ligado(get("NITROUS_S3_PERMITIR_LOCAL", "")),
		WebDir:               get("NITROUS_WEB_DIR", ""),
		ConsultasFake:        ligado(get("NITROUS_CONSULTAS_FAKE", "")),
		STTProvedor:          strings.ToLower(strings.TrimSpace(get("NITROUS_STT_PROVEDOR", ""))),
		STTURL:               get("NITROUS_STT_URL", ""),
		STTChave:             get("NITROUS_STT_CHAVE", ""),
		STTModelo:            get("NITROUS_STT_MODELO", ""),
		STTCustoSegMicro:     int64(getInt("NITROUS_STT_CUSTO_SEG_MICRO", 0)),
		MapasFake:            ligado(get("NITROUS_MAPAS_FAKE", "")),
		VapidPublic:          get("NITROUS_VAPID_PUBLIC", ""),
		VapidPrivate:         get("NITROUS_VAPID_PRIVATE", ""),
		VapidSubject:         get("NITROUS_VAPID_SUBJECT", ""),
		PushHosts:            get("NITROUS_PUSH_HOSTS", ""),
		PushFalso:            ligado(get("NITROUS_PUSH_FALSO", "")),
		NominatimURL:         get("NITROUS_NOMINATIM_URL", ""),
		OSRMURL:              get("NITROUS_OSRM_URL", ""),
		TilesURL:             get("NITROUS_TILES_URL", ""),
		Roteador:             strings.ToLower(strings.TrimSpace(get("NITROUS_ROTEADOR", ""))),
		Geocodificador:       strings.ToLower(strings.TrimSpace(get("NITROUS_GEOCODER", ""))),
		ValhallaURL:          get("NITROUS_VALHALLA_URL", ""),
		PhotonURL:            get("NITROUS_PHOTON_URL", ""),
		PMTilesURL:           strings.TrimSpace(get("NITROUS_PMTILES_URL", "")),
		MapasUserAgent:       get("NITROUS_MAPAS_USER_AGENT", ""),
		PublicURL:            get("NITROUS_PUBLIC_API_URL", "http://localhost:8080"),
		AppURL:               get("NITROUS_APP_URL", "http://localhost:5173"),

		SMTPAddr:                get("NITROUS_SMTP_ADDR", ""),
		SMTPFrom:                get("NITROUS_SMTP_FROM", "Nitrous ERP <nao-responda@nitrous.local>"),
		SMTPUser:                get("NITROUS_SMTP_USER", ""),
		SMTPPass:                get("NITROUS_SMTP_PASS", ""),
		SMTPReplyTo:             get("NITROUS_SMTP_REPLY_TO", ""),
		SMTPMessageIDDomain:     get("NITROUS_SMTP_MESSAGE_ID_DOMAIN", ""),
		SMTPStartTLS:            ligado(get("NITROUS_SMTP_STARTTLS", "")),
		SMTPBrevoWebhookSecret:  get("NITROUS_SMTP_BREVO_WEBHOOK_SECRET", ""),
		SMTPBrevoAPIKey:         get("NITROUS_SMTP_BREVO_API_KEY", ""),
		MarketingMailpit:        ligado(get("NITROUS_MARKETING_MAILPIT", "")),
		FidelidadeAvisoFila:     ligado(get("NITROUS_FIDELIDADE_AVISO_FILA", "")),
		RotasTeste:              ligado(get("NITROUS_ROTAS_TESTE", "")),
		MensageriaSituacao:      ligado(get("NITROUS_MENSAGERIA_SITUACAO", "")),
		MensageriaEnvioReal:     ligado(get("NITROUS_MENSAGERIA_ENVIO_REAL", "")),
		MensageriaMaxInstancias: getInt("NITROUS_MENSAGERIA_MAX_INSTANCIAS", 20),
		TelegramBotToken:        get("NITROUS_TELEGRAM_BOT_TOKEN", ""),
		TelegramWebhookSegredo:  get("NITROUS_TELEGRAM_WEBHOOK_SECRET", ""),
		TelegramAPIURL:          strings.TrimRight(get("NITROUS_TELEGRAM_API_URL", ""), "/"),
		TelegramFalso:           ligado(get("NITROUS_TELEGRAM_FALSO", "")),
		BoletoEnvioPorHora:      getInt("NITROUS_BOLETO_ENVIO_POR_HORA", 300),

		FiscalKey:            get("NITROUS_FISCAL_KEY", ""),
		FiscalKeyID:          getIntOuZero("NITROUS_FISCAL_KEY_ID", 0),
		FiscalKeysAnteriores: get("NITROUS_FISCAL_KEYS_ANTERIORES", ""),
		AssinaturaLegada:     get("NITROUS_ASSINATURA_LEGADA", "1") != "0",
		MCPModoPadrao:        get("NITROUS_MCP_MODO_PADRAO", ""),
		NFSeSimulado:         get("NITROUS_NFSE_SIMULADO", "") == "1",
		FiscalEmissor:        get("NITROUS_FISCAL_EMISSOR", "sefaz"),
		BancosAPISimulado:    get("NITROUS_BANCOS_API_SIMULADO", "") == "1",
		BancoInterURL:        get("NITROUS_BANCO_INTER_URL", ""),
		BancoItauURL:         get("NITROUS_BANCO_ITAU_URL", ""),
		BancoC6URL:           get("NITROUS_BANCO_C6_URL", ""),
		BancoBBURL:           get("NITROUS_BANCO_BB_URL", ""),
		BancoBBPixURL:        get("NITROUS_BANCO_BB_PIX_URL", ""),
		BancoSicoobURL:       get("NITROUS_BANCO_SICOOB_URL", ""),
		BancoBradescoURL:     get("NITROUS_BANCO_BRADESCO_URL", ""),
		BancoSicrediURL:      get("NITROUS_BANCO_SICREDI_URL", ""),
		FiscalSchemas:        get("NITROUS_FISCAL_SCHEMAS_DIR", ""),
		FiscalQRVersao:       get("NITROUS_FISCAL_NFCE_QR_VERSAO", ""),
		FiscalXMLLint:        get("NITROUS_FISCAL_XMLLINT", ""),
		FiscalPrazoCanc:      getInt("NITROUS_FISCAL_PRAZO_CANCELAMENTO_H", 0),
		DFeIntervaloMin:      getIntOuZero("NITROUS_DFE_INTERVALO_MIN", DFeIntervaloMinPadrao),
		ExportacaoTetoGB:     getInt("NITROUS_EXPORTACAO_TETO_GB", 1),
		ExportacaoGlobalGB:   getInt("NITROUS_EXPORTACAO_GLOBAL_GB", 10),
		AuditExpurgoH:        getIntOuZero("NITROUS_AUDIT_EXPURGO_HORAS", 24),
		MetricasToken:        get("NITROUS_METRICAS_TOKEN", ""),
		AcessoLogExpurgoH:    getIntOuZero("NITROUS_ACESSO_LOG_EXPURGO_HORAS", 0),
		AcessoForcarCompat:   ligado(get("NITROUS_ACESSO_FORCAR_COMPAT", "")),
		DBStatementTimeoutS:  getIntOuZero("NITROUS_DB_STATEMENT_TIMEOUT", 60),
		DBIdleTxTimeoutS:     getIntOuZero("NITROUS_DB_IDLE_TX_TIMEOUT", 60),
		DBLockTimeoutS:       getIntOuZero("NITROUS_DB_LOCK_TIMEOUT", 15),

		GestaoClickURL:          get("NITROUS_GESTAOCLICK_URL", ""),
		GestaoClickIntervaloMs:  getIntOuZero("NITROUS_GESTAOCLICK_INTERVALO_MS", 0),
		MLClientID:              get("NITROUS_ML_CLIENT_ID", ""),
		MLClientSecret:          get("NITROUS_ML_CLIENT_SECRET", ""),
		MLAPIURL:                get("NITROUS_ML_API_URL", ""),
		MLAuthURL:               get("NITROUS_ML_AUTH_URL", ""),
		MPClientID:              get("NITROUS_MP_CLIENT_ID", ""),
		MPClientSecret:          get("NITROUS_MP_CLIENT_SECRET", ""),
		MPWebhookSecret:         get("NITROUS_MP_WEBHOOK_SECRET", ""),
		MPAPIURL:                get("NITROUS_MP_API_URL", ""),
		MPAuthURL:               get("NITROUS_MP_AUTH_URL", ""),
		MPFalso:                 ligado(get("NITROUS_MP_FALSO", "")),
		MPFalsoEntrega:          get("NITROUS_MP_FALSO_ENTREGA", ""),
		CobrancaModo:            strings.ToLower(strings.TrimSpace(get("NITROUS_COBRANCA", ""))),
		AsaasChave:              strings.TrimSpace(get("NITROUS_ASAAS_API_KEY", "")),
		AsaasChaveArquivo:       strings.TrimSpace(get("NITROUS_ASAAS_API_KEY_ARQUIVO", "")),
		AsaasTokenWebhook:       get("NITROUS_ASAAS_WEBHOOK_TOKEN", ""),
		AsaasAPIURL:             strings.TrimRight(strings.TrimSpace(get("NITROUS_ASAAS_API_URL", "")), "/"),
		AsaasFalso:              ligado(get("NITROUS_ASAAS_FALSO", "")),
		CobrancaNFSe:            strings.ToLower(strings.TrimSpace(get("NITROUS_COBRANCA_NFSE", ""))),
		CobrancaEmissora:        strings.TrimSpace(get("NITROUS_COBRANCA_EMISSORA", "")),
		MEClientID:              get("NITROUS_ME_CLIENT_ID", ""),
		MEClientSecret:          get("NITROUS_ME_CLIENT_SECRET", ""),
		MESandboxClientID:       get("NITROUS_ME_SANDBOX_CLIENT_ID", ""),
		MESandboxClientSecret:   get("NITROUS_ME_SANDBOX_CLIENT_SECRET", ""),
		MESandboxURL:            get("NITROUS_ME_SANDBOX_URL", ""),
		MEContato:               get("NITROUS_ME_CONTATO_EMAIL", ""),
		MEAPIURL:                get("NITROUS_ME_API_URL", ""),
		MEAuthURL:               get("NITROUS_ME_AUTH_URL", ""),
		MEFalso:                 ligado(get("NITROUS_ME_FALSO", "")),
		CorreiosAPIURL:          get("NITROUS_CORREIOS_API_URL", ""),
		CorreiosFalso:           ligado(get("NITROUS_CORREIOS_FALSO", "")),
		JadlogAPIURL:            get("NITROUS_JADLOG_API_URL", ""),
		JadlogFalso:             ligado(get("NITROUS_JADLOG_FALSO", "")),
		StoneAPIURL:             get("NITROUS_STONE_API_URL", ""),
		StoneFalso:              ligado(get("NITROUS_STONE_FALSO", "")),
		ShopeePartnerID:         get("NITROUS_SHOPEE_PARTNER_ID", ""),
		ShopeePartnerKey:        get("NITROUS_SHOPEE_PARTNER_KEY", ""),
		ShopeePushKey:           get("NITROUS_SHOPEE_PUSH_KEY", ""),
		ShopeePushURL:           get("NITROUS_SHOPEE_PUSH_URL", ""),
		ShopeeAPIURL:            get("NITROUS_SHOPEE_API_URL", ""),
		ShopeeAuthURL:           get("NITROUS_SHOPEE_AUTH_URL", ""),
		MagaluClientID:          get("NITROUS_MAGALU_CLIENT_ID", ""),
		MagaluClientSecret:      get("NITROUS_MAGALU_CLIENT_SECRET", ""),
		MagaluWebhookSecret:     get("NITROUS_MAGALU_WEBHOOK_SECRET", ""),
		MagaluAPIURL:            get("NITROUS_MAGALU_API_URL", ""),
		MagaluAuthURL:           get("NITROUS_MAGALU_AUTH_URL", ""),
		MagaluTokenURL:          get("NITROUS_MAGALU_TOKEN_URL", ""),
		AmazonAppID:             get("NITROUS_AMAZON_APP_ID", ""),
		AmazonClientID:          get("NITROUS_AMAZON_CLIENT_ID", ""),
		AmazonClientSecret:      get("NITROUS_AMAZON_CLIENT_SECRET", ""),
		AmazonRascunho:          ligado(get("NITROUS_AMAZON_APP_RASCUNHO", "")),
		AmazonAPIURL:            get("NITROUS_AMAZON_API_URL", ""),
		AmazonAuthURL:           get("NITROUS_AMAZON_AUTH_URL", ""),
		AmazonTokenURL:          get("NITROUS_AMAZON_TOKEN_URL", ""),
		NuvemshopAppID:          get("NITROUS_NUVEMSHOP_APP_ID", ""),
		NuvemshopClientSecret:   get("NITROUS_NUVEMSHOP_CLIENT_SECRET", ""),
		NuvemshopAvisosURL:      get("NITROUS_NUVEMSHOP_AVISOS_URL", ""),
		NuvemshopAPIURL:         get("NITROUS_NUVEMSHOP_API_URL", ""),
		NuvemshopSiteURL:        get("NITROUS_NUVEMSHOP_SITE_URL", ""),
		NuvemshopTokenURL:       get("NITROUS_NUVEMSHOP_TOKEN_URL", ""),
		ShopifyClientID:         get("NITROUS_SHOPIFY_CLIENT_ID", ""),
		ShopifyClientSecret:     get("NITROUS_SHOPIFY_CLIENT_SECRET", ""),
		ShopifyAvisosURL:        get("NITROUS_SHOPIFY_AVISOS_URL", ""),
		ShopifyBaseURL:          get("NITROUS_SHOPIFY_BASE_URL", ""),
		ShopifySiteURL:          get("NITROUS_SHOPIFY_SITE_URL", ""),
		TrayConsumerKey:         get("NITROUS_TRAY_CONSUMER_KEY", ""),
		TrayConsumerSecret:      get("NITROUS_TRAY_CONSUMER_SECRET", ""),
		TrayAvisosSegredo:       get("NITROUS_TRAY_AVISOS_SEGREDO", ""),
		TrayAppCode:             get("NITROUS_TRAY_APP_CODE", ""),
		TrayBaseURL:             get("NITROUS_TRAY_BASE_URL", ""),
		TraySiteURL:             get("NITROUS_TRAY_SITE_URL", ""),
		GoogleOAuthClientID:     get("NITROUS_GOOGLE_OAUTH_CLIENT_ID", ""),
		GoogleOAuthClientSecret: get("NITROUS_GOOGLE_OAUTH_CLIENT_SECRET", ""),
		MSOAuthClientID:         get("NITROUS_MS_OAUTH_CLIENT_ID", ""),
		MSOAuthClientSecret:     get("NITROUS_MS_OAUTH_CLIENT_SECRET", ""),
		MSOAuthTenant:           get("NITROUS_MS_OAUTH_TENANT", ""),
		EmailOAuthURL:           get("NITROUS_EMAIL_OAUTH_URL", ""),
		EmailOAuthAuthURL:       get("NITROUS_EMAIL_OAUTH_AUTH_URL", ""),
		EmailOAuthFalso:         ligado(get("NITROUS_EMAIL_OAUTH_FALSO", "")),

		LimiteLoginEmail:  getInt("NITROUS_LIMITE_LOGIN_EMAIL", LimiteLoginEmailPadrao),
		LimiteIPPorMin:    getInt("NITROUS_LIMITE_IP_POR_MIN", LimiteIPPorMinPadrao),
		Argon2Simultaneas: getInt("NITROUS_ARGON2_SIMULTANEAS", Argon2SimultaneasPadrao),

		WhatsAppProvedor:            strings.ToLower(get("NITROUS_WHATSAPP_PROVEDOR", "")),
		WhatsAppEvolutionURL:        strings.TrimRight(get("NITROUS_WHATSAPP_EVOLUTION_URL", ""), "/"),
		WhatsAppEvolutionKey:        get("NITROUS_WHATSAPP_EVOLUTION_KEY", ""),
		WhatsAppInstancia:           get("NITROUS_WHATSAPP_INSTANCIA", "nitrous"),
		AdminProdutoEmails:          listaEmails(get("NITROUS_ADMIN_PRODUTO_EMAILS", "")),
		WhatsAppLimiteEmpresa:       getInt("NITROUS_WHATSAPP_LIMITE_EMPRESA_DIA", 50),
		WhatsAppLimiteGlobal:        getInt("NITROUS_WHATSAPP_LIMITE_GLOBAL_DIA", 500),
		WhatsAppLimiteIPHora:        getInt("NITROUS_WHATSAPP_LIMITE_IP_HORA", 20),
		WhatsAppCarenciaTrocaH:      getIntOuZero("NITROUS_WHATSAPP_CARENCIA_TROCA_HORAS", 24),
		WhatsAppWebhookSegredo:      get("NITROUS_WHATSAPP_WEBHOOK_SEGREDO", ""),
		WhatsAppCodigosRetencaoDias: getIntOuZero("NITROUS_WHATSAPP_CODIGOS_RETENCAO_DIAS", 30),
		WhatsAppQuedaJanelaMin:      getIntOuZero("NITROUS_WHATSAPP_QUEDA_JANELA_MIN", 10),
		GitHubIssuesToken:           get("NITROUS_GITHUB_ISSUES_TOKEN", ""),
		GitHubIssuesRepo:            get("NITROUS_GITHUB_ISSUES_REPO", "rfl-cg/nitrous-erp"),
		GitHubAPIURL:                get("NITROUS_GITHUB_API_URL", ""),
		WhatsAppWebhookURL:          strings.TrimSpace(get("NITROUS_WHATSAPP_WEBHOOK_URL", "")),
		WhatsAppOficial:             ligado(get("NITROUS_WHATSAPP_OFICIAL", "")),
		WhatsAppGraphURL:            strings.TrimRight(strings.TrimSpace(get("NITROUS_WHATSAPP_GRAPH_URL", "")), "/"),
		WhatsAppGraphFalso:          ligado(get("NITROUS_WHATSAPP_GRAPH_FALSO", "")),
		EntradaXMLSegredoArquivo:    strings.TrimSpace(get("NITROUS_ENTRADA_XML_SEGREDO_ARQUIVO", "")),
		EntradaXMLSegredo:           get("NITROUS_ENTRADA_XML_SEGREDO", ""),
		EntradaXMLDominio:           strings.ToLower(strings.TrimSpace(get("NITROUS_ENTRADA_XML_DOMINIO", "entrada.nitrouserp.com"))),

		LimiteEsqueciEmail: getInt("NITROUS_LIMITE_ESQUECI_EMAIL", 5),

		LimiteCadastroIPHora: getInt("NITROUS_LIMITE_CADASTRO_IP_HORA", LimiteCadastroIPHoraPadrao),
		LimiteCadastroEmail:  getInt("NITROUS_LIMITE_CADASTRO_EMAIL", LimiteCadastroEmailPadrao),
		LimiteCadastroCNPJ:   getInt("NITROUS_LIMITE_CADASTRO_CNPJ", LimiteCadastroCNPJPadrao),
		TurnstileSiteKey:     strings.TrimSpace(get("NITROUS_TURNSTILE_SITE_KEY", "")),
		TurnstileSecret:      strings.TrimSpace(get("NITROUS_TURNSTILE_SECRET", "")),
	}
	c.Console = Console{
		CFAccessTeam:        get("NITROUS_CONSOLE_CF_ACCESS_TEAM", ""),
		CFAccessAUD:         get("NITROUS_CONSOLE_CF_ACCESS_AUD", ""),
		Host:                strings.ToLower(get("NITROUS_CONSOLE_HOST", "")),
		Dir:                 get("NITROUS_CONSOLE_DIR", ""),
		SessaoHoras:         getInt("NITROUS_CONSOLE_SESSAO_HORAS", 8),
		Equipe:              ligado(get("NITROUS_CONSOLE_EQUIPE", "")),
		ProcDir:             get("NITROUS_CONSOLE_PROC_DIR", ""),
		DiscoPath:           get("NITROUS_CONSOLE_DISCO_PATH", "/"),
		DockerURL:           get("NITROUS_CONSOLE_DOCKER_URL", ""),
		BloqueioIPDesligado: get("NITROUS_BLOQUEIO_IP_DESLIGADO", "") == "1",
		BackupDir:           get("NITROUS_CONSOLE_BACKUP_DIR", ""),
		SentryToken:         get("NITROUS_SENTRY_API_TOKEN", ""),
		SentryOrg:           get("NITROUS_SENTRY_ORG", ""),
		SentryProj:          get("NITROUS_SENTRY_PROJECT", ""),
		SentryURL:           get("NITROUS_SENTRY_API_URL", "https://sentry.io"),
		StatusURL:           strings.TrimSpace(get("NITROUS_STATUS_URL", "")),
		BrevoCota:           getInt("NITROUS_BREVO_COTA_DIARIA", 300),

		GitHubReadToken:   get("NITROUS_GITHUB_READ_TOKEN", ""),
		GitHubCIRepos:     lista(get("NITROUS_GITHUB_CI_REPOS", "")),
		GitHubCIToken:     get("NITROUS_GITHUB_CI_TOKEN", ""),
		GitHubPlacar:      strings.TrimSpace(get("NITROUS_GITHUB_PLACAR", "")),
		BackupGitHubDir:   get("NITROUS_CONSOLE_BACKUP_GITHUB_DIR", ""),
		PedidosDir:        get("NITROUS_CONSOLE_PEDIDOS_DIR", ""),
		Versoes:           ligado(get("NITROUS_CONSOLE_VERSOES", "")),
		DNS:               ligado(get("NITROUS_CONSOLE_DNS", "")),
		Dominio:           strings.ToLower(strings.Trim(strings.TrimSpace(get("NITROUS_CONSOLE_DOMINIO", "")), ".")),
		DKIMSeletores:     lista(get("NITROUS_CONSOLE_DKIM_SELETORES", "brevo1,brevo2,mail")),
		GitHubRepo:        c.GitHubIssuesRepo,
		GitHubIssuesToken: c.GitHubIssuesToken,
		GitHubAPIURL:      c.GitHubAPIURL,
	}
	c.CookieSecure = c.Env == "prod"
	c.CadastroFechado = falso(get("NITROUS_CADASTRO_ABERTO", "true"))
	// IA-V2-11: ANTHROPIC_API_KEY é a variável padrão do Claude Code e do SDK e costuma estar exportada no shell de dev e da CI. Por isso só vale
	// quando o ambiente escolhe a Anthropic (NITROUS_IA_PROVEDOR=anthropic); fora disso só NITROUS_AI_ANTHROPIC_KEY registra a Anthropic, como antes.
	provedorIA := get("NITROUS_IA_PROVEDOR", "")
	chaveAnthropic := get("NITROUS_AI_ANTHROPIC_KEY", "")
	if nome, _ := ai.ProvedorIADe(provedorIA); nome == ai.ProvedorAnthropic {
		chaveAnthropic = get("ANTHROPIC_API_KEY", chaveAnthropic)
	}
	c.AI = ai.Config{
		Default:          get("NITROUS_AI_PADRAO", "anthropic"),
		AnthropicKey:     chaveAnthropic,
		Provedor:         provedorIA,
		AnthropicModel:   get("NITROUS_AI_ANTHROPIC_MODEL", ""),
		AnthropicBaseURL: get("NITROUS_AI_ANTHROPIC_URL", ""),
		OpenAIKey:        get("NITROUS_AI_OPENAI_KEY", ""),
		OpenAIModel:      get("NITROUS_AI_OPENAI_MODEL", ""),
		OpenAIBaseURL:    get("NITROUS_AI_OPENAI_URL", ""),
		DeepSeekKey:      get("NITROUS_AI_DEEPSEEK_KEY", ""),
		DeepSeekModel:    get("NITROUS_AI_DEEPSEEK_MODEL", ""),
		DeepSeekBaseURL:  get("NITROUS_AI_DEEPSEEK_URL", ""),
		OpenCodeKey:      get("NITROUS_AI_OPENCODE_KEY", ""),
		OpenCodeModel:    get("NITROUS_AI_OPENCODE_MODEL", ""),
		OpenCodeBaseURL:  get("NITROUS_AI_OPENCODE_URL", ""),
		Fake:             ligado(get("NITROUS_AI_FAKE", "")) && c.Env != "prod", // só para o E2E: provedor de regras fixas no lugar da DeepSeek
		DeepSeekVisao:    ligado(get("NITROUS_AI_DEEPSEEK_VISAO", "")),
		OpenCodeVisao:    ligado(get("NITROUS_AI_OPENCODE_VISAO", "")),
		MonitorProvedor:  get("NITROUS_AI_MONITOR_PROVEDOR", ""),
		MonitorFalso:     ligado(get("NITROUS_AI_MONITOR_FALSO", "")),
	}
	return c
}

// ambientes são os únicos valores aceitos em NITROUS_ENV. Um erro de digitação ("production", "Prod") não pode
// derrubar em silêncio as validações de produção nem o Secure do cookie.
var ambientes = map[string]bool{"dev": true, "test": true, "ci": true, "prod": true}

// OrigemPMTiles devolve «https://host» do NITROUS_PMTILES_URL (para a CSP), ou vazio se não houver endereço válido.
func (c Config) OrigemPMTiles() string {
	u, motivo := rede.ValidarURL(strings.TrimSpace(c.PMTilesURL), rede.Regras{ExigeHost: true})
	if motivo != rede.URLOk {
		return ""
	}
	origem := u.Scheme + "://" + u.Host
	// vai direto para o connect-src da CSP: só nome de servidor e porta, nada que feche a diretiva (`;`, `'`, `,`, `*`)
	if !origemCSPSegura.MatchString(origem) {
		return ""
	}
	return origem
}

var origemCSPSegura = regexp.MustCompile(`^https?://[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?(:[0-9]{1,5})?$`)

// Validate recusa NITROUS_ENV desconhecido e, em produção, configuração que subiria insegura em silêncio:
// segredo de desenvolvimento, chave do cofre ausente ou inválida, banco padrão de desenvolvimento,
// endereços públicos sem HTTPS, emissor simulado e consultas falsas.
// Fora de produção não exige mais nada. Devolve todos os problemas de uma vez.
func (c Config) Validate() error {
	if !ambientes[c.Env] {
		return errors.New("NITROUS_ENV: valor inválido; use dev, test, ci ou prod")
	}
	if c.PMTilesURL != "" && c.OrigemPMTiles() == "" {
		return errors.New("NITROUS_PMTILES_URL: use um endereço http(s) completo do arquivo .pmtiles")
	}
	if c.PMTilesURL != "" && c.Env == "prod" && !rede.EhHTTPS(c.PMTilesURL) {
		return errors.New("NITROUS_PMTILES_URL: em produção use https")
	}
	if _, ok := ai.ProvedorIADe(c.AI.Provedor); !ok {
		return errors.New("NITROUS_IA_PROVEDOR: use deepseek (padrão) ou anthropic")
	}
	if c.FiscalQRVersao != "" && c.FiscalQRVersao != "2" && c.FiscalQRVersao != "3" {
		return errors.New("NITROUS_FISCAL_NFCE_QR_VERSAO: use 2 ou 3")
	}
	if c.WhatsAppProvedor != "" && c.WhatsAppProvedor != "evolution" && c.WhatsAppProvedor != "simulado" {
		return errors.New("NITROUS_WHATSAPP_PROVEDOR: use evolution ou simulado")
	}
	if c.WhatsAppWebhookSegredo != "" && len(c.WhatsAppWebhookSegredo) < 32 {
		return errors.New("NITROUS_WHATSAPP_WEBHOOK_SEGREDO: use pelo menos 32 caracteres")
	}
	if c.WhatsAppGraphURL != "" {
		u, motivo := rede.ValidarURL(c.WhatsAppGraphURL, rede.Regras{ExigeHost: true})
		switch {
		case motivo != rede.URLOk:
			return errors.New("NITROUS_WHATSAPP_GRAPH_URL: use um endereço http(s) da Graph API (ou do servidor falso de teste)")
		case c.Env == "prod" && !rede.EhHTTPS(c.WhatsAppGraphURL):
			return errors.New("NITROUS_WHATSAPP_GRAPH_URL: em produção use https")
		case c.Env != "prod" && hostDaMeta(u.Hostname()):
			// nenhum teste ou ambiente de desenvolvimento fala com a Meta de verdade (regra 9 do AGENTS.md)
			return errors.New("NITROUS_WHATSAPP_GRAPH_URL: fora de produção o endereço não pode ser o da Meta (use o servidor falso)")
		}
	}
	if sg := c.TelegramWebhookSegredo; sg != "" {
		if n := utf8.RuneCountInString(sg); n < 32 || n > 256 || strings.Trim(sg, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_-") != "" {
			return errors.New("NITROUS_TELEGRAM_WEBHOOK_SECRET: use de 32 a 256 caracteres entre letras, números, _ e - (openssl rand -hex 32)")
		}
	}
	if c.EntradaXMLSegredoArquivo != "" {
		if _, err := LerSegredoArquivo(c.EntradaXMLSegredoArquivo); err != nil {
			return fmt.Errorf("NITROUS_ENTRADA_XML_SEGREDO_ARQUIVO: %w", err)
		}
	}
	if c.EntradaXMLSegredo != "" {
		if c.Env == "prod" {
			return errors.New("NITROUS_ENTRADA_XML_SEGREDO: em produção use NITROUS_ENTRADA_XML_SEGREDO_ARQUIVO (arquivo modo 600)")
		}
		if len(c.EntradaXMLSegredo) < 32 {
			return errors.New("NITROUS_ENTRADA_XML_SEGREDO: use pelo menos 32 caracteres")
		}
	}
	for _, l := range []struct {
		nome string
		v    int
	}{{"NITROUS_DB_STATEMENT_TIMEOUT", c.DBStatementTimeoutS}, {"NITROUS_DB_IDLE_TX_TIMEOUT", c.DBIdleTxTimeoutS}, {"NITROUS_DB_LOCK_TIMEOUT", c.DBLockTimeoutS}} { // ordem fixa: o erro é sempre o da primeira variável errada (ROB-78)
		if l.v > 3600 {
			return fmt.Errorf("%s: use de 0 (desativa) a 3600 segundos", l.nome)
		}
	}
	if err := c.validarStorage(); err != nil {
		return err
	}
	if err := c.validarCobranca(); err != nil {
		return err
	}
	if c.Env != "prod" {
		return nil
	}
	var erros []error
	if strings.TrimSpace(c.SMTPAddr) == "" {
		erros = append(erros, errors.New("NITROUS_SMTP_ADDR: configure o SMTP da plataforma em produção"))
	}
	if c.JWTSecret == jwtSecretDev || len(c.JWTSecret) < 32 {
		erros = append(erros, errors.New("NITROUS_JWT_SECRET: defina um segredo próprio com 32 caracteres ou mais (openssl rand -hex 32)"))
	}
	if _, err := segredo.DaConfiguracaoAnel(c.ChavesCofre(), true, ""); err != nil {
		// Chave vazia, base64 inválido ou tamanho diferente de 32 bytes: o cofre do certificado A1 não abriria.
		erros = append(erros, fmt.Errorf("NITROUS_FISCAL_KEY: obrigatória em produção, base64 de exatamente 32 bytes (openssl rand -base64 32); sem ela os certificados A1 não podem ser armazenados nem abertos; a rotação usa NITROUS_FISCAL_KEY_ID e NITROUS_FISCAL_KEYS_ANTERIORES (%w)", err))
	}
	for nome, url := range map[string]string{"NITROUS_DATABASE_URL": c.DatabaseURL, "NITROUS_DATABASE_ADMIN_URL": c.DatabaseAdminURL, "NITROUS_DATABASE_SYS_URL": c.DatabaseSysURL} {
		if strings.Contains(url, "localhost:5433") || strings.Contains(url, "nitrous_app:nitrous_app@") || strings.Contains(url, "nitrous:nitrous@") || strings.Contains(url, "nitrous_sys:nitrous_sys@") {
			erros = append(erros, fmt.Errorf("%s: ainda é o banco/senha de desenvolvimento", nome))
		}
	}
	if !strings.Contains(c.DatabaseSysURL, "//nitrous_sys:") {
		erros = append(erros, errors.New("NITROUS_DATABASE_SYS_URL: o usuário precisa ser nitrous_sys (papel sem superusuário); nunca a conta de administrador"))
	}
	for nome, url := range map[string]string{"NITROUS_PUBLIC_API_URL": c.PublicURL, "NITROUS_APP_URL": c.AppURL} {
		if !rede.EhHTTPS(url) {
			erros = append(erros, fmt.Errorf("%s: em produção precisa começar com https://", nome))
		}
	}
	if c.FiscalEmissor == "simulado" {
		erros = append(erros, errors.New("NITROUS_FISCAL_EMISSOR=simulado não é permitido em produção"))
	}
	if c.BancosAPISimulado || c.BancoInterURL != "" || c.BancoItauURL != "" || c.BancoC6URL != "" || c.BancoBBURL != "" || c.BancoBBPixURL != "" || c.BancoSicoobURL != "" || c.BancoBradescoURL != "" || c.BancoSicrediURL != "" {
		erros = append(erros, errors.New("NITROUS_BANCOS_API_SIMULADO e NITROUS_BANCO_INTER_URL, NITROUS_BANCO_ITAU_URL, NITROUS_BANCO_C6_URL, NITROUS_BANCO_BB_URL, NITROUS_BANCO_BB_PIX_URL, NITROUS_BANCO_SICOOB_URL, NITROUS_BANCO_BRADESCO_URL e NITROUS_BANCO_SICREDI_URL não são permitidos em produção (o banco simulado não paga boletos reais)"))
	}
	if c.MLAPIURL != "" || c.MLAuthURL != "" {
		erros = append(erros, errors.New("NITROUS_ML_API_URL e NITROUS_ML_AUTH_URL são válidas apenas fora de produção (servidor falso de teste)"))
	}
	if c.MPAPIURL != "" || c.MPAuthURL != "" || c.MPFalso || c.MPFalsoEntrega != "" {
		erros = append(erros, errors.New("NITROUS_MP_API_URL, NITROUS_MP_AUTH_URL, NITROUS_MP_FALSO e NITROUS_MP_FALSO_ENTREGA são válidas apenas fora de produção (servidor falso de teste)"))
	}
	if c.MEAPIURL != "" || c.MEAuthURL != "" || c.MEFalso {
		erros = append(erros, errors.New("NITROUS_ME_API_URL, NITROUS_ME_AUTH_URL e NITROUS_ME_FALSO são válidas apenas fora de produção (servidor falso de teste)"))
	}
	if c.WhatsAppGraphFalso {
		erros = append(erros, errors.New("NITROUS_WHATSAPP_GRAPH_FALSO é válida apenas fora de produção (Graph API de teste)"))
	}
	if c.CorreiosAPIURL != "" || c.CorreiosFalso {
		erros = append(erros, errors.New("NITROUS_CORREIOS_API_URL e NITROUS_CORREIOS_FALSO são válidas apenas fora de produção (servidor falso de teste)"))
	}
	if c.TelegramAPIURL != "" || c.TelegramFalso {
		erros = append(erros, errors.New("NITROUS_TELEGRAM_API_URL e NITROUS_TELEGRAM_FALSO são válidas apenas fora de produção (servidor falso de teste)"))
	}
	if c.JadlogAPIURL != "" || c.JadlogFalso {
		erros = append(erros, errors.New("NITROUS_JADLOG_API_URL e NITROUS_JADLOG_FALSO são válidas apenas fora de produção (servidor falso de teste)"))
	}
	if (c.MEClientID == "") != (c.MEClientSecret == "") || (c.MESandboxClientID == "") != (c.MESandboxClientSecret == "") {
		erros = append(erros, errors.New("NITROUS_ME_CLIENT_ID e NITROUS_ME_CLIENT_SECRET (e o par NITROUS_ME_SANDBOX_*) devem ser informados em conjunto (aplicativo do Melhor Envio)"))
	}
	if (c.MEClientID != "" || c.MESandboxClientID != "") && strings.TrimSpace(c.MEContato) == "" {
		erros = append(erros, errors.New("NITROUS_ME_CONTATO_EMAIL: o Melhor Envio exige o e-mail técnico da aplicação no User-Agent; informe-o com as credenciais do aplicativo"))
	}
	if c.StoneAPIURL != "" || c.StoneFalso {
		erros = append(erros, errors.New("NITROUS_STONE_API_URL e NITROUS_STONE_FALSO são válidas apenas fora de produção (servidor falso de teste)"))
	}
	if c.EmailOAuthURL != "" || c.EmailOAuthAuthURL != "" || c.EmailOAuthFalso {
		erros = append(erros, errors.New("NITROUS_EMAIL_OAUTH_URL, NITROUS_EMAIL_OAUTH_AUTH_URL e NITROUS_EMAIL_OAUTH_FALSO são válidas apenas fora de produção (servidor falso de teste)"))
	}
	if (c.GoogleOAuthClientID == "") != (c.GoogleOAuthClientSecret == "") {
		erros = append(erros, errors.New("NITROUS_GOOGLE_OAUTH_CLIENT_ID e NITROUS_GOOGLE_OAUTH_CLIENT_SECRET devem ser informados em conjunto (aplicativo do Google)"))
	}
	if (c.MSOAuthClientID == "") != (c.MSOAuthClientSecret == "") {
		erros = append(erros, errors.New("NITROUS_MS_OAUTH_CLIENT_ID e NITROUS_MS_OAUTH_CLIENT_SECRET devem ser informados em conjunto (aplicativo da Microsoft)"))
	}
	if (c.MPClientID == "") != (c.MPClientSecret == "") {
		erros = append(erros, errors.New("NITROUS_MP_CLIENT_ID e NITROUS_MP_CLIENT_SECRET devem ser informados em conjunto (aplicativo do Mercado Pago)"))
	}
	// Brevo e Mercado Pago: segredo curto é adivinhável; mesma régua do segredo da Evolution (só em produção, dev e teste seguem).
	if c.SMTPBrevoWebhookSecret != "" && len(c.SMTPBrevoWebhookSecret) < 32 {
		erros = append(erros, errors.New("NITROUS_SMTP_BREVO_WEBHOOK_SECRET: use pelo menos 32 caracteres"))
	}
	if c.MPWebhookSecret != "" && len(c.MPWebhookSecret) < 32 {
		erros = append(erros, errors.New("NITROUS_MP_WEBHOOK_SECRET: use pelo menos 32 caracteres"))
	}
	if c.MPClientID != "" && c.MPWebhookSecret == "" {
		erros = append(erros, errors.New("NITROUS_MP_WEBHOOK_SECRET (assinatura secreta do aplicativo do Mercado Pago) é obrigatório com o aplicativo configurado: sem ela os avisos de pagamento seriam recusados"))
	}
	if c.ShopeeAPIURL != "" || c.ShopeeAuthURL != "" {
		erros = append(erros, errors.New("NITROUS_SHOPEE_API_URL e NITROUS_SHOPEE_AUTH_URL são válidas apenas fora de produção (servidor falso de teste)"))
	}
	if c.NuvemshopAPIURL != "" || c.NuvemshopSiteURL != "" || c.NuvemshopTokenURL != "" {
		erros = append(erros, errors.New("NITROUS_NUVEMSHOP_API_URL, NITROUS_NUVEMSHOP_SITE_URL e NITROUS_NUVEMSHOP_TOKEN_URL são válidas apenas fora de produção (servidor falso de teste)"))
	}
	if c.ShopifyBaseURL != "" || c.ShopifySiteURL != "" {
		erros = append(erros, errors.New("NITROUS_SHOPIFY_BASE_URL e NITROUS_SHOPIFY_SITE_URL são válidas apenas fora de produção (servidor falso de teste)"))
	}
	if (c.ShopifyClientID == "") != (c.ShopifyClientSecret == "") {
		erros = append(erros, errors.New("NITROUS_SHOPIFY_CLIENT_ID e NITROUS_SHOPIFY_CLIENT_SECRET devem ser informados em conjunto (aplicativo da Shopify)"))
	}
	if c.TrayBaseURL != "" || c.TraySiteURL != "" {
		erros = append(erros, errors.New("NITROUS_TRAY_BASE_URL e NITROUS_TRAY_SITE_URL são válidas apenas fora de produção (servidor falso de teste)"))
	}
	if (c.TrayConsumerKey == "") != (c.TrayConsumerSecret == "") {
		erros = append(erros, errors.New("NITROUS_TRAY_CONSUMER_KEY e NITROUS_TRAY_CONSUMER_SECRET devem ser informados em conjunto (aplicativo da Tray)"))
	}
	if c.TrayConsumerKey != "" && len(strings.TrimSpace(c.TrayAvisosSegredo)) < 32 {
		erros = append(erros, errors.New("NITROUS_TRAY_AVISOS_SEGREDO é obrigatório com a Tray (mínimo de 32 caracteres): a Tray não assina os avisos, e esta chave na URL deles é a prova de origem"))
	}
	if (c.NuvemshopAppID == "") != (c.NuvemshopClientSecret == "") {
		erros = append(erros, errors.New("NITROUS_NUVEMSHOP_APP_ID e NITROUS_NUVEMSHOP_CLIENT_SECRET devem ser informados em conjunto (aplicativo da Nuvemshop)"))
	}
	if (c.ShopeePartnerID == "") != (c.ShopeePartnerKey == "") {
		erros = append(erros, errors.New("NITROUS_SHOPEE_PARTNER_ID e NITROUS_SHOPEE_PARTNER_KEY devem ser informados em conjunto (aplicativo da Shopee)"))
	}
	if c.MagaluAPIURL != "" || c.MagaluAuthURL != "" || c.MagaluTokenURL != "" {
		erros = append(erros, errors.New("NITROUS_MAGALU_API_URL, NITROUS_MAGALU_AUTH_URL e NITROUS_MAGALU_TOKEN_URL são válidas apenas fora de produção (servidor falso de teste)"))
	}
	if (c.MagaluClientID == "") != (c.MagaluClientSecret == "") {
		erros = append(erros, errors.New("NITROUS_MAGALU_CLIENT_ID e NITROUS_MAGALU_CLIENT_SECRET devem ser informados em conjunto (aplicativo do Magalu)"))
	}
	if c.MagaluClientID != "" && c.MagaluWebhookSecret == "" {
		erros = append(erros, errors.New("NITROUS_MAGALU_WEBHOOK_SECRET (segredo do webhook v1) é obrigatório com o aplicativo do Magalu configurado: sem ele os avisos seriam recusados"))
	}
	if c.AmazonAPIURL != "" || c.AmazonAuthURL != "" || c.AmazonTokenURL != "" {
		erros = append(erros, errors.New("NITROUS_AMAZON_API_URL, NITROUS_AMAZON_AUTH_URL e NITROUS_AMAZON_TOKEN_URL são válidas apenas fora de produção (servidor falso de teste)"))
	}
	if n := len(slices.DeleteFunc([]string{c.AmazonAppID, c.AmazonClientID, c.AmazonClientSecret}, func(s string) bool { return s == "" })); n != 0 && n != 3 {
		erros = append(erros, errors.New("NITROUS_AMAZON_APP_ID, NITROUS_AMAZON_CLIENT_ID e NITROUS_AMAZON_CLIENT_SECRET devem ser informados em conjunto (aplicativo da Amazon)"))
	}
	if (c.MLClientID == "") != (c.MLClientSecret == "") {
		erros = append(erros, errors.New("NITROUS_ML_CLIENT_ID e NITROUS_ML_CLIENT_SECRET devem ser informados em conjunto (aplicativo do Mercado Livre)"))
	}
	if c.WhatsAppProvedor == "simulado" {
		erros = append(erros, errors.New("NITROUS_WHATSAPP_PROVEDOR=simulado não é permitido em produção (os códigos nunca chegariam ao celular)"))
	}
	if c.WhatsAppProvedor == "evolution" {
		if c.WhatsAppEvolutionURL == "" || c.WhatsAppEvolutionKey == "" {
			erros = append(erros, errors.New("NITROUS_WHATSAPP_EVOLUTION_URL e NITROUS_WHATSAPP_EVOLUTION_KEY: obrigatórias com NITROUS_WHATSAPP_PROVEDOR=evolution"))
		}
		if u, motivo := rede.ValidarURL(c.WhatsAppEvolutionURL, rede.Regras{ExigeHost: true}); motivo != rede.URLOk {
			erros = append(erros, errors.New("NITROUS_WHATSAPP_EVOLUTION_URL: use um endereço http(s) da Evolution"))
		} else if rede.EhHTTP(u) && !hostInterno(u.Hostname()) {
			erros = append(erros, errors.New("NITROUS_WHATSAPP_EVOLUTION_URL: com http o endereço precisa ser interno (nome sem pontos, localhost ou IP privado); host público só com https"))
		}
		if c.WhatsAppInstancia == "" {
			erros = append(erros, errors.New("NITROUS_WHATSAPP_INSTANCIA: informe o nome da instância"))
		}
	}
	if c.MensageriaEnvioReal {
		if c.WhatsAppEvolutionURL == "" || c.WhatsAppEvolutionKey == "" {
			erros = append(erros, errors.New("NITROUS_MENSAGERIA_ENVIO_REAL: informe NITROUS_WHATSAPP_EVOLUTION_URL e NITROUS_WHATSAPP_EVOLUTION_KEY"))
		}
		if c.WhatsAppWebhookSegredo == "" || c.WhatsAppWebhookURL == "" {
			erros = append(erros, errors.New("NITROUS_MENSAGERIA_ENVIO_REAL: informe NITROUS_WHATSAPP_WEBHOOK_SEGREDO e NITROUS_WHATSAPP_WEBHOOK_URL (sem eles as respostas dos clientes não chegam)"))
		}
	}
	if c.ConsultasFake {
		erros = append(erros, errors.New("NITROUS_CONSULTAS_FAKE ativado não é permitido em produção (CNPJ e CEP viriam de dados fixos)"))
	}
	if c.Roteador != "" && c.Roteador != "osrm" && c.Roteador != "valhalla" {
		erros = append(erros, errors.New("NITROUS_ROTEADOR deve ser osrm ou valhalla"))
	}
	if c.Roteador == "valhalla" && strings.TrimSpace(c.ValhallaURL) == "" {
		erros = append(erros, errors.New("NITROUS_ROTEADOR=valhalla exige NITROUS_VALHALLA_URL"))
	}
	if c.Geocodificador != "" && c.Geocodificador != "nominatim" && c.Geocodificador != "photon" {
		erros = append(erros, errors.New("NITROUS_GEOCODER deve ser nominatim ou photon"))
	}
	if c.Geocodificador == "photon" && strings.TrimSpace(c.PhotonURL) == "" {
		erros = append(erros, errors.New("NITROUS_GEOCODER=photon exige NITROUS_PHOTON_URL"))
	}
	if c.MapasFake {
		erros = append(erros, errors.New("NITROUS_MAPAS_FAKE ativado não é permitido em produção (os endereços dos clientes viriam de pontos inventados)"))
	}
	if c.PushFalso {
		erros = append(erros, errors.New("NITROUS_PUSH_FALSO ativado não é permitido em produção (ninguém receberia o push)"))
	}
	if (c.VapidPublic == "") != (c.VapidPrivate == "") {
		erros = append(erros, errors.New("NITROUS_VAPID_PUBLIC e NITROUS_VAPID_PRIVATE devem ser informadas em conjunto: informe as duas ou nenhuma"))
	}
	return errors.Join(erros...)
}

// listaEmails separa os e-mails por vírgula, em minúsculas e sem repetir.
func listaEmails(v string) []string {
	var out []string
	vistos := map[string]bool{}
	for _, e := range strings.Split(v, ",") {
		e = strings.ToLower(strings.TrimSpace(e))
		if e != "" && !vistos[e] {
			vistos[e] = true
			out = append(out, e)
		}
	}
	return out
}

// EmissorSimuladoPermitido diz se o emissor simulado pode ser ligado no ambiente: só em lista explícita.
// Qualquer outro valor (prod, staging, vazio…) recusa a subida em vez de emitir notas sem valor fiscal em silêncio.
func EmissorSimuladoPermitido(env string) bool {
	switch env {
	case "dev", "test", "ci":
		return true
	}
	return false
}

// ligado diz se o texto é um "sim" explícito: 1, true, yes, sim ou on, sem diferenciar maiúsculas. Vazio ou outro valor vale como desligado.
func ligado(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "sim", "on":
		return true
	}
	return false
}

// lista separa um texto por vírgulas, sem vazios.
func lista(v string) []string {
	return strings.FieldsFunc(v, func(r rune) bool { return strings.ContainsRune(", \t\r\n", r) })
}

// falso diz se o texto é um "não" explícito. Qualquer outro valor (inclusive vazio) vale como "sim".
func falso(v string) bool {
	switch strings.ToLower(v) {
	case "false", "0", "no", "nao", "não", "off":
		return true
	}
	return false
}

// hostInterno diz se o host é alcançável só pela rede interna: nome sem pontos (rede do Docker), localhost ou IP privado/loopback.
func hostInterno(h string) bool {
	if h == "localhost" || !strings.Contains(h, ".") && net.ParseIP(h) == nil {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

// ChavesCofre junta as variáveis do cofre (chave atual, id e anteriores) no formato de segredo.DaConfiguracaoAnel.
func (c Config) ChavesCofre() segredo.Chaves {
	return segredo.Chaves{Atual: c.FiscalKey, AtualID: c.FiscalKeyID, Anteriores: c.FiscalKeysAnteriores, AssinaturaLegada: c.AssinaturaLegada}
}

// EnvioRealWhatsApp diz se o provedor Evolution dos canais pode ser registrado: só em produção, com a chave NITROUS_MENSAGERIA_ENVIO_REAL
// ligada, a Evolution configurada e o endereço do webhook informado (sem ele as respostas dos clientes não chegam). Em dev, teste e CI
// nunca vale, mesmo com a chave ligada por engano (regra 9 do AGENTS.md).
func (c Config) EnvioRealWhatsApp() bool {
	return c.Env == "prod" && c.MensageriaEnvioReal && c.WhatsAppEvolutionURL != "" && c.WhatsAppEvolutionKey != "" &&
		c.WhatsAppWebhookSegredo != "" && c.WhatsAppWebhookURL != ""
}

// GraphWhatsApp devolve o endereço da Graph API do WhatsApp oficial e se o transporte está ligado neste servidor. Em produção só liga com
// NITROUS_WHATSAPP_OFICIAL=1 e o padrão é a Meta; fora dela só liga com NITROUS_WHATSAPP_GRAPH_URL (o servidor falso: a Validate recusa a Meta).
func (c Config) GraphWhatsApp() (url string, ligado bool) {
	if c.Env == "prod" {
		if !c.WhatsAppOficial {
			return "", false
		}
		if c.WhatsAppGraphURL == "" {
			return "https://graph.facebook.com", true
		}
		return c.WhatsAppGraphURL, true
	}
	return c.WhatsAppGraphURL, c.WhatsAppGraphURL != ""
}

// LerSegredoArquivo lê um segredo de um arquivo que só o dono pode ler (modo 0600 ou mais fechado) e confere o tamanho mínimo (32).
func LerSegredoArquivo(caminho string) ([]byte, error) {
	st, err := os.Stat(caminho)
	if err != nil {
		return nil, fmt.Errorf("não foi possível ler o arquivo do segredo: %w", err)
	}
	if !st.Mode().IsRegular() {
		return nil, errors.New("o segredo deve estar num arquivo comum")
	}
	if st.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("as permissões do arquivo do segredo são amplas demais (%v): use chmod 600", st.Mode().Perm())
	}
	b, err := os.ReadFile(caminho)
	if err != nil {
		return nil, err
	}
	b = bytes.TrimSpace(b)
	if len(b) < 32 {
		return nil, errors.New("o segredo precisa de pelo menos 32 caracteres")
	}
	return b, nil
}

// validarCobranca recusa valor inválido. Variável AUSENTE não derruba a subida: a cobrança fica desligada e o console diz o que falta
// (FaltaNaCobranca).
func (c Config) validarCobranca() error {
	switch c.CobrancaModo {
	case "", "sandbox":
	case "producao":
		if c.Env != "prod" {
			return errors.New("NITROUS_COBRANCA=producao só é permitido em produção (use «sandbox»)")
		}
	default:
		return errors.New("NITROUS_COBRANCA: use vazio, «sandbox» ou «producao»")
	}
	if t := c.AsaasTokenWebhook; t != "" && (len(t) < 32 || len(t) > 255 || strings.ContainsAny(t, " \t\r\n") || t == c.AsaasChave) {
		return errors.New("NITROUS_ASAAS_WEBHOOK_TOKEN: use de 32 a 255 caracteres, sem espaços e diferente da chave da API")
	}
	switch c.CobrancaNFSe {
	case "", "rascunho", "emitir":
	default:
		return errors.New("NITROUS_COBRANCA_NFSE: use vazio, «rascunho» ou «emitir»")
	}
	if c.Env == "prod" && (c.AsaasFalso || c.AsaasAPIURL != "" || c.AsaasChave != "") {
		return errors.New("NITROUS_ASAAS_FALSO, NITROUS_ASAAS_API_URL e NITROUS_ASAAS_API_KEY são válidas apenas fora de produção (em produção use NITROUS_ASAAS_API_KEY_ARQUIVO)")
	}
	if c.AsaasFalso && c.CobrancaModo != "sandbox" {
		return errors.New("NITROUS_ASAAS_FALSO só vale com NITROUS_COBRANCA=sandbox")
	}
	return nil
}

// ChaveAsaas devolve a chave do Asaas: do arquivo (modo 0600) ou, fora de produção, da variável.
func (c Config) ChaveAsaas() (string, error) {
	if c.AsaasChaveArquivo != "" {
		b, err := LerSegredoArquivo(c.AsaasChaveArquivo)
		if err != nil {
			return "", fmt.Errorf("NITROUS_ASAAS_API_KEY_ARQUIVO: %w", err)
		}
		return string(b), nil
	}
	if c.Env == "prod" {
		return "", nil
	}
	return c.AsaasChave, nil
}

// FaltaNaCobranca são os nomes (nunca os valores) do que falta para ligar a cobrança.
func (c Config) FaltaNaCobranca() []string {
	faltam := []string{}
	if c.CobrancaModo == "" {
		faltam = append(faltam, "NITROUS_COBRANCA")
	}
	if c.AsaasChaveArquivo == "" && (c.Env == "prod" || c.AsaasChave == "") {
		faltam = append(faltam, "NITROUS_ASAAS_API_KEY_ARQUIVO")
	}
	if c.AsaasTokenWebhook == "" {
		faltam = append(faltam, "NITROUS_ASAAS_WEBHOOK_TOKEN")
	}
	return faltam
}

// validarStorage confere o armazenamento de arquivos (STO-01). Sem NITROUS_STORAGE_DRIVER (ou «disk») nada muda.
func (c Config) validarStorage() error {
	switch c.StorageDriver {
	case "", "disk":
		return nil
	case "s3":
	default:
		return errors.New("NITROUS_STORAGE_DRIVER: use disk ou s3")
	}
	return c.ValidarS3()
}

// ValidarS3 confere só as variáveis NITROUS_S3_* (o `nitrous storage-copia` roda com o driver ainda em disk e sem as demais
// variáveis de produção).
func (c Config) ValidarS3() error {
	if !ambientes[c.Env] {
		return fmt.Errorf("NITROUS_ENV: valor %q inválido; use dev, test, ci ou prod", c.Env)
	}
	if strings.TrimSpace(c.S3Endpoint) == "" || strings.TrimSpace(c.S3Bucket) == "" || strings.TrimSpace(c.S3CredenciaisArquivo) == "" {
		return errors.New("NITROUS_S3_*: defina NITROUS_S3_ENDPOINT, NITROUS_S3_BUCKET e NITROUS_S3_CREDENCIAIS_FILE")
	}
	if c.Env == "prod" && !rede.EhHTTPS(strings.ToLower(strings.TrimSpace(c.S3Endpoint))) {
		return errors.New("NITROUS_S3_ENDPOINT: em produção use https")
	}
	if c.Env == "prod" && c.S3PermitirLocal {
		return errors.New("NITROUS_S3_PERMITIR_LOCAL: não é permitido em produção")
	}
	return nil
}

// hostDaMeta diz se o host é da Meta (o domínio ou um subdomínio dele; o ponto final de um nome absoluto não escapa).
func hostDaMeta(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	for _, d := range []string{"facebook.com", "fb.com", "whatsapp.com", "whatsapp.net", "facebook.net"} {
		if h == d || strings.HasSuffix(h, "."+d) {
			return true
		}
	}
	return false
}
