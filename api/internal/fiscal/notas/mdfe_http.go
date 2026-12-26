package notas

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
)

var errIDInvalido = apperr.InvalidMsg("Informe o id da carga.")

type mdfeEntregaQuery struct {
	EntregaID string `query:"entrega_id" format:"uuid" doc:"Id da carga de entrega"`
}

type mdfeCancelarIn struct {
	httpapi.IDPath
	Body struct {
		Justificativa string `json:"justificativa" minLength:"15" maxLength:"255" doc:"Motivo do cancelamento, de 15 a 255 caracteres"`
	}
}

type mdfeEncerrarIn struct {
	httpapi.IDPath
	Body MDFeEncerrarInput
}

type mdfeCondutorIn struct {
	httpapi.IDPath
	Body MDFeCondutorInput
}

func (s *Service) registrarMDFe(api huma.API) {
	reg := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Fiscal: MDF-e"}, Security: httpapi.Bearer}
	}
	huma.Register(api, reg("listar-mdfe", http.MethodGet, "/fiscal/mdfe", "Listar os MDF-e (manifestos de carga) com situação e filtros"),
		func(ctx context.Context, in *MDFeFiltro) (*httpapi.Corpo[MDFePagina], error) {
			r, err := s.ListarMDFe(ctx, *in)
			return httpapi.Ok(ctx, r, err)
		})
	preparo := reg("preparo-mdfe", http.MethodGet, "/fiscal/mdfe/preparo", "O que o MDF-e da carga levaria: NF-e por município, peso, valor, condutor e o que impede de emitir")
	preparo.Metadata = acesso.Declarar(preparo.Metadata, "fiscal.mdfe.ver|fiscal.mdfe.emitir") // a mesma que PreparoMDFe exige na primeira linha
	huma.Register(api, preparo,
		func(ctx context.Context, in *mdfeEntregaQuery) (*httpapi.Corpo[MDFePreparo], error) {
			id, err := uuid.Parse(in.EntregaID)
			if err != nil {
				return nil, httpapi.Err(ctx, errIDInvalido)
			}
			r, e := s.PreparoMDFe(ctx, id)
			return httpapi.Ok(ctx, r, e)
		})
	huma.Register(api, idempotencia.Marcar(func() huma.Operation {
		op := reg("emitir-mdfe", http.MethodPost, "/fiscal/mdfe", "Emitir o MDF-e da carga: monta, assina, valida pelo XSD oficial e transmite à SEFAZ (só homologação)")
		op.DefaultStatus = 201
		return op
	}()), func(ctx context.Context, in *httpapi.Corpo[MDFeEmitirInput]) (*httpapi.Corpo[MDFeDocumento], error) {
		r, err := s.EmitirMDFe(ctx, in.Body)
		return httpapi.Ok(ctx, r, err)
	})
	huma.Register(api, reg("listar-mdfe-nao-encerrados", http.MethodGet, "/fiscal/mdfe/nao-encerrados", "Consultar na SEFAZ os MDF-e do CNPJ da loja que seguem sem encerramento (alerta; não altera nada)"),
		func(ctx context.Context, in *FiscalLojaQuery) (*httpapi.Corpo[MDFeNaoEncerrados], error) {
			r, err := s.NaoEncerradosMDFe(ctx, in.LojaID)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("obter-mdfe", http.MethodGet, "/fiscal/mdfe/{id}", "Detalhe do MDF-e, com as NF-e e os eventos"),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[MDFeDocumento], error) {
			r, err := s.ObterMDFe(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("consultar-mdfe", http.MethodPost, "/fiscal/mdfe/{id}/consultar", "Consultar a situação do MDF-e na SEFAZ pela chave (atualiza o manifesto se a SEFAZ confirmar algo que faltava)"),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[MDFeDocumento], error) {
			r, err := s.ConsultarMDFe(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("encerrar-mdfe", http.MethodPost, "/fiscal/mdfe/{id}/encerrar", "Encerrar o MDF-e (fim da viagem, evento 110112)"),
		func(ctx context.Context, in *mdfeEncerrarIn) (*httpapi.Corpo[MDFeDocumento], error) {
			r, err := s.EncerrarMDFe(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("cancelar-mdfe", http.MethodPost, "/fiscal/mdfe/{id}/cancelar", "Cancelar o MDF-e autorizado (evento 110111; justificativa de 15 a 255 caracteres, até 24 horas da autorização)"),
		func(ctx context.Context, in *mdfeCancelarIn) (*httpapi.Corpo[MDFeDocumento], error) {
			r, err := s.CancelarMDFe(ctx, uuid.MustParse(in.ID), in.Body.Justificativa)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, reg("incluir-condutor-mdfe", http.MethodPost, "/fiscal/mdfe/{id}/condutores", "Incluir um condutor no MDF-e autorizado (evento 110114)"),
		func(ctx context.Context, in *mdfeCondutorIn) (*httpapi.Corpo[MDFeDocumento], error) {
			r, err := s.IncluirCondutorMDFe(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, httpapi.OperacaoArquivo(reg("damdfe-pdf", http.MethodGet, "/fiscal/mdfe/{id}/damdfe", "Baixar o DAMDFE em PDF"), MIMEPDF, "Arquivo PDF do DAMDFE"),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.ArquivoOut, error) {
			arq, err := s.DAMDFE(ctx, uuid.MustParse(in.ID))
			return respostaDanfePDF(ctx, arq, err)
		})
	huma.Register(api, httpapi.OperacaoArquivo(reg("xml-mdfe", http.MethodGet, "/fiscal/mdfe/{id}/xml", "Baixar o XML do MDF-e (autorizado, com o protocolo)"), "application/xml", "Arquivo XML do MDF-e"),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.ArquivoOut, error) {
			nome, xml, err := s.XMLMDFe(ctx, uuid.MustParse(in.ID))
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return httpapi.Arquivo("application/xml", nome, xml), nil
		})
}
