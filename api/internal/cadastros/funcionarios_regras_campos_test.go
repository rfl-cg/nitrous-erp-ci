package cadastros

import (
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/audit"
)

// TEST-122: camposRegras monta o antes/depois da auditoria das regras de venda de um funcionário. Tudo vira texto estável: sem
// regra, o texto é vazio; as listas saem ordenadas (a ordem em que o usuário marcou não vira «mudança»).
func TestCamposRegras(t *testing.T) {
	pedMin, maxP := "150.00", 6
	f1 := uuid.MustParse("00000000-0000-0000-0000-000000000002")
	f2 := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	t1 := uuid.MustParse("00000000-0000-0000-0000-0000000000aa")

	vazio := camposRegras(RegrasVenda{})
	if len(vazio) != 5 || vazio["pedido_minimo"] != "" || vazio["preco_travado"] != "false" || vazio["max_parcelas"] != "" || vazio["regra_formas"] != "" || vazio["regra_tabelas"] != "" {
		t.Errorf("sem regras: %#v", vazio)
	}

	cheio := camposRegras(RegrasVenda{PedidoMinimo: &pedMin, PrecoTravado: true, MaxParcelas: &maxP, Formas: []uuid.UUID{f1, f2}, Tabelas: []uuid.UUID{t1}})
	esperado := map[string]any{
		"pedido_minimo": "150.00", "preco_travado": "true", "max_parcelas": "6",
		"regra_formas": f2.String() + "," + f1.String(), "regra_tabelas": t1.String(),
	}
	for k, v := range esperado {
		if cheio[k] != v {
			t.Errorf("%s = %q, esperava %q", k, cheio[k], v)
		}
	}

	// A ordem das formas não muda o texto; o teto de desconto (só leitura) não entra.
	inv := camposRegras(RegrasVenda{Formas: []uuid.UUID{f2, f1}})
	if inv["regra_formas"] != esperado["regra_formas"] {
		t.Errorf("a ordem das formas não pode mudar o texto: %q", inv["regra_formas"])
	}
	teto := "10"
	if _, ok := camposRegras(RegrasVenda{DescontoMaxPct: &teto})["desconto_max_pct"]; ok {
		t.Errorf("o teto de desconto é só leitura e não é campo desta auditoria")
	}

	// Toda chave tem que ser rastreada na entidade «funcionario»; senão a mudança nunca chega ao histórico.
	for k := range cheio {
		if !audit.Rastreado("funcionario", k) {
			t.Errorf("campo %q não está em audit.rastreados de funcionario", k)
		}
	}
	// E a mudança aparece só nos campos que mudaram.
	m := audit.Mudancas("funcionario", vazio, cheio)
	if len(m) != 5 {
		t.Errorf("de sem regras para todas: %d mudanças, esperava 5: %v", len(m), m)
	}
	if m := audit.Mudancas("funcionario", cheio, inv); len(m) != 4 { // pedido_minimo, preco_travado, max_parcelas e tabelas mudam; formas não
		t.Errorf("mudanças = %v, esperava 4 campos (as formas não mudam)", m)
	}
}
