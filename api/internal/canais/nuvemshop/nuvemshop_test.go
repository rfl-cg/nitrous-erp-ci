package nuvemshop_test

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/canais/conector/contrato"
	"nitrous/api/internal/canais/nuvemshop"
	"nitrous/api/internal/canais/nuvemshop/nuvemshopfake"
)

func cfgFake(m *nuvemshopfake.Mundo) nuvemshop.Config {
	return nuvemshop.Config{AppID: nuvemshopfake.AppID, ClientSecret: nuvemshopfake.ClientSecret, AvisosURL: nuvemshopfake.AvisosURL,
		APIURL: m.URL + "/" + nuvemshopfake.Versao, SiteURL: m.URL}
}

func novo(t *testing.T) (*nuvemshop.Conector, *nuvemshopfake.Mundo) {
	t.Helper()
	m := nuvemshopfake.NovoMundo()
	t.Cleanup(m.Fechar)
	c, err := nuvemshop.Novo(cfgFake(m), nil)
	if err != nil {
		t.Fatal(err)
	}
	return c, m
}

// A Nuvemshop falsa diz a espera no X-Rate-Limit-Reset: a suíte roda o caso do reset nela (sem isto, ele pularia calado).
var _ contrato.MundoComReset = (*nuvemshopfake.Mundo)(nil)

// O conector da Nuvemshop cumpre o mesmo contrato dos outros canais, diante da Nuvemshop falsa.
func TestContratoConectorNuvemshop(t *testing.T) {
	contrato.Suite(t, func(t *testing.T) (conector.Conector, contrato.Mundo) {
		c, m := novo(t)
		return c, m
	})
}

// O vetor da assinatura foi calculado fora do Go: HMAC-SHA256(chave, corpo) em hexadecimal.
func TestAssinaturaDoAviso(t *testing.T) {
	got := nuvemshop.AssinaturaAviso("segredo-teste", []byte(`{"store_id":7001,"event":"order/paid","id":55}`))
	if got != "1c5c1bf5dfeaaaf22eca99e68a601fadc5c84558d8a4a8a36eaa2271af7b93bb" {
		t.Fatalf("assinatura: %s", got)
	}
}

