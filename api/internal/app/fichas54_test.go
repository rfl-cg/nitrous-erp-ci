package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
	"nitrous/api/internal/notificacoes"
)

// fichas-54: os filtros por cadastro das listas (abas «Transações»), a lista de funcionários e a menção com @.

func TestFichasFiltroPorCadastro(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fichas Transacoes")
	x := montarVendas(t, c)
	transp := novaPessoa(t, c, "transportadoras", map[string]any{"tipo_pessoa": "PF", "nome": "Transporte Rápido"})
	outra := novaPessoa(t, c, "transportadoras", map[string]any{"tipo_pessoa": "PF", "nome": "Outra Transportadora"})
	expect(t, c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "transportadora_id": transp,
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}), 201)
	forn := novaPessoa(t, c, "fornecedores", map[string]any{"tipo_pessoa": "PF", "nome": "Fornecedor das Fichas"})
	expect(t, c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-05", "transportadora_id": transp,
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2", "custo_unit": "5,00"}}}), 201)

	total := func(url string) int {
		t.Helper()
		var pg struct{ Total int }
		r := c.do("GET", url, nil)
		expect(t, r, 200)
		r.JSON(&pg)
		return pg.Total
	}
	for _, rota := range []string{"/v1/orcamentos", "/v1/compras-produtos"} {
		if n := total(rota + "?transportadora_id=" + transp); n != 1 {
			t.Errorf("%s da transportadora: %d", rota, n)
		}
		if n := total(rota + "?transportadora_id=" + outra); n != 0 {
			t.Errorf("%s de outra transportadora: %d", rota, n)
		}
	}
	venda := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "situacao_id": x.sitVen["Concretizada"],
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, venda, 201)
	expect(t, c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": venda.M()["id"], "tipo": "devolucao", "destino": "estorno",
		"itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}}), 201)
	if n := total("/v1/devolucoes?cliente_id=" + x.cliente); n != 1 {
		t.Errorf("devoluções do cliente: %d", n)
	}
	if n := total("/v1/devolucoes?cliente_id=" + uuid.NewString()); n != 0 {
		t.Errorf("devoluções de outro cliente: %d", n)
	}
}

// As abas «Transações» das notas: cada filtro acha o registro do próprio cadastro, e nada no de outro.
func TestFichasFiltroPorCadastroNasNotas(t *testing.T) {
	f := &destinatarioFalso{}
	h, c, x := cenarioEmissao(t, "Fichas Notas", func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }, false)
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(nil)), 200)
	dest := map[string]any{"pessoa_id": x.cliente}
	expect(t, c.do("POST", "/v1/fiscal/nfe", notaBody(x, "Venda de mercadoria", dest, "1", "20,00")), 201)
	expect(t, c.do("POST", "/v1/fiscal/nfce", notaBody(x, "Venda balcão", dest, "1", "20,00")), 201)
	expect(t, c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, nil)), 201)

	total := func(url string) int {
		t.Helper()
		var pg struct{ Total int }
		r := c.do("GET", url, nil)
		expect(t, r, 200)
		r.JSON(&pg)
		return pg.Total
	}
	for _, url := range []string{"/v1/fiscal/nfe?cliente_id=", "/v1/fiscal/nfce?cliente_id=", "/v1/fiscal/nfse?cliente_id="} {
		if n := total(url + x.cliente); n != 1 {
			t.Errorf("%s do cliente: %d", url, n)
		}
		if n := total(url + uuid.NewString()); n != 0 {
			t.Errorf("%s de outro: %d", url, n)
		}
	}

	// a SEFAZ entrega o resumo sem fornecedor_id; o fornecedor cadastrado depois o encontra pelo CNPJ
	expect(t, c.do("POST", "/v1/fiscal/notas-compras/consultar-sefaz", nil), 200)
	forn := novaPessoa(t, c, "fornecedores", map[string]any{"tipo_pessoa": "PJ", "nome": "Fornecedor teste", "documento": "22333444000181"})
	outro := novaPessoa(t, c, "fornecedores", map[string]any{"tipo_pessoa": "PJ", "nome": "Outro Fornecedor", "documento": "11222333000181"})
	semDoc := novaPessoa(t, c, "fornecedores", map[string]any{"tipo_pessoa": "PF", "nome": "Fornecedor sem documento"})
	if n := total("/v1/fiscal/notas-compras?fornecedor_id=" + forn); n != 1 {
		t.Errorf("notas de compras do fornecedor: %d", n)
	}
	for _, id := range []string{outro, semDoc} {
		if n := total("/v1/fiscal/notas-compras?fornecedor_id=" + id); n != 0 {
			t.Errorf("notas de compras de outro fornecedor: %d", n)
		}
	}
	// dois cadastros com o mesmo CNPJ: a nota sem fornecedor_id aparece num só, o que a entrada do XML usaria
	h.sysExec(t, `UPDATE tenant_config SET bloquear_documento_repetido = false WHERE tenant_id = (SELECT tenant_id FROM pessoas WHERE id = $1)`, forn)
	repetido := novaPessoa(t, c, "fornecedores", map[string]any{"tipo_pessoa": "PJ", "nome": "Fornecedor repetido", "documento": "22333444000181"})
	if a, b := total("/v1/fiscal/notas-compras?fornecedor_id="+forn), total("/v1/fiscal/notas-compras?fornecedor_id="+repetido); a != 1 || b != 0 {
		t.Errorf("documento repetido: %d no primeiro, %d no repetido", a, b)
	}
}

