package plataforma

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

// registrarNovidades são as rotas do console das novidades e da pesquisa (CD-37), só do dono.
func (s *Service) registrarNovidades(api huma.API) {
	op := opDono
	huma.Register(api, op("plataforma-novidades", http.MethodGet, "/novidades", "CD-37: novidades publicadas dentro do ERP e rascunhos"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []NovidadeConsole }, error) {
			v, err := s.ListarNovidades(ctx)
			return &struct{ Body []NovidadeConsole }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-novidades-criar", http.MethodPost, "/novidades", "CD-37: criar um rascunho de novidade", http.StatusCreated),
		func(ctx context.Context, in *struct{ Body NovidadeEntrada }) (*struct{ Body NovidadeConsole }, error) {
			v, err := s.CriarNovidade(ctx, in.Body)
			return &struct{ Body NovidadeConsole }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-novidades-alterar", http.MethodPut, "/novidades/{id}", "CD-37: alterar um rascunho de novidade"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body NovidadeEntrada
		}) (*struct{ Body NovidadeConsole }, error) {
			v, err := s.AtualizarNovidade(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body NovidadeConsole }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-novidades-publicar", http.MethodPost, "/novidades/{id}/publicar", "CD-37: publicar a novidade no ERP (com motivo)"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body MotivoPublicacaoEntrada
		}) (*struct{ Body NovidadeConsole }, error) {
			v, err := s.PublicarNovidade(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body NovidadeConsole }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-novidades-retirar", http.MethodPost, "/novidades/{id}/retirar", "CD-37: retirar a novidade do ERP (com motivo)"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body MotivoPublicacaoEntrada
		}) (*struct{ Body NovidadeConsole }, error) {
			v, err := s.RetirarNovidade(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body NovidadeConsole }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-pesquisas", http.MethodGet, "/pesquisas", "CD-37: pesquisas de satisfação dentro do ERP"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []PesquisaConsole }, error) {
			v, err := s.ListarPesquisas(ctx)
			return &struct{ Body []PesquisaConsole }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-pesquisas-criar", http.MethodPost, "/pesquisas", "CD-37: publicar uma pesquisa (no máximo uma ativa; com motivo)", http.StatusCreated),
		func(ctx context.Context, in *struct{ Body PesquisaEntrada }) (*struct{ Body PesquisaConsole }, error) {
			v, err := s.CriarPesquisa(ctx, in.Body)
			return &struct{ Body PesquisaConsole }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("plataforma-pesquisas-encerrar", http.MethodPost, "/pesquisas/{id}/encerrar", "CD-37: encerrar a pesquisa (com motivo)", http.StatusNoContent),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body MotivoPublicacaoEntrada
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.EncerrarPesquisa(ctx, uuid.MustParse(in.ID), in.Body))
		})
	huma.Register(api, op("plataforma-pesquisas-respostas", http.MethodGet, "/pesquisas/{id}/respostas", "CD-37: notas e comentários de uma pesquisa"),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{ Body PesquisaRespostas }, error) {
			v, err := s.RespostasDaPesquisa(ctx, uuid.MustParse(in.ID))
			return &struct{ Body PesquisaRespostas }{v}, httpapi.Err(ctx, err)
		})
}

// registrarNovidadesEmpresa são as rotas do ERP: a própria pessoa lê, marca como lida e responde. Valem com o plano vencido. A sessão de
// suporte não as alcança (a lista de leituras de suporte é fechada).
func (s *Service) registrarNovidadesEmpresa(api huma.API) {
	rota := func(id, metodo, caminho, resumo string, status ...int) huma.Operation {
		o := huma.Operation{OperationID: id, Method: metodo, Path: "/conta" + caminho, Summary: resumo, Tags: []string{"Suporte"}, Security: httpapi.Bearer}
		if len(status) > 0 {
			o.DefaultStatus = status[0]
		}
		return httpapi.SemGuardaPlano(o)
	}
	huma.Register(api, rota("listar-novidades", http.MethodGet, "/novidades", "Novidades do Nitrous publicadas para a empresa, com a marca de leitura da pessoa"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body NovidadesERP }, error) {
			v, err := s.NovidadesDaEmpresa(ctx)
			return &struct{ Body NovidadesERP }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, rota("marcar-novidade-lida", http.MethodPost, "/novidades/{id}/lida", "Marcar uma novidade como lida", http.StatusNoContent),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.MarcarNovidadeLida(ctx, uuid.MustParse(in.ID)))
		})
	huma.Register(api, rota("obter-pesquisa-satisfacao-plataforma", http.MethodGet, "/pesquisa", "Pesquisa de satisfação do Nitrous a mostrar para a pessoa"),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body PesquisaDaPessoaERP }, error) {
			v, err := s.PesquisaDaPessoa(ctx)
			return &struct{ Body PesquisaDaPessoaERP }{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, rota("responder-pesquisa-satisfacao-plataforma", http.MethodPost, "/pesquisa/{id}", "Registrar a exibição, a resposta ou o «Agora não» da pesquisa", http.StatusNoContent),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body PesquisaRespostaEntrada
		}) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ResponderPesquisa(ctx, uuid.MustParse(in.ID), in.Body))
		})
}
