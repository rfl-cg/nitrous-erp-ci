package marketing

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/mail"
)

func operacao(id, metodo, caminho, titulo string) huma.Operation {
	return huma.Operation{OperationID: id, Method: metodo, Path: caminho, Summary: titulo, Tags: []string{"Marketing"}, Security: httpapi.Bearer}
}

type AlterarConsentimentoHTTP struct {
	httpapi.IDPath
	Body AlterarConsentimentoEmail
}

type FiltrosBloqueiosMarketing struct {
	httpapi.ListParams
	Motivo string `query:"motivo"`
}

type LinkConsentimentoMarketing struct {
	Token  string `path:"token" maxLength:"512"`
	Agente string `header:"User-Agent"`
}

type ConfirmacaoConsentimentoMarketing struct {
	LinkConsentimentoMarketing
	Body struct {
		Detalhe string `json:"detalhe,omitempty" maxLength:"500"`
	}
}

type DescadastroMarketingOneClick struct {
	LinkConsentimentoMarketing
	Tipo    string `header:"Content-Type"`
	RawBody []byte `contentType:"multipart/form-data"`
}

type PaginaPublicaMarketingHTTP struct {
	CacheControl   string `header:"Cache-Control"`
	ReferrerPolicy string `header:"Referrer-Policy"`
	Body           PaginaConsentimentoEmail
}

func paginaPublica(ctx context.Context, out PaginaConsentimentoEmail, err error) (*PaginaPublicaMarketingHTTP, error) {
	if err != nil {
		return nil, httpapi.Err(ctx, err)
	}
	return &PaginaPublicaMarketingHTTP{"no-store", "no-referrer", out}, nil
}

func (s *Service) Register(api huma.API) {
	s.registrarEtiquetas(api)
	s.registrarPublicos(api)
	s.registrarCampanhas(api)
	s.registrarJornadas(api)
	s.registrarROI(api)
	s.registrarMidiaCampanha(api)
	const ficha = "/clientes/{id}/consentimento-email"
	huma.Register(api, operacao("mk-ver-consentimento", http.MethodGet, ficha, "Consultar consentimento e histórico"),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[ConsentimentoEmail], error) {
			out, err := s.Consentimento(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, out, err)
		})
	huma.Register(api, operacao("mk-alterar-consentimento", http.MethodPut, ficha, "Registrar consentimento ou revogação"),
		func(ctx context.Context, in *AlterarConsentimentoHTTP) (*httpapi.Corpo[ConsentimentoEmail], error) {
			out, err := s.AlterarConsentimento(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, out, err)
		})

	huma.Register(api, operacao("mk-solicitar-consentimento-whatsapp", http.MethodPost, ficha+"/whatsapp", "Preparar pedido de consentimento para WhatsApp"),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[PedidoConsentimentoWhatsApp], error) {
			out, err := s.PedirConsentimentoWhatsApp(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, out, err)
		})

	for _, rota := range []struct {
		nome        string
		descadastro bool
	}{{"consentimento", false}, {"descadastro", true}} {
		base := "/publico/" + rota.nome + "/{token}"
		get := operacao("mk-publico-"+rota.nome, http.MethodGet, base, "Mostrar preferências de promoções")
		get.Security = nil
		huma.Register(api, get, func(ctx context.Context, in *LinkConsentimentoMarketing) (*PaginaPublicaMarketingHTTP, error) {
			out, err := s.PaginaPublica(ctx, in.Token, rota.descadastro, false, true, "", "")
			return paginaPublica(ctx, out, err)
		})
		caminho := base
		if rota.descadastro {
			caminho += "/confirmar"
		}
		post := operacao("mk-confirmar-"+rota.nome, http.MethodPost, caminho, "Confirmar preferências de promoções")
		post.Security = nil
		huma.Register(api, post, func(ctx context.Context, in *ConfirmacaoConsentimentoMarketing) (*PaginaPublicaMarketingHTTP, error) {
			out, err := s.PaginaPublica(ctx, in.Token, rota.descadastro, true, true, in.Body.Detalhe, in.Agente)
			return paginaPublica(ctx, out, err)
		})
	}

	motivo := operacao("mk-motivo-descadastro", http.MethodPost, "/publico/descadastro/{token}/motivo", "Registrar motivo opcional do descadastro")
	motivo.Security = nil
	huma.Register(api, motivo, func(ctx context.Context, in *struct {
		LinkConsentimentoMarketing
		Body struct {
			Motivo string `json:"motivo" enum:"frequencia,desinteresse,sem_pedido,outro"`
		}
	}) (*struct{}, error) {
		return nil, httpapi.Err(ctx, s.MotivoDescadastro(ctx, in.Token, in.Body.Motivo))
	})

	one := operacao("mk-descadastro-one-click", http.MethodPost, "/publico/descadastro/{token}", "Descadastrar em um clique")
	one.Security, one.MaxBodyBytes = nil, 4096
	one.RequestBody = &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{
		"application/x-www-form-urlencoded": {Schema: &huma.Schema{Type: "string", Format: "binary", Description: "List-Unsubscribe=One-Click"}},
		"multipart/form-data":               {Schema: &huma.Schema{Type: "string", Format: "binary", Description: "List-Unsubscribe=One-Click"}},
	}}
	huma.Register(api, one, func(ctx context.Context, in *DescadastroMarketingOneClick) (*struct{}, error) {
		if !mail.FormularioDescadastro(in.Tipo, in.RawBody) {
			return nil, httpapi.Err(ctx, apperr.Invalid(map[string]string{"List-Unsubscribe": "Confirme o descadastro em um clique."}))
		}
		_, err := s.PaginaPublica(ctx, in.Token, true, true, false, "", in.Agente)
		return nil, httpapi.Err(ctx, err)
	})

	const bloqueios = "/marketing/bloqueios"
	huma.Register(api, operacao("mk-listar-bloqueios", http.MethodGet, bloqueios, "Listar bloqueios de promoções"),
		func(ctx context.Context, in *FiltrosBloqueiosMarketing) (*httpapi.Corpo[PaginaBloqueiosMarketing], error) {
			out, err := s.Bloqueios(ctx, in.ListParams, in.Motivo)
			return &httpapi.Corpo[PaginaBloqueiosMarketing]{Body: out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, operacao("mk-criar-bloqueios", http.MethodPost, bloqueios, "Bloquear endereços para promoções"),
		func(ctx context.Context, in *struct{ Body CriarBloqueiosMarketing }) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.Bloquear(ctx, in.Body))
		})
	huma.Register(api, operacao("mk-liberar-bloqueio", http.MethodDelete, bloqueios+"/{id}", "Liberar bloqueio de promoções"),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.LiberarBloqueio(ctx, uuid.MustParse(in.ID)))
		})
}
