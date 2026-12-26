package app_test

import (
	"reflect"
	"testing"
)

// MCP-63: as cinco leituras novas do domínio «Fiscal: compras e lotes» devolvem o que o HTTP devolve (é o mesmo service), recusam a
// chave sem a permissão e não deixam uma empresa ver a outra.
func TestMCPNotasComprasLeituras(t *testing.T) {
	s := novoCenarioLote(t, "Compras MCP A")
	h, c := s.h, s.c
	outra, _ := h.empresa("Compras MCP B")

	nao := false
	r := s.criar(t, c, 65, &nao, s.venda(t, nil))
	expect(t, r, 202)
	lote := s.esperar(t, c, r.M()["id"].(string))
	inter := novoIntermediador(t, c, "Mercado Livre", cnpjIntermediador, "VEND-63")["id"].(string)
	novaTransacaoPagamento(t, c, nil)
	r = c.uploadXMLs("/v1/fiscal/notas-compras/importar-xml", []arquivoXML{{"nota.xml", xmlNFeTeste("22333444000181", "Fornecedor teste", cnpjLoja, "Mercado", 6300, true)}})
	expect(t, r, 200)
	nota := r.M()["detalhes"].([]any)[0].(map[string]any)["nota_id"].(string)

	leitor := h.sessaoMCPNome(t, c, "Leitura compras", "mcp:read")
	igual := func(ferramenta string, args map[string]any, caminho string, lista bool) {
		t.Helper()
		got, err := chamarMCP(leitor, ferramenta, args)
		if err != nil {
			t.Fatal(err)
		}
		if lista {
			got = itensMCP(t, got)
		}
		if want := jsonHTTP(t, c, caminho); !reflect.DeepEqual(normalizaJSON(got), normalizaJSON(want)) {
			t.Fatalf("%s difere do HTTP:\nmcp:  %v\nhttp: %v", ferramenta, got, want)
		}
	}
	igual("listar_lotes_notas", map[string]any{}, "/v1/fiscal/notas-lote", true)
	igual("ver_nota_compra", map[string]any{"id": nota}, "/v1/fiscal/notas-compras/"+nota, false)
	igual("ver_intermediador", map[string]any{"id": inter}, "/v1/fiscal/intermediadores/"+inter, false)
	igual("listar_pix_inter_pagos", map[string]any{}, "/v1/fiscal/transacoes-pagamento/pix-inter", false)
	igual("ver_prontidao_vinculo_pagamento", map[string]any{}, "/v1/fiscal/vinculo-pagamento/prontidao", false)
	igual("ver_prontidao_vinculo_pagamento", map[string]any{"loja_id": s.x.b.loja}, "/v1/fiscal/vinculo-pagamento/prontidao?loja_id="+s.x.b.loja, false)
	lotes, err := chamarMCP(leitor, "listar_lotes_notas", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if l := itensMCP(t, lotes).([]any); len(l) != 1 || l[0].(map[string]any)["id"] != lote["id"] {
		t.Fatalf("o lote criado devia aparecer: %v", l)
	}

	// chave sem a permissão de ver (mcp:write não leva fiscal.notas.ver nem fiscal.compras.ver)
	escritor := h.sessaoMCPNome(t, c, "Só escrita", "mcp:write")
	exigeErroDePermissao(t, escritor, "listar_lotes_notas", map[string]any{})
	exigeErroDePermissao(t, escritor, "ver_nota_compra", map[string]any{"id": nota})

	// outra empresa: não vê nada da primeira
	deB := h.sessaoMCPNome(t, outra, "Leitura B", "mcp:read")
	vazio, err := chamarMCP(deB, "listar_lotes_notas", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if l := itensMCP(t, vazio).([]any); len(l) != 0 {
		t.Fatalf("a empresa B não devia ver lotes da A: %v", l)
	}
	for ferramenta, args := range map[string]map[string]any{
		"ver_nota_compra":                 {"id": nota},
		"ver_intermediador":               {"id": inter},
		"listar_pix_inter_pagos":          {"loja_id": s.x.b.loja},
		"ver_prontidao_vinculo_pagamento": {"loja_id": s.x.b.loja},
	} {
		if got, err := chamarMCP(deB, ferramenta, args); err == nil {
			t.Errorf("%s de outra empresa devia falhar, veio %v", ferramenta, got)
		}
	}
}
