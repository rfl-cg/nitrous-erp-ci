package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func prodValida() Config {
	return Config{
		Env:              "prod",
		SMTPAddr:         "smtp.nitrous.test:587",
		JWTSecret:        strings.Repeat("a", 48),
		FiscalKey:        "MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDE=",
		DatabaseURL:      "postgres://nitrous_app:x9f2@nitrous-postgres:5432/nitrous?sslmode=disable",
		DatabaseAdminURL: "postgres://nitrous:y7k1@nitrous-postgres:5432/nitrous?sslmode=disable",
		DatabaseSysURL:   "postgres://nitrous_sys:s3c9@nitrous-postgres:5432/nitrous?sslmode=disable",
		PublicURL:        "https://erp.exemplo.com.br",
		AppURL:           "https://erp.exemplo.com.br",
		FiscalEmissor:    "sefaz",
	}
}

func TestValidateSMTPProducao(t *testing.T) {
	c := prodValida()
	c.SMTPAddr = " "
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_SMTP_ADDR") {
		t.Fatalf("produção sem SMTP: %v", err)
	}
}

func TestValidate(t *testing.T) {
	if err := prodValida().Validate(); err != nil {
		t.Fatalf("produção bem configurada recusada: %v", err)
	}
	if err := (Config{Env: "dev", JWTSecret: jwtSecretDev}).Validate(); err != nil {
		t.Fatalf("dev não valida nada: %v", err)
	}

	casos := map[string]func(*Config){
		"NITROUS_JWT_SECRET":          func(c *Config) { c.JWTSecret = jwtSecretDev },
		"32 caracteres":               func(c *Config) { c.JWTSecret = "curto" },
		"NITROUS_FISCAL_KEY":          func(c *Config) { c.FiscalKey = "" },
		"NITROUS_DATABASE_URL":        func(c *Config) { c.DatabaseURL = "postgres://nitrous_app:nitrous_app@postgres:5432/nitrous" }, // banco-teste:ok variável de configuração da API (compose), não o banco de teste
		"NITROUS_DATABASE_ADMIN_URL":  func(c *Config) { c.DatabaseAdminURL = "postgres://nitrous:senha@localhost:5433/nitrous" },
		"NITROUS_DATABASE_SYS_URL":    func(c *Config) { c.DatabaseSysURL = "postgres://nitrous:y7k1@nitrous-postgres:5432/nitrous" },
		"NITROUS_PUBLIC_API_URL":      func(c *Config) { c.PublicURL = "http://erp.exemplo.com.br" },
		"NITROUS_APP_URL":             func(c *Config) { c.AppURL = "http://localhost:5173" },
		"simulado":                    func(c *Config) { c.FiscalEmissor = "simulado" },
		"NITROUS_CONSULTAS_FAKE":      func(c *Config) { c.ConsultasFake = true },
		"NITROUS_MAPAS_FAKE":          func(c *Config) { c.MapasFake = true },
		"NITROUS_VALHALLA_URL":        func(c *Config) { c.Roteador = "valhalla" },
		"NITROUS_PHOTON_URL":          func(c *Config) { c.Geocodificador = "photon" },
		"NITROUS_ROTEADOR deve":       func(c *Config) { c.Roteador = "google" },
		"NITROUS_BANCO_ITAU_URL":      func(c *Config) { c.BancoItauURL = "http://127.0.0.1:1" },
		"NITROUS_BANCO_C6_URL":        func(c *Config) { c.BancoC6URL = "http://127.0.0.1:1" },
		"NITROUS_BANCOS_API_SIMULADO": func(c *Config) { c.BancosAPISimulado = true },
	}
	for esperado, muda := range casos {
		c := prodValida()
		muda(&c)
		err := c.Validate()
		if err == nil || !strings.Contains(err.Error(), esperado) {
			t.Errorf("%s: esperava erro, veio %v", esperado, err)
		}
	}

	c := prodValida()
	c.JWTSecret, c.FiscalKey, c.AppURL = "", "", "http://x"
	if n := strings.Count(c.Validate().Error(), "\n") + 1; n != 3 {
		t.Errorf("deveria listar os 3 problemas de uma vez, listou %d", n)
	}
}

// A chave do cofre precisa ser base64 de exatamente 32 bytes: vazia, hexadecimal (o erro comum de quem usa
// `openssl rand -hex 32`) ou de outro tamanho derrubam a subida em produção, em vez de falhar no primeiro upload do certificado.
func TestValidateFiscalKeyDeProducao(t *testing.T) {
	invalidas := map[string]string{
		"vazia":                "",
		"hexadecimal de 64":    strings.Repeat("ab", 32),
		"base64 de 16 bytes":   "MDEyMzQ1Njc4OTAxMjM0NQ==",
		"base64 de 33 bytes":   "MDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzNDU2Nzg5MDEy",
		"texto fora do base64": "isto não é base64!",
	}
	for nome, chave := range invalidas {
		c := prodValida()
		c.FiscalKey = chave
		err := c.Validate()
		if err == nil || !strings.Contains(err.Error(), "NITROUS_FISCAL_KEY") {
			t.Errorf("chave %s: esperava recusa com NITROUS_FISCAL_KEY, veio %v", nome, err)
		}
	}
}

