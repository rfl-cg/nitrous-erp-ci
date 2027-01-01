package cadastros

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"nitrous/api/internal/platform/httpapi"
)

// FiltroRegioesHTTP e FiltroLotesHTTP: os parâmetros de lista da carteira.
type FiltroRegioesHTTP struct {
	httpapi.ListParams
}

// registrarCarteira põe as rotas de CRM-G02 (regiões, transferência e histórico). Nomes de tipo Go únicos no projeto: o Huma os usa no OpenAPI.
func (s *Service) registrarCarteira(api huma.API) {
	sec := httpapi.Bearer
	op := func(id, method, path, summary string) huma.Operation {
		return huma.Operation{OperationID: id, Method: method, Path: path, Summary: summary, Tags: []string{"Cadastros: Carteira"}, Security: sec}
	}
	huma.Register(api, op("listar-regioes-carteira", http.MethodGet, "/carteira/regioes", "Listar as regiões da carteira (cidade, bairro ou faixa de CEP, com o vendedor de cada uma)"),
		func(ctx context.Context, in *FiltroRegioesHTTP) (*httpapi.PageOutput[RegiaoCarteira], error) {
			itens, total, err := s.ListarRegioes(ctx, FiltroRegioes{Q: in.Q, Page: in.Page, PerPage: in.PerPage})
			return &httpapi.PageOutput[RegiaoCarteira]{Body: httpapi.Page[RegiaoCarteira]{Items: itens, Total: total, Page: in.Page, PerPage: in.PerPage}}, httpapi.Err(ctx, err)
		})
	o := op("criar-regiao-carteira", http.MethodPost, "/carteira/regioes", "Criar uma região da carteira")
	o.DefaultStatus = 201
	huma.Register(api, o, func(ctx context.Context, in *struct{ Body RegiaoCarteiraEntrada }) (*struct{ Body RegiaoCarteira }, error) {
		r, err := s.SalvarRegiao(ctx, uuid.Nil, in.Body)
		return &struct{ Body RegiaoCarteira }{r}, httpapi.Err(ctx, err)
	})
	huma.Register(api, op("atualizar-regiao-carteira", http.MethodPut, "/carteira/regioes/{id}", "Atualizar uma região da carteira (substitui todos os dados)"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body RegiaoCarteiraEntrada
		}) (*struct{ Body RegiaoCarteira }, error) {
			r, err := s.SalvarRegiao(ctx, uuid.MustParse(in.ID), in.Body)
			return &struct{ Body RegiaoCarteira }{r}, httpapi.Err(ctx, err)
		})
	o = op("excluir-regiao-carteira", http.MethodDelete, "/carteira/regioes/{id}", "Excluir uma região da carteira (os clientes já atribuídos continuam com o vendedor)")
	o.DefaultStatus = 204
	huma.Register(api, o, func(ctx context.Context, in *httpapi.IDPath) (*struct{}, error) {
		return nil, httpapi.Err(ctx, s.ExcluirRegiao(ctx, uuid.MustParse(in.ID)))
	})
	huma.Register(api, op("previa-transferencia-carteira", http.MethodPost, "/carteira/transferir/previa", "Prévia de «Transferir carteira»: quantos clientes, oportunidades e quanto da meta são transferidos, sem gravar nada"),
		func(ctx context.Context, in *struct{ Body PreviaTransferenciaIn }) (*struct{ Body PreviaTransferencia }, error) {
			p, err := s.PreviaTransferencia(ctx, in.Body)
			return &struct{ Body PreviaTransferencia }{p}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("transferir-carteira", http.MethodPost, "/carteira/transferir", "Transferir carteira: transfere os clientes de um vendedor para outro, levando as oportunidades abertas e a parte da meta do mês (a comissão dos pedidos feitos fica com quem vendeu)"),
		func(ctx context.Context, in *struct{ Body TransferirCarteiraIn }) (*struct{ Body LoteCarteira }, error) {
			l, err := s.TransferirCarteira(ctx, in.Body)
			return &struct{ Body LoteCarteira }{l}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("listar-lotes-carteira", http.MethodGet, "/carteira/lotes", "Histórico de transferências de carteira"),
		func(ctx context.Context, in *FiltroRegioesHTTP) (*httpapi.PageOutput[LoteCarteira], error) {
			itens, total, err := s.ListarLotes(ctx, FiltroLotes{Page: in.Page, PerPage: in.PerPage})
			return &httpapi.PageOutput[LoteCarteira]{Body: httpapi.Page[LoteCarteira]{Items: itens, Total: total, Page: in.Page, PerPage: in.PerPage}}, httpapi.Err(ctx, err)
		})
	huma.Register(api, op("listar-clientes-lote-carteira", http.MethodGet, "/carteira/lotes/{id}/clientes", "Clientes transferidos por uma transferência de carteira"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			httpapi.ListParams
		}) (*httpapi.PageOutput[MovimentoCarteira], error) {
			itens, total, err := s.MovimentosDoLote(ctx, uuid.MustParse(in.ID), FiltroLotes{Page: in.Page, PerPage: in.PerPage})
			return &httpapi.PageOutput[MovimentoCarteira]{Body: httpapi.Page[MovimentoCarteira]{Items: itens, Total: total, Page: in.Page, PerPage: in.PerPage}}, httpapi.Err(ctx, err)
		})
}
