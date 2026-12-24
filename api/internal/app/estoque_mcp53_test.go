package app_test

import (
	"context"
	"encoding/json"
	"testing"
)

// MCP-53: as ferramentas novas de Estoque chamam o mesmo estoque.Service das rotas. Perda, motivos de perda e ajustes.
func TestEstoqueMCP53PerdasEAjustes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP53 Perdas")
	outra, _ := h.empresa("MCP53 Outra")
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/produtos", produto(b, "Leite MCP53", nil))
	expect(t, r, 201)
	leite := r.M()["id"].(string)
	s := h.sessaoMCPNome(t, c, "Escrita MCP53", "mcp:read", "mcp:write")
	leitura := h.sessaoMCPNome(t, c, "Leitura MCP53", "mcp:read")
	outraLeitura := h.sessaoMCPNome(t, outra, "Leitura outra MCP53", "mcp:read")

	// motivos: os cinco padrão, criar, renomear e excluir (mesma regra da rota)
	res, recusou := chamarOuRecusa(leitura, "listar_motivos_perda_estoque", map[string]any{})
	if recusou {
		t.Fatalf("listar_motivos_perda_estoque: %s", textoMCP(res))
	}
	var motivos struct {
		Itens []map[string]any `json:"itens"`
	}
	if err := json.Unmarshal([]byte(textoMCP(res)), &motivos); err != nil || len(motivos.Itens) != 5 {
		t.Fatalf("os cinco motivos padrão: %v: %s", err, textoMCP(res))
	}
	quebra := motivos.Itens[0]["id"].(string)
	res, recusou = chamarOuRecusa(s, "salvar_motivo_perda_estoque", map[string]any{"nome": "Chuva MCP53"})
	if recusou {
		t.Fatalf("salvar_motivo_perda_estoque (criar): %s", textoMCP(res))
	}
	var novo map[string]any
	_ = json.Unmarshal([]byte(textoMCP(res)), &novo)
	chuva, _ := novo["id"].(string)
	if chuva == "" {
		t.Fatalf("o motivo criado não trouxe id: %s", textoMCP(res))
	}
	if res, recusou = chamarOuRecusa(s, "salvar_motivo_perda_estoque", map[string]any{"nome": "Chuva MCP53"}); !recusou {
		t.Errorf("motivo repetido deve ser recusado como na rota: %s", textoMCP(res))
	}
	if res, recusou = chamarOuRecusa(s, "salvar_motivo_perda_estoque", map[string]any{"id": chuva, "nome": "Enchente MCP53"}); recusou {
		t.Errorf("salvar_motivo_perda_estoque (editar): %s", textoMCP(res))
	}
	if res, recusou = chamarOuRecusa(leitura, "salvar_motivo_perda_estoque", map[string]any{"nome": "Sem escopo"}); !recusou {
		t.Errorf("a chave só de leitura não grava motivo: %s", textoMCP(res))
	}

	// perda: dá saída no saldo, com o motivo, e entra na lista e no detalhe de ajustes
	res, recusou = chamarOuRecusa(s, "registrar_perda_estoque", map[string]any{"motivo_id": quebra, "observacoes": "Caixa caiu",
		"itens": []map[string]any{{"item_id": leite, "quantidade": "3"}}})
	if recusou {
		t.Fatalf("registrar_perda_estoque: %s", textoMCP(res))
	}
	var perda map[string]any
	_ = json.Unmarshal([]byte(textoMCP(res)), &perda)
	if perda["tipo"] != "saida" || perda["motivo_perda"] != "Quebra" || saldo(t, c, b.loja, leite) != "5" {
		t.Fatalf("a perda deve sair do saldo (8 para 5) com o motivo Quebra: %v saldo=%s", perda, saldo(t, c, b.loja, leite))
	}
	id := perda["id"].(string)
	if res, recusou = chamarOuRecusa(leitura, "registrar_perda_estoque", map[string]any{"motivo_id": quebra, "itens": []map[string]any{{"item_id": leite, "quantidade": "1"}}}); !recusou {
		t.Errorf("a chave só de leitura não registra perda: %s", textoMCP(res))
	}
	if saldo(t, c, b.loja, leite) != "5" {
		t.Errorf("a perda recusada não pode mexer no saldo: %s", saldo(t, c, b.loja, leite))
	}
	res, recusou = chamarOuRecusa(leitura, "ver_ajuste_estoque", map[string]any{"id": id})
	if recusou {
		t.Fatalf("ver_ajuste_estoque: %s", textoMCP(res))
	}
	var daRota map[string]any
	rota := c.do("GET", "/v1/ajustes-estoque/"+id, nil)
	expect(t, rota, 200)
	rota.JSON(&daRota)
	var viaMCP map[string]any
	_ = json.Unmarshal([]byte(textoMCP(res)), &viaMCP)
	for _, k := range []string{"numero", "tipo", "motivo_perda", "qtd_itens"} {
		if viaMCP[k] != daRota[k] {
			t.Errorf("ver_ajuste_estoque: %s pelo MCP %v, pela rota %v", k, viaMCP[k], daRota[k])
		}
	}
	res, recusou = chamarOuRecusa(leitura, "listar_ajustes_estoque", map[string]any{"tipo": "saida"})
	if recusou || !idsDePagina(t, textoMCP(res))[id] {
		t.Errorf("listar_ajustes_estoque tipo=saida deve trazer a perda: %s", textoMCP(res))
	}
	if res, recusou = chamarOuRecusa(outraLeitura, "ver_ajuste_estoque", map[string]any{"id": id}); !recusou {
		t.Errorf("o ajuste de outra empresa não existe para esta chave: %s", textoMCP(res))
	}

	// motivo em uso não se exclui; o que nunca foi usado sai
	if res, recusou = chamarOuRecusa(s, "excluir_motivo_perda_estoque", map[string]any{"id": quebra}); !recusou {
		t.Errorf("motivo com perda não pode ser excluído: %s", textoMCP(res))
	}
	if res, recusou = chamarOuRecusa(s, "excluir_motivo_perda_estoque", map[string]any{"id": chuva}); recusou {
		t.Errorf("excluir_motivo_perda_estoque: %s", textoMCP(res))
	}
}

