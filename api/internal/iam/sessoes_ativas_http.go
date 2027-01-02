package iam

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/httpapi"
)

// somenteLeituraOK libera a operação para a sessão de aparelho ainda não confiável (PERM-20): encerrar sessão é sempre seguro.
func somenteLeituraOK() map[string]any { return map[string]any{httpapi.MetaAparelhoRestrito: true} }

// SES-01: rotas de aparelhos e sessões ativas (handler fino sobre o service de sessoes_ativas.go).

func (s *Service) registrarSessoes(api huma.API) {
	tag := []string{"Aparelhos e sessões"}
	type sessaoPath struct {
		ID string `path:"id" format:"uuid" doc:"Id da sessão (campo id da lista)"`
	}
	huma.Register(api, huma.Operation{OperationID: "listar-minhas-sessoes", Method: http.MethodGet, Path: "/eu/sessoes", Summary: "Aparelhos e sessões abertas do usuário conectado", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body SessoesAtivas }, error) {
			r, err := s.MinhasSessoes(ctx)
			return &struct{ Body SessoesAtivas }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "encerrar-minha-sessao", Method: http.MethodDelete, Path: "/eu/sessoes/{id}", Summary: "Encerrar uma das minhas sessões", Description: "Revoga a sessão (mesmo caminho do «Sair»). O acesso de curta duração já emitido também é revogado imediatamente. `atual` diz que foi a sessão em uso: a tela deve encerrar a sessão.", Tags: tag, Security: httpapi.Bearer, Metadata: somenteLeituraOK()},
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
	huma.Register(api, huma.Operation{OperationID: "encerrar-outras-sessoes", Method: http.MethodPost, Path: "/eu/sessoes/encerrar-outras", Summary: "Encerrar todas as minhas sessões, menos a atual", Tags: tag, Security: httpapi.Bearer, Metadata: somenteLeituraOK()},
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
	// SEG-77: revogar acesso é a ação de um incidente: continua na somente leitura
	huma.Register(api, httpapi.SemGuardaPlano(huma.Operation{OperationID: "encerrar-sessao-de-usuario", Method: http.MethodPost, Path: "/usuarios/{id}/sessoes/{sessao_id}/encerrar", Summary: "Derrubar uma sessão de outra pessoa da empresa", Description: "Exige a permissão usuarios.sessoes e um motivo no corpo (não vai na URL, para não ser registrado nos logs de acesso), que fica na auditoria.", Tags: cfg, Security: httpapi.Bearer, DefaultStatus: 204}),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			SessaoID string `path:"sessao_id" format:"uuid"`
			Body     struct {
				Motivo string `json:"motivo" minLength:"1" maxLength:"500" doc:"Obrigatório, pelo menos 3 caracteres"` // texto.MaxTextoCurto
			}
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.EncerrarSessaoDe(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.SessaoID), in.Body.Motivo))
		})
	s.registrarAparelhos(api)
	s.registrarPiloto(api)
}