func TestValidateAmbienteConhecido(t *testing.T) {
	for _, env := range []string{"dev", "test", "ci", "prod"} {
		c := prodValida()
		c.Env = env
		if err := c.Validate(); err != nil {
			t.Errorf("NITROUS_ENV=%s deveria valer: %v", env, err)
		}
	}
	for _, env := range []string{"", "production", "Prod", "staging", "producao", "homolog"} {
		err := (Config{Env: env}).Validate()
		if err == nil || !strings.Contains(err.Error(), "NITROUS_ENV") {
			t.Errorf("NITROUS_ENV=%q: esperava recusa, veio %v", env, err)
		}
	}
}

// NITROUS_CONSULTAS_FAKE: "true" (como na CI) e "1" ligam as consultas falsas; "false", vazio e texto qualquer deixam desligadas.
func TestConsultasFakeAceitaValoresDeLigado(t *testing.T) {
	casos := map[string]bool{"1": true, "true": true, "TRUE": true, " yes ": true, "sim": true, "on": true, "false": false, "0": false, "": false, "talvez": false}
	for valor, esperado := range casos {
		t.Setenv("NITROUS_CONSULTAS_FAKE", valor)
		if got := Load().ConsultasFake; got != esperado {
			t.Errorf("NITROUS_CONSULTAS_FAKE=%q: %v, esperava %v", valor, got, esperado)
		}
	}
}

// Consultas falsas só valem fora de produção.
func TestValidateConsultasFakeForaDeProducao(t *testing.T) {
	c := Config{Env: "test", ConsultasFake: true}
	if err := c.Validate(); err != nil {
		t.Fatalf("consultas falsas em test deveriam valer: %v", err)
	}
}

// NITROUS_DFE_INTERVALO_MIN: vazio, texto ou negativo valem o padrão (60); 0 desliga a consulta agendada.
func TestDFeIntervaloMin(t *testing.T) {
	casos := map[string]int{"": DFeIntervaloMinPadrao, "15": 15, "0": 0, "-5": DFeIntervaloMinPadrao, "abc": DFeIntervaloMinPadrao}
	for valor, esperado := range casos {
		t.Setenv("NITROUS_DFE_INTERVALO_MIN", valor)
		if got := Load().DFeIntervaloMin; got != esperado {
			t.Errorf("NITROUS_DFE_INTERVALO_MIN=%q: %d, esperava %d", valor, got, esperado)
		}
	}
}

func TestFiscalNFCeQRVersao(t *testing.T) {
	t.Setenv("NITROUS_ENV", "test")
	for _, tc := range []struct {
		env, versao string
		valido      bool
	}{
		{"", "", true},
		{"2", "2", true},
		{"3", "3", true},
		{"03", "03", false},
	} {
		t.Setenv("NITROUS_FISCAL_NFCE_QR_VERSAO", tc.env)
		c := Load()
		if c.FiscalQRVersao != tc.versao || (c.Validate() == nil) != tc.valido {
			t.Fatalf("configuração inesperada para %q: versão %q, erro %v", tc.env, c.FiscalQRVersao, c.Validate())
		}
	}
}

// Mercado Livre (CV-03): os endereços da API só trocam fora de produção; o par client_id/secret vem junto.
func TestValidateMercadoLivre(t *testing.T) {
	c := prodValida()
	c.MLClientID, c.MLClientSecret = "123", "segredo"
	if err := c.Validate(); err != nil {
		t.Fatalf("aplicativo configurado deveria valer: %v", err)
	}
	c.MLAPIURL = "http://127.0.0.1:9999"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_ML_API_URL") {
		t.Fatalf("URL trocada em produção deveria ser recusada: %v", err)
	}
	c = prodValida()
	c.MLClientID = "123"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_ML_CLIENT_SECRET") {
		t.Fatalf("client_id sem secret deveria ser recusado: %v", err)
	}
	c = prodValida()
	c.Env, c.MLAPIURL, c.MLAuthURL = "dev", "http://127.0.0.1:9999", "http://127.0.0.1:9999"
	if err := c.Validate(); err != nil {
		t.Fatalf("fora de produção a URL pode ser trocada: %v", err)
	}
}

// Mercado Pago (MP-01): o servidor falso e os endereços trocados só valem fora de produção; client id e secret vêm juntos e
// CON-01: o servidor falso da Stone e o endereço trocado não valem em produção (o conector falaria com um falso).
func TestValidateStone(t *testing.T) {
	if err := prodValida().Validate(); err != nil {
		t.Fatalf("produção válida: %v", err)
	}
	for nome, mod := range map[string]func(*Config){
		"api":   func(c *Config) { c.StoneAPIURL = "http://127.0.0.1:9" },
		"falso": func(c *Config) { c.StoneFalso = true },
	} {
		c := prodValida()
		mod(&c)
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_STONE_FALSO") {
			t.Fatalf("%s em produção deveria ser recusado: %v", nome, err)
		}
	}
}

