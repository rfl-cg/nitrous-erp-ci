package app_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

// MCP-58: as ferramentas novas de Canais de venda chamam o mesmo service das rotas HTTP. As leituras e as escritas pequenas (resposta rápida, pausar um
// anúncio) seguem a classe (liberada); conciliar o repasse e o lote que PAUSA anúncios esperam uma pessoa aprovar (mesmo com a classe liberada) e nada
// muda até lá. Nenhuma chamada real a canal: o conector é o falso do cenário, e os dados são de @nitrous.test.
func TestCanaisMCPParidadePorOperacao(t *testing.T) {
	h := setup(t)
	x := novoCenarioCanais(t, h, "Canais MCP paridade")
	conta := x.contaPronta(t, "V1")
	anuncio := semearAnuncio(t, h, x, conta, "N1", nil)
	regrasMCP(t, x.c, true, map[string]string{"sistema": "liberar", "financeiro": "liberar"})
	ag, _ := novoAgente(t, h, x.c, "Agente paridade canais")

	// Leituras: o mesmo service da tela.
	for _, caso := range []struct {
		nome string
		args map[string]any
		quer string
	}{
		{"ver_anuncio_canal", map[string]any{"anuncio_id": anuncio.String()}, "N1"},
		{"ver_conta_canal", map[string]any{"conta_id": conta.String()}, conta.String()},
		{"listar_canais_disponiveis", map[string]any{}, "itens"},
		{"ver_config_conta_canal", map[string]any{"conta_id": conta.String(), "tipo": "conta"}, "conta"},
		{"ver_config_conta_canal", map[string]any{"conta_id": conta.String(), "tipo": "pedidos"}, "pedidos"},
		{"ver_config_conta_canal", map[string]any{"conta_id": conta.String(), "tipo": "tarifas"}, "tarifas"},
		{"resumo_perguntas_canais", map[string]any{}, "sem_resposta"},
		{"listar_publicacoes_canais", map[string]any{}, "itens"},
	} {
		if res := ag.chama(caso.nome, caso.args); res.IsError || !strings.Contains(textoMCP(res), caso.quer) {
			t.Errorf("%s %v deve devolver %q: %s", caso.nome, caso.args, caso.quer, textoMCP(res))
		}
	}
	if res := ag.chama("ver_anuncio_canal", map[string]any{"anuncio_id": "nao-e-uuid"}); !res.IsError {
		t.Errorf("id malformado deve ser recusado: %s", textoMCP(res))
	}
	if res := ag.chama("ver_config_conta_canal", map[string]any{"conta_id": conta.String(), "tipo": "outro"}); !res.IsError {
		t.Errorf("tipo inválido deve ser recusado: %s", textoMCP(res))
	}
	// A conta de outra empresa não aparece: o service confere a empresa.
	if res := ag.chama("ver_conta_canal", map[string]any{"conta_id": uuid.NewString()}); !res.IsError {
		t.Errorf("conta que não é da empresa deve ser recusada: %s", textoMCP(res))
	}

	// Resposta rápida: criar, editar e excluir pelo mesmo service (classe liberada).
	res := ag.chama("salvar_resposta_rapida_canal", map[string]any{"titulo": "Pronta entrega", "texto": "Sim, temos pronta entrega."})
	if res.IsError || !strings.Contains(textoMCP(res), "Pronta entrega") {
		t.Fatalf("salvar_resposta_rapida_canal: %s", textoMCP(res))
	}
	var lista []map[string]any
	x.c.do("GET", "/v1/canais/respostas-rapidas", nil).JSON(&lista)
	if len(lista) != 1 {
		t.Fatalf("a resposta rápida deveria existir pela rota HTTP: %v", lista)
	}
	id := lista[0]["id"].(string)
	if res := ag.chama("salvar_resposta_rapida_canal", map[string]any{"id": id, "titulo": "Pronta entrega 2", "texto": "Sim, temos."}); res.IsError {
		t.Fatalf("editar resposta rápida: %s", textoMCP(res))
	}
	if res := ag.chama("excluir_resposta_rapida_canal", map[string]any{"id": id}); res.IsError {
		t.Fatalf("excluir resposta rápida: %s", textoMCP(res))
	}
	lista = nil
	x.c.do("GET", "/v1/canais/respostas-rapidas", nil).JSON(&lista)
	if len(lista) != 0 {
		t.Fatalf("a resposta rápida deveria ter sido excluída: %v", lista)
	}

	// Pausar um anúncio segue a classe; o lote que pausa só pela fila e nada muda até a aprovação.
	pausada := func() bool {
		var a map[string]any
		x.c.do("GET", "/v1/canais/anuncios/"+anuncio.String(), nil).JSON(&a)
		return a["sync_pausada"] == true
	}
	if res := ag.chama("pausar_anuncio_canal", map[string]any{"anuncio_id": anuncio.String(), "pausada": true}); res.IsError || !pausada() {
		t.Fatalf("pausar_anuncio_canal deve pausar pelo service: %s", textoMCP(res))
	}
	if res := ag.chama("pausar_anuncio_canal", map[string]any{"anuncio_id": anuncio.String(), "pausada": false}); res.IsError || pausada() {
		t.Fatalf("pausar_anuncio_canal com false deve retomar: %s", textoMCP(res))
	}
	pedido := pendenteDe(t, ag.chama("lote_anuncios_canais", map[string]any{"anuncio_ids": []string{anuncio.String()}, "acao": "pausar"}))
	if pausada() {
		t.Fatal("o lote não pode pausar antes da aprovação")
	}
	expect(t, x.c.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/rejeitar", map[string]any{"motivo": "Teste sem pausar"}), 200)
	if pausada() {
		t.Fatal("pedido rejeitado não pausa o anúncio")
	}
	if res := ag.chama("lote_anuncios_canais", map[string]any{"anuncio_ids": []string{anuncio.String()}, "acao": "retomar"}); res.IsError {
		t.Fatalf("o lote com retomar segue a classe e roda direto: %s", textoMCP(res))
	}

	// Conciliar o repasse mexe em dinheiro: só pela fila, mesmo com a classe liberada.
	pedido = pendenteDe(t, ag.chama("conciliar_repasse_canal", map[string]any{"repasse_id": uuid.NewString()}))
	expect(t, x.c.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/rejeitar", map[string]any{"motivo": "Teste sem conciliar"}), 200)
}
