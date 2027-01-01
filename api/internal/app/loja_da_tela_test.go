package app_test

import (
	"sync"
	"fmt"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/httpapi"
)

// naTela é o cliente HTTP que manda, como o app, a loja em que a tela foi aberta.
func naTela(c *client, loja, method, path string, body any, chave ...string) resp {
	c.h.t.Helper()
	var corpo string
	if body != nil {
		corpo = jsonTexto(body)
	}
	req, err := http.NewRequest(method, c.h.srv.URL+path, strings.NewReader(corpo))
	if err != nil {
		c.h.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("X-Nitrous-Loja", loja)
	if len(chave) > 0 {
		req.Header.Set("Idempotency-Key", chave[0])
	}
	return c.send(req)
}

// TROCA-LOJA-63: a tela aberta numa loja não grava em outra. Sem o cabeçalho nada muda; cadastro da empresa não depende da loja.
func TestLojaDaTela(t *testing.T) {
	h := setup(t)
	a, email := h.empresa("Loja Tela")
	matriz := a.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"].(string)
	r := a.do("POST", "/v1/lojas", map[string]any{"nome": "Filial"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)
	l := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": "senha-forte-123"})
	expect(t, l, 200)
	r = h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": l.M()["refresh_token"], "loja_id": filial})
	expect(t, r, 200)
	naFilial := &client{h: h, token: r.M()["access_token"].(string)}

	r = a.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente da Tela"})
	expect(t, r, 201)
	cliente := r.M()["id"].(string)
	r = a.do("POST", "/v1/servicos", map[string]any{"nome": "Serviço da tela", "custo": "1", "valor_venda": "100", "lojas": []map[string]any{{"loja_id": matriz}, {"loja_id": filial}}})
	expect(t, r, 201)
	orcamento := map[string]any{"cliente_id": cliente, "data": "2026-03-10", "itens": []map[string]any{{"item_id": r.M()["id"], "quantidade": "1"}}}
	quantos := func() (n int) {
		t.Helper()
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM pedidos`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	// a sessão já está na filial e a tela é da matriz: 409 próprio, e nada é gravado
	r = naTela(naFilial, matriz, "POST", "/v1/orcamentos", orcamento)
	expect(t, r, 409)
	if tipo := r.M()["type"]; tipo != "/problemas/loja-mudou" {
		t.Fatalf("tipo do problema: %v", r.M())
	}
	if ct := r.Header.Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content-type: %s", ct)
	}
	// a numeração é de cada loja, apesar de morar nos ajustes
	expect(t, naTela(naFilial, matriz, "PUT", "/v1/config/numeracoes/modo", map[string]any{"modo": "loja"}), 409)
	// isolamento: a loja de outra empresa (ou lixo) também não passa, e não grava em nenhuma
	outra, _ := h.empresa("Loja Tela B")
	lojaB := outra.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"].(string)
	expect(t, naTela(a, lojaB, "POST", "/v1/orcamentos", orcamento), 409)
	expect(t, naTela(a, "nao-e-uma-loja", "POST", "/v1/orcamentos", orcamento), 409)
	if n := quantos(); n != 0 {
		t.Fatalf("gravou %d pedidos apesar do 409", n)
	}

	// cadastro da empresa e leitura não dependem da loja da tela
	expect(t, naTela(naFilial, matriz, "POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Outro cliente"}), 201)
	expect(t, naTela(naFilial, matriz, "GET", "/v1/orcamentos", nil), 200)

	// a tela da loja da sessão grava; sem o cabeçalho (chave, integração, aba antiga) também
	expect(t, naTela(naFilial, filial, "POST", "/v1/orcamentos", orcamento), 201)
	expect(t, naTela(a, matriz, "POST", "/v1/orcamentos", orcamento), 201)
	expect(t, naFilial.do("POST", "/v1/orcamentos", orcamento), 201)
	var naLoja int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM pedidos WHERE loja_id = $1`, filial).Scan(&naLoja); err != nil {
		t.Fatal(err)
	}
	if naLoja != 2 {
		t.Fatalf("pedidos na filial: %d", naLoja)
	}

	// MCP: a gravação por loja diz a loja num recurso embutido; o texto continua sendo só o JSON da resposta. Leitura e cadastro não mudam.
	s := h.sessaoMCP(t, a, "mcp:read", "mcp:write")
	chama := func(nome string, args map[string]any) *mcp.CallToolResult {
		t.Helper()
		res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: nome, Arguments: args})
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %v", nome, textoMCP(res), err)
		}
		return res
	}
	res := chama("criar_orcamento", orcamento)
	if len(res.Content) != 2 || !json.Valid([]byte(textoMCP(res))) {
		t.Fatalf("conteúdo: %v", textoMCP(res))
	}
	linha := res.Content[1].(*mcp.EmbeddedResource).Resource.Text
	if !strings.Contains(linha, "Loja desta sessão: ") || !strings.Contains(linha, matriz) {
		t.Fatalf("linha da loja: %q", linha)
	}
	for nome, args := range map[string]map[string]any{
		"listar_lojas_gestao": {},
		"criar_cliente":       {"tipo_pessoa": "PF", "nome": "Cliente do agente"},
	} {
		if res := chama(nome, args); len(res.Content) != 1 {
			t.Fatalf("%s não devia falar da loja: %v", nome, textoMCP(res))
		}
	}
}