// o aplicativo configurado exige a assinatura secreta dos avisos.
func TestValidateMercadoPago(t *testing.T) {
	c := prodValida()
	c.MPClientID, c.MPClientSecret, c.MPWebhookSecret = "1", "segredo", strings.Repeat("a", 32)
	if err := c.Validate(); err != nil {
		t.Fatalf("aplicativo configurado deveria valer: %v", err)
	}
	for nome, mod := range map[string]func(*Config){
		"api":     func(c *Config) { c.MPAPIURL = "http://127.0.0.1:9" },
		"auth":    func(c *Config) { c.MPAuthURL = "http://127.0.0.1:9" },
		"falso":   func(c *Config) { c.MPFalso = true },
		"entrega": func(c *Config) { c.MPFalsoEntrega = "http://127.0.0.1:8080" },
	} {
		c := prodValida()
		mod(&c)
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_MP_FALSO") {
			t.Fatalf("%s em produção deveria ser recusado: %v", nome, err)
		}
	}
	c = prodValida()
	c.MPClientID = "1"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_MP_CLIENT_SECRET") {
		t.Fatalf("client_id sem secret: %v", err)
	}
	c = prodValida()
	c.MPClientID, c.MPClientSecret = "1", "s"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_MP_WEBHOOK_SECRET") {
		t.Fatalf("sem assinatura secreta: %v", err)
	}
	c = prodValida()
	c.Env, c.MPFalso, c.MPAPIURL = "dev", true, "http://127.0.0.1:9"
	if err := c.Validate(); err != nil {
		t.Fatalf("fora de produção o falso vale: %v", err)
	}
}

// Shopee (CV-07): os endereços da API só trocam fora de produção; o par partner_id/partner_key vem junto.
func TestValidateShopee(t *testing.T) {
	c := prodValida()
	c.ShopeePartnerID, c.ShopeePartnerKey = "1000123", "segredo"
	if err := c.Validate(); err != nil {
		t.Fatalf("aplicativo configurado deveria valer: %v", err)
	}
	for _, f := range []func(*Config){func(c *Config) { c.ShopeeAPIURL = "http://127.0.0.1:9999" }, func(c *Config) { c.ShopeeAuthURL = "http://127.0.0.1:9999" }} {
		c = prodValida()
		c.ShopeePartnerID, c.ShopeePartnerKey = "1000123", "segredo"
		f(&c)
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_SHOPEE_API_URL") {
			t.Fatalf("URL trocada em produção deveria ser recusada: %v", err)
		}
	}
	c = prodValida()
	c.ShopeePartnerID = "1000123"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_SHOPEE_PARTNER_KEY") {
		t.Fatalf("partner_id sem chave deveria ser recusado: %v", err)
	}
	// Nuvemshop (CON-04): endereços de teste recusados em produção; app_id e segredo vêm juntos
	for _, f := range []func(*Config){func(c *Config) { c.NuvemshopAPIURL = "http://127.0.0.1:9999" }, func(c *Config) { c.NuvemshopSiteURL = "http://127.0.0.1:9999" }, func(c *Config) { c.NuvemshopTokenURL = "http://127.0.0.1:9999" }} {
		c = prodValida()
		c.NuvemshopAppID, c.NuvemshopClientSecret = "9001", "segredo"
		f(&c)
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_NUVEMSHOP_API_URL") {
			t.Fatalf("URL da Nuvemshop trocada em produção deveria ser recusada: %v", err)
		}
	}
	// Shopify (CON-04b): idem
	for _, f := range []func(*Config){func(c *Config) { c.ShopifyBaseURL = "http://127.0.0.1:9999" }, func(c *Config) { c.ShopifySiteURL = "http://127.0.0.1:9999" }} {
		c = prodValida()
		c.ShopifyClientID, c.ShopifyClientSecret = "cid", "segredo"
		f(&c)
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_SHOPIFY_BASE_URL") {
			t.Fatalf("URL da Shopify trocada em produção deveria ser recusada: %v", err)
		}
	}
	c = prodValida()
	c.ShopifyClientID = "cid"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_SHOPIFY_CLIENT_SECRET") {
		t.Fatalf("client_id sem segredo deveria ser recusado: %v", err)
	}
	// Tray (CON-04c): idem, e a chave dos avisos é obrigatória (a Tray não assina)
	for _, f := range []func(*Config){func(c *Config) { c.TrayBaseURL = "http://127.0.0.1:9999" }, func(c *Config) { c.TraySiteURL = "http://127.0.0.1:9999" }} {
		c = prodValida()
		c.TrayConsumerKey, c.TrayConsumerSecret, c.TrayAvisosSegredo = "ck", "cs", "uma-chave-bem-comprida-123-com-mais-de-32-caracteres"
		f(&c)
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_TRAY_BASE_URL") {
			t.Fatalf("URL da Tray trocada em produção deveria ser recusada: %v", err)
		}
	}
	c = prodValida()
	c.TrayConsumerKey = "ck"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_TRAY_CONSUMER_SECRET") {
		t.Fatalf("consumer_key sem segredo deveria ser recusado: %v", err)
	}
	c = prodValida()
	c.TrayConsumerKey, c.TrayConsumerSecret = "ck", "cs"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_TRAY_AVISOS_SEGREDO") {
		t.Fatalf("Tray sem chave dos avisos deveria ser recusada: %v", err)
	}
	c = prodValida()
	c.TrayConsumerKey, c.TrayConsumerSecret, c.TrayAvisosSegredo = "ck", "cs", "uma-chave-bem-comprida-123-com-mais-de-32-caracteres"
	if err := c.Validate(); err != nil {
		t.Fatalf("Tray completa em produção deveria valer: %v", err)
	}
	c = prodValida()
	c.NuvemshopAppID = "9001"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_NUVEMSHOP_CLIENT_SECRET") {
		t.Fatalf("app_id sem segredo deveria ser recusado: %v", err)
	}
	c = prodValida()
	c.Env, c.ShopeeAPIURL, c.ShopeeAuthURL = "dev", "http://127.0.0.1:9999", "http://127.0.0.1:9999"
	if err := c.Validate(); err != nil {
		t.Fatalf("fora de produção a URL pode ser trocada: %v", err)
	}
}

