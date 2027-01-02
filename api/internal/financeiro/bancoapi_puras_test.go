package financeiro

// TEST-125: funções puras da integração bancária por API (e do aviso do Mercado Pago). Sem banco e sem rede: o certificado é gerado
// no próprio teste e o banco é o simulado em memória ou o cliente real só montado (montar não faz chamada).

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"software.sslmate.com/src/go-pkcs12"

	bancoapi "nitrous/api/internal/bancos/api"
	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/integracoes/mercadopago"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/segredo"
)

func cofreMestreDeTeste(t *testing.T) *segredo.Cofre {
	t.Helper()
	chave := make([]byte, 32)
	if _, err := rand.Read(chave); err != nil {
		t.Fatal(err)
	}
	c, err := segredo.DaConfiguracao(base64.StdEncoding.EncodeToString(chave), true, "")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func erroDeDominio(t *testing.T, err error) *apperr.Error {
	t.Helper()
	e, ok := apperr.As(err)
	if !ok {
		t.Fatalf("esperava um erro de domínio, veio %v", err)
	}
	return e
}

func TestConexaoBancoAPIVisivelNaTela(t *testing.T) {
	conta, tenant := uuid.New(), uuid.New()
	mestre := cofreMestreDeTeste(t)

	t.Run("sem integração configurada no servidor e sem conexão", func(t *testing.T) {
		out := (&Service{}).conexaoAPI(nil, conta, time.Now())
		if out.ContaBancariaID != conta || out.ID != nil || out.Conectada || out.Cifra || out.Simulado || out.Webhook != "nao_registrado" {
			t.Fatalf("estado vazio errado: %+v", out)
		}
		if out.Ambiente != bancoapi.Sandbox || !out.UsaCobranca || !out.UsaPix || !out.UsaExtrato || !out.Ativo {
			t.Fatalf("os padrões do formulário novo são sandbox e tudo ligado: %+v", out)
		}
		if len(out.Suportados) == 0 {
			t.Fatal("a lista de bancos suportados não pode sair vazia")
		}
	})

	t.Run("cofre e simulado aparecem", func(t *testing.T) {
		s := (&Service{}).ComBancosAPI(ConfigBancosAPI{Cofre: mestre, Simulado: true})
		if out := s.conexaoAPI(nil, conta, time.Now()); !out.Cifra || !out.Simulado {
			t.Fatalf("cifra e simulado: %+v", out)
		}
		s = (&Service{}).ComBancosAPI(ConfigBancosAPI{Cofre: mestre, Simulado: true, Producao: true})
		if out := s.conexaoAPI(nil, conta, time.Now()); out.Simulado {
			t.Fatal("em produção o simulado nunca vale")
		}
	})

	agora := time.Now()
	linha := func() conexaoRow {
		return conexaoRow{ID: uuid.New(), TenantID: tenant, ContaID: conta, Banco: bancoapi.BancoInter, Ambiente: "producao", Ativo: true,
			ContaAg: "0001", ContaNum: "1234-5", WebhookRotacao: 3, Atualizado: agora}
	}
	comURL := (&Service{}).ComBancosAPI(ConfigBancosAPI{Cofre: mestre, URLPublica: "https://erp.nitrous.test/"})

	t.Run("agência e conta", func(t *testing.T) {
		for _, c := range []struct{ ag, num, quer string }{
			{"0001", "1234-5", "0001 / 1234-5"}, {"", "1234-5", "1234-5"}, {"0001", "", "0001"}, {"", "", ""},
		} {
			x := linha()
			x.ContaAg, x.ContaNum = c.ag, c.num
			if got := comURL.conexaoAPI(&x, conta, time.Now()).AgenciaConta; got != c.quer {
				t.Errorf("agência %q conta %q: %q, quer %q", c.ag, c.num, got, c.quer)
			}
		}
	})

	t.Run("segredos viram só sim ou não", func(t *testing.T) {
		x := linha()
		x.segredoCif, x.appKeyCif, x.ClientIDFinal = []byte{1}, nil, "cd34"
		out := comURL.conexaoAPI(&x, conta, time.Now())
		if !out.SegredoDefinido || out.AppKeyDefinida || out.ClientIDFinal != "cd34" || !out.Conectada || out.ID == nil || *out.ID != x.ID {
			t.Fatalf("indicadores de segredo: %+v", out)
		}
	})

	t.Run("validade do certificado", func(t *testing.T) {
		// DUP-267: a mesma conta do A1 fiscal (os dias contam para cima; vencido nunca é «vencendo»), com o relógio fixo.
		relogio := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
		for _, c := range []struct {
			nome    string
			falta   time.Duration
			dias    int
			vencido bool
		}{
			{"trinta dias exatos", 30 * 24 * time.Hour, 30, false},
			{"trinta dias e meio", 30*24*time.Hour + 12*time.Hour, 31, false},
			{"meio dia", 12 * time.Hour, 1, false},
			{"instante do vencimento", 0, 0, true},
			{"venceu há meio dia", -12 * time.Hour, 0, true},
			{"venceu há dez dias e meio", -(10*24*time.Hour + 12*time.Hour), -10, true},
		} {
			x := linha()
			ate := relogio.Add(c.falta)
			x.CertValidade = &ate
			out := comURL.conexaoAPI(&x, conta, relogio)
			if out.CertificadoDias != c.dias || out.CertificadoVencido != c.vencido {
				t.Errorf("%s: dias=%d vencido=%v, quer %d %v", c.nome, out.CertificadoDias, out.CertificadoVencido, c.dias, c.vencido)
			}
		}
		x := linha()
		if out := comURL.conexaoAPI(&x, conta, relogio); out.CertificadoDias != 0 || out.CertificadoVencido {
			t.Errorf("sem certificado não há prazo: %+v", out)
		}
	})

	t.Run("endereço do aviso não mostra o token", func(t *testing.T) {
		x := linha()
		out := comURL.conexaoAPI(&x, conta, time.Now())
		quer := "https://erp.nitrous.test/v1/publico/bancos/077/" + tenant.String() + "/" + x.ID.String() + "/…"
		if out.WebhookURL != quer || out.Webhook != "nao_registrado" {
			t.Fatalf("url %q (quer %q), estado %q", out.WebhookURL, quer, out.Webhook)
		}
		token := comURL.bancos.tokenWebhook(tenant, x.ID, x.WebhookRotacao)
		if strings.Contains(out.WebhookURL, token) {
			t.Fatal("o token do endereço vazou na resposta")
		}
	})

	t.Run("situação do aviso", func(t *testing.T) {
		quando := agora
		for _, c := range []struct {
			nome string
			s    *Service
			erro string
			em   *time.Time
			quer string
		}{
			{"nunca registrado", comURL, "", nil, "nao_registrado"},
			{"registrado", comURL, "", &quando, "registrado"},
			{"erro vence o registro antigo", comURL, "banco recusou", &quando, "erro"},
			{"sem endereço https", (&Service{}).ComBancosAPI(ConfigBancosAPI{Cofre: mestre, URLPublica: "http://erp.nitrous.test"}), "banco recusou", &quando, "indisponivel"},
		} {
			x := linha()
			x.WebhookErro, x.WebhookEm = c.erro, c.em
			out := c.s.conexaoAPI(&x, conta, time.Now())
			if out.Webhook != c.quer || out.WebhookErro != c.erro {
				t.Errorf("%s: %q, quer %q", c.nome, out.Webhook, c.quer)
			}
			if c.quer == "indisponivel" && out.WebhookURL != "" {
				t.Errorf("%s: não há endereço para mostrar: %q", c.nome, out.WebhookURL)
			}
		}
	})

	t.Run("datas de teste, extrato e atualização", func(t *testing.T) {
		x := linha()
		ok, ate := false, time.Date(2026, 3, 5, 0, 0, 0, 0, time.UTC)
		x.TesteEm, x.TesteOk, x.TesteErro, x.ExtratoAte, x.ExtratoSyncEm, x.ExtratoErro, x.CobrancaSyncEm = &agora, &ok, "recusado", &ate, &agora, "falhou", &agora
		out := comURL.conexaoAPI(&x, conta, time.Now())
		if out.ExtratoAte != "2026-03-05" || out.TesteOk == nil || *out.TesteOk || out.TesteErro != "recusado" || out.ExtratoErro != "falhou" {
			t.Fatalf("campos do teste e do extrato: %+v", out)
		}
		if out.TesteEm == nil || out.ExtratoSyncEm == nil || out.CobrancaSyncEm == nil || !out.AtualizadoEm.Equal(agora) {
			t.Fatalf("instantes: %+v", out)
		}
	})
}

func TestClienteDoBancoAPartirDaConexao(t *testing.T) {
	mestre := cofreMestreDeTeste(t)
	certPEM, chavePEM := certificadoDeTeste(t, "integracao.nitrous.test")
	servico := func(simulado bool) *Service {
		return (&Service{}).ComBancosAPI(ConfigBancosAPI{Cofre: mestre, Simulado: simulado})
	}
	linha := func(s *Service, banco string) *conexaoRow {
		c := &conexaoRow{ID: uuid.New(), TenantID: uuid.New(), ContaID: uuid.New(), Banco: banco, Ambiente: bancoapi.Sandbox, Ativo: true,
			ContaAg: "0001", ContaNum: "1234-5", Atualizado: time.Now()}
		selar := func(v, campo string) []byte {
			b, err := s.bancos.cofre.Cifrar([]byte(v), aad(c.TenantID, c.ContaID, campo))
			if err != nil {
				t.Fatal(err)
			}
			return b
		}
		c.clienteCif, c.segredoCif = selar("cliente", "client_id"), selar("segredo", "client_secret")
		c.certCif, c.chaveCif = selar(certPEM, "certificado"), selar(chavePEM, "chave")
		c.appKeyCif = selar("chave-do-app", "app_key")
		return c
	}

	t.Run("sem chave mestra", func(t *testing.T) {
		for _, s := range []*Service{{}, (&Service{}).ComBancosAPI(ConfigBancosAPI{})} {
			b, err := s.clienteDe(&conexaoRow{})
			if b != nil || !strings.Contains(erroDeDominio(t, err).Msg, "NITROUS_FISCAL_KEY") {
				t.Fatalf("sem cofre: %v %v", b, err)
			}
		}
	})

	t.Run("monta, guarda em cache e refaz quando a conexão muda", func(t *testing.T) {
		s := servico(true)
		c := linha(s, bancoapi.BancoInter)
		primeiro, err := s.clienteDe(c)
		if err != nil || primeiro.Codigo() != bancoapi.BancoInter {
			t.Fatalf("cliente: %v %v", primeiro, err)
		}
		if de, _ := s.clienteDe(c); de != primeiro {
			t.Fatal("a mesma versão usa o cliente guardado")
		}
		c.Atualizado = c.Atualizado.Add(time.Second)
		segundo, err := s.clienteDe(c)
		if err != nil || segundo == primeiro {
			t.Fatalf("conexão alterada pede cliente novo: %v", err)
		}
		c.ContaNum = "9999-0"
		if terceiro, err := s.clienteDe(c); err != nil || terceiro == segundo {
			t.Fatalf("mudar a conta bancária pede cliente novo: %v", err)
		}
	})

	t.Run("cliente real só é montado", func(t *testing.T) {
		s := servico(false)
		b, err := s.clienteDe(linha(s, bancoapi.BancoInter))
		if err != nil || b.Codigo() != bancoapi.BancoInter {
			t.Fatalf("cliente real: %v %v", b, err)
		}
	})

	t.Run("banco sem integração", func(t *testing.T) {
		s := servico(false)
		b, err := s.clienteDe(linha(s, "999"))
		if b != nil || erroDeDominio(t, err).Msg != "o banco 999 ainda não tem integração por API." {
			t.Fatalf("banco desconhecido: %v", err)
		}
	})

	t.Run("credencial cifrada para outra conta não abre", func(t *testing.T) {
		for _, campo := range []string{"client_id", "client_secret", "certificado", "chave", "app_key"} {
			s := servico(true)
			c := linha(s, bancoapi.BancoInter)
			alheio, err := s.bancos.cofre.Cifrar([]byte("x"), aad(c.TenantID, uuid.New(), campo))
			if err != nil {
				t.Fatal(err)
			}
			switch campo {
			case "client_id":
				c.clienteCif = alheio
			case "client_secret":
				c.segredoCif = alheio
			case "certificado":
				c.certCif = alheio
			case "chave":
				c.chaveCif = alheio
			case "app_key":
				c.appKeyCif = alheio
			}
			b, err := s.clienteDe(c)
			if b != nil || !strings.HasPrefix(erroDeDominio(t, err).Msg, "Não foi possível ler as credenciais armazenadas.") {
				t.Errorf("%s trocado: %v %v", campo, b, err)
			}
		}
	})

	t.Run("banco com certificado obrigatório sem certificado", func(t *testing.T) {
		s := servico(true)
		c := linha(s, bancoapi.BancoInter)
		c.certCif, c.chaveCif = nil, nil
		if b, err := s.clienteDe(c); b != nil || !strings.Contains(erroDeDominio(t, err).Msg, "não formam um par válido") {
			t.Fatalf("sem certificado: %v %v", b, err)
		}
	})

	t.Run("uso da conexão", func(t *testing.T) {
		s := servico(true)
		ontem, amanha := time.Now().Add(-24*time.Hour), time.Now().Add(24*time.Hour)
		semAPI, desligado, vencido := "não tem a integração por API ativa", "Este recurso está desativado", "O certificado da integração venceu"
		for _, c := range []struct {
			nome    string
			muda    func(*conexaoRow)
			recurso string
			erro    string
		}{
			{"inativa", func(c *conexaoRow) { c.Ativo = false }, "cobranca", semAPI},
			{"cobrança desligada", func(c *conexaoRow) {}, "cobranca", desligado},
			{"pix desligado", func(c *conexaoRow) {}, "pix", desligado},
			{"extrato desligado", func(c *conexaoRow) {}, "extrato", desligado},
			{"cobrança ativada", func(c *conexaoRow) { c.UsaCobranca = true }, "cobranca", ""},
			{"pix ligado", func(c *conexaoRow) { c.UsaPix = true }, "pix", ""},
			{"extrato ligado", func(c *conexaoRow) { c.UsaExtrato = true }, "extrato", ""},
			{"teste da conexão não pede recurso", func(c *conexaoRow) {}, "", ""},
			{"certificado vencido", func(c *conexaoRow) { c.CertValidade = &ontem }, "", vencido},
			{"certificado em dia", func(c *conexaoRow) { c.CertValidade = &amanha }, "", ""},
		} {
			x := linha(s, bancoapi.BancoInter)
			c.muda(x)
			de, b, err := s.clienteDaConexao(x, c.recurso)
			if c.erro == "" {
				if err != nil || b == nil || de != x {
					t.Errorf("%s: %v", c.nome, err)
				}
				continue
			}
			if b != nil || de != nil || !strings.Contains(erroDeDominio(t, err).Msg, c.erro) {
				t.Errorf("%s: %v", c.nome, err)
			}
		}
		if _, _, err := s.clienteDaConexao(nil, ""); !strings.Contains(erroDeDominio(t, err).Msg, semAPI) {
			t.Errorf("sem conexão: %v", err)
		}
	})
}

func TestErroDoBancoNaoVazaDetalhe(t *testing.T) {
	if erroDoBanco(nil) != nil {
		t.Fatal("sem erro não há mensagem")
	}
	proprio := apperr.Conflict("já traduzido")
	if erroDoBanco(proprio) != proprio {
		t.Fatal("erro de domínio passa como está")
	}
	credenciais := "O banco recusou as credenciais."
	limite := "O banco limitou o número de chamadas"
	fora := "O banco está indisponível no momento."
	generico := "Não foi possível comunicar com o banco. Tente novamente."
	for _, c := range []struct {
		nome   string
		erro   error
		prefix string
		codigo string
	}{
		{"não autorizado embrulhado", fmt.Errorf("%w: token abc123", bancoapi.ErrNaoAutorizado), credenciais, "banco_parar"},
		{"401 do banco", &bancoapi.ErroBanco{Status: 401, Mensagem: "nada"}, credenciais, "banco_parar"},
		{"403 do banco", &bancoapi.ErroBanco{Status: 403}, credenciais, "banco_parar"},
		{"429 do banco", &bancoapi.ErroBanco{Status: 429}, limite, "banco_parar"},
		{"limite embrulhado", fmt.Errorf("x: %w", bancoapi.ErrLimite), limite, "banco_parar"},
		{"503 do banco", &bancoapi.ErroBanco{Status: 503, Mensagem: "stack trace"}, fora, "banco_parar"},
		{"rede fora", fmt.Errorf("%w: 10.0.0.1 recusou", bancoapi.ErrIndisponivel), fora, "banco_parar"},
		{"recusa com mensagem", fmt.Errorf("emitir: %w", &bancoapi.ErroBanco{Status: 400, Mensagem: "CEP inválido"}), "O banco recusou o pedido: CEP inválido", ""},
		{"recusa sem mensagem", &bancoapi.ErroBanco{Status: 400}, generico, ""},
		{"erro qualquer", errors.New("dial tcp 10.0.0.1:443: segredo=abc123"), generico, ""},
	} {
		e := erroDeDominio(t, erroDoBanco(c.erro))
		if !strings.HasPrefix(e.Msg, c.prefix) || e.Code != c.codigo || e.Kind != apperr.KindConflict {
			t.Errorf("%s: %q (código %q)", c.nome, e.Msg, e.Code)
		}
		if strings.Contains(e.Msg, "abc123") || strings.Contains(e.Msg, "10.0.0.1") || strings.Contains(e.Msg, "stack trace") {
			t.Errorf("%s: detalhe interno vazou: %q", c.nome, e.Msg)
		}
	}
}

func TestPEMDoPFXDoBanco(t *testing.T) {
	novo := func(cn string, pai *x509.Certificate, chavePai *ecdsa.PrivateKey) (*x509.Certificate, *ecdsa.PrivateKey) {
		chave, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		m := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: cn},
			NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour), BasicConstraintsValid: true, IsCA: pai == nil}
		if pai == nil {
			m.KeyUsage, pai, chavePai = x509.KeyUsageCertSign, m, chave
		}
		der, err := x509.CreateCertificate(rand.Reader, m, pai, &chave.PublicKey, chavePai)
		if err != nil {
			t.Fatal(err)
		}
		c, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		return c, chave
	}
	ac, chaveAC := novo("AC de teste", nil, nil)
	folha, chave := novo("empresa.nitrous.test", ac, chaveAC)
	const senha = "senha-do-arquivo"
	dados, err := pkcs12.Modern.Encode(chave, folha, []*x509.Certificate{ac}, senha)
	if err != nil {
		t.Fatal(err)
	}
	b64 := base64.StdEncoding.EncodeToString(dados)

	t.Run("converte com a folha primeiro e a cadeia depois", func(t *testing.T) {
		certPEM, chavePEM, err := pemDoPFX("\n "+b64+" \n", senha)
		if err != nil {
			t.Fatal(err)
		}
		par, err := tls.X509KeyPair([]byte(certPEM), []byte(chavePEM))
		if err != nil {
			t.Fatalf("o par não fecha: %v", err)
		}
		if len(par.Certificate) != 2 || string(par.Certificate[0]) != string(folha.Raw) || string(par.Certificate[1]) != string(ac.Raw) {
			t.Fatalf("ordem da cadeia errada: %d certificados", len(par.Certificate))
		}
		bloco, resto := pem.Decode([]byte(chavePEM))
		if bloco == nil || bloco.Type != "PRIVATE KEY" || len(resto) != 0 {
			t.Fatalf("a chave sai em PKCS#8: %q", chavePEM[:min(40, len(chavePEM))])
		}
		if strings.Contains(certPEM+chavePEM, senha) {
			t.Fatal("a senha não pode ir para o resultado")
		}
	})

	for _, c := range []struct{ nome, b64, senha, msg string }{
		{"não é base64", "%%%", senha, "Arquivo .pfx inválido."},
		{"senha errada", b64, "errada", "Não foi possível abrir o arquivo .pfx/.p12"},
		{"sem senha", b64, "", "Não foi possível abrir o arquivo .pfx/.p12"},
		{"vazio", "", senha, "Não foi possível abrir o arquivo .pfx/.p12"},
		{"outro arquivo", base64.StdEncoding.EncodeToString([]byte("isto não é um pfx")), senha, "Não foi possível abrir o arquivo .pfx/.p12"},
	} {
		certPEM, chavePEM, err := pemDoPFX(c.b64, c.senha)
		if certPEM != "" || chavePEM != "" {
			t.Errorf("%s: saiu material", c.nome)
		}
		if got := erroDeDominio(t, err).Fields["certificado_pfx"]; !strings.HasPrefix(got, c.msg) {
			t.Errorf("%s: %q", c.nome, got)
		}
	}
}

