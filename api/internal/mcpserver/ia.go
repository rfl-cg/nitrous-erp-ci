package mcpserver

import (
	"context"
	"nitrous/api/internal/iagasto"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/perms"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/assistente"
	"nitrous/api/internal/iaresumo"
	"nitrous/api/internal/platform/acesso"
)

type ListarAcoesIAIn struct {
	Estado string `json:"estado,omitempty" jsonschema:"proposta, confirmada, cancelada, expirada ou falhou (vazio: todas)"`
}

type ListarAcoesIAOut struct {
	Itens []assistente.IAAcao `json:"itens"`
}

// addIA (IA-01): agentes leem o gasto de IA e as ações que o Assistente propôs. NÃO existe ferramenta para confirmar: confirmar é só
// de uma pessoa logada, pelo cartão na tela (a rota recusa chave de API e OAuth).
func addIA(b *builder, d Deps) {
	b.em(acesso.IASistema)
	def(b, &mcp.Tool{Name: "uso_ia", Description: "Uso de IA agregado por pessoa, grupo, canal ou origem. Não inclui conversas.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(ctx context.Context, in assistente.FiltroUsoIA) (iagasto.RelatorioUsoIA, error) {
		if err := perms.Require(ctx, "ia.ver"); err != nil {
			return iagasto.RelatorioUsoIA{}, err
		}
		return d.IA.RelatorioUso(ctx, in)
	}, exigeAcao("ia.ver"))
	def(b, &mcp.Tool{Name: "meu_uso_ia", Description: "Uso de IA do usuário conectado (ou do criador da chave): gasto no dia e no mês, os tetos e sua origem, conversas, propostas e a retenção do histórico. Não inclui o conteúdo de conversas.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}, func(ctx context.Context, in assistente.FiltroMeuUsoIA) (iagasto.UsoPessoalIA, error) {
		return d.IA.MeuUso(ctx, in.De, in.Ate)
	}, exigeAcao("ia.usar|ia.ver"))
	def(b, &mcp.Tool{Name: "ia_uso", Description: "Mostra o gasto de IA de hoje da empresa, o teto diário (em micro-dólares: 1.000.000 = US$ 1,00) e o saldo disponível. Traz também o modelo do Assistente e o esforço de raciocínio em vigor (o esforço é alterado apenas por um usuário, nas configurações do Assistente).", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ struct{}) (assistente.IAUso, error) { return d.IA.Uso(ctx) })
	def(b, &mcp.Tool{Name: "listar_provedores_ia", Description: "Lista os provedores de IA que o ERP suporta, o modelo de cada um e se há chave configurada no servidor (a chave nunca aparece).", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ struct{}) (ItensOut[ai.ProviderInfo], error) {
			return ItensOut[ai.ProviderInfo]{Itens: d.IA.Provedores()}, nil
		})
	def(b, &mcp.Tool{Name: "listar_acoes_ia", Description: "Lista as ações que o Assistente de IA do ERP propôs (conta, orçamento, cadastro, cotação, ajuste de estoque) com o estado: proposta, confirmada, cancelada, expirada ou falhou. Somente leitura: a confirmação de uma ação é feita por um usuário, no cartão da tela. Chaves de API veem apenas o resumo.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, in ListarAcoesIAIn) (ListarAcoesIAOut, error) {
			itens, err := d.IA.ListarAcoes(ctx, in.Estado)
			return ListarAcoesIAOut{Itens: itens}, err
		})
	if d.IAResumo != nil {
		def(b, &mcp.Tool{Name: "ia_resumo_ultimo", Description: "Mostra o último resumo diário (IA-03) do dono da chave: itens que exigem atenção hoje (contas atrasadas e a vencer, estoque abaixo do mínimo, notas com problema, vendas fora do padrão, clientes sem comprar), apenas com o que as permissões e lojas dele liberam. Os números vêm do sistema; a IA apenas redige as frases. Somente leitura.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
			func(ctx context.Context, _ struct{}) (iaresumo.IAResumo, error) { return d.IAResumo.Ultimo(ctx) })
	}
}

// A listagem e a chamada usam o mesmo principal. Preserva a paginação do SDK.
func listarPerfilIA(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		r, err := next(ctx, method, req)
		if err != nil || method != "tools/list" {
			return r, err
		}
		lr, ok := req.(*mcp.ListToolsRequest)
		if !ok {
			return r, nil
		}
		lista, ok := r.(*mcp.ListToolsResult)
		if !ok {
			return r, nil
		}
		pctx, err := principal(ctx, &mcp.CallToolRequest{Extra: lr.Extra})
		if err != nil {
			return r, nil
		}
		if authctx.Atual(pctx).Canal == acesso.CanalMCP {
			if err := acesso.ExigirCanalMCP(pctx); err != nil {
				return nil, err
			}
		}
		if acesso.ModoEm(authctx.Atual(pctx).AcessoModos, "ia") == acesso.ModoCompat {
			return r, nil
		}
		out := *lista
		out.Tools = make([]*mcp.Tool, 0, len(lista.Tools))
		for _, t := range lista.Tools {
			if acesso.ExigirFerramentaIA(pctx, acesso.IATipoFerramenta, t.Name) != nil {
				continue
			}
			if t.Annotations == nil || !t.Annotations.ReadOnlyHint {
				if !temEscopoDeEscrita(pctx) || acesso.ExigirFerramentaIA(pctx, acesso.IATipoProposta, t.Name) != nil {
					continue
				}
			}
			out.Tools = append(out.Tools, t)
		}
		return &out, nil
	}
}
