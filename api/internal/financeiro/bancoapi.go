package financeiro

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/texto"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	bancoapi "nitrous/api/internal/bancos/api"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/pfx"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/segredo"
	"nitrous/api/internal/platform/token"
)

// Integração bancária por API (F-20). O Inter é o primeiro banco; a interface bancoapi.Banco deixa Itaú e C6 entrarem depois.
// É um canal alternativo dos fluxos que já existem (boleto, Pix, conciliação): quem dá a baixa continua sendo registrarBaixa.

const (
	permBancoAPIVer        = "financeiro.bancos.api.ver|financeiro.bancos.api.configurar"
	permBancoAPIConfigurar = "financeiro.bancos.api.configurar"
	rotuloCofreBancoAPI    = "nitrous-banco-api"
)

// ConfigBancosAPI liga a integração ao ambiente. Em produção valem só os endereços oficiais dos bancos e nunca o simulado.
type ConfigBancosAPI struct {
	Cofre         *segredo.Cofre
	Simulado      bool              // banco em memória (dev, CI, testes): nunca chama a rede
	URLs          map[string]string // código do banco → endereço (dev e testes; ignorado em produção)
	PixURLs       map[string]string // código do banco → servidor Pix, para os que têm um separado (dev e testes; ignorado em produção)
	PermitirLocal bool              // aceita loopback (testes com servidor local)
	ConfiarEm     *x509.CertPool    // raiz do servidor de teste
	URLPublica    string            // base pública da API (https://nitrouserp.com) para o aviso do banco
	Producao      bool
}

type bancosAPI struct {
	cfg      ConfigBancosAPI
	cofre    *segredo.Cofre
	clientes sync.Map // id da conexão → *clienteEmCache
	avisos   janelaAviso
}

// janelaAviso evita consultar o banco de novo, por causa de um aviso idêntico, a cada repetição em poucos segundos (o endereço do aviso
// é público e a consulta custa uma chamada ao banco). Memória do processo; não guarda nada de sensível.
type janelaAviso struct {
	mu     sync.Mutex
	vistos map[string]time.Time
}

const validadeAviso = 5 * time.Second

// jaVisto diz se a chave já foi vista há menos de validadeAviso; se não, registra-a agora.
func (j *janelaAviso) jaVisto(chave string, agora time.Time) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.vistos == nil {
		j.vistos = map[string]time.Time{}
	}
	if t, ok := j.vistos[chave]; ok && agora.Sub(t) < validadeAviso {
		return true
	}
	if len(j.vistos) > 2000 { // limpeza simples: só as chaves ainda válidas ficam
		for k, t := range j.vistos {
			if agora.Sub(t) >= validadeAviso {
				delete(j.vistos, k)
			}
		}
	}
	j.vistos[chave] = agora
	return false
}

type clienteEmCache struct {
	versao time.Time
	conta  string // agência e conta da conta bancária (o Itaú as usa; mudar uma delas invalida o cliente)
	banco  bancoapi.Banco
}

// ComBancosAPI configura a integração; sem cofre as telas avisam que a chave de criptografia não está configurada.
func (s *Service) ComBancosAPI(c ConfigBancosAPI) *Service {
	b := &bancosAPI{cfg: c}
	if c.Producao {
		b.cfg.Simulado, b.cfg.URLs, b.cfg.PixURLs, b.cfg.PermitirLocal, b.cfg.ConfiarEm = false, nil, nil, false, nil
	}
	if c.Cofre != nil {
		if k, err := c.Cofre.Derivar(rotuloCofreBancoAPI); err == nil {
			b.cofre = k
		}
	}
	s.bancos = b
	return s
}

func (b *bancosAPI) pronto() error {
	if b == nil || b.cofre == nil {
		return apperr.Conflict("A chave de criptografia do servidor (NITROUS_FISCAL_KEY) não está configurada: não é possível armazenar as credenciais do banco.")
	}
	return nil
}

func aad(tenant, conta uuid.UUID, campo string) string {
	return "banco-api:" + tenant.String() + ":" + conta.String() + ":" + campo
}

// tokenWebhook é o segredo do endereço que o banco chama: «rotação.HMAC» da empresa, da conexão e da rotação. Não fica guardado;
// girar a rotação invalida o endereço antigo. A rotação vai no próprio token para o HMAC poder ser conferido antes de qualquer
// consulta ao banco de dados (endereço forjado não custa transação).
func (b *bancosAPI) tokenWebhook(tenant, conexao uuid.UUID, rotacao int) string {
	return fmt.Sprintf("%d.%s", rotacao, base64.RawURLEncoding.EncodeToString(b.cofre.Assinar(fmt.Sprintf("webhook|%s|%s|%d", tenant, conexao, rotacao))))
}

// tokenRotacao confere o HMAC do token em memória e devolve a rotação que ele diz ter; quem chama compara com a da conexão.
func (b *bancosAPI) tokenRotacao(tenant, conexao uuid.UUID, token string) (int, bool) {
	n, assinatura, ok := strings.Cut(token, ".")
	rot, err := strconv.Atoi(n)
	if !ok || err != nil || rot < 1 || rot > 1_000_000 {
		return 0, false
	}
	bruto, err := base64.RawURLEncoding.DecodeString(assinatura)
	if err != nil {
		return 0, false
	}
	// Vale a assinatura de qualquer chave do anel (o endereço registrado no banco antes da rotação da chave continua valendo) e, na
	// janela de compatibilidade (NITROUS_ASSINATURA_LEGADA), a assinatura antiga, feita direto com a chave.
	return rot, b.cofre.ConferirAssinatura(fmt.Sprintf("webhook|%s|%s|%d", tenant, conexao, rot), bruto)
}

