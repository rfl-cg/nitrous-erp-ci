package entregas

import (
	"testing"

	"github.com/google/uuid"
)

// DUP-207: a lista lê quantidade e separado (colunas numeric em texto) com num.DecOuZero; vazio ou lixo conta como zero, como antes.
func TestMontarListaSeparacaoSomaOsTextosDeQuantidade(t *testing.T) {
	item := uuid.New()
	linha := func(q, sep string) SeparacaoItemEntrega {
		return SeparacaoItemEntrega{ID: uuid.New(), ItemID: item, Nome: "Parafuso", Unidade: "UN", Quantidade: q, Separado: sep}
	}
	c := CargaEntrega{Paradas: []ParadaEntrega{
		{ID: uuid.New(), Ordem: 1, Status: "pendente", Itens: []SeparacaoItemEntrega{linha("2.500", "2.500")}},
		{ID: uuid.New(), Ordem: 2, Status: "pendente", Itens: []SeparacaoItemEntrega{linha("1.250", "")}},
		{ID: uuid.New(), Ordem: 3, Status: ParadaEntregue, Itens: []SeparacaoItemEntrega{linha("1.000", "abc")}},
		{ID: uuid.New(), Ordem: 4, Status: ParadaNaoEntregue, Itens: []SeparacaoItemEntrega{linha("9.000", "0")}},
	}}
	out := montarListaSeparacao(c)
	if len(out.Produtos) != 1 || out.Produtos[0].Quantidade != "3.750" || out.Produtos[0].Separado != "2.500" {
		t.Fatalf("totais: %+v", out.Produtos)
	}
	if out.Completa || out.Produtos[0].Completo {
		t.Fatalf("falta separar a parada 2: completa=%v produto=%v", out.Completa, out.Produtos[0].Completo)
	}
	if len(out.Paradas) != 2 || !out.Paradas[1].Completo || out.Paradas[0].Completo {
		t.Fatalf("paradas (ordem inversa): %+v", out.Paradas)
	}
	if len(out.Entregues) != 1 || out.Entregues[0].Completo {
		t.Fatalf("entregue com separado ilegível conta zero: %+v", out.Entregues)
	}
}
