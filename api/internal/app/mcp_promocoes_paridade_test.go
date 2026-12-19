package app_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MCP-42: cupons, promoções e regras de preço pelo MCP (listar_cupons, salvar_cupom, excluir_cupom, ver_promocao, salvar_promocao,
// excluir_promocao, salvar_regra_preco, excluir_regra_preco). Mesmo service do HTTP: a leitura devolve o que o HTTP devolve, a versão
// velha é recusada, o cupom já usado não se exclui, cada empresa só enxerga o seu e a escrita espera uma pessoa quando a classe pede.
// Usa os ajudantes de mcp_aprovacao_test.go, mcp_aux_estoque_test.go, mcp_aux_cadastros_itens_test.go e mcp_leitura_dominios_test.go.

func TestMCPCuponsPromocoesERegrasParidade(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Promo A")
	regrasMCP(t, c, true, map[string]string{"cadastros": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente promoções")
	var lojas []map[string]any
	c.do("GET", "/v1/lojas", nil).JSON(&lojas)
	loja := lojas[0]["id"].(string)

	// cupom: criar, listar (igual ao HTTP), editar com a versão, recusar a versão velha, excluir
	cupom := mapaMCP(t, ag, "salvar_cupom", map[string]any{"codigo": "mcp10", "tipo": "percentual", "valor": "10", "valor_minimo": "20", "limite_usos": 5})
	cid := cupom["id"].(string)
	if cupom["codigo"] != "MCP10" || cupom["situacao"] != "vigente" {
		t.Fatalf("o cupom devia nascer vigente e em maiúsculas: %v", cupom)
	}
	got := mapaMCP(t, ag, "listar_cupons", map[string]any{"q": "mcp1"})
	want := jsonHTTP(t, c, "/v1/cupons?q=mcp1").(map[string]any)
	if !reflect.DeepEqual(normalizaJSON(got["items"]), want["items"]) || got["total"] != want["total"] || got["total"] != float64(1) {
		t.Fatalf("listar_cupons difere do HTTP:\nmcp:  %v\nhttp: %v", got, want)
	}
	if vazio := mapaMCP(t, ag, "listar_cupons", map[string]any{"situacao": "inativo"}); vazio["total"] != float64(0) {
		t.Fatalf("o filtro de situação não valeu: %v", vazio)
	}
	editar := map[string]any{"id": cid, "codigo": "MCP10", "tipo": "valor", "valor": "7", "versao": cupom["atualizado_em"]}
	if ed := mapaMCP(t, ag, "salvar_cupom", editar); ed["tipo"] != "valor" || ed["valor"] != "7.00" {
		t.Fatalf("a edição do cupom não gravou: %v", ed)
	}
	if res := ag.chama("salvar_cupom", editar); !res.IsError || !strings.Contains(textoMCP(res), "mudou") {
		t.Fatalf("a versão velha do cupom devia ser recusada: %s", textoMCP(res))
	}
	if res := ag.chama("salvar_cupom", map[string]any{"codigo": "x", "tipo": "valor", "valor": "5"}); !res.IsError {
		t.Fatal("código curto devia ser recusado (a validação é a do service)")
	}
	if res := ag.chama("salvar_cupom", map[string]any{"id": "nao-e-uuid", "codigo": "MCP11", "tipo": "valor", "valor": "5"}); !res.IsError {
		t.Fatal("id inválido devia ser recusado")
	}

	// promoção: criar, ver (igual ao HTTP), editar, excluir; a simulação enxerga a promoção criada pelo agente
	promo := mapaMCP(t, ag, "salvar_promocao", map[string]any{"nome": "Dez no pedido", "tipo": "percentual", "escopo": "pedido", "valor": "10", "valor_minimo": "50", "prioridade": 3, "lojas": []string{loja}})
	pid := promo["id"].(string)
	if v := mapaMCP(t, ag, "ver_promocao", map[string]any{"id": pid}); !reflect.DeepEqual(normalizaJSON(v), jsonHTTP(t, c, "/v1/promocoes/"+pid)) || v["resumo"] != "10% de desconto" {
		t.Fatalf("ver_promocao difere do HTTP: %v", v)
	}
	if l := mapaMCP(t, ag, "listar_promocoes", map[string]any{"q": "Dez"}); l["total"] != float64(1) {
		t.Fatalf("listar_promocoes não achou a promoção do agente: %v", l)
	}
	edP := map[string]any{"id": pid, "nome": "Quinze no pedido", "tipo": "percentual", "escopo": "pedido", "valor": "15", "valor_minimo": "50", "prioridade": 3, "versao": promo["atualizado_em"]}
	if ed := mapaMCP(t, ag, "salvar_promocao", edP); ed["nome"] != "Quinze no pedido" {
		t.Fatalf("a edição da promoção não gravou: %v", ed)
	}
	if res := ag.chama("salvar_promocao", edP); !res.IsError || !strings.Contains(textoMCP(res), "mudou") {
		t.Fatalf("a versão velha da promoção devia ser recusada: %s", textoMCP(res))
	}
	if res := ag.chama("salvar_promocao", map[string]any{"nome": "Sem tipo", "tipo": "inexistente", "escopo": "pedido"}); !res.IsError {
		t.Fatal("tipo inválido devia ser recusado")
	}

	// regra de preço de uma tabela: criar, ler por regras_de_preco (igual ao HTTP), editar, excluir
	tab := mapaMCP(t, ag, "salvar_tabela_preco", map[string]any{"nome": "Tabela regras MCP", "lojas": []string{loja}, "base": "valor_atual", "forma_utilizacao": "regras"})
	tid := tab["id"].(string)
	regra := mapaMCP(t, ag, "salvar_regra_preco", map[string]any{"tabela_id": tid, "escopo": "geral", "tipo_ajuste": "percentual", "valor": "-10", "qtd_minima": "12"})
	rid := regra["id"].(string)
	lido := mapaMCP(t, ag, "regras_de_preco", map[string]any{"id": tid})
	if !reflect.DeepEqual(normalizaJSON(lido["regras"]), jsonHTTP(t, c, "/v1/tabelas-preco/"+tid+"/regras")) || len(lido["regras"].([]any)) != 1 {
		t.Fatalf("regras_de_preco difere do HTTP: %v", lido)
	}
	edR := map[string]any{"tabela_id": tid, "id": rid, "escopo": "geral", "tipo_ajuste": "percentual", "valor": "-20", "qtd_minima": "12", "versao": regra["atualizado_em"]}
	if ed := mapaMCP(t, ag, "salvar_regra_preco", edR); ed["valor"] == regra["valor"] {
		t.Fatalf("a edição da regra não gravou: %v", ed)
	}
	if res := ag.chama("salvar_regra_preco", edR); !res.IsError || !strings.Contains(textoMCP(res), "mudou") {
		t.Fatalf("a versão velha da regra devia ser recusada: %s", textoMCP(res))
	}
	if res := ag.chama("salvar_regra_preco", map[string]any{"tabela_id": tid, "escopo": "item", "tipo_ajuste": "valor", "valor": "9"}); !res.IsError {
		t.Fatal("regra de item sem o produto devia ser recusada")
	}
	if res := ag.chama("salvar_regra_preco", map[string]any{"tabela_id": "nao-e-uuid", "escopo": "geral", "tipo_ajuste": "valor", "valor": "9"}); !res.IsError {
		t.Fatal("tabela_id inválido devia ser recusado")
	}

	// outra empresa não enxerga nem mexe no que é da A
	b, _ := h.empresa("MCP Promo B")
	regrasMCP(t, b, true, map[string]string{"cadastros": "liberar"})
	agB, _ := novoAgente(t, h, b, "Agente promoções B")
	if l := mapaMCP(t, agB, "listar_cupons", map[string]any{}); l["total"] != float64(0) {
		t.Fatalf("o cupom de outra empresa vazou: %v", l)
	}
	for nome, args := range map[string]map[string]any{
		"ver_promocao":        {"id": pid},
		"excluir_promocao":    {"id": pid},
		"excluir_cupom":       {"id": cid},
		"excluir_regra_preco": {"tabela_id": tid, "id": rid},
		"salvar_regra_preco":  {"tabela_id": tid, "escopo": "geral", "tipo_ajuste": "valor", "valor": "9"},
	} {
		if res := agB.chama(nome, args); !res.IsError {
			t.Errorf("%s: outra empresa mexeu no que não é dela", nome)
		}
	}

	// excluir: a regra, a promoção e o cupom (sem uso) saem; a segunda exclusão acusa que não existe
	for nome, args := range map[string]map[string]any{
		"excluir_regra_preco": {"tabela_id": tid, "id": rid},
		"excluir_promocao":    {"id": pid},
		"excluir_cupom":       {"id": cid},
	} {
		if m := mapaMCP(t, ag, nome, args); m["excluido"] != true {
			t.Fatalf("%s: %v", nome, m)
		}
		if res := ag.chama(nome, args); !res.IsError {
			t.Errorf("%s: excluir de novo devia acusar que não existe", nome)
		}
	}
	expect(t, c.do("GET", "/v1/promocoes/"+pid, nil), 404)
	if r := mapaMCP(t, ag, "regras_de_preco", map[string]any{"id": tid}); len(r["regras"].([]any)) != 0 {
		t.Fatalf("a regra excluída continua na tabela: %v", r)
	}
}

// O cupom que já foi usado por um pedido não se exclui pelo MCP, como no HTTP (409).
func TestMCPExcluirCupomUsado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Cupom Usado")
	x := montarVendas(t, c)
	regrasMCP(t, c, true, map[string]string{"cadastros": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente cupom usado")
	cupom := mapaMCP(t, ag, "salvar_cupom", map[string]any{"codigo": "USADO5", "tipo": "valor", "valor": "5", "limite_usos": 1})
	cid := cupom["id"].(string)
	r := pedidoPromo(t, c, x, "vendas", map[string]any{"cupom_codigo": "USADO5"}, map[string]any{"item_id": x.arroz, "quantidade": "2"})
	expect(t, r, 201)
	if res := ag.chama("excluir_cupom", map[string]any{"id": cid}); !res.IsError {
		t.Fatal("o cupom já usado não podia ser excluído")
	}
	expect(t, c.do("DELETE", "/v1/cupons/"+cid, nil), 409)
}

// A escrita espera uma pessoa quando a classe «cadastros» está em «pedir»; a chave só de leitura lê, mas não grava.
func TestMCPPromocoesAprovacaoEPermissao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Promo Aprovação")
	regrasMCP(t, c, true, map[string]string{"cadastros": "pedir"})
	ag, _ := novoAgente(t, h, c, "Agente promoções pede")
	pend := pendenteDe(t, ag.chama("salvar_promocao", map[string]any{"nome": "Pendente", "tipo": "percentual", "escopo": "pedido", "valor": "5"}))
	if l := jsonHTTP(t, c, "/v1/promocoes").(map[string]any); l["total"] != float64(0) {
		t.Fatalf("a promoção pendente já valeu: %v", l)
	}
	expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+pend+"/aprovar", map[string]any{}), 200)
	if l := jsonHTTP(t, c, "/v1/promocoes").(map[string]any); l["total"] != float64(1) {
		t.Fatalf("a promoção aprovada não valeu: %v", l)
	}
	pendenteDe(t, ag.chama("salvar_cupom", map[string]any{"codigo": "PEDE5", "tipo": "valor", "valor": "5"}))

	leitor, _ := novoAgente(t, h, c, "Leitor promoções", "mcp:read")
	for _, nome := range []string{"listar_cupons"} {
		if _, err := chamarMCP(leitor.s, nome, map[string]any{}); err != nil {
			t.Fatalf("a chave de leitura devia ler (%s): %v", nome, err)
		}
	}
	for nome, args := range map[string]map[string]any{
		"salvar_cupom":     {"codigo": "LEITOR5", "tipo": "valor", "valor": "5"},
		"salvar_promocao":  {"nome": "Leitor", "tipo": "percentual", "escopo": "pedido", "valor": "5"},
		"excluir_promocao": {"id": "00000000-0000-0000-0000-000000000001"},
	} {
		if res, err := leitor.s.CallTool(t.Context(), &mcp.CallToolParams{Name: nome, Arguments: args}); err == nil && !res.IsError {
			t.Errorf("%s: a chave só de leitura chamou uma escrita", nome)
		}
	}
}