// urlWebhook é o endereço que o banco chama (https obrigatório no Inter); vazio quando a API não tem endereço público https.
func (b *bancosAPI) urlWebhook(banco string, tenant, conexao uuid.UUID, rotacao int) string {
	//url:ok URLPublica é configuração do servidor (não vem de fora); no modo simulado aceita http local
	if !rede.EhHTTPS(b.cfg.URLPublica) && !(b.cfg.Simulado && strings.HasPrefix(b.cfg.URLPublica, "http")) {
		return ""
	}
	return strings.TrimRight(b.cfg.URLPublica, "/") + "/v1/publico/bancos/" + banco + "/" + tenant.String() + "/" + conexao.String() + "/" + b.tokenWebhook(tenant, conexao, rotacao)
}

// ---------- Conexão (uma por conta bancária) ----------

type BancoAPIConexao struct {
	ID                   *uuid.UUID `json:"id" doc:"Vazio quando a conta ainda não tem conexão"`
	ContaBancariaID      uuid.UUID  `json:"conta_bancaria_id"`
	Conectada            bool       `json:"conectada"`
	Suportados           []string   `json:"bancos_suportados" doc:"Códigos de banco com integração por API (077 Inter, 341 Itaú, 336 C6, 001 Banco do Brasil, 756 Sicoob, 237 Bradesco, 748 Sicredi)"`
	Banco                string     `json:"banco" enum:"077,341,336,001,756,237,748,"`
	Carteira             string     `json:"carteira" doc:"Carteira de cobrança (Itaú) ou modalidade da cobrança (Sicoob) ou produto da cobrança (Bradesco) ou posto (Sicredi); vazio nos demais"`
	Convenio             string     `json:"convenio" doc:"Convênio de cobrança (Banco do Brasil) ou número do cliente de cobrança (Sicoob) ou CNPJ do beneficiário (Bradesco) ou código do beneficiário (Sicredi); vazio nos demais"`
	Variacao             string     `json:"variacao" doc:"Variação da carteira (Banco do Brasil; vazio nos demais)"`
	AppKeyDefinida       bool       `json:"app_key_definida" doc:"A chave de aplicação do desenvolvedor (Banco do Brasil) está armazenada; o valor nunca é exibido novamente"`
	AgenciaConta         string     `json:"agencia_conta" doc:"Agência e conta da conta bancária, como o banco as recebe (Itaú, Sicoob, Bradesco e Sicredi; no Sicoob e no Sicredi, cooperativa e conta)"`
	Ambiente             string     `json:"ambiente" enum:"sandbox,producao,"`
	Ativo                bool       `json:"ativo"`
	UsaCobranca          bool       `json:"usa_cobranca" doc:"Boleto com Pix"`
	UsaPix               bool       `json:"usa_pix" doc:"Cobrança Pix com QR dinâmico"`
	UsaExtrato           bool       `json:"usa_extrato" doc:"Extrato para a conciliação"`
	ContaCorrente        string     `json:"conta_corrente" doc:"Apenas quando a integração acessa mais de uma conta"`
	ClientIDFinal        string     `json:"client_id_final" doc:"Últimos 4 caracteres do client_id; o valor inteiro nunca volta"`
	SegredoDefinido      bool       `json:"client_secret_definido"`
	CertificadoAssunto   string     `json:"certificado_assunto"`
	CertificadoImpressao string     `json:"certificado_impressao" doc:"SHA-256 do certificado (impressão digital)"`
	CertificadoValidade  *time.Time `json:"certificado_validade"`
	CertificadoVencido   bool       `json:"certificado_vencido"`
	CertificadoDias      int        `json:"certificado_dias" doc:"Dias até vencer (negativo = vencido)"`
	Webhook              string     `json:"webhook" enum:"nao_registrado,registrado,erro,indisponivel"`
	WebhookEm            *time.Time `json:"webhook_registrado_em"`
	WebhookErro          string     `json:"webhook_erro"`
	WebhookURL           string     `json:"webhook_url" doc:"Endereço chamado pelo banco, sem o segredo (o segredo é enviado apenas ao banco)"`
	TesteEm              *time.Time `json:"teste_em"`
	TesteOk              *bool      `json:"teste_ok"`
	TesteErro            string     `json:"teste_erro"`
	ExtratoSyncEm        *time.Time `json:"extrato_sync_em"`
	ExtratoAte           string     `json:"extrato_ate"`
	ExtratoErro          string     `json:"extrato_erro"`
	CobrancaSyncEm       *time.Time `json:"cobranca_sync_em"`
	Simulado             bool       `json:"simulado" doc:"Ambiente de desenvolvimento: nenhuma chamada real é feita"`
	Cifra                bool       `json:"cifra_disponivel" doc:"A chave de criptografia do servidor está configurada"`
	AtualizadoEm         time.Time  `json:"atualizado_em"`
}

