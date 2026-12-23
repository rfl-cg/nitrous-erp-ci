package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// FIN-05: «Emitir nota de serviço» das contas a receber. Recebimento de venda usa o caminho da venda; o avulso abre o
// rascunho com os dados do recebimento. Uma conta, um rascunho.
func TestNFSeDeRecebimento(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Receber")
	x := montarVendas(t, c)
	fb := montarFin(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(nil)), 200)
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(nil)), 200)
	r := c.do("POST", "/v1/servicos", map[string]any{"nome": "Manutenção mensal", "custo": "50", "valor_venda": "300,00", "lojas": []map[string]any{{"loja_id": x.b.loja}},
		"fiscal_servico": map[string]any{"codigo_tributacao": "010101", "iss": "5", "cnae": "6209100"}})
	expect(t, r, 201)
	manut := r.M()["id"].(string)
	forma := formasPorTipo(t, c)
	vendaA := func(item string, valor string) string {
		r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "situacao_id": x.sitVen["Concretizada"],
			"itens": []map[string]any{{"item_id": item, "quantidade": "1"}}, "parcelas": []map[string]any{{"vencimento": "2027-01-10", "valor": valor, "forma_id": forma["boleto"]}}})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	conta := func(venda string) string { return contasDaOrigem(t, c, "receber", "venda", venda)[0]["id"].(string) }
	url := func(id string) string { return "/v1/financeiro/contas-a-receber/" + id + "/nota-servico" }
	contarNotas := func() int {
		var l struct{ Total int }
		c.do("GET", "/v1/fiscal/nfse", nil).JSON(&l)
		return l.Total
	}

	// Venda com serviço: o rascunho é o da venda, criado uma vez só
	venda := vendaA(manut, "300,00")
	cv := conta(venda)
	r = c.do("GET", url(cv), nil)
	expect(t, r, 200)
	if r.M()["origem"] != "venda" || r.M()["nota_id"] != nil {
		t.Fatalf("antes de emitir: %s", r.Body)
	}
	r = c.do("POST", url(cv), nil)
	expect(t, r, 200)
	nota := r.M()["nota_id"].(string)
	if r.M()["origem"] != "venda" || r.M()["criada"] != true || r.M()["status"] != "aberta" {
		t.Fatalf("rascunho da venda: %s", r.Body)
	}
	r = c.do("POST", url(cv), nil)
	expect(t, r, 200)
	if r.M()["nota_id"] != nota || r.M()["criada"] != false || contarNotas() != 1 {
		t.Fatalf("segunda chamada deve devolver a mesma nota: %s", r.Body)
	}
	// é a mesma nota que a venda gera pelo caminho do Fiscal
	r = c.do("POST", "/v1/fiscal/nfse/de-venda", map[string]any{"pedido_id": venda})
	expect(t, r, 201)
	if r.M()["id"] != nota {
		t.Fatalf("a venda e o recebimento devem dividir a nota: %s", r.Body)
	}
	r = c.do("GET", url(cv), nil)
	if r.M()["nota_id"] != nota {
		t.Fatalf("Ver nota: %s", r.Body)
	}

	// Venda sem serviço: recusa clara
	cs := conta(vendaA(x.arroz, "15,60"))
	r = c.do("POST", url(cs), nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "não tem serviços") || contarNotas() != 1 {
		t.Fatalf("venda sem serviço: %s", r.Body)
	}

	// Recebimento avulso: abre com cliente, valor, descrição e competência; o serviço se escolhe na tela
	r = c.do("POST", "/v1/financeiro/contas-a-receber", fb.receber(map[string]any{"descricao": "Consultoria de novembro", "valor": "800,00", "competencia": "2026-11-05", "pessoa_id": x.cliente}))
	expect(t, r, 201)
	avulso := r.M()["id"].(string)
	r = c.do("POST", url(avulso), nil)
	expect(t, r, 200)
	if r.M()["origem"] != "avulso" || r.M()["criada"] != true || r.M()["status"] != "aberta" {
		t.Fatalf("rascunho avulso: %s", r.Body)
	}
	n2 := r.M()["nota_id"].(string)
	r = c.do("GET", "/v1/fiscal/nfse/"+n2, nil)
	expect(t, r, 200)
	if r.M()["origem"] != "manual" || r.M()["descricao"] != "Consultoria de novembro" || r.M()["totais"].(map[string]any)["servicos"] != "800.00" || !strings.HasPrefix(r.M()["competencia"].(string), "2026-11-05") {
		t.Fatalf("dados da nota avulsa: %s", r.Body)
	}
	r = c.do("POST", url(avulso), nil)
	expect(t, r, 200)
	if r.M()["nota_id"] != n2 || r.M()["criada"] != false || contarNotas() != 2 {
		t.Fatalf("avulso: segunda chamada deve devolver o mesmo rascunho: %s", r.Body)
	}
	// Rascunho excluído libera um novo rascunho (a NFS-e se exclui em lote, por POST /fiscal/nfse/excluir, desde o X-07b)
	expect(t, c.do("POST", "/v1/fiscal/nfse/excluir", map[string]any{"ids": []string{n2}}), 200)
	r = c.do("POST", url(avulso), nil)
	expect(t, r, 200)
	if r.M()["nota_id"] == n2 || r.M()["criada"] != true {
		t.Fatalf("depois de excluir o rascunho cria outro: %s", r.Body)
	}
	// Recebimento cancelado não emite
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+avulso+"/cancelar", nil), 200)
	expect(t, c.do("POST", url(avulso), nil), 422)

	// MCP: só rascunho, mesmo service
	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"})
	sess := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	res, _ := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "emitir_nfse_de_recebimento", Arguments: map[string]any{"id": cv}})
	txt := ""
	if len(res.Content) > 0 {
		txt = textoMCP(res)
	}
	if res.IsError || !strings.Contains(txt, nota) || !strings.Contains(txt, `"criada":false`) || !strings.Contains(txt, `"status":"aberta"`) {
		t.Fatalf("emitir_nfse_de_recebimento: %s", txt)
	}
}

