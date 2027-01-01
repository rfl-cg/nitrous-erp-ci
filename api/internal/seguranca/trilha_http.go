package seguranca

import (
	"context"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/acessolog"
	"nitrous/api/internal/platform/httpapi"
)

type trilhaListarIn struct {
	De         string    `query:"de" doc:"AAAA-MM-DD (Brasília)"`
	Ate        string    `query:"ate" doc:"AAAA-MM-DD, inclusive"`
	Evento     string    `query:"evento" enum:"ver,listar,revelar,exportar,imprimir,enviar,negado,aprovado,rejeitado,emergencia,politica," doc:"Vazio: todos"`
	UsuarioID  uuid.UUID `query:"usuario_id" format:"uuid" doc:"Apenas as linhas desta pessoa"`
	Dominio    string    `query:"dominio" doc:"Código do domínio, como clientes ou financeiro.receber"`
	Canal      string    `query:"canal" enum:"api,mcp," doc:"Vazio: todos"`
	Emergencia bool      `query:"emergencia" doc:"Apenas as linhas feitas em acesso de emergência"`
	Page       int       `query:"page" default:"1" minimum:"1"`
	PerPage    int       `query:"per_page" default:"50" minimum:"1" maximum:"200"`
}

type trilhaIntegridadeIn struct {
	De  string `query:"de" doc:"AAAA-MM-DD (Brasília). Padrão: 30 dias antes do fim"`
	Ate string `query:"ate" doc:"AAAA-MM-DD, inclusive. Padrão: agora"`
}

type trilhaMeuIn struct {
	De      string `query:"de" doc:"AAAA-MM-DD (Brasília)"`
	Ate     string `query:"ate" doc:"AAAA-MM-DD, inclusive"`
	Page    int    `query:"page" default:"1" minimum:"1"`
	PerPage int    `query:"per_page" default:"50" minimum:"1" maximum:"200"`
}

// TrilhaConfigIn é o corpo do PUT da retenção.
type TrilhaConfigIn struct {
	RetencaoMeses int `json:"retencao_meses" minimum:"6" maximum:"60" doc:"Meses de retenção da trilha de acesso"`
}

func (s *Service) registrarTrilha(api huma.API) {
	tag := []string{"Segurança"}
	auditor := acesso.Declarar(nil, PermVer)
	huma.Register(api, huma.Operation{OperationID: "listar-trilha-acesso", Method: "GET", Path: "/acesso/auditoria", Summary: "Trilha de acesso da empresa",
		Description: "Leituras sensíveis, exportações, impressões, revelações, recusas, aprovações, emergências e mudanças de política, mais recentes primeiro. Apenas ids, contagens e códigos: nunca o valor lido. Exige config.seguranca.", Tags: tag, Security: httpapi.Bearer, Metadata: auditor},
		func(ctx context.Context, in *trilhaListarIn) (*struct{ Body acessolog.PaginaTrilha }, error) {
			out, err := s.ListarTrilha(ctx, FiltroTrilhaIn{De: in.De, Ate: in.Ate, Evento: in.Evento, UsuarioID: in.UsuarioID, Dominio: in.Dominio, Canal: in.Canal,
				Emergencia: in.Emergencia, Page: in.Page, PerPage: in.PerPage})
			return &struct{ Body acessolog.PaginaTrilha }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "verificar-trilha-acesso", Method: "GET", Path: "/acesso/auditoria/integridade", Summary: "Verificar a integridade da trilha de acesso",
		Description: "Recalcula a cadeia de hash da empresa no período e informa «íntegro» ou o primeiro elo rompido. Exige config.seguranca.", Tags: tag, Security: httpapi.Bearer, Metadata: auditor},
		func(ctx context.Context, in *trilhaIntegridadeIn) (*struct{ Body acessolog.IntegridadeTrilha }, error) {
			out, err := s.VerificarTrilha(ctx, in.De, in.Ate)
			return &struct{ Body acessolog.IntegridadeTrilha }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "ler-config-trilha-acesso", Method: "GET", Path: "/acesso/auditoria/config", Summary: "Retenção da trilha de acesso", Tags: tag, Security: httpapi.Bearer, Metadata: auditor},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body acessolog.ConfigTrilha }, error) {
			out, err := s.LerConfigTrilha(ctx)
			return &struct{ Body acessolog.ConfigTrilha }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-config-trilha-acesso", Method: "PUT", Path: "/acesso/auditoria/config", Summary: "Escolher a retenção da trilha de acesso (6 a 60 meses)",
		Description: "O expurgo só ocorre se a plataforma o ativar; a escolha aplica-se quando ele for executado.", Tags: tag, Security: httpapi.Bearer, Metadata: auditor},
		func(ctx context.Context, in *struct{ Body TrilhaConfigIn }) (*struct{ Body acessolog.ConfigTrilha }, error) {
			out, err := s.SalvarConfigTrilha(ctx, in.Body.RetencaoMeses)
			return &struct{ Body acessolog.ConfigTrilha }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "meu-historico-acesso", Method: "GET", Path: "/eu/acesso/historico", Summary: "Meu histórico de acesso",
		Description: "Ações do próprio usuário nos domínios sensíveis (e as dos agentes conectados por ele). Cada usuário vê apenas as suas.", Tags: tag, Security: httpapi.Bearer, Metadata: acesso.Declarar(nil, "*")},
		func(ctx context.Context, in *trilhaMeuIn) (*struct{ Body acessolog.PaginaTrilha }, error) {
			out, err := s.MeuHistoricoAcesso(ctx, in.De, in.Ate, in.Page, in.PerPage)
			return &struct{ Body acessolog.PaginaTrilha }{out}, httpapi.Err(ctx, err)
		})
}
