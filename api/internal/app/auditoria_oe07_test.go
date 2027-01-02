package app_test

import "testing"

// mudancasDoUltimo devolve dados.mudancas do evento "atualizado" mais recente da rota (nil quando não há).
func mudancasDoUltimo(t *testing.T, c *client, rota string) map[string]any {
	t.Helper()
	var ev []map[string]any
	c.do("GET", rota, nil).JSON(&ev)
	for _, e := range ev { // mais recente primeiro
		if e["acao"] == "atualizado" {
			if d, ok := e["dados"].(map[string]any); ok {
				m, _ := d["mudancas"].(map[string]any)
				return m
			}
			return nil
		}
	}
	return nil
}

func dePara(t *testing.T, m map[string]any, campo, de, para string) {
	t.Helper()
	x, ok := m[campo].(map[string]any)
	if !ok || x["de"] != de || x["para"] != para {
		t.Fatalf("%s: esperava %q → %q, veio %v (todas: %v)", campo, de, para, m[campo], m)
	}
}

// OE-07: preço, custo, desconto máximo, vencimento e situação guardam de/para no histórico; o que não é rastreado não aparece.
func TestAuditoriaAntesEDepoisDosCamposSensiveis(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Auditoria OE07")
	b := carregarBase(t, c)

	// produto: custo, despesas e preço da tabela; mudar só o nome não gera "mudancas"
	r := c.do("POST", "/v1/produtos", produto(b, "Feijão 1 kg", nil)) // custo 10,00 + 2,00 → custo final 12,00
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, c.do("PUT", "/v1/produtos/"+id, produto(b, "Feijão 1 kg tipo 1", nil)), 200)
	if m := mudancasDoUltimo(t, c, "/v1/produtos/"+id+"/eventos"); len(m) != 0 {
		t.Fatalf("mudar só o nome não é campo rastreado: %v", m)
	}
	expect(t, c.do("PUT", "/v1/produtos/"+id, produto(b, "Feijão 1 kg tipo 1", map[string]any{"custo": "11,00"})), 200)
	m := mudancasDoUltimo(t, c, "/v1/produtos/"+id+"/eventos")
	dePara(t, m, "custo", "10.00", "11.00")
	if _, ok := m["nome"]; ok {
		t.Fatalf("nome não é rastreado: %v", m)
	}
	var preco bool
	for k := range m {
		preco = preco || len(k) > 6 && k[:6] == "preco:"
	}
	if !preco {
		t.Fatalf("o custo novo muda o preço sugerido da tabela: %v", m)
	}

	// funcionário: desconto máximo
	r = c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Vendedora", "email": "oe07.vendedora@nitrous.test", "lojas": []string{b.loja}, "desconto_max_pct": "5", "acesso": map[string]any{"permitir": false}})
	expect(t, r, 201)
	fid := r.M()["id"].(string)
	expect(t, c.do("PUT", "/v1/funcionarios/"+fid, map[string]any{"nome": "Vendedora", "email": "oe07.vendedora@nitrous.test", "lojas": []string{b.loja}, "desconto_max_pct": "12", "acesso": map[string]any{"permitir": false}}), 200)
	dePara(t, mudancasDoUltimo(t, c, "/v1/funcionarios/"+fid+"/eventos"), "desconto_max_pct", "5.00", "12.00")

	// lançamento: valor e vencimento
	fb := montarFin(t, c)
	r = c.do("POST", "/v1/financeiro/contas-a-receber", fb.receber(nil))
	expect(t, r, 201)
	lid := r.M()["id"].(string)
	expect(t, c.do("PUT", "/v1/financeiro/contas-a-receber/"+lid, fb.receber(map[string]any{"valor": "550,00", "vencimento": "2026-12-20"})), 200)
	ml := mudancasDoUltimo(t, c, "/v1/financeiro/contas-a-receber/"+lid+"/eventos")
	dePara(t, ml, "valor", "500.00", "550.00")
	dePara(t, ml, "vencimento", "2026-12-10", "2026-12-20")
}

// OE-07: quem não tem relatorios.custos.ver não vê o de/para de custo e despesas no histórico do item; o preço continua,
// e o preço de cada tabela é rastreado pelo id da tabela, com o nome para exibir.
func TestAuditoriaItemSemCustoParaQuemNaoTemPermissao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Auditoria OE07 Custo")
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/produtos", produto(b, "Café 500 g", nil))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, c.do("PUT", "/v1/produtos/"+id, produto(b, "Café 500 g", map[string]any{"custo": "11,00"})), 200)

	m := mudancasDoUltimo(t, c, "/v1/produtos/"+id+"/eventos")
	dePara(t, m, "custo", "10.00", "11.00")
	for k, v := range m {
		if len(k) > 6 && k[:6] == "preco:" {
			if v.(map[string]any)["rotulo"] == "" || v.(map[string]any)["rotulo"] == nil || len(k) != 6+36 {
				t.Fatalf("preço da tabela deve vir por id, com rótulo: %s %v", k, v)
			}
		}
	}

	sem := usuarioComLojas(t, h, c, "Itens sem custo", []string{"itens.produtos.ver"}, []string{b.loja})
	ms := mudancasDoUltimo(t, sem, "/v1/produtos/"+id+"/eventos")
	for _, k := range []string{"custo", "despesas_acessorias", "outras_despesas"} {
		if _, ok := ms[k]; ok {
			t.Fatalf("%s vazou no histórico sem relatorios.custos.ver: %v", k, ms)
		}
	}
	if len(ms) == 0 {
		t.Fatalf("o preço da tabela continua no histórico: %v", ms)
	}
	com := usuarioComLojas(t, h, c, "Itens com custo", []string{"itens.produtos.ver", "relatorios.custos.ver"}, []string{b.loja})
	dePara(t, mudancasDoUltimo(t, com, "/v1/produtos/"+id+"/eventos"), "custo", "10.00", "11.00")
}
