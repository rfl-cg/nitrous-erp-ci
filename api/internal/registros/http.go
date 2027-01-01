package registros

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/httpapi"
)

// ListaIn são os filtros da lista (os mesmos no console, que ainda filtra por empresa).
type ListaIn struct {
	De        string `query:"de" doc:"AAAA-MM-DD (Brasília) ou instante RFC 3339. Padrão: 24 horas antes do fim"`
	Ate       string `query:"ate" doc:"AAAA-MM-DD (inclui o dia) ou instante RFC 3339 (exclusivo). Padrão: agora"`
	Area      string `query:"area" doc:"vendas, cadastros, estoque, compras, financeiro, fiscal, integracoes, mensagens, ia, seguranca, tarefas, plataforma ou outros"`
	Tipo      string `query:"tipo" enum:"alteracoes,acessos,integracoes,console,tecnicos," doc:"Vazio: todos"`
	Gravidade string `query:"gravidade" enum:"erro,aviso,info," doc:"Vazio: todas"`
	Codigo    string `query:"codigo" maxLength:"100" doc:"Código da operação, identificador do objeto ou código da ação"`
	Q         string `query:"q" maxLength:"100" doc:"Procura só em códigos e nomes de ação, nunca no conteúdo"`
	Cursor    string `query:"cursor" maxLength:"200" doc:"O «proximo» da resposta anterior"`
	Page      int    `query:"page" default:"1" minimum:"1"`
	PerPage   int    `query:"per_page" default:"50" minimum:"1" maximum:"100"`
}

// Filtro converte a entrada HTTP no filtro do service.
func (in ListaIn) Filtro() FiltroRegistros {
	return FiltroRegistros{De: in.De, Ate: in.Ate, Area: in.Area, Tipo: in.Tipo, Gravidade: in.Gravidade, Codigo: in.Codigo, Q: in.Q, Cursor: in.Cursor, Page: in.Page, PerPage: in.PerPage}
}

// Register expõe as rotas da própria empresa.
func (s *Service) Register(api huma.API) {
	huma.Register(api, huma.Operation{OperationID: "listar-registros", Method: http.MethodGet, Path: "/registros", Summary: "Registros da empresa",
		Description: "Alterações, acessos e integrações da própria empresa, do mais recente para o mais antigo, sem o valor de antes e de depois. Período padrão de 24 horas e máximo de 31 dias. Exige config.seguranca ou config.registros.ver.",
		Tags:        []string{"Segurança"}, Security: httpapi.Bearer, Metadata: acesso.Declarar(nil, permLista)},
		func(ctx context.Context, in *ListaIn) (*struct{ Body PaginaRegistros }, error) {
			out, err := s.Listar(ctx, in.Filtro())
			return &struct{ Body PaginaRegistros }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "obter-registro", Method: http.MethodGet, Path: "/registros/{fonte}/{id}", Summary: "Registro da empresa",
		Description: "Um registro da própria empresa e, nas alterações, o valor de antes e de depois quando o histórico do próprio cadastro os mostra à pessoa (mesma permissão, loja e campos restritos). Exige config.registros.ver.",
		Tags:        []string{"Segurança"}, Security: httpapi.Bearer, Metadata: acesso.Declarar(nil, PermVer)},
		func(ctx context.Context, in *struct {
			Fonte string `path:"fonte" enum:"alteracoes,acessos,integracoes,banco,notas"`
			ID    string `path:"id" format:"uuid"`
		}) (*struct{ Body DetalheRegistro }, error) {
			out, err := s.Obter(ctx, in.Fonte, uuid.MustParse(in.ID))
			return &struct{ Body DetalheRegistro }{out}, httpapi.Err(ctx, err)
		})
}