// TROCA-LOJA-63: a cotação não grava, mas o preço é da loja: a tela da matriz manda a loja do documento e recebe a regra dela,
// mesmo com a sessão já na filial.
func TestLojaDaTelaCotaFreteDaLojaDoDocumento(t *testing.T) {
	h := setup(t)
	a, email := h.empresa("Loja Tela Frete")
	matriz := a.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"].(string)
	r := a.do("POST", "/v1/lojas", map[string]any{"nome": "Filial"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO fiscal_lojas (tenant_id, loja_id, cep)
		SELECT tenant_id, id, '44000-000' FROM lojas WHERE tenant_id = $1 ON CONFLICT (loja_id) DO UPDATE SET cep = excluded.cep`, tenantDe(t, h, email)); err != nil {
		t.Fatal(err)
	}
	for loja, valor := range map[string]string{matriz: "10", filial: "99"} {
		regraFrete(t, a, map[string]any{"nome": "Faixa " + valor, "tipo": "cep", "cep_de": "44000-000", "cep_ate": "44999-999", "valor": valor, "loja_id": loja})
	}
	l := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": "senha-forte-123"})
	expect(t, l, 200)
	r = h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": l.M()["refresh_token"], "loja_id": filial})
	expect(t, r, 200)
	naFilial := &client{h: h, token: r.M()["access_token"].(string)}

	cotacao := func(loja string) resp {
		t.Helper()
		corpo := map[string]any{"cep_destino": "44001-000", "pacote": map[string]any{"peso_kg": "1", "largura_cm": "10", "altura_cm": "10", "comprimento_cm": "10"}}
		if loja != "" {
			corpo["loja_id"] = loja
		}
		return naTela(naFilial, matriz, "POST", "/v1/vendas/frete/cotar", corpo)
	}
	for loja, valor := range map[string]string{matriz: "10.00", filial: "99.00", "": "99.00"} { // vazio: a da sessão, como sempre
		r = cotacao(loja)
		expect(t, r, 200)
		var out cotFrete
		r.JSON(&out)
		if len(out.Opcoes) != 1 || out.Opcoes[0].Valor != valor {
			t.Fatalf("loja %q devia cotar %s: %s", loja, valor, r.Body)
		}
	}
	// isolamento: a loja de outra empresa é recusada
	outra, _ := h.empresa("Loja Tela Frete B")
	expect(t, cotacao(outra.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"].(string)), 422)
}

// TROCA-LOJA-63: a tabela de preço que não vale na loja do documento é recusada ao criar e ao editar; a que já estava gravada fica.
func TestLojaDaTelaTabelaDePrecoDeOutraLoja(t *testing.T) {
	h := setup(t)
	a, email := h.empresa("Loja Tela Tabela")
	matriz := a.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"].(string)
	r := a.do("POST", "/v1/lojas", map[string]any{"nome": "Filial"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)
	r = a.do("POST", "/v1/tabelas-preco", map[string]any{"nome": "Só da matriz", "lucro_pct": "10", "lojas": []string{matriz}})
	expect(t, r, 201)
	tabela := r.M()["id"].(string)
	r = a.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente da Tabela"})
	expect(t, r, 201)
	cliente := r.M()["id"].(string)
	r = a.do("POST", "/v1/servicos", map[string]any{"nome": "Serviço da tabela", "custo": "1", "valor_venda": "100", "lojas": []map[string]any{{"loja_id": matriz}, {"loja_id": filial}}})
	expect(t, r, 201)
	servico := r.M()["id"]
	doc := func(tab string) map[string]any {
		it := map[string]any{"item_id": servico, "quantidade": "1"}
		if tab != "" {
			it["tabela_id"] = tab
		}
		return map[string]any{"cliente_id": cliente, "data": "2026-03-10", "itens": []map[string]any{it}}
	}
	l := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": "senha-forte-123"})
	expect(t, l, 200)
	r = h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": l.M()["refresh_token"], "loja_id": filial})
	expect(t, r, 200)
	naFilial := &client{h: h, token: r.M()["access_token"].(string)}

	// a linha se preenche na loja do documento: /vendas/item traz as tabelas da loja pedida, não as da sessão
	info := func(c *client, loja string) string {
		t.Helper()
		r := c.do("GET", "/v1/vendas/item/"+servico.(string)+"?loja_id="+loja, nil)
		expect(t, r, 200)
		return string(r.Body)
	}
	if corpo := info(a, filial); strings.Contains(corpo, "Só da matriz") {
		t.Fatalf("tabela da matriz na linha da filial: %s", corpo)
	}
	if corpo := info(naFilial, matriz); !strings.Contains(corpo, "Só da matriz") {
		t.Fatalf("faltou a tabela da matriz: %s", corpo)
	}
	ag, _ := novoAgente(t, h, a, "Agente item da loja")
	if res := ag.chama("item_para_venda", map[string]any{"id": servico, "loja_id": filial}); res.IsError || strings.Contains(textoMCP(res), "Só da matriz") {
		t.Fatalf("item_para_venda na filial: %s", textoMCP(res))
	}
	// isolamento: a loja de outra empresa é recusada
	outra, _ := h.empresa("Loja Tela Tabela B")
	deFora := outra.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"].(string)
	expect(t, a.do("GET", "/v1/vendas/item/"+servico.(string)+"?loja_id="+deFora, nil), 422)

	recusada := func(r resp) {
		t.Helper()
		expect(t, r, 422)
		if !strings.Contains(string(r.Body), "A tabela de preço «Só da matriz» não está disponível na loja deste pedido") {
			t.Fatalf("mensagem: %s", r.Body)
		}
	}
	recusada(naFilial.do("POST", "/v1/orcamentos", doc(tabela)))
	expect(t, a.do("POST", "/v1/orcamentos", doc(tabela)), 201)

	r = naFilial.do("POST", "/v1/orcamentos", doc(""))
	expect(t, r, 201)
	id, versao := r.M()["id"].(string), r.M()["atualizado_em"]
	edicao := doc(tabela)
	edicao["versao"] = versao
	recusada(naFilial.do("PUT", "/v1/orcamentos/"+id, edicao))

	// a tabela deixou de valer na loja depois: o pedido gravado com ela continua editável
	r = a.do("POST", "/v1/orcamentos", doc(tabela))
	expect(t, r, 201)
	id, versao = r.M()["id"].(string), r.M()["atualizado_em"]
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE tabela_preco_lojas SET loja_id = $2 WHERE tabela_id = $1`, tabela, filial); err != nil {
		t.Fatal(err)
	}
	edicao["versao"] = versao
	expect(t, a.do("PUT", "/v1/orcamentos/"+id, edicao), 200)
}

// TROCA-LOJA-63: cada rota dispensada por só ler existe de verdade como POST; erro de grafia deixaria a tela recusada sem ninguém ver.
func TestLojaDaTelaSoLeituraExiste(t *testing.T) {
	h := setup(t)
	r := h.anon().do("GET", "/v1/openapi.json", nil)
	expect(t, r, 200)
	rotas, _ := r.M()["paths"].(map[string]any)
	for p := range httpapi.SoLeitura {
		if rota, _ := rotas[p].(map[string]any); rota["post"] == nil {
			t.Errorf("%s não é um POST da API", p)
		}
	}
}

// TROCA-LOJA-63B: a tela gravou numa loja e a resposta se perdeu; «Gravar na loja B» reenvia a mesma chave e não cria o segundo registro.
func TestIdempotenciaEntreLojasLOJA75(t *testing.T) {
	h := setup(t)
	a, email := h.empresa("Loja Chave")
	tid := tenantDe(t, h, email)
	b := montarFin(t, a)
	matriz := a.do("GET", "/v1/auth/me", nil).M()["loja_atual"].(map[string]any)["id"].(string)
	r := a.do("POST", "/v1/lojas", map[string]any{"nome": "Filial"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)
	// a conta bancária vale nas duas lojas: sem isto o sistema já recusaria gravar na outra
	var contas struct{ Items []map[string]any }
	a.do("GET", "/v1/financeiro/contas-bancarias", nil).JSON(&contas)
	for _, c := range contas.Items {
		if c["id"] == b.conta {
			expect(t, a.do("PUT", "/v1/financeiro/contas-bancarias/"+b.conta, map[string]any{"nome": c["nome"], "loja_ids": []string{matriz, filial}}), 200)
		}
	}
	l := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": "senha-forte-123"})
	expect(t, l, 200)
	r = h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": l.M()["refresh_token"], "loja_id": filial})
	expect(t, r, 200)
	naFilial := &client{h: h, token: r.M()["access_token"].(string)}
	lancs := func() int { return contar(t, h, `SELECT count(*) FROM lancamentos WHERE tenant_id = $1`, tid) }
	const rota, chave = "/v1/financeiro/contas-a-pagar", "loja75-0001"

	corpo := b.pagar(map[string]any{"descricao": "Aluguel entre lojas", "valor": "100,00"})
	primeiro := naTela(a, matriz, "POST", rota, corpo, chave)
	expect(t, primeiro, 201)
	antes := lancs()

	r = naTela(naFilial, filial, "POST", rota, corpo, chave)
	expect(t, r, 409)
	if detalhe, _ := r.M()["detail"].(string); !strings.Contains(detalhe, "Esta operação já foi salva com a loja «") || r.M()["type"] != "/problemas/salva-em-outra-loja" {
		t.Fatalf("a recusa não diz onde foi salvo: %s", r.Body)
	}
	if lancs() != antes {
		t.Fatalf("o reenvio em outra loja gravou de novo: %d != %d", lancs(), antes)
	}
	// de volta à loja da primeira gravação, o reenvio recebe a resposta original
	r = naTela(a, matriz, "POST", rota, corpo, chave)
	expect(t, r, 201)
	if r.Header.Get("Idempotent-Replayed") != "true" || r.M()["id"] != primeiro.M()["id"] || lancs() != antes {
		t.Fatalf("repetição na loja de origem: %s", r.Body)
	}
	// outro conteúdo com a mesma chave em outra loja é outra operação, como antes
	expect(t, naTela(naFilial, filial, "POST", rota, b.pagar(map[string]any{"descricao": "Outra conta", "valor": "50,00"}), chave), 201)
	if lancs() != antes+1 {
		t.Fatalf("operação diferente não foi salva: %d != %d", lancs(), antes+1)
	}
}

// TROCA-LOJA-63B: quem perdeu o acesso à loja da primeira gravação não vê o nome dela; chave vencida não recusa; a chave de uma
// empresa não é vista por outra.
func TestIdempotenciaEntreLojasLimitesLOJA75(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Loja Oculta")
	dados := montarVendas(t, x.admin)
	const rota = "/v1/orcamentos"
	corpo := map[string]any{"cliente_id": dados.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": dados.arroz, "quantidade": "1"}}}

	operador := usuarioComLojas(t, h, x.admin, "Duas Lojas", gruposAmplos, []string{x.lojaA, x.lojaB})
	ctx := context.Background()
	p, err := h.app.IAM.Verify(ctx, operador.token)
	if err != nil {
		t.Fatal(err)
	}
	var email string
	if err := h.db.Sys.QueryRow(ctx, "SELECT email FROM users WHERE id=$1", p.UserID).Scan(&email); err != nil {
		t.Fatal(err)
	}
	expect(t, naTela(operador, p.LojaID.String(), "POST", rota, corpo, "oculta-0001"), 201)
	outra := x.lojaB
	if p.LojaID.String() == x.lojaB {
		outra = x.lojaA
	}
	if _, err := h.db.Sys.Exec(ctx, "DELETE FROM user_lojas WHERE user_id=$1 AND loja_id=$2", p.UserID, p.LojaID); err != nil {
		t.Fatal(err)
	}
	r := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": "senha-do-grupo-123", "loja_id": outra})
	expect(t, r, 200)
	r = naTela(&client{h: h, token: r.M()["access_token"].(string)}, outra, "POST", rota, corpo, "oculta-0001")
	expect(t, r, 409)
	if detalhe, _ := r.M()["detail"].(string); !strings.Contains(detalhe, "com outra loja selecionada") || strings.Contains(detalhe, "«") {
		t.Fatalf("a recusa mostrou a loja a quem não tem acesso: %s", r.Body)
	}

	// chave vencida: é uma operação nova
	expect(t, naTela(x.admin, x.lojaA, "POST", rota, corpo, "vencida-0001"), 201)
	if _, err := h.db.Sys.Exec(ctx, "UPDATE chaves_idempotencia SET expira_em = now() - interval '1 minute' WHERE chave = 'vencida-0001'"); err != nil {
		t.Fatal(err)
	}
	expect(t, naTela(x.adminB, x.lojaB, "POST", rota, corpo, "vencida-0001"), 201)

	// outra empresa com a mesma chave: nada é visto nem bloqueado
	y := novoCenarioLojas(t, h, "Loja Vizinha")
	outros := montarVendas(t, y.admin)
	expect(t, naTela(x.admin, x.lojaA, "POST", rota, corpo, "duas-empresas"), 201)
	expect(t, naTela(y.admin, y.lojaA, "POST", rota, map[string]any{"cliente_id": outros.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": outros.arroz, "quantidade": "1"}}}, "duas-empresas"), 201)
}

// TROCA-LOJA-63B: dois envios ao mesmo tempo, um de cada loja, gravam uma vez só.
func TestIdempotenciaEntreLojasSimultaneaLOJA75(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Loja Simultânea")
	dados := montarVendas(t, x.admin)
	corpo := map[string]any{"cliente_id": dados.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": dados.arroz, "quantidade": "1"}}}
	for i := range 8 {
		chave := fmt.Sprintf("simultanea-%02d", i)
		var wg sync.WaitGroup
		var status [2]int
		for n, c := range []struct {
			c    *client
			loja string
		}{{x.admin, x.lojaA}, {x.adminB, x.lojaB}} {
			wg.Go(func() { status[n] = naTela(c.c, c.loja, "POST", "/v1/orcamentos", corpo, chave).Status })
		}
		wg.Wait()
		if !(status == [2]int{201, 409} || status == [2]int{409, 201}) {
			t.Fatalf("envio %d: esperava um 201 e um 409, veio %v", i, status)
		}
	}
}
