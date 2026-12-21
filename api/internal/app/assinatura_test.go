package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// aceite faz o POST público de assinatura com IP e navegador conhecidos.
func aceite(h *harness, path string, body any) resp {
	h.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", h.srv.URL+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "NavegadorTeste/1.0")
	req.Header.Set("X-Forwarded-For", "203.0.113.7")
	return h.anon().send(req)
}

// ligarAssinatura liga a automação "Assinatura digital" na situação de pedido.
func ligarAssinatura(t *testing.T, c *client, listar, atualizar string) {
	t.Helper()
	var sits []map[string]any
	c.do("GET", listar, nil).JSON(&sits)
	for _, s := range sits {
		if !strings.HasSuffix(atualizar, "/"+s["id"].(string)) {
			continue
		}
		body := map[string]any{"assinatura": true}
		for _, k := range []string{"nome", "cor", "padrao", "permite_edicao", "exibir_listagem", "exibir_link", "lanca_estoque", "lanca_financeiro",
			"nota_produto", "nota_servico", "enviar_mensagem", "mensagem_id", "sugere_venda_id", "grupos_bloqueados", "preencher_saida", "cancela"} {
			if v, ok := s[k]; ok && v != nil {
				body[k] = v
			}
		}
		expect(t, c.do("PUT", atualizar, body), 200)
		return
	}
	t.Fatalf("situação não encontrada: %s", atualizar)
}

func assinaturaDe(r resp) map[string]any { return r.M()["assinatura"].(map[string]any) }

