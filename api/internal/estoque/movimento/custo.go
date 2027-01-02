package movimento

// OE-21: custo médio por loja.
//
// Cada produto tem um custo por loja (item_lojas.custo_medio). NULL = a loja ainda não tem custo próprio e usa o do cadastro
// (itens.custo + despesas), como era antes da OE-21. O custo da empresa (itens.custo, itens.custo_medio) segue como estava:
// quem não tem uma loja em mãos (cadastro, importação) continua lendo dele.
//
// Quem mexe no custo da loja:
//   - a compra e o recebimento (regra «Valor de custo nas compras»: último, médio ou não atualizar), pelo CompraNaLoja;
//   - o estorno da compra e a devolução ao fornecedor, que desfazem o médio, pelo ReverterCompraNaLoja;
//   - a entrada por transferência (leva o custo da loja de origem), por devolução de venda e por estorno de venda
//     (voltam pelo custo da venda): o Aplicar mistura essa entrada ao médio da loja quando a loja usa custo próprio;
//   - a reavaliação manual, pelo Reavaliar.
//
// Toda mudança vira uma linha em custo_historico (antes, depois, quem, quando, origem). Saída, ajuste, perda e zerar não mudam
// o custo médio (só saem ou entram pelo custo vigente da loja).

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/estoque/custosql"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// Origens do histórico de custo.
const (
	CustoInicial        = "inicial"
	CustoCompra         = "compra"
	CustoEstornoCompra  = "estorno_compra"
	CustoDevolucaoCompr = "devolucao_compra"
	CustoTransferencia  = "transferencia"
	CustoDevolucao      = "devolucao"
	CustoEstornoVenda   = "estorno_venda"
	CustoReavaliacao    = "reavaliacao"
)

// CustoCadastroSQL é o custo do cadastro do produto (alias i de itens): o custo da empresa.
const CustoCadastroSQL = custosql.Cadastro

// CustoLojaSQL devolve a expressão SQL do custo vigente do produto (alias i de itens) na loja (expressão de uuid):
// o custo da própria loja ou, sem ele, o do cadastro. É a única fonte do custo por loja nas consultas.
func CustoLojaSQL(lojaExpr string) string {
	return `coalesce((SELECT cl.custo_medio FROM item_lojas cl WHERE cl.item_id = i.id AND cl.loja_id = ` + lojaExpr + `), ` + CustoCadastroSQL + `)`
}

// CustoLoja devolve o custo vigente do produto na loja.
func CustoLoja(ctx context.Context, tx pgx.Tx, loja, item uuid.UUID) (decimal.Decimal, error) {
	var c decimal.Decimal
	err := tx.QueryRow(ctx, `SELECT `+CustoLojaSQL("$2")+` FROM itens i WHERE i.id = $1`, item, loja).Scan(&c)
	if err == pgx.ErrNoRows {
		return decimal.Zero, nil
	}
	return c, err
}

// CustosLoja devolve o custo vigente de vários produtos na loja.
func CustosLoja(ctx context.Context, tx pgx.Tx, loja uuid.UUID, itens []uuid.UUID) (map[uuid.UUID]decimal.Decimal, error) {
	out := map[uuid.UUID]decimal.Decimal{}
	if len(itens) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, `SELECT i.id, `+CustoLojaSQL("$2")+` FROM itens i WHERE i.id = ANY($1)`, itens, loja)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var c decimal.Decimal
		if err := rows.Scan(&id, &c); err != nil {
			return nil, err
		}
		out[id] = c
	}
	return out, rows.Err()
}

// Mudanca descreve o que causou uma mudança de custo, para o histórico.
type Mudanca struct {
	Origem   string
	OrigemID *uuid.UUID
	Numero   int64
	Desc     string
	Motivo   string
}

// estadoCusto lê, travando a linha, o custo vigente da loja, se ele é próprio e o saldo.
func estadoCusto(ctx context.Context, tx pgx.Tx, loja, item uuid.UUID) (vigente decimal.Decimal, proprio bool, saldo decimal.Decimal, existe bool, err error) {
	var p *decimal.Decimal
	err = tx.QueryRow(ctx, `SELECT il.custo_medio, il.atual, coalesce(il.custo_medio, `+CustoCadastroSQL+`)
		FROM item_lojas il JOIN itens i ON i.id = il.item_id WHERE il.item_id = $1 AND il.loja_id = $2 FOR UPDATE OF il`, item, loja).Scan(&p, &saldo, &vigente)
	if err == pgx.ErrNoRows {
		return decimal.Zero, false, decimal.Zero, false, nil
	}
	return vigente, p != nil, saldo, err == nil, err
}