// Magalu (CON-05): endereços só fora de produção; id e segredo vêm juntos e exigem o segredo do webhook.
func TestValidateMagalu(t *testing.T) {
	c := prodValida()
	c.MagaluClientID, c.MagaluClientSecret, c.MagaluWebhookSecret = "id", "segredo", "wh"
	if err := c.Validate(); err != nil {
		t.Fatalf("aplicativo configurado deveria valer: %v", err)
	}
	for _, f := range []func(*Config){func(c *Config) { c.MagaluAPIURL = "http://x" }, func(c *Config) { c.MagaluAuthURL = "http://x" }, func(c *Config) { c.MagaluTokenURL = "http://x" }} {
		c = prodValida()
		f(&c)
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_MAGALU_API_URL") {
			t.Fatalf("URL trocada em produção deveria ser recusada: %v", err)
		}
	}
	c = prodValida()
	c.MagaluClientID = "id"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_MAGALU_CLIENT_SECRET") {
		t.Fatalf("id sem segredo deveria ser recusado: %v", err)
	}
	c = prodValida()
	c.MagaluClientID, c.MagaluClientSecret = "id", "segredo"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_MAGALU_WEBHOOK_SECRET") {
		t.Fatalf("sem o segredo do webhook deveria ser recusado: %v", err)
	}
	c = prodValida()
	c.Env, c.MagaluAPIURL = "dev", "http://127.0.0.1:9999"
	if err := c.Validate(); err != nil {
		t.Fatalf("fora de produção a URL pode ser trocada: %v", err)
	}
}

// Amazon (CON-05b): endereços só fora de produção; application_id, client id e secret vêm juntos.
func TestValidateAmazon(t *testing.T) {
	c := prodValida()
	c.AmazonAppID, c.AmazonClientID, c.AmazonClientSecret = "app", "id", "segredo"
	if err := c.Validate(); err != nil {
		t.Fatalf("aplicativo configurado deveria valer: %v", err)
	}
	for _, f := range []func(*Config){func(c *Config) { c.AmazonAPIURL = "http://x" }, func(c *Config) { c.AmazonAuthURL = "http://x" }, func(c *Config) { c.AmazonTokenURL = "http://x" }} {
		c = prodValida()
		f(&c)
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_AMAZON_API_URL") {
			t.Fatalf("URL trocada em produção deveria ser recusada: %v", err)
		}
	}
	for _, f := range []func(*Config){func(c *Config) { c.AmazonClientID = "id" }, func(c *Config) { c.AmazonAppID, c.AmazonClientSecret = "app", "s" }} {
		c = prodValida()
		f(&c)
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_AMAZON_APP_ID") {
			t.Fatalf("credenciais incompletas deveriam ser recusadas: %v", err)
		}
	}
	c = prodValida()
	c.Env, c.AmazonAPIURL = "dev", "http://127.0.0.1:9999"
	if err := c.Validate(); err != nil {
		t.Fatalf("fora de produção a URL pode ser trocada: %v", err)
	}
}

