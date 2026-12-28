package notas

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/perms"
)

func (s *Service) registrarEntradaXML(api huma.API, sec []map[string][]string) {
	op := huma.Operation{
		OperationID: OperacaoEntradaXML, Method: http.MethodPost, Path: "/fiscal/notas-compras/xml", Tags: []string{"Fiscal: Notas de compras"}, Security: sec,
		Summary:       "Receber o XML de uma NF-e de fornecedor (idempotente pela chave de acesso)",
		Description:   "Corpo: o XML (application/xml) ou JSON {\"xml\": \"<nfeProc>…\"}. Exige nfeProc autorizado. A API REST aceita até 5 MiB de XML e 32 MiB no corpo HTTP, incluindo escapes JSON. No MCP, a ferramenta receber_xml_nota_compra aceita até 3 MiB de XML em um corpo JSON-RPC de até 4 MiB, incluindo escapes JSON. Aceita sessão, chave de API ou OAuth com permissão fiscal.compras.importar (escopo mcp:write nas integrações). 200: devolve a nota criada ou já existente. 409: a chave já existe com outro XML. 422: XML inválido. 500: falha na gravação.",
		DefaultStatus: http.StatusOK,
		Errors:        []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict, http.StatusRequestEntityTooLarge, http.StatusUnprocessableEntity, http.StatusInternalServerError},
		MaxBodyBytes:  maxCorpoEntradaXML,
		Middlewares: huma.Middlewares{func(ctx huma.Context, next func(huma.Context)) {
			// O Huma já autenticou a chamada e ainda não leu o corpo.
			if err := perms.Require(ctx.Context(), permissaoEntradaXML); err != nil {
				_ = huma.WriteErr(api, ctx, http.StatusForbidden, err.Error())
				return
			}
			next(ctx)
		}},
		RequestBody: &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{
			// Só tipos "binary": o Huma não valida nem decodifica o corpo (a leitura do XML e do JSON é do service).
			"application/xml":  {Schema: &huma.Schema{Type: "string", Format: "binary", Description: "XML da NF-e (nfeProc autorizado)"}},
			"application/json": {}, // alternativa {"xml": "<nfeProc>…"}; sem schema, para o Huma não validar o corpo
		}},
	}
	huma.Register(api, op, func(ctx context.Context, in *XMLEntradaIn) (*struct{ Body NotaCompraRecebida }, error) {
		xml, err := in.xml()
		if err != nil {
			return nil, httpapi.Err(ctx, err)
		}
		res, err := s.ReceberXMLNotaCompra(ctx, "", xml)
		if err != nil {
			return nil, httpapi.Err(ctx, err)
		}
		return &struct{ Body NotaCompraRecebida }{Body: res}, nil
	})
}
