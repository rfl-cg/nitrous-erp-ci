package vendas

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/storage"
)

// RegisterFotos registra a rota da miniatura (precisa do armazenamento de arquivos).
func (s *Service) RegisterFotos(api huma.API, st storage.Storage) {
	huma.Register(api, huma.Operation{OperationID: "miniatura-foto-campo", Method: http.MethodGet, Path: "/campo/foto/{id}", Summary: "Miniatura (JPEG) da foto de um produto, para o catálogo de campo e as linhas de produto do sistema", Tags: []string{"Vendas: Campo"}, Security: httpapi.Bearer,
		Metadata: acesso.Declarar(nil, verFotoDoItem+"|"+verFotoDaPergunta)},
		func(ctx context.Context, in *struct {
			ID          uuid.UUID `path:"id"`
			W           int       `query:"w" default:"160" minimum:"1" maximum:"1024" doc:"Largura máxima em pixels (48 a 640; é ajustada a um múltiplo de 16)"`
			IfNoneMatch string    `header:"If-None-Match"`
		}) (*FotoCampoOut, error) {
			b, etag, err := s.MiniaturaFoto(ctx, st, in.ID, in.W, in.IfNoneMatch)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			out := &FotoCampoOut{Status: http.StatusOK, ETag: etag, CacheControl: "private, max-age=2592000, immutable"}
			if b == nil {
				out.Status = http.StatusNotModified
				return out, nil
			}
			out.ContentType, out.Body = "image/jpeg", b
			return out, nil
		})
}
