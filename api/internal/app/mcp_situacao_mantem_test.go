package app_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

// ROB-147: salvar_situacao_* pelo agente não muda o campo que o pedido não traz. Antes, salvar a situação de pedido sem
// reserva_estoque desligava a reserva e soltava o que estava reservado.

// situacaoNaTela é a situação como a rota HTTP a devolve.
func situacaoNaTela(t *testing.T, c *client, rota, id string) map[string]any {
	t.Helper()
	var l []map[string]any
	c.do("GET", rota, nil).JSON(&l)
	i := slices.IndexFunc(l, func(s map[string]any) bool { return s["id"] == id })
	if i < 0 {
		t.Fatalf("%s não tem %s: %v", rota, id, l)
	}
	return l[i]
}

// soMudou confere que, fora os campos citados (e a data da alteração), a situação ficou igual.
func soMudou(t *testing.T, antes, depois map[string]any, campos ...string) {
	t.Helper()
	for k, v := range antes {
		if k != "atualizado_em" && !slices.Contains(campos, k) && !reflect.DeepEqual(v, depois[k]) {
			t.Errorf("%s mudou sem ser enviado: %v -> %v", k, v, depois[k])
		}
	}
}

func TestMCPSalvarSituacaoPedidoMantemReserva(t *testing.T) {
	h := setup(t)
	r := novoCenarioReserva(t, h, "MCP Reserva Mantida")
	r.ligar(t, true)
	o := r.orcamento(t, r.x.arroz, "2", nil)
	sid := r.x.sitOrc["Concretizado"]
	r.situacao(t, "orcamentos", o["id"].(string), sid)
	const rota = "/v1/situacoes-pedido?etapa=orcamento"
	antes := situacaoNaTela(t, r.c, rota, sid)
	if antes["reserva_estoque"] != true || r.reservado(t, r.x.arroz) != "2" {
		t.Fatalf("o cenário precisa reservar: %v %s", antes, r.reservado(t, r.x.arroz))
	}

	regrasMCP(t, r.c, true, map[string]string{"vendas_compras": "liberar"})
	ag, _ := novoAgente(t, h, r.c, "Agente reserva")
	pid := pendenteDe(t, ag.chama("salvar_situacao_pedido", map[string]any{"etapa": "orcamento", "id": sid, "nome": "Aprovado MCP", "cor": "roxo"}))
	var p struct{ Detalhes []struct{ Campo string } }
	r.c.do("GET", "/v1/aprovacoes-mcp/"+pid, nil).JSON(&p)
	for _, d := range p.Detalhes {
		if d.Campo != "Nome" && d.Campo != "Cor" {
			t.Errorf("campo mantido não aparece como mudança: %v", p.Detalhes)
		}
	}
	if x := r.c.do("POST", "/v1/aprovacoes-mcp/"+pid+"/aprovar", map[string]any{}).M(); x["estado"] != "aprovada" {
		t.Fatalf("o pedido deveria executar: %v", x)
	}
	depois := situacaoNaTela(t, r.c, rota, sid)
	soMudou(t, antes, depois, "nome", "cor")
	if n := r.reservado(t, r.x.arroz); n != "2" {
		t.Fatalf("a reserva deveria continuar: %s", n)
	}

	// desligar de propósito: a situação tem pedidos, então só pela tela
	x := situacaoAprovada(t, r.c, ag, "salvar_situacao_pedido", map[string]any{"etapa": "orcamento", "id": sid, "nome": "Aprovado MCP", "cor": "roxo", "reserva_estoque": false})
	if x["estado"] != "falhou" || !strings.Contains(x["erro_execucao"].(string), "tem pedidos") || r.reservado(t, r.x.arroz) != "2" {
		t.Fatalf("desligar a reserva em uso deveria ser recusado: %v", x)
	}
}

func TestMCPSalvarSituacaoCompraEFinanceiroMantemCampos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Situacao Mantida")
	grupo := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Sem troca de situação", "permissoes": []string{"estoque.compras.ver"}})
	expect(t, grupo, 201)
	bloqueia := []any{grupo.M()["id"]}
	regrasMCP(t, c, true, map[string]string{"estoque": "liberar", "financeiro": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente situações")

	criada := c.do("POST", "/v1/situacoes-compra", map[string]any{"nome": "Travada", "cor": "azul", "lancamento": "nao",
		"exibir_listagem": false, "permite_edicao": false, "grupos_bloqueados": bloqueia})
	expect(t, criada, 201)
	sid := criada.M()["id"].(string)
	antes := situacaoNaTela(t, c, "/v1/situacoes-compra", sid)
	mapaMCP(t, ag, "salvar_situacao_compra", map[string]any{"id": sid, "nome": "Travada MCP", "cor": "azul", "lancamento": "nao"})
	soMudou(t, antes, situacaoNaTela(t, c, "/v1/situacoes-compra", sid), "nome")

	criada = c.do("POST", "/v1/financeiro/situacoes", map[string]any{"nome": "Quitada travada", "cor": "verde", "quitado": true,
		"exibir_listagem": false, "permite_edicao": false, "grupos_bloqueados": bloqueia})
	expect(t, criada, 201)
	sid = criada.M()["id"].(string)
	antes = situacaoNaTela(t, c, "/v1/financeiro/situacoes", sid)
	aprovadaOK(t, c, ag, "salvar_situacao_financeiro", map[string]any{"id": sid, "nome": "Quitada MCP", "cor": "verde"})
	soMudou(t, antes, situacaoNaTela(t, c, "/v1/financeiro/situacoes", sid), "nome")
}
