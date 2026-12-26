package mcpserver

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/authctx"
)

// TROCA-LOJA-63: a resposta de uma ferramenta que grava num módulo por loja diz em qual loja a sessão do agente está. Vai num recurso
// embutido, depois da resposta de sempre: o conteúdo estruturado não muda e quem junta os blocos de texto continua lendo só o JSON.

// moduloSemLoja são os módulos cujas gravações não usam a loja da sessão.
func moduloSemLoja(m acesso.ModuloIA) bool {
	switch m {
	case acesso.IACadastros, acesso.IAItens, acesso.IASistema, acesso.IANucleo:
		return true
	}
	return false
}

// anotarLoja acrescenta a loja da sessão à resposta que gravou. Fica por dentro da aprovação: o pedido pendente, que não grava, passa
// sem a linha.
func (b *builder) anotarLoja(lojas func(context.Context) ([]iam.Loja, error)) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			res, err := next(ctx, method, req)
			cr, ok := req.(*mcp.CallToolRequest)
			if err != nil || method != "tools/call" || !ok || cr.Params == nil || !b.porLoja[cr.Params.Name] {
				return res, err
			}
			r, ok := res.(*mcp.CallToolResult)
			if !ok || r == nil || r.IsError {
				return res, err
			}
			pctx, e := principal(ctx, cr)
			if e != nil {
				return res, err
			}
			id := authctx.Atual(pctx).LojaID
			ls, e := lojas(pctx)
			if e != nil {
				return res, err // melhor-esforço: a gravação já aconteceu; a falta da linha não pode virar erro
			}
			for _, l := range ls {
				if l.ID == id {
					r.Content = append(r.Content, &mcp.EmbeddedResource{Resource: &mcp.ResourceContents{
						URI: "nitrous://lojas/" + l.ID.String(), MIMEType: "text/plain",
						Text: fmt.Sprintf("Loja desta sessão: %s (id %s). Registro novo sem loja informada é gravado nela.", l.Nome, l.ID),
					}})
				}
			}
			return res, err
		}
	}
}
