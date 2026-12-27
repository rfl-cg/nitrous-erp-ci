package financeiro

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

type chequeCarteiraQuery struct {
	LojaID string `query:"loja_id" doc:"Padrão: loja atual. 'todas' = todas as lojas"`
}

func (s *Service) registrarCheques(api huma.API) {
	sec := httpapi.Bearer
	reg := func(id, method, path, summary string, status int) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Financeiro: Cheques recebidos"}, Security: sec, DefaultStatus: status}
	}

	huma.Register(api, reg("listar-cheques", http.MethodGet, "/financeiro/cheques", "Listar cheques recebidos (carteira, depositados, compensados, devolvidos e repassados)", 0),
		func(ctx context.Context, in *FiltroCheques) (*httpapi.Corpo[PaginaCheques], error) {
			resultado, err := s.ListarCheques(ctx, *in)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("carteira-cheques", http.MethodGet, "/financeiro/cheques/carteira", "Cheques em carteira por data (bom para)", 0),
		func(ctx context.Context, in *chequeCarteiraQuery) (*httpapi.Corpo[ChequeCarteira], error) {
			resultado, err := s.CarteiraDeCheques(ctx, in.LojaID)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("criar-cheque", http.MethodPost, "/financeiro/cheques", "Registrar um cheque recebido, ligado à parcela a receber", 201),
		func(ctx context.Context, in *httpapi.Corpo[ChequeInput]) (*httpapi.Corpo[ChequeRecebido], error) {
			resultado, err := s.CriarCheque(ctx, in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("obter-cheque", http.MethodGet, "/financeiro/cheques/{id}", "Ver um cheque", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[ChequeRecebido], error) {
			resultado, err := s.ObterCheque(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("excluir-cheque", http.MethodDelete, "/financeiro/cheques/{id}", "Excluir um cheque que ainda está na carteira", 204),
		func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
			if err := s.ExcluirCheque(ctx, uuid.MustParse(in.ID)); err != nil {
				return nil, httpapi.Err(ctx, err)
			}
			return nil, nil
		})
	huma.Register(api, reg("depositar-cheque", http.MethodPost, "/financeiro/cheques/{id}/depositar", "Depositar o cheque numa conta da empresa (antes do bom para, pede confirmação)", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body ChequeDepositarInput
		}) (*httpapi.Corpo[ChequeRecebido], error) {
			resultado, err := s.DepositarCheque(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("compensar-cheque", http.MethodPost, "/financeiro/cheques/{id}/compensar", "Compensar o cheque depositado: baixa a parcela pelo caminho de sempre", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body ChequeCompensarInput
		}) (*httpapi.Corpo[ChequeRecebido], error) {
			resultado, err := s.CompensarCheque(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("devolver-cheque", http.MethodPost, "/financeiro/cheques/{id}/devolver", "Devolver o cheque: estorna a baixa, reabre a parcela e avisa o cliente na venda", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body ChequeDevolverInput
		}) (*httpapi.Corpo[ChequeRecebido], error) {
			resultado, err := s.DevolverCheque(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("reapresentar-cheque", http.MethodPost, "/financeiro/cheques/{id}/reapresentar", "Reapresentar o cheque devolvido: volta à carteira para depositar de novo (só depois da primeira devolução)", 0),
		func(ctx context.Context, in *httpapi.IDPath) (*httpapi.Corpo[ChequeRecebido], error) {
			resultado, err := s.ReapresentarCheque(ctx, uuid.MustParse(in.ID))
			return httpapi.Ok(ctx, resultado, err)
		})
	huma.Register(api, reg("repassar-cheque", http.MethodPost, "/financeiro/cheques/{id}/repassar", "Repassar o cheque a um fornecedor, pagando uma conta a pagar", 0),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body ChequeRepassarInput
		}) (*httpapi.Corpo[ChequeRecebido], error) {
			resultado, err := s.RepassarCheque(ctx, uuid.MustParse(in.ID), in.Body)
			return httpapi.Ok(ctx, resultado, err)
		})
}
