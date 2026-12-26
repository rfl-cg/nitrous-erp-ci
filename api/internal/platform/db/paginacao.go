package db

import (
	"context"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// Janela é a página pedida numa lista: número da página (a partir de 1) e tamanho. Reúne a conferência do tamanho, o
// cálculo do OFFSET e o fragmento de SQL, que antes cada lista escrevia à mão. Só carrega inteiros: o SQL nunca recebe
// texto da pessoa.
type Janela struct{ Page, Per int }

// NovaJanela aplica a regra das listas: page < 1 vira 1; per <= 0 ou acima do teto vira o padrão. teto <= 0 quer dizer
// «sem teto» (a lista que só troca o tamanho zero; o limite fica no HTTP).
func NovaJanela(page, per, padrao, teto int) Janela {
	if page < 1 {
		page = 1
	}
	if per <= 0 || (teto > 0 && per > teto) {
		per = padrao
	}
	return Janela{Page: page, Per: per}
}

// Janela é a NovaJanela com o padrão da empresa, consultado só quando o tamanho pedido não vale (como as listas faziam).
func (d *DB) Janela(ctx context.Context, page, per, teto int) Janela {
	if per <= 0 || (teto > 0 && per > teto) {
		return NovaJanela(page, per, d.PaginaPadrao(ctx), teto)
	}
	return NovaJanela(page, per, 0, teto)
}

// Offset é quantas linhas pular. Página enorme satura em vez de estourar o int.
func (j Janela) Offset() int {
	if j.Page <= 1 || j.Per <= 0 {
		return 0
	}
	if j.Page-1 > (1<<62)/j.Per {
		return 1 << 62
	}
	return (j.Page - 1) * j.Per
}

// SQL devolve « LIMIT n OFFSET m » (com espaço na frente).
func (j Janela) SQL() string { return LimiteOffset(j.Per, j.Offset()) }

// SQLParam devolve « LIMIT $pos OFFSET $pos+1 » e os dois inteiros, na ordem, para somar aos argumentos da consulta
// (pos é a posição do primeiro). O SQL só leva números de posição; o tamanho e o deslocamento seguem como argumentos.
func (j Janela) SQLParam(pos int) (string, []any) {
	return " LIMIT $" + strconv.Itoa(pos) + " OFFSET $" + strconv.Itoa(pos+1), []any{j.Per, j.Offset()}
}

// LimiteOffset monta « LIMIT n OFFSET m » de inteiros, para quem já tem o deslocamento calculado (relatórios).
func LimiteOffset(limite, offset int) string {
	return " LIMIT " + strconv.Itoa(limite) + " OFFSET " + strconv.Itoa(offset)
}

// PaginaPadrao consulta a preferência no RLS da empresa. A consulta principal continua
// responsável por devolver erros de conexão/autorização ao chamador.
func (d *DB) PaginaPadrao(ctx context.Context) int {
	n := 20
	_ = d.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT coalesce((SELECT registros_por_pagina FROM tenant_config),20)`).Scan(&n)
	})
	return n
}

// Predicados do produto que entra numa contagem de estoque (alias `i` de itens). Ficam aqui, no pacote de baixo, para a busca e a
// leitura da contagem (estoque) e a contagem cíclica (estoque e varredura diária de eventos) usarem exatamente a mesma definição.
const (
	// SQLContavel: produto (não serviço), ativo, que movimenta estoque, não é kit e não foi apagado.
	SQLContavel = `i.tipo = 'produto' AND i.ativo AND i.movimenta_estoque AND NOT i.possui_composicao AND i.deleted_at IS NULL`
	// SQLFolhaContavel: o contável sem o produto-pai de variações (só as variações têm saldo).
	SQLFolhaContavel = SQLContavel + ` AND NOT i.possui_variacoes`
)
