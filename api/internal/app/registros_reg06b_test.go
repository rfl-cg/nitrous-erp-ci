package app_test

import (
	"context"
	"strings"
	"testing"
)

// REG-06B: gravações de vendas, cadastros, estoque, financeiro e fiscal que não deixavam linha no audit_log.

// registrosDe conta as linhas (entidade, ação) da empresa com autor, canal e código da operação, e devolve os dados delas.
func registrosDe(t *testing.T, h *harness, empresa, entidade, acao, canal string) (n int, dados string) {
	t.Helper()
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*), coalesce(string_agg(dados::text, ' '), '') FROM audit_log
		WHERE tenant_id = $1 AND entidade = $2 AND acao = $3 AND canal = $4 AND ator_id IS NOT NULL AND coalesce(ator_nome,'') <> '' AND operacao_id IS NOT NULL`,
		empresa, entidade, acao, canal).Scan(&n, &dados); err != nil {
		t.Fatal(err)
	}
	return n, dados
}

func TestRegistroDeOperacoesSemAuditoria(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Registro Cobertura")
	emp := h.tenantDe(t, "Registro Cobertura")
	// o canal dos registros é o da sessão por token destes testes
	canal := "api"

	// pede faz a chamada e exige exatamente uma linha nova do par (entidade, ação)
	pede := func(entidade, acao, metodo, rota string, corpo any) resp {
		t.Helper()
		antes, _ := registrosDe(t, h, emp, entidade, acao, canal)
		r := c.do(metodo, rota, corpo)
		if r.Status >= 300 {
			t.Fatalf("%s %s: %d %s", metodo, rota, r.Status, r.Body)
		}
		if n, _ := registrosDe(t, h, emp, entidade, acao, canal); n != antes+1 {
			t.Fatalf("%s %s: esperava 1 registro novo %s/%s, veio %d", metodo, rota, entidade, acao, n-antes)
		}
		return r
	}
	novo := func(entidade, acao, rota string, corpo map[string]any) string {
		t.Helper()
		id, _ := pede(entidade, acao, "POST", rota, corpo).M()["id"].(string)
		return id
	}
	faz := func(entidade, acao, metodo, rota string, corpo any) {
		t.Helper()
		pede(entidade, acao, metodo, rota, corpo)
	}
	// cadastro auxiliar: criar, alterar e excluir
	ciclo := func(entidade, criada, atualizada, excluida, rota string, corpo map[string]any, novoNome string) {
		t.Helper()
		id := novo(entidade, criada, rota, corpo)
		alterado := map[string]any{}
		for k, v := range corpo {
			alterado[k] = v
		}
		alterado["nome"] = novoNome
		faz(entidade, atualizada, "PUT", rota+"/"+id, alterado)
		faz(entidade, excluida, "DELETE", rota+"/"+id, nil)
	}

	ciclo("campo_extra", "criado", "atualizado", "excluido", "/v1/campos-extras", map[string]any{"entidade": "cliente", "nome": "Ramo", "tipo": "texto"}, "Segmento")
	ciclo("centro_custo", "criado", "atualizado", "excluido", "/v1/centros-custo", map[string]any{"nome": "Obra"}, "Obra nova")
	ciclo("motivo_perda_estoque", "criado", "atualizado", "excluido", "/v1/motivos-perda-estoque", map[string]any{"nome": "Chuva de teste"}, "Alagamento de teste")
	ciclo("motivo_perda", "criado", "atualizado", "excluido", "/v1/motivos-perda", map[string]any{"nome": "Frete de teste"}, "Frete caro de teste")
	ciclo("unidade", "criada", "atualizada", "excluida", "/v1/unidades", map[string]any{"nome": "Fardo de teste", "sigla": "FDT"}, "Fardo grande de teste")
	ciclo("canal_venda", "criado", "atualizado", "excluido", "/v1/canais-venda", map[string]any{"nome": "Feira de teste"}, "Feira livre de teste")
	ciclo("forma_pagamento", "criada", "atualizada", "excluida", "/v1/formas-pagamento", map[string]any{"nome": "Permuta de teste", "tipo": "outro"}, "Permuta de produtos de teste")

	grade := novo("grade", "criada", "/v1/grades", map[string]any{"nome": "Sabores", "valores": []string{"Coco"}})
	faz("grade", "atualizada", "PUT", "/v1/grades/"+grade, map[string]any{"nome": "Sabores 2", "valores": []string{"Coco", "Uva"}})
	faz("grade", "excluidas_em_massa", "POST", "/v1/grades/excluir", map[string]any{"ids": []string{grade}})

	grupo := novo("grupo_produto", "salvo", "/v1/grupos-produtos", map[string]any{"nome": "Bebidas"})
	faz("grupo_produto", "excluido", "DELETE", "/v1/grupos-produtos/"+grupo, nil)

	// mensagem: a primeira do modelo é a padrão (não se exclui); a segunda pode ser excluída
	novo("modelo_mensagem", "criado", "/v1/mensagens-venda", map[string]any{"modelo": "venda", "assunto": "Sua compra", "corpo_email": "Segue [link]"})

	v := montarVendas(t, c)
	tab := novo("tabela_preco", "criada", "/v1/tabelas-preco", map[string]any{"nome": "Atacado", "lucro_pct": "10", "lojas": []string{v.b.loja}})
	faz("tabela_preco", "excluida", "DELETE", "/v1/tabelas-preco/"+tab, nil)

	// configurações da empresa
	faz("config_gerais", "alterada", "PUT", "/v1/configuracoes/gerais", map[string]any{"registros_por_pagina": 20, "bloquear_documento_repetido": false})
	faz("financeiro_config", "alterada", "PUT", "/v1/financeiro/configuracoes", map[string]any{"texto_fatura": "Pague em dia."})
	for entidade, rota := range map[string]string{"estoque_config": "/v1/estoque/configuracoes", "vendas_config": "/v1/vendas-config", "campo_config": "/v1/campo/config"} {
		cfg := c.do("GET", rota, nil).M()
		delete(cfg, "$schema")
		faz(entidade, "alterada", "PUT", rota, cfg)
	}

	// painel e perfis de percentuais (do próprio usuário)
	itens := []map[string]any{itemLayout("k1", "kpi_faturamento", "S")}
	layout := novo("painel_layout", "criado", "/v1/painel/layouts", map[string]any{"nome": "Meu dia", "itens": itens})
	faz("painel_layout", "atualizado", "PUT", "/v1/painel/layouts/"+layout, map[string]any{"nome": "Meu dia 2", "itens": itens})
	faz("painel_layout", "padrao_definido", "POST", "/v1/painel/layouts/"+layout+"/padrao", nil)
	faz("painel_layout", "excluido", "DELETE", "/v1/painel/layouts/"+layout, nil)
	perfil := novo("perfil_percentuais", "salvo", "/v1/campo/perfis-percentuais", map[string]any{"nome": "Varejo", "itens": []map[string]any{{"nome": "ICMS", "percentual": "12"}}})
	faz("perfil_percentuais", "excluido", "DELETE", "/v1/campo/perfis-percentuais/"+perfil, nil)
	rel := novo("relatorio_personalizado", "criado", "/v1/relatorios-personalizados", entradaPers("Vendas do mês", "eu", defVendas(nil)))
	faz("relatorio_personalizado", "atualizado", "PUT", "/v1/relatorios-personalizados/"+rel, entradaPers("Vendas do ano", "eu", defVendas(nil)))
	faz("relatorio_personalizado", "excluido", "DELETE", "/v1/relatorios-personalizados/"+rel, nil)

	// comentário e revisão no orçamento: o texto do comentário não vai para o registro
	r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": v.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": v.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	orc := r.M()["id"].(string)
	faz("anotacao", "criada", "POST", "/v1/orcamentos/"+orc+"/anotacoes", map[string]any{"texto": "Ligar para a Maria 11 99999-0000"})
	if _, d := registrosDe(t, h, emp, "anotacao", "criada", canal); strings.Contains(d, "Maria") || strings.Contains(d, "99999") {
		t.Fatalf("o texto do comentário entrou no registro: %s", d)
	}
	faz("pedido_revisao", "criada", "POST", "/v1/orcamentos/"+orc+"/revisoes", map[string]any{})

	// nada disso entra no histórico do documento (é o que decide quem ainda pode aprová-lo)
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND entidade_id = $2 AND acao <> 'criado'`, emp, orc); n != 0 {
		t.Fatalf("o comentário ou a revisão entrou no histórico do orçamento: %d linhas", n)
	}

	// recusada não deixa registro: a auditoria vai na mesma transação
	novo("centro_custo", "criado", "/v1/centros-custo", map[string]any{"nome": "Único"})
	antes, _ := registrosDe(t, h, emp, "centro_custo", "criado", canal)
	expect(t, c.do("POST", "/v1/centros-custo", map[string]any{"nome": "Único"}), 422)
	if n, _ := registrosDe(t, h, emp, "centro_custo", "criado", canal); n != antes {
		t.Fatalf("pedido recusado deixou registro: %d → %d", antes, n)
	}
}

// O mesmo service pelo MCP: o registro sai com o canal do agente.
func TestRegistroDeCadastroAuxiliarPeloMCP(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Registro Agente")
	ag := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	if _, err := chamarMCP(ag, "salvar_centro_custo", map[string]any{"nome": "Obra MCP"}); err != nil {
		t.Fatal(err)
	}
	emp := h.tenantDe(t, "Registro Agente")
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND entidade = 'centro_custo' AND acao = 'criado' AND canal = 'mcp' AND operacao_id IS NOT NULL`, emp); n != 1 {
		t.Fatalf("centro de custo pelo MCP: esperava 1 registro no canal mcp, veio %d", n)
	}
}
