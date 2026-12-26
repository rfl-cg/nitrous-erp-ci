package portal

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/httpapi"
)

// publicoBody é a resposta JSON do portal sem login: nada de cache nem de Referer (o token vai na URL).
type publicoBody[T any] struct {
	CacheControl   string `header:"Cache-Control"`
	ReferrerPolicy string `header:"Referrer-Policy"`
	Body           T
}

func okPublico[T any](ctx context.Context, v T, err error) (*publicoBody[T], error) {
	if err != nil {
		return nil, httpapi.Err(ctx, err)
	}
	return &publicoBody[T]{"private, no-store", "no-referrer", v}, nil
}

// tokenIn não põe limite de tamanho no esquema: token fora do formato também dá o mesmo 404 (nada de 422 que diferencie).
// RevogadosPortal é a resposta de «revogar todos».
type RevogadosPortal struct {
	Revogados int `json:"revogados"`
}

type tokenIn struct {
	Token string `path:"token"`
}

type tokenIDIn struct {
	Token string `path:"token"`
	ID    string `path:"id"`
}

func idDe(s string) uuid.UUID {
	id, err := uuid.Parse(s)
	if err != nil {
		return uuid.Nil // não existe: cai no mesmo 404
	}
	return id
}

// Register põe o portal na API: a gestão dos links (com login, na ficha do cliente) e o portal em si (sem login, em /publico/portal).
func (s *Service) Register(api huma.API) {
	tag := []string{"Cadastros: Portal do cliente"}
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: tag, Security: httpapi.Bearer}
	}
	type linkIn struct {
		httpapi.IDPath
		LinkID string `path:"link_id" format:"uuid"`
	}
	huma.Register(api, op("listar-portal-cliente", http.MethodGet, "/clientes/{id}/portal", "Links do portal do cliente (sem o token)"),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[[]LinkPortal], error) {
			r, err := s.Listar(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("enviar-portal-cliente", http.MethodPost, "/clientes/{id}/portal", "Enviar o portal ao cliente por e-mail ou WhatsApp (ou só criar o link)"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body EnviarPortalInput
		}) (*httpapi.Corpo[EnvioPortal], error) {
			r, err := s.Enviar(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("revogar-portal-cliente", http.MethodDelete, "/clientes/{id}/portal/{link_id}", "Revogar um link do portal"),
		func(ctx context.Context, in *linkIn) (*httpapi.Corpo[LinkPortal], error) {
			r, err := s.Revogar(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.LinkID))
			return httpapi.Ok(ctx, r, err)
		})
	huma.Register(api, op("revogar-todos-portal-cliente", http.MethodDelete, "/clientes/{id}/portal", "Revogar todos os links do portal do cliente"),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[RevogadosPortal], error) {
			n, err := s.RevogarTodos(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, RevogadosPortal{n}, err)
		})

	// Sem login: o link é a credencial. Mesmo limite por IP e mesma máscara de log de /publico/* (app.go).
	pub := func(id, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: http.MethodGet, Path: path, Summary: summary, Tags: []string{"Cadastros: Portal do cliente (link público)"}}
	}
	huma.Register(api, pub("portal-cliente-publico", "/publico/portal/{token}", "Portal do cliente pelo link"),
		func(ctx context.Context, in *tokenIn) (*publicoBody[PortalVisao], error) {
			r, err := s.Visao(ctx, in.Token)
			return okPublico(ctx, r, err)
		})
	huma.Register(api, pub("portal-cliente-boleto", "/publico/portal/{token}/boletos/{id}", "2ª via de um boleto em aberto"),
		func(ctx context.Context, in *tokenIDIn) (*publicoBody[financeiro.BoletoDetalhe], error) {
			r, err := s.Boleto(ctx, in.Token, idDe(in.ID))
			return okPublico(ctx, r, err)
		})
	entrega := func(a ArquivoPortal, err error, ctx context.Context) (*httpapi.ArquivoOut, error) {
		if err != nil {
			return nil, httpapi.Err(ctx, err)
		}
		return &httpapi.ArquivoOut{ContentType: a.Tipo, ContentDisposition: httpapi.Disposicao("attachment", a.Nome), CacheControl: "private, no-store", ReferrerPolicy: "no-referrer", Body: a.Dados}, nil
	}
	huma.Register(api, httpapi.OperacaoArquivo(pub("portal-cliente-nota-xml", "/publico/portal/{token}/notas/{id}/xml", "Baixar o XML da nota"), "application/xml", "Arquivo XML da nota"),
		func(ctx context.Context, in *tokenIDIn) (*httpapi.ArquivoOut, error) {
			a, err := s.NotaXML(ctx, in.Token, idDe(in.ID))
			return entrega(a, err, ctx)
		})
	huma.Register(api, httpapi.OperacaoArquivo(pub("portal-cliente-nota-pdf", "/publico/portal/{token}/notas/{id}/danfe/pdf", "Baixar o DANFE em PDF"), "application/pdf", "Arquivo PDF do DANFE"),
		func(ctx context.Context, in *tokenIDIn) (*httpapi.ArquivoOut, error) {
			a, err := s.NotaPDF(ctx, in.Token, idDe(in.ID))
			return entrega(a, err, ctx)
		})
}
