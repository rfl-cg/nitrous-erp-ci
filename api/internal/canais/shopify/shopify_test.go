package shopify_test

import (
	"context"
	"errors"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/canais/conector/contrato"
	"nitrous/api/internal/canais/shopify"
	"nitrous/api/internal/canais/shopify/shopifyfake"
)

func cfgFake(m *shopifyfake.Mundo) shopify.Config {
	return shopify.Config{ClientID: shopifyfake.ClientID, ClientSecret: shopifyfake.ClientSecret, AvisosURL: shopifyfake.AvisosURL, BaseURL: m.URL, SiteURL: m.URL}
}

func novo(t *testing.T) (*shopify.Conector, *shopifyfake.Mundo) {
	t.Helper()
	m := shopifyfake.NovoMundo()
	t.Cleanup(m.Fechar)
	c, err := shopify.Novo(cfgFake(m), nil)
	if err != nil {
		t.Fatal(err)
	}
	return c, m
}

func conectado(t *testing.T) (*shopify.Conector, *shopifyfake.Mundo, conector.Credencial) {
	t.Helper()
	c, m := novo(t)
	cred, _, err := c.TrocarCodigo(context.Background(), m.Codigo(), "")
	if err != nil {
		t.Fatal(err)
	}
	return c, m, cred
}

// O conector da Shopify cumpre o mesmo contrato dos outros canais, diante da Shopify falsa.
func TestContratoConectorShopify(t *testing.T) {
	contrato.Suite(t, func(t *testing.T) (conector.Conector, contrato.Mundo) {
		c, m := novo(t)
		return c, m
	})
}

// O vetor da assinatura foi calculado fora do Go (openssl): base64(HMAC-SHA256(chave, corpo)).
func TestAssinaturaDoAviso(t *testing.T) {
	got := shopify.AssinaturaAviso("segredo-teste", []byte(`{"id":55,"admin_graphql_api_id":"gid://shopify/Order/55"}`))
	if got != "yswWVCV2Wg3roUpOsLesoroi7VWa0bL5zAKwcKWfQxE=" {
		t.Fatalf("assinatura: %s", got)
	}
}

