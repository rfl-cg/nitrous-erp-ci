package getnet

import (
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/adquirentes"
)

// TEST-109: juntarLiquidacao guarda uma liquidação por «grupo|número». O mesmo RV repetido no arquivo só passa se a data e o pagamento
// forem os mesmos; senão o arquivo é recusado (a parcela não pode ser paga duas vezes em datas diferentes).

func TestJuntarLiquidacaoGrupoEParcela(t *testing.T) {
	d1 := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)
	d2 := d1.AddDate(0, 0, 1)
	base := adquirentes.Liquidacao{Grupo: "RV1", Numero: 1, Data: d1, PagamentoChave: "P1"}

	m := map[string]adquirentes.Liquidacao{}
	if err := adquirentes.JuntarLiquidacao(m, base, "Getnet"); err != nil || len(m) != 1 {
		t.Fatalf("primeira liquidação deveria entrar: %v %+v", err, m)
	}
	// Mesmo grupo e número, mesma data e mesmo pagamento: repetição idempotente; fica a primeira.
	repetida := base
	repetida.Antecipada = true
	if err := adquirentes.JuntarLiquidacao(m, repetida, "Getnet"); err != nil || len(m) != 1 || m["RV1|1"].Antecipada {
		t.Fatalf("repetição igual deveria passar sem trocar a primeira: %v %+v", err, m)
	}
	// Mesmo grupo e número, data diferente ou pagamento diferente: recusa, e o que já estava no mapa não muda.
	for nome, lq := range map[string]adquirentes.Liquidacao{
		"data diferente":      {Grupo: "RV1", Numero: 1, Data: d2, PagamentoChave: "P1"},
		"pagamento diferente": {Grupo: "RV1", Numero: 1, Data: d1, PagamentoChave: "P2"},
		"data zero":           {Grupo: "RV1", Numero: 1, PagamentoChave: "P1"},
	} {
		err := adquirentes.JuntarLiquidacao(m, lq, "Getnet")
		if err == nil || !strings.Contains(err.Error(), "Getnet") || !strings.Contains(err.Error(), "duas vezes") {
			t.Errorf("%s: deveria recusar: %v", nome, err)
		}
		if got := m["RV1|1"]; !got.Data.Equal(d1) || got.PagamentoChave != "P1" {
			t.Errorf("%s: a primeira foi trocada: %+v", nome, got)
		}
	}
	// Grupo diferente ou número diferente são parcelas diferentes: entram lado a lado.
	for _, lq := range []adquirentes.Liquidacao{
		{Grupo: "RV2", Numero: 1, Data: d2, PagamentoChave: "P9"},
		{Grupo: "RV1", Numero: 2, Data: d2, PagamentoChave: "P9"},
	} {
		if err := adquirentes.JuntarLiquidacao(m, lq, "Getnet"); err != nil {
			t.Errorf("%+v deveria entrar: %v", lq, err)
		}
	}
	if len(m) != 3 {
		t.Fatalf("esperava 3 liquidações, há %d: %+v", len(m), m)
	}
	if chaveLiquidacao(m, "RV2", 1) != "P9" || chaveLiquidacao(m, "RV1", 2) != "P9" || chaveLiquidacao(m, "RV1", 1) != "P1" || chaveLiquidacao(m, "RV3", 1) != "" {
		t.Errorf("chaveLiquidacao não bate com o mapa: %+v", m)
	}
}
