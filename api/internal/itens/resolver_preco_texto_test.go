package itens

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
)

// TEST-108: ParseResolverPreco lê os textos que a API e o MCP mandam para o preço; margemPct é o texto que o reajuste mostra
// (acréscimo sobre o custo: preço ÷ custo − 1, e não lucro ÷ preço).

func camposDoErro(t *testing.T, err error) map[string]string {
	t.Helper()
	var e *apperr.Error
	if !errors.As(err, &e) || e.Kind != apperr.KindInvalid {
		t.Fatalf("erro = %v, queria entrada inválida", err)
	}
	return e.Fields
}

func TestParseResolverPrecoIdDoItem(t *testing.T) {
	id := uuid.New()
	got, err := ParseResolverPreco(" "+id.String()+" ", "", "", "", "", "")
	if err != nil || got.ItemID != id {
		t.Fatalf("id válido: %v (erro %v)", got.ItemID, err)
	}
	for _, ruim := range []string{"", "   ", "abc", id.String() + "x"} {
		got, err := ParseResolverPreco(ruim, "", "", "", "", "")
		f := camposDoErro(t, err)
		if f["item_id"] != "Informe o item." || len(f) != 1 || got.ItemID != uuid.Nil {
			t.Errorf("item %q: campos %v id %v, queria só item_id «Informe o item.»", ruim, f, got.ItemID)
		}
	}
}

func TestParseResolverPrecoIdsOpcionais(t *testing.T) {
	item, cli, tab, loja := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	// Em branco: ficam nulos, sem erro.
	got, err := ParseResolverPreco(item.String(), "", "", "  ", "", "")
	if err != nil || got.ClienteID != nil || got.TabelaID != nil || got.LojaID != nil {
		t.Fatalf("em branco: %+v (erro %v), queria os três nulos", got, err)
	}
	// Informados: viram ponteiros com o id.
	got, err = ParseResolverPreco(item.String(), cli.String(), "", " "+tab.String(), loja.String(), "")
	if err != nil || got.ClienteID == nil || *got.ClienteID != cli || got.TabelaID == nil || *got.TabelaID != tab || got.LojaID == nil || *got.LojaID != loja {
		t.Fatalf("informados: %+v (erro %v)", got, err)
	}
	// Inválidos: cada um é um campo de erro, e o ponteiro fica nulo.
	got, err = ParseResolverPreco(item.String(), "x", "", "y", "z", "")
	f := camposDoErro(t, err)
	for _, c := range []string{"cliente_id", "tabela_id", "loja_id"} {
		if f[c] != "Id inválido." {
			t.Errorf("campo %s = %q, queria «Id inválido.»", c, f[c])
		}
	}
	if len(f) != 3 || got.ClienteID != nil || got.TabelaID != nil || got.LojaID != nil {
		t.Errorf("campos %v e ponteiros %+v, queria três erros e nenhum id", f, got)
	}
	// Só um inválido: os outros válidos seguem lidos.
	got, err = ParseResolverPreco(item.String(), cli.String(), "", "y", loja.String(), "")
	f = camposDoErro(t, err)
	if len(f) != 1 || f["tabela_id"] == "" || got.ClienteID == nil || got.LojaID == nil {
		t.Errorf("um inválido: campos %v cliente %v loja %v", f, got.ClienteID, got.LojaID)
	}
}

func TestParseResolverPrecoQuantidade(t *testing.T) {
	item := uuid.New().String()
	ok := []struct{ txt, quer string }{
		{"", "1"}, // vazia vale 1
		{"   ", "1"},
		{"3", "3"},
		{" 12 ", "12"},
		{"0.5", "0.5"},
	}
	for _, c := range ok {
		got, err := ParseResolverPreco(item, "", c.txt, "", "", "")
		if err != nil || !got.Quantidade.Equal(decimal.RequireFromString(c.quer)) {
			t.Errorf("quantidade %q: %s (erro %v), queria %s", c.txt, got.Quantidade, err, c.quer)
		}
	}
	for _, ruim := range []string{"0", "-1", "abc"} {
		_, err := ParseResolverPreco(item, "", ruim, "", "", "")
		f := camposDoErro(t, err)
		if f["quantidade"] == "" || len(f) != 1 {
			t.Errorf("quantidade %q: campos %v, queria só quantidade com erro", ruim, f)
		}
	}
	// Zero e negativa recebem a mensagem de «maior que zero».
	for _, ruim := range []string{"0", "-1"} {
		_, err := ParseResolverPreco(item, "", ruim, "", "", "")
		if got := camposDoErro(t, err)["quantidade"]; got != "Informe uma quantidade maior que zero." {
			t.Errorf("quantidade %q: mensagem %q", ruim, got)
		}
	}
}

// «1,5» (vírgula decimal) vale 1,5: é como o DecimalOperacional lê a quantidade das linhas em todo o sistema.
func TestParseResolverPrecoQuantidadeComVirgula(t *testing.T) {
	got, err := ParseResolverPreco(uuid.New().String(), "", "1,5", "", "", "")
	if err != nil || !got.Quantidade.Equal(decimal.RequireFromString("1.5")) {
		t.Fatalf("quantidade «1,5»: %s (erro %v), queria 1.5", got.Quantidade, err)
	}
}

func TestParseResolverPrecoDataEErrosJuntos(t *testing.T) {
	item := uuid.New()
	got, err := ParseResolverPreco(item.String(), "", "", "", "", "  2026-12-31 ")
	if err != nil || got.Data != "2026-12-31" || !got.Quantidade.Equal(decimal.NewFromInt(1)) {
		t.Fatalf("data: %q quantidade %s (erro %v), queria 2026-12-31 e 1", got.Data, got.Quantidade, err)
	}
	// A data não é conferida aqui (quem resolve confere): vazia fica vazia (= hoje em Brasília).
	got, _ = ParseResolverPreco(item.String(), "", "", "", "", "")
	if got.Data != "" {
		t.Errorf("data vazia = %q, queria vazia", got.Data)
	}
	// Vários campos ruins: todos aparecem juntos.
	_, err = ParseResolverPreco("", "x", "0", "y", "z", "")
	f := camposDoErro(t, err)
	if len(f) != 5 {
		t.Errorf("campos %v, queria item_id, cliente_id, tabela_id, loja_id e quantidade", f)
	}
}

func TestMargemPctDoReajuste(t *testing.T) {
	r := decimal.RequireFromString
	casos := []struct {
		nome         string
		preco, custo string
		quer         string
	}{
		{"preço 50% acima do custo", "15", "10", "50.00"},
		{"preço igual ao custo", "10", "10", "0.00"},
		{"custo maior que o preço", "8", "10", "-20.00"},
		{"preço zero", "0", "10", "-100.00"},
		{"custo zero: sem margem", "10", "0", ""},
		{"custo negativo: sem margem", "10", "-1", ""},
		{"arredonda em duas casas", "10", "3", "233.33"},
		{"meio centavo sobe", "10.0005", "10", "0.01"},
	}
	for _, c := range casos {
		if got := margemPct(r(c.preco), r(c.custo)); got != c.quer {
			t.Errorf("%s: margemPct(%s, %s) = %q, queria %q", c.nome, c.preco, c.custo, got, c.quer)
		}
	}
}
