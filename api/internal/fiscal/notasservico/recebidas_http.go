package notasservico

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

func (s *Service) registrarRecebidas(api huma.API) {
	huma.Register(api, huma.Operation{
		OperationID: "obter-nfse-recebida", Method: http.MethodGet, Path: "/fiscal/notas-compras/{id}/nfse", Tags: []string{"Fiscal: NFS-e"}, Security: httpapi.Bearer,
		Summary:     "Ver a NFS-e recebida (serviço contratado) com as retenções e a conta a pagar",
		Description: "Para notas de compra do tipo NFS-e. Mostra o valor do serviço, as retenções de ISS, IRRF, PIS, COFINS, CSLL e INSS, o valor líquido a pagar ao prestador e a conta a pagar já lançada.",
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, in *struct {
		ID uuid.UUID `path:"id"`
	}) (*httpapi.Corpo[NFSeRecebida], error) {
		r, err := s.ObterNFSeRecebida(ctx, in.ID)
		return httpapi.Ok(ctx, r, err)
	})
	huma.Register(api, huma.Operation{
		OperationID: "lancar-conta-pagar-nfse-recebida", Method: http.MethodPost, Path: "/fiscal/notas-compras/{id}/nfse/conta-a-pagar", Tags: []string{"Fiscal: NFS-e"}, Security: httpapi.Bearer,
		Summary: "Lançar a conta a pagar de uma NFS-e recebida",
		Description: "Lança no Financeiro uma conta a pagar pelo valor líquido (serviço menos descontos e retenções que a empresa faz), com o prestador como fornecedor (localizado pelo CNPJ ou cadastrado). " +
			"Aplica as mesmas regras do lançamento comum (fechamento, forma, conta, plano). Apenas uma vez por nota: a repetição retorna conflito enquanto a conta existir. Exige fiscal.compras.ver e financeiro.pagar.criar.",
		Errors: []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity},
	}, func(ctx context.Context, in *struct {
		ID   uuid.UUID `path:"id"`
		Body LancarContaPagarNFSeInput
	}) (*httpapi.Corpo[NFSeRecebida], error) {
		r, err := s.LancarContaPagarNFSe(ctx, in.ID, in.Body)
		return httpapi.Ok(ctx, r, err)
	})
}
