// Package reserva é o motor único da reserva de estoque (OE-32). Reservar NÃO é movimento de saldo: o saldo de item_lojas.atual
// continua mudando só por movimento.Aplicar. A reserva é uma linha por (documento, produto) em estoque_reservas, e cada mudança
// vira uma linha do livro estoque_reservas_historico (o mesmo desenho de estoque_movimentos: motivo, ator, quando).
//
//	Disponível = saldo − reservas (SQLReservado é o ÚNICO jeito de ler o reservado; lista de produtos, ficha, dica da venda,
//	relatório de posição, MCP e canais de venda usam o mesmo).
//
// A opção é por loja (estoque_config.reserva_lojas) e vem DESLIGADA: sem a opção ninguém chama Definir com itens, não há linha em
// estoque_reservas e o disponível é igual ao saldo, em qualquer tela. Reservar além do saldo é permitido (devolve o aviso em
// Excedidos; nunca bloqueia, quem bloqueia a venda sem saldo é a configuração de estoque negativo, como já era).
package reserva

import (
	"context"
	"fmt"
	"nitrous/api/internal/platform/num"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
)

const DocPedido = "pedido"

// Doc identifica o documento que reserva.
type Doc struct {
	Tipo   string
	ID     uuid.UUID
	Numero int64
	LojaID uuid.UUID
}

// Item é o que o documento precisa reservar (já só produtos que movimentam estoque; kit já aberto em componentes).
type Item struct {
	ItemID uuid.UUID
	Qtd    decimal.Decimal
}

// Excedido: o produto ficou com mais reservado que o saldo.
type Excedido struct {
	ItemID     uuid.UUID
	Nome       string
	Saldo      decimal.Decimal
	Reservado  decimal.Decimal
	Disponivel decimal.Decimal
}

// SQLReservado devolve o trecho SQL escalar «quanto está reservado deste produto nesta loja» (sem as reservas vencidas).
// item e loja são expressões SQL (colunas ou $n).
func SQLReservado(item, loja string) string {
	return `coalesce((SELECT sum(rv.quantidade) FROM estoque_reservas rv WHERE rv.item_id = ` + item + ` AND rv.loja_id = ` + loja +
		` AND (rv.expira_em IS NULL OR rv.expira_em >= (now() AT TIME ZONE 'America/Sao_Paulo')::date)), 0)`
}

// LojaAtiva diz se a loja reserva estoque (estoque_config.reserva_lojas). Padrão: não.
func LojaAtiva(ctx context.Context, tx pgx.Tx, loja uuid.UUID) (bool, error) {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT coalesce((SELECT config->'reserva_lojas' @> to_jsonb($1::text) FROM estoque_config), false)`, loja.String()).Scan(&ok)
	return ok, err
}

// EmpresaReserva diz se alguma loja da empresa reserva estoque. Sem isso, telas e relatórios não mostram reservado nem disponível.
func EmpresaReserva(ctx context.Context, tx pgx.Tx) (bool, error) {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT coalesce((SELECT jsonb_array_length(coalesce(config->'reserva_lojas', '[]'::jsonb)) > 0 FROM estoque_config), false)`).Scan(&ok)
	return ok, err
}

