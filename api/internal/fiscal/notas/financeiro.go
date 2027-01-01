package notas

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// Integração com o Financeiro: a nota avulsa (sem venda) gera as próprias contas pelos pagamentos da nota, com origem "nota".
// A nota que veio de uma venda não lança nada: o financeiro dela é o da venda, e "Ver no financeiro" leva até lá.
// Quem muda a nota depois (editar, excluir, cancelar) ressincroniza ou estorna na mesma transação, como a venda e a compra fazem.

// NotaFinanceiro é a situação da nota no Financeiro.
type NotaFinanceiro struct {
	Tipo        string     `json:"tipo" enum:"receber,pagar" doc:"Nota de saída recebe; nota de entrada (compra, devolução de venda) paga"`
	Situacao    string     `json:"situacao" enum:"nao_gerado,gerado,da_venda" doc:"gerado = a nota lançou as próprias contas; da_venda = o financeiro é o da venda de origem"`
	Origem      string     `json:"origem" enum:"nota,venda" doc:"Valor do filtro ?origem= da lista de contas (o financeiro do documento)"`
	OrigemID    *uuid.UUID `json:"origem_id" doc:"Valor do filtro ?origem_id= da lista de contas; vazio quando não há o que ver"`
	Lancamentos int        `json:"lancamentos" doc:"Quantidade atual de contas do documento"`
	PodeGerar   bool       `json:"pode_gerar" doc:"É possível gerar (ou regerar) as contas da nota"`
	Motivo      string     `json:"motivo" doc:"Motivo pelo qual não é possível gerar, ou o que esperar quando não há contas"`
	Aviso       string     `json:"aviso,omitempty" doc:"Aviso do financeiro (ex.: o cliente excede o limite de crédito, quando ele pode exceder)"`
}

func tipoFinanceiro(n NotaFiscal) string {
	if n.TipoOperacao == 0 {
		return financeiro.Pagar
	}
	return financeiro.Receber
}

func rotuloNota(modelo int, numero int64) string {
	return fmt.Sprintf("A %s nº %d", nomeModelo(modelo), numero)
}

// modalidadeDoMeio liga o meio de pagamento da NF-e (tPag) à modalidade da forma de pagamento do financeiro.
func modalidadeDoMeio(meio string) string {
	switch meio {
	case "01":
		return "dinheiro"
	case "02":
		return "cheque"
	case "03":
		return "cartao_credito"
	case "04":
		return "cartao_debito"
	case "12":
		return "vale"
	case "15":
		return "boleto"
	case "17":
		return "pix"
	case "18":
		return "transferencia"
	}
	return "outro"
}

// origemDaNota monta o documento que o financeiro entende: um lançamento por pagamento da nota, vencendo no dia
// informado (padrão: a emissão) e valendo o valor menos o troco.
func origemDaNota(n NotaFiscal) financeiro.Origem {
	emissao := br.DataEm(n.Emissao)
	data, _ := br.DataISO(emissao)
	o := financeiro.Origem{Tipo: tipoFinanceiro(n), Origem: "nota", ID: n.ID, LojaID: n.LojaID, Rotulo: rotuloNota(n.Modelo, n.Numero), Data: data, NFe: fmt.Sprint(n.Numero)}
	if n.Destinatario != nil {
		o.PessoaID = n.Destinatario.PessoaID
	}
	for _, p := range n.Pagamentos {
		valor := num.DecOuZero(p.Valor).Sub(num.DecOuZero(p.Troco))
		if !valor.IsPositive() {
			continue
		}
		venc := br.DataISOOu(p.Vencimento, data)
		pc := financeiro.ParcelaOrigem{Vencimento: venc, Valor: valor, FormaID: p.FormaID}
		if p.FormaID == nil {
			pc.Modalidade = modalidadeDoMeio(p.Meio)
		}
		o.Parcelas = append(o.Parcelas, pc)
	}
	return o
}

