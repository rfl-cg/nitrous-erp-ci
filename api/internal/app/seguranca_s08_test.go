package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/xuri/excelize/v2"

	"nitrous/api/internal/estoque"
	"nitrous/api/internal/mcpserver"
	"nitrous/api/internal/painel"
	"nitrous/api/internal/platform/authctx"
)

// S-08: custo, lucro e margem só com relatorios.custos.ver (Rafael, 16/11/2026). Única exceção: o cadastro do item
// (leitura e gravação) também mostra o custo a quem tem itens.produtos.editar. Em vendas e orçamentos vale o mecanismo
// do OE-03 (vendas/margem.go): para quem não tem a permissão os campos de custo vêm vazios e custo_visivel vem falso.
// Vale para a linha da venda (item para venda), para o documento (HTTP e MCP) e para as respostas de gravação.

// campoCustoVazio percorre o JSON e falha se algum campo derivado do custo vier preenchido.
func campoCustoVazio(t *testing.T, onde string, corpo []byte) {
	t.Helper()
	var v any
	if err := json.Unmarshal(corpo, &v); err != nil {
		t.Fatalf("%s: JSON inválido: %v", onde, err)
	}
	var andar func(any)
	andar = func(n any) {
		switch x := n.(type) {
		case map[string]any:
			for k, val := range x {
				switch k {
				case "custo", "custo_unit", "custo_total", "lucro", "margem_pct":
					if s, ok := val.(string); ok && s != "" {
						t.Fatalf("%s: campo %s vazou: %q", onde, k, s)
					}
				case "abaixo_custo", "custo_visivel":
					if b, ok := val.(bool); ok && b {
						t.Fatalf("%s: campo %s vazou", onde, k)
					}
				}
				andar(val)
			}
		case []any:
			for _, e := range x {
				andar(e)
			}
		}
	}
	andar(v)
}
func TestS08CustoDoItemSoComPermissao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Custo Item S08")
	x := montarVendas(t, c)
	var lojas []map[string]any
	c.do("GET", "/v1/lojas", nil).JSON(&lojas)
	loja := lojas[0]["id"].(string)

	novoUsuario := func(nome, email string, perms []string) *client {
		r := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Grupo " + nome, "permissoes": perms})
		expect(t, r, 201)
		expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": nome, "email": email, "lojas": []string{loja},
			"acesso": map[string]any{"permitir": true, "grupo_id": r.M()["id"], "senha": "senha-forte-123"}}), 201)
		return login(t, h, email, "senha-forte-123")
	}
	base := []string{"vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.orcamentos.editar", "vendas.vendas.ver", "vendas.vendas.criar", "vendas.vendas.editar"}
	vendedor := novoUsuario("Vendedor", "vendedor@s08.nitrous.test", base)
	gerente := novoUsuario("Gerente", "gerente@s08.nitrous.test", append([]string{"relatorios.custos.ver"}, base...))
	editor := novoUsuario("Editor", "editor@s08.nitrous.test", append([]string{"itens.produtos.editar"}, base...))

	corpo := map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}}}

	// dono (tem a permissão): continua vendo tudo
	r := c.do("GET", "/v1/vendas/item/"+x.arroz, nil)
	expect(t, r, 200)
	if r.M()["custo"] != "12.00" {
		t.Fatalf("dono: custo do item para venda = %v", r.M()["custo"])
	}
	r = c.do("POST", "/v1/orcamentos", corpo)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if r.M()["custo_total"] != "24.00" {
		t.Fatalf("dono: custo_total na criação = %v", r.M()["custo_total"])
	}

	r = c.do("POST", "/v1/vendas", corpo)
	expect(t, r, 201)
	vendaID := r.M()["id"].(string)
	documentos := map[string]string{"orcamentos": id, "vendas": vendaID}
	for nome, usuario := range map[string]*client{"gerente": gerente} {
		r = usuario.do("GET", "/v1/vendas/item/"+x.arroz, nil)
		expect(t, r, 200)
		if r.M()["custo"] != "12.00" {
			t.Fatalf("%s: custo = %v", nome, r.M()["custo"])
		}
		for recurso, docID := range documentos {
			r = usuario.do("GET", "/v1/"+recurso+"/"+docID, nil)
			expect(t, r, 200)
			if r.M()["custo_total"] != "24.00" || r.M()["itens"].([]any)[0].(map[string]any)["custo_unit"] != "12.00" {
				t.Fatalf("%s: %s sem custo: %s", nome, recurso, r.Body)
			}
		}
	}

	// vendedor e editor de produtos (sem relatorios.custos.ver): custo, lucro e margem vêm vazios nas vendas
	for nome, usuario := range map[string]*client{"vendedor": vendedor, "editor": editor} {
		r = usuario.do("GET", "/v1/vendas/item/"+x.arroz, nil)
		expect(t, r, 200)
		campoCustoVazio(t, nome+": item para venda", r.Body)
		if r.M()["estoque"] == nil || r.M()["precos"] == nil {
			t.Fatalf("o resto do item para venda tem que continuar: %s", r.Body)
		}
		semCusto := func(onde string, r resp) {
			t.Helper()
			expect(t, r, 200)
			campoCustoVazio(t, nome+": "+onde, r.Body)
		}
		r = usuario.do("GET", "/v1/orcamentos/"+id, nil)
		semCusto("ver orçamento", r)
		semCusto("ver venda", usuario.do("GET", "/v1/vendas/"+vendaID, nil))
		r = usuario.do("PUT", "/v1/orcamentos/"+id, corpo)
		semCusto("atualizar orçamento", r)
		r = usuario.do("POST", "/v1/orcamentos/"+id+"/copia", nil)
		if r.Status != 201 {
			t.Fatalf("copiar: %d %s", r.Status, r.Body)
		}
		campoCustoVazio(t, nome+": copiar", r.Body)
		r = usuario.do("POST", "/v1/orcamentos", corpo)
		expect(t, r, 201)
		campoCustoVazio(t, nome+": criar", r.Body)
	}

	// a omissão não pode mudar o que foi gravado: o custo do banco continua o do cadastro
	var custo string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT custo_unit::text FROM pedido_itens WHERE pedido_id = $1`, id).Scan(&custo); err != nil || !strings.HasPrefix(custo, "12") {
		t.Fatalf("custo gravado na linha: %q %v", custo, err)
	}

	// as chaves de API (mcp:read e mcp:write) não carregam relatorios.custos.ver: o MCP não mostra custo, mesmo com escrita.
	for _, escrita := range []bool{false, true} {
		t.Run(fmt.Sprintf("mcp escrita=%t", escrita), func(t *testing.T) {
			escopos := []string{"mcp:read"}
			if escrita {
				escopos = append(escopos, "mcp:write")
			}
			s := h.sessaoMCP(t, c, escopos...)
			for ferramenta, docID := range map[string]string{"ver_orcamento": id, "ver_venda": vendaID} {
				res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: ferramenta, Arguments: map[string]any{"id": docID}})
				if err != nil {
					t.Fatal(err)
				}
				txt := textoMCP(res)
				if res.IsError || !strings.Contains(txt, `"quantidade"`) {
					t.Fatalf("%s: %s", ferramenta, txt)
				}
				campoCustoVazio(t, ferramenta, []byte(txt))
			}
		})
	}
}

func TestS08CustoDasMovimentacoes(t *testing.T) {
	h := setup(t)
	dono, _ := h.empresa("Movimentos S08")
	b := carregarBase(t, dono)
	r := dono.do("POST", "/v1/produtos", produto(b, "Produto S08", map[string]any{"lojas": []map[string]string{{"loja_id": b.loja, "atual": "0"}}}))
	expect(t, r, 201)
	item := r.M()["id"].(string)
	ctx := context.Background()
	var tenant uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id FROM itens WHERE id = $1`, item).Scan(&tenant); err != nil {
		t.Fatal(err)
	}

	// Custos históricos distintos do custo atual, incluindo origens que não são vendas.
	origens := map[string]struct {
		tipo, custo string
		id          string
	}{
		"venda":         {"saida", "14.00", uuid.NewString()},
		"estorno_venda": {"entrada", "14.00", uuid.NewString()},
		"devolucao":     {"entrada", "15.00", uuid.NewString()},
		"compra":        {"entrada", "9.00", uuid.NewString()},
		"ajuste":        {"entrada", "0.00", uuid.NewString()},
		"saldo_inicial": {"entrada", "0.00", ""},
	}
	for origem, m := range origens {
		var origemID *string
		if m.id != "" {
			origemID = &m.id
		}
		_, err := h.db.Sys.Exec(ctx, `INSERT INTO estoque_movimentos
			(id, tenant_id, loja_id, item_id, tipo, quantidade, saldo_apos, custo_unit, origem, origem_id)
			VALUES ($1, $2, $3, $4, $5, 2, 4, $6, $7, $8)`,
			uuid.New(), tenant, b.loja, item, m.tipo, m.custo, origem, origemID)
		if err != nil {
			t.Fatal(err)
		}
	}

	verificar := func(t *testing.T, corpo []byte, podeVer bool) {
		t.Helper()
		var d struct {
			Entradas map[string]any
			Saidas   map[string]any
			Lojas    []struct{ Itens []map[string]any }
		}
		if err := json.Unmarshal(corpo, &d); err != nil {
			t.Fatal(err)
		}
		confereCampo := func(m map[string]any, campo string, esperado any, presente bool) {
			t.Helper()
			if v, ok := m[campo]; ok != presente || (ok && v != esperado) {
				t.Fatalf("%s = %v (presente: %v), queria %v (presente: %v): %s", campo, v, ok, esperado, presente, corpo)
			}
		}
		confereCampo(d.Entradas, "quantidade", "10", true)
		confereCampo(d.Saidas, "quantidade", "2", true)
		confereCampo(d.Entradas, "valor", "76.00", podeVer)
		confereCampo(d.Saidas, "valor", "28.00", podeVer)
		if len(d.Lojas) != 1 || len(d.Lojas[0].Itens) != len(origens) {
			t.Fatalf("movimentações incompletas: %s", corpo)
		}
		totais := map[string]string{"venda": "28.00", "estorno_venda": "28.00", "devolucao": "30.00", "compra": "18.00", "ajuste": "0.00", "saldo_inicial": "0.00"}
		for _, m := range d.Lojas[0].Itens {
			origem, _ := m["origem"].(string)
			fixture, ok := origens[origem]
			if !ok {
				t.Fatalf("origem inesperada: %v", m)
			}
			confereCampo(m, "tipo", fixture.tipo, true)
			confereCampo(m, "quantidade", "2", true)
			confereCampo(m, "saldo_apos", "4", true)
			confereCampo(m, "custo_unit", fixture.custo, podeVer)
			confereCampo(m, "custo_total", totais[origem], podeVer)
			if fixture.id == "" {
				confereCampo(m, "origem_id", nil, true)
			} else {
				confereCampo(m, "origem_id", fixture.id, podeVer || origem == "compra" || origem == "ajuste")
			}
		}
	}

	perm := []string{"estoque.movimentacoes.ver"}
	for _, caso := range []struct {
		nome    string
		perms   []string
		podeVer bool
	}{
		{"estoquista", perm, false},
		{"editor", []string{"estoque.movimentacoes.ver", "itens.produtos.editar"}, false},
		{"gerente", []string{"estoque.movimentacoes.ver", "relatorios.custos.ver"}, true},
	} {
		t.Run(caso.nome, func(t *testing.T) {
			email := caso.nome + "@movimentos-s08.nitrous.test"
			g := dono.do("POST", "/v1/grupos-acesso", map[string]any{"nome": caso.nome, "permissoes": caso.perms})
			expect(t, g, 201)
			expect(t, dono.do("POST", "/v1/funcionarios", map[string]any{"nome": caso.nome, "email": email, "lojas": []string{b.loja},
				"acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-forte-123"}}), 201)
			c := login(t, h, email, "senha-forte-123")
			r := c.do("GET", "/v1/produtos/"+item+"/movimentacoes", nil)
			expect(t, r, 200)
			verificar(t, r.Body, caso.podeVer)

			// Exercita a ferramenta com um principal de usuário, pois os escopos MCP
			// disponíveis para tokens externos não incluem relatorios.custos.ver.
			srv := httptest.NewServer(mcpserver.Handler(mcpserver.Deps{
				Estoque: estoque.NewService(h.api, nil, nil, "", nil),
				Verify: func(context.Context, string) (authctx.Principal, error) {
					return authctx.Principal{TenantID: tenant, LojaID: uuid.MustParse(b.loja), Tipo: "usuario",
						UserID: uuid.New(), TodasLojas: true, Perms: caso.perms}, nil
				},
			}))
			defer srv.Close()
			cl := mcp.NewClient(&mcp.Implementation{Name: "teste", Version: "1"}, nil)
			s, err := cl.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: srv.URL,
				HTTPClient: &http.Client{Transport: bearerRT{"teste"}}, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			verificarMovimentosMCP(t, s, item, func(corpo []byte) { verificar(t, corpo, caso.podeVer) })
		})
	}

	t.Run("chave mcp:read", func(t *testing.T) {
		s := h.sessaoMCPNome(t, dono, "Movimentos S08", "mcp:read")
		verificarMovimentosMCP(t, s, item, func(corpo []byte) { verificar(t, corpo, false) })
	})
}