func TestValidateWhatsApp(t *testing.T) {
	c := prodValida()
	c.WhatsAppProvedor = "simulado"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "simulado") {
		t.Fatalf("WhatsApp simulado em produção deveria ser recusado: %v", err)
	}
	c.WhatsAppProvedor = "evolution"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_WHATSAPP_EVOLUTION_KEY") {
		t.Fatalf("Evolution sem chave deveria ser recusada: %v", err)
	}
	c.WhatsAppEvolutionURL, c.WhatsAppEvolutionKey, c.WhatsAppInstancia = "http://nitrous-evolution:8080", "k", "nitrous"
	if err := c.Validate(); err != nil {
		t.Fatalf("Evolution completa deveria valer: %v", err)
	}
	c.WhatsAppEvolutionURL = "nitrous-evolution"
	if err := c.Validate(); err == nil {
		t.Fatal("URL sem esquema deveria ser recusada")
	}
	for _, u := range []string{"http://evolution.exemplo.com:8080", "http://203.0.113.9:8080"} {
		c.WhatsAppEvolutionURL = u
		if err := c.Validate(); err == nil {
			t.Fatalf("http para host público deveria ser recusado: %s", u)
		}
	}
	for _, u := range []string{"https://evolution.exemplo.com", "http://localhost:8080", "http://10.0.0.5:8080", "http://172.18.0.3:8080"} {
		c.WhatsAppEvolutionURL = u
		if err := c.Validate(); err != nil {
			t.Fatalf("%s deveria valer: %v", u, err)
		}
	}
	c.Env, c.WhatsAppProvedor = "dev", "simulado"
	if err := c.Validate(); err != nil {
		t.Fatalf("simulado fora de produção deveria valer: %v", err)
	}
	c.WhatsAppProvedor = "twilio"
	if err := c.Validate(); err == nil {
		t.Fatal("provedor desconhecido deveria ser recusado")
	}
}

func TestListaEmails(t *testing.T) {
	got := listaEmails(" A@x.com, b@x.com ,a@X.com,,")
	if len(got) != 2 || got[0] != "a@x.com" || got[1] != "b@x.com" {
		t.Fatal(got)
	}
}

func TestValidateMelhorEnvio(t *testing.T) {
	c := prodValida()
	if err := c.Validate(); err != nil {
		t.Fatalf("sem o aplicativo (aguardando credenciais) vale: %v", err)
	}
	c.MEClientID, c.MEClientSecret, c.MEContato = "1", "segredo", "tecnico@nitrous.test"
	if err := c.Validate(); err != nil {
		t.Fatalf("aplicativo com e-mail técnico deveria valer: %v", err)
	}
	c.MEContato = ""
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_ME_CONTATO_EMAIL") {
		t.Fatalf("credenciais sem e-mail técnico: %v", err)
	}
	c = prodValida()
	c.MESandboxClientID, c.MESandboxClientSecret = "1", "s"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_ME_CONTATO_EMAIL") {
		t.Fatalf("par do sandbox sem e-mail técnico: %v", err)
	}
	c = prodValida()
	c.MEClientID = "1"
	c.MEContato = "t@nitrous.test"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_ME_CLIENT_ID") {
		t.Fatalf("client_id sem secret: %v", err)
	}
	for nome, mod := range map[string]func(*Config){
		"api":   func(c *Config) { c.MEAPIURL = "http://127.0.0.1:9" },
		"auth":  func(c *Config) { c.MEAuthURL = "http://127.0.0.1:9" },
		"falso": func(c *Config) { c.MEFalso = true },
	} {
		c := prodValida()
		mod(&c)
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_ME_FALSO") {
			t.Fatalf("%s em produção deveria ser recusado: %v", nome, err)
		}
	}
	for nome, mod := range map[string]func(*Config){
		"api":   func(c *Config) { c.CorreiosAPIURL = "http://127.0.0.1:9" },
		"falso": func(c *Config) { c.CorreiosFalso = true },
	} {
		c := prodValida()
		mod(&c)
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_CORREIOS_FALSO") {
			t.Fatalf("correios %s em produção deveria ser recusado: %v", nome, err)
		}
	}
	for nome, mod := range map[string]func(*Config){
		"api":   func(c *Config) { c.JadlogAPIURL = "http://127.0.0.1:9" },
		"falso": func(c *Config) { c.JadlogFalso = true },
	} {
		c := prodValida()
		mod(&c)
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_JADLOG_FALSO") {
			t.Fatalf("jadlog %s em produção deveria ser recusado: %v", nome, err)
		}
	}
}

// Segredo de webhook da Brevo e do Mercado Pago com menos de 32 caracteres: recusado só em produção.
func TestValidateSegredoDeWebhookCurto(t *testing.T) {
	campos := map[string]func(*Config, string){
		"NITROUS_SMTP_BREVO_WEBHOOK_SECRET": func(c *Config, v string) { c.SMTPBrevoWebhookSecret = v },
		"NITROUS_MP_WEBHOOK_SECRET":         func(c *Config, v string) { c.MPWebhookSecret = v },
	}
	for nome, poe := range campos {
		c := prodValida()
		poe(&c, strings.Repeat("s", 31))
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), nome+": use pelo menos 32 caracteres") {
			t.Errorf("%s com 31 caracteres em produção: %v", nome, err)
		}
		c = prodValida()
		poe(&c, strings.Repeat("s", 32))
		if err := c.Validate(); err != nil {
			t.Errorf("%s com 32 caracteres: %v", nome, err)
		}
		c = prodValida()
		c.Env = "dev"
		poe(&c, "curto")
		if err := c.Validate(); err != nil {
			t.Errorf("%s curto fora de produção deveria passar: %v", nome, err)
		}
	}
}

