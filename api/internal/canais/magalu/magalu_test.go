package magalu_test

import (
	"context"
	"errors"
	"github.com/shopspring/decimal"
	"net/http"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/canais/conector/contrato"
	"nitrous/api/internal/canais/magalu"
	"nitrous/api/internal/canais/magalu/magalufake"
)

func cfg(m *magalufake.Mundo) magalu.Config {
	return magalu.Config{ClientID: magalufake.ClientID, ClientSecret: magalufake.ClientSecret, WebhookSecret: magalufake.SegredoWebhook, APIURL: m.URL, AuthURL: m.URL}
}

func novo(t *testing.T) (*magalu.Conector, *magalufake.Mundo) {
	t.Helper()
	m := magalufake.NovoMundo()
	c, err := magalu.Novo(cfg(m), nil)
	if err != nil {
		t.Fatal(err)
	}
	return c, m
}

func conectar(t *testing.T, c *magalu.Conector) conector.Credencial {
	t.Helper()
	cred, _, err := c.TrocarCodigo(context.Background(), magalufake.CodigoValido, "https://api.nitrous.test/v1/canais/retorno/magalu")
	if err != nil {
		t.Fatal(err)
	}
	return cred
}

// O conector do Magalu cumpre o mesmo contrato do conector falso, do Mercado Livre e da Shopee, diante do Magalu falso.
func TestContratoConectorMagalu(t *testing.T) {
	contrato.Suite(t, func(t *testing.T) (conector.Conector, contrato.Mundo) {
		c, m := novo(t)
		return c, m
	})
}