func verificarMovimentosMCP(t *testing.T, s *mcp.ClientSession, item string, verificar func([]byte)) {
	t.Helper()
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{
		Name: "ver_movimentacoes_produto", Arguments: map[string]any{"produto_id": item},
	})
	if err != nil {
		t.Fatal(err)
	}
	txt := textoMCP(res)
	if res.IsError {
		t.Fatalf("ver_movimentacoes_produto: %s", txt)
	}
	verificar([]byte(txt))
	corpo, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	verificar(corpo)
}

func TestS08CustosCatalogo(t *testing.T) {
	h := setup(t)
	dono, _ := h.empresa("Catálogo S08")
	b := carregarBase(t, dono)
	r := dono.do("POST", "/v1/produtos", produto(b, "Produto do catálogo", nil))
	expect(t, r, 201)
	id := r.M()["id"].(string)

	conferir := func(t *testing.T, m map[string]any, valores map[string]string, visivel bool) {
		t.Helper()
		for campo, valor := range valores {
			v, ok := m[campo]
			if ok != visivel || (ok && v != valor) {
				t.Fatalf("%s = %v (presente: %t), esperado %q (presente: %t)", campo, v, ok, valor, visivel)
			}
		}
	}

	resumo := map[string]string{"custo_final": "12.00"}
	conferirDetalhe := func(t *testing.T, m map[string]any, visivel bool) {
		t.Helper()
		conferir(t, m, map[string]string{"custo": "10.00", "custo_final": "12.00", "custo_medio": "", "despesas_acessorias": "2.00", "outras_despesas": "0.00"}, visivel)
		p := m["precos"].([]any)[0].(map[string]any)
		conferir(t, p, map[string]string{"lucro_pct": "30.00", "lucro_sugerido": "30.00", "valor_sugerido": "15.60"}, visivel)
		conferir(t, p, map[string]string{"valor": "15.60"}, true)
	}

	// o detalhe do cadastro (a tela de edição) é a única exceção: quem edita produtos também vê o custo ali;
	// lista, exportação e o resto exigem relatorios.custos.ver
	for _, caso := range []struct {
		nome, extra      string
		visivel, detalhe bool
	}{
		{"leitor", "", false, false},
		{"editor", "itens.produtos.editar", false, true},
		{"custos", "relatorios.custos.ver", true, true},
	} {
		t.Run(caso.nome, func(t *testing.T) {
			perms := []string{"itens.produtos.ver", "itens.produtos.exportar"}
			if caso.extra != "" {
				perms = append(perms, caso.extra)
			}
			email := caso.nome + "@catalogo-s08.nitrous.test"
			g := dono.do("POST", "/v1/grupos-acesso", map[string]any{"nome": caso.nome, "permissoes": perms})
			expect(t, g, 201)
			expect(t, dono.do("POST", "/v1/funcionarios", map[string]any{"nome": caso.nome, "email": email, "lojas": []string{b.loja},
				"acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-forte-123"}}), 201)
			c := login(t, h, email, "senha-forte-123")
			r := c.do("GET", "/v1/produtos/"+id, nil)
			expect(t, r, 200)
			conferirDetalhe(t, r.M(), caso.detalhe)
			r = c.do("GET", "/v1/produtos?ids="+id, nil)
			expect(t, r, 200)
			conferir(t, r.M()["items"].([]any)[0].(map[string]any), resumo, caso.visivel)

			for _, formato := range []string{"csv", "xlsx"} {
				r := c.do("GET", "/v1/produtos/exportar?ids="+id+"&formato="+formato, nil)
				expect(t, r, 200)
				conteudo := string(r.Body)
				if formato == "xlsx" {
					f, err := excelize.OpenReader(bytes.NewReader(r.Body))
					if err != nil {
						t.Fatal(err)
					}
					defer f.Close()
					rows, err := f.GetRows("Produtos")
					if err != nil {
						t.Fatal(err)
					}
					conteudo = fmt.Sprint(rows)
				}
				if strings.Contains(conteudo, "Valor de custo") != caso.visivel || strings.Contains(conteudo, "12,00") != caso.visivel || !strings.Contains(conteudo, "15,60") {
					t.Fatalf("exportação %s: %s", formato, conteudo)
				}
			}

		})
	}
	for _, escrita := range []bool{false, true} {
		t.Run(fmt.Sprintf("mcp escrita=%t", escrita), func(t *testing.T) {
			escopos := []string{"mcp:read"}
			if escrita {
				escopos = append(escopos, "mcp:write")
			}
			s := h.sessaoMCP(t, dono, escopos...)
			chamar := func(nome string, args map[string]any) map[string]any {
				t.Helper()
				res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: nome, Arguments: args})
				if err != nil {
					t.Fatal(err)
				}
				txt := textoMCP(res)
				if res.IsError {
					t.Fatalf("%s: %s", nome, txt)
				}
				var m map[string]any
				if err := json.Unmarshal([]byte(txt), &m); err != nil {
					t.Fatal(err)
				}
				return m
			}
			// mcp:write carrega itens.produtos.editar: o detalhe do cadastro mostra o custo; a busca nunca
			conferirDetalhe(t, chamar("ver_produto", map[string]any{"id": id}), escrita)
			m := chamar("buscar_produtos", map[string]any{"busca": "Produto do catálogo"})
			conferir(t, m["itens"].([]any)[0].(map[string]any), resumo, false)
		})
	}
}