func TestLoadDeNaoUsaOAmbiente(t *testing.T) {
	t.Setenv("NITROUS_JWT_SECRET", "do-ambiente")
	c := LoadDe(func(k string) string { return map[string]string{"NITROUS_JWT_SECRET": "do-arquivo"}[k] })
	if c.JWTSecret != "do-arquivo" {
		t.Fatalf("JWTSecret = %q", c.JWTSecret)
	}
	if Load().JWTSecret != "do-ambiente" {
		t.Fatal("o Load voltou a ler o ambiente do processo")
	}
}

func TestLerArquivoEnvEObrigatoriasDoModelo(t *testing.T) {
	dir := t.TempDir()
	arq := dir + "/env"
	if err := os.WriteFile(arq, []byte("# c\nA=1\nexport B=\"dois\"\nC='tres'\nD=quatro # nota\nsem igual\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := LerArquivoEnv(arq)
	if err != nil || m["A"] != "1" || m["B"] != "dois" || m["C"] != "tres" || m["D"] != "quatro" || len(m) != 4 {
		t.Fatalf("m=%v err=%v", m, err)
	}
	mod := dir + "/modelo"
	os.WriteFile(mod, []byte("# [OBRIGATÓRIA] x\nX=\nY=\n# [OPCIONAIS] z\nZ=\n# [FIXA] w\nW=\n# [OBRIGATÓRIA] v\nV=\n"), 0o600)
	o, err := ObrigatoriasDoModelo(mod)
	if err != nil || strings.Join(o, ",") != "X,Y,V" {
		t.Fatalf("o=%v err=%v", o, err)
	}
}

// ROB-23: limites do banco em segundos; vazio, texto ou negativo valem o padrão (60/60/15); 0 desliga; acima de 1 h é recusado.
func TestLimitesDoBanco(t *testing.T) {
	c := Load()
	if c.DBStatementTimeoutS != 60 || c.DBIdleTxTimeoutS != 60 || c.DBLockTimeoutS != 15 {
		t.Fatalf("padrões: %d/%d/%d", c.DBStatementTimeoutS, c.DBIdleTxTimeoutS, c.DBLockTimeoutS)
	}
	for valor, esperado := range map[string]int{"": 60, "30": 30, "0": 0, "-5": 60, "abc": 60} {
		t.Setenv("NITROUS_DB_STATEMENT_TIMEOUT", valor)
		if got := Load().DBStatementTimeoutS; got != esperado {
			t.Errorf("NITROUS_DB_STATEMENT_TIMEOUT=%q: %d, esperava %d", valor, got, esperado)
		}
	}
	t.Setenv("NITROUS_DB_LOCK_TIMEOUT", "7200")
	if err := (Config{Env: "test", DBLockTimeoutS: 7200}).Validate(); err == nil {
		t.Error("lock_timeout de 7200 s deveria ser recusado")
	}
}

func TestValidatePMTilesURL(t *testing.T) {
	c := prodValida()
	c.PMTilesURL = "https://mapas.exemplo.com.br/brasil.pmtiles"
	if err := c.Validate(); err != nil {
		t.Fatalf("https válido: %v", err)
	}
	if got := c.OrigemPMTiles(); got != "https://mapas.exemplo.com.br" {
		t.Fatalf("origem = %q", got)
	}
	for _, ruim := range []string{"brasil.pmtiles", "http://mapas.exemplo.com.br/brasil.pmtiles"} {
		c.PMTilesURL = ruim
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_PMTILES_URL") {
			t.Fatalf("%q deveria ser recusado em produção: %v", ruim, err)
		}
	}
	c.PMTilesURL = ""
	if err := c.Validate(); err != nil || c.OrigemPMTiles() != "" {
		t.Fatalf("vazio deve valer (mapa raster): %v", err)
	}
	// a origem vai direto para o connect-src: nada que feche a diretiva ou abra a política
	for _, ruim := range []string{"https://a.com;script-src/x.pmtiles", "https://a.com,b.com/x.pmtiles", "https://*.com/x.pmtiles", "https://a'b.com/x.pmtiles"} {
		c.PMTilesURL = ruim
		if got := c.OrigemPMTiles(); got != "" {
			t.Errorf("%q devolveu a origem %q para a CSP", ruim, got)
		}
		if err := c.Validate(); err == nil {
			t.Errorf("%q deveria ser recusado", ruim)
		}
	}
	c.PMTilesURL = "http://127.0.0.1:19291/mapa.pmtiles"
	if got := c.OrigemPMTiles(); got != "http://127.0.0.1:19291" {
		t.Errorf("origem local = %q", got)
	}
}

// CH: o envio real de WhatsApp aos clientes é desligado por padrão e, ligado, exige a Evolution e o webhook configurados.
func TestValidateMensageriaEnvioReal(t *testing.T) {
	c := prodValida()
	if err := c.Validate(); err != nil || c.MensageriaEnvioReal {
		t.Fatalf("o envio real deve vir desligado e válido por padrão: %v %v", err, c.MensageriaEnvioReal)
	}
	c.MensageriaEnvioReal = true
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_MENSAGERIA_ENVIO_REAL") {
		t.Fatalf("envio real sem a Evolution deveria ser recusado: %v", err)
	}
	c.WhatsAppEvolutionURL, c.WhatsAppEvolutionKey = "http://nitrous-evolution:8080", "k"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_WHATSAPP_WEBHOOK_URL") {
		t.Fatalf("envio real sem o webhook deveria ser recusado: %v", err)
	}
	c.WhatsAppWebhookSegredo, c.WhatsAppWebhookURL = strings.Repeat("s", 32), "http://nitrous-api:8080/v1/publico/whatsapp/evolution"
	if err := c.Validate(); err != nil {
		t.Fatalf("envio real completo: %v", err)
	}
}

