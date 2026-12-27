package integracoes

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

type provedorPath struct {
	Provedor string `path:"provedor" doc:"Identificador da integração (consulte /integracoes/catalogo)"`
}

type conexaoPath struct {
	ID uuid.UUID `path:"id"`
}

type configurarIn struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		Config map[string]any `json:"config" doc:"Correios: {\"servicos\":[{\"codigo\":\"03298\",\"nome\":\"PAC\"}]}; Jadlog: {\"modalidades\":[{\"codigo\":\"3\",\"nome\":\".Package\"}]}"`
	}
}

type iniciarIn struct {
	Provedor string `path:"provedor"`
	Body     struct {
		Ambiente string `json:"ambiente,omitempty" enum:"producao,sandbox"`
		Apelido  string `json:"apelido,omitempty" maxLength:"60"`
	}
}

type chavesIn struct {
	Provedor string `path:"provedor"`
	Body     IntegChavesIn
}

type novasChavesIn struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		Campos map[string]string `json:"campos"`
	}
}

type atividadeIn struct {
	Provedor string `path:"provedor"`
	Page     int    `query:"page" default:"1" minimum:"1"`
	PerPage  int    `query:"per_page" default:"25" minimum:"1" maximum:"200"`
}

// Register expõe a Central na API. (O retorno público do OAuth fica em http_oauth.go.) Ver exige integracoes.ver; conectar, testar e desconectar, integracoes.configurar (e a
// permissão do módulo de origem quando a integração já tem tela própria). Sugerir vale para qualquer pessoa autenticada.
func (s *Service) Register(api huma.API) {
	tag := []string{"Integrações"}
	s.registrarOAuth(api)
	huma.Register(api, huma.Operation{OperationID: "catalogo-integracoes", Method: http.MethodGet, Path: "/integracoes/catalogo", Summary: "Catálogo de integrações com o estado da empresa",
		Description: "Cartões por categoria com o estado derivado (Disponível, Conectada, Com erro, Em breve, Requer contrato). O Mercado Livre e o Banco Inter são lidos dos módulos deles, sem alterá-los. Requer integracoes.ver.",
		Tags:        tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body IntegCatalogo }, error) {
			out, err := s.Catalogo(ctx)
			return &struct{ Body IntegCatalogo }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "obter-integracao", Method: http.MethodGet, Path: "/integracoes/provedores/{provedor}", Summary: "Detalhe de uma integração",
		Description: "Função, requisitos, onde é exibida, as conexões da empresa e a atividade recente. Nunca traz credenciais. Requer integracoes.ver.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *provedorPath) (*struct{ Body IntegDetalhe }, error) {
			out, err := s.Detalhe(ctx, in.Provedor)
			return &struct{ Body IntegDetalhe }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "atividade-integracao", Method: http.MethodGet, Path: "/integracoes/provedores/{provedor}/atividade", Summary: "Atividade de uma integração",
		Description: "Da mais nova para a mais antiga. Requer integracoes.ver (e canais.ver para o Mercado Livre).", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *atividadeIn) (*struct{ Body IntegPaginaEventos }, error) {
			out, err := s.Atividade(ctx, in.Provedor, in.Page, in.PerPage)
			return &struct{ Body IntegPaginaEventos }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "iniciar-conexao-integracao", Method: http.MethodPost, Path: "/integracoes/provedores/{provedor}/conexoes/iniciar", Summary: "Começar a conectar uma integração",
		Description: "Devolve o que fazer: abrir a tela do módulo que já existe (Mercado Livre, Banco Inter), autorizar no site do provedor (OAuth) ou preencher as chaves. 409 quando o conector ainda não existe. Requer integracoes.configurar e a permissão do módulo de origem.",
		Tags:        tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *iniciarIn) (*iniciarOut, error) {
			out, err := s.Iniciar(ctx, in.Provedor, in.Body.Ambiente, in.Body.Apelido)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			r := &iniciarOut{Body: out}
			if out.Nonce != "" {
				r.SetCookie = httpapi.CookieNonceOAuth(NomeCookieNonce, "/v1/integracoes/retorno", out.Nonce, s.configOAuth().publica)
			}
			return r, nil
		})
	huma.Register(api, huma.Operation{OperationID: "conectar-integracao-chaves", Method: http.MethodPost, Path: "/integracoes/provedores/{provedor}/conexoes", Summary: "Conectar uma integração por chaves",
		Description: "Verifica as chaves no provedor; se válidas, salva a conexão com as credenciais cifradas (a resposta nunca as retorna). Requer integracoes.configurar.",
		Tags:        tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *chavesIn) (*struct{ Body IntegConexao }, error) {
			out, err := s.ConectarChaves(ctx, in.Provedor, in.Body)
			return &struct{ Body IntegConexao }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "trocar-credenciais-integracao", Method: http.MethodPut, Path: "/integracoes/conexoes/{id}/credenciais", Summary: "Alterar as credenciais de uma conexão",
		Description: "Verifica as novas chaves no provedor antes de salvar. Requer integracoes.configurar.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *novasChavesIn) (*struct{ Body IntegConexao }, error) {
			out, err := s.NovasChaves(ctx, in.ID, in.Body.Campos)
			return &struct{ Body IntegConexao }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "configurar-conexao-integracao", Method: http.MethodPut, Path: "/integracoes/conexoes/{id}/config", Summary: "Salvar a configuração de uma conexão",
		Description: "Para integrações com configuração por conexão (hoje: os serviços dos Correios e as modalidades da Jadlog a cotar). O conector verifica e normaliza; nunca inclui credencial. Requer integracoes.configurar.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *configurarIn) (*struct{ Body IntegConexao }, error) {
			out, err := s.Configurar(ctx, in.ID, in.Body.Config)
			return &struct{ Body IntegConexao }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "testar-conexao-integracao", Method: http.MethodPost, Path: "/integracoes/conexoes/{id}/testar", Summary: "Testar uma conexão",
		Description: "Confere a credencial no provedor e atualiza o estado. Requer integracoes.configurar.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *conexaoPath) (*struct{ Body IntegConexao }, error) {
			out, err := s.Testar(ctx, in.ID)
			return &struct{ Body IntegConexao }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "desconectar-conexao-integracao", Method: http.MethodPost, Path: "/integracoes/conexoes/{id}/desconectar", Summary: "Desconectar uma conexão",
		Description: "Exclui as credenciais e marca a conexão como desconectada. Requer integracoes.configurar.", Tags: tag, Security: httpapi.Bearer, DefaultStatus: http.StatusNoContent},
		func(ctx context.Context, in *conexaoPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.Desconectar(ctx, in.ID))
		})
	huma.Register(api, huma.Operation{OperationID: "sugerir-integracao", Method: http.MethodPost, Path: "/integracoes/sugestoes", Summary: "Sugerir uma integração",
		Description: "Salva a sugestão da empresa e avisa, no sino, os administradores do produto. Qualquer usuário autenticado; até 10 por dia.", Tags: tag, Security: httpapi.Bearer, DefaultStatus: http.StatusCreated},
		func(ctx context.Context, in *struct{ Body IntegSugestaoIn }) (*struct{ Body IntegSugestaoOut }, error) {
			out, err := s.Sugerir(ctx, in.Body)
			return &struct{ Body IntegSugestaoOut }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "listar-sugestoes-integracao", Method: http.MethodGet, Path: "/integracoes/sugestoes", Summary: "Sugestões recebidas (administração do produto)",
		Description: "As sugestões de todas as empresas. Apenas para usuários da lista NITROUS_ADMIN_PRODUTO_EMAILS; o administrador de uma empresa recebe 403.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []IntegSugestao }, error) {
			out, err := s.ListarSugestoes(ctx)
			return &struct{ Body []IntegSugestao }{out}, httpapi.Err(ctx, err)
		})
}
