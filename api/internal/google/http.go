package google

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/httpapi"
)

type planilhaPath struct {
	ID string `path:"id" doc:"Id do agendamento"`
}

// Register publica as rotas. As do Google ficam na tag «Integrações» (a Central é onde a conexão nasce); conectar a conta é o
// POST /integracoes/provedores/google_agenda/conexoes/iniciar da Central, que devolve o endereço de autorização do Google.
func (s *Service) Register(api huma.API) {
	tag := []string{"Integrações"}
	op := func(id, method, path, resumo, desc string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: resumo, Description: desc, Tags: tag, Security: httpapi.Bearer, DefaultStatus: status}
	}
	huma.Register(api, op("status-google", http.MethodGet, "/google", "Situação da ligação da pessoa com o Google Agenda e Planilhas",
		"A conta Google ligada, o que a pessoa escolheu sincronizar, a última sincronização e o último erro. É sempre a ligação de quem pergunta. Exige agenda.ver ou acesso aos relatórios.", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body GoogleStatus }, error) {
			o, err := s.Status(ctx)
			return &struct{ Body GoogleStatus }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("preferencias-google", http.MethodPut, "/google/preferencias", "Escolher o que sincronizar com o Google",
		"Liga ou desliga a agenda no Google Agenda e o «Ocupado» que volta de lá. Só a pessoa logada.", 0),
		func(ctx context.Context, in *struct{ Body GooglePreferenciasEntrada }) (*struct{ Body GoogleStatus }, error) {
			o, err := s.Preferencias(ctx, in.Body)
			return &struct{ Body GoogleStatus }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("sincronizar-google", http.MethodPost, "/google/sincronizar", "Sincronizar agora com o Google Agenda",
		"Leva a agenda do Nitrous ao calendário «Nitrous» e traz o «Ocupado» do Google, sem esperar a rotina (a cada 5 minutos). Só a pessoa logada.", 0),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body GoogleSincronizacao }, error) {
			o, err := s.Sincronizar(ctx)
			return &struct{ Body GoogleSincronizacao }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("desligar-google", http.MethodDelete, "/google", "Desligar a conta Google",
		"Apaga o calendário «Nitrous» na conta Google, o vínculo e os tokens guardados. O que a pessoa tem no Google fora do calendário «Nitrous» não é tocado. Só a pessoa logada.", http.StatusNoContent),
		func(ctx context.Context, _ *httpapi.Empty) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.Desligar(ctx))
		})
	huma.Register(api, op("obter-planilha-google-relatorio-agendado", http.MethodGet, "/relatorios-agendados/{id}/planilha-google", "Ver se um relatório agendado também vai para uma planilha Google",
		"Só do agendamento de quem pergunta.", 0),
		func(ctx context.Context, in *planilhaPath) (*struct{ Body GooglePlanilha }, error) {
			id, err := idDe(in.ID)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			o, err := s.Planilha(ctx, id)
			return &struct{ Body GooglePlanilha }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("definir-planilha-google-relatorio-agendado", http.MethodPut, "/relatorios-agendados/{id}/planilha-google", "Enviar também o relatório agendado para uma planilha Google",
		"A planilha nasce na primeira entrega, na conta Google de quem agendou, e é atualizada a cada envio. Desligar não apaga a planilha. Só a pessoa logada, no agendamento dela.", 0),
		func(ctx context.Context, in *struct {
			ID   string `path:"id" doc:"Id do agendamento"`
			Body GooglePlanilhaEntrada
		}) (*struct{ Body GooglePlanilha }, error) {
			id, err := idDe(in.ID)
			if err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			o, err := s.DefinirPlanilha(ctx, id, in.Body.Ativo)
			return &struct{ Body GooglePlanilha }{o}, httpapi.Err(ctx, err)
		})
}

func idDe(s string) (uuid.UUID, error) {
	id, err := uuid.Parse(s)
	if err != nil {
		return uuid.Nil, apperr.NotFound("Agendamento")
	}
	return id, nil
}