// gravarCusto muda o custo da loja e registra no histórico. Custo igual ao vigente e já próprio não grava nada.
func gravarCusto(ctx context.Context, tx pgx.Tx, loja, item uuid.UUID, vigente decimal.Decimal, proprio bool, saldo, novo decimal.Decimal, m Mudanca) error {
	precisao, err := num.LerPrecisao(ctx, tx)
	if err != nil {
		return err
	}
	novo = novo.Round(max(4, num.Casas(precisao.Valores, 4)))
	if novo.Equal(vigente) && (proprio || m.Origem != CustoReavaliacao) {
		return nil // nada mudou (a loja sem custo próprio segue no do cadastro)
	}
	if _, err := tx.Exec(ctx, `UPDATE item_lojas SET custo_medio = $3::numeric WHERE item_id = $1 AND loja_id = $2`, item, loja, novo.String()); err != nil {
		return err
	}
	p := authctx.Atual(ctx)
	var ator *uuid.UUID
	if id := p.AtorID(); id != uuid.Nil {
		ator = &id
	}
	var numero *int64
	if m.Numero > 0 {
		numero = &m.Numero
	}
	_, err = tx.Exec(ctx, `INSERT INTO custo_historico (id, tenant_id, loja_id, item_id, custo_antes, custo_depois, saldo, origem, origem_id, origem_numero, descricao, motivo, ator_id, ator_nome)
		VALUES ($1, app_tenant(), $2, $3, $4::numeric, $5::numeric, $6::numeric, $7, $8, $9, $10, $11, $12, $13)`,
		uuid.Must(uuid.NewV7()), loja, item, vigente.String(), novo.String(), saldo.String(), m.Origem, m.OrigemID, numero, num.Nz(m.Desc), num.Nz(m.Motivo), ator, num.Nz(p.Nome))
	return err
}

// regraCusto lê a regra «Valor de custo nas compras» da empresa (nao_atualizar, ultimo ou medio).
func regraCusto(ctx context.Context, tx pgx.Tx) (string, error) {
	var r *string
	err := tx.QueryRow(ctx, `SELECT config->>'custo_compra' FROM estoque_config`).Scan(&r)
	if err == pgx.ErrNoRows || r == nil || *r == "" {
		return "nao_atualizar", nil
	}
	return *r, err
}

// misturar é o custo médio de uma entrada: (saldo antes × custo vigente + quantidade × custo da entrada) ÷ saldo depois.
// Sem saldo positivo antes, o custo é o da entrada.
func misturar(antes, vigente, qtd, custo decimal.Decimal) decimal.Decimal {
	total := antes.Add(qtd)
	if !antes.IsPositive() || !total.IsPositive() {
		return custo
	}
	return antes.Mul(vigente).Add(qtd.Mul(custo)).Div(total)
}

// CompraNaLoja aplica a regra «Valor de custo nas compras» ao custo da loja, depois da entrada (saldo da loja já com ela).
// ultimo: o custo da entrada; medio: o médio ponderado pelo saldo da loja; nao_atualizar: nada.
func CompraNaLoja(ctx context.Context, tx pgx.Tx, regra string, loja, item uuid.UUID, qtd, custo decimal.Decimal, m Mudanca) error {
	if regra != "ultimo" && regra != "medio" {
		return nil
	}
	vigente, proprio, saldo, existe, err := estadoCusto(ctx, tx, loja, item)
	if err != nil || !existe {
		return err
	}
	novo := custo
	if regra == "medio" {
		novo = misturar(saldo.Sub(qtd), vigente, qtd, custo)
	}
	m.Origem = CustoCompra
	return gravarCusto(ctx, tx, loja, item, vigente, proprio, saldo, novo, m)
}

