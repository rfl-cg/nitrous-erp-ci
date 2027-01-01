package shopee_test

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/canais/conector/contrato"
	"nitrous/api/internal/canais/shopee"
	"nitrous/api/internal/canais/shopee/shopeefake"
)

func cfgFake(m *shopeefake.Mundo) shopee.Config {
	return shopee.Config{PartnerID: shopeefake.PartnerID, PartnerKey: shopeefake.PartnerKey, PushKey: shopeefake.PushKey, PushURL: shopeefake.PushURL, APIURL: m.URL, AuthURL: m.URL}
}

func novo(t *testing.T) (*shopee.Conector, *shopeefake.Mundo) {
	t.Helper()
	m := shopeefake.NovoMundo()
	c, err := shopee.Novo(cfgFake(m), nil)
	if err != nil {
		t.Fatal(err)
	}
	return c, m
}

func conectar(t *testing.T, c *shopee.Conector, m *shopeefake.Mundo) conector.Credencial {
	t.Helper()
	cred, _, err := c.TrocarCodigo(context.Background(), m.Codigo(), "https://api.nitrous.test/v1/canais/retorno/shopee")
	if err != nil {
		t.Fatal(err)
	}
	return cred
}

// O conector da Shopee cumpre o mesmo contrato do conector falso e o do Mercado Livre, diante da Shopee falsa.
func TestContratoConectorShopee(t *testing.T) {
	contrato.Suite(t, func(t *testing.T) (conector.Conector, contrato.Mundo) {
		c, m := novo(t)
		return c, m
	})
}

// A assinatura é HMAC-SHA256 em hexadecimal sobre partner_id + caminho + timestamp (vetor calculado fora do Go).
func TestAssinaturaShopee(t *testing.T) {
	base := shopee.BasePublica(1000123, "/api/v2/shop/auth_partner", 1700000000)
	if base != "1000123/api/v2/shop/auth_partner1700000000" {
		t.Fatalf("base: %s", base)
	}
	if got := shopee.Assinar("test-key", base); got != "793248e38c5363f2148a5ff4104c04488dfe79f062c5ad57a91d6c20b677a27d" {
		t.Fatalf("assinatura: %s", got)
	}
	if got := shopee.BaseLoja(1000123, "/api/v2/order/get_order_list", 1700000000, "tok", "7001"); got != "1000123/api/v2/order/get_order_list1700000000tok7001" {
		t.Fatalf("base da loja: %s", got)
	}
	if got := shopee.AssinaturaPush("push-key", "https://api.nitrous.test/v1/canais/avisos/shopee", []byte(`{"code":3}`)); got != "3331b5d8429f439ef569cb95a64b872e6696660a611739eb819acdf3e46f2fbb" {
		t.Fatalf("assinatura do push: %s", got)
	}
}