func TestNFSeDeRecebimentoPermissoesEIsolamento(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Receber Perm")
	x := montarVendas(t, c)
	fb := montarFin(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(nil)), 200)
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(nil)), 200)
	r := c.do("POST", "/v1/financeiro/contas-a-receber", fb.receber(map[string]any{"descricao": "Serviço avulso", "pessoa_id": x.cliente}))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	url := "/v1/financeiro/contas-a-receber/" + id + "/nota-servico"

	usuario := func(nome string, perms []string) *client {
		g := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": nome, "permissoes": perms})
		expect(t, g, 201)
		email := nome + "@nitrous.test"
		expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": nome, "email": email, "lojas": []string{x.b.loja}, "acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "atendente-123"}}), 201)
		l := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": "atendente-123"})
		expect(t, l, 200)
		return &client{h: h, token: l.M()["access_token"].(string)}
	}
	soFiscal := usuario("so-fiscal", []string{"fiscal.nfse.ver", "fiscal.nfse.criar", "fiscal.nfse.emitir"})
	soFin := usuario("so-fin", []string{"financeiro.receber.ver", "fiscal.nfse.ver"})
	semCriar := usuario("sem-criar", []string{"fiscal.nfse.ver", "fiscal.nfse.emitir", "financeiro.receber.ver"})
	expect(t, soFiscal.do("POST", url, nil), 403) // falta o Financeiro
	expect(t, soFiscal.do("GET", url, nil), 403)
	expect(t, soFin.do("POST", url, nil), 403) // falta emitir NFS-e
	expect(t, soFin.do("GET", url, nil), 200)
	expect(t, semCriar.do("POST", url, nil), 403) // criar o rascunho também é do Fiscal
	ambos := usuario("ambos", []string{"fiscal.nfse.ver", "fiscal.nfse.criar", "fiscal.nfse.emitir", "financeiro.receber.ver"})
	expect(t, ambos.do("POST", url, nil), 200)

	// Isolamento: outra empresa não vê nem emite a conta da primeira
	b, _ := h.empresa("Mercado NFSe Receber B")
	montarNFSe(t, b)
	expect(t, b.do("GET", url, nil), 404)
	expect(t, b.do("POST", url, nil), 404)
	var l struct{ Total int }
	b.do("GET", "/v1/fiscal/nfse", nil).JSON(&l)
	if l.Total != 0 {
		t.Fatal("B viu a nota de serviço da A")
	}
	// FK composta: uma nota da B não pode apontar para a conta a receber da A
	ctx := context.Background()
	var tenantB, lojaB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Mercado NFSe Receber B'`).Scan(&tenantB)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM lojas WHERE tenant_id = $1`, tenantB).Scan(&lojaB)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO notas_servico (id, tenant_id, loja_id, numero, token, lancamento_id) VALUES (gen_random_uuid(), $1, $2, 96, 'tok-iso-rec1', $3)`, tenantB, lojaB, id)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta do lançamento deveria barrar: %v", err)
	}
	// Uma conta, uma nota ativa: o índice barra a segunda
	var tenantA, lojaA string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Mercado NFSe Receber Perm'`).Scan(&tenantA)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM lojas WHERE tenant_id = $1`, tenantA).Scan(&lojaA)
	_, err = h.db.Sys.Exec(ctx, `INSERT INTO notas_servico (id, tenant_id, loja_id, numero, token, lancamento_id) VALUES (gen_random_uuid(), $1, $2, 95, 'tok-dup-rec1', $3)`, tenantA, lojaA, id)
	if err == nil || !strings.Contains(err.Error(), "notas_servico_lancamento_ativa_uq") {
		t.Fatalf("índice de nota ativa por conta deveria barrar: %v", err)
	}
}