// CH: o provedor Evolution dos canais só vale em produção, com a chave, a Evolution, o segredo e o webhook configurados.
func TestEnvioRealWhatsAppSoEmProducao(t *testing.T) {
	c := prodValida()
	c.MensageriaEnvioReal = true
	c.WhatsAppEvolutionURL, c.WhatsAppEvolutionKey = "http://nitrous-evolution:8080", "k"
	c.WhatsAppWebhookSegredo = strings.Repeat("s", 40)
	if c.EnvioRealWhatsApp() {
		t.Fatal("sem o endereço do webhook não pode ligar")
	}
	c.WhatsAppWebhookURL = "http://nitrous-api:8080/v1/publico/whatsapp/evolution"
	if !c.EnvioRealWhatsApp() {
		t.Fatal("em produção, com tudo configurado, deve ligar")
	}
	c.MensageriaEnvioReal = false
	if c.EnvioRealWhatsApp() {
		t.Fatal("sem a chave nunca liga")
	}
	for _, env := range []string{"dev", "test", "ci", ""} {
		d := c
		d.Env, d.MensageriaEnvioReal = env, true
		if d.EnvioRealWhatsApp() {
			t.Fatalf("a chave ligada em %q não pode registrar o provedor real", env)
		}
	}
	t.Setenv("NITROUS_MENSAGERIA_ENVIO_REAL", "")
	t.Setenv("NITROUS_MENSAGERIA_MAX_INSTANCIAS", "")
	if l := Load(); l.MensageriaEnvioReal || l.MensageriaMaxInstancias != 20 {
		t.Fatalf("padrões: desligado e teto 20: %v %d", l.MensageriaEnvioReal, l.MensageriaMaxInstancias)
	}
}

// CH: nenhum arquivo de dev, teste, E2E ou CI do repositório liga o envio real (regra 9 do AGENTS.md).
func TestNenhumAmbienteDeTesteLigaEnvioReal(t *testing.T) {
	raiz := filepath.Join("..", "..", "..", "..")
	alvos := []string{"deploy/compose.dev.yml", "e2e/playwright.config.ts", "scripts"}
	if ws, _ := filepath.Glob(filepath.Join(raiz, ".github", "workflows", "*")); len(ws) > 0 {
		for _, w := range ws {
			alvos = append(alvos, strings.TrimPrefix(w, raiz+string(filepath.Separator)))
		}
	}
	for _, a := range alvos {
		filepath.Walk(filepath.Join(raiz, a), func(p string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() || info.Size() > 1<<20 {
				return nil
			}
			if b, err := os.ReadFile(p); err == nil && strings.Contains(string(b), "NITROUS_MENSAGERIA_ENVIO_REAL") {
				t.Errorf("%s menciona NITROUS_MENSAGERIA_ENVIO_REAL: nenhum ambiente de teste pode ligá-lo", p)
			}
			return nil
		})
	}
}
func TestTelegramFalsoRecusadoEmProducao(t *testing.T) {
	if err := prodValida().Validate(); err != nil {
		t.Fatalf("produção sem o falso deveria valer: %v", err)
	}
	for nome, mod := range map[string]func(*Config){
		"api":   func(c *Config) { c.TelegramAPIURL = "http://127.0.0.1:9" },
		"falso": func(c *Config) { c.TelegramFalso = true },
	} {
		c := prodValida()
		mod(&c)
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_TELEGRAM_FALSO") {
			t.Fatalf("telegram %s em produção deveria ser recusado: %v", nome, err)
		}
	}
}

func TestTelegramSegredoDoWebhook(t *testing.T) {
	c := Config{Env: "dev"}
	for _, ruim := range []string{"curto", strings.Repeat("a", 31), strings.Repeat("a", 32) + " espaço", strings.Repeat("ç", 40), strings.Repeat("a", 257)} {
		c.TelegramWebhookSegredo = ruim
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_TELEGRAM_WEBHOOK_SECRET") {
			t.Fatalf("%q deveria ser recusado: %v", ruim, err)
		}
	}
	for _, bom := range []string{"", strings.Repeat("a", 32), "abc_DEF-123" + strings.Repeat("x", 30)} {
		c.TelegramWebhookSegredo = bom
		if err := c.Validate(); err != nil {
			t.Fatalf("%q deveria passar: %v", bom, err)
		}
	}
}

