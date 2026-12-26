package cadastros

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/storage"
)

type LogoLojaResposta struct {
	AtualizadoEm time.Time `json:"atualizado_em"`
	Imagem       string    `json:"imagem"`
}

func (s *Service) registerLogo(api huma.API, st storage.Storage) {
	op := func(id, method, resumo string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/lojas/{id}/logo", Summary: resumo, Tags: []string{"Configurações"}, Security: httpapi.Bearer, MaxBodyBytes: 3 << 20}
	}
	huma.Register(api, op("obter-logo-loja", http.MethodGet, "Consultar o logo da loja"), func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body LogoLojaResposta }, error) {
		v, e := s.Logo(ctx, st, uuid.MustParse(in.ID))
		return &struct{ Body LogoLojaResposta }{v}, httpapi.Err(ctx, e)
	})
	huma.Register(api, op("enviar-logo-loja", http.MethodPut, "Enviar o logo da loja"), func(ctx context.Context, in *struct {
		httpapi.IDPath
		UploadIn
		httpapi.VersaoQuery
	}) (*struct{ Body Anexo }, error) {
		arq := in.RawBody.Data().Arquivo
		b, e := httpapi.LerUpload(arq, maxLogo)
		if e != nil {
			return nil, httpapi.Err(ctx, e)
		}
		a, e := s.SalvarLogo(ctx, st, uuid.MustParse(in.ID), arq.Filename, b, in.VersaoEsperada())
		return &struct{ Body Anexo }{a}, httpapi.Err(ctx, e)
	})
	huma.Register(api, op("remover-logo-loja", http.MethodDelete, "Remover o logo da loja"), func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
		return nil, httpapi.Err(ctx, s.RemoverLogo(ctx, st, uuid.MustParse(in.ID)))
	})
}