// MCP-53: transferências (listar, ver, cancelar em trânsito), lista de espera (avisei e cancelar) e a configuração da contagem cíclica.
func TestEstoqueMCP53TransferenciasEEspera(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP53 Transferencias")
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Loja Destino MCP53"})
	expect(t, r, 201)
	destino := r.M()["id"].(string)
	r = c.do("POST", "/v1/produtos", produto(b, "Sabão MCP53", map[string]any{"lojas": []map[string]string{{"loja_id": b.loja, "atual": "20"}}}))
	expect(t, r, 201)
	item := r.M()["id"].(string)
	ligarTransito(t, c)
	s := h.sessaoMCPNome(t, c, "Escrita MCP53 T", "mcp:read", "mcp:write")
	leitura := h.sessaoMCPNome(t, c, "Leitura MCP53 T", "mcp:read")

	r = c.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": b.loja, "loja_destino_id": destino, "itens": []map[string]any{{"item_id": item, "quantidade": "5"}}})
	expect(t, r, 201)
	id := r.M()["id"].(string)

	res, recusou := chamarOuRecusa(leitura, "listar_transferencias", map[string]any{"situacao": "em_transito"})
	if recusou || !idsDePagina(t, textoMCP(res))[id] {
		t.Fatalf("listar_transferencias situacao=em_transito deve trazer a transferência: %s", textoMCP(res))
	}
	res, recusou = chamarOuRecusa(leitura, "ver_transferencia", map[string]any{"id": id})
	if recusou {
		t.Fatalf("ver_transferencia: %s", textoMCP(res))
	}
	var tr map[string]any
	_ = json.Unmarshal([]byte(textoMCP(res)), &tr)
	if tr["situacao"] != "em_transito" || tr["id"] != id {
		t.Errorf("ver_transferencia: %v", tr)
	}
	if res, recusou = chamarOuRecusa(leitura, "cancelar_transferencia", map[string]any{"id": id}); !recusou {
		t.Errorf("a chave só de leitura não cancela transferência: %s", textoMCP(res))
	}
	res, recusou = chamarOuRecusa(s, "cancelar_transferencia", map[string]any{"id": id})
	if recusou {
		t.Fatalf("cancelar_transferencia: %s", textoMCP(res))
	}
	if saldo(t, c, b.loja, item) != "20" {
		t.Errorf("cancelar devolve a mercadoria à origem (20): %s", saldo(t, c, b.loja, item))
	}
	if res, recusou = chamarOuRecusa(s, "cancelar_transferencia", map[string]any{"id": id}); !recusou {
		t.Errorf("transferência já cancelada não cancela de novo: %s", textoMCP(res))
	}

	// lista de espera: «já avisei» e cancelar, a mesma regra da rota (409 para o que já fechou)
	r = c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Maria MCP53"})
	expect(t, r, 201)
	cliente := r.M()["id"].(string)
	anota := func() string {
		r := c.do("POST", "/v1/lista-espera", map[string]any{"cliente_id": cliente, "item_id": item, "quantidade": "1"})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	a := anota()
	if res, recusou = chamarOuRecusa(s, "marcar_avisado_lista_espera", map[string]any{"id": a}); !recusou {
		t.Errorf("«Já avisei» só vale depois que o produto chegou (a anotação está aberta): %s", textoMCP(res))
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE lista_espera_itens SET status = 'avisada' WHERE id = $1`, a); err != nil {
		t.Fatal(err)
	}
	res, recusou = chamarOuRecusa(s, "marcar_avisado_lista_espera", map[string]any{"id": a})
	if recusou {
		t.Fatalf("marcar_avisado_lista_espera: %s", textoMCP(res))
	}
	var avisada map[string]any
	_ = json.Unmarshal([]byte(textoMCP(res)), &avisada)
	if avisada["status"] != "atendida" {
		t.Errorf("«Já avisei» encerra a anotação como atendida: %v", avisada)
	}
	if res, recusou = chamarOuRecusa(s, "cancelar_lista_espera", map[string]any{"id": a}); !recusou {
		t.Errorf("anotação já avisada não cancela (como a rota): %s", textoMCP(res))
	}
	a2 := anota()
	if res, recusou = chamarOuRecusa(s, "cancelar_lista_espera", map[string]any{"id": a2}); recusou {
		t.Errorf("cancelar_lista_espera: %s", textoMCP(res))
	}

	// contagem cíclica: a configuração lida e gravada pelo mesmo service
	res, recusou = chamarOuRecusa(leitura, "ver_config_contagem_ciclica", map[string]any{})
	if recusou {
		t.Fatalf("ver_config_contagem_ciclica: %s", textoMCP(res))
	}
	cfg := map[string]any{"ligado": true, "freq_a_dias": 20, "freq_b_dias": 60, "freq_c_dias": 120, "divergencia_dias": 10, "tamanho_rodada": 15}
	if res, recusou = chamarOuRecusa(leitura, "salvar_config_contagem_ciclica", cfg); !recusou {
		t.Errorf("a chave só de leitura não grava a configuração: %s", textoMCP(res))
	}
	res, recusou = chamarOuRecusa(s, "salvar_config_contagem_ciclica", cfg)
	if recusou {
		t.Fatalf("salvar_config_contagem_ciclica: %s", textoMCP(res))
	}
	var daRota map[string]any
	rota := c.do("GET", "/v1/contagens/ciclica/config", nil)
	expect(t, rota, 200)
	rota.JSON(&daRota)
	if daRota["ligado"] != true || daRota["freq_a_dias"] != float64(20) || daRota["tamanho_rodada"] != float64(15) {
		t.Errorf("a configuração gravada pelo MCP deve aparecer na rota: %v", daRota)
	}
}

// idsDePagina lê os ids de uma página {"items":[...]} devolvida por uma ferramenta de listagem.
func idsDePagina(t *testing.T, texto string) map[string]bool {
	t.Helper()
	var p struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal([]byte(texto), &p); err != nil {
		t.Fatalf("resposta que não é página: %v: %s", err, texto)
	}
	out := map[string]bool{}
	for _, it := range p.Items {
		if id, _ := it["id"].(string); id != "" {
			out[id] = true
		}
	}
	return out
}
