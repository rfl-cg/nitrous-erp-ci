package comunicados

import (
	"context"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

type listaIn struct {
	Pendentes  string `query:"pendentes" enum:"sim," doc:"sim = só os em destaque (ainda sem ler ou confirmar)"`
	Arquivados string `query:"arquivados" enum:"sim," doc:"Gestão: sim = só os arquivados"`
	Page       int    `query:"page" default:"1" minimum:"1"`
	PerPage    int    `query:"per_page" default:"20" minimum:"1" maximum:"100"`
}

func (l listaIn) filtro() FiltroComunicados {
	return FiltroComunicados{Pendentes: l.Pendentes == "sim", Arquivados: l.Arquivados == "sim", Page: l.Page, PerPage: l.PerPage}
}

func (s *Service) Register(api huma.API) {
	tag := []string{"Comunicados"}
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: tag, Security: httpapi.Bearer}
	}
	huma.Register(api, op("listar-comunicados-recebidos", "GET", "/comunicados", "Listar os comunicados que o usuário conectado recebeu"),
		func(ctx context.Context, in *listaIn) (*struct {
			Body PaginaComunicados[ComunicadoRecebido]
		}, error) {
			out, err := s.Recebidos(ctx, in.filtro())
			return &struct {
				Body PaginaComunicados[ComunicadoRecebido]
			}{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("listar-comunicados-gestao", "GET", "/comunicados/gestao", "Listar os comunicados da empresa com quem leu e confirmou (gestão)"),
		func(ctx context.Context, in *listaIn) (*struct{ Body PaginaComunicados[Comunicado] }, error) {
			out, err := s.Gestao(ctx, in.filtro())
			return &struct{ Body PaginaComunicados[Comunicado] }{out}, httpapi.Err(ctx, err)
		})
	pub := op("publicar-comunicado", "POST", "/comunicados", "Publicar um comunicado para a equipe")
	pub.DefaultStatus = 201
	pub.Description = "Fixa o público, põe o aviso no sino de cada pessoa e envia o push a quem aceitou. O anexo (opcional) vai depois, em POST /anexos com entidade=comunicado."
	huma.Register(api, pub, func(ctx context.Context, in *struct{ Body ComunicadoIn }) (*struct{ Body Comunicado }, error) {
		out, err := s.Publicar(ctx, in.Body)
		return &struct{ Body Comunicado }{out}, httpapi.Err(ctx, err)
	})
	huma.Register(api, op("opcoes-publico-comunicado", "GET", "/comunicados/opcoes", "Listar as lojas, os grupos e as pessoas que o formulário de comunicado oferece"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body Opcoes }, error) {
			out, err := s.OpcoesDoPublico(ctx)
			return &struct{ Body Opcoes }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("listar-leituras-comunicado", "GET", "/comunicados/{id}/leituras", "Ver quem leu e confirmou o comunicado, e quando"),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body []LeituraComunicado }, error) {
			out, err := s.Leituras(ctx, uuid.MustParse(in.ID))
			return &struct{ Body []LeituraComunicado }{out}, httpapi.Err(ctx, err)
		})
	for _, a := range []struct {
		id, path, resumo string
		fn               func(context.Context, uuid.UUID) error
	}{
		{"ler-comunicado", "lida", "Marcar o comunicado como lido", s.Ler},
		{"confirmar-comunicado", "confirmar", "Confirmar a leitura do comunicado", s.Confirmar},
		{"arquivar-comunicado", "arquivar", "Arquivar o comunicado", func(c context.Context, id uuid.UUID) error { return s.Arquivar(c, id, true) }},
		{"desarquivar-comunicado", "desarquivar", "Desarquivar o comunicado", func(c context.Context, id uuid.UUID) error { return s.Arquivar(c, id, false) }},
	} {
		o := op(a.id, "POST", "/comunicados/{id}/"+a.path, a.resumo)
		o.DefaultStatus = 204
		huma.Register(api, o, func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, a.fn(ctx, uuid.MustParse(in.ID)))
		})
	}
}