func TestConfigEProducao(t *testing.T) {
	for nome, cfg := range map[string]shopify.Config{
		"sem client_id":        {ClientSecret: "x"},
		"sem segredo":          {ClientID: "1"},
		"base trocada em prod": {ClientID: "1", ClientSecret: "x", BaseURL: "http://127.0.0.1:1", Producao: true},
		"site trocado em prod": {ClientID: "1", ClientSecret: "x", SiteURL: "http://x", Producao: true},
	} {
		if _, err := shopify.Novo(cfg, nil); err == nil {
			t.Fatalf("%s deveria ser recusado", nome)
		}
	}
	c, err := shopify.Novo(shopify.Config{ClientID: "cid", ClientSecret: "segredo-do-aplicativo", Producao: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	u := c.URLAutorizacaoComLoja("st-1", "https://api.nitrous.test/v1/canais/retorno/shopify", "minha-loja.myshopify.com")
	pu, _ := url.Parse(u)
	if pu.Host != "minha-loja.myshopify.com" || pu.Path != "/admin/oauth/authorize" || strings.Contains(u, "segredo-do-aplicativo") {
		t.Fatalf("URL de autorização: %s", u)
	}
	q := pu.Query()
	if q.Get("state") != "st-1" || q.Get("client_id") != "cid" || q.Get("redirect_uri") != "https://api.nitrous.test/v1/canais/retorno/shopify" || !strings.Contains(q.Get("scope"), "write_inventory") {
		t.Fatalf("parâmetros: %v", q)
	}
	if _, err := c.NormalizarLoja("evil.com"); err == nil {
		t.Fatal("loja fora de myshopify.com deveria ser recusada")
	}
}

// A troca do código confere permissões e moeda, lê a loja e cadastra os avisos uma vez só (reconectar não duplica).
func TestTrocaDoCodigoPermissoesMoedaEAvisos(t *testing.T) {
	c, m := novo(t)
	ctx := context.Background()
	cred, conta, err := c.TrocarCodigo(ctx, m.Codigo(), "")
	if err != nil {
		t.Fatal(err)
	}
	if conta.ID != shopifyfake.LojaPadrao || conta.Tipo != "PJ" || !strings.Contains(conta.Apelido, "LOJA SHOPIFY") || cred.Renovacao == "" || cred.ContaExtID != conta.ID {
		t.Fatalf("conta: %+v cred=%v", conta, cred.ContaExtID)
	}
	if !cred.ExpiraEm.After(time.Now()) || !cred.RenovacaoExpiraEm.After(cred.ExpiraEm) {
		t.Fatalf("o token expira em 1 h e o refresh em 90 dias: %v %v", cred.ExpiraEm, cred.RenovacaoExpiraEm)
	}
	if n := len(m.Avisos()); n != 7 {
		t.Fatalf("esperava 7 avisos cadastrados, vieram %d: %v", n, m.Avisos())
	}
	if _, _, err := c.TrocarCodigo(ctx, m.Codigo(), ""); err != nil {
		t.Fatal(err)
	}
	if n := len(m.Avisos()); n != 7 {
		t.Fatalf("reconectar não duplica os avisos: %d", n)
	}
	tem := strings.Join(m.Avisos(), "|")
	for _, t2 := range []string{"ORDERS_CREATE", "ORDERS_PAID", "ORDERS_CANCELLED", "ORDERS_UPDATED", "ORDERS_FULFILLED", "ORDERS_EDITED", "APP_UNINSTALLED"} {
		if !strings.Contains(tem, t2+" "+shopifyfake.AvisosURL) {
			t.Fatalf("falta o aviso %s: %v", t2, m.Avisos())
		}
	}
	// permissões faltando
	m.DefinirEscopos("read_orders")
	_, _, err = c.TrocarCodigo(ctx, m.Codigo(), "")
	var aut *conector.ErrAutenticacao
	if !errors.As(err, &aut) || aut.Codigo != "escopo" || !strings.Contains(aut.Msg, "write_inventory") {
		t.Fatalf("escopo: %v", err)
	}
	m.DefinirEscopos("write_orders,write_products,write_inventory,read_locations,read_orders") // write cobre read
	if _, _, err = c.TrocarCodigo(ctx, m.Codigo(), ""); err != nil {
		t.Fatalf("write_* cobre read_*: %v", err)
	}
	// moeda
	m.DefinirMoeda("USD")
	_, _, err = c.TrocarCodigo(ctx, m.Codigo(), "")
	if !errors.As(err, &aut) || aut.Codigo != "moeda" {
		t.Fatalf("moeda: %v", err)
	}
	// loja fora do domínio
	if _, _, err = c.TrocarCodigo(ctx, "codigo|evil.com", ""); !errors.As(err, &aut) {
		t.Fatalf("loja inválida: %v", err)
	}
}

// O retorno da instalação só vale com o hmac certo, com a loja pedida e sem parâmetro trocado.
func TestRetornoAssinadoELojaPedida(t *testing.T) {
	c, m := novo(t)
	ctx := context.Background()
	loja := shopifyfake.LojaPadrao
	extras := func(u string, estado string) map[string]string {
		pu, _ := url.Parse(u)
		q := pu.Query()
		return map[string]string{"shop": q.Get("shop"), "hmac": q.Get("hmac"), "timestamp": q.Get("timestamp"), "consulta_bruta": pu.RawQuery, "estado_extra": estado}
	}
	bom := shopifyfake.Retorno("https://api.nitrous.test/v1/canais/retorno/shopify", loja, shopifyfake.CodigoValido, "st", shopifyfake.ClientSecret)
	if _, conta, err := c.TrocarCodigoComExtras(ctx, shopifyfake.CodigoValido, "", extras(bom, loja)); err != nil || conta.ID != loja {
		t.Fatalf("retorno certo: %v %+v", err, conta)
	}
	var aut *conector.ErrAutenticacao
	// segredo errado
	ruim := shopifyfake.Retorno("https://x/r", loja, shopifyfake.CodigoValido, "st", "outro-segredo")
	if _, _, err := c.TrocarCodigoComExtras(ctx, shopifyfake.CodigoValido, "", extras(ruim, loja)); !errors.As(err, &aut) {
		t.Fatalf("hmac errado: %v", err)
	}
	// parâmetro adicionado depois de assinar
	e := extras(bom, loja)
	e["consulta_bruta"] += "&extra=1"
	if _, _, err := c.TrocarCodigoComExtras(ctx, shopifyfake.CodigoValido, "", e); !errors.As(err, &aut) {
		t.Fatalf("parâmetro a mais: %v", err)
	}
	// sem hmac
	e = extras(bom, loja)
	e["hmac"] = ""
	if _, _, err := c.TrocarCodigoComExtras(ctx, shopifyfake.CodigoValido, "", e); !errors.As(err, &aut) {
		t.Fatalf("sem hmac: %v", err)
	}
	// a loja que voltou não é a que foi pedida no início
	m.DefinirLoja("outra-loja.myshopify.com")
	outra := shopifyfake.Retorno("https://x/r", "outra-loja.myshopify.com", shopifyfake.CodigoValido, "st", shopifyfake.ClientSecret)
	if _, _, err := c.TrocarCodigoComExtras(ctx, shopifyfake.CodigoValido, "", extras(outra, loja)); !errors.As(err, &aut) || aut.Codigo != "loja_diferente" {
		t.Fatalf("loja diferente: %v", err)
	}
}

func TestAvisoDePedidoEDedupePelaEntrega(t *testing.T) {
	c, _ := novo(t)
	loja := shopifyfake.LojaPadrao
	for _, topico := range []string{"orders/create", "orders/paid", "orders/updated", "orders/edited", "orders/cancelled", "orders/fulfilled"} {
		corpo, cab := shopifyfake.Aviso(loja, topico, "5543210987654321098", shopifyfake.ClientSecret) // id acima de 2^53 não perde dígitos
		av, err := c.LerAviso(corpo, cab)
		if err != nil || len(av) != 1 || av[0].ExtContaID != loja || av[0].Recurso != "5543210987654321098" || av[0].Topico != "pedidos" || !strings.HasPrefix(av[0].ChaveDedupe, "shopify:"+loja+":entrega-") {
			t.Fatalf("%s: %+v %v", topico, av, err)
		}
	}
	// a mesma entrega repetida tem a mesma chave
	corpo, cab := shopifyfake.Aviso(loja, "orders/paid", "55", shopifyfake.ClientSecret)
	a1, _ := c.LerAviso(corpo, cab)
	a2, _ := c.LerAviso(corpo, cab)
	if a1[0].ChaveDedupe == "" || a1[0].ChaveDedupe != a2[0].ChaveDedupe {
		t.Fatalf("dedupe: %+v %+v", a1, a2)
	}
	// outros recursos são aceitos e ignorados
	for _, t2 := range []string{"products/update", "customers/create", "themes/publish"} {
		corpo, cab = shopifyfake.Aviso(loja, t2, "55", shopifyfake.ClientSecret)
		if av, err := c.LerAviso(corpo, cab); err != nil || len(av) != 0 {
			t.Fatalf("%s: %+v %v", t2, av, err)
		}
	}
	// corpo trocado depois de assinar; sem cabeçalho; loja inválida; id inseguro
	corpo, cab = shopifyfake.Aviso(loja, "orders/paid", "55", shopifyfake.ClientSecret)
	if _, err := c.LerAviso([]byte(strings.Replace(string(corpo), "55", "56", 1)), cab); !errors.Is(err, conector.ErrAvisoInvalido) {
		t.Fatalf("corpo trocado: %v", err)
	}
	if _, err := c.LerAviso(corpo, nil); !errors.Is(err, conector.ErrAvisoInvalido) {
		t.Fatalf("sem cabeçalho: %v", err)
	}
	corpo, cab = shopifyfake.Aviso("evil.com", "orders/paid", "55", shopifyfake.ClientSecret)
	if _, err := c.LerAviso(corpo, cab); !errors.Is(err, conector.ErrAvisoInvalido) {
		t.Fatalf("loja inválida: %v", err)
	}
	corpo, cab = shopifyfake.Aviso(loja, "orders/paid", "a/b", shopifyfake.ClientSecret)
	if av, err := c.LerAviso(corpo, cab); err != nil || len(av) != 0 {
		t.Fatalf("id inseguro: %+v %v", av, err)
	}
}

func TestAvisosDePrivacidadeEDesinstalacao(t *testing.T) {
	c, _ := novo(t)
	loja := shopifyfake.LojaPadrao
	casos := map[string]struct{ corpo, topico string }{
		"app/uninstalled":        {`{"id":1,"name":"Loja","domain":"` + loja + `"}`, "app_desinstalado"},
		"shop/redact":            {`{"shop_id":954889,"shop_domain":"` + loja + `"}`, "privacidade_loja_redact"},
		"customers/redact":       {`{"shop_id":954889,"shop_domain":"` + loja + `","customer":{"id":191167,"email":"a@nitrous.test","phone":"555"},"orders_to_redact":[299938,280263]}`, "privacidade_cliente_redact"},
		"customers/data_request": {`{"shop_id":954889,"shop_domain":"` + loja + `","orders_requested":[299938],"customer":{"id":191167,"email":"a@nitrous.test"},"data_request":{"id":9999}}`, "privacidade_cliente_dados"},
	}
	for topico, k := range casos {
		cab := shopifyfake.AvisoCabecalhos(loja, topico, []byte(k.corpo), shopifyfake.ClientSecret)
		av, err := c.LerAviso([]byte(k.corpo), cab)
		if err != nil || len(av) != 1 || av[0].Topico != k.topico || av[0].ExtContaID != loja || av[0].ChaveDedupe == "" {
			t.Fatalf("%s: %+v %v", topico, av, err)
		}
		// a loja vem do corpo, não do cabeçalho não assinado, nos avisos de privacidade
		if topico != "app/uninstalled" {
			cab2 := shopifyfake.AvisoCabecalhos("outra.myshopify.com", topico, []byte(k.corpo), shopifyfake.ClientSecret)
			if av, err := c.LerAviso([]byte(k.corpo), cab2); err != nil || av[0].ExtContaID != loja {
				t.Fatalf("%s: loja do corpo: %+v %v", topico, av, err)
			}
		}
		// assinatura errada: o service responde 401
		ruim := shopifyfake.AvisoCabecalhos(loja, topico, []byte(k.corpo), "outro")
		if _, err := c.LerAviso([]byte(k.corpo), ruim); !errors.Is(err, conector.ErrAvisoInvalido) {
			t.Fatalf("%s com segredo errado: %v", topico, err)
		}
	}
	sem := `{"shop_id":1,"shop_domain":"` + loja + `"}`
	if _, err := c.LerAviso([]byte(sem), shopifyfake.AvisoCabecalhos(loja, "customers/redact", []byte(sem), shopifyfake.ClientSecret)); !errors.Is(err, conector.ErrAvisoInvalido) {
		t.Fatalf("customers/redact sem consumidor: %v", err)
	}
}

// O status combina financeiro e envio; o desconto vira rateio; comprador, documento e endereço vêm do pedido detalhado.
func TestPedidoStatusDescontoEEndereco(t *testing.T) {
	c, m, cred := conectado(t)
	ctx := context.Background()
	casos := map[string]string{"aguardando_pagamento": "aguardando_pagamento", "confirmado": "confirmado", "pago_parcial": "pago_parcial", "pago": "pago", "pronto_envio": "pronto_envio",
		"enviado": "enviado", "cancelado": "cancelado", "invalido": "invalido", "devolucao": "devolucao"}
	for neutro, quer := range casos {
		m.AdicionarPedido(conector.PedidoCanal{ExtID: "S-" + neutro, Status: neutro, CriadoEm: time.Now(), Itens: []conector.ItemPedido{{AnuncioExtID: "A1", Qtd: 1, Preco: decimal.RequireFromString("10")}}})
		p, err := c.ObterPedido(ctx, cred, "S-"+neutro)
		if err != nil || p.Status != quer {
			t.Fatalf("%s: %q (%v)", neutro, p.Status, err)
		}
	}
	m.AdicionarPedido(conector.PedidoCanal{ExtID: "100", Status: "pago", CriadoEm: time.Now(), ExtEnvioID: "BR123", Frete: decimal.RequireFromString("12.50"),
		Itens: []conector.ItemPedido{{AnuncioExtID: "A1", VariacaoExtID: "V1", SKU: "SKU1", Titulo: "Camiseta", Qtd: 2, Preco: decimal.RequireFromString("50")}},
		Cliente: conector.CompradorCanal{Nome: "Maria Teste", Documento: "52998224725", Email: "maria@nitrous.test", Telefone: "11999990000",
			Endereco: conector.EnderecoCanal{CEP: "01310-100", Logradouro: "Avenida Paulista", Numero: "1578", Complemento: "Sala 4", Cidade: "São Paulo", UF: "SP"}}})
	m.DefinirDesconto("100", decimal.RequireFromString("20")) // 100 bruto, 20 de cupom: 80 pelas mercadorias
	p, err := c.ObterPedido(ctx, cred, "100")
	if err != nil {
		t.Fatal(err)
	}
	if !p.Total.Equal(decimal.RequireFromString("80")) || !p.Frete.Equal(decimal.RequireFromString("12.50")) || p.Itens[0].AnuncioExtID != "A1" || p.Itens[0].VariacaoExtID != "V1" || !p.Itens[0].Preco.Equal(decimal.RequireFromString("40")) {
		t.Fatalf("valores: total=%s frete=%s itens=%+v", p.Total, p.Frete, p.Itens)
	}
	e := p.Cliente.Endereco
	if !p.Detalhado || p.Cliente.Nome != "Maria Teste" || p.Cliente.Documento != "52998224725" || p.Cliente.Tipo != "PF" || p.Cliente.Email != "maria@nitrous.test" ||
		e.CEP != "01310100" || e.Logradouro != "Avenida Paulista" || e.Numero != "1578" || e.Complemento != "Sala 4" || e.UF != "SP" || p.ExtEnvioID != "BR123" || p.Comprador != "Maria Teste" {
		t.Fatalf("comprador: %+v envio=%s", p.Cliente, p.ExtEnvioID)
	}
	// o resumo da lista não traz o comprador
	l, err := c.ListarPedidos(ctx, cred, time.Now().Add(-time.Hour), "")
	if err != nil || len(l.Itens) == 0 || l.Itens[0].Detalhado || l.Itens[0].Cliente.Email != "" {
		t.Fatalf("lista: %+v %v", l, err)
	}
}

func TestDescontoIntegralEDocumentoPorAtributo(t *testing.T) {
	c, m, cred := conectado(t)
	m.AdicionarPedido(conector.PedidoCanal{ExtID: "200", Status: "pago", CriadoEm: time.Now(), Itens: []conector.ItemPedido{{AnuncioExtID: "A1", Qtd: 1, Preco: decimal.RequireFromString("30")}},
		Cliente: conector.CompradorCanal{Nome: "Empresa Teste Ltda"}})
	m.DefinirDesconto("200", decimal.RequireFromString("30"))
	m.DefinirAtributo("200", "cpf_cnpj", "11.222.333/0001-81")
	p, err := c.ObterPedido(context.Background(), cred, "200")
	if err != nil || !p.Total.IsZero() || p.Itens[0].Preco.IsNegative() || p.Cliente.Documento != "11222333000181" || p.Cliente.Tipo != "PJ" {
		t.Fatalf("%+v %v", p, err)
	}
}

// Produto com mais variações do que cabem na página completa pelas continuações; o estoque é o do local principal.
func TestAnunciosSempreComVariacoesEContinuacao(t *testing.T) {
	c, m, cred := conectado(t)
	m.VariacoesPorPagina(1)
	m.SemearAnuncios([]conector.Anuncio{
		{ExtID: "A1", Titulo: "Simples", SKU: "S1", Estado: "ativo", Preco: decimal.RequireFromString("9.90"), Qtd: 3},
		{ExtID: "A2", Titulo: "Camiseta", Estado: "pausado", Preco: decimal.RequireFromString("20"), Variacoes: []conector.Variacao{{ExtID: "V1", SKU: "P", Qtd: 1}, {ExtID: "V2", SKU: "M", Qtd: 2}, {ExtID: "V3", SKU: "G", Qtd: 4}}},
	})
	pag, err := c.ListarAnuncios(context.Background(), cred, "")
	if err != nil || len(pag.Itens) != 2 {
		t.Fatalf("%+v %v", pag, err)
	}
	a1, a2 := pag.Itens[0], pag.Itens[1]
	if len(a1.Variacoes) != 1 || a1.SKU != "S1" || a1.Qtd != 3 || a1.Estado != "ativo" {
		t.Fatalf("produto simples: %+v", a1)
	}
	if len(a2.Variacoes) != 3 || a2.Qtd != 7 || a2.Estado != "pausado" || a2.SKU != "" || a2.Variacoes[2].ExtID != "V3" {
		t.Fatalf("variações completas: %+v", a2)
	}
	if m.Chamadas("Variantes") == 0 {
		t.Fatal("deveria ter pedido a continuação das variações")
	}
}

// O estoque exige @idempotent com chave nova a cada atualização; o controle de estoque desligado é ligado antes; a recusa vira ErrRegra.
func TestEstoquePrecoIdempotenciaERastreio(t *testing.T) {
	c, m, cred := conectado(t)
	ctx := context.Background()
	m.SemearAnuncios([]conector.Anuncio{{ExtID: "A2", Estado: "ativo", Preco: decimal.RequireFromString("6"), Variacoes: []conector.Variacao{{ExtID: "V1", Qtd: 4}, {ExtID: "V2", Qtd: 9}}}})
	m.DesligarRastreio("A2", "V1")
	if err := c.AtualizarEstoque(ctx, cred, conector.Alvo{AnuncioExtID: "A2", VariacaoExtID: "V1"}, 2); err != nil {
		t.Fatal(err)
	}
	if m.Chamadas("Rastrear") != 1 {
		t.Fatal("deveria ligar o controle de estoque do item")
	}
	if err := c.AtualizarEstoque(ctx, cred, conector.Alvo{AnuncioExtID: "A2", VariacaoExtID: "V1"}, 2); err != nil {
		t.Fatal(err)
	}
	if m.Chamadas("Rastrear") != 1 {
		t.Fatal("o controle já estava ligado")
	}
	ch := m.ChavesIdempotencia()
	if len(ch) != 2 || ch[0] == "" || ch[0] == ch[1] {
		t.Fatalf("chaves de idempotência: %v", ch)
	}
	if err := c.AtualizarEstoque(ctx, cred, conector.Alvo{AnuncioExtID: "A2"}, 1); err == nil {
		t.Fatal("sem variação e com duas, deveria recusar")
	}
	if err := c.AtualizarPreco(ctx, cred, conector.Alvo{AnuncioExtID: "A2", VariacaoExtID: "V2"}, decimal.RequireFromString("7.5")); err != nil {
		t.Fatal(err)
	}
	a, _ := m.Anuncio("A2")
	if a.Variacoes[0].Qtd != 2 || a.Variacoes[1].Qtd != 9 || !a.Preco.Equal(decimal.RequireFromString("7.50")) {
		t.Fatalf("no canal: %+v", a)
	}
	m.RecusarProxima("Price must be greater than 0")
	err := c.AtualizarPreco(ctx, cred, conector.Alvo{AnuncioExtID: "A2", VariacaoExtID: "V2"}, decimal.RequireFromString("1"))
	var regra *conector.ErrRegra
	if !errors.As(err, &regra) || !strings.Contains(regra.Msg, "Price must") {
		t.Fatalf("userErrors: %v", err)
	}
	if err := c.AtualizarEstoque(ctx, cred, conector.Alvo{AnuncioExtID: "A2", VariacaoExtID: "NAO"}, 1); !errors.As(err, &regra) {
		t.Fatalf("variação inexistente: %v", err)
	}
}

// O estouro de pontos volta com HTTP 200 e erro THROTTLED: vira ErrLimite com a espera que falta.
func TestThrottledVemComoErroGraphQL(t *testing.T) {
	c, m, cred := conectado(t)
	m.DefinirBalde(1000, 100, 50)
	m.ThrottleProximas(1)
	_, err := c.ListarAnuncios(context.Background(), cred, "")
	var lim *conector.ErrLimite
	if !errors.As(err, &lim) || lim.Espera != 10*time.Second {
		t.Fatalf("THROTTLED: %v", err)
	}
}

func TestRenovacaoGiraORefreshTokenEDesinstalarRevoga(t *testing.T) {
	c, m, cred := conectado(t)
	nova, err := c.Renovar(context.Background(), cred)
	if err != nil || nova.Acesso == cred.Acesso || nova.Renovacao == cred.Renovacao || nova.ContaExtID != cred.ContaExtID {
		t.Fatalf("renovar: %v", err)
	}
	if _, err := c.ListarAnuncios(context.Background(), nova, ""); err != nil {
		t.Fatalf("o token novo vale: %v", err)
	}
	m.RevogarTokens()
	var aut *conector.ErrAutenticacao
	if _, err := c.Renovar(context.Background(), nova); !errors.As(err, &aut) {
		t.Fatalf("depois de desinstalar: %v", err)
	}
}

// consultaAssinada monta a consulta do retorno com os parâmetros dados, assinada sobre os valores decodificados (como a Shopify faz).
func consultaAssinada(params map[string]string) string {
	chaves := make([]string, 0, len(params))
	for k := range params {
		chaves = append(chaves, k)
	}
	sort.Strings(chaves)
	partes := make([]string, 0, len(chaves))
	q := url.Values{}
	for _, k := range chaves {
		partes = append(partes, k+"="+params[k])
		q.Set(k, params[k])
	}
	q.Set("hmac", shopify.AssinaturaRetorno(shopifyfake.ClientSecret, strings.Join(partes, "&")))
	return q.Encode()
}

func extrasDe(consulta string) map[string]string {
	q, _ := url.ParseQuery(consulta)
	return map[string]string{"shop": q.Get("shop"), "hmac": q.Get("hmac"), "timestamp": q.Get("timestamp"), "consulta_bruta": consulta, "estado_extra": q.Get("shop")}
}

// Valores com «%» e «=» (o host vem em base64) são assinados decodificados; e um retorno assinado velho não vale.
func TestRetornoComValorCodificadoECarimboVelho(t *testing.T) {
	c, _ := novo(t)
	ctx := context.Background()
	loja := shopifyfake.LojaPadrao
	agora := strconv.FormatInt(time.Now().Unix(), 10)
	p := map[string]string{"code": shopifyfake.CodigoValido, "host": "a=b&c d", "shop": loja, "state": "st", "timestamp": agora}
	if _, conta, err := c.TrocarCodigoComExtras(ctx, shopifyfake.CodigoValido, "", extrasDe(consultaAssinada(p))); err != nil || conta.ID != loja {
		t.Fatalf("valor codificado: %v %+v", err, conta)
	}
	var aut *conector.ErrAutenticacao
	p["timestamp"] = strconv.FormatInt(time.Now().Add(-11*time.Minute).Unix(), 10)
	if _, _, err := c.TrocarCodigoComExtras(ctx, shopifyfake.CodigoValido, "", extrasDe(consultaAssinada(p))); !errors.As(err, &aut) {
		t.Fatalf("carimbo velho: %v", err)
	}
	p["timestamp"] = strconv.FormatInt(time.Now().Add(-5*time.Minute).Unix(), 10)
	if _, _, err := c.TrocarCodigoComExtras(ctx, shopifyfake.CodigoValido, "", extrasDe(consultaAssinada(p))); err != nil {
		t.Fatalf("carimbo de 5 min deve valer: %v", err)
	}
}

// Sem o id da entrega, a chave de dedupe vem do hash do corpo: igual para o mesmo corpo, diferente para outro.
func TestAvisoSemIdDeEntregaUsaHashDoCorpo(t *testing.T) {
	c, _ := novo(t)
	loja := shopifyfake.LojaPadrao
	chave := func(id string) string {
		corpo, cab := shopifyfake.Aviso(loja, "orders/paid", id, shopifyfake.ClientSecret)
		cab.Del("X-Shopify-Webhook-Id")
		av, err := c.LerAviso(corpo, cab)
		if err != nil || len(av) != 1 {
			t.Fatalf("%v %+v", err, av)
		}
		return av[0].ChaveDedupe
	}
	if a, b := chave("55"), chave("55"); a == "" || a != b || !strings.Contains(a, ":h:") {
		t.Fatalf("mesmo corpo: %q %q", a, b)
	}
	if chave("55") == chave("56") {
		t.Fatal("corpos diferentes com a mesma chave")
	}
	if got := c.URLAutorizacao("s", "r"); got != "" {
		t.Fatalf("URLAutorizacao sem loja deve ser vazia: %q", got)
	}
}

// DUP-237: a Shopify lê o id com o conector.IDFlex; id como objeto ou lista é aviso inválido (antes virava id vazio), e o número
// acima de 2^53 e o texto com espaços seguem como eram.
func TestAvisoIDComoObjetoOuLista(t *testing.T) {
	c, _ := novo(t)
	loja := shopifyfake.LojaPadrao
	ler := func(corpo string) ([]conector.Aviso, error) {
		return c.LerAviso([]byte(corpo), shopifyfake.AvisoCabecalhos(loja, "orders/paid", []byte(corpo), shopifyfake.ClientSecret))
	}
	for _, ruim := range []string{`{"id":{}}`, `{"id":[1]}`} {
		if _, err := ler(ruim); !errors.Is(err, conector.ErrAvisoInvalido) {
			t.Fatalf("%s: %v", ruim, err)
		}
	}
	for corpo, quer := range map[string]string{`{"id":9007199254740993}`: "9007199254740993", `{"id":" 77 "}`: "77"} {
		if av, err := ler(corpo); err != nil || len(av) != 1 || av[0].Recurso != quer {
			t.Fatalf("%s: %+v %v", corpo, av, err)
		}
	}
}