func TestFichasListaDeFuncionarios(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fichas Equipe")
	b := carregarBase(t, c)
	campo := c.do("POST", "/v1/campos-extras", map[string]any{"entidade": "funcionario", "nome": "Uniforme", "tipo": "texto"})
	expect(t, campo, 201)
	campoID := campo.M()["id"].(string)
	g := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Balconistas", "permissoes": []string{"agenda.ver"}})
	expect(t, g, 201)
	grupo := g.M()["id"].(string)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Funcionária do Centro", "email": "centro@nitrous.test", "lojas": []string{b.loja},
		"endereco": map[string]any{"bairro": "Centro Velho"}, "campos_extras": map[string]any{campoID: "M"},
		"acesso": map[string]any{"permitir": true, "grupo_id": grupo, "senha": "senha-forte-123"}}), 201)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Funcionário da Praia", "lojas": []string{b.loja},
		"endereco": map[string]any{"bairro": "Praia"}, "acesso": map[string]any{"permitir": false}}), 201)

	for _, url := range []string{"/v1/funcionarios?bairro=centro", "/v1/funcionarios?grupo_id=" + grupo} {
		var pg struct {
			Total int
			Items []map[string]any
		}
		c.do("GET", url, nil).JSON(&pg)
		if pg.Total != 1 {
			t.Fatalf("%s: %d %v", url, pg.Total, pg.Items)
		}
		f := pg.Items[0]
		if f["grupo"] != "Balconistas" || f["bairro"] != "Centro Velho" || f["campos_extras"].(map[string]any)[campoID] != "M" {
			t.Errorf("%s: %v", url, f)
		}
	}
}