type BancoAPIConexaoInput struct {
	Banco          string `json:"banco" enum:"077,341,336,001,756,237,748" doc:"Código do banco (077 Inter, 341 Itaú, 336 C6, 001 Banco do Brasil, 756 Sicoob, 237 Bradesco, 748 Sicredi)"`
	Carteira       string `json:"carteira,omitempty" required:"false" maxLength:"3" doc:"Carteira de cobrança (obrigatória no Itaú, por exemplo 109), modalidade da cobrança (Sicoob, por exemplo 1; vazio vale 1), produto da cobrança (obrigatório no Bradesco, por exemplo 9) ou posto (obrigatório no Sicredi, por exemplo 3)"`
	Ambiente       string `json:"ambiente" enum:"sandbox,producao"`
	ClientID       string `json:"client_id,omitempty" required:"false" maxLength:"200" doc:"Vazio mantém o gravado (Sicredi: chave da aplicação, x-api-key)"`
	ClientSecret   string `json:"client_secret,omitempty" required:"false" maxLength:"200" doc:"Vazio mantém o gravado (opcional no Sicoob; Sicredi: código de acesso do Internet Banking)"`
	Convenio       string `json:"convenio,omitempty" required:"false" maxLength:"14" doc:"Convênio de cobrança (obrigatório no Banco do Brasil, 7 dígitos), número do cliente de cobrança (obrigatório no Sicoob, até 9 dígitos), CNPJ do beneficiário (obrigatório no Bradesco, 14 dígitos) ou código do beneficiário (obrigatório no Sicredi, 5 dígitos)"`
	Variacao       string `json:"variacao,omitempty" required:"false" maxLength:"3" doc:"Variação da carteira (obrigatória no Banco do Brasil, por exemplo 35)"`
	AppKey         string `json:"app_key,omitempty" required:"false" maxLength:"200" doc:"Chave de aplicação do desenvolvedor, gw-dev-app-key (obrigatória no Banco do Brasil). Vazio mantém a gravada"`
	CertificadoPEM string `json:"certificado_pem,omitempty" required:"false" maxLength:"20000" doc:"Conteúdo do arquivo .crt da integração. Vazio mantém o gravado"`
	ChavePEM       string `json:"chave_pem,omitempty" required:"false" maxLength:"20000" doc:"Conteúdo do arquivo .key da integração. Vazio mantém o gravado"`
	CertificadoPFX string `json:"certificado_pfx,omitempty" required:"false" maxLength:"100000" doc:"Alternativa ao par .crt/.key: arquivo .pfx ou .p12 em base64. O servidor o converte em PEM e descarta a senha"`
	SenhaPFX       string `json:"senha_pfx,omitempty" required:"false" maxLength:"200" doc:"Senha do arquivo .pfx/.p12 (não é armazenada)"`
	ContaCorrente  string `json:"conta_corrente,omitempty" required:"false" maxLength:"20"`
	UsaCobranca    *bool  `json:"usa_cobranca,omitempty" required:"false"`
	UsaPix         *bool  `json:"usa_pix,omitempty" required:"false"`
	UsaExtrato     *bool  `json:"usa_extrato,omitempty" required:"false"`
	Ativo          *bool  `json:"ativo,omitempty" required:"false"`
}

type conexaoRow struct {
	ID, TenantID, ContaID                     uuid.UUID
	Banco, Ambiente, ContaCorrente            string
	Ativo, UsaCobranca, UsaPix, UsaExtrato    bool
	clienteCif, segredoCif, certCif, chaveCif []byte
	ClientIDFinal, CertAssunto, CertFP        string
	CertValidade                              *time.Time
	Carteira, ContaAg, ContaNum               string // carteira da conexão; agência e conta vêm da conta bancária
	Convenio, Variacao                        string
	appKeyCif                                 []byte
	WebhookRotacao                            int
	WebhookEm                                 *time.Time
	WebhookErro, TesteErro, ExtratoErro       string
	TesteEm, ExtratoSyncEm, CobrancaSyncEm    *time.Time
	TesteOk                                   *bool
	ExtratoAte                                *time.Time
	Atualizado                                time.Time
}

const conexaoCols = `id, tenant_id, conta_bancaria_id, banco, ambiente, conta_corrente, ativo, usa_cobranca, usa_pix, usa_extrato,
	client_id_cifrado, client_secret_cifrado, certificado_cifrado, chave_cifrada, client_id_final, cert_assunto, cert_fingerprint, cert_validade,
	carteira, convenio, variacao, app_key_cifrada, coalesce((SELECT agencia FROM contas_bancarias WHERE id = conta_bancaria_id), ''), coalesce((SELECT conta FROM contas_bancarias WHERE id = conta_bancaria_id), ''),
	webhook_rotacao, webhook_registrado_em, webhook_erro, teste_em, teste_ok, teste_erro, extrato_ate, extrato_sync_em, extrato_erro, cobranca_sync_em, updated_at`

func lerConexao(r pgx.Row) (conexaoRow, error) {
	var c conexaoRow
	err := r.Scan(&c.ID, &c.TenantID, &c.ContaID, &c.Banco, &c.Ambiente, &c.ContaCorrente, &c.Ativo, &c.UsaCobranca, &c.UsaPix, &c.UsaExtrato,
		&c.clienteCif, &c.segredoCif, &c.certCif, &c.chaveCif, &c.ClientIDFinal, &c.CertAssunto, &c.CertFP, &c.CertValidade,
		&c.Carteira, &c.Convenio, &c.Variacao, &c.appKeyCif, &c.ContaAg, &c.ContaNum, &c.WebhookRotacao, &c.WebhookEm, &c.WebhookErro, &c.TesteEm, &c.TesteOk, &c.TesteErro, &c.ExtratoAte, &c.ExtratoSyncEm, &c.ExtratoErro, &c.CobrancaSyncEm, &c.Atualizado)
	return c, err
}

// conexaoDaConta lê a conexão da conta (nil quando não há); travar bloqueia a linha.
func conexaoDaConta(ctx context.Context, tx pgx.Tx, contaID uuid.UUID, travar bool) (*conexaoRow, error) {
	q := `SELECT ` + conexaoCols + ` FROM banco_api_conexoes WHERE conta_bancaria_id = $1`
	if travar {
		q += ` FOR UPDATE`
	}
	c, err := lerConexao(tx.QueryRow(ctx, q, contaID))
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return &c, err
}

func conexaoPorID(ctx context.Context, tx pgx.Tx, id uuid.UUID) (*conexaoRow, error) {
	c, err := lerConexao(tx.QueryRow(ctx, `SELECT `+conexaoCols+` FROM banco_api_conexoes WHERE id = $1`, id))
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	return &c, err
}