// registrarAparelhos (PERM-20): aparelhos de outra pessoa, a confirmação do próprio e as regras de sessão por grupo.
func (s *Service) registrarAparelhos(api huma.API) {
	tag := []string{"Aparelhos e sessões"}
	sensivel := func(o huma.Operation, acao string) huma.Operation {
		o.Tags, o.Security = tag, httpapi.Bearer
		o.Metadata = acesso.Declarar(o.Metadata, acao)
		return o
	}
	// as mudanças sensíveis podem pedir a confirmação reforçada (PERM-19) quando a empresa protege «config.grupos»
	sobreOutra := func(o huma.Operation) huma.Operation {
		o = sensivel(o, "usuarios.sessoes")
		o.Metadata[acesso.MetaConfirmacao] = "usuarios.sessoes|config.grupos"
		return o
	}

	confiar := sensivel(huma.Operation{OperationID: "confiar-meu-aparelho", Method: http.MethodPost, Path: "/eu/aparelho/confiar", DefaultStatus: 204,
		Summary: "Confiar neste aparelho com a verificação em duas etapas", Description: "Apenas quando a regra do grupo permite. Aplica-se na próxima renovação da sessão."}, "*")
	confiar.Metadata[httpapi.MetaAparelhoRestrito] = true
	huma.Register(api, httpapi.SemGuardaPlano(confiar), func(ctx context.Context, in *struct {
		Body struct {
			Codigo string `json:"codigo" minLength:"6" maxLength:"64" doc:"Código do aplicativo ou de recuperação"`
		}
	}) (*struct{}, error) {
		return nil, httpapi.Err(ctx, s.ConfiarMeuAparelho(ctx, in.Body.Codigo))
	})
	huma.Register(api, sensivel(huma.Operation{OperationID: "listar-aparelhos-de-usuario", Method: http.MethodGet, Path: "/usuarios/{id}/aparelhos",
		Summary: "Aparelhos usados por outra pessoa da empresa", Description: "Exige a permissão usuarios.sessoes."}, "usuarios.sessoes"),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body AparelhosPessoa }, error) {
			r, err := s.AparelhosDe(ctx, uuid.MustParse(in.ID))
			return &struct{ Body AparelhosPessoa }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, httpapi.SemGuardaPlano(sobreOutra(huma.Operation{OperationID: "bloquear-aparelho", Method: http.MethodPost, Path: "/usuarios/{id}/aparelhos/{aparelho_id}/bloquear", DefaultStatus: 204,
		Summary: "Bloquear um aparelho de outra pessoa", Description: "Encerra as sessões dele e recusa nova entrada por ele."})),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			AparelhoID string `path:"aparelho_id" format:"uuid"`
			Body       struct {
				Motivo string `json:"motivo" minLength:"1" maxLength:"500" doc:"Obrigatório, pelo menos 3 caracteres"`
			}
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.BloquearAparelho(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.AparelhoID), in.Body.Motivo))
		})
	huma.Register(api, sobreOutra(huma.Operation{OperationID: "desbloquear-aparelho", Method: http.MethodPost, Path: "/usuarios/{id}/aparelhos/{aparelho_id}/desbloquear", DefaultStatus: 204,
		Summary: "Desbloquear um aparelho"}),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			AparelhoID string `path:"aparelho_id" format:"uuid"`
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.DesbloquearAparelho(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.AparelhoID)))
		})
	huma.Register(api, sobreOutra(huma.Operation{OperationID: "confiar-aparelho-de-usuario", Method: http.MethodPost, Path: "/usuarios/{id}/aparelhos/{aparelho_id}/confiar", DefaultStatus: 204,
		Summary: "Marcar ou desmarcar um aparelho como confiável"}),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			AparelhoID string `path:"aparelho_id" format:"uuid"`
			Body       struct {
				Confiavel bool `json:"confiavel"`
			}
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ConfiarAparelho(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.AparelhoID), in.Body.Confiavel))
		})
	huma.Register(api, httpapi.SemGuardaPlano(sobreOutra(huma.Operation{OperationID: "encerrar-todas-as-sessoes-de-usuario", Method: http.MethodPost, Path: "/usuarios/{id}/sessoes/encerrar-todas",
		Summary: "Derrubar todas as sessões de outra pessoa", Description: "Exige a permissão usuarios.sessoes e um motivo."})),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body struct {
				Motivo string `json:"motivo" minLength:"1" maxLength:"500" doc:"Obrigatório, pelo menos 3 caracteres"`
			}
		}) (*struct {
			Body struct {
				Encerradas int `json:"encerradas"`
			}
		}, error) {
			n, err := s.EncerrarTodasSessoesDe(ctx, uuid.MustParse(in.ID), in.Body.Motivo)
			o := &struct {
				Body struct {
					Encerradas int `json:"encerradas"`
				}
			}{}
			o.Body.Encerradas = n
			return o, httpapi.Err(ctx, err)
		})

	cfg := func(o huma.Operation) huma.Operation {
		o = sensivel(o, "config.grupos")
		o.Tags, o.Path = []string{"Configurações"}, "/configuracoes/sessoes"
		return o
	}
	huma.Register(api, cfg(huma.Operation{OperationID: "listar-regras-de-sessao", Method: http.MethodGet, Summary: "Regras de sessão por grupo de acesso"}),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body RegrasSessao }, error) {
			r, err := s.ListarRegrasSessao(ctx)
			return &struct{ Body RegrasSessao }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, cfg(huma.Operation{OperationID: "salvar-regras-de-sessao", Method: http.MethodPut, Summary: "Salvar as regras de sessão",
		Description: "Limite de sessões simultâneas e aparelho confiável. Aplicam-se apenas com o controle de acesso de Configurações em «ativo»."}),
		func(ctx context.Context, in *struct{ Body RegrasSessaoInput }) (*struct{ Body RegrasSessao }, error) {
			r, err := s.SalvarRegrasSessao(ctx, in.Body)
			return &struct{ Body RegrasSessao }{r}, httpapi.Err(ctx, err)
		})
}

// registrarPiloto (PERM-34): relatório de divergências da sombra para o piloto e os marcos (explicação, correção). Só lê e anota.
func (s *Service) registrarPiloto(api huma.API) {
	cfg := func(o huma.Operation) huma.Operation {
		o.Tags, o.Security = []string{"Configurações"}, httpapi.Bearer
		o.Metadata = acesso.Declarar(o.Metadata, "config.grupos")
		return o
	}
	huma.Register(api, cfg(huma.Operation{OperationID: "relatorio-piloto-acesso", Method: http.MethodGet, Path: "/configuracoes/acesso/piloto", Summary: "Relatório do piloto de permissões (modo sombra)",
		Description: "Divergências da sombra em vendas e clientes por módulo, ação e motivo, por dia, e a contagem dos sete dias seguidos sem divergência inexplicada. Somente leitura."}),
		func(ctx context.Context, in *struct {
			Dias int `query:"dias" minimum:"1" maximum:"30" doc:"Dias analisados, incluindo hoje (padrão 14)"`
		}) (*struct{ Body PilotoRelatorio }, error) {
			r, err := s.RelatorioPiloto(ctx, PilotoRelatorioEntrada{Dias: in.Dias})
			return &struct{ Body PilotoRelatorio }{r}, httpapi.Err(ctx, err)
		})
	huma.Register(api, cfg(huma.Operation{OperationID: "registrar-marco-piloto-acesso", Method: http.MethodPost, Path: "/configuracoes/acesso/piloto/marcos", Summary: "Registrar explicação ou correção do piloto",
		Description: "Explicação: a diferença é esperada e deixa de contar como inexplicada. Correção relevante: reinicia a contagem dos sete dias. Apenas registra no histórico; não altera modo nem política."}),
		func(ctx context.Context, in *struct{ Body PilotoMarcoEntrada }) (*struct{ Body PilotoRelatorio }, error) {
			r, err := s.RegistrarMarcoPiloto(ctx, in.Body)
			return &struct{ Body PilotoRelatorio }{r}, httpapi.Err(ctx, err)
		})
}
