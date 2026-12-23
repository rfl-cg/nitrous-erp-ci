package marketing

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/httpapi"
)

const tamanhoImagem = 1 << 20

type ImagemCampanhaMarketing struct {
	URL string `json:"url"`
}
type UploadImagemCampanhaMarketing struct {
	RawBody huma.MultipartFormFiles[struct {
		Arquivo huma.FormFile `form:"arquivo" required:"true"`
	}]
}
type MidiaCampanhaMarketingPath struct {
	Token string `path:"token" maxLength:"512"`
}

func (s *Service) registrarMidiaCampanha(api huma.API) {
	op := operacao("mk-upload-imagem-campanha", http.MethodPost, "/marketing/campanhas/imagens", "Enviar imagem para uma promoção")
	op.MaxBodyBytes = tamanhoImagem + 4096
	huma.Register(api, op, func(ctx context.Context, in *UploadImagemCampanhaMarketing) (*httpapi.Corpo[ImagemCampanhaMarketing], error) {
		arquivo := in.RawBody.Data().Arquivo
		if !arquivo.IsSet {
			return nil, httpapi.Err(ctx, apperr.InvalidMsg("Selecione uma imagem."))
		}
		b, err := httpapi.LerUpload(arquivo, tamanhoImagem)
		if err != nil {
			return nil, httpapi.Err(ctx, err)
		}
		out, err := s.gravarImagemCampanha(ctx, b)
		return httpapi.Ok(ctx, out, err)
	})
	for _, tipo := range []string{"imagem", "logo", "mensagem"} {
		op := operacao("mk-ver-"+tipo+"-campanha", http.MethodGet, "/publico/marketing/"+tipo+"/{token}", "Ver conteúdo da promoção")
		op.Security = nil
		huma.Register(api, op, func(ctx context.Context, in *MidiaCampanhaMarketingPath) (*httpapi.ArquivoOut, error) {
			b, mime, err := s.lerMidiaCampanha(ctx, in.Token, tipo)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			if mime == "" {
				mime = http.DetectContentType(b)
			}
			return &httpapi.ArquivoOut{ContentType: mime, CacheControl: "private, no-store", ReferrerPolicy: "no-referrer",
				CSP: "default-src 'none'; img-src https: http: data:; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'", Body: b}, nil
		})
	}
}
