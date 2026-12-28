package ml_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/canais/conector/contrato"
	"nitrous/api/internal/canais/ml"
	"nitrous/api/internal/canais/ml/mlfake"
)

func novo(t *testing.T) (*ml.Conector, *mlfake.Mundo) {
	t.Helper()
	m := mlfake.NovoMundo()
	c, err := ml.Novo(ml.Config{ClientID: mlfake.ClientID, ClientSecret: mlfake.ClientSecret, APIURL: m.URL, AuthURL: m.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return c, m
}

// O conector do Mercado Livre cumpre o mesmo contrato do conector falso e o da Shopee, diante do servidor falso do Mercado Livre.
func TestContratoConectorMercadoLivre(t *testing.T) {
	contrato.Suite(t, func(t *testing.T) (conector.Conector, contrato.Mundo) {
		c, m := novo(t)
		return c, m
	})
}

func TestMercadoLivreConfigEProducao(t *testing.T) {
	if _, err := ml.Novo(ml.Config{ClientID: "1", ClientSecret: ""}, nil); err == nil {
		t.Fatal("sem client_secret deveria recusar")
	}
	if _, err := ml.Novo(ml.Config{ClientID: "1", ClientSecret: "x", APIURL: "http://127.0.0.1:1", Producao: true}, nil); err == nil {
		t.Fatal("em produção a URL da API não pode ser trocada")
	}
	if _, err := ml.Novo(ml.Config{ClientID: "1", ClientSecret: "x", AuthURL: "http://x", Producao: true}, nil); err == nil {
		t.Fatal("em produção a URL de autorização não pode ser trocada")
	}
	c, err := ml.Novo(ml.Config{ClientID: "1", ClientSecret: "x", Producao: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	u := c.URLAutorizacao("st", "https://api.nitrous.test/v1/canais/retorno/ml")
	if !strings.HasPrefix(u, "https://auth.mercadolivre.com.br/authorization?") || !strings.Contains(u, "response_type=code") || !strings.Contains(u, "client_id=1") || !strings.Contains(u, "state=st") {
		t.Fatalf("URL de autorização: %s", u)
	}
	if strings.Contains(u, "client_secret") || strings.Contains(u, "x&") {
		t.Fatalf("o segredo nunca vai na URL: %s", u)
	}
}

func conectar(t *testing.T, c *ml.Conector, m *mlfake.Mundo) conector.Credencial {
	t.Helper()
	cred, _, err := c.TrocarCodigo(context.Background(), mlfake.CodigoValido, "https://api.nitrous.test/v1/canais/retorno/ml")
	if err != nil {
		t.Fatal(err)
	}
	return cred
}

// Pessoa física e conta sem identificação voltam com o tipo certo (o service recusa as duas com a mensagem de «só PJ»).
func TestMercadoLivreTipoDePessoa(t *testing.T) {
	c, m := novo(t)
	defer m.Fechar()
	for tipo, quer := range map[string]string{"PJ": "PJ", "PF": "PF", "": ""} {
		m.DefinirVendedor("1001", tipo)
		_, conta, err := c.TrocarCodigo(context.Background(), mlfake.CodigoValido, "https://api.nitrous.test/retorno")
		if err != nil || conta.Tipo != quer || conta.ID != "1001" || conta.Apelido == "" {
			t.Fatalf("tipo %q: conta=%+v err=%v", tipo, conta, err)
		}
		if len(conta.Escopos) != 3 || conta.Escopos[0] != "offline_access" {
			t.Fatalf("escopos: %v", conta.Escopos)
		}
	}
}

func TestMercadoLivreTokenEnviadoComoFormulario(t *testing.T) {
	c, m := novo(t)
	defer m.Fechar()
	// segredo errado no aplicativo: erro de configuração, não pede reconexão do vendedor
	ruim, _ := ml.Novo(ml.Config{ClientID: mlfake.ClientID, ClientSecret: "errado", APIURL: m.URL}, nil)
	_, _, err := ruim.TrocarCodigo(context.Background(), mlfake.CodigoValido, "https://x.test/r")
	var ind *conector.ErrIndisponivel
	if !errors.As(err, &ind) || strings.Contains(err.Error(), "errado") {
		t.Fatalf("client_secret inválido deveria virar ErrIndisponivel sem vazar o segredo: %v", err)
	}
	_ = c
}

func TestMercadoLivreAnunciosVariacoesESKU(t *testing.T) {
	c, m := novo(t)
	defer m.Fechar()
	cred := conectar(t, c, m)
	m.SemearAnuncios([]conector.Anuncio{
		{ExtID: "MLB1", Titulo: "Simples", SKU: "SKU-1", Estado: "ativo", Preco: decimal.RequireFromString("59.90"), Qtd: 12},
		{ExtID: "MLB2", Titulo: "Com variações", Estado: "pausado", Preco: decimal.RequireFromString("199"), Qtd: 7,
			Variacoes: []conector.Variacao{{ExtID: "175000000001", SKU: "TEN-39", Qtd: 3}, {ExtID: "175000000002", SKU: "TEN-40", Qtd: 4}}},
	})
	out, err := c.ObterAnuncios(context.Background(), cred, []string{"MLB1", "MLB2", "MLB404"})
	if err != nil || len(out) != 2 {
		t.Fatalf("%v %+v", err, out)
	}
	if out[0].SKU != "SKU-1" || out[0].Estado != "ativo" || !out[0].Preco.Equal(decimal.RequireFromString("59.9")) {
		t.Fatalf("anúncio simples: %+v", out[0])
	}
	if out[1].Estado != "pausado" || len(out[1].Variacoes) != 2 || out[1].Variacoes[1].SKU != "TEN-40" || out[1].Variacoes[1].ExtID != "175000000002" || out[1].Variacoes[0].Qtd != 3 {
		t.Fatalf("variações (SKU pelo atributo SELLER_SKU): %+v", out[1])
	}
	// o multiget é um só (ids separados por vírgula) e pede só os campos necessários
	if m.Chamadas("multiget") != 1 || !strings.Contains(m.UltimaConsulta("multiget"), "ids=MLB1%2CMLB2%2CMLB404") {
		t.Fatalf("multiget: %d %s", m.Chamadas("multiget"), m.UltimaConsulta("multiget"))
	}
	// estoque e preço de uma variação só mexem nela, com o id numérico
	if err := c.AtualizarEstoque(context.Background(), cred, conector.Alvo{AnuncioExtID: "MLB2", VariacaoExtID: "175000000002"}, 9); err != nil {
		t.Fatal(err)
	}
	a, _ := m.Anuncio("MLB2")
	if len(a.Variacoes) != 2 || a.Variacoes[0].Qtd != 3 || a.Variacoes[1].Qtd != 9 { // o ML apaga a variação omitida do PUT
		t.Fatalf("só a variação 2 deveria mudar: %+v", a.Variacoes)
	}
	// estoque negativo vira zero
	if err := c.AtualizarEstoque(context.Background(), cred, conector.Alvo{AnuncioExtID: "MLB1"}, -3); err != nil {
		t.Fatal(err)
	}
	if a, _ := m.Anuncio("MLB1"); a.Qtd != 0 {
		t.Fatalf("qtd: %d", a.Qtd)
	}
	// variação que não existe: o Mercado Livre recusa (ErrRegra)
	err = c.AtualizarEstoque(context.Background(), cred, conector.Alvo{AnuncioExtID: "MLB2", VariacaoExtID: "999"}, 1)
	var regra *conector.ErrRegra
	if !errors.As(err, &regra) {
		t.Fatalf("variação inexistente deveria dar ErrRegra: %v", err)
	}
}

func TestMercadoLivrePedidoComVariacaoESKU(t *testing.T) {
	c, m := novo(t)
	defer m.Fechar()
	cred := conectar(t, c, m)
	m.SemearPedidos([]conector.PedidoCanal{{ExtID: "2000001", ExtPackID: "2000009", Status: "pago", CriadoEm: time.Now().Add(-time.Hour), Total: decimal.RequireFromString("259"), Comprador: "COMPRADOR.TESTE",
		Itens: []conector.ItemPedido{{AnuncioExtID: "MLB2", VariacaoExtID: "175000000001", SKU: "TEN-39", Qtd: 1, Preco: decimal.RequireFromString("199")}}}})
	p, err := c.ObterPedido(context.Background(), cred, "2000001")
	if err != nil {
		t.Fatal(err)
	}
	if p.ExtPackID != "2000009" || p.Status != "pago" || p.Comprador != "COMPRADOR.TESTE" || len(p.Itens) != 1 || p.Itens[0].VariacaoExtID != "175000000001" || p.Itens[0].SKU != "TEN-39" {
		t.Fatalf("pedido: %+v", p)
	}
	// a consulta pede pedidos alterados desde a data, do vendedor da conta
	if _, err := c.ListarPedidos(context.Background(), cred, time.Now().Add(-24*time.Hour), ""); err != nil {
		t.Fatal(err)
	}
	q := m.UltimaConsulta("orders-search")
	if !strings.Contains(q, "seller=1001") || !strings.Contains(q, "order.date_last_updated.from=") || !strings.Contains(q, "sort=date_asc") {
		t.Fatalf("consulta de pedidos: %s", q)
	}
	if m.Chamadas("users-me") != 1 { // o id do vendedor veio do OAuth e ficou na memória: nenhuma chamada extra a /users/me além da troca
		t.Fatalf("users/me: %d chamadas", m.Chamadas("users-me"))
	}
}

func TestMercadoLivreNFeExigeChaveNoXMLEEnvio(t *testing.T) {
	c, m := novo(t)
	defer m.Fechar()
	cred := conectar(t, c, m)
	m.SemearPedidos([]conector.PedidoCanal{
		{ExtID: "101", Status: "pago", CriadoEm: time.Now(), Total: decimal.RequireFromString("10")},
		{ExtID: "102", Status: "pago", CriadoEm: time.Now(), Total: decimal.RequireFromString("10")},
	})
	m.SemEnvio("102")
	chave := strings.Repeat("2", 44)
	xml := []byte(`<nfeProc><NFe><infNFe Id="NFe` + chave + `"/></NFe></nfeProc>`)
	var regra *conector.ErrRegra
	if err := c.EnviarNFe(context.Background(), cred, "101", "123", xml); !errors.As(err, &regra) {
		t.Fatalf("chave curta: %v", err)
	}
	if err := c.EnviarNFe(context.Background(), cred, "101", strings.Repeat("3", 44), xml); !errors.As(err, &regra) {
		t.Fatalf("XML de outra chave: %v", err)
	}
	if err := c.EnviarNFe(context.Background(), cred, "102", chave, xml); !errors.As(err, &regra) || regra.Codigo != "sem_envio" {
		t.Fatalf("pedido sem envio do Mercado Envios: %v", err)
	}
	if m.Chamadas("invoice") != 0 {
		t.Fatal("nada deveria ter ido ao Mercado Livre")
	}
	if err := c.EnviarNFe(context.Background(), cred, "101", chave, xml); err != nil { // o conector acrescenta a declaração <?xml ...?>
		t.Fatal(err)
	}
	if m.ChaveDaNota("101") != chave {
		t.Fatal("a nota não chegou")
	}
	// a mesma nota em outro envio: mensagem em português
	m.SemearPedidos([]conector.PedidoCanal{{ExtID: "101", Status: "pago", CriadoEm: time.Now()}, {ExtID: "103", Status: "pago", CriadoEm: time.Now()}})
	err := c.EnviarNFe(context.Background(), cred, "103", chave, xml)
	if !errors.As(err, &regra) || regra.Codigo != "duplicated_fiscal_key" || !strings.Contains(regra.Msg, "já foi enviada") {
		t.Fatalf("chave duplicada: %v", err)
	}
}

func TestMercadoLivreAvisos(t *testing.T) {
	c, m := novo(t)
	defer m.Fechar()
	ler := func(corpo []byte) ([]conector.Aviso, error) { return c.LerAviso(corpo, http.Header{}) }

	// o exemplo real de orders_v2 (application_id do aplicativo de exemplo)
	av, err := ler(mlfake.Fixture("notificacao_orders_v2.json"))
	if err != nil || len(av) != 1 || av[0].ExtContaID != "1001" || av[0].Topico != "pedidos" || av[0].Recurso != "2000001234567" || av[0].ChaveDedupe != "ml:1001:a4f6c1d0-0000-4aaa-9c3e-1234567890ab" {
		t.Fatalf("orders_v2: %v %+v", err, av)
	}
	av, err = ler(mlfake.Fixture("notificacao_items.json"))
	if err != nil || len(av) != 1 || av[0].Topico != "anuncios" || av[0].Recurso != "MLB3000000001" {
		t.Fatalf("items: %v %+v", err, av)
	}
	// application_id de outro aplicativo: recusado
	corpo, _ := m.AvisoAdulterado()
	if _, err := ler(corpo); !errors.Is(err, conector.ErrAvisoInvalido) {
		t.Fatalf("application_id diferente: %v", err)
	}
	// tópicos que não tratamos e recursos de outro formato: aceitos e ignorados (lista vazia)
	for _, outro := range []string{"shipments", "payments"} {
		corpo, _ := m.Aviso("1001", outro, "123", "x-"+outro)
		if av, err := ler(corpo); err != nil || len(av) != 0 {
			t.Fatalf("tópico %s: %v %+v", outro, err, av)
		}
	}
	// CV-09: perguntas e mensagens pós-venda agora são tratadas (antes eram ignoradas)
	av, err = ler(func() []byte { b, _ := m.Aviso("1001", "questions", "123", "q-1"); return b }())
	if err != nil || len(av) != 1 || av[0].Topico != "perguntas" || av[0].Recurso != "123" || av[0].ChaveDedupe != "ml:1001:q-1" {
		t.Fatalf("questions: %v %+v", err, av)
	}
	av, err = ler(func() []byte { b, _ := m.Aviso("1001", "messages", "abc123", "m-1"); return b }())
	if err != nil || len(av) != 1 || av[0].Topico != "mensagens" || av[0].Recurso != "abc123" {
		t.Fatalf("messages: %v %+v", err, av)
	}
	for _, ruim := range []string{`{"topic":"orders_v2","resource":"/orders/1/../../x","user_id":1001,"application_id":1234567890123456}`,
		`{"topic":"orders_v2","resource":"https://evil.test/orders/1","user_id":1001,"application_id":1234567890123456}`} {
		if av, err := ler([]byte(ruim)); err != nil || len(av) != 0 {
			t.Fatalf("recurso fora do formato deveria ser ignorado: %v %+v", err, av)
		}
	}
	// sem vendedor, vendedor que não é número, JSON quebrado
	for _, ruim := range []string{`{"topic":"orders_v2","resource":"/orders/1","application_id":1234567890123456}`, `{"topic":"orders_v2","resource":"/orders/1","user_id":"a b","application_id":1234567890123456}`, `[]`, ``} {
		if _, err := ler([]byte(ruim)); !errors.Is(err, conector.ErrAvisoInvalido) {
			t.Fatalf("%q: %v", ruim, err)
		}
	}
}

// Os exemplos de testdata são o formato do Mercado Livre: o conector precisa lê-los exatamente como estão.
func TestMercadoLivreLeOsExemplosDeTestdata(t *testing.T) {
	mux := http.NewServeMux()
	json := func(nome string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(mlfake.Fixture(nome))
		}
	}
	mux.HandleFunc("/users/me", json("users_me_pj.json"))
	mux.HandleFunc("/users/1001/items/search", json("items_search_scan.json"))
	mux.HandleFunc("/items", json("items_multiget.json"))
	mux.HandleFunc("/orders/2000001234567", json("order.json"))
	mux.HandleFunc("/oauth/token", json("oauth_token.json"))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c, err := ml.Novo(ml.Config{ClientID: "1", ClientSecret: "s", APIURL: srv.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	cred, conta, err := c.TrocarCodigo(ctx, "x", "https://x.test/r")
	if err != nil || conta.ID != "1001" || conta.Tipo != "PJ" || conta.Apelido != "LOJA.EXEMPLO" || cred.ExpiraEm.Before(time.Now().Add(5*time.Hour)) {
		t.Fatalf("token + users/me: %+v %+v %v", cred, conta, err)
	}
	pag, err := c.ListarAnuncios(ctx, cred, "")
	if err != nil || pag.Proximo == "" || len(pag.Itens) != 2 { // o multiget do exemplo traz 2 anúncios e 1 que sumiu (404)
		t.Fatalf("anúncios: %+v %v", pag, err)
	}
	a, b := pag.Itens[0], pag.Itens[1]
	if a.ExtID != "MLB3000000001" || a.SKU != "CAM-BASICA" || a.Estado != "ativo" || !a.Preco.Equal(decimal.RequireFromString("59.9")) || a.Qtd != 12 || len(a.Variacoes) != 0 {
		t.Fatalf("anúncio simples: %+v", a)
	}
	if b.Estado != "pausado" || b.SKU != "" || len(b.Variacoes) != 2 || b.Variacoes[0].SKU != "TEN-39" || b.Variacoes[1].SKU != "TEN-40" || b.Variacoes[0].ExtID != "175000000001" {
		t.Fatalf("anúncio com variações (SKU em seller_custom_field e em SELLER_SKU): %+v", b)
	}
	p, err := c.ObterPedido(ctx, cred, "2000001234567")
	if err != nil {
		t.Fatal(err)
	}
	if p.ExtID != "2000001234567" || p.ExtPackID != "2000009999999" || p.Status != "pago" || !p.Total.Equal(decimal.RequireFromString("259")) || p.Comprador != "COMPRADOR.TESTE" ||
		len(p.Itens) != 2 || p.Itens[0].SKU != "CAM-BASICA" || p.Itens[0].VariacaoExtID != "" || p.Itens[0].Qtd != 2 || p.Itens[1].VariacaoExtID != "175000000001" || p.Itens[1].SKU != "TEN-39" ||
		p.CriadoEm.UTC().Format(time.RFC3339) != "2026-11-20T13:15:30Z" {
		t.Fatalf("pedido: %+v", p)
	}
}

// Etiquetas acima do limite de tamanho falham com erro claro em vez de truncar em silêncio (PDF e ZPL).
func TestMercadoLivreEtiquetaGrandeNaoTrunca(t *testing.T) {
	c, m := novo(t)
	cr := conectar(t, c, m)
	m.AdicionarPedido(conector.PedidoCanal{ExtID: "2000008122998100"})
	envio := "S2000008122998100"
	// acima de 4 MB (limite das respostas comuns) e abaixo do limite das etiquetas: passa inteira
	m.EtiquetaGrande(5 << 20)
	arq, err := c.Etiquetas(context.Background(), cr, []string{envio}, conector.EtiquetaPDF)
	if err != nil || len(arq.Dados) < 5<<20 {
		t.Fatalf("PDF de 5 MB deveria vir inteiro: len=%d err=%v", len(arq.Dados), err)
	}
	arq, err = c.Etiquetas(context.Background(), cr, []string{envio}, conector.EtiquetaZPL)
	if err != nil || len(arq.Dados) < 5<<20 {
		t.Fatalf("ZPL de 5 MB deveria vir inteiro: len=%d err=%v", len(arq.Dados), err)
	}
	// acima do limite: erro de indisponibilidade
	m.EtiquetaGrande(33 << 20)
	for _, f := range []string{conector.EtiquetaPDF, conector.EtiquetaZPL} {
		_, err = c.Etiquetas(context.Background(), cr, []string{envio}, f)
		var ind *conector.ErrIndisponivel
		if !errors.As(err, &ind) {
			t.Fatalf("%s acima do limite deveria ser ErrIndisponivel, veio %v", f, err)
		}
	}
}
