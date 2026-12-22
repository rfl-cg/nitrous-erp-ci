package emailoauth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/platform/rede"
)

// Contrato dos dois conectores contra o Google e a Microsoft falsos (HTTP de verdade, sem rede).

func conectores(t *testing.T) (*ProvedorFalso, *Conector, *Conector, *[]time.Duration) {
	t.Helper()
	f := NovoFalso("g", "gs")
	f.ClientIDMS, f.ClientSecretMS = "m", "ms"
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	var esperas []time.Duration
	dormir := func(d time.Duration) { esperas = append(esperas, d) }
	g := NovoGmail(Config{ClientID: "g", ClientSecret: "gs", AuthURL: srv.URL + "/google", TokenURL: srv.URL + "/google", UserinfoURL: srv.URL + "/google", Dormir: dormir})
	m := NovoOutlook(Config{ClientID: "m", ClientSecret: "ms", AuthURL: srv.URL + "/ms", TokenURL: srv.URL + "/ms", UserinfoURL: srv.URL + "/ms", Dormir: dormir})
	return f, g, m, &esperas
}

// conferirEscoposSoEnvio trava a lista: gmail.send / Mail.Send + os escopos de identidade (openid, email) e offline_access.
func TestEscoposSaoSoDeEnvio(t *testing.T) {
	permitidos := map[string]bool{EscopoGmailEnviar: true, EscopoGraphEnviar: true, EscopoOfflineGraph: true, "openid": true, "email": true}
	for _, c := range []*Conector{NovoGmail(Config{ClientID: "x", ClientSecret: "y"}), NovoOutlook(Config{ClientID: "x", ClientSecret: "y"})} {
		for _, e := range c.Escopos() {
			if !permitidos[e] {
				t.Fatalf("%s pede escopo fora da lista de envio: %s", c.ID(), e)
			}
		}
		u, _ := url.Parse(c.URLAutorizacao("estado", "https://api.nitrous.test/v1/integracoes/retorno/"+c.RotaRetorno(), "producao"))
		for _, e := range strings.Fields(u.Query().Get("scope")) {
			if !permitidos[e] || strings.Contains(strings.ToLower(e), "read") || strings.Contains(strings.ToLower(e), "mail.read") {
				t.Fatalf("URL de autorização com escopo de leitura: %s", e)
			}
		}
		if u.Query().Get("state") != "estado" || u.Query().Get("client_id") != "x" {
			t.Fatalf("parâmetros: %v", u.Query())
		}
	}
	gu, _ := url.Parse(NovoGmail(Config{ClientID: "x", ClientSecret: "y"}).URLAutorizacao("s", "r", ""))
	if gu.Host != "accounts.google.com" || gu.Query().Get("access_type") != "offline" {
		t.Fatalf("Google: %s", gu)
	}
	mu, _ := url.Parse(NovoOutlook(Config{ClientID: "x", ClientSecret: "y"}).URLAutorizacao("s", "r", ""))
	if mu.Host != "login.microsoftonline.com" || !strings.Contains(mu.Path, "/common/oauth2/v2.0/authorize") {
		t.Fatalf("Microsoft: %s", mu)
	}
}

func TestTrocarCodigoETestarIdentificamAConta(t *testing.T) {
	f, g, m, _ := conectores(t)
	for _, c := range []*Conector{g, m} {
		prov := map[string]string{Gmail: "google", Outlook: "ms"}[c.ID()]
		f.codigos["c1-"+prov] = prov
		cred, exp, err := c.TrocarCodigo(context.Background(), "c1-"+prov, "https://r", "producao")
		if err != nil || cred["access_token"] == "" || cred["refresh_token"] == "" || exp.IsZero() {
			t.Fatalf("%s trocar: %v %v", c.ID(), cred, err)
		}
		te, err := c.Testar(context.Background(), cred, "producao")
		if err != nil || te.ExtContaID != "loja@nitrous.test" {
			t.Fatalf("%s testar: %+v %v", c.ID(), te, err)
		}
		if len(te.Escopos) != 1 {
			t.Fatalf("escopos: %v", te.Escopos)
		}
	}
	// código inválido e acesso revogado
	if _, _, err := g.TrocarCodigo(context.Background(), "nao-existe", "https://r", ""); err == nil {
		t.Fatal("código inválido deveria falhar")
	}
	if _, err := g.Testar(context.Background(), integracoes.Credenciais{"access_token": "falso"}, ""); err == nil || !strings.Contains(err.Error(), "recusou o acesso") {
		t.Fatalf("acesso inválido: %v", err)
	}
}

func TestSemPermissaoDeEnvioNaoConecta(t *testing.T) {
	f, g, m, _ := conectores(t)
	f.Escopo = "openid email" // a pessoa desmarcou a permissão de enviar na tela do Google
	f.codigos["c"] = "google"
	if _, _, err := g.TrocarCodigo(context.Background(), "c", "https://r", ""); err == nil || !strings.Contains(err.Error(), "permissão de enviar") {
		t.Fatalf("Gmail sem gmail.send deveria falhar: %v", err)
	}
	f.codigos["d"] = "ms"
	if _, _, err := m.TrocarCodigo(context.Background(), "d", "https://r", ""); err == nil || !strings.Contains(err.Error(), "permissão de enviar") {
		t.Fatalf("Outlook sem Mail.Send deveria falhar: %v", err)
	}
}