// motivoSemFinanceiro: por que a nota não gera contas por conta própria (vazio = pode).
func motivoSemFinanceiro(n NotaFiscal) string {
	switch {
	case n.DevolucaoVendaID != nil || n.DevolucaoCompraID != nil:
		return "O financeiro desta nota já foi tratado pela devolução de origem."
	case n.PedidoID != nil:
		return "Esta nota foi gerada por uma venda: as contas a receber dela são as da venda, já lançadas."
	case n.Origem == "transferencia" || n.TransferenciaID != nil:
		return "Nota de transferência entre lojas não tem financeiro."
	case n.Status == "cancelada" || n.Status == "inutilizada" || n.Status == "denegada" || n.Status == "rejeitada":
		return "A nota está " + n.Status + " e não gera financeiro."
	}
	return ""
}

func (s *Service) situacaoFinanceira(ctx context.Context, tx pgx.Tx, n NotaFiscal) (NotaFinanceiro, error) {
	r := NotaFinanceiro{Tipo: tipoFinanceiro(n), Situacao: "nao_gerado", Origem: "nota"}
	if n.PedidoID != nil {
		_, qtd, err := financeiro.ResumoOrigem(ctx, tx, "venda", *n.PedidoID)
		if err != nil {
			return r, err
		}
		r.Situacao, r.Origem, r.OrigemID, r.Lancamentos = "da_venda", "venda", n.PedidoID, qtd
		r.Motivo = motivoSemFinanceiro(n)
		if qtd == 0 {
			r.Motivo = "A venda desta nota não gerou lançamentos no financeiro (a situação da venda não gera contas)."
		}
		return r, nil
	}
	tipo, qtd, err := financeiro.ResumoOrigem(ctx, tx, "nota", n.ID)
	if err != nil {
		return r, err
	}
	r.Lancamentos = qtd
	if qtd > 0 {
		r.Situacao, r.OrigemID = "gerado", &n.ID
		if tipo != "" {
			r.Tipo = tipo
		}
	}
	if r.Motivo = motivoSemFinanceiro(n); r.Motivo == "" && qtd == 0 {
		if r.Motivo, err = motivoCadeiaFinanceiro(ctx, tx, n); err != nil {
			return r, err
		}
	}
	if r.Motivo == "" {
		r.PodeGerar = true
		if len(origemDaNota(n).Parcelas) == 0 {
			r.PodeGerar = false
			r.Motivo = "Informe a forma de pagamento e o valor da nota (Pagamento da nota) para gerar o financeiro."
		}
	}
	return r, nil
}

// FinanceiroDaNota diz se a nota já tem contas no financeiro (ou de onde vêm, quando a nota é de uma venda) e se dá para gerar.
func (s *Service) FinanceiroDaNota(ctx context.Context, modelo int, id uuid.UUID) (NotaFinanceiro, error) {
	if err := modeloOuQualquer(modelo); err != nil {
		return NotaFinanceiro{}, err
	}
	if err := perms.Require(ctx, "fiscal.notas.ver"); err != nil {
		return NotaFinanceiro{}, err
	}
	var out NotaFinanceiro
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		n, err := s.lerNota(ctx, tx, id, modelo)
		if err != nil {
			return err
		}
		out, err = s.situacaoFinanceira(ctx, tx, n)
		return err
	})
	return out, err
}

func modeloOuQualquer(modelo int) error {
	if modelo == 0 {
		return nil
	}
	return modeloValido(modelo)
}

