package financeiro

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

// Devolução de venda no Financeiro (V-01b): o valor devolvido abate as contas a receber ainda em aberto da venda e o que já
// foi recebido volta em dinheiro (lançamento de saída) ou em vale. Como as outras integrações, roda no tx da devolução.

// receberAberto é uma conta a receber da origem com o que ainda falta receber.
type receberAberto struct {
	id                     uuid.UUID
	numero                 int64
	parcela, parcelas      int
	valor, juros, desconto decimal.Decimal
	pago                   decimal.Decimal
	competencia            time.Time
}

func (r receberAberto) saldo() decimal.Decimal {
	return r.valor.Add(r.juros).Sub(r.desconto).Sub(r.pago)
}

// contasDaOrigem trava as contas (a receber ou a pagar) da origem (na ordem de lancamentosDaOrigem, parcela e número) e depois as lê,
// da última parcela para a primeira. A leitura é outra instrução, com um snapshot que já enxerga a baixa de quem estava na frente.
func contasDaOrigem(ctx context.Context, tx pgx.Tx, tipo, origem string, id uuid.UUID) ([]receberAberto, error) {
	if _, err := tx.Exec(ctx, `SELECT id FROM lancamentos WHERE origem = $1 AND origem_id = $2 AND tipo = $3 AND deleted_at IS NULL AND cancelado_em IS NULL
		ORDER BY parcela, numero FOR UPDATE`, origem, id, tipo); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT l.id, l.numero, l.parcela, l.parcelas, l.valor, l.juros, l.desconto,
			coalesce((SELECT sum(b.valor) FROM lancamento_baixas b WHERE b.lancamento_id = l.id AND b.estornada_em IS NULL), 0), l.competencia
		FROM lancamentos l WHERE l.origem = $1 AND l.origem_id = $2 AND l.tipo = $3 AND l.deleted_at IS NULL AND l.cancelado_em IS NULL
		ORDER BY l.parcela DESC, l.numero DESC`, origem, id, tipo)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (receberAberto, error) {
		var x receberAberto
		err := r.Scan(&x.id, &x.numero, &x.parcela, &x.parcelas, &x.valor, &x.juros, &x.desconto, &x.pago, &x.competencia)
		return x, err
	})
}

// AbaterRecebimentos abate valor das contas a receber em aberto da origem, da última parcela para a primeira, e devolve quanto
// conseguiu abater (menos que o pedido quando já há parcelas baixadas: o resto volta ao cliente em dinheiro ou vale).
// A parcela baixada, inteira ou em parte, nunca fica abaixo do que foi recebido; a que zera sai da lista como na exclusão.
func AbaterRecebimentos(ctx context.Context, tx pgx.Tx, origem string, id uuid.UUID, rotulo string, valor decimal.Decimal) (decimal.Decimal, error) {
	return abaterContas(ctx, tx, Receber, origem, id, rotulo, valor)
}

// AbaterPagamentos é o AbaterRecebimentos das contas a pagar da origem (devolução ao fornecedor, OE-20): o valor devolvido
// abate o que ainda falta pagar da compra; o que já foi pago não se abate (vira crédito a receber do fornecedor).
func AbaterPagamentos(ctx context.Context, tx pgx.Tx, origem string, id uuid.UUID, rotulo string, valor decimal.Decimal) (decimal.Decimal, error) {
	return abaterContas(ctx, tx, Pagar, origem, id, rotulo, valor)
}

func abaterContas(ctx context.Context, tx pgx.Tx, tipo, origem string, id uuid.UUID, rotulo string, valor decimal.Decimal) (decimal.Decimal, error) {
	abatido := decimal.Zero
	if !valor.IsPositive() {
		return abatido, nil
	}
	ls, err := contasDaOrigem(ctx, tx, tipo, origem, id)
	if err != nil {
		return abatido, err
	}
	centavo := decimal.New(1, -2)
	for _, l := range ls {
		resto := valor.Sub(abatido)
		if !resto.IsPositive() {
			break
		}
		tira := decimal.Min(l.saldo(), resto)
		if l.pago.IsPositive() {
			tira = decimal.Min(tira, l.valor.Sub(centavo)) // o valor base continua positivo
		}
		if !tira.IsPositive() {
			continue
		}
		// OE-01: a devolução é de hoje (vendas e estoque), mas não mexe em contas a receber de período fechado do financeiro:
		// recusa com o aviso de abrir uma exceção
		if err := conferirFechamento(ctx, tx, l.competencia); err != nil {
			return abatido, err
		}
		novo := l.valor.Sub(tira)
		if !novo.IsPositive() { // sem baixa e sem saldo: a parcela some
			if err := removerLancamentos(ctx, tx, rotulo, []lancExistente{{id: l.id, numero: l.numero, competencia: l.competencia}}); err != nil {
				return abatido, err
			}
			abatido = abatido.Add(tira)
			continue
		}
		if err := cobrancaOnlineImpede(ctx, tx, l.id, "abater o valor"); err != nil {
			return abatido, err
		}
		if _, err := tx.Exec(ctx, `UPDATE lancamentos SET valor = $2, updated_at = now() WHERE id = $1`, l.id, novo); err != nil {
			return abatido, err
		}
		if err := reescalarRateio(ctx, tx, l.id, novo); err != nil {
			return abatido, err
		}
		if err := recalcularSemTrava(ctx, tx, l.id); err != nil { // a parcela que já estava paga em parte pode ter fechado
			return abatido, err
		}
		if err := audit.Log(ctx, tx, "lancamento", l.id, "atualizado", map[string]any{"valor": num.S2(novo), "abatido": num.S2(tira), "motivo": rotulo,
			"parcela": fmt.Sprintf("%d/%d", l.parcela, l.parcelas)}); err != nil {
			return abatido, err
		}
		abatido = abatido.Add(tira)
	}
	return abatido, nil
}

// reescalarRateio refaz o valor de cada linha do rateio sobre o novo valor base do lançamento (os percentuais ficam).
func reescalarRateio(ctx context.Context, tx pgx.Tx, id uuid.UUID, base decimal.Decimal) error {
	rows, err := tx.Query(ctx, `SELECT plano_conta_id, centro_custo_id, percentual FROM lancamento_rateios WHERE lancamento_id = $1 ORDER BY ordem`, id)
	if err != nil {
		return err
	}
	linhas, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (linhaRateio, error) {
		var l linhaRateio
		err := r.Scan(&l.plano, &l.centro, &l.pct)
		return l, err
	})
	if err != nil || len(linhas) == 0 {
		return err
	}
	return gravarRateio(ctx, tx, id, linhas, base)
}

// TotalRecebimentos soma o valor dos recebimentos vivos da origem e diz quantos são (para conferir a venda devolvida).
func TotalRecebimentos(ctx context.Context, tx pgx.Tx, origem string, id uuid.UUID) (decimal.Decimal, int, error) {
	var total decimal.Decimal
	var n int
	err := tx.QueryRow(ctx, `SELECT coalesce(sum(valor), 0), count(*)::int FROM lancamentos WHERE origem = $1 AND origem_id = $2 AND tipo = 'receber' AND deleted_at IS NULL`,
		origem, id).Scan(&total, &n)
	return total, n, err
}

// PagoDaOrigem diz quantas contas a pagar vivas a origem tem e quanto já foi pago nelas (baixas não estornadas).
func PagoDaOrigem(ctx context.Context, tx pgx.Tx, origem string, id uuid.UUID) (pago decimal.Decimal, n int, err error) {
	err = tx.QueryRow(ctx, `SELECT count(*)::int, coalesce(sum((SELECT sum(b.valor) FROM lancamento_baixas b WHERE b.lancamento_id = l.id AND b.estornada_em IS NULL)), 0)
		FROM lancamentos l WHERE l.origem = $1 AND l.origem_id = $2 AND l.tipo = 'pagar' AND l.deleted_at IS NULL AND l.cancelado_em IS NULL`, origem, id).Scan(&n, &pago)
	return pago, n, err
}

// EstornoDevolucao é o dinheiro devolvido ao cliente.
type EstornoDevolucao struct {
	DevolucaoID uuid.UUID
	LojaID      uuid.UUID
	Codigo      int64 // número da devolução
	VendaNumero int64
	Valor       decimal.Decimal
	PessoaID    *uuid.UUID
	Operador    string     // quem registrou a devolução (vai na observação)
	FormaID     *uuid.UUID // vazio = a primeira forma do tipo dinheiro
}

// LancarEstornoDevolucao cria o lançamento de saída, já quitado, do estorno em dinheiro de uma devolução (plano 1.2.4, origem "devolucao").
func LancarEstornoDevolucao(ctx context.Context, tx pgx.Tx, e EstornoDevolucao) error {
	if !e.Valor.IsPositive() {
		return nil
	}
	plano, err := planoPadrao(ctx, tx, "1.2.4")
	if err != nil {
		return err
	}
	f, err := formaDaParcela(ctx, tx, Pagar, ParcelaOrigem{FormaID: e.FormaID, Modalidade: "dinheiro"})
	if err != nil {
		return err
	}
	conta, err := contaDaForma(ctx, tx, f, e.LojaID)
	if err != nil {
		return err
	}
	sit, err := situacaoPendente(ctx, tx)
	if err != nil {
		return err
	}
	desc := fmt.Sprintf("Devolução nº %d da venda nº %d", e.Codigo, e.VendaNumero)
	origemID := e.DevolucaoID
	d := dados{descricao: desc, competencia: br.HojeData(), vencimento: br.HojeData(), valor: e.Valor, pessoaID: e.PessoaID, plano: plano, forma: f.id, conta: conta,
		obs: num.Nz(fmt.Sprintf("Estorno em dinheiro registrado por %s", e.Operador))}
	id, numero, err := inserir(ctx, tx, novoLancamento{tipo: Pagar, loja: e.LojaID, d: d, valor: e.Valor, vencimento: br.HojeData(), parcela: 1, parcelas: 1, origem: "devolucao", origemID: &origemID, situacao: sit})
	if err != nil {
		return err
	}
	if err := audit.Log(ctx, tx, "lancamento", id, "criado", map[string]any{"numero": numero, "origem": "devolucao", "documento": desc, "valor": num.S2(e.Valor)}); err != nil {
		return err
	}
	return baixarAutomatico(ctx, tx, id, e.Valor, f.id, conta, br.HojeData(), "Estorno em dinheiro da devolução")
}

// CreditoDevolucaoCompra é o valor que o fornecedor deve à empresa por mercadoria devolvida de uma compra já paga (OE-20).
type CreditoDevolucaoCompra struct {
	DevolucaoID  uuid.UUID
	LojaID       uuid.UUID
	Codigo       int64 // número da devolução ao fornecedor
	CompraNumero int64
	Valor        decimal.Decimal
	FornecedorID uuid.UUID
}

// LancarCreditoDevolucaoCompra cria a conta a receber do fornecedor (plano 2.3.3, origem "devolucao_compra"), em aberto, para hoje:
// o fornecedor devolve o dinheiro ou abate numa compra futura, e a baixa fica a cargo de quem recebe.
func LancarCreditoDevolucaoCompra(ctx context.Context, tx pgx.Tx, c CreditoDevolucaoCompra) error {
	if !c.Valor.IsPositive() {
		return nil
	}
	plano, err := planoPadrao(ctx, tx, "2.3.3")
	if err != nil {
		return err
	}
	f, err := formaDaParcela(ctx, tx, Receber, ParcelaOrigem{})
	if err != nil {
		return err
	}
	conta, err := contaDaForma(ctx, tx, f, c.LojaID)
	if err != nil {
		return err
	}
	sit, err := situacaoPendente(ctx, tx)
	if err != nil {
		return err
	}
	desc := fmt.Sprintf("Devolução nº %d ao fornecedor (compra nº %d)", c.Codigo, c.CompraNumero)
	origemID := c.DevolucaoID
	forn := c.FornecedorID
	d := dados{descricao: desc, competencia: br.HojeData(), vencimento: br.HojeData(), valor: c.Valor, pessoaID: &forn, plano: plano, forma: f.id, conta: conta,
		obs: num.Nz("Crédito a receber do fornecedor: a compra já estava paga")}
	id, numero, err := inserir(ctx, tx, novoLancamento{tipo: Receber, loja: c.LojaID, d: d, valor: c.Valor, vencimento: br.HojeData(), parcela: 1, parcelas: 1, origem: "devolucao_compra", origemID: &origemID, situacao: sit})
	if err != nil {
		return err
	}
	return audit.Log(ctx, tx, "lancamento", id, "criado", map[string]any{"numero": numero, "origem": "devolucao_compra", "documento": desc, "valor": num.S2(c.Valor)})
}
