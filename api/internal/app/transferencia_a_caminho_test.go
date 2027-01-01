package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// EST-09: «a caminho» na grade de saldo e o aviso «transferência chegando» no sino da loja de destino.

func avisosChegando(t *testing.T, h *harness, nomeUsuario string) (total, naoLidos int) {
	t.Helper()
	err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*), count(*) FILTER (WHERE n.lida_em IS NULL) FROM notificacoes n JOIN users u ON u.id = n.user_id
		WHERE n.aviso = 'transferencia_chegando' AND u.nome = $1`, nomeUsuario).Scan(&total, &naoLidos)
	if err != nil {
		t.Fatal(err)
	}
	return
}

func TestTransferenciaAvisaALojaDeDestino(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Chegando Rede")
	// o usuário só da loja de destino (B)
	usuarioComLojas(t, h, x.admin, "So B", gruposAmplos, []string{x.lojaB})
	b := carregarBase(t, x.admin)
	r := x.admin.do("POST", "/v1/produtos", produto(b, "Detergente", map[string]any{"lojas": []map[string]string{{"loja_id": x.lojaA, "atual": "30"}}}))
	expect(t, r, 201)
	item := r.M()["id"].(string)
	nova := func(q string) string {
		r := x.admin.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": x.lojaA, "loja_destino_id": x.lojaB, "itens": []map[string]any{{"item_id": item, "quantidade": q}}})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}

	// modo desligado: nada a caminho e nenhum aviso
	nova("1")
	var ac []map[string]any
	x.admin.do("GET", "/v1/transferencias-a-caminho?item_id="+item, nil).JSON(&ac)
	if len(ac) != 0 {
		t.Fatalf("modo desligado não tem a caminho: %v", ac)
	}
	for _, u := range []string{"Usuário So B", "Usuário So A", "Usuário Ambas"} {
		if tot, _ := avisosChegando(t, h, u); tot != 0 {
			t.Fatalf("modo desligado não avisa (%s): %d", u, tot)
		}
	}

	ligarTransito(t, x.admin)
	id := nova("5")
	// a caminho aparece, com o número da transferência
	x.admin.do("GET", "/v1/transferencias-a-caminho?item_id="+item, nil).JSON(&ac)
	if len(ac) != 1 || ac[0]["loja_id"] != x.lojaA || ac[0]["quantidade"] != "5" || len(ac[0]["numeros"].([]any)) != 1 {
		t.Fatalf("a caminho: %v", ac)
	}
	// o aviso vai só a quem acessa a loja de destino (B): o usuário só da A não recebe
	if tot, nl := avisosChegando(t, h, "Usuário So B"); tot != 1 || nl != 1 {
		t.Fatalf("loja de destino deveria receber: %d/%d", tot, nl)
	}
	if tot, _ := avisosChegando(t, h, "Usuário Ambas"); tot != 1 {
		t.Fatalf("quem acessa as duas lojas recebe: %d", tot)
	}
	if tot, _ := avisosChegando(t, h, "Usuário So A"); tot != 0 {
		t.Fatalf("loja de origem não recebe o aviso do destino: %d", tot)
	}

	// MCP: mesmo número
	s := h.sessaoMCP(t, x.admin)
	res, _ := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "listar_transferencias_a_caminho", Arguments: map[string]any{"item_id": item}})
	if res.IsError || !strings.Contains(textoMCP(res), `"quantidade":"5"`) {
		t.Fatalf("listar_transferencias_a_caminho: %v", res.Content)
	}

	// recebida: some da posição e o aviso resolve sozinho
	expect(t, x.admin.do("POST", "/v1/transferencias/"+id+"/receber", map[string]any{}), 200)
	x.admin.do("GET", "/v1/transferencias-a-caminho?item_id="+item, nil).JSON(&ac)
	if len(ac) != 0 {
		t.Fatalf("recebida sai do a caminho: %v", ac)
	}
	if tot, nl := avisosChegando(t, h, "Usuário So B"); tot != 1 || nl != 0 {
		t.Fatalf("o aviso deveria resolver no recebimento: %d/%d", tot, nl)
	}

	// cancelada também resolve
	id = nova("2")
	if _, nl := avisosChegando(t, h, "Usuário So B"); nl != 1 {
		t.Fatalf("novo aviso: %d", nl)
	}
	expect(t, x.admin.do("POST", "/v1/transferencias/"+id+"/cancelar", nil), 200)
	if _, nl := avisosChegando(t, h, "Usuário So B"); nl != 0 {
		t.Fatalf("cancelada resolve o aviso: %d", nl)
	}
}
