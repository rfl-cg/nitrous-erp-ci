package melhorenvio

import (
	"context"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/integracoes/contrato"
)

func montar(t *testing.T) (*Falso, *Conector) {
	t.Helper()
	f := NovoFalso("me-id", "me-secret")
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, Novo(Config{ClientID: "me-id", ClientSecret: "me-secret", APIURL: srv.URL})
}

// autorizar percorre a autorização no falso e devolve as credenciais trocadas.
func autorizar(t *testing.T, c *Conector, ambiente string) integracoes.Credenciais {
	t.Helper()
	u := c.URLAutorizacao("st", "https://api.nitrous.test/v1/integracoes/retorno/melhorenvio", ambiente)
	res, err := (&httpSemRedirecionar).Get(u)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	loc, _ := url.Parse(res.Header.Get("Location"))
	if loc == nil || loc.Query().Get("state") != "st" || loc.Query().Get("code") == "" {
		t.Fatalf("o falso deveria devolver code e state: %v", loc)
	}
	cred, exp, err := c.TrocarCodigo(context.Background(), loc.Query().Get("code"), "https://api.nitrous.test/v1/integracoes/retorno/melhorenvio", ambiente)
	if err != nil || cred["access_token"] == "" || cred["refresh_token"] == "" || exp.IsZero() {
		t.Fatalf("troca do código: %v %v %v", cred, exp, err)
	}
	return cred
}

func TestContratoDoConector(t *testing.T) {
	f, c := montar(t)
	cred := autorizar(t, c, "sandbox")
	contrato.Verificar(t, contrato.Caso{
		Conector: c, Valida: cred, Ruim: integracoes.Credenciais{"access_token": "ruim"},
		Segredos: []string{"me-secret", cred["access_token"], cred["refresh_token"]},
	})
	if f.Contagem("token") < 1 {
		t.Fatal("o falso deveria ter trocado o código")
	}
}

func TestSemCredenciaisFicaAguardando(t *testing.T) {
	c := Novo(Config{})
	if c.OAuthDisponivel() {
		t.Fatal("sem client id e secret o aplicativo não está disponível")
	}
	if _, _, err := c.TrocarCodigo(context.Background(), "x", "https://x", "producao"); err == nil || strings.Contains(err.Error(), "http") {
		t.Fatalf("sem credenciais a troca precisa falhar limpo, sem chamar a rede: %v", err)
	}
	// só o par do sandbox já libera o aplicativo; o ambiente de produção segue sem par
	s := Novo(Config{SandboxClientID: "a", SandboxClientSecret: "b"})
	if !s.OAuthDisponivel() {
		t.Fatal("o par do sandbox deveria bastar")
	}
	if !strings.Contains(s.URLAutorizacao("st", "https://x/r", "sandbox"), "client_id=a") {
		t.Fatal("sandbox usa o par do sandbox")
	}
}

func TestEnderecosPorAmbiente(t *testing.T) {
	c := Novo(Config{ClientID: "i", ClientSecret: "s", Producao: true, APIURL: "http://ignorado"})
	if !strings.HasPrefix(c.URLAutorizacao("s", "r", "producao"), "https://melhorenvio.com.br/oauth/authorize?") {
		t.Fatal("produção")
	}
	if !strings.HasPrefix(c.URLAutorizacao("s", "r", "sandbox"), "https://sandbox.melhorenvio.com.br/oauth/authorize?") {
		t.Fatal("sandbox padrão (e a URL do falso é ignorada em produção)")
	}
	c = Novo(Config{ClientID: "i", ClientSecret: "s", SandboxURL: "https://sandbox.exemplo.test/"})
	if !strings.HasPrefix(c.URLAutorizacao("s", "r", "sandbox"), "https://sandbox.exemplo.test/oauth/authorize?") {
		t.Fatal("o endereço do sandbox é configurável")
	}
}