func TestS08TabelaPrecoProtegeCusto(t *testing.T) {
	h := setup(t)
	dono, _ := h.empresa("Tabela de preço S08")
	b := carregarBase(t, dono)
	r := dono.do("POST", "/v1/produtos", produto(b, "Produto para tabela S08", nil))
	expect(t, r, 201)
	id := r.M()["id"].(string)

	base := []string{"itens.auxiliares.criar", "itens.auxiliares.editar", "itens.produtos.ver", "itens.produtos.exportar"}
	leitor := usuarioComLojas(t, h, dono, "Leitor", base, []string{b.loja})
	editor := usuarioComLojas(t, h, dono, "Editor", append([]string{"itens.produtos.editar"}, base...), []string{b.loja})
	gerente := usuarioComLojas(t, h, dono, "Custos", append([]string{"relatorios.custos.ver"}, base...), []string{b.loja})
	corpo := map[string]any{"nome": "Nova tabela", "lucro_pct": "0", "lojas": []string{b.loja}}

	// só relatorios.custos.ver libera custo e margem nas tabelas; editar produtos não basta
	rejeita := func() {
		t.Helper()
		for _, c := range []*client{leitor, editor} {
			r := c.do("POST", "/v1/tabelas-preco", corpo)
			expect(t, r, 403)
			if !strings.Contains(string(r.Body), "permissão para ver o custo dos itens") {
				t.Fatalf("403 sem a mensagem de custo: %s", r.Body)
			}
		}
	}
	rejeita() // Sem base explícita, o cliente antigo ainda pede markup sobre custo.
	corpo["base"] = "custo"
	rejeita()

	criar := func(c *client, base, nome, preco string) string {
		t.Helper()
		corpo["base"], corpo["nome"] = base, nome
		r := c.do("POST", "/v1/tabelas-preco", corpo)
		expect(t, r, 201)
		tabela := r.M()["id"].(string)
		conferirTabelaS08(t, r.M(), c == gerente)
		r = leitor.do("GET", "/v1/produtos?ids="+id, nil)
		expect(t, r, 200)
		item := r.M()["items"].([]any)[0].(map[string]any)
		if valor := item["precos"].(map[string]any)[tabela]; valor != preco {
			t.Fatalf("base %s: preço = %v, esperado %s", base, valor, preco)
		}
		return tabela
	}
	corpo["padrao"] = true
	criar(leitor, "valor_atual", "Nova tabela", "15.60")
	delete(corpo, "padrao")
	corpo["valor_fixo"] = "18,90"
	criar(leitor, "fixo", "Tabela fixa", "18.90")
	corpo["valor_fixo"] = "1000000"
	criar(leitor, "fixo", "Tabela fixa de alto valor", "1000000.00")
	delete(corpo, "valor_fixo")
	criar(gerente, "custo", "Tabela de custos", "12.00")
	exp := leitor.do("GET", "/v1/produtos/exportar?ids="+id+"&formato=csv", nil)
	expect(t, exp, 200)
	csv := string(exp.Body)
	if strings.Contains(csv, "Valor de custo") || !strings.Contains(csv, "Vr. Tabela de custos") || !strings.Contains(csv, "12,00") {
		t.Fatalf("a exportação deve manter o preço de venda da tabela: %s", csv)
	}
	corpo["lucro_pct"] = "27"
	tabela := criar(gerente, "custo", "Tabela com margem", "15.24")

	r = leitor.do("PUT", "/v1/tabelas-preco/"+tabela, map[string]any{"nome": "Tabela renomeada", "lojas": []string{b.loja}})
	expect(t, r, 200)
	conferirTabelaS08(t, r.M(), false)
	// quem não vê custo não altera o lucro da tabela: 403, não é ignorado em silêncio
	for _, c := range []*client{leitor, editor} {
		r = c.do("PUT", "/v1/tabelas-preco/"+tabela, map[string]any{"nome": "Tabela renomeada", "lucro_pct": "50", "lojas": []string{b.loja}})
		expect(t, r, 403)
	}
	r = gerente.do("PUT", "/v1/tabelas-preco/"+tabela, map[string]any{"nome": "Tabela renomeada", "lucro_pct": "27", "lojas": []string{b.loja}})
	expect(t, r, 200)

	for _, usuario := range []*client{leitor, editor, gerente} {
		var tabelas []map[string]any
		r := usuario.do("GET", "/v1/tabelas-preco", nil)
		expect(t, r, 200)
		r.JSON(&tabelas)
		for _, tab := range tabelas {
			conferirTabelaS08(t, tab, usuario == gerente)
			if tab["id"] == tabela && usuario == gerente && tab["lucro_pct"] != "27.00" {
				t.Fatalf("edição sem margem alterou o valor salvo: %v", tab)
			}
		}
	}

	for _, escrita := range []bool{false, true} {
		escopos := []string{"mcp:read"}
		if escrita {
			escopos = append(escopos, "mcp:write")
		}
		s := h.sessaoMCP(t, dono, escopos...)
		out := chamarS08(t, s, "opcoes_de_itens", map[string]any{})
		for _, tab := range out["tabelas_preco"].([]any) {
			conferirTabelaS08(t, tab.(map[string]any), false) // as chaves de API não carregam relatorios.custos.ver
		}
	}
}

