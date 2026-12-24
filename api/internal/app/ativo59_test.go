package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// CT-10: linha da compra marcada como ativo imobilizado. Como o uso e consumo, é um serviço genérico: vale no financeiro e não
// entra no estoque; na EFD não dá crédito direto de ICMS nem de PIS/Cofins.

func servicoAtivo(t *testing.T, c *client) string {
	t.Helper()
	r := c.do("POST", "/v1/servicos/ativo-imobilizado", nil)
	expect(t, r, 200)
	if r.M()["tipo"] != "servico" || r.M()["nome"] != "Ativo imobilizado" {
		t.Fatalf("serviço de ativo imobilizado: %s", r.Body)
	}
	return r.M()["id"].(string)
}

func TestCompraAtivoImobilizado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Ativo")
	b := carregarBase(t, c)
	forn := fornecedor(t, c, "04221987000125", "Máquinas Sul")
	rp := c.do("POST", "/v1/produtos", produto(b, "Arroz", nil))
	expect(t, rp, 201)
	prod := rp.M()["id"].(string)
	at := servicoAtivo(t, c)
	if outra := servicoAtivo(t, c); outra != at {
		t.Fatalf("o serviço é um só: %s e %s", at, outra)
	}
	ru := c.do("POST", "/v1/servicos/uso-consumo", nil)
	expect(t, ru, 200)
	uc := ru.M()["id"].(string)

	compra := map[string]any{"fornecedor_id": forn, "data_emissao": "2026-03-06", "itens": []map[string]any{
		{"item_id": prod, "quantidade": "4", "custo_unit": "20"},
		{"item_id": at, "quantidade": "1", "custo_unit": "1000", "ativo_imobilizado": true, "detalhes": "Balcão refrigerado"},
	}}
	r := c.do("POST", "/v1/compras-produtos", compra)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	linha := r.M()["itens"].([]any)[1].(map[string]any)
	if r.M()["total"] != "1080.00" || linha["ativo_imobilizado"] != true || linha["uso_consumo"] != false || linha["tipo"] != "servico" {
		t.Fatalf("compra: %s", r.Body)
	}
	if primeira := r.M()["itens"].([]any)[0].(map[string]any); primeira["ativo_imobilizado"] != nil {
		t.Fatalf("linha sem a marca não ganha campo novo: %v", primeira)
	}
	// estoque: só o arroz entra; a conta a pagar leva tudo
	if s := saldo(t, c, b.loja, prod); s != "12" {
		t.Fatalf("estoque do produto: %s", s)
	}
	if cs := custosDaCompra(t, h, id); len(cs) != 1 {
		t.Fatalf("movimentos de estoque: %v", cs)
	}
	if cs := contasDaOrigem(t, c, "pagar", "compra", id); len(cs) != 1 || cs[0]["valor"] != "1080.00" {
		t.Fatalf("contas a pagar: %v", cs)
	}
	r = c.do("GET", "/v1/compras-produtos/"+id, nil)
	expect(t, r, 200)
	if r.M()["itens"].([]any)[1].(map[string]any)["ativo_imobilizado"] != true {
		t.Fatalf("reabrir: %s", r.Body)
	}

	// uma marca ou a outra, e só no serviço dela
	for nome, l := range map[string]map[string]any{
		"as duas marcas":          {"item_id": at, "uso_consumo": true, "ativo_imobilizado": true},
		"serviço da outra marca":  {"item_id": uc, "ativo_imobilizado": true},
		"uso no serviço do ativo": {"item_id": at, "uso_consumo": true},
		"produto marcado":         {"item_id": prod, "ativo_imobilizado": true},
	} {
		l["quantidade"], l["custo_unit"] = "1", "10"
		if r := c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": "2026-03-06", "itens": []map[string]any{l}}); r.Status != 422 {
			t.Errorf("%s: %d %s", nome, r.Status, r.Body)
		}
	}

	// aprovação: trocar a marca muda o item, e o item faz parte do conteúdo preso (como no uso e consumo)
	impressao := func(linha map[string]any) string {
		t.Helper()
		linha["quantidade"], linha["custo_unit"] = "4", "20"
		r := c.do("PUT", "/v1/compras-produtos/"+id, map[string]any{"fornecedor_id": forn, "data_emissao": "2026-03-06", "itens": []map[string]any{linha,
			{"item_id": at, "quantidade": "1", "custo_unit": "1000", "ativo_imobilizado": true}}})
		expect(t, r, 200)
		var h1 string
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT encode(app_hash_documento('compra', $1), 'hex')`, id).Scan(&h1); err != nil {
			t.Fatal(err)
		}
		return h1
	}
	revenda := impressao(map[string]any{"item_id": prod})
	uso := impressao(map[string]any{"item_id": uc, "uso_consumo": true})
	ativo := impressao(map[string]any{"item_id": at, "ativo_imobilizado": true})
	if revenda == uso || revenda == ativo || uso == ativo {
		t.Errorf("a troca de marca não mudou a impressão: %s %s %s", revenda, uso, ativo)
	}

	// permissão: quem não importa nem lança compra não pede o serviço genérico
	sem, _ := usuarioNoGrupo(t, h, c, "Leitor", []string{"estoque.compras.ver", "itens.produtos.ver"})
	expect(t, sem.do("POST", "/v1/servicos/ativo-imobilizado", nil), 403)

	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "servico_ativo_imobilizado", Arguments: map[string]any{}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), at) {
		t.Fatalf("servico_ativo_imobilizado: %v %+v", err, res)
	}
}

// Na EFD ICMS/IPI a linha do ativo sai com CFOP 1551, CST x90 e sem ICMS (FAQ 11.1.9.1: o crédito vai pelo bloco G, 1/48 ao
// mês); na EFD Contribuições, sem crédito no C170 (CST 98; o crédito, se houver, é de F120 ou F130).
func TestSPEDAtivoImobilizado(t *testing.T) {
	e := abrir58(t, "Contab Ativo", "ativo59")
	semearSPED(t, e.h, e.tenant, e.x.b.loja, "2026-03", "10063021")
	const cnpjForn = "45723174000110"
	e.sql(t, `UPDATE notas_compras SET fornecedor_documento = $2, xml = replace(replace(xml, '44555666000100', $2), '<infNFe>', '<infNFe Id="NFe' || chave || '" versao="4.00">') WHERE tenant_id = $1 AND numero = '77'`, e.tenant, cnpjForn)
	var chave, nota string
	if err := e.h.db.Sys.QueryRow(context.Background(), `SELECT chave, xml FROM notas_compras WHERE tenant_id = $1 AND numero = '77'`, e.tenant).Scan(&chave, &nota); err != nil {
		t.Fatal(err)
	}
	antes := e.gerar(t)
	if !strings.Contains(antes, "|C190|000|1102|18,00|100,00|100,00|18,00|") {
		t.Fatalf("antes de marcar: %s", antes)
	}

	at := servicoAtivo(t, e.c)
	forn := e.c.do("POST", "/v1/fornecedores", map[string]any{"tipo_pessoa": "PJ", "nome": "Fornecedor SPED", "documento": cnpjForn})
	expect(t, forn, 201)
	lido := e.c.upload("/v1/compras/xml", "nota.xml", []byte(nota))
	expect(t, lido, 200)
	expect(t, e.c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn.M()["id"], "data_emissao": "2026-03-06", "nfe_chave": chave,
		"comprovante_xml": lido.M()["comprovante_xml"],
		"itens":           []map[string]any{{"item_id": at, "quantidade": "5", "custo_unit": "20", "n_item_xml": 1, "ativo_imobilizado": true, "detalhes": "Balcão"}}}), 201)

	const contrib = "/v1/contador/sped/contribuicoes/checar"
	confere := func(caso string) {
		t.Helper()
		arq := e.gerar(t)
		if !strings.Contains(arq, "|C190|090|1551|0,00|100,00|0,00|0,00|") {
			t.Errorf("%s: C190 do ativo:\n%s", caso, arq)
		}
		itens := 0
		for _, c := range registros58(arq, "C170") {
			if c[11] != "1551" {
				continue
			}
			itens++
			if c[10] != "090" || c[13] != "0,00" || c[15] != "0,00" || c[7] != "100,00" {
				t.Errorf("%s: C170 do ativo: %v", caso, c)
			}
			if tipo := registros58(arq, "0200"); !strings.Contains(arq, "|0200|"+c[3]+"|") || !temTipo(tipo, c[3], "08") {
				t.Errorf("%s: 0200 com TIPO_ITEM 08: %v", caso, tipo)
			}
		}
		if itens != 1 {
			t.Errorf("%s: itens do ativo no C170: %d", caso, itens)
		}
		if x := registros58(arq, "E110"); len(x) != 1 || x[0][6] != "0,00" {
			t.Errorf("%s: créditos do E110: %v", caso, x)
		}
		g, texto := e.pendencia(t, "/v1/contador/sped/checar", "ativo_ciap", "")
		if g != "aviso" || !strings.Contains(texto, "1 linha") || !strings.Contains(texto, "R$ 18,00") || !strings.Contains(texto, "1/48") {
			t.Errorf("%s: aviso do CIAP: %q %s", caso, g, texto)
		}
		for _, cod := range []string{"ciap", "uso_consumo_sem_credito", "uso_consumo_sem_item"} {
			if g, texto := e.pendencia(t, "/v1/contador/sped/checar", cod, ""); g != "" {
				t.Errorf("%s: aviso que não é do ativo: %s %s", caso, cod, texto)
			}
		}
		r := e.ce.do("POST", contrib, map[string]any{"competencia": "2026-03"})
		expect(t, r, 200)
		var f130 string
		for _, p := range r.M()["pendencias"].([]any) {
			if m := p.(map[string]any); m["codigo"] == "ativo_f120_f130" {
				f130 = m["gravidade"].(string) + " " + m["texto"].(string)
			}
		}
		if !strings.HasPrefix(f130, "aviso ") || !strings.Contains(f130, "1 linha") || !strings.Contains(f130, "F130") {
			t.Errorf("%s: aviso das contribuições: %q %s", caso, f130, r.Body)
		}
		if c := r.M()["resumo"].(map[string]any)["pis_credito"]; c != "0.00" {
			t.Errorf("%s: crédito de PIS do ativo: %v", caso, c)
		}
	}
	confere("ligada ao item da NF-e")
	// compra sem o XML anexado: a linha não sabe o item, mas toda a compra é do ativo, então a nota inteira também
	e.sql(t, `UPDATE compra_itens SET n_item_xml = NULL WHERE tenant_id = $1 AND ativo_imobilizado`, e.tenant)
	confere("sem a ligação ao item")
}

func temTipo(linhas [][]string, cod, tipo string) bool {
	for _, c := range linhas {
		if c[2] == cod {
			return c[7] == tipo
		}
	}
	return false
}