func TestCotacaoMapeiaOsServicos(t *testing.T) {
	f, c := montar(t)
	cred := autorizar(t, c, "sandbox")
	ctx := context.Background()
	vol := []Volume{{Peso: decimal.RequireFromString("1.5"), Largura: decimal.NewFromInt(20), Altura: decimal.NewFromInt(10), Comprimento: decimal.NewFromInt(30), Quantidade: 2, Seguro: decimal.RequireFromString("100")}}
	os, err := c.Cotar(ctx, cred["access_token"], "sandbox", PedidoCotacao{CEPOrigem: "01310100", CEPDestino: "20040020", Volumes: vol})
	if err != nil {
		t.Fatal(err)
	}
	if len(os) != 3 {
		t.Fatalf("serviços: %+v", os)
	}
	// 3 kg no total: PAC 18,90+13,50 = 32,40; Jadlog 24+15 = 39,00; SEDEX 32,50+21 = 53,50 (usa custom_price, não o preço de tabela)
	esperado := []struct{ nome, preco string }{{"PAC", "32.40"}, {".Package", "39.00"}, {"SEDEX", "53.50"}}
	for i, e := range esperado {
		if os[i].Servico != e.nome || !os[i].Preco.Equal(decimal.RequireFromString(e.preco)) || os[i].Erro != "" {
			t.Errorf("opção %d: %+v, queria %s %s", i, os[i], e.nome, e.preco)
		}
	}
	if os[0].Transportadora != "Correios" || os[0].PrazoMin != 6 || os[0].PrazoMax != 8 || os[0].ServicoID != "1" {
		t.Errorf("prazo e transportadora: %+v", os[0])
	}
	prods, _ := f.UltimaCotacao["products"].([]any)
	if len(prods) != 1 || prods[0].(map[string]any)["quantity"].(float64) != 2 || prods[0].(map[string]any)["insurance_value"].(float64) != 100 {
		t.Errorf("o que foi enviado ao Melhor Envio: %v", f.UltimaCotacao)
	}
	// serviço que não atende o trecho vai para o fim, com o erro
	os, err = c.Cotar(ctx, cred["access_token"], "sandbox", PedidoCotacao{CEPOrigem: "01310100", CEPDestino: "99999000", Volumes: vol})
	if err != nil || len(os) != 3 || os[2].Servico != ".Package" || os[2].Erro == "" || !os[2].Preco.IsZero() {
		t.Fatalf("serviço sem atendimento: %v %+v", err, os)
	}
	// medidas zeradas: o Melhor Envio recusa; token errado: credencial
	if _, err = c.Cotar(ctx, cred["access_token"], "sandbox", PedidoCotacao{CEPOrigem: "01310100", CEPDestino: "20040020", Volumes: []Volume{{}}}); err == nil {
		t.Fatal("sem peso e medidas deveria recusar")
	}
	if _, err = c.Cotar(ctx, "ruim", "sandbox", PedidoCotacao{CEPOrigem: "01310100", CEPDestino: "20040020", Volumes: vol}); err == nil {
		t.Fatal("token ruim")
	} else if e, ok := err.(*ErroAPI); !ok || !e.Credencial() {
		t.Fatalf("401 deveria ser Credencial: %v", err)
	}
	f.Falha = 503
	if _, err = c.Cotar(ctx, cred["access_token"], "sandbox", PedidoCotacao{CEPOrigem: "01310100", CEPDestino: "20040020", Volumes: vol}); err == nil || !strings.Contains(err.Error(), "indisponível") {
		t.Fatalf("503: %v", err)
	}
}

func TestMensagemDoMantemODetalhePorCampo(t *testing.T) {
	m := mensagemDo(422, []byte(`{"message":"The given data was invalid.","errors":{"to.postal_code":["O CEP de destino é inválido."],"from.postal_code":["x"]}}`))
	if !strings.Contains(m, "The given data was invalid.") || !strings.Contains(m, "from.postal_code: x") {
		t.Fatalf("o primeiro campo (ordem alfabética) vai na mensagem: %s", m)
	}
	if m := mensagemDo(401, []byte(`{"message":"segredo"}`)); strings.Contains(m, "segredo") {
		t.Fatalf("401 não repete o corpo: %s", m)
	}
	if m := mensagemDo(400, []byte(`lixo`)); !strings.Contains(m, "(400)") {
		t.Fatalf("sem JSON: %s", m)
	}
}