// ReverterCompraNaLoja desfaz o efeito de uma entrada de compra no custo médio da loja (estorno de compra ou de recebimento,
// devolução ao fornecedor), depois da saída: tira do custo médio atual a parte da entrada, como a OE-02 faz com o da empresa.
// Sem saldo restante o custo fica como está.
func ReverterCompraNaLoja(ctx context.Context, tx pgx.Tx, loja, item uuid.UUID, qtd, custo decimal.Decimal, m Mudanca) error {
	vigente, proprio, saldo, existe, err := estadoCusto(ctx, tx, loja, item)
	if err != nil || !existe || !saldo.IsPositive() {
		return err
	}
	antes := saldo.Add(qtd).Mul(vigente).Sub(qtd.Mul(custo)).Div(saldo)
	if antes.IsNegative() {
		return nil
	}
	if m.Origem == "" {
		m.Origem = CustoEstornoCompra
	}
	return gravarCusto(ctx, tx, loja, item, vigente, proprio, saldo, antes, m)
}

// origemCusto diz que mudança de custo uma entrada de estoque de origem `origem` pode causar (vazio: nenhuma).
func origemCusto(origem string) string {
	switch origem {
	case "transferencia":
		return CustoTransferencia
	case "devolucao":
		return CustoDevolucao
	case "estorno_venda":
		return CustoEstornoVenda
	}
	return ""
}

// misturarEntrada leva uma entrada (transferência, devolução e estorno de venda: o custo vem do documento) para o custo médio
// da loja. Devolução e estorno de venda só entram quando a loja usa custo próprio: a regra da empresa é «médio» ou a loja já
// tem um custo próprio (compra, reavaliação); sem isso o custo continua o do cadastro e nenhum número muda. A transferência
// sempre leva o custo da origem, mesmo para um destino sem custo próprio e com a regra diferente de «médio»: senão o custo
// da loja de origem se perderia na viagem do produto.
func misturarEntrada(ctx context.Context, tx pgx.Tx, m Mov, saldoApos decimal.Decimal) error {
	causa := origemCusto(m.Origem)
	if causa == "" || m.Tipo != Entrada || !m.Custo.IsPositive() {
		return nil
	}
	vigente, proprio, _, existe, err := estadoCusto(ctx, tx, m.LojaID, m.ItemID)
	if err != nil || !existe {
		return err
	}
	if !proprio && m.Origem != "transferencia" {
		regra, err := regraCusto(ctx, tx)
		if err != nil {
			return err
		}
		if regra != "medio" {
			return nil
		}
	}
	novo := misturar(saldoApos.Sub(m.Qtd), vigente, m.Qtd, m.Custo)
	return gravarCusto(ctx, tx, m.LojaID, m.ItemID, vigente, proprio, saldoApos, novo, Mudanca{Origem: causa, OrigemID: m.OrigemID, Numero: m.Numero, Desc: m.Desc})
}

// DefinirCustoInicial dá à loja o custo próprio de um produto que acabou de receber o saldo inicial (migração de outro sistema):
// o custo informado na origem vale para a loja, e não o do cadastro. Quem já tem custo próprio fica como está (o saldo inicial
// de uma loja que já usa custo próprio não reescreve o histórico). Chamar depois da entrada, na mesma transação.
func DefinirCustoInicial(ctx context.Context, tx pgx.Tx, loja, item uuid.UUID, custo decimal.Decimal, m Mudanca) error {
	if !custo.IsPositive() {
		return nil
	}
	vigente, proprio, saldo, existe, err := estadoCusto(ctx, tx, loja, item)
	if err != nil || !existe || proprio {
		return err
	}
	m.Origem = CustoInicial
	return gravarCusto(ctx, tx, loja, item, vigente, proprio, saldo, custo, m)
}

// MotivoImportadoNovamente marca no histórico de custo a reavaliação feita pela própria importação (não é uma pessoa).
const MotivoImportadoNovamente = "Saldo importado novamente"

