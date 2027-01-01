package app_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

// SAAS-03: com o bloqueio ativado e a empresa fora do plano, excluir, cancelar, encerrar, consultar, revogar, pausar e as obrigações sobre
// documento já emitido passam pela conferência do plano. Os corpos são válidos e os registros não existem: quem passou responde 404 ou 409;
// o que continua bloqueado responde 403 servico-nao-contratado.
func TestBloqueioNaoImpedeRetirarNemConsultar(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Bloqueio Retirada")
	id := empresaDe(t, h, "Bloqueio Retirada")
	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar", "sistema": "liberar"})
	agente := h.sessaoMCP(t, c, "mcp:write")
	compromisso := map[string]any{"tipo": "compromisso", "titulo": "Anterior ao bloqueio", "inicio": "2031-03-10T12:00:00-03:00"}
	r := c.do("POST", "/v1/agenda/itens", compromisso)
	expect(t, r, 201)
	item := r.M()["id"].(string)
	foraDoPlano(t, h, id)
	ligarBloqueio(t, h)
	x := uuid.NewString()

	// o controle: criar continua recusado
	if r := c.do("POST", "/v1/agenda/itens", compromisso); r.Status != 403 || r.M()["type"] != "/problemas/servico-nao-contratado" {
		t.Fatalf("criar deveria continuar recusado: %d %s", r.Status, r.Body)
	}

	justificativa := "cancelamento pedido pelo cliente"
	for _, p := range []struct {
		nome, metodo, rota string
		corpo              any
	}{
		{"cancelar NFS-e", "POST", "/v1/fiscal/nfse/" + x + "/cancelar", map[string]any{"justificativa": justificativa, "motivo": 2}},
		{"consultar NFS-e", "POST", "/v1/fiscal/nfse/" + x + "/consultar", nil},
		{"consultar NF-e", "POST", "/v1/fiscal/nfe/" + x + "/consultar", nil},
		{"carta de correção", "POST", "/v1/fiscal/nfe/" + x + "/carta-correcao", map[string]any{"texto": "corrigir o endereço de entrega"}},
		{"encerrar MDF-e", "POST", "/v1/fiscal/mdfe/" + x + "/encerrar", map[string]any{"uf": "BA", "municipio_codigo": "2927408"}},
		{"consultar MDF-e", "POST", "/v1/fiscal/mdfe/" + x + "/consultar", nil},
		{"cancelar lote de notas", "POST", "/v1/fiscal/notas-lote/" + x + "/cancelar", nil},
		{"revogar link da NF-e", "DELETE", "/v1/fiscal/nfe/" + x + "/link", nil},
		{"revogar link da NFS-e", "DELETE", "/v1/fiscal/nfse/" + x + "/link", nil},
		{"pausar anúncio", "POST", "/v1/canais/anuncios/" + x + "/pausar", map[string]any{"pausada": true}},
		{"excluir item de agenda", "DELETE", "/v1/agenda/itens/" + item, nil},
		{"cancelar rota", "DELETE", "/v1/rotas-visita/" + x, nil},
		{"excluir ponto de partida", "DELETE", "/v1/rotas-visita/ancoras/" + x, nil},
		{"excluir promoção", "DELETE", "/v1/marketing/campanhas/" + x, nil},
		{"ler conversa do Assistente", "GET", "/v1/ia/conversas/" + x, nil},
	} {
		r := c.do(p.metodo, p.rota, p.corpo)
		// 405 e 422 indicariam rota ou corpo errados no teste, e a conferência não seria exercitada
		if r.Status == 403 || r.Status == 405 || r.Status == 422 || strings.Contains(string(r.Body), "servico-nao-contratado") {
			t.Errorf("%s (%s %s): %d %s", p.nome, p.metodo, p.rota, r.Status, r.Body)
		}
	}

	// MCP: consultar e pausar passam; retomar não
	for _, p := range []struct {
		ferramenta string
		args       map[string]any
		recusada   bool
	}{
		{"consultar_mdfe", map[string]any{"id": x}, false},
		{"pausar_anuncio_canal", map[string]any{"anuncio_id": x, "pausada": true}, false},
		{"pausar_anuncio_canal", map[string]any{"anuncio_id": x, "pausada": false}, true},
	} {
		_, err := chamarMCP(agente, p.ferramenta, p.args)
		if err != nil && strings.Contains(err.Error(), "validating") { // argumento errado no teste não exercita a conferência
			t.Fatalf("%s %v: %v", p.ferramenta, p.args, err)
		}
		if recusada := err != nil && strings.Contains(err.Error(), "não está incluído no plano"); recusada != p.recusada {
			t.Errorf("%s %v: recusada pelo plano = %v, esperava %v (%v)", p.ferramenta, p.args, recusada, p.recusada, err)
		}
	}
}

// O porteiro da aprovação não trata o plano como falta de permissão numa ferramenta que retira: com a regra «pedir», a exclusão continua
// pedindo aprovação em vez de passar direto para o serviço, que a aceitaria.
func TestBloqueioNaoDispensaAprovacaoDeRetirada(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Bloqueio Aprovacao")
	id := empresaDe(t, h, "Bloqueio Aprovacao")
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(nil)), 200)
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(nil)), 200)
	r := c.do("POST", "/v1/fiscal/nfse/atividades", map[string]any{"nome": "Instalação de redes", "codigo_tributacao": "010101", "aliquota_iss": "3.50"})
	expect(t, r, 201)
	atividade := r.M()["id"].(string)
	regrasMCP(t, c, true, map[string]string{"fiscal": "pedir"})
	ag, _ := novoAgente(t, h, c, "Agente do bloqueio")
	foraDoPlano(t, h, id)
	ligarBloqueio(t, h)

	pedido := pendenteDe(t, ag.chama("excluir_atividade_servico", map[string]any{"id": atividade}))
	expect(t, c.do("GET", "/v1/fiscal/nfse/atividades/"+atividade, nil), 200) // nada foi excluído sem a aprovação
	aprovarPedidoMCP(t, c, pedido)
	expect(t, c.do("GET", "/v1/fiscal/nfse/atividades/"+atividade, nil), 404)
}
