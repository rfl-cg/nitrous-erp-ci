package condicoes

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// DescontoAntecipacao é o desconto por antecipação sugerido para pagar (ou receber) uma conta numa data. Quem baixa pode editar;
// o que for confirmado vira o desconto concedido (ou obtido) da baixa. É a conta "do outro lado" da multa e dos juros de atraso:
// o desconto vale até uma data que nunca passa do vencimento, os encargos só existem depois dele.
type DescontoAntecipacao struct {
	Aplicavel     bool   `json:"aplicavel" doc:"A conta tem desconto por antecipação e a data cai dentro da janela"`
	Motivo        string `json:"motivo,omitempty" doc:"Por que não se aplica"`
	Percentual    string `json:"percentual" doc:"% de desconto da parcela (0.00 se ela não tem)"`
	Ate           string `json:"ate,omitempty" doc:"Último dia para pagar com desconto (nunca depois do vencimento)"`
	Vencimento    string `json:"vencimento"`
	Data          string `json:"data" doc:"Dia do pagamento considerado"`
	Base          string `json:"base" doc:"Valor sobre o qual se calcula"`
	Desconto      string `json:"desconto" doc:"Desconto sugerido"`
	ValorAPagar   string `json:"valor_a_pagar" doc:"Base menos o desconto"`
	DiasRestantes int    `json:"dias_restantes" doc:"Quantos dias faltam para o encerramento da janela (0 = o último dia)"`
}

// Desconto sugere o desconto por antecipação de pagar a conta na data (vazio: hoje, em Brasília) o valor informado (vazio: o saldo).
// Serve ao diálogo de baixa e ao MCP. Conta a pagar e a receber têm a mesma regra.
func (s *Service) Desconto(ctx context.Context, id uuid.UUID, data, valor string) (DescontoAntecipacao, error) {
	var out DescontoAntecipacao
	if err := perms.Require(ctx, "financeiro.pagar.ver|financeiro.receber.ver"); err != nil {
		return out, err
	}
	f := apperr.Fields{}
	dia := dataOuHoje(f, s.hoje(), "data", data)
	var base decimal.Decimal
	if strings.TrimSpace(valor) != "" {
		base = num.Moeda(f, "valor", valor)
	}
	if err := f.Err(); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var tipo string
		var loja uuid.UUID
		var venc time.Time
		var pct *decimal.Decimal
		var ate *time.Time
		var saldo decimal.Decimal
		var cancelado *time.Time
		err := tx.QueryRow(ctx, `SELECT tipo, loja_id, vencimento, desconto_antecip_pct, desconto_antecip_ate, greatest(valor + juros - desconto - valor_pago, 0), cancelado_em
			FROM lancamentos WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&tipo, &loja, &venc, &pct, &ate, &saldo, &cancelado)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Lançamento")
		}
		if err != nil {
			return err
		}
		if err := perms.Require(ctx, "financeiro."+tipo+".ver"); err != nil {
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		out = sugerir(venc, pct, ate, saldo, cancelado != nil, base, dia)
		return nil
	})
	return out, err
}

// sugerir é a conta pura da sugestão (testada sem banco).
func sugerir(venc time.Time, pct *decimal.Decimal, ate *time.Time, saldo decimal.Decimal, cancelada bool, base decimal.Decimal, pago time.Time) DescontoAntecipacao {
	if base.Sign() <= 0 {
		base = saldo
	}
	out := DescontoAntecipacao{Vencimento: venc.Format(time.DateOnly), Data: pago.Format(time.DateOnly), Base: num.S2(base),
		Percentual: "0.00", Desconto: "0.00", ValorAPagar: num.S2(base)}
	switch {
	case cancelada || saldo.Sign() <= 0:
		out.Motivo = "A conta não tem saldo em aberto."
		return out
	case pct == nil || ate == nil || !pct.IsPositive():
		out.Motivo = "Esta conta não tem desconto por antecipação."
		return out
	}
	limite := Janela(*ate, venc)
	out.Percentual, out.Ate = num.S2(*pct), limite.Format(time.DateOnly)
	if br.DiaCivil(pago).After(limite) {
		out.Motivo = "O prazo do desconto por antecipação terminou em " + br.DataBRDe(limite) + "."
		return out
	}
	d := DescontoDe(base, *pct, limite, pago)
	if !d.IsPositive() {
		out.Motivo = "O desconto daria menos de um centavo."
		return out
	}
	out.Aplicavel = true
	out.Desconto, out.ValorAPagar = num.S2(d), num.S2(base.Sub(d))
	out.DiasRestantes = int(limite.Sub(br.DiaCivil(pago)).Hours() / 24)
	return out
}