func TestS08CustosPreparacaoEstoque(t *testing.T) {
	h := setup(t)
	dono, _ := h.empresa("Preparo estoque S08")
	b := carregarBase(t, dono)
	r := dono.do("POST", "/v1/produtos", produto(b, "Produto para estoque S08", nil))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	for _, extra := range []string{"", "itens.produtos.editar", "relatorios.custos.ver"} {
		ps := []string{"estoque.compras.criar", "estoque.ajustes.criar", "estoque.transferencias.criar"}
		if extra != "" {
			ps = append(ps, extra)
		}
		c := usuarioComLojas(t, h, dono, "Estoquista "+extra, ps, []string{b.loja})
		visivel := extra == "relatorios.custos.ver" // editar produtos não libera custo fora do cadastro do item
		conferir := func(d map[string]any, campo, valor string) {
			t.Helper()
			v, ok := d[campo]
			if ok != visivel || (ok && v != valor) {
				t.Fatalf("%s com %q: %v (presente: %t)", campo, extra, v, ok)
			}
		}
		for _, operacao := range []string{"compra", "ajuste", "transferencia"} {
			r := c.do("GET", "/v1/produtos/"+id+"/para-operacao-estoque?operacao="+operacao, nil)
			expect(t, r, 200)
			d := r.M()
			if d["id"] != id || len(d["lojas"].([]any)) != 1 {
				t.Fatalf("consulta para %s incompleta: %s", operacao, r.Body)
			}
			conferir(d, "custo", "10.00")
			conferir(d, "custo_final", "12.00")
		}
		r := c.do("GET", "/v1/produtos/para-compra?ids="+id, nil)
		expect(t, r, 200)
		conferir(r.M()["items"].([]any)[0].(map[string]any), "custo_final", "12.00")
	}
	leitor := usuarioComLojas(t, h, dono, "Leitor estoque", []string{"itens.produtos.ver", "relatorios.custos.ver"}, []string{b.loja})
	expect(t, leitor.do("GET", "/v1/produtos/"+id+"/para-operacao-estoque?operacao=compra", nil), 403)
	expect(t, leitor.do("GET", "/v1/produtos/para-compra?ids="+id, nil), 403)
}

