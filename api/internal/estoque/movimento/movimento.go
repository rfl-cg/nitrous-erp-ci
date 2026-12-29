// Package movimento é a única porta de entrada e saída de estoque. Todo saldo de item_lojas.atual
// muda por aqui, na mesma transação, e cada mudança vira uma linha em estoque_movimentos.
// Fica num pacote próprio para Itens, Estoque e (depois) Vendas usarem sem dependência circular.
package movimento

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

const (
	Entrada = "entrada"
	Saida   = "saida"
)

type Mov struct {
	LojaID   uuid.UUID
	ItemID   uuid.UUID
	Tipo     string // entrada | saida
	Qtd      decimal.Decimal
	Custo    decimal.Decimal
	Origem   string // saldo_inicial, cadastro, ajuste, zerar, transferencia, compra, estorno_compra
	OrigemID *uuid.UUID
	Numero   int64
	Entidade string // contraparte (fornecedor, loja de destino…)
	Desc     string
	// SoSeMovimenta: ignora itens marcados "Movimenta estoque? Não" (compras, vendas).
	SoSeMovimenta bool
	// PermiteNegativo: se falso, uma saída que deixa o saldo negativo é recusada.
	PermiteNegativo bool

	// OE-26 (só vale para produto que controla lote; os demais ignoram estes campos):
	// Lotes: lotes escolhidos (saída: de onde tira; entrada: onde põe), somando a quantidade.
	Lotes []LoteQtd
	// Lote: lote informado na entrada (nasce na primeira vez; as datas informadas corrigem as do lote).
	Lote *NovoLote
	// ExigeLote: a entrada precisa informar lote (e a validade, se o produto a exige). Sem isso o saldo entra no lote INICIAL.
	ExigeLote bool
	// DocID e RefID dizem de que documento (compra, venda) e parte dele (recebimento) é o movimento; sem DocID vale OrigemID.
	DocID, RefID *uuid.UUID
	// DeDoc: o movimento desfaz o documento (estorno, devolução): volta aos lotes por onde ele passou.
	DeDoc bool
	// BloqueiaVencido: é uma venda; o lote vencido não sai se o produto bloqueia.
	BloqueiaVencido bool
	// LoteNegativoTemp: uma saída de estorno pode deixar o lote negativo até o fim da transação (o commit recusa se continuar).
	LoteNegativoTemp bool
	// SemConferirLoja pula a conferência de acesso à loja do movimento. Só o recebimento de transferência em trânsito (EST-02) usa:
	// os movimentos na loja de origem são consequência de uma transferência que a origem já autorizou, e quem recebe só tem o destino.
	SemConferirLoja bool
	// Alocados recebe os lotes que o movimento usou (a transferência dá a entrada nos mesmos lotes da saída).
	Alocados *[]LoteQtd
	// CorrecaoIntegridade marca o movimento do «Gerar ajuste» da Integridade do estoque (EST-03); o relatório não o soma ao razão.
	CorrecaoIntegridade bool
}