// agora é o relógio das contas de validade do certificado.
func (s *Service) conexaoAPI(c *conexaoRow, contaID uuid.UUID, agora time.Time) BancoAPIConexao {
	out := BancoAPIConexao{ContaBancariaID: contaID, Suportados: bancoapi.Codigos(), Webhook: "nao_registrado"}
	if s.bancos != nil {
		out.Simulado, out.Cifra = s.bancos.cfg.Simulado, s.bancos.cofre != nil
	}
	if c == nil {
		out.Ambiente, out.UsaCobranca, out.UsaPix, out.UsaExtrato, out.Ativo = bancoapi.Sandbox, true, true, true, true
		return out
	}
	out.ID, out.Conectada, out.Banco, out.Ambiente, out.Ativo = &c.ID, true, c.Banco, c.Ambiente, c.Ativo
	out.Convenio, out.Variacao, out.AppKeyDefinida = c.Convenio, c.Variacao, len(c.appKeyCif) > 0
	out.Carteira, out.AgenciaConta = c.Carteira, strings.Trim(c.ContaAg+" / "+c.ContaNum, " /")
	out.UsaCobranca, out.UsaPix, out.UsaExtrato, out.ContaCorrente = c.UsaCobranca, c.UsaPix, c.UsaExtrato, c.ContaCorrente
	out.ClientIDFinal, out.SegredoDefinido, out.CertificadoAssunto, out.CertificadoImpressao, out.CertificadoValidade = c.ClientIDFinal, len(c.segredoCif) > 0, c.CertAssunto, c.CertFP, c.CertValidade
	if c.CertValidade != nil {
		// DUP-267: o certificado do banco conta como o A1 fiscal (dias para cima; vencido no instante da validade).
		var situacao string
		situacao, out.CertificadoDias = fiscal.SituacaoDoCertificado(*c.CertValidade, agora)
		out.CertificadoVencido = situacao == "vencido"
	}
	out.WebhookEm, out.WebhookErro = c.WebhookEm, c.WebhookErro
	if s.bancos != nil && s.bancos.cofre != nil {
		if u := s.bancos.urlWebhook(c.Banco, c.TenantID, c.ID, c.WebhookRotacao); u == "" {
			out.Webhook = "indisponivel"
		} else {
			out.WebhookURL = u[:strings.LastIndex(u, "/")] + "/…"
		}
	}
	switch {
	case out.Webhook == "indisponivel":
	case c.WebhookErro != "":
		out.Webhook = "erro"
	case c.WebhookEm != nil:
		out.Webhook = "registrado"
	}
	out.TesteEm, out.TesteOk, out.TesteErro = c.TesteEm, c.TesteOk, c.TesteErro
	out.ExtratoSyncEm, out.ExtratoErro, out.CobrancaSyncEm, out.AtualizadoEm = c.ExtratoSyncEm, c.ExtratoErro, c.CobrancaSyncEm, c.Atualizado
	if c.ExtratoAte != nil {
		out.ExtratoAte = c.ExtratoAte.Format("2006-01-02")
	}
	return out
}

func (s *Service) ObterConexaoBancoAPI(ctx context.Context, contaID uuid.UUID) (BancoAPIConexao, error) {
	if err := perms.Require(ctx, permBancoAPIVer); err != nil {
		return BancoAPIConexao{}, err
	}
	var out BancoAPIConexao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := obterConta(ctx, tx, contaID); err != nil {
			return err
		}
		c, err := conexaoDaConta(ctx, tx, contaID, false)
		out = s.conexaoAPI(c, contaID, time.Now())
		return err
	})
	return out, err
}

// lerCertificado confere o par certificado e chave e devolve o que a tela pode mostrar.
func lerCertificado(certPEM, chavePEM string) (assunto, impressao string, validade time.Time, err error) {
	par, e := tls.X509KeyPair([]byte(certPEM), []byte(chavePEM))
	if e != nil || len(par.Certificate) == 0 {
		return "", "", time.Time{}, apperr.Invalid(map[string]string{"certificado_pem": "O certificado (.crt) e a chave (.key) não formam um par válido. Envie os dois arquivos da mesma integração, sem senha."})
	}
	leaf, e := x509.ParseCertificate(par.Certificate[0])
	if e != nil {
		return "", "", time.Time{}, apperr.Invalid(map[string]string{"certificado_pem": "Não foi possível ler o certificado."})
	}
	if time.Now().After(leaf.NotAfter) {
		return "", "", time.Time{}, apperr.Invalid(map[string]string{"certificado_pem": "Este certificado venceu em " + br.DataBRDe(leaf.NotAfter) + ". Baixe um novo no portal do banco."})
	}
	assunto = leaf.Subject.CommonName
	if assunto == "" {
		assunto = leaf.Subject.String()
	}
	assunto = texto.LimitarBytes(assunto, 120)
	return assunto, strings.ToUpper(token.HashHexDe(leaf.Raw)), leaf.NotAfter, nil
}