// Definir faz a reserva do documento ser exatamente `itens` (vazio libera tudo). Compara com o que já estava reservado e grava só a
// diferença no livro. Trava a linha de saldo (item_lojas) de cada produto, em ordem de produto, como o movimento, para duas
// gravações juntas não se pisarem nem se travarem. expira: dia depois do qual a reserva deixa de valer (orçamento com validade).
func Definir(ctx context.Context, tx pgx.Tx, d Doc, itens []Item, expira *time.Time, motivo string) ([]Excedido, error) {
	novo := map[uuid.UUID]decimal.Decimal{}
	for _, it := range itens {
		if it.Qtd.IsPositive() {
			novo[it.ItemID] = novo[it.ItemID].Add(it.Qtd)
		}
	}
	rows, err := tx.Query(ctx, `SELECT item_id, quantidade, expira_em FROM estoque_reservas WHERE doc_tipo = $1 AND doc_id = $2 AND loja_id = $3`, d.Tipo, d.ID, d.LojaID)
	if err != nil {
		return nil, err
	}
	antigo := map[uuid.UUID]decimal.Decimal{}
	antigoExp := map[uuid.UUID]*time.Time{}
	for rows.Next() {
		var id uuid.UUID
		var q decimal.Decimal
		var e *time.Time
		if err := rows.Scan(&id, &q, &e); err != nil {
			rows.Close()
			return nil, err
		}
		antigo[id], antigoExp[id] = q, e
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(novo)+len(antigo))
	for id := range novo {
		ids = append(ids, id)
	}
	for id := range antigo {
		if _, ok := novo[id]; !ok {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	var excedidos []Excedido
	p := authctx.Atual(ctx)
	var ator *uuid.UUID
	if id := p.AtorID(); id != uuid.Nil {
		ator = &id
	}
	var numero *int64
	if d.Numero > 0 {
		numero = &d.Numero
	}
	if err := movimento.TravarSaldos(ctx, tx, d.LojaID, ids); err != nil { // mesma ordem da baixa: nunca em círculo
		return nil, err
	}
	for _, id := range ids {
		q, a := novo[id], antigo[id]
		mesmoDia := (expira == nil && antigoExp[id] == nil) ||
			(expira != nil && antigoExp[id] != nil && expira.Format("2006-01-02") == antigoExp[id].Format("2006-01-02"))
		if q.Equal(a) && mesmoDia {
			continue
		}
		var saldo decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT atual FROM item_lojas WHERE item_id = $1 AND loja_id = $2 FOR UPDATE`, id, d.LojaID).Scan(&saldo); err != nil {
			return nil, err
		}
		if !q.IsPositive() {
			if _, err := tx.Exec(ctx, `DELETE FROM estoque_reservas WHERE doc_tipo = $1 AND doc_id = $2 AND item_id = $3 AND loja_id = $4`, d.Tipo, d.ID, id, d.LojaID); err != nil {
				return nil, err
			}
		} else if _, err := tx.Exec(ctx, `INSERT INTO estoque_reservas (id, tenant_id, loja_id, item_id, doc_tipo, doc_id, quantidade, expira_em)
			VALUES ($1, app_tenant(), $2, $3, $4, $5, $6::numeric, $7)
			ON CONFLICT (tenant_id, doc_tipo, doc_id, item_id) DO UPDATE SET quantidade = EXCLUDED.quantidade, expira_em = EXCLUDED.expira_em, updated_at = now()`,
			uuid.Must(uuid.NewV7()), d.LojaID, id, d.Tipo, d.ID, q.String(), expira); err != nil {
			return nil, err
		}
		var total decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT `+SQLReservado("$1::uuid", "$2::uuid"), id, d.LojaID).Scan(&total); err != nil {
			return nil, err
		}
		if delta := q.Sub(a); !delta.IsZero() {
			if _, err := tx.Exec(ctx, `INSERT INTO estoque_reservas_historico (id, tenant_id, loja_id, item_id, doc_tipo, doc_id, doc_numero, delta, reservado_apos, motivo, ator_id, ator_nome)
				VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7::numeric, $8::numeric, $9, $10, $11)`,
				uuid.Must(uuid.NewV7()), d.LojaID, id, d.Tipo, d.ID, numero, delta.String(), total.String(), motivo, ator, num.Nz(p.Nome)); err != nil {
				return nil, err
			}
		}
		if q.GreaterThan(a) && total.GreaterThan(saldo) {
			nome, _, err := db.NomeDeComExcluidos(ctx, tx, "itens", id) // sem filtro de exclusão, como a leitura de antes (DUP-133)
			if err != nil {
				return nil, err
			}
			excedidos = append(excedidos, Excedido{ItemID: id, Nome: nome, Saldo: saldo, Reservado: total, Disponivel: saldo.Sub(total)})
		}
		// o canal de venda reenvia o disponível: o mesmo aviso que o movimento publica, na mesma transação
		if err := movimento.PublicarSaldoAlterado(ctx, tx, id, d.LojaID); err != nil {
			return nil, err
		}
	}
	return excedidos, nil
}

// Liberar tira toda a reserva do documento.
func Liberar(ctx context.Context, tx pgx.Tx, d Doc, motivo string) error {
	_, err := Definir(ctx, tx, d, nil, nil, motivo)
	return err
}

// Vencer solta as reservas que venceram antes de `dia` (data de Brasília, AAAA-MM-DD): apaga a linha, grava «vencido» no livro e avisa o
// canal de venda, como qualquer outra liberação. É a varredura diária (platform/eventos/tempo.go). Devolve quantos documentos soltou.
func Vencer(ctx context.Context, tx pgx.Tx, dia string) (int, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT doc_tipo, doc_id, loja_id FROM estoque_reservas WHERE expira_em < $1::date ORDER BY doc_id, loja_id LIMIT 500`, dia)
	if err != nil {
		return 0, err
	}
	var docs []Doc
	for rows.Next() {
		var d Doc
		if err := rows.Scan(&d.Tipo, &d.ID, &d.LojaID); err != nil {
			rows.Close()
			return 0, err
		}
		docs = append(docs, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, d := range docs {
		if err := Liberar(ctx, tx, d, "vencido"); err != nil {
			return 0, err
		}
	}
	return len(docs), nil
}

// Aviso monta a frase do aviso de reserva além do saldo (vai na resposta da gravação; nunca bloqueia).
func Aviso(ex []Excedido) string {
	if len(ex) == 0 {
		return ""
	}
	s := "Reservado além do estoque: "
	for i, e := range ex {
		if i > 0 {
			s += "; "
		}
		s += fmt.Sprintf("%s (saldo %s, reservado %s)", e.Nome, e.Saldo.String(), e.Reservado.String())
	}
	return s
}
