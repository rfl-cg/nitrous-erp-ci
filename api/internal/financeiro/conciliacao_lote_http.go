package financeiro

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
)

type LotePath struct {
	ID     string `path:"id" format:"uuid"`
	LoteID string `path:"lote_id" format:"uuid"`
}

// registrarConciliacaoLote registra as rotas da OE-14: regras salvas, conciliação em lote e linha dividida.
func (s *Service) registrarConciliacaoLote(api huma.API, reg func(tag, id, method, path, summary string, status int) huma.Operation) {
	const tag = "Conciliação bancária"
	huma.Register(api, reg(tag, "listar-regras-conciliacao", http.MethodGet, "/financeiro/conciliacao/regras", "Regras salvas da conciliação, na ordem em que valem (a primeira que corresponder)", 0),
		func(ctx context.Context, in *struct {
			ContaID string `query:"conta_id" doc:"Só as regras que valem para esta conta (inclui as de todas as contas)"`
		}) (*httpapi.Corpo[[]RegraConciliacao], error) {
			resultado, err := s.ListarRegrasConciliacao(ctx, in.ContaID)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, idempotencia.Marcar(reg(tag, "criar-regra-conciliacao", http.MethodPost, "/financeiro/conciliacao/regras", "Criar uma regra salva (texto da descrição, faixa de valor, sentido → criar lançamento ou baixar em aberto)", 201)),
		func(ctx context.Context, in *httpapi.Corpo[RegraConciliacaoInput]) (*httpapi.Corpo[RegraConciliacao], error) {
			resultado, err := s.CriarRegraConciliacao(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "ordenar-regras-conciliacao", http.MethodPost, "/financeiro/conciliacao/regras/ordem", "Definir a ordem de prioridade das regras", 0),
		func(ctx context.Context, in *httpapi.Corpo[OrdenarRegrasInput]) (*httpapi.Corpo[[]RegraConciliacao], error) {
			resultado, err := s.OrdenarRegrasConciliacao(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "atualizar-regra-conciliacao", http.MethodPut, "/financeiro/conciliacao/regras/{id}", "Alterar, pausar ou reativar uma regra", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body RegraConciliacaoInput
		}) (*httpapi.Corpo[RegraConciliacao], error) {
			resultado, err := s.AtualizarRegraConciliacao(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "excluir-regra-conciliacao", http.MethodDelete, "/financeiro/conciliacao/regras/{id}", "Excluir uma regra (as linhas que ela resolveu continuam conciliadas)", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.ExcluirRegraConciliacao(ctx, uuid.MustParse(in.ID)))
		})
	huma.Register(api, reg(tag, "conciliar-lote-extrato", http.MethodPost, "/financeiro/extratos/{id}/lote", "Conciliar várias linhas de uma vez (as escolhidas ou as de confiança alta), numa transação só; com simular, mostra o resultado sem gravar", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body ConciliarLoteInput
		}) (*httpapi.Corpo[ResultadoLote], error) {
			resultado, err := s.ConciliarLote(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "listar-lotes-extrato", http.MethodGet, "/financeiro/extratos/{id}/lotes", "Lotes de conciliação do extrato, do mais recente ao mais antigo", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[[]LoteConciliacao], error) {
			resultado, err := s.ListarLotes(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "desfazer-lote-extrato", http.MethodPost, "/financeiro/extratos/{id}/lotes/{lote_id}/desfazer", "Desfazer o lote inteiro (tudo ou nada): estorna as baixas e cancela os lançamentos criados pelas linhas", 0),
		func(ctx context.Context, in *LotePath) (*httpapi.Corpo[ResultadoLote], error) {
			resultado, err := s.DesfazerLote(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.LoteID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg(tag, "dividir-linha-extrato", http.MethodPost, "/financeiro/extratos/{id}/linhas/{linha_id}/agrupar", "Conciliar uma linha com vários lançamentos em aberto (ex.: a maquininha liquida 8 vendas num crédito); a soma precisa fechar", 0),
		func(ctx context.Context, in *struct {
			ExtratoLinhaPath
			Body AgruparLinhaInput
		}) (*httpapi.Corpo[ExtratoLinhaBancaria], error) {
			resultado, err := s.AgruparLinha(ctx, uuid.MustParse(in.ID), uuid.MustParse(in.LinhaID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
}
