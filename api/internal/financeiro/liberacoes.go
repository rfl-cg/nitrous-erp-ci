package financeiro

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/integracoes/mercadopago"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// Repasses dos canais de venda (CV-11). O relatório de liberações do Mercado Pago, enviado como planilha, entra na conciliação pelo
// mesmo caminho do relatório que o Nitrous busca sozinho (MP-01: mesmo leitor, mesma chave por linha), então enviar o arquivo e a
// busca automática nunca duplicam linhas. A conciliação do repasse dá a baixa da conta a receber da venda no valor cheio e leva a
// diferença para a tarifa da própria baixa (a mesma linha de «tarifa» do pagamento, classificada no plano de contas): o saldo do
// banco fecha com o que o canal liberou e a despesa entra na DRE.

// LiberacaoMP é uma linha do relatório de liberações, já ligada à linha do extrato da conciliação.
type LiberacaoMP struct {
	Chave          string
	PagamentoID    string
	Referencia     string
	Tipo           string
	Data           time.Time
	Liquido        decimal.Decimal
	Bruto          decimal.Decimal
	Taxa           decimal.Decimal
	ExtratoLinhaID *uuid.UUID
}

// LiberacoesMP é o resultado de importar a planilha do relatório de liberações.
type LiberacoesMP struct {
	ExtratoID    uuid.UUID
	Linhas       []LiberacaoMP
	Novas        int
	JaImportadas int
}

// ImportarLiberacoesMP lê a planilha (CSV do relatório de liberações do Mercado Pago), grava as linhas novas no extrato da conta
// bancária (idempotente: a linha já importada é pulada) e devolve todas as linhas lidas, com a linha do extrato de cada uma.
func (s *Service) ImportarLiberacoesMP(ctx context.Context, contaID uuid.UUID, nome string, conteudo []byte) (LiberacoesMP, error) {
	var out LiberacoesMP
	if err := exigirExtrato(ctx); err != nil {
		return out, err
	}
	linhas, err := mercadopago.LerRelatorio(conteudo)
	if err != nil {
		return out, apperr.Invalid(map[string]string{"arquivo": strings.TrimRight(texto.Capitalizar(err.Error()), ".") + "."})
	}
	if len(linhas) == 0 {
		return out, apperr.Invalid(map[string]string{"arquivo": "O relatório não tem nenhuma liberação para importar."})
	}
	nome = texto.NomeArquivo(nome, nomeExtratoPadrao, texto.NomeArquivoMax)
	x := extratoDoMP(linhas, mercadopago.ArquivoRelatorio{Nome: nome})
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0))`, "extrato:"+contaID.String()); err != nil {
			return err
		}
		an, err := analisarExtrato(ctx, tx, contaID, x)
		if err != nil {
			return err
		}
		loja := authctx.Atual(ctx).LojaID
		if loja == uuid.Nil {
			if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT loja_id FROM conta_bancaria_lojas WHERE conta_id = $1 ORDER BY loja_id LIMIT 1), (SELECT id FROM lojas ORDER BY created_at LIMIT 1))`, contaID).Scan(&loja); err != nil {
				return err
			}
		}
		imp, err := s.gravarExtrato(ctx, tx, contaID, "Mercado Pago "+nome, an, loja)
		if err != nil {
			return err
		}
		out.Novas, out.JaImportadas = imp.Novas, imp.JaImportadas
		if imp.ExtratoID != nil {
			out.ExtratoID = *imp.ExtratoID
		}
		chaves := make([]string, 0, len(linhas))
		for _, l := range linhas {
			chaves = append(chaves, l.Chave)
		}
		rows, err := tx.Query(ctx, `SELECT chave, id FROM extrato_linhas WHERE conta_id = $1 AND chave = ANY($2)`, contaID, chaves)
		if err != nil {
			return err
		}
		ids := map[string]uuid.UUID{}
		for rows.Next() {
			var k string
			var id uuid.UUID
			if err := rows.Scan(&k, &id); err != nil {
				rows.Close()
				return err
			}
			ids[k] = id
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, l := range linhas {
			lib := LiberacaoMP{Chave: l.Chave, PagamentoID: l.OrigemID, Referencia: l.Referencia, Tipo: l.Tipo, Data: l.Data, Liquido: l.Liquido, Bruto: l.Bruto, Taxa: l.Taxa}
			if id, ok := ids[l.Chave]; ok {
				lib.ExtratoLinhaID = &id
			}
			out.Linhas = append(out.Linhas, lib)
		}
		return nil
	})
	return out, err
}

// ConciliarTarifaIn: a linha do banco, a conta a receber da venda e a classificação da tarifa (vazia = categoria padrão da DRE).
type ConciliarTarifaIn struct {
	LinhaID       uuid.UUID
	LancamentoID  uuid.UUID
	PlanoContaID  *uuid.UUID
	CentroCustoID *uuid.UUID
	// Conferir roda dentro da transação, antes da baixa, com o valor da linha, o saldo da conta a receber e a diferença que vira tarifa:
	// quem chama recusa o que não bate (o erro desfaz tudo).
	Conferir func(valor, saldo, tarifa decimal.Decimal) error
	// Depois roda na MESMA transação da conciliação (vínculo e auditoria de quem chamou ficam atômicos com a baixa).
	Depois func(ctx context.Context, tx pgx.Tx, linha ExtratoLinhaBancaria) error
	// MP-04: a pessoa confirmou a baixa mesmo havendo cobrança desta conta na maquininha
	ConfirmarMaquininha bool
}

