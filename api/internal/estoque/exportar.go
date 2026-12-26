package estoque

import (
	"context"
	"fmt"
	"slices"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/planilha"
)

// «Exportar» das listas de compras e de cotações (estoque-54): o arquivo sai da própria consulta da lista (mesmos filtros, período,
// escopo de acesso e conferência cega), passa pelo guarda único de exportação (PERM-18) e pelo gerador comum de planilha.

// maxPaginasExportacao × 500 linhas é o teto do arquivo, o mesmo da exportação de itens.
const maxPaginasExportacao = 100

// todasAsPaginas junta as páginas da lista (500 por vez) até o fim ou o teto.
func todasAsPaginas[T any](ler func(page, perPage int) (Pagina[T], error)) ([]T, error) {
	var out []T
	for page := 1; page <= maxPaginasExportacao; page++ {
		p, err := ler(page, 500)
		if err != nil {
			return nil, err
		}
		out = append(out, p.Items...)
		if len(p.Items) == 0 || len(out) >= p.Total {
			break
		}
	}
	return out, nil
}

// arquivoLista codifica a tabela depois do guarda de exportação; com ps.Pedir só registra o pedido de aprovação.
func (s *Service) arquivoLista(ctx context.Context, titulo, prefixo string, header []string, linhas [][]string, formato string, ps aprovacao.PedidoSaida) ([]byte, string, error) {
	origem, err := aprovacao.NewService(s.db).ProtegerSaida(ctx, aprovacao.Saida{Modulo: "estoque", Titulo: titulo, Cabecalho: header, Linhas: linhas, Motivo: ps.Motivo, Pedir: ps.Pedir})
	if err != nil || ps.Pedir {
		return nil, "", err
	}
	nome := prefixo + "-" + br.Hoje()
	if formato == "csv" {
		b, err := planilha.ToCSV(header, linhas)
		return b, nome + ".csv", err
	}
	b, err := planilha.XLSXComOrigem(titulo, header, linhas, origem)
	return b, nome + ".xlsx", err
}

// colTotalCompra é a posição de «Valor total» na planilha de compras.
const colTotalCompra = 5

// ExportarCompras gera o arquivo da lista de compras (de produtos ou de serviços) com os filtros da tela.
func (s *Service) ExportarCompras(ctx context.Context, tipo string, fl FiltroCompras, formato string, ps aprovacao.PedidoSaida) ([]byte, string, error) {
	if err := perms.Require(ctx, "estoque.compras.exportar"); err != nil {
		return nil, "", err
	}
	itens, err := todasAsPaginas(func(page, perPage int) (Pagina[CompraResumo], error) {
		fl.Page, fl.PerPage = page, perPage
		return s.ListarCompras(ctx, tipo, fl)
	})
	if err != nil {
		return nil, "", err
	}
	header := []string{"Código", "Fornecedor", "Nome fantasia", "Data de emissão", "Situação", "Valor total", "NF-e", "Cadastrado em", "Loja"}
	linhas := make([][]string, 0, len(itens))
	for _, c := range itens {
		linhas = append(linhas, []string{fmt.Sprint(c.Numero), c.FornecedorNome, c.FornecedorFantasia, br.DataBR(c.DataEmissao), c.Situacao.Nome,
			br.Virgula(c.Total), c.NFeNumero, br.DataHoraBREm(c.CriadoEm), c.LojaNome})
	}
	if acesso.CustoOculto(ctx) { // custo-58: a coluna sai, não vai vazia
		semTotal := func(l []string) []string { return slices.Delete(l, colTotalCompra, colTotalCompra+1) }
		header = semTotal(header)
		for i := range linhas {
			linhas[i] = semTotal(linhas[i])
		}
	}
	titulo, prefixo := "Compras de produtos", "compras-produtos"
	if tipo == "servico" {
		titulo, prefixo = "Compras de serviços", "compras-servicos"
	}
	return s.arquivoLista(ctx, titulo, prefixo, header, linhas, formato, ps)
}

// ExportarCotacoes gera o arquivo da lista de cotações com os filtros da tela.
func (s *Service) ExportarCotacoes(ctx context.Context, fl FiltroCotacoes, formato string, ps aprovacao.PedidoSaida) ([]byte, string, error) {
	if err := perms.Require(ctx, "estoque.cotacoes.exportar"); err != nil {
		return nil, "", err
	}
	itens, err := todasAsPaginas(func(page, perPage int) (Pagina[CotacaoResumo], error) {
		fl.Page, fl.PerPage = page, perPage
		return s.ListarCotacoes(ctx, fl)
	})
	if err != nil {
		return nil, "", err
	}
	situacoes := map[string]string{"rascunho": "Rascunho", "aguardando": "Aguardando respostas", "respondida": "Respondida", "compra_gerada": "Compra gerada"}
	header := []string{"Número", "Data", "Prazo de entrega", "Fornecedores", "Respostas", "Situação", "Loja"}
	linhas := make([][]string, 0, len(itens))
	for _, c := range itens {
		linhas = append(linhas, []string{fmt.Sprint(c.Numero), br.DataBR(c.Data), br.DataBR(c.Prazo), c.Fornecedores,
			fmt.Sprintf("%d de %d", c.Respostas, c.Total), situacoes[c.Situacao], c.LojaNome})
	}
	return s.arquivoLista(ctx, "Cotações", "cotacoes", header, linhas, formato, ps)
}
