package relatorios

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

// ---- HTTP ----

func (s *Service) registrarCarteira(api huma.API) {
	sec := httpapi.Bearer
	tag := []string{"Relatórios"}
	huma.Register(api, huma.Operation{OperationID: "carteira-em-risco", Method: http.MethodGet, Path: "/clientes/carteira-em-risco", Summary: "Clientes que pararam de comprar no ritmo deles (ciclo, dias sem comprar, nível e valor em risco)", Tags: tag, Security: sec},
		func(ctx context.Context, in *struct {
			VendedorID string `query:"vendedor_id" doc:"Vendedor da carteira"`
			LojaID     string `query:"loja_id" doc:"Loja da última compra, ou todas (padrão: todas)"`
			Nivel      string `query:"nivel" enum:"atencao,risco,perdido," doc:"Vazio = os três níveis"`
			Sort       string `query:"sort" enum:"valor_em_risco,cliente,nivel,ultima_compra,dias,ciclo,ticket,loja,vendedor," doc:"Padrão: valor_em_risco"`
			Order      string `query:"order" enum:"asc,desc,"`
			Page       int    `query:"page" default:"1" minimum:"1"`
			PerPage    int    `query:"per_page" default:"25" minimum:"1" maximum:"500"`
		}) (*struct{ Body CarteiraResultado }, error) {
			desc := in.Order != "asc"
			if in.Sort != "" && in.Sort != "valor_em_risco" && in.Order == "" {
				desc = false
			}
			r, err := s.CarteiraEmRisco(ctx, FiltroCarteira{VendedorID: in.VendedorID, LojaID: in.LojaID, Nivel: in.Nivel, Sort: in.Sort, Desc: desc, Page: in.Page, PerPage: in.PerPage})
			return &struct{ Body CarteiraResultado }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "carteira-do-cliente", Method: http.MethodGet, Path: "/clientes/{id}/carteira-risco", Summary: "Nível de risco de um cliente (selo «em risco» da ficha); nivel vazio = no ritmo", Tags: tag, Security: sec},
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body CarteiraItem }, error) {
			cliente, err := idFiltro("id", in.ID)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			r, err := s.CarteiraDoCliente(ctx, cliente)
			return &struct{ Body CarteiraItem }{r}, httpapi.Err(ctx, err)
		})
}