func TestFichasMencaoAvisaSoQuemAbreORegistro(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fichas Mencao")
	x := montarVendas(t, c)
	fin := montarFin(t, c)
	idDe := func(email string) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM users WHERE email = $1`, email).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	vende, _ := usuarioComPerms(t, h, c, "Vendedora Citada", "citada.vende@nitrous.test", []string{"vendas.orcamentos.ver"})
	semAcesso, _ := usuarioComPerms(t, h, c, "Sem Acesso", "citada.sem@nitrous.test", []string{"agenda.ver"})
	_, _ = usuarioComPerms(t, h, c, "Financeira Citada", "citada.fin@nitrous.test", []string{"financeiro.receber.ver"})
	vendeID, semID, finID := idDe("citada.vende@nitrous.test"), idDe("citada.sem@nitrous.test"), idDe("citada.fin@nitrous.test")

	r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	orc := r.M()["id"].(string)
	r = c.do("POST", "/v1/financeiro/contas-a-receber", fin.receber(nil))
	expect(t, r, 201)
	conta := r.M()["id"].(string)

	mencionaveis := func(cl *client, entidade, id string) map[string]bool {
		t.Helper()
		var l []struct{ ID, Nome string }
		r := cl.do("GET", "/v1/anotacoes/mencionaveis?entidade="+entidade+"&id="+id, nil)
		expect(t, r, 200)
		r.JSON(&l)
		out := map[string]bool{}
		for _, p := range l {
			out[p.ID] = true
		}
		return out
	}
	if m := mencionaveis(c, "pedido", orc); !m[vendeID.String()] || m[semID.String()] || m[finID.String()] || len(m) != 1 {
		t.Fatalf("mencionáveis do orçamento: %v", m)
	}
	if m := mencionaveis(c, "lancamento", conta); !m[finID.String()] || m[vendeID.String()] || m[semID.String()] || len(m) != 1 {
		t.Fatalf("mencionáveis da conta: %v", m)
	}
	expect(t, semAcesso.do("GET", "/v1/anotacoes/mencionaveis?entidade=pedido&id="+orc, nil), 403)
	expect(t, vende.do("GET", "/v1/anotacoes/mencionaveis?entidade=lancamento&id="+conta, nil), 403)

	// Com os modos de acesso em camadas ligados, quem recebe a permissão só por um grupo adicional continua na lista, e quem não a
	// recebe de camada nenhuma continua de fora.
	var tenant, grupo uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id, grupo_id FROM users WHERE id = $1`, vendeID).Scan(&tenant, &grupo); err != nil {
		t.Fatal(err)
	}
	h.sysExec(t, `INSERT INTO usuario_grupos (tenant_id, usuario_id, grupo_id) VALUES ($1, $2, $3)`, tenant, semID, grupo)
	h.sysExec(t, `UPDATE acesso_config SET modo = '{"*":"ativo"}'::jsonb WHERE tenant_id = $1`, tenant)
	if m := mencionaveis(c, "pedido", orc); !m[vendeID.String()] || !m[semID.String()] || m[finID.String()] || len(m) != 2 {
		t.Fatalf("mencionáveis com camadas: %v", m)
	}
	h.sysExec(t, `UPDATE acesso_config SET modo = '{}'::jsonb WHERE tenant_id = $1`, tenant)
	h.sysExec(t, `DELETE FROM usuario_grupos WHERE usuario_id = $1`, semID)

	sinos := func(u uuid.UUID) int {
		return contar(t, h, `SELECT count(*) FROM notificacoes WHERE user_id = $1 AND aviso = $2`, u, notificacoes.Mencao)
	}
	citados := []string{vendeID.String(), vendeID.String(), semID.String(), finID.String(), uuid.NewString()}
	expect(t, c.do("POST", "/v1/orcamentos/"+orc+"/anotacoes", map[string]any{"texto": "Veja o desconto, @Vendedora Citada", "mencoes": citados}), 201)
	if a, b, f := sinos(vendeID), sinos(semID), sinos(finID); a != 1 || b != 0 || f != 0 {
		t.Fatalf("avisos do orçamento: %d %d %d", a, b, f)
	}
	var pg struct{ Items []map[string]any }
	vende.do("GET", "/v1/notificacoes", nil).JSON(&pg)
	if len(pg.Items) != 1 || pg.Items[0]["link"] != "/orcamentos/"+orc || !strings.Contains(pg.Items[0]["texto"].(string), "Veja o desconto") {
		t.Fatalf("sino de quem foi citada: %v", pg.Items)
	}
	res, _ := h.sessaoMCP(t, c, "mcp:read").CallTool(context.Background(), &mcp.CallToolParams{Name: "pessoas_para_mencionar", Arguments: map[string]any{"entidade": "pedido", "id": orc}})
	if res.IsError || !strings.Contains(textoMCP(res), vendeID.String()) || strings.Contains(textoMCP(res), semID.String()) {
		t.Fatalf("pessoas_para_mencionar: %s", textoMCP(res))
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+conta+"/anotacoes", map[string]any{"texto": "Cobrar na sexta", "mencoes": citados}), 201)
	if a, b, f := sinos(vendeID), sinos(semID), sinos(finID); a != 1 || b != 0 || f != 1 {
		t.Fatalf("avisos da conta: %d %d %d", a, b, f)
	}
}

// Anexo de funcionário vai até 10 MB (decisão 13); a foto e os anexos dos outros cadastros continuam em 5 MB.
func TestFichasAnexoDeFuncionarioAte10MB(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fichas Anexos")
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Funcionária dos Anexos", "lojas": []string{b.loja}, "acesso": map[string]any{"permitir": false}})
	expect(t, r, 201)
	func10 := r.M()["id"].(string)
	cliente := novaPessoa(t, c, "clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente dos Anexos"})
	png := func(n int) []byte { return append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, n-8)...) }

	url := "/v1/anexos?entidade=funcionario&entidade_id=" + func10
	enviado := c.upload(url, "contrato.png", png(8<<20))
	expect(t, enviado, 201)
	baixado := c.do("GET", "/v1/anexos/"+enviado.M()["id"].(string), nil)
	expect(t, baixado, 200)
	if len(baixado.Body) != 8<<20 {
		t.Errorf("anexo baixado com %d bytes", len(baixado.Body))
	}
	grande := c.upload(url, "grande.png", png(10<<20+1))
	expect(t, grande, 422)
	if !strings.Contains(string(grande.Body), "10 MB") {
		t.Errorf("limite do funcionário: %s", grande.Body)
	}
	expect(t, c.upload("/v1/anexos?entidade=cliente&entidade_id="+cliente, "grande.png", png(5<<20+1)), 422)
	expect(t, c.upload("/v1/funcionarios/"+func10+"/foto", "foto.png", png(5<<20+1)), 422)
}
