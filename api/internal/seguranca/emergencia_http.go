package seguranca

import (
	"context"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/httpapi"
)

type emergenciaListarIn struct {
	Pendentes bool `query:"pendentes" doc:"Apenas as encerradas que ainda aguardam a revisão de outra pessoa"`
	Page      int  `query:"page" default:"1" minimum:"1"`
	PerPage   int  `query:"per_page" default:"25" minimum:"1" maximum:"100"`
}

func (s *Service) registrarEmergencia(api huma.API) {
	tag := []string{"Segurança"}
	propria := acesso.Declarar(nil, "*") // cada rota confere no service quem pode (o dono, quem ele marcou ou quem audita)
	auditor := acesso.Declarar(nil, PermVer)
	huma.Register(api, huma.Operation{OperationID: "estado-emergencia", Method: "GET", Path: "/acesso/emergencia/estado", Summary: "Meu acesso de emergência",
		Description: "Informa se o usuário pode usar o acesso de emergência (dono ou autorizado por ele) e a situação atual do seu acesso.", Tags: tag, Security: httpapi.Bearer, Metadata: propria},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body EmergenciaEstado }, error) {
			out, err := s.EmergenciaDaPessoa(ctx)
			return &struct{ Body EmergenciaEstado }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "iniciar-emergencia", Method: "POST", Path: "/acesso/emergencia", Summary: "Entrar em acesso de emergência", DefaultStatus: 201,
		Description: "Exige o motivo (20 caracteres ou mais) e o código do aplicativo autenticador. Libera todo o acesso por 15 a 240 minutos (padrão 60), sempre com alerta aos administradores, cada requisição registrada na trilha e revisão obrigatória de outra pessoa. Não se aplica a chaves de API nem agentes (MCP).",
		Tags:        tag, Security: httpapi.Bearer, Metadata: propria},
		func(ctx context.Context, in *struct{ Body EmergenciaIniciarIn }) (*struct{ Body EmergenciaItem }, error) {
			out, err := s.IniciarEmergencia(ctx, in.Body)
			return &struct{ Body EmergenciaItem }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "encerrar-emergencia", Method: "POST", Path: "/acesso/emergencia/encerrar", Summary: "Encerrar o meu acesso de emergência",
		Tags: tag, Security: httpapi.Bearer, Metadata: propria},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body EmergenciaItem }, error) {
			out, err := s.EncerrarEmergencia(ctx)
			return &struct{ Body EmergenciaItem }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "listar-emergencias", Method: "GET", Path: "/acesso/emergencia", Summary: "Acessos de emergência da empresa",
		Description: "Usuário, motivo, relatório das ações e revisão. Exige config.seguranca.", Tags: tag, Security: httpapi.Bearer, Metadata: auditor},
		func(ctx context.Context, in *emergenciaListarIn) (*struct{ Body EmergenciaPagina }, error) {
			out, err := s.ListarEmergencias(ctx, in.Pendentes, in.Page, in.PerPage)
			return &struct{ Body EmergenciaPagina }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "revisar-emergencia", Method: "POST", Path: "/acesso/emergencia/{id}/revisao", Summary: "Registrar a revisão de uma emergência",
		Description: "Outro administrador revisa as ações realizadas. Quem usou a emergência não pode revisá-la. Exige config.seguranca.", Tags: tag, Security: httpapi.Bearer, Metadata: auditor},
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body EmergenciaRevisaoIn
		}) (*struct{ Body EmergenciaItem }, error) {
			out, err := s.RevisarEmergencia(ctx, in.ID, in.Body)
			return &struct{ Body EmergenciaItem }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "ler-config-emergencia", Method: "GET", Path: "/acesso/emergencia/config", Summary: "Duração e pessoas do acesso de emergência", Tags: tag, Security: httpapi.Bearer, Metadata: auditor},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body EmergenciaConfig }, error) {
			out, err := s.LerConfigEmergencia(ctx)
			return &struct{ Body EmergenciaConfig }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "salvar-config-emergencia", Method: "PUT", Path: "/acesso/emergencia/config", Summary: "Definir a duração e os usuários autorizados a usar a emergência",
		Description: "Apenas o dono da empresa: 15 a 240 minutos e no máximo 3 pessoas além dele.", Tags: tag, Security: httpapi.Bearer, Metadata: propria},
		func(ctx context.Context, in *struct{ Body EmergenciaConfigIn }) (*struct{ Body EmergenciaConfig }, error) {
			out, err := s.SalvarConfigEmergencia(ctx, in.Body)
			return &struct{ Body EmergenciaConfig }{out}, httpapi.Err(ctx, err)
		})
}
