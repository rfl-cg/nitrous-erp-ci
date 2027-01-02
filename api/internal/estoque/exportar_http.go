package estoque

import (
	"context"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/platform/httpapi"
)

type pedidoExportacaoBody struct {
	Motivo string `json:"motivo" minLength:"1" maxLength:"300"`
}

type exportarCompraIn struct {
	FiltroCompras
	Formato string `query:"formato" enum:"xlsx,csv" default:"xlsx"`
	Motivo  string `header:"X-Motivo-Exportacao" maxLength:"3605"`
}

type exportarCotacaoIn struct {
	FiltroCotacoes
	Formato string `query:"formato" enum:"xlsx,csv" default:"xlsx"`
	Motivo  string `header:"X-Motivo-Exportacao" maxLength:"3605"`
}

func arquivoPlanilha(b []byte, nome, formato string) *httpapi.FileOutput {
	mime := "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	if formato == "csv" {
		mime = "text/csv; charset=utf-8"
	}
	return &httpapi.FileOutput{ContentType: mime, ContentDisposition: httpapi.Disposicao("attachment", nome), Body: b}
}

// registrarExportacoesHTTP registra «exportar» e «pedir aprovação» antes das rotas com {id}.
func (s *Service) registrarExportacoesHTTP(api huma.API, reg func(tag, id, method, path, summary string, status int) huma.Operation) {
	compras := []struct{ tipo, exportar, pedir, base, tag string }{
		{"produto", "exportar-compras-produtos", "pedir-exportacao-compras-produtos", "/compras-produtos", "Compras de produtos"},
		{"servico", "exportar-compras-servicos", "pedir-exportacao-compras-servicos", "/compras-servicos", "Compras de serviços"},
	}
	for _, c := range compras {
		tipo := c.tipo
		huma.Register(api, reg(c.tag, c.exportar, "GET", c.base+"/exportar", "Exportar lista de compras (xlsx ou csv)", 0),
			func(ctx context.Context, in *exportarCompraIn) (*httpapi.FileOutput, error) {
				b, nome, err := s.ExportarCompras(ctx, tipo, in.FiltroCompras, in.Formato, aprovacao.PedidoSaida{Motivo: in.Motivo})
				if err != nil {
					return nil, httpapi.Err(ctx, err)
				}
				return arquivoPlanilha(b, nome, in.Formato), nil
			})
		huma.Register(api, reg(c.tag, c.pedir, "POST", c.base+"/exportar/aprovacao", "Solicitar autorização para exportar a lista de compras", 0),
			func(ctx context.Context, in *struct {
				FiltroCompras
				Body pedidoExportacaoBody
			}) (*struct{}, error) {
				_, _, err := s.ExportarCompras(ctx, tipo, in.FiltroCompras, "xlsx", aprovacao.PedidoSaida{Motivo: in.Body.Motivo, Pedir: true})
				return nil, httpapi.Err(ctx, err)
			})
	}
	huma.Register(api, reg("Cotações", "exportar-cotacoes", "GET", "/cotacoes/exportar", "Exportar lista de cotações (xlsx ou csv)", 0),
		func(ctx context.Context, in *exportarCotacaoIn) (*httpapi.FileOutput, error) {
			b, nome, err := s.ExportarCotacoes(ctx, in.FiltroCotacoes, in.Formato, aprovacao.PedidoSaida{Motivo: in.Motivo})
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return arquivoPlanilha(b, nome, in.Formato), nil
		})
	huma.Register(api, reg("Cotações", "pedir-exportacao-cotacoes", "POST", "/cotacoes/exportar/aprovacao", "Solicitar autorização para exportar a lista de cotações", 0),
		func(ctx context.Context, in *struct {
			FiltroCotacoes
			Body pedidoExportacaoBody
		}) (*struct{}, error) {
			_, _, err := s.ExportarCotacoes(ctx, in.FiltroCotacoes, "xlsx", aprovacao.PedidoSaida{Motivo: in.Body.Motivo, Pedir: true})
			return nil, httpapi.Err(ctx, err)
		})
}
