package iam

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

// SES-01: rotas de aparelhos e sessões ativas (handler fino sobre o service de sessoes_ativas.go).

func (s *Service) registrarSessoes(api huma.API) {
	tag := []string{"Aparelhos e sessões"}
	type sessaoPath struct {
		ID string `path:"id" format:"uuid" doc:"Id da sessão (campo id da lista)"`
	}
	huma.Register(api, huma.Operation{OperationID: "listar-minhas-sessoes", Method: http.MethodGet, Path: "/eu/sessoes", Summary: "Aparelhos e sessões abertas de quem está logado", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body SessoesAtivas }, error) {
			r, err := s.MinhasSessoes(ctx)
			return &struct{ Body SessoesAtivas }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "encerrar-minha-sessao", Method: http.MethodDelete, Path: "/eu/sessoes/{id}", Summary: "Encerrar uma das minhas sessões", Description: "Revoga a sessão (mesmo caminho do «Sair»). O acesso curto já emitido também cai na hora. `atual` diz que foi a sessão em uso: a tela deve sair.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *sessaoPath) (*struct {
			Body struct {
				Atual bool `json:"atual"`
			}
		}, error) {
			atual, err := s.EncerrarMinhaSessao(ctx, uuid.MustParse(in.ID))
			o := &struct {
				Body struct {
					Atual bool `json:"atual"`
				}
			}{}
			o.Body.Atual = atual
			return o, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "encerrar-outras-sessoes", Method: http.MethodPost, Path: "/eu/sessoes/encerrar-outras", Summary: "Encerrar todas as minhas sessões, menos a atual", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct {
			Body struct {
				Encerradas int `json:"encerradas"`
			}
		}, error) {
			n, err := s.EncerrarOutrasSessoes(ctx)
			o := &struct {
				Body struct {
					Encerradas int `json:"encerradas"`
				}
			}{}
			o.Body.Encerradas = n
			return o, httpapi.Err(ctx, err)
		})
	cfg := tag
	huma.Register(api, huma.Operation{OperationID: "listar-sessoes-de-usuario", Method: http.MethodGet, Path: "/usuarios/{id}/sessoes", Summary: "Sessões abertas de outra pessoa da empresa", Description: "Exige a permissão usuarios.sessoes.", Tags: cfg, Security: httpapi.Bearer},
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body SessoesAtivas }, error) {
			r, err := s.SessoesDe(ctx, uuid.MustParse(in.ID))
			return &struct{ Body SessoesAtivas }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "encerrar-sessao-de-usuario", Method: http.MethodPost, Path: "/usuarios/{id}/sessoes/{sessao_id}/encerrar", Summary: "Derrubar uma sessão de outra pessoa da empresa", Description: "Exige a permissão usuarios.sessoes e um motivo no corpo (não vai na URL, para não parar nos logs de acesso), que fica na auditoria.", Tags: cfg, Security: httpapi.Bearer, DefaultStatus: 204},
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			SessaoID string `path:"sessao_id" format:"uuid"`
			Body     struct {
				Motivo string `json:"motivo" minLength:"1" maxLength:"500" doc:"Obrigatório, pelo menos 3 letras"` // texto.MaxTextoCurto
			}
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.EncerrarSessaoDe(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.SessaoID), in.Body.Motivo))
		})
}