func (s *Service) SalvarConexaoBancoAPI(ctx context.Context, contaID uuid.UUID, in BancoAPIConexaoInput) (BancoAPIConexao, error) {
	if err := perms.Require(ctx, permBancoAPIConfigurar); err != nil {
		return BancoAPIConexao{}, err
	}
	if err := s.bancos.pronto(); err != nil {
		return BancoAPIConexao{}, err
	}
	if !bancoapi.Suportado(in.Banco) {
		return BancoAPIConexao{}, apperr.Invalid(map[string]string{"banco": "Este banco ainda não tem integração por API."})
	}
	f := apperr.Fields{}
	in.ClientID, in.ClientSecret = strings.TrimSpace(in.ClientID), strings.TrimSpace(in.ClientSecret)
	in.CertificadoPEM, in.ChavePEM = strings.TrimSpace(in.CertificadoPEM), strings.TrimSpace(in.ChavePEM)
	in.ContaCorrente, in.Carteira = strings.TrimSpace(in.ContaCorrente), strings.TrimSpace(in.Carteira)
	in.Convenio, in.Variacao, in.AppKey = strings.TrimSpace(in.Convenio), strings.TrimSpace(in.Variacao), strings.TrimSpace(in.AppKey)
	if in.CertificadoPFX != "" {
		cert, chave, err := pemDoPFX(in.CertificadoPFX, in.SenhaPFX)
		if err != nil {
			return BancoAPIConexao{}, err
		}
		in.CertificadoPEM, in.ChavePEM = cert, chave
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		conta, err := obterConta(ctx, tx, contaID)
		if err != nil {
			return err
		}
		antes, err := conexaoDaConta(ctx, tx, contaID, true)
		if err != nil {
			return err
		}
		if antes != nil && antes.Banco != in.Banco {
			return apperr.Conflict("A conta já está conectada a outro banco. Desconecte-a antes de conectar a outro.")
		}
		info, _ := bancoapi.InfoDe(in.Banco)
		if info.SemCertificado { // a API do banco não usa mTLS (Sicredi): certificado e chave enviados são descartados
			in.CertificadoPEM, in.ChavePEM = "", ""
		}
		if antes == nil {
			for campo, v := range map[string]string{"client_id": in.ClientID, "client_secret": in.ClientSecret, "certificado_pem": in.CertificadoPEM, "chave_pem": in.ChavePEM} {
				if v == "" && !(campo == "client_secret" && info.SemSegredo) && !(info.SemCertificado && (campo == "certificado_pem" || campo == "chave_pem")) {
					f.Add(campo, "Obrigatório na primeira conexão.")
				}
			}
		} else if (in.CertificadoPEM == "") != (in.ChavePEM == "") {
			f.Add("chave_pem", "Envie o certificado e a chave juntos para alterar o par.")
		}
		if err := f.Err(); err != nil {
			return err
		}
		// o Itaú monta a cobrança com agência, conta (da conta bancária) e carteira (da conexão): confere antes de guardar
		carteira := in.Carteira
		if carteira == "" && antes != nil && antes.Banco == in.Banco {
			carteira = antes.Carteira
		}
		var convenio, variacao string
		var temAppKey bool
		if !info.ComVariacao {
			in.AppKey = "" // só o Banco do Brasil usa a chave de aplicação
		}
		switch {
		case info.GravaConvenio: // convênio (BB), número do cliente (Sicoob), CNPJ (Bradesco) ou código do beneficiário (Sicredi): o que não veio mantém o gravado
			convenio = in.Convenio
			if antes != nil {
				convenio = texto.PrimeiroSemAparar(convenio, antes.Convenio)
			}
			cred := bancoapi.Credenciais{Convenio: convenio, Carteira: texto.PrimeiroSemAparar(carteira, info.CarteiraPadrao), Agencia: conta.Agencia, Conta: conta.Conta}
			if info.ComVariacao { // BB: variação e chave de aplicação (a chave nunca sai do cofre: a validação só precisa saber se existe)
				variacao, temAppKey = in.Variacao, in.AppKey != ""
				if antes != nil {
					variacao = texto.PrimeiroSemAparar(variacao, antes.Variacao)
					temAppKey = temAppKey || len(antes.appKeyCif) > 0
				}
				cred.Variacao, cred.Agencia, cred.Conta = variacao, "", ""
				if temAppKey {
					cred.AppKey = "x"
				}
			}
			carteira = cred.Carteira
			if e := bancoapi.ValidarCredenciais(in.Banco, cred); e != nil {
				f.Add("convenio", e.Error()+".")
				return f.Err()
			}
		case info.ExigeConta:
			if e := bancoapi.ValidarConta(in.Banco, conta.Agencia, conta.Conta, carteira); e != nil {
				f.Add("carteira", e.Error()+".")
				return f.Err()
			}
		default:
			carteira = ""
		}
		soCobranca := info.SoCobrancaInicial // BB, Sicoob e Bradesco: Pix e extrato começam desligados (escopos próprios no portal, ou sem Pix avulso)
		if info.SemPix && ((in.UsaPix != nil && *in.UsaPix) || (in.UsaExtrato != nil && *in.UsaExtrato)) {
			f.Add("usa_pix", "O "+info.Nome+" só emite o boleto com Pix por esta integração: o Pix cobrança avulso e o extrato por API não estão disponíveis.")
			return f.Err()
		}
		pt := authctx.Atual(ctx).TenantID
		cifrar := func(valor, campo string) ([]byte, error) {
			return s.bancos.cofre.Cifrar([]byte(valor), aad(pt, contaID, campo))
		}
		usa := func(novo *bool, atual bool) bool {
			if novo != nil {
				return *novo
			}
			return atual
		}
		if antes == nil {
			var assunto, fp string
			var validade *time.Time // sem certificado (Sicredi) a validade fica vazia
			if !info.SemCertificado {
				a, fpr, v, err := lerCertificado(in.CertificadoPEM, in.ChavePEM)
				if err != nil {
					return err
				}
				assunto, fp, validade = a, fpr, &v
			}
			id := uuid.Must(uuid.NewV7())
			var c1, c2, c3, c4 []byte
			for _, x := range []struct {
				dst   *[]byte
				valor string
				campo string
			}{{&c1, in.ClientID, "client_id"}, {&c2, in.ClientSecret, "client_secret"}, {&c3, in.CertificadoPEM, "certificado"}, {&c4, in.ChavePEM, "chave"}} {
				if x.valor == "" && info.SemCertificado && (x.campo == "certificado" || x.campo == "chave") {
					*x.dst = []byte{} // o Sicredi não usa certificado: guarda vazio (a coluna é obrigatória)
					continue
				}
				if x.valor == "" && info.SemSegredo && x.campo == "client_secret" {
					c2 = []byte{} // o Sicoob dispensa o client_secret: guarda vazio (a coluna é obrigatória)
					continue
				}
				if *x.dst, err = cifrar(x.valor, x.campo); err != nil {
					return err
				}
			}
			var appKeyCif []byte
			if in.AppKey != "" {
				if appKeyCif, err = cifrar(in.AppKey, "app_key"); err != nil {
					return err
				}
			}
			var criador *uuid.UUID
			if a := authctx.Atual(ctx).AtorID(); a != uuid.Nil {
				criador = &a
			}
			if _, err := tx.Exec(ctx, `INSERT INTO banco_api_conexoes (id, tenant_id, conta_bancaria_id, banco, ambiente, ativo, usa_cobranca, usa_pix, usa_extrato, conta_corrente,
					client_id_cifrado, client_secret_cifrado, certificado_cifrado, chave_cifrada, client_id_final, cert_assunto, cert_fingerprint, cert_validade, created_by, carteira, convenio, variacao, app_key_cifrada)
				VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22)`,
				id, contaID, in.Banco, in.Ambiente, usa(in.Ativo, !info.DesligadoPorPadrao), usa(in.UsaCobranca, true), usa(in.UsaPix, !soCobranca), usa(in.UsaExtrato, !soCobranca), in.ContaCorrente,
				c1, c2, c3, c4, final4(in.ClientID), assunto, fp, validade, criador, carteira, convenio, variacao, appKeyCif); err != nil {
				return err
			}
			return audit.Log(ctx, tx, "conta_bancaria", contaID, "api_conectada", map[string]any{"banco": in.Banco, "ambiente": in.Ambiente, "certificado": fp, "conta": conta.Nome})
		}
		sets, args := []string{"banco = $2", "ambiente = $3", "ativo = $4", "usa_cobranca = $5", "usa_pix = $6", "usa_extrato = $7", "conta_corrente = $8",
			"teste_em = NULL", "teste_ok = NULL", "teste_erro = ''", "updated_at = greatest(clock_timestamp(), updated_at + interval '1 microsecond')"},
			[]any{antes.ID, in.Banco, in.Ambiente, usa(in.Ativo, antes.Ativo), usa(in.UsaCobranca, antes.UsaCobranca), usa(in.UsaPix, antes.UsaPix), usa(in.UsaExtrato, antes.UsaExtrato), in.ContaCorrente}
		add := func(col string, v any) {
			args = append(args, v)
			sets = append(sets, fmt.Sprintf("%s = $%d", col, len(args))) //posicional:ok o SET de um UPDATE com cabeça fixa ($1..$8), não um WHERE de filtros (DUP-199)
		}
		add("carteira", carteira)
		if info.GravaConvenio {
			add("convenio", convenio)
			add("variacao", variacao)
		}
		trocou := []string{}
		if in.ClientID != "" {
			b, err := cifrar(in.ClientID, "client_id")
			if err != nil {
				return err
			}
			add("client_id_cifrado", b)
			add("client_id_final", final4(in.ClientID))
			trocou = append(trocou, "client_id")
		}
		if in.ClientSecret != "" {
			b, err := cifrar(in.ClientSecret, "client_secret")
			if err != nil {
				return err
			}
			add("client_secret_cifrado", b)
			trocou = append(trocou, "client_secret")
		}
		if in.Ambiente != antes.Ambiente && info.SemSegredo && in.ClientSecret == "" {
			add("client_secret_cifrado", []byte{}) // no Sicoob o «segredo» é o token do sandbox: trocar de ambiente exige informar de novo
			trocou = append(trocou, "client_secret_removido")
		}
		if in.AppKey != "" {
			b, err := cifrar(in.AppKey, "app_key")
			if err != nil {
				return err
			}
			add("app_key_cifrada", b)
			trocou = append(trocou, "app_key")
		}
		if in.CertificadoPEM != "" {
			assunto, fp, validade, err := lerCertificado(in.CertificadoPEM, in.ChavePEM)
			if err != nil {
				return err
			}
			c3, err := cifrar(in.CertificadoPEM, "certificado")
			if err != nil {
				return err
			}
			c4, err := cifrar(in.ChavePEM, "chave")
			if err != nil {
				return err
			}
			add("certificado_cifrado", c3)
			add("chave_cifrada", c4)
			add("cert_assunto", assunto)
			add("cert_fingerprint", fp)
			add("cert_validade", validade)
			trocou = append(trocou, "certificado")
		}
		if in.Ambiente != antes.Ambiente || len(trocou) > 0 {
			sets = append(sets, "webhook_registrado_em = NULL", "webhook_erro = ''")
		}
		if _, err := tx.Exec(ctx, `UPDATE banco_api_conexoes SET `+strings.Join(sets, ", ")+` WHERE id = $1`, args...); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "conta_bancaria", contaID, "api_atualizada", map[string]any{"banco": in.Banco, "ambiente": in.Ambiente, "trocou": trocou})
	})
	if err != nil {
		return BancoAPIConexao{}, err
	}
	return s.ObterConexaoBancoAPI(ctx, contaID)
}