func conferirTabelaS08(t *testing.T, tab map[string]any, visivel bool) {
	t.Helper()
	for _, campo := range []string{"lucro_pct", "media_lucro"} {
		if _, ok := tab[campo]; ok != visivel {
			t.Fatalf("%s presente: %t, esperado: %t, tabela: %v", campo, ok, visivel, tab)
		}
	}
	if _, ok := tab["base"]; ok {
		t.Fatalf("base de inicialização na resposta: %v", tab)
	}
}

func sessaoUsuarioS08(t *testing.T, deps mcpserver.Deps, tenant uuid.UUID, loja string, permissoes []string) *mcp.ClientSession {
	t.Helper()
	deps.Verify = func(context.Context, string) (authctx.Principal, error) {
		return authctx.Principal{TenantID: tenant, LojaID: uuid.MustParse(loja), Tipo: "usuario",
			UserID: uuid.New(), TodasLojas: true, Perms: permissoes}, nil
	}
	srv := httptest.NewServer(mcpserver.Handler(deps))
	t.Cleanup(srv.Close)
	cl := mcp.NewClient(&mcp.Implementation{Name: "teste", Version: "1"}, nil)
	s, err := cl.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: srv.URL,
		HTTPClient: &http.Client{Transport: bearerRT{"teste"}}, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func chamarS08(t *testing.T, s *mcp.ClientSession, nome string, args map[string]any) map[string]any {
	t.Helper()
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: nome, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	txt := textoMCP(res)
	if res.IsError {
		t.Fatalf("%s: %s", nome, txt)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(txt), &out); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(out, res.StructuredContent) {
		t.Fatalf("%s: conteúdo estruturado difere do texto", nome)
	}
	return out
}

func TestS08PainelLucroComPermissaoDeCusto(t *testing.T) {
	h := setup(t)
	x := montarPainel(t, h, "Lucro S08")
	var tenant uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), "SELECT tenant_id FROM lojas WHERE id=$1", x.lojaA).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	widgets := []any{widget("kpi_lucro", "kpi_lucro"), widget("produtos_top", "produtos_top", "metrica", "lucro")}
	corpo := map[string]any{"de": "2026-11-01", "ate": "2026-11-30", "lojas": []string{x.lojaA}, "widgets": widgets}
	dono := painelDados(t, x.admin, corpo)
	for _, tc := range []struct{ nome, extra string }{
		{"Leitor", ""}, {"Editor", "itens.produtos.editar"}, {"Gerente", "relatorios.custos.ver"},
	} {
		t.Run(tc.nome, func(t *testing.T) {
			ps := []string{"relatorios.vendas.ver", "vendas.vendas.ver", "vendas.comissoes.todos"}
			if tc.extra != "" {
				ps = append(ps, tc.extra)
			}
			pode := tc.extra == "relatorios.custos.ver" // editar produtos não libera lucro no painel
			c := usuarioComLojas(t, h, x.admin, tc.nome, ps, []string{x.lojaA})
			conferir := func(res map[string]painelRes) {
				t.Helper()
				for _, tipo := range []string{"kpi_lucro", "produtos_top"} {
					r := res[tipo]
					if !pode {
						if r.Status != "proibido" || r.Dados != nil {
							t.Fatalf("%s: %+v", tipo, r)
						}
					} else if r.Status != "ok" || !reflect.DeepEqual(r.Dados, dono[tipo].Dados) {
						t.Fatalf("%s: %+v, esperado %+v", tipo, r, dono[tipo])
					}
				}
			}
			var catalogo struct {
				Widgets []painel.PainelWidgetInfo `json:"widgets"`
			}
			r := c.do("GET", "/v1/painel/catalogo", nil)
			expect(t, r, 200)
			r.JSON(&catalogo)
			for _, def := range catalogo.Widgets {
				if def.Tipo == "kpi_lucro" && def.Liberado != pode {
					t.Fatalf("acesso no catálogo: %+v", def)
				}
			}
			conferir(painelDados(t, c, corpo))
			rel := gerarRel(t, c, "/v1/relatorios/vendas?"+periodoNov)
			temLucro := false
			for _, cartao := range rel.Cartoes {
				temLucro = temLucro || cartao["rotulo"] == "Lucro"
			}
			if temLucro != (tc.extra == "relatorios.custos.ver") {
				t.Fatalf("o relatório deve manter a própria permissão de custos: %v", rel.Cartoes)
			}
			s := sessaoUsuarioS08(t, mcpserver.Deps{Painel: h.app.Painel}, tenant, x.lojaA, ps)
			args := map[string]any{"de": corpo["de"], "ate": corpo["ate"], "lojas": corpo["lojas"], "widgets": []mcpserver.ConsultarPainelWidget{
				{Tipo: "kpi_lucro"}, {Tipo: "produtos_top", Opcoes: map[string]string{"metrica": "lucro"}},
			}}
			out := chamarS08(t, s, "consultar_painel", args)
			raw, err := json.Marshal(out["resultados"])
			if err != nil {
				t.Fatal(err)
			}
			var res map[string]painelRes
			if err := json.Unmarshal(raw, &res); err != nil {
				t.Fatal(err)
			}
			conferir(res)
		})
	}
}