func TestShopeeConfigEProducao(t *testing.T) {
	if _, err := shopee.Novo(shopee.Config{PartnerID: "abc", PartnerKey: "x"}, nil); err == nil {
		t.Fatal("partner_id não numérico deveria recusar")
	}
	if _, err := shopee.Novo(shopee.Config{PartnerID: "1", PartnerKey: ""}, nil); err == nil {
		t.Fatal("sem partner_key deveria recusar")
	}
	if _, err := shopee.Novo(shopee.Config{PartnerID: "1", PartnerKey: "x", APIURL: "http://127.0.0.1:1", Producao: true}, nil); err == nil {
		t.Fatal("em produção a URL da API não pode ser trocada")
	}
	if _, err := shopee.Novo(shopee.Config{PartnerID: "1", PartnerKey: "x", AuthURL: "http://x", Producao: true}, nil); err == nil {
		t.Fatal("em produção a URL de autorização não pode ser trocada")
	}
	c, err := shopee.Novo(shopee.Config{PartnerID: "1000123", PartnerKey: "segredo-da-parceira", Producao: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	u := c.URLAutorizacao("st-1", "https://api.nitrous.test/v1/canais/retorno/shopee")
	if !strings.HasPrefix(u, shopee.APIPadrao+"/api/v2/shop/auth_partner?") || strings.Contains(u, "segredo-da-parceira") {
		t.Fatalf("URL de autorização: %s", u)
	}
	pu, _ := url.Parse(u)
	q := pu.Query()
	ts := q.Get("timestamp")
	if q.Get("partner_id") != "1000123" || q.Get("sign") == "" || ts == "" {
		t.Fatalf("faltam parâmetros: %s", u)
	}
	// o state viaja dentro do redirect (a Shopee não o devolve sozinha)
	red, _ := url.Parse(q.Get("redirect"))
	if red.Query().Get("state") != "st-1" || !strings.HasSuffix(red.Path, "/v1/canais/retorno/shopee") {
		t.Fatalf("redirect: %s", q.Get("redirect"))
	}
}

func TestShopeeTrocaDoCodigoExigeALoja(t *testing.T) {
	c, m := novo(t)
	defer m.Fechar()
	_, _, err := c.TrocarCodigoComExtras(context.Background(), shopeefake.CodigoValido, "https://x", map[string]string{"main_account_id": "55"})
	var aut *conector.ErrAutenticacao
	if !errors.As(err, &aut) || !strings.Contains(aut.Msg, "principal") {
		t.Fatalf("conta principal deveria ser recusada com explicação: %v", err)
	}
	_, _, err = c.TrocarCodigoComExtras(context.Background(), shopeefake.CodigoValido, "https://x", map[string]string{})
	if !errors.As(err, &aut) {
		t.Fatalf("sem loja deveria recusar: %v", err)
	}
	cred, conta, err := c.TrocarCodigoComExtras(context.Background(), shopeefake.CodigoValido, "https://x", map[string]string{"shop_id": m.Loja()})
	if err != nil || conta.ID != m.Loja() || conta.Tipo != "PJ" || conta.Apelido == "" || cred.ContaExtID != m.Loja() {
		t.Fatalf("troca: %+v %+v %v", conta, cred, err)
	}
	// loja de outra região não entra
	m.DefinirLoja(m.Loja(), "SG")
	_, _, err = c.TrocarCodigoComExtras(context.Background(), shopeefake.CodigoValido, "https://x", map[string]string{"shop_id": m.Loja()})
	if !errors.As(err, &aut) || aut.Codigo != "regiao" {
		t.Fatalf("loja fora do Brasil deveria ser recusada: %v", err)
	}
}

// A Shopee confere a assinatura de cada chamada: chave de parceira errada = recusa de configuração, nunca de autenticação do vendedor.
func TestShopeeChaveErradaNaoDerrubaAConta(t *testing.T) {
	m := shopeefake.NovoMundo()
	defer m.Fechar()
	cfg := cfgFake(m)
	cfg.PartnerKey = "chave-errada"
	c, _ := shopee.Novo(cfg, nil)
	_, _, err := c.TrocarCodigo(context.Background(), m.Codigo(), "https://x")
	var ind *conector.ErrIndisponivel
	if !errors.As(err, &ind) || !strings.Contains(ind.Msg, "configuração") {
		t.Fatalf("assinatura recusada deveria ser erro de configuração: %v", err)
	}
}

func TestShopeePushAssinado(t *testing.T) {
	c, m := novo(t)
	defer m.Fechar()
	agora := time.Now().Unix()
	corpo, cab := shopeefake.Push("7001", "SN123", "READY_TO_SHIP", agora, shopeefake.PushKey, shopeefake.PushURL)
	av, err := c.LerAviso(corpo, cab)
	if err != nil || len(av) != 1 {
		t.Fatalf("push válido: %v %+v", err, av)
	}
	a := av[0]
	if a.ExtContaID != "7001" || a.Topico != "pedidos" || a.Recurso != "SN123" || !strings.HasPrefix(a.ChaveDedupe, "shopee:7001:SN123:") {
		t.Fatalf("aviso: %+v", a)
	}
	// o mesmo status em outra hora tem outra chave (não é repetição); o mesmo push repetido tem a mesma
	c2, cab2 := shopeefake.Push("7001", "SN123", "READY_TO_SHIP", agora, shopeefake.PushKey, shopeefake.PushURL)
	av2, _ := c.LerAviso(c2, cab2)
	if av2[0].ChaveDedupe != a.ChaveDedupe {
		t.Fatal("o mesmo push deveria repetir a chave")
	}
	c3, cab3 := shopeefake.Push("7001", "SN123", "SHIPPED", agora+100, shopeefake.PushKey, shopeefake.PushURL)
	av3, _ := c.LerAviso(c3, cab3)
	if av3[0].ChaveDedupe == a.ChaveDedupe {
		t.Fatal("outro status deveria ter outra chave")
	}
	invalidos := map[string]func() ([]byte, http.Header){
		"corpo adulterado": func() ([]byte, http.Header) { return []byte(strings.Replace(string(corpo), "SN123", "SN999", 1)), cab },
		"chave errada": func() ([]byte, http.Header) {
			return shopeefake.Push("7001", "SN123", "X", 1, "outra", shopeefake.PushURL)
		},
		"url errada": func() ([]byte, http.Header) {
			return shopeefake.Push("7001", "SN123", "X", 1, shopeefake.PushKey, "https://outro.test/push")
		},
		"sem cabeçalho":     func() ([]byte, http.Header) { return corpo, http.Header{} },
		"cabeçalho não hex": func() ([]byte, http.Header) { return corpo, http.Header{"Authorization": {"zzzz"}} },
		"cabeçalho curto":   func() ([]byte, http.Header) { return corpo, http.Header{"Authorization": {"abcd"}} },
	}
	for nome, f := range invalidos {
		b, h := f()
		if _, err := c.LerAviso(b, h); !errors.Is(err, conector.ErrAvisoInvalido) {
			t.Fatalf("%s deveria ser recusado: %v", nome, err)
		}
	}
	// sem URL do push cadastrada não há como conferir: nada é aceito
	cfg := cfgFake(m)
	cfg.PushURL = ""
	sem, _ := shopee.Novo(cfg, nil)
	if _, err := sem.LerAviso(corpo, cab); !errors.Is(err, conector.ErrAvisoInvalido) {
		t.Fatalf("sem PushURL deveria recusar: %v", err)
	}
	// push de outro assunto (produto) é assinado, mas ignorado
	outro := []byte(`{"code":8,"shop_id":7001,"timestamp":1,"data":{}}`)
	h := http.Header{"Authorization": {shopee.AssinaturaPush(shopeefake.PushKey, shopeefake.PushURL, outro)}}
	if av, err := c.LerAviso(outro, h); err != nil || len(av) != 0 {
		t.Fatalf("assunto desconhecido deveria ser ignorado: %v %+v", err, av)
	}
	// order_sn fora do formato é ignorado (nada vai à busca)
	ruim := []byte(`{"code":3,"shop_id":7001,"timestamp":1,"data":{"ordersn":"a/../b","status":"X"}}`)
	h = http.Header{"Authorization": {shopee.AssinaturaPush(shopeefake.PushKey, shopeefake.PushURL, ruim)}}
	if av, err := c.LerAviso(ruim, h); err != nil || len(av) != 0 {
		t.Fatalf("order_sn estranho deveria ser ignorado: %v %+v", err, av)
	}
}

func TestShopeeMapaDeStatus(t *testing.T) {
	quer := map[string]string{"UNPAID": "aguardando_pagamento", "READY_TO_SHIP": "pago", "INVOICE_PENDING": "aguardando_nota", "PROCESSED": "pronto_envio",
		"SHIPPED": "enviado", "TO_CONFIRM_RECEIVE": "enviado", "COMPLETED": "entregue", "IN_CANCEL": "em_cancelamento", "CANCELLED": "cancelado", "TO_RETURN": "devolucao", "NOVO_STATUS": "novo_status"}
	for de, para := range quer {
		if got := shopee.StatusNeutro(de); got != para {
			t.Errorf("%s -> %s (esperava %s)", de, got, para)
		}
	}
}

// A Shopee só aceita janelas de 15 dias: o conector percorre uma janela por vez, sem perder nem repetir pedido.
func TestShopeePedidosEmVariasJanelas(t *testing.T) {
	c, m := novo(t)
	defer m.Fechar()
	cred := conectar(t, c, m)
	agora := time.Now()
	var peds []conector.PedidoCanal
	for i, dias := range []int{35, 33, 20, 18, 17, 3, 1} {
		peds = append(peds, conector.PedidoCanal{ExtID: "J" + string(rune('A'+i)), Status: "pago", CriadoEm: agora.AddDate(0, 0, -dias), Total: decimal.RequireFromString("10"),
			Itens: []conector.ItemPedido{{AnuncioExtID: "1", Qtd: 1, Preco: decimal.RequireFromString("10")}}})
	}
	m.SemearPedidos(peds)
	vistos := map[string]int{}
	cursor := ""
	for pag := 0; pag < 30; pag++ {
		p, err := c.ListarPedidos(context.Background(), cred, agora.AddDate(0, 0, -40), cursor)
		if err != nil {
			t.Fatalf("ListarPedidos: %v", err)
		}
		for _, x := range p.Itens {
			vistos[x.ExtID]++
		}
		if p.Proximo == "" {
			break
		}
		cursor = p.Proximo
	}
	if len(vistos) != len(peds) {
		t.Fatalf("esperava %d pedidos, vieram %v", len(peds), vistos)
	}
	for id, n := range vistos {
		if n != 1 {
			t.Fatalf("pedido %s veio %d vezes", id, n)
		}
	}
	if _, err := c.ListarPedidos(context.Background(), cred, agora, "lixo"); err == nil {
		t.Fatal("cursor inválido deveria dar erro")
	}
}

func TestShopeePedidoDetalhado(t *testing.T) {
	c, m := novo(t)
	defer m.Fechar()
	cred := conectar(t, c, m)
	m.SemearPedidos([]conector.PedidoCanal{{ExtID: "SN1", ExtEnvioID: "PKG1", Status: "aguardando_nota", CriadoEm: time.Now(), PagoEm: time.Now(), Total: decimal.RequireFromString("120"), Frete: decimal.RequireFromString("15.50"),
		Comprador: "joao_s", Cliente: conector.CompradorCanal{Nome: "João da Silva", Documento: "52998224725", Telefone: "11999990000",
			Endereco: conector.EnderecoCanal{CEP: "01310100", Logradouro: "Avenida Paulista", Numero: "1000", Complemento: "Sala 2", Bairro: "Bela Vista", Cidade: "São Paulo", UF: "SP"}},
		Itens: []conector.ItemPedido{{AnuncioExtID: "11", VariacaoExtID: "22", SKU: "SKU-X", Titulo: "Camiseta", Qtd: 2, Preco: decimal.RequireFromString("60")}}}})
	p, err := c.ObterPedido(context.Background(), cred, "SN1")
	if err != nil {
		t.Fatal(err)
	}
	e := p.Cliente.Endereco
	if p.Status != "aguardando_nota" || !p.Detalhado || p.ExtEnvioID != "PKG1" || !p.Total.Equal(decimal.RequireFromString("120")) || !p.Frete.Equal(decimal.RequireFromString("15.50")) {
		t.Fatalf("pedido: %+v", p)
	}
	if p.Cliente.Documento != "52998224725" || p.Cliente.Tipo != "PF" || p.Cliente.Nome != "João da Silva" || e.CEP != "01310100" || e.Logradouro != "Avenida Paulista" || e.Numero != "1000" ||
		e.Complemento != "Sala 2" || e.Bairro != "Bela Vista" || e.Cidade != "São Paulo" || e.UF != "SP" {
		t.Fatalf("comprador: %+v", p.Cliente)
	}
	if len(p.Itens) != 1 || p.Itens[0].VariacaoExtID != "22" || p.Itens[0].SKU != "SKU-X" || p.Itens[0].Qtd != 2 || p.Itens[0].AnuncioExtID != "11" {
		t.Fatalf("itens: %+v", p.Itens)
	}
	// o resumo da lista não traz o comprador (LGPD)
	l, err := c.ListarPedidos(context.Background(), cred, time.Now().Add(-time.Hour), "")
	if err != nil || len(l.Itens) != 1 || l.Itens[0].Detalhado || l.Itens[0].Cliente.Documento != "" {
		t.Fatalf("lista: %v %+v", err, l.Itens)
	}
	for _, ruim := range []string{"", "a b", "x/../y", strings.Repeat("A", 60)} {
		if _, err := c.ObterPedido(context.Background(), cred, ruim); err == nil {
			t.Fatalf("id %q deveria ser recusado", ruim)
		}
	}
}

func TestShopeeAnuncioComModelosEAtualizacaoPorModelo(t *testing.T) {
	c, m := novo(t)
	defer m.Fechar()
	cred := conectar(t, c, m)
	m.SemearAnuncios([]conector.Anuncio{{ExtID: "9001", Titulo: "Camiseta", Estado: "pausado", Preco: decimal.RequireFromString("50"), Variacoes: []conector.Variacao{{ExtID: "1", SKU: "C-P", Qtd: 3}, {ExtID: "2", SKU: "C-M", Qtd: 5}}}})
	out, err := c.ObterAnuncios(context.Background(), cred, []string{"9001"})
	if err != nil || len(out) != 1 {
		t.Fatalf("%v %+v", err, out)
	}
	a := out[0]
	if a.Estado != "pausado" || a.Qtd != 8 || len(a.Variacoes) != 2 || a.Variacoes[1].SKU != "C-M" || !strings.Contains(a.Permalink, "/7001/9001") {
		t.Fatalf("anúncio: %+v", a)
	}
	if err := c.AtualizarEstoque(context.Background(), cred, conector.Alvo{AnuncioExtID: "9001", VariacaoExtID: "2"}, 11); err != nil {
		t.Fatal(err)
	}
	b, _ := m.Anuncio("9001")
	if b.Variacoes[0].Qtd != 3 || b.Variacoes[1].Qtd != 11 {
		t.Fatalf("só o modelo alvo deveria mudar: %+v", b.Variacoes)
	}
	if err := c.AtualizarEstoque(context.Background(), cred, conector.Alvo{AnuncioExtID: "../x"}, 1); err == nil {
		t.Fatal("id estranho deveria ser recusado")
	}
}

func TestShopeeNFeExigeChaveNoXML(t *testing.T) {
	c, m := novo(t)
	defer m.Fechar()
	cred := conectar(t, c, m)
	m.SemearPedidos([]conector.PedidoCanal{{ExtID: "SN1", Status: "aguardando_nota", CriadoEm: time.Now()}})
	chave := strings.Repeat("3", 44)
	ctx := context.Background()
	if err := c.EnviarNFe(ctx, cred, "SN1", "123", []byte("x")); err == nil {
		t.Fatal("chave curta deveria ser recusada")
	}
	if err := c.EnviarNFe(ctx, cred, "SN1", chave, []byte("<NFe/>")); err == nil {
		t.Fatal("XML sem a chave deveria ser recusado")
	}
	if err := c.EnviarNFe(ctx, cred, "SN1", chave, []byte(`<NFe><infNFe Id="NFe`+chave+`"/></NFe>`)); err != nil {
		t.Fatal(err)
	}
	if m.ChaveDaNota("SN1") != chave {
		t.Fatal("a Shopee falsa não guardou a chave")
	}
	if err := c.EnviarNFe(ctx, cred, "NAO-EXISTE", chave, []byte(`<NFe><infNFe Id="NFe`+chave+`"/></NFe>`)); err == nil {
		t.Fatal("pedido inexistente deveria falhar")
	}
}

// A credencial nunca volta em mensagem de erro, mesmo no 401 da Shopee.
func TestShopeeErroNaoVazaToken(t *testing.T) {
	c, m := novo(t)
	defer m.Fechar()
	cred := conectar(t, c, m)
	m.RevogarTokens()
	_, err := c.ObterPedido(context.Background(), cred, "SN1")
	if err == nil || strings.Contains(err.Error(), cred.Acesso) || strings.Contains(err.Error(), cred.Renovacao) {
		t.Fatalf("erro: %v", err)
	}
	var aut *conector.ErrAutenticacao
	if !errors.As(err, &aut) {
		t.Fatalf("esperava ErrAutenticacao: %v", err)
	}
}

// CV-11: o detalhe de pagamento traz comissão, taxas de serviço e de transação, o frete que o vendedor arca e o líquido liberado.
func TestShopeeTarifasDoDetalheDePagamento(t *testing.T) {
	c, m := novo(t)
	cr := conectar(t, c, m)
	m.AdicionarPedido(conector.PedidoCanal{ExtID: "SHP9", Status: "pago", Total: decimal.RequireFromString("120"), CriadoEm: time.Now(), Itens: []conector.ItemPedido{{AnuncioExtID: "1001", Qtd: 1, Preco: decimal.RequireFromString("120")}}})
	m.DefinirEscrow("SHP9", shopeefake.Escrow{Comissao: decimal.RequireFromString("18"), Servico: decimal.RequireFromString("6"), Transacao: decimal.RequireFromString("2.4"),
		FreteReal: decimal.RequireFromString("25"), DescontoFrete: decimal.RequireFromString("5"), FretePagoComprador: decimal.RequireFromString("15"), FreteReverso: decimal.RequireFromString("3"),
		Liquido: decimal.RequireFromString("93.6")})
	var ct conector.ComTarifas = c
	t1, err := ct.ObterTarifas(context.Background(), cr, "SHP9")
	if err != nil {
		t.Fatal(err)
	}
	if !t1.Comissao.Equal(decimal.RequireFromString("18")) || !t1.TarifaFixa.Equal(decimal.RequireFromString("8.4")) || !t1.FreteVendedor.Equal(decimal.RequireFromString("8")) || !t1.Liquido.Equal(decimal.RequireFromString("93.6")) || t1.Liberado {
		t.Fatalf("tarifas: %+v", t1)
	}
	m.DefinirEscrow("SHP9", shopeefake.Escrow{Liquido: decimal.RequireFromString("93.6"), LiberadoEm: time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)})
	if t2, err := ct.ObterTarifas(context.Background(), cr, "SHP9"); err != nil || !t2.Liberado || t2.LiberadoEm.Day() != 2 {
		t.Fatalf("liberado: %+v %v", t2, err)
	}
	if _, err := ct.ObterTarifas(context.Background(), cr, "../x"); err == nil {
		t.Fatal("id inseguro é recusado antes de ir à Shopee")
	}
}

// Push assinado com carimbo velho (ou do futuro) é recusado: janela de 10 minutos, como o aviso do Mercado Pago.
func TestShopeePushForaDaJanela(t *testing.T) {
	c, m := novo(t)
	defer m.Fechar()
	agora := time.Now()
	for nome, hora := range map[string]int64{"velho 11 min": agora.Add(-11 * time.Minute).Unix(), "futuro 11 min": agora.Add(11 * time.Minute).Unix(), "antigo": 1700000000} {
		corpo, cab := shopeefake.Push("7001", "SN123", "READY_TO_SHIP", hora, shopeefake.PushKey, shopeefake.PushURL)
		if _, err := c.LerAviso(corpo, cab); !errors.Is(err, conector.ErrAvisoInvalido) {
			t.Fatalf("%s deveria ser recusado: %v", nome, err)
		}
	}
	corpo, cab := shopeefake.Push("7001", "SN123", "READY_TO_SHIP", agora.Add(-9*time.Minute).Unix(), shopeefake.PushKey, shopeefake.PushURL)
	if av, err := c.LerAviso(corpo, cab); err != nil || len(av) != 1 {
		t.Fatalf("9 min atrás deveria passar: %v %+v", err, av)
	}
}
