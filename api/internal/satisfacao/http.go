package satisfacao

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/perms"
)

// PrefixoPublico é o começo do endereço das rotas sem login (os cabeçalhos de sigilo valem para ele: httpapi.LinkSigiloso).
const PrefixoPublico = "/v1/publico/satisfacao/"

type respostaReq struct {
	httpapi.TokenLink
	remoto string
	Body   RespostaSatisfacaoInput
}

// Resolve guarda o IP de quem chamou, para o limite de respostas.
func (r *respostaReq) Resolve(ctx huma.Context) []error {
	r.remoto = ctx.RemoteAddr()
	return nil
}

// Register põe a pesquisa de satisfação na API: configuração e resultado (com login) e o link público do cliente (sem login).
// O MCP chama os mesmos métodos do Service.
func (s *Service) Register(api huma.API) {
	tag := []string{"Vendas: pesquisa de satisfação"}
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: tag, Security: httpapi.Bearer}
	}
	huma.Register(api, op("ler-satisfacao-config", http.MethodGet, "/vendas/satisfacao/config", "Consultar a configuração da pesquisa de satisfação pós-venda"),
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[ConfigSatisfacao], error) {
			resultado, err := s.Config(ctx)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, op("salvar-satisfacao-config", http.MethodPut, "/vendas/satisfacao/config", "Ativar, desativar e ajustar a pesquisa de satisfação (dias depois da venda, validade do link e lojas)"),
		func(ctx context.Context, in *httpapi.Corpo[EntradaConfigSatisfacao]) (*httpapi.Corpo[ConfigSatisfacao], error) {
			resultado, err := s.SalvarConfig(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, op("resultado-satisfacao", http.MethodGet, "/vendas/satisfacao/resultado", "Nota média e NPS do período, por loja e por vendedor"),
		func(ctx context.Context, in *struct {
			De  string `query:"de" required:"false" doc:"AAAA-MM-DD. Vazio: início do mês"`
			Ate string `query:"ate" required:"false" doc:"AAAA-MM-DD. Vazio: hoje"`
		}) (*httpapi.Corpo[ResultadoSatisfacao], error) {
			resultado, err := s.Resultado(ctx, in.De, in.Ate)
			return httpapi.Ok(ctx, resultado, err)
		})

	pub := func(id, method, summary string, max int64) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: "/publico/satisfacao/{token}", Summary: summary, Tags: []string{"Vendas: link público"}, MaxBodyBytes: max}
	}
	huma.Register(api, pub("pesquisa-publica", http.MethodGet, "Pesquisa de satisfação vista pelo cliente", 0),
		func(ctx context.Context, in *httpapi.TokenLink) (*httpapi.Corpo[PesquisaSatisfacaoPublica], error) {
			resultado, err := s.PesquisaPorToken(ctx, in.Token)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, pub("responder-pesquisa", http.MethodPost, "Cliente responde a pesquisa (nota de 0 a 10 e comentário). Uma resposta por link", 8192),
		func(ctx context.Context, in *respostaReq) (*httpapi.Corpo[PesquisaSatisfacaoPublica], error) {
			resultado, err := s.Responder(ctx, in.Token, in.remoto, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
}

// PublicadasSatisfacao é a resposta da rota de teste.
type PublicadasSatisfacao struct {
	Publicadas int `json:"publicadas"`
}

// RegisterTeste só é registrado em dev e test (nunca em produção): publica agora as pesquisas devidas da empresa, para os testes de
// ponta a ponta (a rotina diária já passou quando o teste monta a venda). O envio segue o caminho normal (despachante e e-mail).
func (s *Service) RegisterTeste(api huma.API) {
	huma.Register(api, huma.Operation{OperationID: "executar-satisfacao-teste", Method: http.MethodPost, Path: "/vendas/satisfacao/executar", Summary: "Publicar imediatamente as pesquisas pendentes (só dev/test)", Tags: []string{"Vendas: pesquisa de satisfação"}, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*httpapi.Corpo[PublicadasSatisfacao], error) {
			if err := perms.Require(ctx, PermConfig); err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			var n int
			var err error
			if s.publicar != nil {
				n, err = s.publicar(ctx)
			}
			return httpapi.Ok(ctx, PublicadasSatisfacao{n}, err)
		})
}
