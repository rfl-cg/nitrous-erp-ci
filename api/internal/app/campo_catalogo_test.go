package app_test

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type cenarioCampo struct {
	dono, vendedor, gerente *client
	loja, filial            string
	x                       cenarioVenda
	promo, comum            string // grupos
	cerveja, sobra, zerado  string // produtos (cerveja: grupo promo, sem saldo; sobra: grupo comum, sem saldo; zerado: grupo comum, com saldo 5)
}

func nomesCampo(r resp) []string {
	var nomes []string
	for _, it := range r.M()["items"].([]any) {
		nomes = append(nomes, it.(map[string]any)["nome"].(string))
	}
	return nomes
}

func contemNome(nomes []string, nome string) bool {
	for _, n := range nomes {
		if n == nome {
			return true
		}
	}
	return false
}

func montarCampo(t *testing.T, h *harness, nome string) cenarioCampo {
	t.Helper()
	var k cenarioCampo
	c, _ := h.empresa(nome)
	k.dono = c
	k.x = montarVendas(t, c)
	var lojas []map[string]any
	c.do("GET", "/v1/lojas", nil).JSON(&lojas)
	k.loja = lojas[0]["id"].(string)
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial campo"})
	expect(t, r, 201)
	k.filial = r.M()["id"].(string)

	novoUsuario := func(nome, email string, perms []string) *client {
		g := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Grupo " + nome, "permissoes": perms})
		expect(t, g, 201)
		expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": nome, "email": email, "lojas": []string{k.loja},
			"acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-forte-123"}}), 201)
		return login(t, h, email, "senha-forte-123")
	}
	base := []string{"vendas.orcamentos.ver", "vendas.orcamentos.criar", "itens.produtos.ver"}
	// o e-mail de login é único entre empresas (EMP-02): o domínio leva o nome da empresa, para um teste montar mais de um cenário
	dominio := "campo-" + strings.ToLower(strings.ReplaceAll(nome, " ", "")) + ".nitrous.test"
	k.vendedor = novoUsuario("Vendedor", "vendedor@"+dominio, base)
	k.gerente = novoUsuario("Gerente", "gerente@"+dominio, append([]string{"relatorios.custos.ver"}, base...))

	r = c.do("POST", "/v1/grupos-produtos", map[string]any{"nome": "Promoção"})
	expect(t, r, 201)
	k.promo = r.M()["id"].(string)
	r = c.do("POST", "/v1/grupos-produtos", map[string]any{"nome": "Comum"})
	expect(t, r, 201)
	k.comum = r.M()["id"].(string)
	semSaldo := []map[string]any{{"loja_id": k.x.b.loja, "atual": "0"}}
	cria := func(nome, grupo string, lojas []map[string]any) string {
		r := c.do("POST", "/v1/produtos", produto(k.x.b, nome, map[string]any{"grupo_id": grupo, "lojas": lojas}))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	k.cerveja = cria("Cerveja lata", k.promo, semSaldo)
	k.sobra = cria("Cabo sem saldo", k.comum, semSaldo)
	k.zerado = cria("Cabo com saldo", k.comum, []map[string]any{{"loja_id": k.x.b.loja, "atual": "5"}})
	return k
}