func TestAssinaturaPedido(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Assinatura")
	x := montarVendas(t, c)

	orc := map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "observacoes": "Entrega em 5 dias úteis", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}}}
	r := c.do("POST", "/v1/orcamentos", orc)
	expect(t, r, 201)
	id, tok := r.M()["id"].(string), r.M()["token"].(string)
	sit := r.M()["situacao"].(map[string]any)["id"].(string)
	pub := "/v1/publico/pedidos/" + tok
	dados := map[string]any{"nome": "Maria da Silva", "cpf": "529.982.247-25", "concordo": true}

	// a situação não pede assinatura: o link não oferece e a rota recusa
	r = h.anon().do("GET", pub, nil)
	expect(t, r, 200)
	if a := assinaturaDe(r); a["exigida"] != false || a["pode_assinar"] != false || a["estado"] != "nao_exigida" {
		t.Fatalf("sem automação: %v", a)
	}
	dados["hash"] = assinaturaDe(r)["hash_atual"]
	r = aceite(h, pub+"/assinar", dados)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "não está aguardando assinatura") {
		t.Fatalf("recusa: %s", r.Body)
	}

	// liga a automação: o link passa a pedir o aceite
	ligarAssinatura(t, c, "/v1/situacoes-pedido?etapa=orcamento", "/v1/situacoes-pedido/orcamento/"+sit)
	r = h.anon().do("GET", pub, nil)
	expect(t, r, 200)
	a := assinaturaDe(r)
	hash1 := a["hash_atual"].(string)
	if a["exigida"] != true || a["pode_assinar"] != true || a["estado"] != "pendente" || len(hash1) != 64 {
		t.Fatalf("pendente: %v", a)
	}
	dados["hash"] = hash1

	// validações
	for campo, mudar := range map[string]map[string]any{
		"nome":     {"nome": "Maria"},
		"cpf":      {"cpf": "111.111.111-11"},
		"concordo": {"concordo": false},
	} {
		ruim := map[string]any{}
		for k, v := range dados {
			ruim[k] = v
		}
		for k, v := range mudar {
			ruim[k] = v
		}
		r = aceite(h, pub+"/assinar", ruim)
		expect(t, r, 422)
		if !strings.Contains(string(r.Body), campo) {
			t.Fatalf("validação de %s: %s", campo, r.Body)
		}
	}
	semHash := map[string]any{"nome": "Maria da Silva", "concordo": true, "hash": strings.Repeat("0", 64)}
	expect(t, aceite(h, pub+"/assinar", semHash), 409) // o cliente viu outra versão
	expect(t, aceite(h, "/v1/publico/pedidos/naoexiste123/assinar", dados), 404)
	expect(t, aceite(h, "/v1/publico/pedidos/curto/assinar", dados), 422)
	r = aceite(h, pub+"/assinar", map[string]any{"nome": strings.Repeat("a b ", 2000), "concordo": true, "hash": hash1})
	if r.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("corpo grande demais: %d %s", r.Status, r.Body)
	}
	// nada disso gravou aceite
	r = c.do("GET", "/v1/orcamentos/"+id, nil)
	if assinaturaDe(r)["estado"] != "pendente" || strings.Contains(r.M()["observacoes"].(string), "Assinado") {
		t.Fatalf("recusas não podem gravar: %s", r.Body)
	}

	// aceite
	r = aceite(h, pub+"/assinar", dados)
	expect(t, r, 200)
	var pubA map[string]any
	r.JSON(&pubA)
	if pubA["estado"] != "assinado" || pubA["nome"] != "Maria da Silva" || pubA["cpf"] != "***.982.247-**" || pubA["ip"] != "" || pubA["hash"] != "" || pubA["pode_assinar"] != false ||
		!strings.HasPrefix(pubA["texto"].(string), "Assinado por Maria da Silva em ") {
		t.Fatalf("resposta ao cliente: %v", pubA)
	}

	// tela interna: selo, IP, navegador, hash e a observação
	r = c.do("GET", "/v1/orcamentos/"+id, nil)
	a = assinaturaDe(r)
	if a["estado"] != "assinado" || a["nome"] != "Maria da Silva" || a["cpf"] != "52998224725" || a["ip"] != "127.0.0.1" || a["user_agent"] != "NavegadorTeste/1.0" ||
		a["hash"] != hash1 || a["hash_atual"] != hash1 || a["versoes"].(float64) != 1 || a["assinado_em"] == nil {
		t.Fatalf("assinatura interna: %v", a)
	}
	obs := r.M()["observacoes"].(string)
	if !strings.HasPrefix(obs, "Entrega em 5 dias úteis\n[Assinado pelo cliente Maria da Silva em ") {
		t.Fatalf("observação: %q", obs)
	}
	// o texto da observação não "altera" o documento: o hash é o mesmo
	var ev []map[string]any
	c.do("GET", "/v1/orcamentos/"+id+"/eventos", nil).JSON(&ev)
	achou := false
	for _, e := range ev {
		if e["acao"] == "assinado" {
			if e["dados"].(map[string]any)["ip"] != "127.0.0.1" {
				t.Fatal("IP falsificado na auditoria")
			}
		}
		achou = achou || e["acao"] == "assinado" && e["canal"] == "link"
	}
	if !achou {
		t.Fatalf("o histórico deveria ter o aceite: %v", ev)
	}
	// impressão A4: o bloco "Aceite eletrônico" tem o aceite completo
	r = c.do("GET", "/v1/orcamentos/"+id+"/impressao", nil)
	expect(t, r, 200)
	if a = assinaturaDe(r); a["estado"] != "assinado" || a["ip"] != "127.0.0.1" || a["hash"] != hash1 {
		t.Fatalf("impressão: %v", a)
	}

	expect(t, aceite(h, pub+"/assinar", dados), 409)
	orc["observacoes"] = obs
	orc["itens"] = []map[string]any{{"item_id": x.arroz, "quantidade": "3"}}
	expect(t, c.do("PUT", "/v1/orcamentos/"+id, orc), 200)
	a = assinaturaDe(c.do("GET", "/v1/orcamentos/"+id, nil))
	dados["hash"] = a["hash_atual"]
	expect(t, aceite(h, pub+"/assinar", dados), 409)

	r = c.do("POST", "/v1/orcamentos/"+id+"/gerar-venda", map[string]any{})
	expect(t, r, 200)
	a = assinaturaDe(r)
	if a["nome"] != "Maria da Silva" || a["assinado_em"] == nil || a["pode_assinar"] != false {
		t.Fatalf("conversao apagou aceite: %v", a)
	}

}

