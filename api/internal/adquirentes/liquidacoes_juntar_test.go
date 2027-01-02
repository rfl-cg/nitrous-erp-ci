package adquirentes

import (
	"testing"
	"time"
)

// DUP-251: JuntarLiquidacao (antes juntarLiquidacao em getnet e rede, idênticas): o texto da recusa é o de antes, com o nome da adquirente.
func TestJuntarLiquidacaoTextoPorAdquirente(t *testing.T) {
	d1 := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)
	for nome, esperado := range map[string]string{
		"Getnet": "o extrato da Getnet traz a mesma parcela de um RV paga duas vezes com datas diferentes",
		"Rede":   "o extrato da Rede traz a mesma parcela de um RV paga duas vezes com datas diferentes",
	} {
		m := map[string]Liquidacao{}
		base := Liquidacao{Grupo: "RV1", Numero: 1, Data: d1, PagamentoChave: "P1"}
		if err := JuntarLiquidacao(m, base, nome); err != nil {
			t.Fatal(err)
		}
		outra := base
		outra.PagamentoChave = "P2"
		if err := JuntarLiquidacao(m, outra, nome); err == nil || err.Error() != esperado {
			t.Errorf("%s: erro %v; esperava %q", nome, err, esperado)
		}
		if m["RV1|1"].PagamentoChave != "P1" {
			t.Errorf("%s: o que já estava no mapa mudou: %+v", nome, m)
		}
	}
}