// VC-01: o custo só vai para quem tem relatorios.custos.ver; o resto do catálogo vem completo.
func TestCampoCatalogoCustoSoComPermissao(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo Custo")

	r := k.dono.do("GET", "/v1/campo/catalogo?q=arroz", nil)
	expect(t, r, 200)
	it := r.M()["items"].([]any)[0].(map[string]any)
	if it["custo"] != "12.00" || it["estoque"] != "8.000" || it["precos"].([]any)[0].(map[string]any)["valor"] != "15.60" {
		t.Fatalf("dono: %v", it)
	}
	r = k.gerente.do("GET", "/v1/campo/catalogo?q=arroz", nil)
	expect(t, r, 200)
	if r.M()["items"].([]any)[0].(map[string]any)["custo"] != "12.00" {
		t.Fatalf("gerente sem custo: %s", r.Body)
	}
	r = k.vendedor.do("GET", "/v1/campo/catalogo", nil)
	expect(t, r, 200)
	if strings.Contains(string(r.Body), `"custo"`) {
		t.Fatalf("vendedor recebeu custo: %s", r.Body)
	}
	if r.M()["visao_completa"] != false || r.M()["loja_id"] != k.loja {
		t.Fatalf("vendedor: %s", r.Body)
	}
	// VC-10: «para o cliente» nunca leva custo, nem a quem tem a permissão, e segue a regra do vendedor (sem visão completa)
	for _, u := range []*client{k.dono, k.gerente} {
		r = u.do("GET", "/v1/campo/catalogo?para_cliente=true", nil)
		expect(t, r, 200)
		if strings.Contains(string(r.Body), `"custo"`) || r.M()["visao_completa"] != false || contemNome(nomesCampo(r), "Cabo sem saldo") {
			t.Fatalf("para o cliente: %s", r.Body)
		}
	}
	// sem permissão de vendas, nada de catálogo
	g := k.dono.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Só estoque", "permissoes": []string{"itens.produtos.ver"}})
	expect(t, g, 201)
	expect(t, k.dono.do("POST", "/v1/funcionarios", map[string]any{"nome": "Estoquista", "email": "estoque@campo.nitrous.test", "lojas": []string{k.loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-forte-123"}}), 201)
	expect(t, login(t, h, "estoque@campo.nitrous.test", "senha-forte-123").do("GET", "/v1/campo/catalogo", nil), 403)
}

// VC-01: variações com saldo e preço próprios, e a conta por grupo.
func TestCampoCatalogoVariacoesEGrupos(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo Grupos")
	r := k.dono.do("GET", "/v1/campo/catalogo?q=sabonete", nil)
	expect(t, r, 200)
	it := r.M()["items"].([]any)[0].(map[string]any)
	vs := it["variacoes"].([]any)
	if it["possui_variacoes"] != true || len(vs) != 2 || it["estoque"] != "7.000" {
		t.Fatalf("sabonete: %v", it)
	}
	limao := vs[1].(map[string]any)
	if limao["variacao"] != "Limão" || limao["estoque"] != "4.000" || limao["precos"].([]any)[0].(map[string]any)["valor"] != "20.00" {
		t.Fatalf("variação: %v", limao)
	}
	// só produtos (as variações não aparecem soltas)
	r = k.dono.do("GET", "/v1/campo/catalogo", nil)
	expect(t, r, 200)
	nomes := nomesCampo(r)
	if contemNome(nomes, "Coco") || !contemNome(nomes, "Sabonete") || !contemNome(nomes, "Instalação") {
		t.Fatalf("lista: %v", nomes)
	}
	cont := map[string]float64{}
	for _, g := range r.M()["grupos"].([]any) {
		cont[g.(map[string]any)["nome"].(string)] = g.(map[string]any)["quantidade"].(float64)
	}
	if cont["Promoção"] != 1 || cont["Comum"] != 2 || cont["Sem grupo"] < 3 {
		t.Fatalf("grupos: %v", cont)
	}
	r = k.dono.do("GET", "/v1/campo/catalogo?grupo_id="+k.comum, nil)
	expect(t, r, 200)
	if n := nomesCampo(r); len(n) != 2 || r.M()["total"] != float64(2) {
		t.Fatalf("grupo: %v", n)
	}
	// com_estoque: só saldo positivo
	r = k.dono.do("GET", "/v1/campo/catalogo?grupo_id="+k.comum+"&com_estoque=true", nil)
	if n := nomesCampo(r); len(n) != 1 || n[0] != "Cabo com saldo" {
		t.Fatalf("com_estoque: %v", n)
	}
	// grupo de outra empresa não existe aqui
	o, _ := h.empresa("Campo Outra")
	r = o.do("POST", "/v1/grupos-produtos", map[string]any{"nome": "Alheio"})
	expect(t, r, 201)
	expect(t, k.dono.do("GET", "/v1/campo/catalogo?grupo_id="+r.M()["id"].(string), nil), 422)
	// paginação no formato do projeto
	r = k.dono.do("GET", "/v1/campo/catalogo?per_page=2&page=2&sort=codigo", nil)
	expect(t, r, 200)
	if len(r.M()["items"].([]any)) != 2 || r.M()["page"] != float64(2) || r.M()["per_page"] != float64(2) || r.M()["total"].(float64) < 6 {
		t.Fatalf("página: %s", r.Body)
	}
}

// VC-01: busca por todas as palavras (E), em qualquer ordem; a busca de sugestões ganha o mesmo modo.
func TestCampoCatalogoBuscaTodasAsPalavras(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo Busca")
	busca := func(q string) []string {
		r := k.dono.do("GET", "/v1/campo/catalogo?q="+url.QueryEscape(q), nil)
		expect(t, r, 200)
		return nomesCampo(r)
	}
	if n := busca("5 ARROZ"); len(n) != 1 || n[0] != "Arroz 5 kg" {
		t.Fatalf("todas, qualquer ordem e sem acento: %v", n)
	}
	if n := busca("arroz sabonete"); len(n) != 0 {
		t.Fatalf("E: %v", n)
	}
	if n := busca("saldo COM cabo"); len(n) != 1 || n[0] != "Cabo com saldo" {
		t.Fatalf("saldo com cabo: %v", n)
	}
	if n := busca("coco"); len(n) != 1 || n[0] != "Sabonete" { // a variação acha o produto
		t.Fatalf("pela variação: %v", n)
	}
	// o mesmo modo na busca existente (Sugerir)
	sug := func(q string) int {
		var l []map[string]any
		r := k.dono.do("GET", "/v1/itens/sugestoes?modo=todas&q="+url.QueryEscape(q), nil)
		expect(t, r, 200)
		r.JSON(&l)
		return len(l)
	}
	ou := func(q string) int {
		var l []map[string]any
		k.dono.do("GET", "/v1/itens/sugestoes?q="+url.QueryEscape(q), nil).JSON(&l)
		return len(l)
	}
	if sug("arroz sabonete") != 0 || ou("arroz copo") < 2 || sug("arroz 5") != 1 {
		t.Fatalf("sugestões: todas=%d ou=%d", sug("arroz sabonete"), ou("arroz copo"))
	}
}

// VC-01: o vendedor só vê item com saldo na loja ou de grupo liberado; quem tem a visão completa vê tudo.
func TestCampoCatalogoVisibilidadeDoEstoque(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo Visibilidade")
	nomes := func(c *client, query string) []string {
		r := c.do("GET", "/v1/campo/catalogo"+query, nil)
		expect(t, r, 200)
		return nomesCampo(r)
	}
	// padrão: regra ligada, nenhum grupo liberado
	v := nomes(k.vendedor, "")
	if contemNome(v, "Cerveja lata") || contemNome(v, "Cabo sem saldo") || !contemNome(v, "Cabo com saldo") || !contemNome(v, "Arroz 5 kg") || !contemNome(v, "Instalação") {
		t.Fatalf("vendedor: %v", v)
	}
	if d := nomes(k.dono, ""); !contemNome(d, "Cerveja lata") || !contemNome(d, "Cabo sem saldo") {
		t.Fatalf("dono: %v", d)
	}
	if r := k.dono.do("GET", "/v1/campo/catalogo", nil); r.M()["visao_completa"] != true {
		t.Fatalf("dono sem visão completa: %s", r.Body)
	}
	// o vendedor não muda a configuração
	expect(t, k.vendedor.do("PUT", "/v1/campo/config", map[string]any{"filtrar_estoque": true, "grupos_sem_estoque": []string{k.promo}}), 403)
	// grupo de outra empresa é recusado
	o, _ := h.empresa("Campo Visib Outra")
	r := o.do("POST", "/v1/grupos-produtos", map[string]any{"nome": "Alheio"})
	expect(t, r, 201)
	expect(t, k.dono.do("PUT", "/v1/campo/config", map[string]any{"filtrar_estoque": true, "grupos_sem_estoque": []string{r.M()["id"].(string)}}), 422)

	r = k.dono.do("PUT", "/v1/campo/config", map[string]any{"filtrar_estoque": true, "grupos_sem_estoque": []string{k.promo}})
	expect(t, r, 200)
	if gs := r.M()["grupos_sem_estoque"].([]any); len(gs) != 1 || gs[0] != k.promo {
		t.Fatalf("config: %s", r.Body)
	}
	var cfg map[string]any
	k.vendedor.do("GET", "/v1/campo/config", nil).JSON(&cfg) // o vendedor pode ler
	if cfg["filtrar_estoque"] != true {
		t.Fatalf("config lida: %v", cfg)
	}
	v = nomes(k.vendedor, "")
	if !contemNome(v, "Cerveja lata") || contemNome(v, "Cabo sem saldo") {
		t.Fatalf("grupo liberado: %v", v)
	}
	// "ver como vendedor" para quem tem a visão completa
	if c := nomes(k.dono, "?como_vendedor=true"); !contemNome(c, "Cerveja lata") || contemNome(c, "Cabo sem saldo") || !contemNome(nomes(k.dono, ""), "Cabo sem saldo") {
		t.Fatalf("como vendedor: %v", c)
	}
	// "com estoque" vale para todos, mesmo no grupo liberado
	if c := nomes(k.vendedor, "?com_estoque=true"); contemNome(c, "Cerveja lata") {
		t.Fatalf("com estoque: %v", c)
	}
	// UX-58: a resposta traz o interruptor da empresa (sempre, também para quem tem a visão completa), ligado aqui
	for nome, c := range map[string]*client{"dono": k.dono, "vendedor": k.vendedor} {
		if r := c.do("GET", "/v1/campo/catalogo", nil); r.M()["filtrar_estoque"] != true {
			t.Fatalf("%s: filtrar_estoque ligado deveria vir na resposta: %s", nome, r.Body)
		}
	}
	// «para o cliente» segue a regra do vendedor para o dono enquanto o interruptor está ligado
	if c := nomes(k.dono, "?para_cliente=true"); contemNome(c, "Cabo sem saldo") || !contemNome(c, "Cabo com saldo") {
		t.Fatalf("para o cliente, ligado: %v", c)
	}
	// interruptor geral desligado: o vendedor vê tudo
	expect(t, k.dono.do("PUT", "/v1/campo/config", map[string]any{"filtrar_estoque": false, "grupos_sem_estoque": []string{}}), 200)
	if v = nomes(k.vendedor, ""); !contemNome(v, "Cabo sem saldo") || !contemNome(v, "Cerveja lata") {
		t.Fatalf("regra desligada: %v", v)
	}
	// UX-58: desligado, a resposta diz isso (dono e vendedor) e «para o cliente» também mostra o que está sem saldo, como o aparelho sem sinal
	for nome, c := range map[string]*client{"dono": k.dono, "vendedor": k.vendedor} {
		if r := c.do("GET", "/v1/campo/catalogo", nil); r.M()["filtrar_estoque"] != false {
			t.Fatalf("%s: filtrar_estoque desligado deveria vir na resposta: %s", nome, r.Body)
		}
	}
	if c := nomes(k.dono, "?para_cliente=true"); !contemNome(c, "Cabo sem saldo") || !contemNome(c, "Cerveja lata") {
		t.Fatalf("para o cliente, desligado: %v", c)
	}
	// o saldo é o da loja pedida: na filial ninguém tem saldo, e o vendedor não acessa a filial
	expect(t, k.vendedor.do("GET", "/v1/campo/catalogo?loja_id="+k.filial, nil), 403)
	expect(t, k.dono.do("PUT", "/v1/campo/config", map[string]any{"filtrar_estoque": true, "grupos_sem_estoque": []string{}}), 200)
	r = k.dono.do("GET", "/v1/campo/catalogo?como_vendedor=true&loja_id="+k.filial, nil)
	expect(t, r, 200)
	if n := nomesCampo(r); contemNome(n, "Cabo com saldo") || !contemNome(n, "Instalação") {
		t.Fatalf("saldo da filial: %v", n)
	}
}

// VC-01: o delta traz só o que mudou (preço, saldo, grupo) e os itens que saíram da vista.
func TestCampoCatalogoDelta(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo Delta")
	r := k.vendedor.do("GET", "/v1/campo/catalogo", nil)
	expect(t, r, 200)
	if len(r.M()["removidos"].([]any)) != 0 {
		t.Fatalf("sem desde não há removidos: %s", r.Body)
	}
	agora := func() string {
		var t0 time.Time
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT now()`).Scan(&t0); err != nil {
			t.Fatal(err)
		}
		time.Sleep(30 * time.Millisecond)
		return t0.UTC().Format(time.RFC3339Nano)
	}
	delta := func(c *client, desde string) resp {
		r := c.do("GET", "/v1/campo/catalogo?desde="+url.QueryEscape(desde), nil)
		expect(t, r, 200)
		return r
	}
	marca := agora()
	if r := delta(k.vendedor, marca); len(nomesCampo(r)) != 0 || len(r.M()["removidos"].([]any)) != 0 {
		t.Fatalf("nada mudou: %s", r.Body)
	}
	expect(t, k.vendedor.do("GET", "/v1/campo/catalogo?desde=ontem", nil), 422)

	// preço mudou
	if tag, err := h.db.Sys.Exec(context.Background(), `UPDATE item_precos SET valor = 99 WHERE item_id = $1`, k.x.copo); err != nil || tag.RowsAffected() == 0 {
		t.Fatalf("preço do copo: %v", err)
	}
	r = delta(k.vendedor, marca)
	if n := nomesCampo(r); len(n) != 1 || n[0] != "Copo" || r.M()["items"].([]any)[0].(map[string]any)["precos"].([]any)[0].(map[string]any)["valor"] != "99.00" {
		t.Fatalf("preço: %s", r.Body)
	}

	// saldo mudou na loja: o item volta; o que zera sai da vista do vendedor (removidos)
	marca = agora()
	if tag, err := h.db.Sys.Exec(context.Background(), `UPDATE item_lojas SET atual = 0 WHERE item_id = $1 AND loja_id = $2`, k.zerado, k.loja); err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("saldo: %v", err)
	}
	r = delta(k.vendedor, marca)
	rem := r.M()["removidos"].([]any)
	if len(nomesCampo(r)) != 0 || len(rem) != 1 || rem[0] != k.zerado {
		t.Fatalf("zerou: %s", r.Body)
	}
	if n := nomesCampo(delta(k.dono, marca)); len(n) != 1 || n[0] != "Cabo com saldo" { // o dono continua vendo
		t.Fatalf("dono: %v", n)
	}
	// liberar o grupo traz de volta o que estava escondido
	marca = agora()
	expect(t, k.dono.do("PUT", "/v1/campo/config", map[string]any{"filtrar_estoque": true, "grupos_sem_estoque": []string{k.comum}}), 200)
	if n := nomesCampo(delta(k.vendedor, marca)); !contemNome(n, "Cabo com saldo") || !contemNome(n, "Cabo sem saldo") {
		t.Fatalf("grupo liberado: %v", n)
	}
	// exclusão: sai dos dois
	marca = agora()
	expect(t, k.dono.do("DELETE", "/v1/produtos/"+k.sobra, nil), 204)
	r = delta(k.dono, marca)
	rem = r.M()["removidos"].([]any)
	if len(rem) != 1 || rem[0] != k.sobra {
		t.Fatalf("excluído: %s", r.Body)
	}
	if r := delta(k.vendedor, marca); len(r.M()["removidos"].([]any)) != 1 {
		t.Fatalf("excluído (vendedor): %s", r.Body)
	}
}

// VC-01: o mesmo service pelo MCP.
func TestCampoCatalogoMCP(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo MCP")
	s := h.sessaoMCP(t, k.dono)
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "consultar_catalogo_campo", Arguments: map[string]any{"busca": "5 arroz"}})
	if err != nil || res.IsError {
		t.Fatalf("MCP: %v %+v", err, res)
	}
	txt := textoMCP(res)
	if !strings.Contains(txt, "Arroz 5 kg") || strings.Contains(txt, "Sabonete") || strings.Contains(txt, `"custo"`) {
		t.Fatalf("MCP: %s", txt)
	}
	// a chave não tem itens.produtos.editar nem custos: o mesmo que o HTTP devolveria a quem só tem leitura
	res, _ = s.CallTool(context.Background(), &mcp.CallToolParams{Name: "consultar_catalogo_campo", Arguments: map[string]any{}})
	txt = textoMCP(res)
	if res.IsError || strings.Contains(txt, "Cerveja lata") || !strings.Contains(txt, `"visao_completa":false`) || !strings.Contains(txt, "Cabo com saldo") {
		t.Fatalf("MCP sem visão completa: %s", txt)
	}
}

func TestIsolamentoCampoConfig(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Campo RLS A")
	b, _ := h.empresa("Campo RLS B")
	expect(t, a.do("PUT", "/v1/campo/config", map[string]any{"filtrar_estoque": false, "grupos_sem_estoque": []string{}}), 200)
	var n int
	if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM campo_config`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS: %d %v", n, err)
	}
	var cfg map[string]any
	b.do("GET", "/v1/campo/config", nil).JSON(&cfg)
	if cfg["filtrar_estoque"] != true {
		t.Fatalf("a configuração de A vazou para B: %v", cfg)
	}
}

// UX-57: `sem_saldo_ok` diz, item a item, o que o vendedor vê mesmo sem saldo (serviço, item que não movimenta estoque, grupo liberado «sem estoque»).
// O aparelho usa o sinal para esconder, em «para o cliente», só o que o servidor esconderia; o campo sai da mesma expressão SQL da visibilidade.
func TestCampoCatalogoSemSaldoOK(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo Sem Saldo OK")
	lojas := []map[string]any{{"loja_id": k.x.b.loja, "atual": "0"}}
	r := k.dono.do("POST", "/v1/servicos", map[string]any{"nome": "Taxa de montagem", "custo": "10", "valor_venda": "50,00", "lojas": []map[string]any{{"loja_id": k.x.b.loja}}})
	expect(t, r, 201)
	r = k.dono.do("POST", "/v1/produtos", produto(k.x.b, "Brinde sem controle", map[string]any{"grupo_id": k.comum, "movimenta_estoque": false, "lojas": lojas}))
	expect(t, r, 201)
	// «Promoção» liberado «sem estoque»: a cerveja (saldo 0) entra pelo grupo; «Comum» não
	expect(t, k.dono.do("PUT", "/v1/campo/config", map[string]any{"filtrar_estoque": true, "grupos_sem_estoque": []string{k.promo}}), 200)

	sinal := func(r resp, nome string) (bool, bool) {
		for _, it := range r.M()["items"].([]any) {
			m := it.(map[string]any)
			if m["nome"] == nome {
				v, _ := m["sem_saldo_ok"].(bool)
				return v, true
			}
		}
		return false, false
	}
	esperado := map[string]bool{"Taxa de montagem": true, "Brinde sem controle": true, "Cerveja lata": true, "Cabo sem saldo": false, "Cabo com saldo": false}
	// o dono (visão completa) e o vendedor recebem o mesmo sinal; só o que o vendedor não vê (Cabo sem saldo) some para ele
	for _, u := range []*client{k.dono, k.vendedor} {
		r = u.do("GET", "/v1/campo/catalogo?per_page=500", nil)
		expect(t, r, 200)
		for nome, quer := range esperado {
			got, achou := sinal(r, nome)
			visivel := achou
			if u == k.vendedor && nome == "Cabo sem saldo" {
				if achou {
					t.Fatalf("o vendedor não deveria ver %q: %s", nome, r.Body)
				}
				continue
			}
			if !visivel || got != quer {
				t.Fatalf("%q: sem_saldo_ok = %v (achou %v), quer %v: %s", nome, got, achou, quer, r.Body)
			}
		}
	}
	// «para o cliente» (mesmo para o dono) mantém o que tem o sinal, mesmo sem saldo, e esconde o resto sem saldo
	r = k.dono.do("GET", "/v1/campo/catalogo?para_cliente=true", nil)
	expect(t, r, 200)
	nomes := nomesCampo(r)
	for _, n := range []string{"Taxa de montagem", "Brinde sem controle", "Cerveja lata", "Cabo com saldo"} {
		if !contemNome(nomes, n) {
			t.Fatalf("para o cliente deveria ter %q: %v", n, nomes)
		}
	}
	if contemNome(nomes, "Cabo sem saldo") {
		t.Fatalf("para o cliente não deveria ter «Cabo sem saldo»: %v", nomes)
	}
	// cada item «para o cliente» sem saldo traz o sinal: o aparelho decide pelo mesmo critério do servidor
	for _, it := range r.M()["items"].([]any) {
		m := it.(map[string]any)
		if m["estoque"] == "0.000" && m["sem_saldo_ok"] != true {
			t.Fatalf("item sem saldo visível sem o sinal: %v", m)
		}
	}
}
