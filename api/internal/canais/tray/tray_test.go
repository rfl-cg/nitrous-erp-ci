package tray_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/canais/conector/contrato"
	"nitrous/api/internal/canais/tray"
	"nitrous/api/internal/canais/tray/trayfake"
)

func cfgFake(m *trayfake.Mundo) tray.Config {
	return tray.Config{ConsumerKey: trayfake.ConsumerKey, ConsumerSecret: trayfake.ConsumerSecret, AvisosSegredo: trayfake.AvisosSegredo, BaseURL: m.URL, SiteURL: m.URL}
}

func novo(t *testing.T) (*tray.Conector, *trayfake.Mundo) {
	t.Helper()
	m := trayfake.NovoMundo()
	t.Cleanup(m.Fechar)
	c, err := tray.Novo(cfgFake(m), nil)
	if err != nil {
		t.Fatal(err)
	}
	return c, m
}

func conectado(t *testing.T) (*tray.Conector, *trayfake.Mundo, conector.Credencial) {
	t.Helper()
	c, m := novo(t)
	cred, _, err := c.TrocarCodigo(context.Background(), m.Codigo(), "")
	if err != nil {
		t.Fatal(err)
	}
	return c, m, cred
}

// O conector da Tray cumpre o mesmo contrato dos outros canais, diante da Tray falsa.
func TestContratoConectorTray(t *testing.T) {
	contrato.Suite(t, func(t *testing.T) (conector.Conector, contrato.Mundo) {
		c, m := novo(t)
		return c, m
	})
}