func TestMagaluConfigEProducao(t *testing.T) {
	if _, err := magalu.Novo(magalu.Config{ClientID: "1"}, nil); err == nil {
		t.Fatal("sem client_secret deveria recusar")
	}
	for _, c := range []magalu.Config{{APIURL: "http://127.0.0.1:1"}, {AuthURL: "http://x"}, {TokenURL: "http://x"}} {
		c.ClientID, c.ClientSecret, c.Producao = "1", "x", true
		if _, err := magalu.Novo(c, nil); err == nil {
			t.Fatalf("em produção nenhum endereço pode ser trocado: %+v", c)
		}
	}
	c, err := magalu.Novo(magalu.Config{ClientID: "cli", ClientSecret: "segredo-x", Producao: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	u := c.URLAutorizacao("st", "https://api.nitrous.test/v1/canais/retorno/magalu")
	for _, quer := range []string{"https://id.magalu.com/login?", "response_type=code", "client_id=cli", "state=st", "choose_tenants=true", "open%3Aorder-order-seller%3Aread"} {
		if !strings.Contains(u, quer) {
			t.Fatalf("URL de autorização sem %q: %s", quer, u)
		}
	}
	if strings.Contains(u, "segredo-x") {
		t.Fatalf("o segredo nunca vai na URL: %s", u)
	}
}

// Pessoa física e conta sem identificação voltam com o tipo certo (o service recusa as duas com a mensagem de «só PJ»).
func TestMagaluTipoDePessoa(t *testing.T) {
	c, m := novo(t)
	defer m.Fechar()
	for tipo, quer := range map[string]string{"PJ": "PJ", "PF": "PF", "": ""} {
		m.DefinirLoja("mg-77", tipo)
		_, conta, err := c.TrocarCodigo(context.Background(), magalufake.CodigoValido, "https://api.nitrous.test/retorno")
		if err != nil || conta.Tipo != quer || conta.ID != "mg-77" || conta.Apelido == "" || len(conta.Escopos) == 0 {
			t.Fatalf("tipo %q: conta=%+v err=%v", tipo, conta, err)
		}
	}
}

// O aplicativo recusado vira erro de configuração (não de login).
func TestMagaluAppRecusadoEhErroDeConfiguracao(t *testing.T) {
	m := magalufake.NovoMundo()
	defer m.Fechar()
	ruim := cfg(m)
	ruim.ClientSecret = "errado"
	c, _ := magalu.Novo(ruim, nil)
	_, _, err := c.TrocarCodigo(context.Background(), magalufake.CodigoValido, "https://x.test/r")
	var ind *conector.ErrIndisponivel
	if !errors.As(err, &ind) {
		t.Fatalf("app recusado deveria dar ErrIndisponivel (configuração): %v", err)
	}
}

// A atualização usa o SKU da variação e o cabeçalho da loja; outra loja não passa.
func TestMagaluLojaNoCabecalho(t *testing.T) {
	c, m := novo(t)
	defer m.Fechar()
	cred := conectar(t, c)
	m.SemearAnuncios([]conector.Anuncio{{ExtID: "A1", Estado: "ativo", Qtd: 1}})
	cred.ContaExtID = "outra-loja"
	err := c.AtualizarEstoque(context.Background(), cred, conector.Alvo{AnuncioExtID: "A1"}, 3)
	var regra *conector.ErrRegra
	if !errors.As(err, &regra) {
		t.Fatalf("outra loja deveria ser recusada (ErrRegra proibido): %v", err)
	}
	if a, _ := m.Anuncio("A1"); a.Qtd != 1 {
		t.Fatal("o estoque não podia mudar")
	}
}

func TestMagaluNFeValidacoes(t *testing.T) {
	c, m := novo(t)
	defer m.Fechar()
	cred := conectar(t, c)
	ctx := context.Background()
	m.SemearPedidos([]conector.PedidoCanal{{ExtID: "P1", Status: "pago", CriadoEm: time.Now(), Total: decimalZero()}})
	chave := strings.Repeat("2", 44)
	for nome, f := range map[string]func() error{
		"chave curta":     func() error { return c.EnviarNFe(ctx, cred, "P1", "123", []byte("x")) },
		"xml sem a chave": func() error { return c.EnviarNFe(ctx, cred, "P1", chave, []byte("<nfe/>")) },
		"pedido inseguro": func() error { return c.EnviarNFe(ctx, cred, "../x", chave, []byte(chave)) },
		"pedido sem envio": func() error {
			m.SemEntrega("P1")
			return c.EnviarNFe(ctx, cred, "P1", chave, []byte(`<infNFe Id="NFe`+chave+`"/>`))
		},
	} {
		var regra *conector.ErrRegra
		if err := f(); !errors.As(err, &regra) {
			t.Fatalf("%s: esperava ErrRegra: %v", nome, err)
		}
	}
	if m.Chamadas("nota") != 0 {
		t.Fatal("nada disso podia chegar ao Magalu")
	}
}

// Webhook v1: assinatura, hora, rotação de segredo, topicos e recursos.
func TestMagaluWebhook(t *testing.T) {
	c, m := novo(t)
	defer m.Fechar()
	agora := time.Now().Unix()
	ok := func(corpo []byte, cab http.Header) []conector.Aviso {
		t.Helper()
		a, err := c.LerAviso(corpo, cab)
		if err != nil {
			t.Fatalf("aviso válido recusado: %v", err)
		}
		return a
	}
	corpo, cab := magalufake.AvisoAssinado(magalufake.SegredoWebhook, agora, "mg-1001", "pedidos", "PED-9", "e1")
	a := ok(corpo, cab)
	if len(a) != 1 || a[0].Topico != "pedidos" || a[0].Recurso != "PED-9" || a[0].ExtContaID != "mg-1001" || a[0].ChaveDedupe == "" {
		t.Fatalf("pedido: %+v", a)
	}
	again := ok(corpo, cab)
	if again[0].ChaveDedupe != a[0].ChaveDedupe {
		t.Fatal("o mesmo aviso reenviado precisa ter a mesma chave de dedupe")
	}
	corpo, cab = magalufake.AvisoAssinado(magalufake.SegredoWebhook, agora, "mg-1001", "anuncios", "SKU-1", "e2")
	if a := ok(corpo, cab); len(a) != 1 || a[0].Topico != "anuncios" || a[0].Recurso != "SKU-1" {
		t.Fatalf("anúncio: %+v", a)
	}
	corpo, cab = magalufake.AvisoAssinado(magalufake.SegredoWebhook, agora, "mg-1001", "sac_ticket", "T1", "e3")
	if a := ok(corpo, cab); len(a) != 0 {
		t.Fatalf("tópico que o Nitrous não usa deve ser ignorado: %+v", a)
	}
	// assinatura de outro segredo, corpo alterado, hora velha, hora futura, sem cabeçalhos
	bad := func(nome string, corpo []byte, cab http.Header) {
		t.Helper()
		if _, err := c.LerAviso(corpo, cab); !errors.Is(err, conector.ErrAvisoInvalido) {
			t.Fatalf("%s deveria dar ErrAvisoInvalido: %v", nome, err)
		}
	}
	b, h := magalufake.AvisoAssinado("outro", agora, "mg-1001", "pedidos", "P1", "x")
	bad("segredo errado", b, h)
	b, h = magalufake.AvisoAssinado(magalufake.SegredoWebhook, agora, "mg-1001", "pedidos", "P1", "x")
	bad("corpo alterado", []byte(strings.Replace(string(b), "P1", "P2", 1)), h)
	b, h = magalufake.AvisoAssinado(magalufake.SegredoWebhook, agora-3600, "mg-1001", "pedidos", "P1", "x")
	bad("hora velha (reenvio)", b, h)
	b, h = magalufake.AvisoAssinado(magalufake.SegredoWebhook, agora+3600, "mg-1001", "pedidos", "P1", "x")
	bad("hora futura", b, h)
	b, _ = magalufake.AvisoAssinado(magalufake.SegredoWebhook, agora, "mg-1001", "pedidos", "P1", "x")
	bad("sem cabeçalhos", b, http.Header{})
	// rotação: duas assinaturas no cabeçalho, uma com o segredo antigo
	b, h = magalufake.AvisoAssinado("segredo-novo", agora, "mg-1001", "pedidos", "P1", "x")
	h.Set("X-Signature-256", magalu.Assinatura("lixo", h.Get("X-Timestamp"), b)+", "+h.Get("X-Signature-256"))
	rot, _ := magalu.Novo(magalu.Config{ClientID: "1", ClientSecret: "x", WebhookSecret: "segredo-antigo,segredo-novo"}, nil)
	if a, err := rot.LerAviso(b, h); err != nil || len(a) != 1 {
		t.Fatalf("rotação de segredo: %v %+v", err, a)
	}
	// sem segredo configurado nada é aceito
	sem, _ := magalu.Novo(magalu.Config{ClientID: "1", ClientSecret: "x"}, nil)
	b, h = magalufake.AvisoAssinado(magalufake.SegredoWebhook, agora, "mg-1001", "pedidos", "P1", "x")
	if _, err := sem.LerAviso(b, h); !errors.Is(err, conector.ErrAvisoInvalido) {
		t.Fatalf("sem segredo configurado: %v", err)
	}
}

func decimalZero() decimal.Decimal { return decimal.Zero }
