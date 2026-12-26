package amazon_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/amazon"
	"nitrous/api/internal/canais/amazon/amazonfake"
	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/canais/conector/contrato"
)

func cfg(m *amazonfake.Mundo) amazon.Config {
	return amazon.Config{AppID: amazonfake.AppID, ClientID: amazonfake.ClientID, ClientSecret: amazonfake.ClientSecret, APIURL: m.URL, AuthURL: m.URL, TokenURL: m.URL}
}

func novo(t *testing.T) (*amazon.Conector, *amazonfake.Mundo) {
	t.Helper()
	m := amazonfake.NovoMundo()
	c, err := amazon.Novo(cfg(m), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Fechar)
	return c, m
}

func conectar(t *testing.T, c *amazon.Conector, m *amazonfake.Mundo) conector.Credencial {
	t.Helper()
	cred, _, err := c.TrocarCodigo(context.Background(), m.Codigo(), "https://api.nitrous.test/v1/canais/retorno/amazon")
	if err != nil {
		t.Fatal(err)
	}
	return cred
}

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

// O conector da Amazon cumpre o mesmo contrato do conector falso e dos outros canais, diante da Amazon falsa (com as duas
// diferenças declaradas: o refresh token não gira e não há avisos nesta etapa).
func TestContratoConectorAmazon(t *testing.T) {
	contrato.Suite(t, func(t *testing.T) (conector.Conector, contrato.Mundo) {
		c, m := novo(t)
		return c, m
	})
}