func TestValidateStorage(t *testing.T) {
	if err := (Config{Env: "dev"}).Validate(); err != nil {
		t.Fatalf("sem driver nada muda: %v", err)
	}
	if err := (Config{Env: "dev", StorageDriver: "disk"}).Validate(); err != nil {
		t.Fatalf("disk: %v", err)
	}
	if err := (Config{Env: "dev", StorageDriver: "gcs"}).Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_STORAGE_DRIVER") {
		t.Fatalf("driver desconhecido: %v", err)
	}
	if err := (Config{Env: "dev", StorageDriver: "s3"}).Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_S3_BUCKET") {
		t.Fatalf("s3 sem dados: %v", err)
	}
	c := Config{Env: "dev", StorageDriver: "s3", S3Endpoint: "http://localhost:9000", S3Bucket: "b", S3CredenciaisArquivo: "/x"}
	if err := c.Validate(); err != nil {
		t.Fatalf("s3 em dev: %v", err)
	}
	p := prodValida()
	p.StorageDriver, p.S3Endpoint, p.S3Bucket, p.S3CredenciaisArquivo = "s3", "http://x.example", "b", "/x"
	if err := p.Validate(); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("s3 em produção com http: %v", err)
	}
	p.S3Endpoint = "https://x.r2.cloudflarestorage.com"
	if err := p.Validate(); err != nil {
		t.Fatalf("s3 em produção: %v", err)
	}
}

func TestValidarS3SoOBucket(t *testing.T) {
	// storage-copia roda sem o resto da configuração de produção: só as variáveis do bucket contam.
	c := Config{Env: "prod", S3Endpoint: "https://x.r2.cloudflarestorage.com", S3Bucket: "b", S3CredenciaisArquivo: "/x"}
	if err := c.ValidarS3(); err != nil {
		t.Fatalf("%v", err)
	}
	c.S3PermitirLocal = true
	if err := c.ValidarS3(); err == nil {
		t.Fatal("PermitirLocal em produção devia ser recusado")
	}
	c.S3PermitirLocal = false
	c.S3Bucket = ""
	if err := c.ValidarS3(); err == nil {
		t.Fatal("sem bucket")
	}
	if err := (Config{Env: "x"}).ValidarS3(); err == nil {
		t.Fatal("ambiente inválido")
	}
}

// IA-V2-11: NITROUS_IA_PROVEDOR aceita deepseek (padrão) e anthropic; a chave vem de ANTHROPIC_API_KEY, com a variável antiga como reserva.
func TestIAProvedorPorAmbienteConfig(t *testing.T) {
	for _, v := range []string{"", "deepseek", "anthropic", "Anthropic"} {
		c := prodValida()
		c.AI.Provedor = v
		if err := c.Validate(); err != nil {
			t.Errorf("NITROUS_IA_PROVEDOR=%q deveria valer: %v", v, err)
		}
	}
	c := prodValida()
	c.AI.Provedor = "openai"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "NITROUS_IA_PROVEDOR") {
		t.Errorf("NITROUS_IA_PROVEDOR=openai: esperava recusa, veio %v", err)
	}
	amb := map[string]string{"NITROUS_AI_ANTHROPIC_KEY": "antiga"}
	busca := func(k string) string { return amb[k] }
	if got := LoadDe(busca).AI.AnthropicKey; got != "antiga" {
		t.Errorf("sem ANTHROPIC_API_KEY, a variável antiga deveria valer: %q", got)
	}
	// ANTHROPIC_API_KEY é a variável padrão do Claude Code: com o provedor padrão (DeepSeek) ela NÃO registra a Anthropic.
	delete(amb, "NITROUS_AI_ANTHROPIC_KEY")
	amb["ANTHROPIC_API_KEY"] = "do-claude-code"
	for _, prov := range []string{"", "deepseek"} {
		amb["NITROUS_IA_PROVEDOR"] = prov
		if got := LoadDe(busca).AI.AnthropicKey; got != "" {
			t.Errorf("NITROUS_IA_PROVEDOR=%q: ANTHROPIC_API_KEY do shell não pode registrar a Anthropic: %q", prov, got)
		}
	}
	amb["NITROUS_AI_ANTHROPIC_KEY"] = "antiga"
	amb["NITROUS_IA_PROVEDOR"] = ""
	if got := LoadDe(busca).AI.AnthropicKey; got != "antiga" {
		t.Errorf("com o provedor padrão só a variável antiga vale: %q", got)
	}
	// Com a Anthropic escolhida, ANTHROPIC_API_KEY vence; vazia, a antiga segue como reserva.
	amb["NITROUS_IA_PROVEDOR"] = "anthropic"
	got := LoadDe(busca).AI
	if got.AnthropicKey != "do-claude-code" || got.Provedor != "anthropic" {
		t.Errorf("ANTHROPIC_API_KEY deveria vencer com a Anthropic escolhida: %+v", got)
	}
	delete(amb, "ANTHROPIC_API_KEY")
	if got := LoadDe(busca).AI.AnthropicKey; got != "antiga" {
		t.Errorf("sem ANTHROPIC_API_KEY, a antiga é a reserva: %q", got)
	}
}