// pemDoPFX converte um .pfx/.p12 (base64) em certificado e chave PEM com o leitor de A1 do fiscal; a senha não é guardada.
func pemDoPFX(b64, senha string) (certPEM, chavePEM string, err error) {
	dados, e := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if e != nil {
		return "", "", apperr.Invalid(map[string]string{"certificado_pfx": "Arquivo .pfx inválido."})
	}
	r, e := pfx.Ler(dados, senha)
	if e != nil {
		return "", "", apperr.Invalid(map[string]string{"certificado_pfx": "Não foi possível abrir o arquivo .pfx/.p12: confira a senha e se o arquivo é do banco."})
	}
	k, e := x509.MarshalPKCS8PrivateKey(r.Chave)
	if e != nil {
		return "", "", apperr.Invalid(map[string]string{"certificado_pfx": "Tipo de chave não suportado."})
	}
	var c strings.Builder
	for _, x := range append([]*x509.Certificate{r.Folha}, r.Cadeia...) {
		c.Write(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: x.Raw}))
	}
	return c.String(), string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: k})), nil
}

func final4(s string) string {
	if len(s) <= 4 {
		return s
	}
	return s[len(s)-4:]
}

// RemoverConexaoBancoAPI apaga a conexão (e as credenciais cifradas). Boletos já emitidos continuam existindo; sem a conexão, só deixam de atualizar.
func (s *Service) RemoverConexaoBancoAPI(ctx context.Context, contaID uuid.UUID) error {
	if err := perms.Require(ctx, permBancoAPIConfigurar); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := obterConta(ctx, tx, contaID); err != nil {
			return err
		}
		c, err := conexaoDaConta(ctx, tx, contaID, true)
		if err != nil {
			return err
		}
		if c == nil {
			return apperr.NotFound("Conexão com o banco")
		}
		var abertos int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM boletos WHERE conta_bancaria_id = $1 AND canal = 'api' AND situacao IN ('nao_enviado','enviado','protestado','pendente_confirmacao')`, contaID).Scan(&abertos); err != nil {
			return err
		}
		if abertos > 0 {
			return apperr.Conflict(fmt.Sprintf("Há %s por esta conexão. %s ou aguarde o pagamento antes de desconectar.", texto.Plural(abertos, "boleto em aberto emitido", "boletos em aberto emitidos"), texto.Forma(abertos, "Cancele-o", "Cancele-os")))
		}
		if _, err := tx.Exec(ctx, `UPDATE banco_api_pix SET situacao = 'cancelada', updated_at = now() WHERE conexao_id = $1 AND situacao = 'ativa'`, c.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM banco_api_eventos WHERE conexao_id = $1`, c.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM banco_api_pix WHERE conexao_id = $1 AND situacao <> 'paga'`, c.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM banco_api_conexoes WHERE id = $1`, c.ID); err != nil {
			if db.Violou(err, db.PGChaveEstrangeira) {
				return apperr.Conflict("Esta conexão já tem Pix recebidos registrados e não pode ser excluída. Desative-a.")
			}
			return err
		}
		s.bancos.clientes.Delete(c.ID)
		return audit.Log(ctx, tx, "conta_bancaria", contaID, "api_desconectada", map[string]any{"banco": c.Banco})
	})
}

