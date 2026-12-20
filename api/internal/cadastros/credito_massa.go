package cadastros

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/sqlpedido"
)

// CreditosDosClientes é o crédito de vários clientes de uma vez (relatório «Crédito dos clientes», CRED-03).
// É a mesma conta de creditoDoCliente (ficha e conferência de limite na venda): aquela função é um invólucro fino sobre esta.
// lojas != nil limita o "em uso" e o "comprometido" a essas lojas, como CreditoDoClienteNasLojas; nil conta a empresa toda.
func CreditosDosClientes(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, lojas []uuid.UUID) (map[uuid.UUID]Credito, error) {
	return creditosDeClientes(ctx, tx, ids, nil, lojas)
}

// creditosDeClientes é a fórmula única do crédito, em uma consulta para vários clientes (ids = $1).
// ignorarOrigem tira do "em uso" os lançamentos de um documento (a venda conferida); lojas != nil limita às contas dessas lojas.
// Cliente que não existe fica fora do mapa.
func creditosDeClientes(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, ignorarOrigem *uuid.UUID, lojas []uuid.UUID) (map[uuid.UUID]Credito, error) {
	out := make(map[uuid.UUID]Credito, len(ids))
	// CRED-02: "rede" é a matriz e suas filiais (pessoas.matriz_id). Sem matriz e sem filiais é só o próprio cliente.
	const rede = `(SELECT r.id FROM pessoas r WHERE r.id = coalesce(p.matriz_id, p.id) OR r.matriz_id = coalesce(p.matriz_id, p.id))`
	rows, err := tx.Query(ctx, `SELECT p.id, p.limite_credito, p.permite_exceder_limite, p.matriz_id, coalesce(m.nome, p.nome), m.limite_credito, coalesce(m.permite_exceder_limite, false),
			(SELECT count(*) FROM `+rede+` rd),
			coalesce((SELECT sum(greatest(l.valor + l.juros - l.desconto - l.valor_pago, 0)) `+recebiveisDe+`l.pessoa_id IN `+rede+recebiveisFiltro+` AND NOT sf.quitado
				AND ($2::uuid IS NULL OR l.origem_id IS DISTINCT FROM $2) AND ($3::uuid[] IS NULL OR l.loja_id = ANY($3))), 0),
			coalesce((SELECT sum(pp.valor) FROM pedidos pd JOIN situacoes_pedido sp ON sp.id = pd.situacao_venda_id
				JOIN pedido_parcelas pp ON pp.pedido_id = pd.id LEFT JOIN formas_pagamento fp ON fp.id = pp.forma_id
				WHERE pd.cliente_id IN `+rede+` AND `+sqlpedido.AprovadaSemFinanceiro+`
					AND NOT (coalesce(fp.tipo, '') = 'vale' OR (pp.vencimento <= (now() AT TIME ZONE 'America/Sao_Paulo')::date AND coalesce(fp.confirmacao_automatica, 'nunca') = 'sempre'))
					AND ($2::uuid IS NULL OR pd.id <> $2) AND ($3::uuid[] IS NULL OR pd.loja_id = ANY($3))), 0)
		FROM pessoas p LEFT JOIN pessoas m ON m.id = p.matriz_id WHERE p.id = ANY($1::uuid[])`, ids, ignorarOrigem, lojas)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var c Credito
		var limite, limiteMatriz *decimal.Decimal
		var excederMatriz bool
		var matrizID *uuid.UUID
		var matrizNome string
		var empresas int
		if err := rows.Scan(&id, &limite, &c.PermiteExceder, &matrizID, &matrizNome, &limiteMatriz, &excederMatriz, &empresas, &c.EmUso, &c.Comprometido); err != nil {
			return nil, err
		}
		if matrizID != nil || empresas > 1 {
			rede := &RedeCredito{Empresas: empresas}
			if matrizID != nil { // o teto da rede é o limite da matriz (e o "pode exceder" dela); sem limite na matriz vale o da filial
				rede.MatrizID, rede.MatrizNome = *matrizID, matrizNome
				if limiteMatriz != nil && limiteMatriz.IsPositive() {
					limite, c.PermiteExceder, rede.LimiteDaRede = limiteMatriz, excederMatriz, true
				}
			}
			c.Rede = rede
		}
		c.LimiteCadastrado = limite
		if limite != nil && limite.IsPositive() {
			c.Limite = limite
		}
		out[id] = c
	}
	return out, rows.Err()
}

// AtrasoCredito usa a mesma rede e o mesmo filtro de recebíveis da composição do saldo.
func AtrasoCredito(ctx context.Context, tx pgx.Tx, cliente, origem uuid.UUID, hoje time.Time) (int, error) {
	var dias int
	err := tx.QueryRow(ctx, `SELECT greatest(0,$3::date-min(l.vencimento)) `+recebiveisDe+`l.pessoa_id IN (SELECT r.id FROM pessoas p JOIN pessoas r ON r.id=coalesce(p.matriz_id,p.id) OR r.matriz_id=coalesce(p.matriz_id,p.id) WHERE p.id=$1)`+recebiveisFiltro+` AND NOT sf.quitado AND l.origem_id IS DISTINCT FROM $2`, cliente, origem, hoje).Scan(&dias)
	return dias, err
}
