package app_test

import (
	"fmt"
	"strings"
	"testing"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/mail/mailtest"
)

// MCP-55: as ferramentas novas do Financeiro chamam o mesmo service das rotas HTTP; cancelar (risco alto) espera uma pessoa quando a classe pede, e o Pix
// da cobrança nunca sai direto (mesmo com a classe em «liberar»). Nenhum e-mail real: o SMTP é o falso do mailtest, e o cliente é @nitrous.test.
func TestFinanceiroMCPParidadePorOperacao(t *testing.T) {
	smtp := servidorFalso(t, mailtest.Opcoes{})
	h := setupCfg(t, func(c *config.Config) {
		c.SMTPAddr = fmt.Sprintf("%s:%d", smtp.Host, smtp.Porta)
		c.SMTPFrom = "envio@nitrous.test"
	})
	c, _ := h.empresa("Financeiro MCP paridade")
	fin := montarFin(t, c)
	regrasMCP(t, c, true, map[string]string{"financeiro": "liberar", "sistema": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente paridade financeiro")

	r := c.do("POST", "/v1/financeiro/contas-a-pagar", fin.pagar(nil))
	expect(t, r, 201)
	pagar := r.M()["id"].(string)

	// Leituras e a anotação (risco baixo, classe liberada) vão ao mesmo service da tela.
	if res := ag.chama("ver_lancamento", map[string]any{"tipo": "pagar", "id": pagar}); res.IsError || !strings.Contains(textoMCP(res), "Aluguel") {
		t.Fatalf("ver_lancamento deve devolver a conta: %s", textoMCP(res))
	}
	if res := ag.chama("anotar_lancamento", map[string]any{"tipo": "pagar", "id": pagar, "texto": "Conferir com o fornecedor"}); res.IsError {
		t.Fatalf("anotar_lancamento: %s", textoMCP(res))
	}
	if res := ag.chama("listar_anotacoes_lancamento", map[string]any{"tipo": "pagar", "id": pagar}); res.IsError || !strings.Contains(textoMCP(res), "Conferir com o fornecedor") {
		t.Fatalf("listar_anotacoes_lancamento deve trazer a anotação: %s", textoMCP(res))
	}
	if res := ag.chama("eventos_lancamento", map[string]any{"tipo": "pagar", "id": pagar}); res.IsError {
		t.Fatalf("eventos_lancamento: %s", textoMCP(res))
	}
	if res := ag.chama("ver_lancamento", map[string]any{"tipo": "pagar", "id": "nao-e-uuid"}); !res.IsError {
		t.Fatalf("id malformado deve ser recusado: %s", textoMCP(res))
	}

	// Cancelar com a classe pedindo: fica pendente, a conta segue como está, e rejeitar não cancela.
	regrasMCP(t, c, true, map[string]string{"financeiro": "pedir", "sistema": "liberar"})
	pedido := pendenteDe(t, ag.chama("cancelar_lancamento", map[string]any{"tipo": "pagar", "id": pagar}))
	semCancelar := func(quando string) {
		t.Helper()
		var l map[string]any
		r := c.do("GET", "/v1/financeiro/contas-a-pagar/"+pagar, nil)
		expect(t, r, 200)
		r.JSON(&l)
		// o campo cancelado_em vem sempre na resposta (nulo na conta em aberto)
		if l["cancelado_em"] != nil || l["situacao"] == "cancelado" {
			t.Fatalf("a conta não pode estar cancelada %s: %v", quando, l)
		}
	}
	semCancelar("antes da aprovação")
	expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/rejeitar", map[string]any{"motivo": "Teste sem cancelar"}), 200)
	semCancelar("depois da rejeição")

	// O Pix da cobrança: mesmo com a classe liberada, só pela fila; nenhum e-mail sai antes (nem depois de rejeitar).
	regrasMCP(t, c, true, map[string]string{"financeiro": "liberar", "sistema": "liberar"})
	r = c.do("POST", "/v1/financeiro/contas-a-receber", fin.receber(nil))
	expect(t, r, 201)
	receber := r.M()["id"].(string)
	pedido = pendenteDe(t, ag.chama("enviar_pix_conta_a_receber", map[string]any{"id": receber, "para": "cliente-pix@nitrous.test"}))
	if n := len(smtp.Mensagens()); n != 0 {
		t.Fatalf("o Pix não pode sair antes da aprovação: %d mensagens", n)
	}
	expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/rejeitar", map[string]any{"motivo": "Teste sem envio"}), 200)
	if n := len(smtp.Mensagens()); n != 0 {
		t.Fatalf("pedido rejeitado não manda e-mail: %d mensagens", n)
	}
}