func TestEnderecoDoAvisoDoMercadoPago(t *testing.T) {
	cofre, err := integracoes.NovoCofre(cofreMestreDeTeste(t))
	if err != nil {
		t.Fatal(err)
	}
	tenant, conexao := uuid.New(), uuid.New()
	servico := func(publica string, simulado bool, c *integracoes.Cofre) *Service {
		i := integracoes.New(nil, c)
		i.ConfigurarOAuth(publica, "")
		return &Service{mp: &mpIntegracao{ConfigMP{Integracoes: i, Simulado: simulado}}}
	}
	for _, c := range []struct {
		nome, publica string
		simulado      bool
		base          string // vazio: não há endereço utilizável
	}{
		{"https", "https://erp.nitrous.test", false, "https://erp.nitrous.test"},
		{"barra no fim", "https://erp.nitrous.test/", false, "https://erp.nitrous.test"},
		{"http em produção", "http://erp.nitrous.test", false, ""},
		{"http no simulado", "http://localhost:8080", true, "http://localhost:8080"},
		{"não configurado", "", false, ""},
		{"não configurado no simulado", "", true, ""},
		{"outro esquema no simulado", "ftp://erp.nitrous.test", true, ""},
	} {
		s := servico(c.publica, c.simulado, cofre)
		if got := s.mpAvisoURL(uuid.Nil, conexao, 1); got != c.base {
			t.Errorf("%s: sonda sem empresa %q, quer %q", c.nome, got, c.base)
		}
		got := s.mpAvisoURL(tenant, conexao, 2)
		if c.base == "" {
			if got != "" {
				t.Errorf("%s: não devia haver endereço: %q", c.nome, got)
			}
			continue
		}
		prefixo := c.base + "/v1/publico/integracoes/mp/" + tenant.String() + "/" + conexao.String() + "/"
		tok, ok := strings.CutPrefix(got, prefixo)
		if !ok {
			t.Errorf("%s: %q não começa com %q", c.nome, got, prefixo)
			continue
		}
		if rot, ok := s.mp.Integracoes.ConferirAviso(mercadopago.Provedor, tenant, conexao, tok); !ok || rot != 2 {
			t.Errorf("%s: o token do endereço não confere: %d %v", c.nome, rot, ok)
		}
		if _, ok := s.mp.Integracoes.ConferirAviso(mercadopago.Provedor, uuid.New(), conexao, tok); ok {
			t.Errorf("%s: o token não pode valer para outra empresa", c.nome)
		}
	}
	if got := servico("https://erp.nitrous.test", false, nil).mpAvisoURL(tenant, conexao, 1); got != "" {
		t.Errorf("sem chave mestra não há token nem endereço: %q", got)
	}
}