// ---------- Cliente do banco ----------

func (s *Service) clienteDe(c *conexaoRow) (bancoapi.Banco, error) {
	if err := s.bancos.pronto(); err != nil {
		return nil, err
	}
	if v, ok := s.bancos.clientes.Load(c.ID); ok {
		if x := v.(*clienteEmCache); x.versao.Equal(c.Atualizado) && x.conta == c.ContaAg+"|"+c.ContaNum {
			return x.banco, nil
		}
	}
	abrir := func(cif []byte, campo string) (string, error) {
		b, err := s.bancos.cofre.Decifrar(cif, aad(c.TenantID, c.ContaID, campo))
		return string(b), err
	}
	var cred bancoapi.Credenciais
	var err error
	if cred.ClientID, err = abrir(c.clienteCif, "client_id"); err == nil {
		if len(c.segredoCif) > 0 {
			cred.ClientSecret, err = abrir(c.segredoCif, "client_secret")
		}
		if err == nil {
			var cert, chave string
			if len(c.certCif) > 0 { // vazio nos bancos sem mTLS (Sicredi)
				if cert, err = abrir(c.certCif, "certificado"); err == nil {
					chave, err = abrir(c.chaveCif, "chave")
				}
			}
			cred.CertPEM, cred.ChavePEM = []byte(cert), []byte(chave)
		}
	}
	if err == nil && len(c.appKeyCif) > 0 {
		cred.AppKey, err = abrir(c.appKeyCif, "app_key")
	}
	if err != nil {
		return nil, apperr.Conflict("Não foi possível ler as credenciais armazenadas. Envie-as novamente na conta bancária.")
	}
	cred.Ambiente, cred.ContaCorrente, cred.Cobranca, cred.Pix, cred.Extrato = c.Ambiente, c.ContaCorrente, c.UsaCobranca, c.UsaPix, c.UsaExtrato
	cred.Agencia, cred.Conta, cred.Carteira, cred.Convenio, cred.Variacao = c.ContaAg, c.ContaNum, c.Carteira, c.Convenio, c.Variacao
	var banco bancoapi.Banco
	if s.bancos.cfg.Simulado {
		banco, err = bancoapi.NovoSimuladoDe(c.Banco, cred)
	} else {
		banco, err = bancoapi.Novo(c.Banco, cred, bancoapi.Opcoes{BaseURL: s.bancos.cfg.URLs[c.Banco], PixURL: s.bancos.cfg.PixURLs[c.Banco], PermitirLocal: s.bancos.cfg.PermitirLocal, ConfiarEm: s.bancos.cfg.ConfiarEm})
	}
	if err != nil {
		return nil, apperr.Conflict(err.Error() + ".")
	}
	s.bancos.clientes.Store(c.ID, &clienteEmCache{versao: c.Atualizado, conta: c.ContaAg + "|" + c.ContaNum, banco: banco})
	return banco, nil
}

// erroDoBanco traduz a falha de uma chamada ao banco numa mensagem para o usuário (sem detalhes internos).
func erroDoBanco(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := apperr.As(err); ok {
		return err
	}
	switch {
	case isErr(err, bancoapi.ErrNaoAutorizado):
		return codigoErro(apperr.Conflict("O banco recusou as credenciais. Confira client_id, client_secret, certificado e escopos da integração na conta bancária."), "banco_parar")
	case isErr(err, bancoapi.ErrLimite):
		return codigoErro(apperr.Conflict("O banco limitou o número de chamadas. Aguarde alguns minutos."), "banco_parar")
	case isErr(err, bancoapi.ErrIndisponivel):
		return codigoErro(apperr.Conflict("O banco está indisponível no momento. Tente novamente em instantes."), "banco_parar")
	}
	var eb *bancoapi.ErroBanco
	if asErr(err, &eb) && eb.Mensagem != "" {
		return apperr.Conflict("O banco recusou o pedido: " + eb.Mensagem)
	}
	return apperr.Conflict("Não foi possível comunicar com o banco. Tente novamente.")
}