// Aplicar registra o movimento e devolve o saldo da loja depois dele.
// Itens com variações não têm saldo próprio (o saldo fica nas variações).
func Aplicar(ctx context.Context, tx pgx.Tx, m Mov) (decimal.Decimal, error) {
	if !m.Qtd.IsPositive() {
		return decimal.Zero, apperr.InvalidMsg("A quantidade precisa ser maior que zero.")
	}
	// todo saldo muda por aqui: ninguém mexe no estoque de uma loja a que não tem acesso
	if !m.SemConferirLoja {
		if err := perms.RequireLoja(ctx, tx, m.LojaID); err != nil {
			return decimal.Zero, err
		}
	}
	var nome, tipo string
	var movimenta, variacoes bool
	var il InfoLote
	err := tx.QueryRow(ctx, `SELECT nome, tipo, movimenta_estoque, possui_variacoes, controla_lote, lote_alerta_dias, lote_saida, lote_vencido, lote_validade_obrigatoria
		FROM itens WHERE id = $1 AND deleted_at IS NULL`, m.ItemID).
		Scan(&nome, &tipo, &movimenta, &variacoes, &il.Controla, &il.AlertaDias, &il.Saida, &il.Vencido, &il.ValidadeObrigatoria)
	if err == pgx.ErrNoRows {
		return decimal.Zero, apperr.InvalidMsg("Produto não encontrado.")
	}
	if err != nil {
		return decimal.Zero, err
	}
	if tipo != "produto" {
		return decimal.Zero, nil // serviço não tem estoque
	}
	if variacoes {
		return decimal.Zero, apperr.InvalidMsg(fmt.Sprintf("%s tem variações: escolha a variação.", nome))
	}
	if m.SoSeMovimenta && !movimenta {
		return decimal.Zero, nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO item_lojas (tenant_id, item_id, loja_id) VALUES (app_tenant(), $1, $2) ON CONFLICT DO NOTHING`, m.ItemID, m.LojaID); err != nil {
		return decimal.Zero, err
	}
	delta := m.Qtd
	if m.Tipo == Saida {
		delta = delta.Neg()
	}
	var saldo, minimo decimal.Decimal
	if err := tx.QueryRow(ctx, `UPDATE item_lojas SET atual = atual + $3::numeric WHERE item_id = $1 AND loja_id = $2 RETURNING atual, minimo`,
		m.ItemID, m.LojaID, delta.String()).Scan(&saldo, &minimo); err != nil {
		return decimal.Zero, err
	}
	if m.Tipo == Saida && !m.PermiteNegativo && saldo.IsNegative() {
		return decimal.Zero, apperr.Conflict(fmt.Sprintf("Estoque insuficiente de %s: ficaria com %s.", nome, saldo.String()))
	}
	p := authctx.Atual(ctx)
	var atorID *uuid.UUID
	if id := p.AtorID(); id != uuid.Nil {
		atorID = &id
	}
	var numero *int64
	if m.Numero > 0 {
		numero = &m.Numero
	}
	movID := uuid.Must(uuid.NewV7())
	_, err = tx.Exec(ctx, `INSERT INTO estoque_movimentos (id, tenant_id, loja_id, item_id, tipo, quantidade, saldo_apos, custo_unit, origem, origem_id, origem_numero, entidade, descricao, ator_id, ator_nome, correcao_integridade)
		VALUES ($1, app_tenant(), $2, $3, $4, $5::numeric, $6::numeric, $7::numeric, $8, $9, $10, $11, $12, $13, $14, $15)`,
		movID, m.LojaID, m.ItemID, m.Tipo, m.Qtd.String(), saldo.String(), m.Custo.String(), m.Origem, m.OrigemID, numero,
		num.Nz(m.Entidade), num.Nz(m.Desc), atorID, num.Nz(p.Nome), m.CorrecaoIntegridade)
	if err != nil {
		return saldo, err
	}
	if il.Controla {
		if err := alocarLotes(ctx, tx, movID, m, il, nome); err != nil {
			return decimal.Zero, err
		}
	}
	// OE-21: a entrada que traz o custo de um documento (transferência, devolução e estorno de venda) entra no custo médio da loja
	if err := misturarEntrada(ctx, tx, m, saldo); err != nil {
		return decimal.Zero, err
	}
	// Aviso de estoque baixo: só no momento em que o saldo cruza o mínimo (de "no mínimo ou acima" para "abaixo").
	if minimo.IsPositive() && delta.IsNegative() && saldo.LessThan(minimo) && !saldo.Sub(delta).LessThan(minimo) {
		if err = eventos.PublicarMinimo(ctx, tx, m.ItemID, m.LojaID, saldo.String(), minimo.String()); err != nil {
			return saldo, err
		}
	}
	return saldo, publicarSaldoAlterado(ctx, tx, m.ItemID, m.LojaID)
}

// publicarSaldoAlterado avisa (CV-01) que o saldo do produto na loja mudou, na MESMA transação do movimento: rollback não
// gera evento e commit nunca o perde. Só publica quando a loja atende uma conta de canal de venda conectada; as demais
// empresas e lojas seguem exatamente como antes (nenhuma linha a mais, nenhuma consulta além deste EXISTS indexado).
func publicarSaldoAlterado(ctx context.Context, tx pgx.Tx, item, loja uuid.UUID) error {
	var ha bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM mkt_contas WHERE loja_id = $1 AND situacao <> 'desconectada')`, loja).Scan(&ha); err != nil || !ha {
		return err
	}
	return eventos.PublicarNaLoja(ctx, tx, eventos.EstoqueSaldoAlterado, item, &loja, map[string]any{"id": item, "loja_id": loja})
}

// TravarSaldos trava, em ordem de produto, as linhas de saldo (item_lojas) que uma operação vai mexer. Quem mexe em vários produtos da
// mesma loja (baixa da venda, reserva) chama isto antes: todos travam na mesma ordem e nunca se esperam em círculo (deadlock).
func TravarSaldos(ctx context.Context, tx pgx.Tx, loja uuid.UUID, itens []uuid.UUID) error {
	if len(itens) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO item_lojas (tenant_id, item_id, loja_id) SELECT app_tenant(), x, $2 FROM unnest($1::uuid[]) x ON CONFLICT DO NOTHING`, itens, loja); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `SELECT 1 FROM item_lojas WHERE loja_id = $2 AND item_id = ANY($1) ORDER BY item_id FOR UPDATE`, itens, loja)
	return err
}

// PublicarSaldoAlterado é o aviso de saldo do produto para quem muda o DISPONÍVEL sem mexer no saldo (a reserva de estoque, OE-32):
// o canal de venda reenvia a quantidade. Mesma regra e mesma transação do movimento.
func PublicarSaldoAlterado(ctx context.Context, tx pgx.Tx, item, loja uuid.UUID) error {
	return publicarSaldoAlterado(ctx, tx, item, loja)
}

// Definir leva o saldo da loja ao valor informado (usado pelo cadastro do produto).
func Definir(ctx context.Context, tx pgx.Tx, lojaID, itemID uuid.UUID, novo, custo decimal.Decimal, origem, desc string) error {
	var atual decimal.Decimal
	err := tx.QueryRow(ctx, `SELECT atual FROM item_lojas WHERE item_id = $1 AND loja_id = $2`, itemID, lojaID).Scan(&atual)
	if err != nil && err != pgx.ErrNoRows {
		return err
	}
	diff := novo.Sub(atual)
	if diff.IsZero() {
		return nil
	}
	tipo := Entrada
	if diff.IsNegative() {
		tipo = Saida
	}
	_, err = Aplicar(ctx, tx, Mov{LojaID: lojaID, ItemID: itemID, Tipo: tipo, Qtd: diff.Abs(), Custo: custo, Origem: origem, Desc: desc, PermiteNegativo: true})
	return err
}

// PermiteNegativo lê a configuração da empresa (padrão: permite, como na referência).
func PermiteNegativo(ctx context.Context, tx pgx.Tx) (bool, error) {
	var v *bool
	err := tx.QueryRow(ctx, `SELECT (config->>'estoque_negativo')::boolean FROM estoque_config`).Scan(&v)
	if err == pgx.ErrNoRows || v == nil {
		return true, nil
	}
	return *v, err
}