func TestRenovarGoogleMantemORefreshEMicrosoftGira(t *testing.T) {
	f, g, m, _ := conectores(t)
	f.codigos["a"], f.codigos["b"] = "google", "ms"
	cg, _, _ := g.TrocarCodigo(context.Background(), "a", "r", "")
	novo, exp, err := g.Renovar(context.Background(), cg, "")
	if err != nil || novo["access_token"] == cg["access_token"] || novo["refresh_token"] != cg["refresh_token"] || exp.IsZero() {
		t.Fatalf("Google: %v %v", novo, err)
	}
	cm, _, _ := m.TrocarCodigo(context.Background(), "b", "r", "")
	novoM, _, err := m.Renovar(context.Background(), cm, "")
	if err != nil || novoM["refresh_token"] == "" || novoM["refresh_token"] == cm["refresh_token"] {
		t.Fatalf("Microsoft deveria girar o refresh token: %v %v", novoM, err)
	}
	// o refresh antigo da Microsoft deixou de valer: quem ainda o usasse seria recusado
	if _, _, err := m.Renovar(context.Background(), cm, ""); !errors.Is(err, integracoes.ErrReautorizar) {
		t.Fatalf("refresh antigo deveria ser recusado: %v", err)
	}
}

func TestRenovarComEsperaCrescenteEDesistencia(t *testing.T) {
	f, g, _, esperas := conectores(t)
	f.codigos["a"] = "google"
	cred, _, _ := g.TrocarCodigo(context.Background(), "a", "r", "")

	f.Renovar5xx = 2 // duas falhas e a terceira tentativa passa
	novo, _, err := g.Renovar(context.Background(), cred, "")
	if err != nil || novo["access_token"] == "" {
		t.Fatalf("deveria passar na terceira tentativa: %v", err)
	}
	if len(*esperas) != 2 || (*esperas)[0] != 250*time.Millisecond || (*esperas)[1] != 750*time.Millisecond {
		t.Fatalf("espera crescente: %v", *esperas)
	}

	*esperas = nil
	f.Renovar5xx = 10 // fora do ar: desiste depois de três tentativas, com erro que NÃO manda reconectar
	_, _, err = g.Renovar(context.Background(), cred, "")
	if err == nil || errors.Is(err, integracoes.ErrReautorizar) || !strings.Contains(err.Error(), "indisponível") {
		t.Fatalf("deveria desistir com erro temporário: %v", err)
	}
	if n := f.Contagem("renovacao"); n != 6 {
		t.Fatalf("3 + 3 tentativas: %d", n)
	}
}

func TestRenovarRevogadoNaoInsisteEPedeReconectar(t *testing.T) {
	f, g, _, esperas := conectores(t)
	f.codigos["a"] = "google"
	cred, _, _ := g.TrocarCodigo(context.Background(), "a", "r", "")
	f.Revogar()
	_, _, err := g.Renovar(context.Background(), cred, "")
	if !errors.Is(err, integracoes.ErrReautorizar) {
		t.Fatalf("invalid_grant deveria virar ErrReautorizar: %v", err)
	}
	if len(*esperas) != 0 || f.Contagem("renovacao") != 1 {
		t.Fatal("revogado não se tenta de novo")
	}
	if _, _, err := g.Renovar(context.Background(), integracoes.Credenciais{}, ""); !errors.Is(err, integracoes.ErrReautorizar) {
		t.Fatal("sem refresh token deveria pedir para reconectar")
	}
}

func TestPKCEConfereOVerificador(t *testing.T) {
	_, g, m, _ := conectores(t)
	verificador := strings.Repeat("v", 43)
	soma := sha256.Sum256([]byte(verificador))
	desafio := base64.RawURLEncoding.EncodeToString(soma[:])
	hc := &http.Client{CheckRedirect: rede.SemRedirecionar}
	for _, c := range []*Conector{g, m} {
		codigo := func() string {
			res, err := hc.Get(c.URLAutorizacaoPKCE("s", "https://api.nitrous.test/r", "", desafio))
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			loc, _ := url.Parse(res.Header.Get("Location"))
			return loc.Query().Get("code")
		}
		// quem só tem o código (sem o verificador, ou com outro) não o troca
		if _, _, err := c.TrocarCodigo(context.Background(), codigo(), "https://api.nitrous.test/r", ""); err == nil {
			t.Fatalf("%s: sem verificador deveria falhar", c.ID())
		}
		if _, _, err := c.TrocarCodigoPKCE(context.Background(), codigo(), "https://api.nitrous.test/r", "", strings.Repeat("x", 43)); err == nil {
			t.Fatalf("%s: verificador errado deveria falhar", c.ID())
		}
		if _, _, err := c.TrocarCodigoPKCE(context.Background(), codigo(), "https://api.nitrous.test/r", "", verificador); err != nil {
			t.Fatalf("%s: %v", c.ID(), err)
		}
	}
}
