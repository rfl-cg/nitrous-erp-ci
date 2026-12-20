package aprovacao

import (
	"context"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

type idPath struct {
	ID uuid.UUID `path:"id"`
}

type situacaoIn struct {
	Tipo   string    `query:"tipo" enum:"compra,pagamento,venda"`
	AlvoID uuid.UUID `query:"alvo_id" format:"uuid"`
}

func (s *Service) Register(api huma.API) {
	tag := []string{"Aprovações"}
	huma.Register(api, huma.Operation{OperationID: "acessar-link-aprovacao", Method: "POST", Path: "/aprovacoes/link", Summary: "Consultar ou decidir com link pessoal e sessão", Tags: tag, Security: httpapi.Bearer}, func(ctx context.Context, in *struct{ Body PedidoLinkAprovacao }) (*struct{ Body Aprovacao }, error) {
		out, err := s.PeloLink(ctx, in.Body)
		return &struct{ Body Aprovacao }{out}, httpapi.Err(ctx, err)
	})
	huma.Register(api, huma.Operation{OperationID: "obter-alcada", Method: "GET", Path: "/config/alcada", Summary: "Consultar as regras de alçada de compra, de pagamento e de venda", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []AlcadaRegra }, error) {
			out, err := s.Regras(ctx)
			return &struct{ Body []AlcadaRegra }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "definir-alcada", Method: "PUT", Path: "/config/alcada", Summary: "Definir a alçada de compra, de pagamento ou de venda da empresa ou de uma loja",
		Description: "Cria ou atualiza a regra do tipo (e da loja, se informada). Sem regra, ou desligada, nada muda.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body AlcadaRegraInput }) (*struct{ Body []AlcadaRegra }, error) {
			out, err := s.DefinirRegra(ctx, in.Body)
			return &struct{ Body []AlcadaRegra }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "remover-alcada", Method: "DELETE", Path: "/config/alcada/{id}", Summary: "Remover uma regra de alçada", Tags: tag, Security: httpapi.Bearer, DefaultStatus: 204},
		func(ctx context.Context, in *idPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.RemoverRegra(ctx, in.ID))
		})
	huma.Register(api, huma.Operation{OperationID: "listar-aprovacoes", Method: "GET", Path: "/aprovacoes", Summary: "Listar as aprovações de compra, de pagamento e de venda", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *AprovacaoFiltro) (*struct{ Body AprovacaoPagina }, error) {
			out, err := s.Listar(ctx, *in)
			return &struct{ Body AprovacaoPagina }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "situacao-aprovacao", Method: "GET", Path: "/aprovacoes/situacao", Summary: "Dizer se a compra ou a conta a pagar precisa de aprovação e em que pé está",
		Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *situacaoIn) (*struct{ Body AprovacaoSituacao }, error) {
			out, err := s.Situacao(ctx, Tipo(in.Tipo), in.AlvoID)
			return &struct{ Body AprovacaoSituacao }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "solicitar-aprovacao", Method: "POST", Path: "/aprovacoes", Summary: "Pedir a aprovação de uma compra, de um pagamento ou de uma venda acima da alçada",
		Tags: tag, Security: httpapi.Bearer, DefaultStatus: 201},
		func(ctx context.Context, in *struct{ Body SolicitarAprovacaoInput }) (*struct{ Body Aprovacao }, error) {
			out, err := s.Solicitar(ctx, in.Body)
			return &struct{ Body Aprovacao }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "aprovar-aprovacao", Method: "POST", Path: "/aprovacoes/{id}/aprovar", Summary: "Aprovar (só pessoa logada, e não quem pediu)", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body DecisaoInput
		}) (*struct{ Body Aprovacao }, error) {
			out, err := s.Aprovar(ctx, in.ID, in.Body)
			return &struct{ Body Aprovacao }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "rejeitar-aprovacao", Method: "POST", Path: "/aprovacoes/{id}/rejeitar", Summary: "Rejeitar, com o motivo (só pessoa logada, e não quem pediu)", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body DecisaoInput
		}) (*struct{ Body Aprovacao }, error) {
			out, err := s.Rejeitar(ctx, in.ID, in.Body)
			return &struct{ Body Aprovacao }{out}, httpapi.Err(ctx, err)
		})
}