// GerarFinanceiro lança as contas da nota avulsa (a receber na saída, a pagar na entrada), uma por pagamento. Pode ser repetido:
// só mexe no que mudou. Exige ver a nota e criar contas do tipo correspondente.
func (s *Service) GerarFinanceiro(ctx context.Context, modelo int, id uuid.UUID) (NotaFinanceiro, error) {
	if err := modeloOuQualquer(modelo); err != nil {
		return NotaFinanceiro{}, err
	}
	if err := perms.Require(ctx, "fiscal.notas.ver"); err != nil {
		return NotaFinanceiro{}, err
	}
	var out NotaFinanceiro
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := travarCadeia(ctx, tx, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM notas_fiscais WHERE id = $1 AND deleted_at IS NULL AND ($2 = 0 OR modelo = $2) FOR UPDATE`, id, modelo); err != nil {
			return err
		}
		n, err := s.lerNota(ctx, tx, id, modelo)
		if err != nil {
			return err
		}
		if err := perms.Require(ctx, "financeiro."+tipoFinanceiro(n)+".criar"); err != nil {
			return err
		}
		if m := motivoSemFinanceiro(n); m != "" {
			return apperr.Conflict(m)
		}
		if m, err := motivoCadeiaFinanceiro(ctx, tx, n); err != nil {
			return err
		} else if m != "" {
			return apperr.Conflict(m)
		}
		o := origemDaNota(n)
		if len(o.Parcelas) == 0 {
			return apperr.InvalidMsg("Informe a forma de pagamento e o valor da nota (Pagamento da nota) para gerar o financeiro.")
		}
		aviso, err := ressincronizar(ctx, tx, n, o)
		if err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "nota_fiscal", id, "financeiro_gerado", map[string]any{"numero": n.Numero, "tipo": o.Tipo, "parcelas": len(o.Parcelas)}); err != nil {
			return err
		}
		if out, err = s.situacaoFinanceira(ctx, tx, n); err != nil {
			return err
		}
		out.Aviso = aviso
		return nil
	})
	return out, err
}

// ressincronizar faz o financeiro refletir a nota. Se o lado mudou (a nota virou de entrada para saída, ou o contrário),
// as contas antigas saem antes: o financeiro compara datas, valores e formas, mas não o tipo.
func ressincronizar(ctx context.Context, tx pgx.Tx, n NotaFiscal, o financeiro.Origem) (string, error) {
	if err := validarTotalFinanceiro(n); err != nil {
		return "", err
	}
	if err := perms.Require(ctx, "financeiro."+o.Tipo+".criar"); err != nil {
		return "", err
	}
	if tipo, qtd, err := financeiro.ResumoOrigem(ctx, tx, "nota", n.ID); err != nil {
		return "", err
	} else if qtd > 0 && tipo != o.Tipo {
		if err := perms.Require(ctx, "financeiro."+tipo+".criar"); err != nil {
			return "", err
		}
		if _, err := financeiro.SincronizarOrigem(ctx, tx, o, false); err != nil {
			return "", err
		}
	}
	return financeiro.SincronizarOrigem(ctx, tx, o, true)
}

// ressincronizarSeGerado é chamada ao editar a nota: quem nunca gerou contas continua sem elas.
func ressincronizarSeGerado(ctx context.Context, tx pgx.Tx, n NotaFiscal) error {
	if _, qtd, err := financeiro.ResumoOrigem(ctx, tx, "nota", n.ID); err != nil || qtd == 0 {
		return err
	}
	_, err := ressincronizar(ctx, tx, n, origemDaNota(n))
	return err
}

// EstornarFinanceiro tira as contas que a nota gerou (o cancelamento e a exclusão chamam isto na mesma transação da nota).
// Não estorna o que já foi baixado por uma pessoa: aí devolve o conflito do financeiro e a nota não muda.
func EstornarFinanceiro(ctx context.Context, tx pgx.Tx, modelo int, numero int64, id uuid.UUID) error {
	_, err := financeiro.SincronizarOrigem(ctx, tx, financeiro.Origem{Origem: "nota", ID: id, Rotulo: rotuloNota(modelo, numero)}, false)
	return err
}

// Os valores persistidos têm duas casas; a comparação em centavos não admite tolerância.
func validarTotalFinanceiro(n NotaFiscal) error {
	soma := num.DecOuZero("0")
	for i, p := range n.Pagamentos {
		valor, troco := num.DecOuZero(p.Valor).Shift(2), num.DecOuZero(p.Troco).Shift(2)
		if troco.GreaterThan(valor) {
			return apperr.InvalidMsg(fmt.Sprintf("O troco do pagamento %d não pode ser maior que o valor pago.", i+1))
		}
		soma = soma.Add(valor.Sub(troco))
	}
	if !soma.Equal(num.DecOuZero(n.Totais.Total).Shift(2)) {
		return apperr.InvalidMsg("A soma dos pagamentos menos os trocos deve ser igual ao total da nota.")
	}
	return nil
}
