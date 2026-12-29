package conversa

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) Register(api huma.API) {
	tag := []string{"Conversa que opera o ERP"}
	huma.Register(api, huma.Operation{OperationID: "estado-pedido-vivo", Method: http.MethodGet, Path: "/ia/pedido-vivo", Summary: "O pedido que a sua conversa está montando (o mesmo orçamento da tela de Orçamentos)", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body EstadoConversa }, error) {
			o, err := s.Estado(ctx)
			return &struct{ Body EstadoConversa }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "comando-pedido-vivo", Method: http.MethodPost, Path: "/ia/pedido-vivo/comando", Summary: "Executar um comando de voz, texto ou toque no pedido vivo (interpretador local; IA só se pedida)", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body ComandoInput }) (*struct{ Body ComandoOutput }, error) {
			o, err := s.Executar(ctx, in.Body)
			return &struct{ Body ComandoOutput }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "ler-arquivo-pedido-vivo", Method: http.MethodPost, Path: "/ia/pedido-vivo/ler-arquivo", Summary: "Ler foto, PDF, planilha ou áudio de um pedido e devolver as linhas para conferir (rascunho: nada é salvo nem armazenado)", Tags: tag, Security: httpapi.Bearer, MaxBodyBytes: maxArquivoPedido},
		func(ctx context.Context, in *struct {
			DuracaoMs int `query:"duracao_ms" minimum:"0" maximum:"600000" doc:"Só para áudio: a duração, em milissegundos"`
			RawBody   []byte
		}) (*struct{ Body LeituraPedido }, error) {
			o, err := s.LerArquivoPedido(ctx, in.RawBody, in.DuracaoMs)
			return &struct{ Body LeituraPedido }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "aplicar-leitura-pedido-vivo", Method: http.MethodPost, Path: "/ia/pedido-vivo/ler-arquivo/aplicar", Summary: "Colocar no pedido vivo as linhas lidas de um arquivo que a pessoa conferiu (mesmas regras de preço, alçada e estoque do pedido digitado)", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body AplicarLeituraInput }) (*struct{ Body ComandoOutput }, error) {
			o, err := s.AplicarLeitura(ctx, in.Body)
			return &struct{ Body ComandoOutput }{o}, httpapi.Err(ctx, err)
		})
	s.registrarAnotarAgenda(api, []string{"Agenda"})
	huma.Register(api, huma.Operation{OperationID: "transcrever-voz-ia", Method: http.MethodPost, Path: "/ia/transcrever", Summary: "Transcrever um áudio curto (aparelho sem reconhecimento de voz); o áudio não é armazenado", Tags: tag, Security: httpapi.Bearer, MaxBodyBytes: maxAudioBytes, Metadata: map[string]any{httpapi.MetaSemGuardaPlano: true}},
		func(ctx context.Context, in *struct {
			ContentType string `header:"Content-Type"`
			DuracaoMs   int    `query:"duracao_ms" minimum:"0" maximum:"600000" doc:"Duração do áudio, em milissegundos"`
			RawBody     []byte
		}) (*struct{ Body TranscricaoOutput }, error) {
			o, err := s.Transcrever(ctx, in.RawBody, in.ContentType, in.DuracaoMs)
			return &struct{ Body TranscricaoOutput }{o}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "visita-ditada-campo", Method: http.MethodPost, Path: "/campo/visita-ditada", Summary: "Visita ditada (CRM-G08): transcreve o áudio do check-out e devolve resultado, motivos, observação e próxima visita para conferir; nada é gravado", Tags: []string{"Vendas: Campo"}, Security: httpapi.Bearer, MaxBodyBytes: maxAudioBytes, Metadata: map[string]any{httpapi.MetaSemGuardaPlano: true}},
		func(ctx context.Context, in *struct {
			DuracaoMs int `query:"duracao_ms" minimum:"0" maximum:"600000" doc:"Duração do áudio, em milissegundos"`
			RawBody   []byte
		}) (*struct{ Body VisitaDitadaOutput }, error) {
			o, err := s.VisitaDitada(ctx, in.RawBody, in.DuracaoMs)
			return &struct{ Body VisitaDitadaOutput }{o}, httpapi.Err(ctx, err)
		})
}