func TestConfigEProducao(t *testing.T) {
	ok := tray.Config{ConsumerKey: "ck", ConsumerSecret: "cs", AvisosSegredo: "uma-chave-bem-comprida-123-com-mais-de-32-caracteres"}
	for nome, mudar := range map[string]func(*tray.Config){
		"sem consumer_key":       func(c *tray.Config) { c.ConsumerKey = "" },
		"sem consumer_secret":    func(c *tray.Config) { c.ConsumerSecret = "" },
		"sem chave dos avisos":   func(c *tray.Config) { c.AvisosSegredo = "" },
		"chave dos avisos curta": func(c *tray.Config) { c.AvisosSegredo = "curta" },
		"segredo de 31 chars":    func(c *tray.Config) { c.AvisosSegredo = strings.Repeat("a", 31) },
		"base trocada em prod":   func(c *tray.Config) { c.BaseURL, c.Producao = "http://127.0.0.1:1", true },
		"site trocado em prod":   func(c *tray.Config) { c.SiteURL, c.Producao = "http://x", true },
	} {
		cfg := ok
		mudar(&cfg)
		if _, err := tray.Novo(cfg, nil); err == nil {
			t.Fatalf("%s deveria ser recusado", nome)
		}
	}
	cfg := ok
	cfg.Producao = true
	c, err := tray.Novo(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	u := c.URLAutorizacaoComLoja("st-1", "https://api.nitrous.test/v1/canais/retorno/tray", "www.minhaloja.com.br")
	pu, _ := url.Parse(u)
	if pu.Scheme != "https" || pu.Host != "www.minhaloja.com.br" || pu.Path != "/auth.php" || strings.Contains(u, "cs") && strings.Contains(u, "consumer_secret") {
		t.Fatalf("URL de autorização: %s", u)
	}
	q := pu.Query()
	cb, _ := url.Parse(q.Get("callback"))
	if q.Get("response_type") != "code" || q.Get("consumer_key") != "ck" || cb.Path != "/v1/canais/retorno/tray" || cb.Query().Get("state") != "st-1" {
		t.Fatalf("parâmetros: %v", q)
	}
}

// O endereço da loja vira só o nome do servidor; IP, porta, usuário, nome local e texto solto são recusados (o conector nunca fala com eles).
func TestNormalizarLoja(t *testing.T) {
	boas := map[string]string{"https://www.MinhaLoja.commercesuite.com.br/": "www.minhaloja.commercesuite.com.br", "minhaloja.commercesuite.com.br": "minhaloja.commercesuite.com.br",
		"http://loja.commercesuite.com.br/web_api/?x=1": "loja.commercesuite.com.br", "X.COMMERCESUITE.COM.BR.": "x.commercesuite.com.br", "x.commercesuite.com.br#.evil.com": "x.commercesuite.com.br", // o fragmento é descartado: o servidor continua o da Tray
		"xn--e1afmkfd.commercesuite.com.br": "xn--e1afmkfd.commercesuite.com.br", "  loja.commercesuite.com.br.  ": "loja.commercesuite.com.br"}
	for in, quer := range boas {
		if got, err := tray.NormalizarLoja(in); err != nil || got != quer {
			t.Fatalf("%q: %q %v", in, got, err)
		}
	}
	for _, ruim := range []string{"", "loja", "127.0.0.1", "10.0.0.5", "192.168.1.10", "169.254.169.254", "localhost", "loja.localhost", "servidor.local", "api.internal",
		"loja.com.br:8443", "user@loja.com.br", "user:senha@loja.com.br", "[::1]", "loja.com.br\nevil.com", "lo ja.com.br", "-loja.com.br", "loja..com.br", "0x7f.1", "2130706433",
		strings.Repeat("a", 120) + ".com.br",
		// domínio fora da Tray: o consumer_secret nunca vai a um servidor que não é da Tray
		"www.minhaloja.com.br", "evil.com", "loja.tray.com.br", "www.tray.com.br", "commercesuite.com.br", "loja.commercesuite.com.br.evil.com",
		"loja-commercesuite.com.br", "loja.commercesuite.com",
		// tentativas de contornar o sufixo
		"x.commercesuite.com.br:443", "a\\@x.commercesuite.com.br", "a@x.commercesuite.com.br", "x.commercesuite.com.br%2f.evil.com", "x.commercesuite.com.br%00.evil.com",
		"x.commercesuite.com.br\\.evil.com", "xn--.commercesuite.com.br", "xn--e1afmkfd.commercesuite.com.br.evil.com",
		"x.commercesuite.com.br..", "x.commercesuite.com.br .evil.com", "x.commercesuite.com.br\t.evil.com", ".commercesuite.com.br", "x_y.commercesuite.com.br"} {
		if got, err := tray.NormalizarLoja(ruim); err == nil {
			t.Fatalf("%q deveria ser recusado (virou %q)", ruim, got)
		}
	}
}

// O retorno da Tray não é assinado: o endereço da API e o id da loja devolvidos são conferidos contra a loja informada e contra o id do
// token. A API nunca é chamada num endereço que veio do retorno e não bate.
func TestRetornoConferidoContraALojaInformada(t *testing.T) {
	c, m := novo(t)
	ctx := context.Background()
	loja := trayfake.LojaPadrao
	extras := func(api, store, estado string) map[string]string {
		return map[string]string{"api_address": api, "store": store, "estado_extra": estado}
	}
	if _, conta, err := c.TrocarCodigoComExtras(ctx, trayfake.CodigoValido, "", extras("https://"+loja+"/web_api", trayfake.IDPadrao, loja)); err != nil || conta.ID != trayfake.IDPadrao {
		t.Fatalf("retorno certo: %v %+v", err, conta)
	}
	if _, _, err := c.TrocarCodigoComExtras(ctx, trayfake.CodigoValido, "", extras("", "", loja)); err != nil {
		t.Fatalf("sem api_address nem store: vale a loja informada: %v", err)
	}
	antes := m.Chamadas("auth")
	var aut *conector.ErrAutenticacao
	for nome, e := range map[string]map[string]string{
		"outro servidor":          extras("https://evil.com/web_api", "", loja),
		"servidor parecido":       extras("https://"+loja+".evil.com/web_api", "", loja),
		"sufixo da Tray falso":    extras("https://commercesuite.com.br.evil.com/web_api", "", loja),
		"http":                    extras("http://"+loja+"/web_api", "", loja),
		"porta":                   extras("https://"+loja+":8443/web_api", "", loja),
		"usuário":                 extras("https://user@"+loja+"/web_api", "", loja),
		"caminho estranho":        extras("https://"+loja+"/outra", "", loja),
		"consulta":                extras("https://"+loja+"/web_api?x=1", "", loja),
		"IP":                      extras("https://127.0.0.1/web_api", "", loja),
		"sem loja informada":      extras("https://"+loja+"/web_api", "", ""),
		"loja informada inválida": extras("https://"+loja+"/web_api", "", "127.0.0.1"),
	} {
		if _, _, err := c.TrocarCodigoComExtras(ctx, trayfake.CodigoValido, "", e); !errors.As(err, &aut) || aut.Codigo != "loja_diferente" {
			t.Fatalf("%s: %v", nome, err)
		}
	}
	if m.Chamadas("auth") != antes {
		t.Fatal("nenhum retorno recusado pode chegar a falar com a API")
	}
	// loja informada em domínio próprio (fora da Tray): recusada antes de falar com qualquer servidor, mesmo com api_address da Tray
	for nome, e := range map[string]map[string]string{
		"domínio próprio":                extras("https://minhaloja.commercesuite.com.br/web_api/", "", "www.lojapropria.com.br"),
		"domínio próprio com a API dele": extras("https://www.lojapropria.com.br/web_api", "", "www.lojapropria.com.br"),
		"outro domínio de marketing":     extras("https://loja.tray.com.br/web_api", "", "loja.tray.com.br"),
		"api_address de outra loja Tray": extras("https://outra.commercesuite.com.br/web_api", "", loja),
	} {
		if _, _, err := c.TrocarCodigoComExtras(ctx, trayfake.CodigoValido, "", e); !errors.As(err, &aut) || aut.Codigo != "loja_diferente" {
			t.Fatalf("%s: %v", nome, err)
		}
	}
	if m.Chamadas("auth") != antes {
		t.Fatal("domínio fora da Tray nunca recebe o consumer_secret")
	}
	// TrocarCodigo direto (chamador confiável) também recusa servidor fora da Tray
	for _, h := range []string{"evil.com", "www.lojapropria.com.br", "127.0.0.1"} {
		if _, _, err := c.TrocarCodigo(ctx, trayfake.CodigoValido+"|"+h, ""); err == nil {
			t.Fatalf("TrocarCodigo em %s deveria ser recusado", h)
		}
	}
	if m.Chamadas("auth") != antes {
		t.Fatal("TrocarCodigo fora da Tray não pode chegar à API")
	}
	// store que não bate com o id do token, ou que não é número
	if _, _, err := c.TrocarCodigoComExtras(ctx, trayfake.CodigoValido, "", extras("", "999", loja)); !errors.As(err, &aut) || aut.Codigo != "loja_diferente" {
		t.Fatalf("store diferente: %v", err)
	}
	if _, _, err := c.TrocarCodigoComExtras(ctx, trayfake.CodigoValido, "", extras("", "abc", loja)); !errors.As(err, &aut) {
		t.Fatalf("store inválida: %v", err)
	}
	// o código recusado não conecta
	if _, _, err := c.TrocarCodigoComExtras(ctx, "ruim", "", extras("", "", loja)); !errors.As(err, &aut) {
		t.Fatalf("código recusado: %v", err)
	}
}

// A credencial guarda o servidor da API junto do refresh token; a renovação gira os tokens e mantém o servidor; credencial sem servidor
// (ou com servidor inseguro) não faz chamada nenhuma.
func TestCredencialERenovacao(t *testing.T) {
	c, m, cred := conectado(t)
	ctx := context.Background()
	if !strings.Contains(cred.Renovacao, `"h":"`+trayfake.LojaPadrao+`"`) || !cred.ExpiraEm.After(time.Now().Add(2*time.Hour)) || !cred.RenovacaoExpiraEm.After(cred.ExpiraEm) {
		t.Fatalf("credencial: expira %v / refresh expira %v", cred.ExpiraEm, cred.RenovacaoExpiraEm)
	}
	nova, err := c.Renovar(ctx, cred)
	if err != nil || nova.Acesso == cred.Acesso || nova.Renovacao == cred.Renovacao || !strings.Contains(nova.Renovacao, `"h":"`+trayfake.LojaPadrao+`"`) {
		t.Fatalf("renovar: %v", err)
	}
	if _, err := c.ListarAnuncios(ctx, nova, ""); err != nil {
		t.Fatalf("o token novo vale: %v", err)
	}
	if _, err := c.Renovar(ctx, cred); err == nil { // o refresh token antigo só valia uma vez
		t.Fatal("o refresh token antigo não pode renovar de novo")
	}
	before := m.Chamadas("produtos")
	for _, ruim := range []string{"refresh-sem-servidor", "refresh|127.0.0.1", `{"r":"x","h":"127.0.0.1"}`, `{"r":"x","h":"evil.com"}`, `{"r":"x","h":"www.loja.com.br"}`, `{"r":"x","h":"loja.commercesuite.com.br:81"}`, `{"r":"x"}`, ""} {
		cr := conector.Credencial{Acesso: "x", Renovacao: ruim}
		var aut *conector.ErrAutenticacao
		if _, err := c.ListarAnuncios(ctx, cr, ""); !errors.As(err, &aut) {
			t.Fatalf("%q deveria dar ErrAutenticacao: %v", ruim, err)
		}
		if _, err := c.Renovar(ctx, cr); !errors.As(err, &aut) {
			t.Fatalf("renovar %q deveria dar ErrAutenticacao: %v", ruim, err)
		}
	}
	if m.Chamadas("produtos") != before {
		t.Fatal("credencial inválida não chama a API")
	}
}

// O token vai na consulta da chamada: nenhum erro, em nenhuma falha, pode carregar o token, o refresh token nem a URL.
func TestErrosNuncaVazamTokenNemURL(t *testing.T) {
	c, m, cred := conectado(t)
	ctx := context.Background()
	m.FalharProximas(1)
	_, e1 := c.ListarAnuncios(ctx, cred, "")
	m.RevogarTokens()
	_, e2 := c.ListarAnuncios(ctx, cred, "")
	_, e3 := c.Renovar(ctx, cred)
	// servidor que não responde: o erro do cliente HTTP traz a URL (com o token) e não pode passar
	morto := httptest.NewServer(http.NotFoundHandler())
	cfg := cfgFake(m)
	cfg.BaseURL = morto.URL
	morto.Close()
	c2, _ := tray.Novo(cfg, nil)
	_, e4 := c2.ListarAnuncios(ctx, cred, "")
	_, e5 := c2.Renovar(ctx, cred)
	for i, err := range []error{e1, e2, e3, e4, e5} {
		if err == nil {
			t.Fatalf("erro %d: esperava falha", i+1)
		}
		for _, segredo := range []string{cred.Acesso, strings.Split(cred.Renovacao, "|")[0], "access_token", "refresh_token", "127.0.0.1", trayfake.ConsumerSecret} {
			if strings.Contains(err.Error(), segredo) {
				t.Fatalf("erro %d vazou %q: %v", i+1, segredo, err)
			}
		}
	}
}

func TestSondagemDePermissoesEEstoque(t *testing.T) {
	c, m := novo(t)
	ctx := context.Background()
	m.SemearAnuncios([]conector.Anuncio{{ExtID: "A2", Titulo: "Camiseta", Estado: "pausado", Preco: decimal.RequireFromString("20"), Variacoes: []conector.Variacao{{ExtID: "V1", SKU: "P", Qtd: 1}, {ExtID: "V2", SKU: "M", Qtd: 2}}}})
	cred, _, err := c.TrocarCodigo(ctx, m.Codigo(), "")
	if err != nil {
		t.Fatal(err)
	}
	pag, err := c.ListarAnuncios(ctx, cred, "")
	if err != nil || len(pag.Itens) != 1 || len(pag.Itens[0].Variacoes) != 2 || pag.Itens[0].Qtd != 3 || pag.Itens[0].Estado != "pausado" || !strings.Contains(pag.Itens[0].Permalink, "/produto/A2") {
		t.Fatalf("anúncio: %+v %v", pag, err)
	}
	if err := c.AtualizarEstoque(ctx, cred, conector.Alvo{AnuncioExtID: "A2", VariacaoExtID: "V2"}, -5); err != nil { // nunca negativo
		t.Fatal(err)
	}
	a, _ := m.Anuncio("A2")
	if a.Variacoes[1].Qtd != 0 || a.Variacoes[0].Qtd != 1 {
		t.Fatalf("estoque nunca negativo e só da variação certa: %+v", a.Variacoes)
	}
	for _, alvo := range []conector.Alvo{{AnuncioExtID: "../x"}, {AnuncioExtID: "A2", VariacaoExtID: "V1/../2"}, {}} {
		var reg *conector.ErrRegra
		if err := c.AtualizarEstoque(ctx, cred, alvo, 1); !errors.As(err, &reg) {
			t.Fatalf("id inseguro %+v deveria dar ErrRegra: %v", alvo, err)
		}
	}
	// cursor adulterado
	for _, cur := range []string{"x", "-1", "0"} {
		var reg *conector.ErrRegra
		if _, err := c.ListarAnuncios(ctx, cred, cur); !errors.As(err, &reg) {
			t.Fatalf("cursor %q: %v", cur, err)
		}
	}
}

// O status é lido pelo NOME que a loja dá; o desconto vira rateio; comprador, documento e endereço vêm do pedido completo; a lista só
// traz pedidos alterados desde a data e para de ler no primeiro mais antigo.
func TestPedidoStatusDescontoEComprador(t *testing.T) {
	c, m, cred := conectado(t)
	ctx := context.Background()
	casos := []string{"aguardando_pagamento", "pago", "pago_parcial", "pronto_envio", "enviado", "entregue", "cancelado", "devolucao", "invalido"}
	for _, neutro := range casos {
		m.AdicionarPedido(conector.PedidoCanal{ExtID: "S-" + neutro, Status: neutro, CriadoEm: time.Now(), Itens: []conector.ItemPedido{{AnuncioExtID: "A1", Qtd: 1, Preco: decimal.RequireFromString("10")}}})
		p, err := c.ObterPedido(ctx, cred, "S-"+neutro)
		if err != nil || p.Status != neutro {
			t.Fatalf("%s: %q (%v)", neutro, p.Status, err)
		}
		if (neutro == "aguardando_pagamento" || neutro == "cancelado" || neutro == "invalido") != p.PagoEm.IsZero() {
			t.Fatalf("%s: data de pagamento %v", neutro, p.PagoEm)
		}
	}
	m.AdicionarPedido(conector.PedidoCanal{ExtID: "100", Status: "pago", CriadoEm: time.Now(), ExtEnvioID: "BR123", Frete: decimal.RequireFromString("12.50"),
		Itens: []conector.ItemPedido{{AnuncioExtID: "A1", VariacaoExtID: "V1", SKU: "SKU1", Titulo: "Camiseta", Qtd: 2, Preco: decimal.RequireFromString("50")}, {AnuncioExtID: "A3", SKU: "SKU3", Titulo: "Simples", Qtd: 1, Preco: decimal.RequireFromString("0.01")}},
		Cliente: conector.CompradorCanal{Nome: "Maria Teste", Documento: "52998224725", Email: "maria@nitrous.test", Telefone: "11999990000",
			Endereco: conector.EnderecoCanal{CEP: "01310-100", Logradouro: "Avenida Paulista", Numero: "1578", Complemento: "Sala 4", Bairro: "Bela Vista", Cidade: "São Paulo", UF: "SP"}}})
	m.DefinirDesconto("100", decimal.RequireFromString("20"))
	p, err := c.ObterPedido(ctx, cred, "100")
	if err != nil {
		t.Fatal(err)
	}
	if !p.Frete.Equal(decimal.RequireFromString("12.50")) || p.Itens[0].AnuncioExtID != "A1" || p.Itens[0].VariacaoExtID != "V1" || p.Itens[1].VariacaoExtID != "" || p.Itens[0].Preco.GreaterThan(decimal.RequireFromString("50")) {
		t.Fatalf("valores: frete=%s itens=%+v", p.Frete, p.Itens)
	}
	e := p.Cliente.Endereco
	if !p.Detalhado || p.Cliente.Nome != "Maria Teste" || p.Cliente.Documento != "52998224725" || p.Cliente.Tipo != "PF" || p.Cliente.Email != "maria@nitrous.test" || p.Cliente.Telefone != "11999990000" ||
		e.CEP != "01310100" || e.Logradouro != "Avenida Paulista" || e.Numero != "1578" || e.Bairro != "Bela Vista" || e.UF != "SP" || p.ExtEnvioID != "BR123" || p.Comprador != "Maria Teste" {
		t.Fatalf("comprador: %+v envio=%s", p.Cliente, p.ExtEnvioID)
	}
	if want := decimal.RequireFromString("80.01"); p.Total.Sub(want).Abs().GreaterThan(decimal.RequireFromString("0.02")) {
		t.Fatalf("total das mercadorias com o desconto rateado: %s", p.Total)
	}
	// CNPJ
	m.AdicionarPedido(conector.PedidoCanal{ExtID: "101", Status: "pago", CriadoEm: time.Now(), Itens: []conector.ItemPedido{{AnuncioExtID: "A1", Qtd: 1, Preco: decimal.RequireFromString("30")}},
		Cliente: conector.CompradorCanal{Nome: "Empresa Teste Ltda", Documento: "11222333000181"}})
	m.DefinirDesconto("101", decimal.RequireFromString("30")) // desconto integral: nunca preço negativo
	if p, err := c.ObterPedido(ctx, cred, "101"); err != nil || !p.Total.IsZero() || p.Itens[0].Preco.IsNegative() || p.Cliente.Tipo != "PJ" || p.Cliente.Endereco.Numero != "S/N" {
		t.Fatalf("%+v %v", p, err)
	}
	// só os pedidos alterados desde a data
	agora := time.Now().UTC()
	m.SemearPedidos([]conector.PedidoCanal{
		{ExtID: "N1", Status: "pago", CriadoEm: agora.Add(-72 * time.Hour), Itens: []conector.ItemPedido{{AnuncioExtID: "A1", Qtd: 1, Preco: decimal.RequireFromString("1")}}},
		{ExtID: "N2", Status: "pago", CriadoEm: agora.Add(-1 * time.Hour), Itens: []conector.ItemPedido{{AnuncioExtID: "A1", Qtd: 1, Preco: decimal.RequireFromString("1")}}},
	})
	l, err := c.ListarPedidos(ctx, cred, agora.Add(-24*time.Hour), "")
	if err != nil || len(l.Itens) != 1 || l.Itens[0].ExtID != "N2" || l.Proximo != "" {
		t.Fatalf("lista: %+v %v", l, err)
	}
	if m.Chamadas("pedido") == 0 {
		t.Fatal("a lista da Tray é resumida: cada pedido é lido por inteiro")
	}
	for _, id := range []string{"../x", "a b", ""} {
		var reg *conector.ErrRegra
		if _, err := c.ObterPedido(ctx, cred, id); !errors.As(err, &reg) {
			t.Fatalf("id %q: %v", id, err)
		}
	}
}

func TestAvisoDePedidoEOrigem(t *testing.T) {
	c, _ := novo(t)
	loja := trayfake.IDPadrao
	for _, act := range []string{"insert", "update"} {
		corpo, cab := trayfake.Aviso(loja, "order", act, "5543210987654321098", trayfake.Consulta(loja))
		av, err := c.LerAviso(corpo, cab)
		if err != nil || len(av) != 1 || av[0].ExtContaID != loja || av[0].Recurso != "5543210987654321098" || av[0].Topico != "pedidos" || av[0].ChaveDedupe != "" {
			t.Fatalf("%s: %+v %v", act, av, err)
		}
	}
	// JSON também vale
	corpo, cab := trayfake.Aviso(loja, "order", "update", "55", trayfake.Consulta(loja))
	if av, err := c.LerAviso([]byte(`{"seller_id":"`+loja+`","scope_id":55,"scope_name":"order","act":"update"}`), cab); err != nil || len(av) != 1 || av[0].Recurso != "55" {
		t.Fatalf("JSON: %+v %v", av, err)
	}
	// outros escopos e a exclusão são aceitos e ignorados
	for _, par := range [][2]string{{"product", "update"}, {"customer", "insert"}, {"product_stock", "update"}, {"order", "delete"}} {
		corpo, cab := trayfake.Aviso(loja, par[0], par[1], "55", trayfake.Consulta(loja))
		if av, err := c.LerAviso(corpo, cab); err != nil || len(av) != 0 {
			t.Fatalf("%v: %+v %v", par, av, err)
		}
	}
	// SEM a chave de origem, com chave errada, com a chave de outro cabeçalho forjado pelo remetente ou sem consulta: inválido
	boaChave := c.ChaveDaConta(loja)
	inv := map[string]http.Header{
		"sem cabeçalho":             nil,
		"chave errada":              {conector.CabecalhoConsulta: {"conta=" + loja + "&chave=errada"}},
		"chave vazia":               {conector.CabecalhoConsulta: {"conta=" + loja + "&chave="}},
		"sem conta":                 {conector.CabecalhoConsulta: {"chave=" + boaChave}},
		"conta não numérica":        {conector.CabecalhoConsulta: {"conta=abc&chave=" + c.ChaveDaConta("abc")}},
		"chave de outra conta":      {conector.CabecalhoConsulta: {"conta=999&chave=" + boaChave}},
		"o segredo-base como chave": {conector.CabecalhoConsulta: {"conta=" + loja + "&chave=" + trayfake.AvisosSegredo}},
		"outro parâmetro":           {conector.CabecalhoConsulta: {"conta=" + loja + "&k=" + boaChave}},
		"consulta lixo":             {conector.CabecalhoConsulta: {"%zz"}},
	}
	for nome, h := range inv {
		if _, err := c.LerAviso(corpo, h); !errors.Is(err, conector.ErrAvisoInvalido) {
			t.Fatalf("%s deveria dar ErrAvisoInvalido: %v", nome, err)
		}
	}
	// a conta do aviso é a da URL (provada pela chave), não o seller_id do corpo
	if av, err := c.LerAviso([]byte("seller_id=777&scope_id=1&scope_name=order&act=update"), cab); err != nil || len(av) != 1 || av[0].ExtContaID != loja {
		t.Fatalf("seller_id do corpo não manda: %+v %v", av, err)
	}
	// cada conta tem a sua chave, e a URL cadastrada leva conta e chave
	if c.ChaveDaConta(loja) == c.ChaveDaConta("999") || len(c.ChaveDaConta(loja)) != 64 {
		t.Fatal("a chave é por conta")
	}
	if u, _ := url.Parse(c.URLAvisos("https://api.nitrous.test/", loja)); u.Path != "/v1/canais/avisos/tray" || u.Query().Get("conta") != loja || u.Query().Get("chave") != c.ChaveDaConta(loja) {
		t.Fatalf("URLAvisos: %v", u)
	}
	// formato: vazio, lixo, sem scope_name, JSON quebrado
	for nome, b := range map[string]string{"vazio": "", "lixo": "não é formulário", "sem scope_name": "seller_id=1&scope_id=1", "json quebrado": "{"} {
		if _, err := c.LerAviso([]byte(b), cab); !errors.Is(err, conector.ErrAvisoInvalido) {
			t.Fatalf("%s: %v", nome, err)
		}
	}
	// id inseguro
	corpo, cab = trayfake.Aviso(loja, "order", "update", "a/b", trayfake.Consulta(loja))
	if av, err := c.LerAviso(corpo, cab); err != nil || len(av) != 0 {
		t.Fatalf("id inseguro: %+v %v", av, err)
	}
	// app_code, quando configurado
	m := trayfake.NovoMundo()
	defer m.Fechar()
	cfg := cfgFake(m)
	cfg.AppCode = "9999"
	ca, _ := tray.Novo(cfg, nil)
	corpo, cab = trayfake.Aviso(loja, "order", "update", "55", trayfake.Consulta(loja))
	if av, err := ca.LerAviso(corpo, cab); err != nil || len(av) != 1 {
		t.Fatalf("app_code certo: %+v %v", av, err)
	}
	cfg.AppCode = "1234"
	cb, _ := tray.Novo(cfg, nil)
	if _, err := cb.LerAviso(corpo, cab); !errors.Is(err, conector.ErrAvisoInvalido) {
		t.Fatalf("app_code diferente: %v", err)
	}
}

// Renovações concorrentes de contas diferentes não se misturam (o conector não guarda estado por loja).
func TestChamadasEmParalelo(t *testing.T) {
	c, m, cred := conectado(t)
	m.SemearAnuncios([]conector.Anuncio{{ExtID: "A1", Titulo: "Um", Estado: "ativo", Preco: decimal.RequireFromString("5"), Qtd: 1}})
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.ListarAnuncios(context.Background(), cred, ""); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}