func TestAmazonConfigEProducao(t *testing.T) {
	if _, err := amazon.Novo(amazon.Config{AppID: "a", ClientID: "1"}, nil); err == nil {
		t.Fatal("sem client_secret deveria recusar")
	}
	if _, err := amazon.Novo(amazon.Config{ClientID: "1", ClientSecret: "2"}, nil); err == nil {
		t.Fatal("sem application_id deveria recusar")
	}
	for _, c := range []amazon.Config{{APIURL: "http://127.0.0.1:1"}, {AuthURL: "http://x"}, {TokenURL: "http://x"}} {
		c.AppID, c.ClientID, c.ClientSecret, c.Producao = "app", "1", "x", true
		if _, err := amazon.Novo(c, nil); err == nil {
			t.Fatalf("em produção nenhum endereço pode ser trocado: %+v", c)
		}
	}
	c, err := amazon.Novo(amazon.Config{AppID: "amzn1.sp.solution.x", ClientID: "cli", ClientSecret: "segredo-x", Producao: true, Rascunho: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	u := c.URLAutorizacao("st", "https://api.nitrous.test/v1/canais/retorno/amazon")
	for _, quer := range []string{"https://sellercentral.amazon.com.br/apps/authorize/consent?", "application_id=amzn1.sp.solution.x", "state=st", "version=beta"} {
		if !strings.Contains(u, quer) {
			t.Fatalf("URL de autorização sem %q: %s", quer, u)
		}
	}
	if strings.Contains(u, "segredo-x") || strings.Contains(u, "client_id") {
		t.Fatalf("o segredo e o client_id do LWA nunca vão na URL: %s", u)
	}
	c2, _ := amazon.Novo(amazon.Config{AppID: "a", ClientID: "cli", ClientSecret: "s", Producao: true}, nil)
	if strings.Contains(c2.URLAutorizacao("st", "https://x.test/r"), "version=beta") {
		t.Fatal("aplicativo publicado não leva version=beta")
	}
}

// O retorno do OAuth precisa do selling_partner_id; vendedor sem o marketplace do Brasil e aplicativo recusado têm erros próprios.
func TestAmazonVendedorEAplicativo(t *testing.T) {
	c, m := novo(t)
	ctx := context.Background()
	if _, _, err := c.TrocarCodigoComExtras(ctx, amazonfake.CodigoValido, "https://x.test/r", map[string]string{}); err == nil {
		t.Fatal("sem selling_partner_id deveria recusar")
	} else if aut := new(conector.ErrAutenticacao); !errors.As(err, &aut) || aut.Codigo != "sem_vendedor" {
		t.Fatalf("esperava sem_vendedor: %v", err)
	}
	m.DefinirVendedor("AVENDEDOR123", true)
	_, conta, err := c.TrocarCodigoComExtras(ctx, amazonfake.CodigoValido, "https://x.test/r", map[string]string{"selling_partner_id": "AVENDEDOR123"})
	if err != nil || conta.ID != "AVENDEDOR123" || conta.Tipo != "PJ" || !strings.HasPrefix(conta.Apelido, "LOJA") {
		t.Fatalf("conta=%+v err=%v", conta, err)
	}
	m.DefinirVendedor("ASEMBRASIL1", false)
	_, _, err = c.TrocarCodigoComExtras(ctx, amazonfake.CodigoValido, "https://x.test/r", map[string]string{"selling_partner_id": "ASEMBRASIL1"})
	if aut := new(conector.ErrAutenticacao); !errors.As(err, &aut) || aut.Codigo != "sem_marketplace" {
		t.Fatalf("vendedor sem o Brasil deveria dar sem_marketplace: %v", err)
	}
	ruim := cfg(m)
	ruim.ClientSecret = "errado"
	c2, _ := amazon.Novo(ruim, nil)
	_, _, err = c2.TrocarCodigoComExtras(ctx, amazonfake.CodigoValido, "https://x.test/r", map[string]string{"selling_partner_id": "AVENDEDOR123"})
	if ind := new(conector.ErrIndisponivel); !errors.As(err, &ind) {
		t.Fatalf("app recusado deveria dar ErrIndisponivel (configuração): %v", err)
	}
}

// O 429 sem Retry-After usa a taxa do plano de uso (x-amzn-RateLimit-Limit, req/s): 0,5 req/s = uma chamada a cada 2 s.
func TestAmazonLimiteSegueOPlanoDeUso(t *testing.T) {
	c, m := novo(t)
	cred := conectar(t, c, m)
	m.TaxaDoPlano("0.5")
	m.LimitarProximas(1, 0)
	_, err := c.ListarAnuncios(context.Background(), cred, "")
	var lim *conector.ErrLimite
	if !errors.As(err, &lim) || lim.Espera != 2*time.Second {
		t.Fatalf("esperava ErrLimite de 2s pelo plano de uso: %v", err)
	}
	m.TaxaDoPlano("0.0056") // searchOrders: uma chamada a cada ~3 min
	m.LimitarProximas(1, 0)
	_, err = c.ListarPedidos(context.Background(), cred, time.Now().Add(-time.Hour), "")
	if !errors.As(err, &lim) || lim.Espera < 170*time.Second || lim.Espera > 181*time.Second {
		t.Fatalf("esperava ~3 min: %v", err)
	}
	// depois da espera, a mesma chamada passa
	if _, err := c.ListarPedidos(context.Background(), cred, time.Now().Add(-time.Hour), ""); err != nil {
		t.Fatalf("depois do limite a chamada deveria passar: %v", err)
	}
}

// Status da Amazon viram os neutros: PENDING não é pago (não baixa estoque), UNSHIPPED é pago, CANCELLED cancela.
func TestAmazonStatusDoPedido(t *testing.T) {
	c, m := novo(t)
	cred := conectar(t, c, m)
	agora := time.Now()
	var ps []conector.PedidoCanal
	for _, st := range []string{"aguardando_pagamento", "pago", "enviado", "entregue", "cancelado"} {
		ps = append(ps, conector.PedidoCanal{ExtID: "701-" + st, Status: st, CriadoEm: agora, Total: dec("10")})
	}
	m.SemearPedidos(ps)
	for _, st := range []string{"aguardando_pagamento", "pago", "enviado", "entregue", "cancelado"} {
		p, err := c.ObterPedido(context.Background(), cred, "701-"+st)
		if err != nil || p.Status != st {
			t.Fatalf("status %q voltou %q (%v)", st, p.Status, err)
		}
	}
}

// O pedido detalhado traz CPF/CNPJ do registro fiscal do comprador, o endereço do Brasil e o envio; a lista pagina só com o token.
func TestAmazonPedidoDetalhadoEPaginacao(t *testing.T) {
	c, m := novo(t)
	cred := conectar(t, c, m)
	base := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	var ps []conector.PedidoCanal
	for i, id := range []string{"701-0000001-0000001", "701-0000002-0000002", "701-0000003-0000003"} {
		ps = append(ps, conector.PedidoCanal{ExtID: id, Status: "pago", CriadoEm: base.Add(time.Duration(i) * time.Minute), Total: dec("40"), Frete: dec("9.9"),
			Itens: []conector.ItemPedido{{SKU: "SKU-1", Titulo: "Item", Qtd: 2, Preco: dec("20")}},
			Cliente: conector.CompradorCanal{Nome: "Comprador Teste", Documento: "12345678909", Tipo: "PF", Email: "x@amazon.nitrous.test", Telefone: "11999990000",
				Endereco: conector.EnderecoCanal{CEP: "01310100", Logradouro: "Avenida Paulista", Numero: "1000", Complemento: "ap 1", Bairro: "Bela Vista", Cidade: "São Paulo", UF: "SP"}}})
	}
	m.SemearPedidos(ps)
	pag, err := c.ListarPedidos(context.Background(), cred, base, "")
	if err != nil || len(pag.Itens) != 2 || pag.Proximo == "" || pag.Itens[0].Detalhado || !pag.Itens[0].Total.Equal(dec("40")) || !pag.Itens[0].Frete.Equal(dec("9.9")) {
		t.Fatalf("1ª página: %+v err=%v", pag, err)
	}
	pag2, err := c.ListarPedidos(context.Background(), cred, base, pag.Proximo) // o fake recusa qualquer outro parâmetro junto do token
	if err != nil || len(pag2.Itens) != 1 || pag2.Proximo != "" {
		t.Fatalf("2ª página: %+v err=%v", pag2, err)
	}
	p, err := c.ObterPedido(context.Background(), cred, "701-0000001-0000001")
	cl := p.Cliente
	if err != nil || !p.Detalhado || cl.Documento != "12345678909" || cl.Tipo != "PF" || cl.Endereco.CEP != "01310100" || cl.Endereco.Logradouro != "Avenida Paulista" ||
		cl.Endereco.Numero != "1000" || cl.Endereco.Bairro != "Bela Vista" || cl.Endereco.UF != "SP" || p.ExtEnvioID != "S701-0000001-0000001" || p.Comprador != "Comprador Teste" {
		t.Fatalf("pedido detalhado: %+v err=%v", p, err)
	}
	if _, err := c.ObterPedido(context.Background(), cred, "../x"); err == nil {
		t.Fatal("id fora do padrão deveria ser recusado antes de ir à rede")
	}
}

// A nota só vai quando a Amazon pede; repetir não reenvia; pedido sem nota exigida e sem envio têm motivo próprio.
func TestAmazonNFeSoQuandoAAmazonPede(t *testing.T) {
	c, m := novo(t)
	cred := conectar(t, c, m)
	ctx := context.Background()
	chave := strings.Repeat("3", 44)
	xml := []byte(`<nfeProc><NFe><infNFe Id="NFe` + chave + `"/></NFe></nfeProc>`)
	m.SemearPedidos([]conector.PedidoCanal{
		{ExtID: "P1", Status: "pago", CriadoEm: time.Now(), Total: dec("10")}, {ExtID: "P2", Status: "pago", CriadoEm: time.Now(), Total: dec("10")},
		{ExtID: "P3", Status: "pago", CriadoEm: time.Now(), Total: dec("10")}, {ExtID: "P4", Status: "pago", CriadoEm: time.Now(), Total: dec("10")},
	})
	m.ForcarNota("P2", "NOT_REQUIRED")
	m.Programas("P3", "INVOICE_BY_AMAZON")
	m.SemEntrega("P4")
	if err := c.EnviarNFe(ctx, cred, "P1", chave, xml); err != nil || m.ChaveDaNota("P1") != chave {
		t.Fatalf("EnviarNFe: %v", err)
	}
	chamadas := m.Chamadas("nota")
	if err := c.EnviarNFe(ctx, cred, "P1", chave, xml); err != nil { // já aceita: não reenvia
		t.Fatalf("repetir o envio é seguro: %v", err)
	}
	if m.Chamadas("nota") != chamadas {
		t.Fatal("nota já aceita não pode ser enviada de novo")
	}
	for _, id := range []string{"P2", "P3", "P4"} {
		var regra *conector.ErrRegra
		if err := c.EnviarNFe(ctx, cred, id, chave, xml); !errors.As(err, &regra) || strings.TrimSpace(regra.Msg) == "" {
			t.Fatalf("%s: esperava ErrRegra com motivo: %v", id, err)
		}
	}
	if m.ChaveDaNota("P2") != "" || m.ChaveDaNota("P3") != "" || m.ChaveDaNota("P4") != "" {
		t.Fatal("nada podia ser enviado para esses pedidos")
	}
	for _, ruim := range []struct{ chave, xml string }{{"123", string(xml)}, {strings.Repeat("4", 44), string(xml)}} {
		var regra *conector.ErrRegra
		if err := c.EnviarNFe(ctx, cred, "P1", ruim.chave, []byte(ruim.xml)); !errors.As(err, &regra) {
			t.Fatalf("chave inválida ou fora do XML deveria dar ErrRegra: %v", err)
		}
	}
}

// Variações: o pai traz os filhos e o filho não aparece sozinho na lista; SKU de FBA não recebe estoque.
func TestAmazonVariacoesEFBA(t *testing.T) {
	c, m := novo(t)
	cred := conectar(t, c, m)
	ctx := context.Background()
	m.SemearAnuncios([]conector.Anuncio{
		{ExtID: "PAI", Titulo: "Camiseta", Estado: "ativo", Preco: dec("50"), Variacoes: []conector.Variacao{{ExtID: "PAI-P", SKU: "PAI-P", Qtd: 3}, {ExtID: "PAI-M", SKU: "PAI-M", Qtd: 5}}},
		{ExtID: "AVULSO", Titulo: "Caneca", Estado: "pausado", Preco: dec("20"), Qtd: 2},
		{ExtID: "FBA1", Titulo: "Garrafa", Estado: "ativo", Preco: dec("30"), Qtd: 9},
	})
	m.AnuncioFBA("FBA1")
	var vistos []string
	cursor := ""
	for i := 0; i < 10; i++ {
		p, err := c.ListarAnuncios(ctx, cred, cursor)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range p.Itens {
			vistos = append(vistos, a.ExtID)
			if a.ExtID == "PAI" && (len(a.Variacoes) != 2 || a.Variacoes[1].Qtd != 5) {
				t.Fatalf("pai sem as variações: %+v", a)
			}
			if a.ExtID == "AVULSO" && (a.Estado != "pausado" || a.Qtd != 2 || !a.Preco.Equal(dec("20"))) {
				t.Fatalf("avulso mal lido: %+v", a)
			}
		}
		if cursor = p.Proximo; cursor == "" {
			break
		}
	}
	if strings.Join(vistos, ",") != "PAI,AVULSO,FBA1" {
		t.Fatalf("a lista não deveria repetir os filhos: %v", vistos)
	}
	var regra *conector.ErrRegra
	if err := c.AtualizarEstoque(ctx, cred, conector.Alvo{AnuncioExtID: "FBA1"}, 1); !errors.As(err, &regra) || regra.Codigo != "fba" {
		t.Fatalf("estoque de FBA não deve ser atualizado: %v", err)
	}
	if a, _ := m.Anuncio("FBA1"); a.Qtd != 9 {
		t.Fatal("o estoque de FBA não podia mudar")
	}
	if err := c.AtualizarEstoque(ctx, cred, conector.Alvo{AnuncioExtID: "PAI", VariacaoExtID: "PAI-P"}, 0); err != nil {
		t.Fatal(err)
	}
	if a, _ := m.Anuncio("PAI"); a.Variacoes[0].Qtd != 0 || a.Variacoes[1].Qtd != 5 {
		t.Fatalf("só o filho certo muda: %+v", a.Variacoes)
	}
}

// Token expirado vira ErrAutenticacao; depois de Renovar (mesmo refresh token) as chamadas voltam a passar.
func TestAmazonRenovarMantemORefreshToken(t *testing.T) {
	c, m := novo(t)
	cred := conectar(t, c, m)
	m.VencerAcessos()
	if _, err := c.ListarAnuncios(context.Background(), cred, ""); !errors.As(err, new(*conector.ErrAutenticacao)) {
		t.Fatalf("acesso vencido deveria dar ErrAutenticacao: %v", err)
	}
	nova, err := c.Renovar(context.Background(), cred)
	if err != nil || nova.Renovacao != cred.Renovacao || nova.ContaExtID != cred.ContaExtID || !nova.ExpiraEm.After(time.Now().Add(50*time.Minute)) {
		t.Fatalf("renovar: %+v %v", nova, err)
	}
	if _, err := c.ListarAnuncios(context.Background(), nova, ""); err != nil {
		t.Fatal(err)
	}
}

func TestAmazonSemAvisos(t *testing.T) {
	c, _ := novo(t)
	if _, err := c.LerAviso([]byte(`{}`), http.Header{}); !errors.Is(err, conector.ErrAvisoInvalido) {
		t.Fatalf("a Amazon não recebe avisos nesta etapa: %v", err)
	}
}

// O selling_partner_id do retorno vem da URL: só vale se o token trazido pelo código é mesmo desse vendedor.
func TestAmazonVendedorAmarradoAoToken(t *testing.T) {
	c, m := novo(t)
	m.DefinirVendedor("ADONODOTOKEN", true) // o token sai deste vendedor; a URL de retorno diz outro
	_, _, err := c.TrocarCodigoComExtras(context.Background(), amazonfake.CodigoValido, "https://x.test/r", map[string]string{"selling_partner_id": "AOUTROVENDEDOR"})
	if aut := new(conector.ErrAutenticacao); !errors.As(err, &aut) || aut.Codigo != "vendedor_diferente" {
		t.Fatalf("vendedor da URL diferente do token deveria dar vendedor_diferente: %v", err)
	}
}

// Desconto no item: o preço líquido (produto menos desconto) vira o Preco e o total fecha com o do pedido; promoção sem valor ou soma
// que não fecha deixa o total incerto (o serviço vira pendência em vez de emitir nota).
func TestAmazonDescontoNoPedido(t *testing.T) {
	c, m := novo(t)
	cred := conectar(t, c, m)
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	mk := func(id string) conector.PedidoCanal {
		return conector.PedidoCanal{ExtID: id, Status: "pago", CriadoEm: agora, Total: dec("40"), Frete: dec("0"),
			Itens: []conector.ItemPedido{{SKU: "SKU-1", Titulo: "Item", Qtd: 2, Preco: dec("20")}}}
	}
	m.SemearPedidos([]conector.PedidoCanal{mk("701-0000010-0000010"), mk("701-0000011-0000011"), mk("701-0000012-0000012"), mk("701-0000013-0000013")})
	m.DescontoNoPedido("701-0000010-0000010", dec("10"))
	m.PromocaoSemValor("701-0000011-0000011")
	m.DescontoNoPedido("701-0000012-0000012", dec("10"))
	p, err := c.ObterPedido(ctx, cred, "701-0000010-0000010")
	if err != nil || p.TotalIncerto != "" || !p.Itens[0].Preco.Equal(dec("15")) || !p.Total.Equal(dec("30")) {
		t.Fatalf("desconto: preco=%v total=%v incerto=%q err=%v", p.Itens[0].Preco, p.Total, p.TotalIncerto, err)
	}
	p, err = c.ObterPedido(ctx, cred, "701-0000011-0000011")
	if err != nil || p.TotalIncerto == "" {
		t.Fatalf("promoção sem valor deveria deixar o total incerto: %+v err=%v", p, err)
	}
	p, err = c.ObterPedido(ctx, cred, "701-0000013-0000013")
	if err != nil || p.TotalIncerto != "" || !p.Itens[0].Preco.Equal(dec("20")) {
		t.Fatalf("pedido sem promoção segue com o preço cheio: %+v err=%v", p, err)
	}
}

// O PATCH de preço troca só o our_price: discounted_price, plano de desconto por quantidade e a oferta B2B ficam.
func TestAmazonPrecoPreservaOfertas(t *testing.T) {
	c, m := novo(t)
	cred := conectar(t, c, m)
	m.SemearAnuncios([]conector.Anuncio{{ExtID: "SKU-P", Titulo: "Item", Estado: "ativo", Preco: dec("50"), Qtd: 3}})
	m.PrecoPromocional("SKU-P", dec("45"))
	if err := c.AtualizarPreco(context.Background(), cred, conector.Alvo{AnuncioExtID: "SKU-P"}, dec("60")); err != nil {
		t.Fatal(err)
	}
	if a, _ := m.Anuncio("SKU-P"); !a.Preco.Equal(dec("60")) {
		t.Fatalf("preço não mudou: %v", a.Preco)
	}
	of := m.OfertaAtual("SKU-P")
	if len(of) != 2 {
		t.Fatalf("a oferta B2B sumiu: %+v", of)
	}
	if of[0]["discounted_price"] == nil || of[0]["quantity_discount_plan"] == nil || of[1]["audience"] != "B2B" {
		t.Fatalf("o PATCH apagou atributos da oferta: %+v", of)
	}
}

// Quantidade 3 com desconto que não divide em centavos (99,50 líquido): o preço unitário de 2 casas não fecha, então o total fica incerto
// em vez de gerar itens de 99,51 contra uma parcela de 99,50. Desconto de frete também deixa o total incerto.
func TestAmazonDescontoQueNaoDivideEFrete(t *testing.T) {
	c, m := novo(t)
	cred := conectar(t, c, m)
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	mk := func(id, preco string) conector.PedidoCanal {
		return conector.PedidoCanal{ExtID: id, Status: "pago", CriadoEm: agora, Frete: dec("10"),
			Itens: []conector.ItemPedido{{SKU: "SKU-1", Titulo: "Item", Qtd: 3, Preco: dec(preco)}}}
	}
	m.SemearPedidos([]conector.PedidoCanal{mk("701-0000030-0000030", "40"), mk("701-0000031-0000031", "40"), mk("701-0000032-0000032", "40")})
	m.DescontoNoPedido("701-0000030-0000030", dec("20.50")) // 120 - 20,50 = 99,50: 33,1666 por unidade
	m.DescontoNoPedido("701-0000031-0000031", dec("30"))    // 90: 30 por unidade, divide
	m.DescontoDeFrete("701-0000032-0000032", dec("5"))
	p, err := c.ObterPedido(ctx, cred, "701-0000030-0000030")
	if err != nil || p.TotalIncerto == "" {
		t.Fatalf("99,50 em 3 unidades não divide em centavos: %+v err=%v", p, err)
	}
	p, err = c.ObterPedido(ctx, cred, "701-0000031-0000031")
	if err != nil || p.TotalIncerto != "" || !p.Itens[0].Preco.Equal(dec("30")) || !p.Total.Equal(dec("90")) {
		t.Fatalf("90 em 3 unidades divide: %+v err=%v", p, err)
	}
	p, err = c.ObterPedido(ctx, cred, "701-0000032-0000032")
	if err != nil || p.TotalIncerto == "" {
		t.Fatalf("desconto de frete deveria deixar o total incerto: %+v err=%v", p, err)
	}
}