func TestMCPAssinatura(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja MCP Assinatura")
	x := montarVendas(t, c)
	r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	id, tok, sit := r.M()["id"].(string), r.M()["token"].(string), r.M()["situacao"].(map[string]any)["id"].(string)
	ligarAssinatura(t, c, "/v1/situacoes-pedido?etapa=orcamento", "/v1/situacoes-pedido/orcamento/"+sit)

	s := h.sessaoMCP(t, c)
	ctx := context.Background()
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "ver_orcamento", Arguments: map[string]any{"id": id}})
	if res.IsError || !strings.Contains(textoMCP(res), `"estado":"pendente"`) {
		t.Fatalf("ver_orcamento pendente: %s", textoMCP(res))
	}
	hash := assinaturaDe(h.anon().do("GET", "/v1/publico/pedidos/"+tok, nil))["hash_atual"]
	expect(t, aceite(h, "/v1/publico/pedidos/"+tok+"/assinar", map[string]any{"nome": "Ana Paula Lima", "concordo": true, "hash": hash}), 200)
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "ver_orcamento", Arguments: map[string]any{"id": id}})
	if res.IsError || !strings.Contains(textoMCP(res), `"estado":"assinado"`) || !strings.Contains(textoMCP(res), "Assinado por Ana Paula Lima em") {
		t.Fatalf("ver_orcamento assinado: %s", textoMCP(res))
	}
}

func TestAssinaturaConcorrenteCancelado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Assinatura concorrente")
	x := montarVendas(t, c)
	r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-10", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	id, tok := r.M()["id"].(string), r.M()["token"].(string)
	sit := r.M()["situacao"].(map[string]any)["id"].(string)
	ligarAssinatura(t, c, "/v1/situacoes-pedido?etapa=orcamento", "/v1/situacoes-pedido/orcamento/"+sit)
	pub := "/v1/publico/pedidos/" + tok
	hash := assinaturaDe(h.anon().do("GET", pub, nil))["hash_atual"]
	body := map[string]any{"nome": "Cliente Concorrente", "concordo": true, "hash": hash}
	var wg sync.WaitGroup
	results := make(chan int, 2)
	for range 2 {
		wg.Go(func() { results <- aceite(h, pub+"/assinar", body).Status })
	}
	wg.Wait()
	close(results)
	counts := map[int]int{}
	for status := range results {
		counts[status]++
	}
	if counts[200] != 1 || counts[409] != 1 {
		t.Fatalf("concorrencia: %v", counts)
	}
	r = c.do("GET", "/v1/orcamentos/"+id, nil)
	if r.M()["situacao"].(map[string]any)["id"] != sit {
		t.Fatal("aceite mudou situacao")
	}
	var sits []map[string]any
	c.do("GET", "/v1/situacoes-pedido?etapa=orcamento", nil).JSON(&sits)
	var cancel string
	for _, s := range sits {
		if s["nome"] == "Cancelado" {
			cancel = s["id"].(string)
		}
	}
	if cancel == "" {
		t.Fatal("situacao cancelada ausente")
	}
	ligarAssinatura(t, c, "/v1/situacoes-pedido?etapa=orcamento", "/v1/situacoes-pedido/orcamento/"+cancel)
	r = c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-10", "situacao_id": cancel, "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	cancelPub := "/v1/publico/pedidos/" + r.M()["token"].(string)
	body["hash"] = assinaturaDe(h.anon().do("GET", cancelPub, nil))["hash_atual"]
	expect(t, aceite(h, cancelPub+"/assinar", body), 409)
	other, _ := h.empresa("Outra empresa assinatura")
	expect(t, other.do("GET", "/v1/orcamentos/"+id, nil), 404)
}

func TestAssinaturaConvertido(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Aceite convertido")
	x := montarVendas(t, c)
	r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-10", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	id, tok := r.M()["id"].(string), r.M()["token"].(string)
	r = c.do("POST", "/v1/orcamentos/"+id+"/gerar-venda", map[string]any{})
	expect(t, r, 200)
	sit := r.M()["situacao"].(map[string]any)["id"].(string)
	ligarAssinatura(t, c, "/v1/situacoes-pedido?etapa=venda", "/v1/situacoes-pedido/venda/"+sit)
	pub := "/v1/publico/pedidos/" + tok
	a := assinaturaDe(h.anon().do("GET", pub, nil))
	expect(t, aceite(h, pub+"/assinar", map[string]any{"nome": "Cliente Convertido", "concordo": true, "hash": a["hash_atual"]}), 409)
	if a["pode_assinar"] != false {
		t.Fatal("convertido oferece aceite")
	}
}