// ConciliarComTarifa casa uma entrada do banco com uma conta a receber que o canal pagou MENOS que o valor cheio: baixa o saldo inteiro
// com a data e a conta do extrato e leva a diferença para a tarifa da baixa (despesa classificada no plano), de modo que o efeito
// no banco é exatamente o da linha. Sem diferença, é uma conciliação comum. Desfazer a conciliação estorna a baixa inteira.
func (s *Service) ConciliarComTarifa(ctx context.Context, in ConciliarTarifaIn) (ExtratoLinhaBancaria, error) {
	var out ExtratoLinhaBancaria
	if err := perms.Require(ctx, permBaixar); err != nil { // SEG-48: a permissão antes de consultar a linha (o 404 não sai primeiro)
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var extratoID uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT extrato_id FROM extrato_linhas WHERE id = $1`, in.LinhaID).Scan(&extratoID); err != nil {
			if err == pgx.ErrNoRows {
				return apperr.NotFound("Linha do extrato")
			}
			return err
		}
		l, err := travarLinha(ctx, tx, extratoID, in.LinhaID)
		if err != nil {
			return err
		}
		if l.tipo() != Receber {
			return apperr.Conflict("O repasse é uma entrada: escolha uma linha de crédito do extrato.")
		}
		if err := exigir(ctx, Receber, "baixar"); err != nil {
			return err
		}
		if err := jaResolvida(l); err != nil {
			return err
		}
		x, err := carregar(ctx, tx, Receber, in.LancamentoID, true)
		if err != nil {
			return err
		}
		switch {
		case x.CanceladoEm != nil:
			return apperr.Conflict("A conta a receber da venda está cancelada.")
		case x.saldo().Sign() <= 0:
			return apperr.Conflict("A conta a receber da venda já está quitada. Se foi esta entrada que a quitou, ligue a linha à baixa.")
		}
		valor := l.valor.Abs()
		tarifa := x.saldo().Sub(valor)
		if tarifa.IsNegative() {
			return apperr.Conflict(fmt.Sprintf("O banco mostra %s, mais do que o saldo da conta a receber da venda (%s): não dá para explicar a diferença como tarifa.", br.Reais(valor), br.Reais(x.saldo())))
		}
		if in.Conferir != nil {
			if err := in.Conferir(valor, x.saldo(), tarifa); err != nil {
				return err
			}
		}
		if err := confirmarBaixaNaMaquininha(ctx, tx, x.ID, in.ConfirmarMaquininha); err != nil {
			return err
		}
		obs := "Conciliação do repasse do canal: " + l.Descricao
		if r := []rune(obs); len(r) > 500 {
			obs = string(r[:500])
		}
		conta := l.contaID
		vb := valoresBaixa{data: l.data, valor: x.saldo(), tarifa: tarifa, conta: &conta, obs: obs}
		if tarifa.IsPositive() {
			vb.tarPlano, vb.tarCentro = in.PlanoContaID, in.CentroCustoID
		}
		if _, err := registrarBaixa(ctx, tx, x, vb); err != nil {
			return err
		}
		baixa, err := baixaAtiva(ctx, tx, x.ID)
		if err != nil {
			return err
		}
		if err := marcarConciliada(ctx, tx, l, x.ID, &baixa, true, false, "manual", nil); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "extrato", extratoID, "linha_conciliada", map[string]any{"linha": l.ID, "lancamento": x.Numero, "valor": num.S2(valor), "tarifa": num.S2(tarifa), "repasse_canal": true}); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "lancamento", x.ID, "conciliado", map[string]any{"extrato": extratoID, "linha": l.ID, "tarifa": num.S2(tarifa)}); err != nil {
			return err
		}
		out, err = relida(ctx, tx, l.ID)
		if err != nil {
			return err
		}
		if in.Depois != nil {
			return in.Depois(ctx, tx, out)
		}
		return nil
	})
	return out, err
}

// RecebivelDaVenda devolve o id da conta a receber em aberto de uma venda (a que o pedido do canal lançou), para a conciliação do repasse.
func (s *Service) RecebivelDaVenda(ctx context.Context, tx pgx.Tx, pedidoID uuid.UUID) (uuid.UUID, error) {
	var id uuid.UUID
	var abertas int
	err := tx.QueryRow(ctx, `SELECT id, count(*) FILTER (WHERE valor + juros - desconto - valor_pago > 0) OVER () FROM lancamentos
		WHERE origem = 'venda' AND origem_id = $1 AND tipo = 'receber' AND deleted_at IS NULL AND cancelado_em IS NULL
		ORDER BY (valor + juros - desconto - valor_pago > 0) DESC, created_at LIMIT 1`, pedidoID).Scan(&id, &abertas)
	if err == pgx.ErrNoRows {
		return uuid.Nil, apperr.Conflict("A venda ainda não tem conta a receber: confira a situação da venda no pedido do canal.")
	}
	if err == nil && abertas > 1 {
		return uuid.Nil, apperr.Conflict(fmt.Sprintf("A venda tem %d parcelas a receber em aberto: o repasse do canal paga a venda toda. Concilie a linha do extrato pela Conciliação, escolhendo a parcela.", abertas))
	}
	return id, err
}
