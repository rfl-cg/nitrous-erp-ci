// Package situacoes é a regra única de «grupo bloqueado»: a situação de pedido, de lançamento ou de compra lista os grupos de
// acesso que não podem trocar a situação de um documento que está nela (grupos_bloqueados). Vendas, financeiro e compras
// chamam o mesmo ChecarBloqueio (SEG-30), para a regra nunca valer numa porta de entrada e faltar em outra.
package situacoes

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// Tabela é a lista de situações consultada. Tipo fechado: cada valor tem o seu SQL fixo, nunca montado com texto recebido.
type Tabela int

const (
	Pedido     Tabela = iota + 1 // situacoes_pedido (orçamentos e vendas)
	Lancamento                   // situacoes_financeiro
	Compra                       // situacoes_compra
)

// Consulta é o pedaço de pgx.Tx de que a checagem precisa (pgx.Tx a satisfaz; o teste usa um falso).
type Consulta interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

const (
	sqlPedido = `SELECT s.nome, EXISTS(SELECT 1 FROM users u WHERE u.id = $2 AND u.grupo_id = ANY(s.grupos_bloqueados))
		FROM situacoes_pedido s WHERE s.id = $1`
	sqlLancamento = `SELECT s.nome, EXISTS(SELECT 1 FROM users u WHERE u.id = $2 AND u.grupo_id = ANY(s.grupos_bloqueados))
		FROM situacoes_financeiro s WHERE s.id = $1`
	sqlCompra = `SELECT s.nome, EXISTS(SELECT 1 FROM users u WHERE u.id = $2 AND u.grupo_id = ANY(s.grupos_bloqueados))
		FROM situacoes_compra s WHERE s.id = $1`
)

func (t Tabela) sql() string {
	switch t {
	case Pedido:
		return sqlPedido
	case Lancamento:
		return sqlLancamento
	case Compra:
		return sqlCompra
	}
	return ""
}

// ChecarBloqueio recusa (403) quando o grupo de quem age está bloqueado na situação. Vale o grupo de Principal.DonoID(): a
// pessoa da sessão ou o criador da chave de API (SEG-20, SEG-30); sem dono (contador) a regra não se aplica. acao completa a
// frase «Seu grupo não pode <acao> em <situação>.» (ex.: «trocar a situação de compras»).
func ChecarBloqueio(ctx context.Context, tx Consulta, tabela Tabela, situacaoID uuid.UUID, acao string) error {
	dono := authctx.Atual(ctx).Beneficiado()
	if dono == uuid.Nil {
		return nil
	}
	sql := tabela.sql()
	if sql == "" {
		return errors.New("situacoes: tabela desconhecida")
	}
	var bloqueado bool
	var nome string
	if err := tx.QueryRow(ctx, sql, situacaoID, dono).Scan(&nome, &bloqueado); err != nil {
		return err
	}
	if bloqueado {
		return apperr.Forbidden("Seu grupo não pode " + acao + " em " + nome + ".")
	}
	return nil
}
