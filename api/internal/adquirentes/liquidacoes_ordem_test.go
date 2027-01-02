package adquirentes

import "testing"

// DUP-249: OrdenarLiquidacoes (antes ordenarLiquidacoes em getnet e rede, idênticas): por grupo e, dentro dele, por número.
func TestOrdenarLiquidacoes(t *testing.T) {
	ls := []Liquidacao{{Grupo: "b", Numero: 1}, {Grupo: "a", Numero: 3}, {Grupo: "a", Numero: 2}, {Grupo: "b", Numero: 0}}
	OrdenarLiquidacoes(ls)
	want := []Liquidacao{{Grupo: "a", Numero: 2}, {Grupo: "a", Numero: 3}, {Grupo: "b", Numero: 0}, {Grupo: "b", Numero: 1}}
	for i := range want {
		if ls[i].Grupo != want[i].Grupo || ls[i].Numero != want[i].Numero {
			t.Fatalf("posição %d: %s/%d; esperava %s/%d", i, ls[i].Grupo, ls[i].Numero, want[i].Grupo, want[i].Numero)
		}
	}
	OrdenarLiquidacoes(nil) // sem pânico
}
