package financeiro

import (
	"fmt"
	"strings"
	"testing"

	"nitrous/api/internal/platform/apperr"
)

// ROB-78: os filtros de id e os quatro limites de data do boleto percorriam `map` (ordem sorteada a cada chamada). Com todos ao mesmo
// tempo, o texto do WHERE e os argumentos agora são sempre os da ordem do código: lançamento, pessoa, forma, conta; depois vencimento de,
// vencimento até, competência de, competência até.
func TestCondicoesBoletoOrdemFixa(t *testing.T) {
	fl := FiltroBoletos{
		LancamentoID: douradoIDA.String(), PessoaID: douradoIDB.String(), FormaPagamentoID: douradoIDA.String(), ContaBancariaID: douradoIDB.String(),
		De: "2026-01-01", Ate: "2026-01-31", CompetenciaDe: "2026-02-01", CompetenciaAte: "2026-02-28",
	}
	var primeiro string
	for i := 0; i < 100; i++ {
		w, a := condicoesBoleto(fl, apperr.Fields{}, true, nil, false)
		got := strings.Join(w, " AND ") + fmt.Sprint(a)
		if i == 0 {
			primeiro = got
			for _, parte := range []string{"b.lancamento_id = $1", "l.pessoa_id = $2", "b.forma_pagamento_id = $3", "b.conta_bancaria_id = $4",
				"b.vencimento >= $5", "b.vencimento <= $6", "l.competencia >= $7", "l.competencia <= $8"} {
				if !strings.Contains(got, parte) {
					t.Fatalf("falta %q em %q", parte, got)
				}
			}
			continue
		}
		if got != primeiro {
			t.Fatalf("chamada %d mudou: %q != %q", i, got, primeiro)
		}
	}
}

func TestCondicoesChequeOrdemFixa(t *testing.T) {
	fl := FiltroCheques{ClienteID: douradoIDA.String(), Lancamento: douradoIDB.String()}
	var primeiro string
	for i := 0; i < 100; i++ {
		w, a := condicoesCheque(fl, apperr.Fields{}, false, nil, false)
		got := strings.Join(w, " AND ") + fmt.Sprint(a)
		if i == 0 {
			primeiro = got
			if !strings.Contains(got, "c.cliente_id = $1 AND c.lancamento_id = $2") {
				t.Fatalf("ordem inesperada: %q", got)
			}
			continue
		}
		if got != primeiro {
			t.Fatalf("chamada %d mudou: %q != %q", i, got, primeiro)
		}
	}
}