// RedefinirCustoImportado volta a dar à loja o custo que veio do outro sistema, quando o saldo é importado de novo depois de um
// estorno: a loja ainda tem o custo próprio da primeira importação, que DefinirCustoInicial preserva. Fica no histórico como
// reavaliação. Chamar depois da entrada, na mesma transação.
func RedefinirCustoImportado(ctx context.Context, tx pgx.Tx, loja, item uuid.UUID, custo decimal.Decimal, m Mudanca) error {
	if !custo.IsPositive() {
		return nil
	}
	vigente, proprio, saldo, existe, err := estadoCusto(ctx, tx, loja, item)
	if err != nil || !existe {
		return err
	}
	m.Origem, m.Motivo = CustoReavaliacao, MotivoImportadoNovamente
	return gravarCusto(ctx, tx, loja, item, vigente, proprio, saldo, custo, m)
}

// Reavaliar define o custo da loja à mão. O novo custo não pode ser negativo (zero vale, como na compra a custo zero e na
// bonificação) e o motivo é obrigatório; o chamador confere permissão, fechamento de período e loja. Devolve o custo de antes.
func Reavaliar(ctx context.Context, tx pgx.Tx, loja, item uuid.UUID, novo decimal.Decimal, motivo string) (antes decimal.Decimal, err error) {
	if novo.IsNegative() {
		return antes, apperr.Invalid(map[string]string{"custo": "O novo custo não pode ser negativo."})
	}
	if motivo == "" {
		return antes, apperr.Invalid(map[string]string{"motivo": "Informe o motivo da reavaliação."})
	}
	var tipo string
	var variacoes bool
	if err := tx.QueryRow(ctx, `SELECT tipo, possui_variacoes FROM itens WHERE id = $1 AND deleted_at IS NULL`, item).Scan(&tipo, &variacoes); err != nil {
		if err == pgx.ErrNoRows {
			return antes, apperr.InvalidMsg("Produto não encontrado.")
		}
		return antes, err
	}
	if tipo != "produto" {
		return antes, apperr.InvalidMsg("Serviço não tem custo de estoque.")
	}
	if variacoes {
		return antes, apperr.InvalidMsg("O produto tem variações: escolha a variação.")
	}
	if _, err := tx.Exec(ctx, `INSERT INTO item_lojas (tenant_id, item_id, loja_id) VALUES (app_tenant(), $1, $2) ON CONFLICT DO NOTHING`, item, loja); err != nil {
		return antes, err
	}
	vigente, proprio, saldo, _, err := estadoCusto(ctx, tx, loja, item)
	if err != nil {
		return antes, err
	}
	if proprio && novo.Round(4).Equal(vigente) {
		// o valor só aparece para quem pode ver custos (S-08)
		if perms.PodeVerCustos(ctx) {
			return vigente, apperr.InvalidMsg(fmt.Sprintf("O custo já é %s nesta loja.", vigente.StringFixed(2)))
		}
		return vigente, apperr.InvalidMsg("O novo custo é igual ao custo atual desta loja.")
	}
	return vigente, gravarCusto(ctx, tx, loja, item, vigente, proprio, saldo, novo, Mudanca{Origem: CustoReavaliacao, Desc: "Reavaliação manual", Motivo: motivo})
}

// AlinharLojasAoCadastro leva uma mudança de custo feita no cadastro do produto às lojas que já têm custo próprio: quem edita o
// custo do produto espera que a próxima venda use o valor novo, como era antes do custo por loja. A loja sem custo próprio já
// segue o cadastro. Cada mudança entra no histórico como reavaliação.
func AlinharLojasAoCadastro(ctx context.Context, tx pgx.Tx, item uuid.UUID, novo decimal.Decimal) error {
	rows, err := tx.Query(ctx, `SELECT loja_id, custo_medio, atual FROM item_lojas WHERE item_id = $1 AND custo_medio IS NOT NULL FOR UPDATE`, item)
	if err != nil {
		return err
	}
	type linha struct {
		loja         uuid.UUID
		custo, saldo decimal.Decimal
	}
	var ls []linha
	for rows.Next() {
		var l linha
		if err := rows.Scan(&l.loja, &l.custo, &l.saldo); err != nil {
			rows.Close()
			return err
		}
		ls = append(ls, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	const motivo = "Custo alterado no cadastro do produto"
	for _, l := range ls {
		if err := gravarCusto(ctx, tx, l.loja, item, l.custo, true, l.saldo, novo, Mudanca{Origem: CustoReavaliacao, Desc: motivo, Motivo: motivo}); err != nil {
			return err
		}
	}
	return nil
}