func TestConfigEProducao(t *testing.T) {
	for nome, cfg := range map[string]nuvemshop.Config{
		"app_id não numérico":  {AppID: "abc", ClientSecret: "x"},
		"sem segredo":          {AppID: "1", ClientSecret: ""},
		"API trocada em prod":  {AppID: "1", ClientSecret: "x", APIURL: "http://127.0.0.1:1", Producao: true},
		"site trocado em prod": {AppID: "1", ClientSecret: "x", SiteURL: "http://x", Producao: true},
	} {
		if _, err := nuvemshop.Novo(cfg, nil); err == nil {
			t.Fatalf("%s deveria ser recusado", nome)
		}
	}
	c, err := nuvemshop.Novo(nuvemshop.Config{AppID: "9001", ClientSecret: "segredo-do-aplicativo", Producao: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	u := c.URLAutorizacao("st-1", "https://api.nitrous.test/v1/canais/retorno/nuvemshop")
	if !strings.HasPrefix(u, nuvemshop.SitePadrao+"/apps/9001/authorize?") || strings.Contains(u, "segredo-do-aplicativo") {
		t.Fatalf("URL de autorização: %s", u)
	}
	pu, _ := url.Parse(u)
	if pu.Query().Get("state") != "st-1" {
		t.Fatalf("o state precisa ir na URL: %s", u)
	}
}

// A troca do código confere as permissões, lê a loja e cadastra os avisos uma vez só (reconectar não duplica).
func TestTrocaDoCodigoPermissoesEAvisos(t *testing.T) {
	c, m := novo(t)
	ctx := context.Background()
	m.DefinirEscopos("read_orders")
	_, _, err := c.TrocarCodigo(ctx, m.Codigo(), "")
	var aut *conector.ErrAutenticacao
	if !errors.As(err, &aut) || !strings.Contains(aut.Msg, "write_products") {
		t.Fatalf("faltando permissão deveria explicar o que falta: %v", err)
	}
	m.DefinirEscopos("read_orders,read_products,write_products")
	cred, conta, err := c.TrocarCodigo(ctx, m.Codigo(), "")
	if err != nil || conta.ID != m.Loja() || conta.Tipo != "PJ" || conta.Apelido == "" || cred.ContaExtID != m.Loja() || len(conta.Escopos) != 3 {
		t.Fatalf("troca: %+v %v", conta, err)
	}
	if got := len(m.Webhooks()); got != 7 {
		t.Fatalf("esperava 7 webhooks cadastrados, há %d: %v", got, m.Webhooks())
	}
	if _, _, err := c.TrocarCodigo(ctx, m.Codigo(), ""); err != nil || len(m.Webhooks()) != 7 {
		t.Fatalf("reconectar não pode duplicar os webhooks: %v %v", err, m.Webhooks())
	}
	if m.SemUserAgent() != 0 {
		t.Fatal("toda chamada precisa levar User-Agent")
	}
	// loja de pessoa física não passa pelo service (só PJ), mas o conector informa o tipo
	m.DefinirLoja(m.Loja(), "12345678909")
	if _, conta, err := c.TrocarCodigo(ctx, m.Codigo(), ""); err != nil || conta.Tipo != "PF" {
		t.Fatalf("documento de 11 dígitos é PF: %+v %v", conta, err)
	}
	// CNPJ alfanumérico com 3 letras tem 11 dígitos, mas a loja é pessoa jurídica (ROB-133)
	m.DefinirLoja(m.Loja(), "12.XYZ.345/0001-55")
	if _, conta, err := c.TrocarCodigo(ctx, m.Codigo(), ""); err != nil || conta.Tipo != "PJ" {
		t.Fatalf("CNPJ alfanumérico é PJ: %+v %v", conta, err)
	}
	// o token novo derruba o antigo (a Nuvemshop emite um por vez)
	antiga, _, _ := c.TrocarCodigo(ctx, m.Codigo(), "")
	nova, _, _ := c.TrocarCodigo(ctx, m.Codigo(), "")
	if _, err := c.ListarAnuncios(ctx, antiga, ""); !errors.As(err, &aut) {
		t.Fatalf("o token antigo deveria ser recusado: %v", err)
	}
	if _, err := c.ListarAnuncios(ctx, nova, ""); err != nil {
		t.Fatalf("o token novo deveria valer: %v", err)
	}
}

func TestAvisoSoDePedidoEComAssinatura(t *testing.T) {
	c, _ := novo(t)
	corpo, cab := nuvemshopfake.Aviso("7001", "order/paid", "55", nuvemshopfake.ClientSecret)
	av, err := c.LerAviso(corpo, cab)
	if err != nil || len(av) != 1 || av[0].ExtContaID != "7001" || av[0].Recurso != "55" || av[0].Topico != "pedidos" {
		t.Fatalf("aviso: %+v %v", av, err)
	}
	// outros recursos são aceitos e ignorados (os de privacidade têm teste próprio)
	for _, ev := range []string{"product/updated", "domain/updated", "customers/created"} {
		corpo, cab = nuvemshopfake.Aviso("7001", ev, "55", nuvemshopfake.ClientSecret)
		if av, err := c.LerAviso(corpo, cab); err != nil || len(av) != 0 {
			t.Fatalf("%s: %+v %v", ev, av, err)
		}
	}
	// corpo trocado depois de assinar
	corpo, cab = nuvemshopfake.Aviso("7001", "order/paid", "55", nuvemshopfake.ClientSecret)
	if _, err := c.LerAviso([]byte(strings.Replace(string(corpo), "55", "56", 1)), cab); !errors.Is(err, conector.ErrAvisoInvalido) {
		t.Fatalf("corpo trocado: %v", err)
	}
	if _, err := c.LerAviso(corpo, nil); !errors.Is(err, conector.ErrAvisoInvalido) {
		t.Fatalf("sem cabeçalho: %v", err)
	}
	// pedido com id fora do formato nunca vira aviso
	corpo, cab = nuvemshopfake.Aviso("7001", "order/paid", "a/b", nuvemshopfake.ClientSecret)
	if av, err := c.LerAviso(corpo, cab); err != nil || len(av) != 0 {
		t.Fatalf("id inseguro: %+v %v", av, err)
	}
}

// O status do pedido combina os três estados; desconto vira rateio nos itens; o comprador e o endereço vêm do pedido detalhado.
func TestPedidoStatusDescontoEEndereco(t *testing.T) {
	c, m := novo(t)
	cred, _, err := c.TrocarCodigo(context.Background(), m.Codigo(), "")
	if err != nil {
		t.Fatal(err)
	}
	cliente := conector.CompradorCanal{Nome: "Cliente Teste", Documento: "52998224725", Email: "cliente@nitrous.test", Telefone: "11999990000",
		Endereco: conector.EnderecoCanal{CEP: "01310100", Logradouro: "Avenida Paulista", Numero: "1000", Complemento: "Sala 2", Bairro: "Bela Vista", Cidade: "São Paulo", UF: "SP"}}
	m.AdicionarPedido(conector.PedidoCanal{ExtID: "101", Status: "pronto_envio", Total: decimal.RequireFromString("40"), Frete: decimal.RequireFromString("12.50"), PagoEm: time.Now(), ExtEnvioID: "BR123",
		Itens: []conector.ItemPedido{{AnuncioExtID: "5001", VariacaoExtID: "50011", SKU: "CAM-01", Titulo: "Camiseta", Qtd: 2, Preco: decimal.RequireFromString("20")}}, Cliente: cliente})
	p, err := c.ObterPedido(context.Background(), cred, "101")
	if err != nil {
		t.Fatal(err)
	}
	if p.Status != "pronto_envio" || !p.Total.Equal(decimal.RequireFromString("40")) || !p.Frete.Equal(decimal.RequireFromString("12.50")) || p.ExtEnvioID != "BR123" || p.PagoEm.IsZero() || !p.Detalhado {
		t.Fatalf("pedido: %+v", p)
	}
	if p.Itens[0].AnuncioExtID != "5001" || p.Itens[0].VariacaoExtID != "50011" || p.Itens[0].SKU != "CAM-01" || p.Itens[0].Qtd != 2 {
		t.Fatalf("item: %+v", p.Itens[0])
	}
	got := p.Cliente
	if got.Nome != "Cliente Teste" || got.Documento != "52998224725" || got.Tipo != "PF" || got.Endereco.UF != "SP" || got.Endereco.Numero != "1000" || got.Endereco.Cidade != "São Paulo" || got.Email != "cliente@nitrous.test" {
		t.Fatalf("cliente: %+v", got)
	}
	for neutro, quer := range map[string]string{"aguardando_pagamento": "aguardando_pagamento", "confirmado": "confirmado", "pago": "pago", "enviado": "enviado", "entregue": "entregue",
		"cancelado": "cancelado", "invalido": "invalido", "devolucao": "devolucao", "pago_parcial": "pago_parcial"} {
		m.MudarStatus("101", neutro)
		if p, err := c.ObterPedido(context.Background(), cred, "101"); err != nil || p.Status != quer {
			t.Fatalf("%s: %+v %v", neutro, p.Status, err)
		}
	}
	// a lista traz o resumo (sem o comprador)
	lista, err := c.ListarPedidos(context.Background(), cred, time.Now().Add(-time.Hour), "")
	if err != nil || len(lista.Itens) != 1 || lista.Itens[0].Detalhado {
		t.Fatalf("lista: %+v %v", lista, err)
	}
	// nada novo desde amanhã: a Nuvemshop responde 404 e o conector devolve a lista vazia
	if lista, err = c.ListarPedidos(context.Background(), cred, time.Now().Add(24*time.Hour), ""); err != nil || len(lista.Itens) != 0 {
		t.Fatalf("lista vazia: %+v %v", lista, err)
	}
}

// Todo produto vira anúncio com variações; atualizar sem informar a variação só vale para produto de variação única.
func TestAnunciosSempreComVariacoes(t *testing.T) {
	c, m := novo(t)
	cred, _, err := c.TrocarCodigo(context.Background(), m.Codigo(), "")
	if err != nil {
		t.Fatal(err)
	}
	m.AdicionarAnuncio(conector.Anuncio{ExtID: "5001", Titulo: "Simples", SKU: "SIM-01", Estado: "ativo", Preco: decimal.RequireFromString("10"), Qtd: 4})
	m.AdicionarAnuncio(conector.Anuncio{ExtID: "5002", Titulo: "Grade", Estado: "ativo", Preco: decimal.RequireFromString("20"), Variacoes: []conector.Variacao{{ExtID: "50021", SKU: "G-P", Qtd: 1}, {ExtID: "50022", SKU: "G-M", Qtd: 2}}})
	out, err := c.ObterAnuncios(context.Background(), cred, []string{"5001", "5002"})
	if err != nil || len(out) != 2 || len(out[0].Variacoes) != 1 || out[0].SKU != "SIM-01" || out[0].Variacoes[0].SKU != "SIM-01" || out[1].Qtd != 3 {
		t.Fatalf("anúncios: %+v %v", out, err)
	}
	var regra *conector.ErrRegra
	if err := c.AtualizarEstoque(context.Background(), cred, conector.Alvo{AnuncioExtID: "5002"}, 5); !errors.As(err, &regra) {
		t.Fatalf("grade sem variação indicada deveria recusar: %v", err)
	}
	if err := c.AtualizarEstoque(context.Background(), cred, conector.Alvo{AnuncioExtID: "5002", VariacaoExtID: "50022"}, -3); err != nil {
		t.Fatal(err) // saldo negativo vai como zero
	}
	if a, _ := m.Anuncio("5002"); a.Variacoes[1].Qtd != 0 || a.Variacoes[0].Qtd != 1 {
		t.Fatalf("só a variação indicada muda: %+v", a)
	}
}

// Desconto de 100% (ou maior que o subtotal): as mercadorias saem a zero, nunca com preço negativo nem rateio quebrado.
func TestDescontoIntegralZeraOsItens(t *testing.T) {
	c, m := novo(t)
	cred, _, err := c.TrocarCodigo(context.Background(), m.Codigo(), "")
	if err != nil {
		t.Fatal(err)
	}
	m.AdicionarPedido(conector.PedidoCanal{ExtID: "301", Status: "pago", Frete: decimal.RequireFromString("10"), Itens: []conector.ItemPedido{{AnuncioExtID: "5001", Qtd: 2, Preco: decimal.RequireFromString("30")}}})
	m.DefinirDesconto("301", decimal.RequireFromString("60.00")) // 100% do subtotal (cupom)
	p, err := c.ObterPedido(context.Background(), cred, "301")
	if err != nil || !p.Itens[0].Preco.IsZero() || !p.Total.IsZero() || !p.Frete.Equal(decimal.RequireFromString("10")) {
		t.Fatalf("desconto de 100%%: %+v %v", p, err)
	}
	m.DefinirDesconto("301", decimal.RequireFromString("80.00")) // maior que o subtotal: também zera
	if p, err = c.ObterPedido(context.Background(), cred, "301"); err != nil || !p.Itens[0].Preco.IsZero() {
		t.Fatalf("desconto maior que o subtotal: %+v %v", p, err)
	}
	m.DefinirDesconto("301", decimal.RequireFromString("15.00")) // 25%: rateio proporcional
	if p, err = c.ObterPedido(context.Background(), cred, "301"); err != nil || !p.Itens[0].Preco.Equal(decimal.RequireFromString("22.50")) || !p.Total.Equal(decimal.RequireFromString("45")) {
		t.Fatalf("desconto de 25%%: %+v %v", p, err)
	}
}

func TestAvisosDePrivacidadeEDesinstalacao(t *testing.T) {
	c, _ := novo(t)
	casos := map[string]struct{ corpo, topico string }{
		"app/uninstalled":        {`{"store_id":7001,"event":"app/uninstalled"}`, "app_desinstalado"},
		"store/redact":           {`{"store_id":7001,"event":"store/redact"}`, "privacidade_loja_redact"},
		"customers/redact":       {`{"store_id":7001,"event":"customers/redact","customer":{"id":55,"email":"a@nitrous.test","identification":"52998224725"},"orders_to_redact":[1,2]}`, "privacidade_cliente_redact"},
		"customers/data_request": {`{"store_id":7001,"event":"customers/data_request","customer":{"id":55},"orders_requested":[1],"data_request":{"id":9}}`, "privacidade_cliente_dados"},
	}
	for ev, k := range casos {
		av, err := c.LerAviso([]byte(k.corpo), nuvemshopfake.AvisoCorpo([]byte(k.corpo), nuvemshopfake.ClientSecret))
		if err != nil || len(av) != 1 || av[0].Topico != k.topico || av[0].ExtContaID != "7001" || (strings.HasPrefix(k.topico, "privacidade_cliente") && av[0].ChaveDedupe == "") {
			t.Fatalf("%s: %+v %v", ev, av, err)
		}
		if _, err := c.LerAviso([]byte(k.corpo), nuvemshopfake.AvisoCorpo([]byte(k.corpo), "outro")); !errors.Is(err, conector.ErrAvisoInvalido) {
			t.Fatalf("%s com segredo errado: %v", ev, err)
		}
	}
	semCliente := `{"store_id":7001,"event":"customers/redact"}`
	if _, err := c.LerAviso([]byte(semCliente), nuvemshopfake.AvisoCorpo([]byte(semCliente), nuvemshopfake.ClientSecret)); !errors.Is(err, conector.ErrAvisoInvalido) {
		t.Fatalf("customers/redact sem consumidor: %v", err)
	}
	for _, ev := range []string{"order/updated", "order/edited"} {
		corpo, cab := nuvemshopfake.Aviso("7001", ev, "55", nuvemshopfake.ClientSecret)
		if av, err := c.LerAviso(corpo, cab); err != nil || len(av) != 1 || av[0].Topico != "pedidos" {
			t.Fatalf("%s: %+v %v", ev, av, err)
		}
	}
}

// Os sete webhooks de pedido são cadastrados (inclui order/updated e order/edited).
func TestWebhooksCadastradosIncluemAtualizacoes(t *testing.T) {
	c, m := novo(t)
	if _, _, err := c.TrocarCodigo(context.Background(), m.Codigo(), ""); err != nil {
		t.Fatal(err)
	}
	tem := strings.Join(m.Webhooks(), "|")
	for _, ev := range []string{"order/created", "order/paid", "order/cancelled", "order/packed", "order/fulfilled", "order/updated", "order/edited"} {
		if !strings.Contains(tem, ev+" ") {
			t.Fatalf("falta o webhook %s: %v", ev, m.Webhooks())
		}
	}
}
