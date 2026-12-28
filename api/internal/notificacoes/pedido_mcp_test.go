package notificacoes

// TEST-125: quem recebe e o que diz o aviso de um pedido de agente (MCP) que espera aprovação. Sem banco.

import (
	"reflect"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/eventos"
)

func TestMontarPedidoMCP(t *testing.T) {
	pedido, dono := uuid.New(), uuid.New()
	link := "/configuracoes/aprovacoes-mcp/" + pedido.String()
	// as chaves são as que o service da aprovação MCP publica
	carga := func(extra map[string]any) map[string]any {
		c := map[string]any{"titulo": "Excluir produto", "agente": "Assistente", "risco": "medio", "solicitante_usuario_id": dono.String()}
		for k, v := range extra {
			c[k] = v
		}
		return c
	}
	base := func(p pronto) pronto {
		p.categoria, p.link = CatSistema, link
		return p
	}
	pedida := base(pronto{aviso: McpPedida, titulo: "Aprovação pedida: Excluir produto", texto: "Assistente solicita salvar estes dados e aguarda aprovação."})
	decidida := func(titulo, texto, importancia string) pronto {
		return base(pronto{aviso: McpDecidida, titulo: titulo, texto: texto, importancia: importancia, so: []uuid.UUID{dono}})
	}
	com := func(p pronto, muda func(*pronto)) pronto { muda(&p); return p }
	for _, c := range []struct {
		nome  string
		tipo  string
		carga map[string]any
		quer  pronto
		envia bool
	}{
		{"pedido novo", eventos.McpPedidoSolicitado, carga(map[string]any{"dono_nao_aprova": false}), pedida, true},
		{"risco alto é crítico", eventos.McpPedidoSolicitado, carga(map[string]any{"risco": "alto"}), com(pedida, func(p *pronto) { p.importancia = ImpCritica }), true},
		{"quem conectou o agente não aprova o próprio", eventos.McpPedidoSolicitado, carga(map[string]any{"dono_nao_aprova": true}), com(pedida, func(p *pronto) { p.menos = dono }), true},
		{"pedido sem dono vai a todos que aprovam", eventos.McpPedidoSolicitado, carga(map[string]any{"solicitante_usuario_id": nil, "dono_nao_aprova": true}), pedida, true},
		{"aprovado", eventos.McpPedidoAprovado, carga(map[string]any{"decisor": "Maria"}), decidida("Aprovado e executado: Excluir produto", "Aprovado por Maria.", ""), true},
		{"rejeitado sem motivo", eventos.McpPedidoRejeitado, carga(map[string]any{"decisor": "Maria", "motivo": "  "}),
			decidida("Rejeitado: Excluir produto", "Rejeitado por Maria.", ImpAtencao), true},
		{"rejeitado com motivo", eventos.McpPedidoRejeitado, carga(map[string]any{"decisor": "Maria", "motivo": "Produto ainda vende."}),
			decidida("Rejeitado: Excluir produto", "Rejeitado por Maria. Motivo: Produto ainda vende.", ImpAtencao), true},
		{"expirado", eventos.McpPedidoExpirado, carga(nil),
			decidida("Expirou sem decisão: Excluir produto", "Não houve decisão no prazo; o agente precisa solicitar novamente.", ImpAtencao), true},
		{"falhou", eventos.McpPedidoFalhou, carga(map[string]any{"erro": "O produto tem vendas."}),
			decidida("Aprovado, mas não executou: Excluir produto", "O produto tem vendas.", ImpAtencao), true},
		{"decidido sem dono não avisa ninguém", eventos.McpPedidoAprovado, carga(map[string]any{"solicitante_usuario_id": nil}), base(pronto{aviso: McpDecidida}), false},
		{"dono ilegível não avisa ninguém", eventos.McpPedidoRejeitado, carga(map[string]any{"solicitante_usuario_id": "x"}), base(pronto{aviso: McpDecidida}), false},
	} {
		got, envia, err := montarPedidoMCP(eventos.EventoSistema{Tipo: c.tipo, AgregadoID: pedido}, c.carga, pronto{})
		if err != nil || envia != c.envia {
			t.Errorf("%s: envia=%v err=%v", c.nome, envia, err)
		}
		if !reflect.DeepEqual(got, c.quer) {
			t.Errorf("%s:\n got %+v\nquer %+v", c.nome, got, c.quer)
		}
	}
}
