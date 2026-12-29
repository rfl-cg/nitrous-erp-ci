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
	s.registrarCredito(api)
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
		Description: "Cria ou atualiza a regra do tipo (e da loja, se informada). Sem regra, ou com ela desativada, nada muda.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body AlcadaRegraInput }) (*struct{ Body []AlcadaRegra }, error) {
			out, err := s.DefinirRegra(ctx, in.Body)
			return &struct{ Body []AlcadaRegra }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "remover-alcada", Method: "DELETE", Path: "/config/alcada/{id}", Summary: "Remover uma regra de alçada", Tags: tag, Security: httpapi.Bearer, DefaultStatus: 204},
		func(ctx context.Context, in *idPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.RemoverRegra(ctx, in.ID))
		})
	huma.Register(api, huma.Operation{OperationID: "obter-opcoes-aprovacao", Method: "GET", Path: "/config/alcada/opcoes", Summary: "Ler os interruptores da aprovação (links por mensagem e política de exportação)", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body OpcoesAprovacao }, error) {
			out, err := s.Opcoes(ctx)
			return &struct{ Body OpcoesAprovacao }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "definir-opcoes-aprovacao", Method: "PUT", Path: "/config/alcada/opcoes", Summary: "Ativar os links por mensagem e definir a política de exportação",
		Description: "Tudo vem desativado por padrão. O link por mensagem é enviado pelo canal da regra (e-mail, notificação no aparelho ou WhatsApp, com envio por e-mail quando o WhatsApp falha) e apenas para quem o nível nomeia; a exportação só obedece com o módulo em modo ativo.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body OpcoesAprovacao }) (*struct{ Body OpcoesAprovacao }, error) {
			out, err := s.DefinirOpcoes(ctx, in.Body)
			return &struct{ Body OpcoesAprovacao }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "listar-substitutos-aprovacao", Method: "GET", Path: "/config/alcada/substitutos", Summary: "Listar os substitutos de quem aprova", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, _ *httpapi.Empty) (*struct{ Body []Substituto }, error) {
			out, err := s.Substitutos(ctx)
			return &struct{ Body []Substituto }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "definir-substituto-aprovacao", Method: "POST", Path: "/config/alcada/substitutos", Summary: "Cadastrar quem aprova no lugar de um titular durante um período",
		Description: "Quem configura a alçada cadastra para qualquer titular; o titular que aprova cadastra o próprio substituto. O substituto nunca decide o que ele mesmo pediu.", Tags: tag, Security: httpapi.Bearer, DefaultStatus: 201},
		func(ctx context.Context, in *struct{ Body SubstitutoInput }) (*struct{ Body Substituto }, error) {
			out, err := s.DefinirSubstituto(ctx, in.Body)
			return &struct{ Body Substituto }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "remover-substituto-aprovacao", Method: "DELETE", Path: "/config/alcada/substitutos/{id}", Summary: "Remover um substituto", Tags: tag, Security: httpapi.Bearer, DefaultStatus: 204},
		func(ctx context.Context, in *idPath) (*struct{}, error) {
			return nil, httpapi.Err(ctx, s.RemoverSubstituto(ctx, in.ID))
		})
	huma.Register(api, huma.Operation{OperationID: "listar-aprovacoes", Method: "GET", Path: "/aprovacoes", Summary: "Listar as aprovações de compra, de pagamento e de venda", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *AprovacaoFiltro) (*struct{ Body AprovacaoPagina }, error) {
			out, err := s.Listar(ctx, *in)
			return &struct{ Body AprovacaoPagina }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "situacao-aprovacao", Method: "GET", Path: "/aprovacoes/situacao", Summary: "Dizer se a compra ou a conta a pagar precisa de aprovação e a situação atual",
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
	huma.Register(api, huma.Operation{OperationID: "aprovar-aprovacao", Method: "POST", Path: "/aprovacoes/{id}/aprovar", Summary: "Aprovar (somente usuário conectado, e não quem pediu)", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body DecisaoInput
		}) (*struct{ Body Aprovacao }, error) {
			out, err := s.Aprovar(ctx, in.ID, in.Body)
			return &struct{ Body Aprovacao }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "aprovar-aprovacoes-em-lote", Method: "POST", Path: "/aprovacoes/lote", Summary: "Aprovar vários pedidos de uma vez, abaixo do valor por item (somente usuário conectado)",
		Description: "Só pedidos de compra, pagamento e venda com valor abaixo do definido nas opções da alçada (vazio: desativado), com «APROVAR n» e a soma. Exportação, liberação de limite do vendedor e pedidos de agente não são incluídos. Cada pedido é decidido e registrado individualmente.", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct{ Body LoteAprovacaoInput }) (*struct{ Body LoteAprovacao }, error) {
			out, err := s.AprovarLote(ctx, in.Body)
			return &struct{ Body LoteAprovacao }{out}, httpapi.Err(ctx, err)
		})
	huma.Register(api, huma.Operation{OperationID: "rejeitar-aprovacao", Method: "POST", Path: "/aprovacoes/{id}/rejeitar", Summary: "Rejeitar, com o motivo (somente usuário conectado, e não quem pediu)", Tags: tag, Security: httpapi.Bearer},
		func(ctx context.Context, in *struct {
			ID   uuid.UUID `path:"id"`
			Body DecisaoInput
		}) (*struct{ Body Aprovacao }, error) {
			out, err := s.Rejeitar(ctx, in.ID, in.Body)
			return &struct{ Body Aprovacao }{out}, httpapi.Err(ctx, err)
		})
}
