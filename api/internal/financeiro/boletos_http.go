package financeiro

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/httpapi"
)

type retornoUploadIn struct {
	FormaPagamentoID string `query:"forma_pagamento_id" format:"uuid" doc:"Forma de pagamento dos boletos do arquivo (define o banco e o layout)"`
	RawBody          huma.MultipartFormFiles[struct {
		Arquivo huma.FormFile `form:"arquivo" required:"true" doc:"Arquivo de retorno do banco (.RET, .TXT, .CRT, .SAI, .RST, .CED, .R02, .R03), até 5 MB"`
	}]
}

type paginaIn struct {
	LojaID  string `query:"loja_id" doc:"Padrão: loja atual. 'todas' = todas as lojas"`
	Page    int    `query:"page" default:"1" minimum:"1"`
	PerPage int    `query:"per_page" minimum:"1" maximum:"200"`
}

// registrarBoletos publica as rotas de boletos bancários (CNAB 240 e 400, remessa e retorno manuais).
func (s *Service) registrarBoletos(api huma.API) {
	sec := httpapi.Bearer
	reg := func(tag, id, method, path, summary string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Financeiro: " + tag}, Security: sec, DefaultStatus: status}
	}
	const tag = "Boletos bancários"

	huma.Register(api, reg(tag, "listar-bancos-boleto", http.MethodGet, "/financeiro/boletos/bancos", "Bancos compatíveis com remessa e retorno, e o que cada layout já cobre", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[[]BoletoBanco], error) {
			resultado, err := s.BoletoBancos(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "obter-config-boleto", http.MethodGet, "/financeiro/formas-pagamento/{id}/boleto", "Configuração do boleto de uma forma de pagamento", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[BoletoConfig], error) {
			resultado, err := s.ObterBoletoConfig(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "salvar-config-boleto", http.MethodPut, "/financeiro/formas-pagamento/{id}/boleto", "Configurar o boleto da forma de pagamento (banco, layout, carteira, convênio, instruções)", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body BoletoConfigInput
		}) (*httpapi.Corpo[BoletoConfig], error) {
			resultado, err := s.SalvarBoletoConfig(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})

	huma.Register(api, reg(tag, "listar-boletos", http.MethodGet, "/financeiro/boletos", "Listar boletos bancários (com a soma por situação)", 0),
		func(ctx context.Context, in *FiltroBoletos) (*httpapi.Corpo[PaginaBoletos], error) {
			resultado, err := s.ListarBoletos(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "gerar-boletos", http.MethodPost, "/financeiro/boletos", "Gerar boletos a partir de contas a receber (nosso número, código de barras e linha digitável)", 201),
		func(ctx context.Context, in *httpapi.Corpo[BoletoGerarInput]) (*httpapi.Corpo[BoletoGerarResultado], error) {
			resultado, err := s.GerarBoletos(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "listar-recebimentos-para-boleto", http.MethodGet, "/financeiro/boletos/elegiveis", "Contas a receber que podem gerar boleto (forma com boleto, em aberto e sem boleto)", 0),
		func(ctx context.Context, in *FiltroBoletoElegiveis) (*httpapi.Corpo[PaginaBoletoElegiveis], error) {
			resultado, err := s.ElegiveisBoleto(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})

	huma.Register(api, reg(tag, "listar-remessas-boleto", http.MethodGet, "/financeiro/boletos/remessas", "Remessas geradas", 0),
		func(ctx context.Context, in *paginaIn) (*httpapi.Corpo[PaginaBoletoRemessas], error) {
			resultado, err := s.ListarRemessas(ctx, in.Page, in.PerPage, in.LojaID)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "gerar-remessa-boleto", http.MethodPost, "/financeiro/boletos/remessas", "Gerar o arquivo de remessa com os boletos marcados", 201),
		func(ctx context.Context, in *httpapi.Corpo[BoletoRemessaInput]) (*httpapi.Corpo[BoletoRemessaDetalhe], error) {
			resultado, err := s.GerarRemessa(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "obter-remessa-boleto", http.MethodGet, "/financeiro/boletos/remessas/{id}", "Ver uma remessa e os boletos incluídos", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[BoletoRemessaDetalhe], error) {
			resultado, err := s.ObterRemessa(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "arquivo-remessa-boleto", http.MethodGet, "/financeiro/boletos/remessas/{id}/arquivo", "Baixar o arquivo de remessa", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.FileOutput, error) {
			b, nome, err := s.ArquivoRemessa(ctx, uuid.MustParse(in.ID))
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return &httpapi.FileOutput{ContentType: "text/plain; charset=us-ascii", ContentDisposition: httpapi.Disposicao("attachment", nome), Body: b}, nil
		})

	huma.Register(api, reg(tag, "listar-retornos-boleto", http.MethodGet, "/financeiro/boletos/retornos", "Retornos importados", 0),
		func(ctx context.Context, in *paginaIn) (*httpapi.Corpo[PaginaBoletoRetornos], error) {
			resultado, err := s.ListarRetornos(ctx, in.Page, in.PerPage, in.LojaID)
			return httpapi.Ok(ctx, resultado, err)
		})
	oi := reg(tag, "importar-retorno-boleto", http.MethodPost, "/financeiro/boletos/retornos", "Importar o arquivo de retorno do banco: lê e mostra a conferência, sem registrar baixas", 201)
	oi.MaxBodyBytes = 8 << 20
	huma.Register(api, oi, func(ctx context.Context, in *retornoUploadIn) (*httpapi.Corpo[BoletoRetorno], error) {
		f := in.RawBody.Data().Arquivo
		b, err := httpapi.LerUpload(f, MaxTamanhoRetorno)
		if err != nil {
			return nil, httpapi.Err(ctx, err)
		}
		id, err := uuid.Parse(in.FormaPagamentoID)
		if err != nil {
			return nil, httpapi.Err(ctx, apperr.Invalid(map[string]string{"forma_pagamento_id": "Escolha a forma de pagamento."}))
		}
		resultado, err := s.ImportarRetorno(ctx, id, f.Filename, b)
		return httpapi.Ok(ctx, resultado, err)
	})
	huma.Register(api, reg(tag, "obter-retorno-boleto", http.MethodGet, "/financeiro/boletos/retornos/{id}", "Conferência de um retorno, boleto a boleto", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[BoletoRetorno], error) {
			resultado, err := s.ObterRetorno(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "aplicar-retorno-boleto", http.MethodPost, "/financeiro/boletos/retornos/{id}/aplicar", "Confirmar a conferência: dá baixa nos pagamentos marcados e atualiza os boletos", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body BoletoRetornoAplicarInput
		}) (*httpapi.Corpo[BoletoRetorno], error) {
			resultado, err := s.AplicarRetorno(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "descartar-retorno-boleto", http.MethodDelete, "/financeiro/boletos/retornos/{id}", "Descartar uma conferência que ainda não registrou nenhuma baixa", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.DescartarRetorno(ctx, uuid.MustParse(in.ID)))
		})

	huma.Register(api, reg(tag, "obter-boleto", http.MethodGet, "/financeiro/boletos/{id}", "Ver o boleto (dados para imprimir, linha digitável e código de barras)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[BoletoDetalhe], error) {
			resultado, err := s.ObterBoleto(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "cancelar-boleto", http.MethodPost, "/financeiro/boletos/{id}/cancelar", "Cancelar o boleto (já enviado ao banco, um pedido de baixa é incluído na próxima remessa)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[BoletoResumo], error) {
			resultado, err := s.CancelarBoleto(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "protestar-boleto", http.MethodPost, "/financeiro/boletos/{id}/protestar", "Pedir o protesto do boleto vencido na próxima remessa", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[BoletoResumo], error) {
			resultado, err := s.ProtestarBoleto(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "eventos-boleto", http.MethodGet, "/financeiro/boletos/{id}/eventos", "Histórico do boleto", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.ListaOut[[]audit.Evento], error) {
			return httpapi.ComTeto(ctx, func(ctx context.Context) ([]audit.Evento, error) { return s.EventosBoleto(ctx, uuid.MustParse(in.ID)) })
		})
}