func (s *Service) clienteDaConexao(c *conexaoRow, recurso string) (*conexaoRow, bancoapi.Banco, error) {
	switch {
	case c == nil || !c.Ativo:
		return nil, nil, apperr.Conflict("A conta bancária não tem a integração por API ativa (Financeiro › Contas, plano e categorias › Contas bancárias).")
	case recurso == "cobranca" && !c.UsaCobranca, recurso == "pix" && !c.UsaPix, recurso == "extrato" && !c.UsaExtrato:
		return nil, nil, apperr.Conflict("Este recurso está desativado na conexão com o banco.")
	case c.certVencido():
		return nil, nil, errCertVencido()
	}
	b, err := s.clienteDe(c)
	return c, b, err
}

// certVencido diz se a validade guardada do certificado da integração já passou.
func (c *conexaoRow) certVencido() bool {
	return c.CertValidade != nil && c.CertValidade.Before(time.Now())
}

// errCertVencido é a recusa única de quem usa a conexão com o certificado vencido (boleto, Pix, extrato).
func errCertVencido() error {
	return apperr.Conflict("O certificado da integração venceu. Baixe um novo no portal do banco e envie na conta bancária.")
}

// TestarConexaoBancoAPI autentica no banco e grava o resultado; não altera mais nada.
func (s *Service) TestarConexaoBancoAPI(ctx context.Context, contaID uuid.UUID) (BancoAPIConexao, error) {
	if err := perms.Require(ctx, permBancoAPIConfigurar); err != nil {
		return BancoAPIConexao{}, err
	}
	var c *conexaoRow
	if err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) {
		if _, e = obterConta(ctx, tx, contaID); e != nil {
			return
		}
		c, e = conexaoDaConta(ctx, tx, contaID, false)
		return
	}); err != nil {
		return BancoAPIConexao{}, err
	}
	if c == nil {
		return BancoAPIConexao{}, apperr.NotFound("Conexão com o banco")
	}
	b, err := s.clienteDe(c)
	if err != nil {
		return BancoAPIConexao{}, err
	}
	cx, cancela := context.WithTimeout(ctx, 30*time.Second)
	defer cancela()
	errBanco := b.Testar(cx)
	msg := ""
	if errBanco != nil {
		msg = erroDoBanco(errBanco).Error()
		if e, ok := apperr.As(erroDoBanco(errBanco)); ok {
			msg = e.Msg
		}
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE banco_api_conexoes SET teste_em = now(), teste_ok = $2, teste_erro = $3 WHERE id = $1`, c.ID, errBanco == nil, msg); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "conta_bancaria", contaID, "api_testada", map[string]any{"ok": errBanco == nil})
	})
	if err != nil {
		return BancoAPIConexao{}, err
	}
	return s.ObterConexaoBancoAPI(ctx, contaID)
}

type BancoAPIWebhookInput struct {
	Girar bool `json:"girar,omitempty" required:"false" doc:"Gera um novo segredo para o endereço antes de registrar (o endereço anterior deixa de ser válido)"`
}

// RegistrarWebhookBancoAPI informa ao banco o endereço do Nitrous que ele chama a cada pagamento.
func (s *Service) RegistrarWebhookBancoAPI(ctx context.Context, contaID uuid.UUID, in BancoAPIWebhookInput) (BancoAPIConexao, error) {
	if err := perms.Require(ctx, permBancoAPIConfigurar); err != nil {
		return BancoAPIConexao{}, err
	}
	if err := s.bancos.pronto(); err != nil {
		return BancoAPIConexao{}, err
	}
	var c *conexaoRow
	var chavePix string
	if err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) {
		conta, e := obterConta(ctx, tx, contaID)
		if e != nil {
			return
		}
		chavePix = conta.PixChave
		if in.Girar {
			if _, e = tx.Exec(ctx, `UPDATE banco_api_conexoes SET webhook_rotacao = webhook_rotacao + 1, webhook_registrado_em = NULL WHERE conta_bancaria_id = $1`, contaID); e != nil {
				return
			}
		}
		c, e = conexaoDaConta(ctx, tx, contaID, false)
		return
	}); err != nil {
		return BancoAPIConexao{}, err
	}
	c, b, err := s.clienteDaConexao(c, "")
	if err != nil {
		return BancoAPIConexao{}, err
	}
	u := s.bancos.urlWebhook(c.Banco, c.TenantID, c.ID, c.WebhookRotacao)
	if u == "" {
		return BancoAPIConexao{}, apperr.Conflict("A API não tem um endereço público https configurado (NITROUS_PUBLIC_API_URL): o banco não poderá notificar os pagamentos.")
	}
	cx, cancela := context.WithTimeout(ctx, 30*time.Second)
	defer cancela()
	errBanco := b.RegistrarWebhook(cx, u, chavePix)
	msg := ""
	if errBanco != nil {
		if e, ok := apperr.As(erroDoBanco(errBanco)); ok {
			msg = e.Msg
		}
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if errBanco == nil {
			if _, err := tx.Exec(ctx, `UPDATE banco_api_conexoes SET webhook_registrado_em = now(), webhook_erro = '' WHERE id = $1`, c.ID); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `UPDATE banco_api_conexoes SET webhook_erro = $2 WHERE id = $1`, c.ID, msg); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "conta_bancaria", contaID, "api_webhook", map[string]any{"ok": errBanco == nil, "girou": in.Girar})
	})
	if err != nil {
		return BancoAPIConexao{}, err
	}
	if errBanco != nil {
		return BancoAPIConexao{}, erroDoBanco(errBanco)
	}
	return s.ObterConexaoBancoAPI(ctx, contaID)
}

func isErr(err, alvo error) bool     { return errors.Is(err, alvo) }
func asErr(err error, alvo any) bool { return errors.As(err, alvo) }

// codigoErro marca o erro de domínio com um código (as rotinas de fundo param a empresa nos códigos «banco_parar»).
func codigoErro(err error, codigo string) error {
	if e, ok := apperr.As(err); ok {
		e.Code = codigo
	}
	return err
}
