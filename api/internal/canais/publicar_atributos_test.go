package canais

// TEST-125: conferência dos atributos da publicação contra o que a categoria declara. Sem banco e sem rede.

import (
	"reflect"
	"strings"
	"testing"

	"nitrous/api/internal/canais/conector"
)

func TestValidarAtributosDaCategoria(t *testing.T) {
	cores := []conector.OpcaoAtributo{{ID: "1", Nome: "Azul"}, {ID: "2", Nome: "Verde"}}
	defs := []conector.AtributoCanal{
		{ID: "COR", Tipo: conector.AtribLista, Opcoes: cores},
		{ID: "NOVO", Tipo: conector.AtribBooleano, Opcoes: []conector.OpcaoAtributo{{ID: "s"}, {ID: "n"}}},
		{ID: "VOLTAGEM", Tipo: conector.AtribNumero},
		{ID: "PESO", Tipo: conector.AtribNumeroUnidade, Unidades: []string{"g", "kg"}},
		{ID: "MARCA", Tipo: conector.AtribTexto, TamanhoMax: 5},
		{ID: "LINHA", Tipo: conector.AtribTexto},
	}
	in := func(a ...AtributoValorIn) []AtributoValorIn { return a }
	for _, c := range []struct {
		nome   string
		pedido []AtributoValorIn
		saida  []AtributoValorIn
		campos map[string]string
	}{
		{"nada preenchido", nil, nil, map[string]string{}},
		{"valor só de espaços é ignorado, até de atributo desconhecido", in(AtributoValorIn{ID: "MARCA", Valor: "  "}, AtributoValorIn{ID: "XPTO", Unidade: "g"}), nil, map[string]string{}},
		{"desconhecido não segue", in(AtributoValorIn{ID: "XPTO", Valor: "a"}), nil,
			map[string]string{"atributos.XPTO": "Este atributo não existe na categoria escolhida."}},
		{"repetido fica só o primeiro", in(AtributoValorIn{ID: "LINHA", Valor: "a"}, AtributoValorIn{ID: " LINHA ", Valor: "b"}),
			in(AtributoValorIn{ID: "LINHA", Valor: "a"}), map[string]string{"atributos.LINHA": "Atributo repetido."}},
		{"lista leva só o código da opção", in(AtributoValorIn{ID: "COR", ValorID: " 2 ", Valor: "Verde", Unidade: "x"}),
			in(AtributoValorIn{ID: "COR", ValorID: "2"}), map[string]string{}},
		{"lista sem opção escolhida", in(AtributoValorIn{ID: "COR", Valor: "Azul"}), in(AtributoValorIn{ID: "COR"}),
			map[string]string{"atributos.COR": "Escolha uma das opções."}},
		{"booleano com opção inválida", in(AtributoValorIn{ID: "NOVO", ValorID: "talvez"}), in(AtributoValorIn{ID: "NOVO", ValorID: "talvez"}),
			map[string]string{"atributos.NOVO": "Escolha uma das opções."}},
		{"número com vírgula vira ponto e perde a unidade", in(AtributoValorIn{ID: "VOLTAGEM", Valor: " 12,50 ", Unidade: "V", ValorID: "9"}),
			in(AtributoValorIn{ID: "VOLTAGEM", Valor: "12.50"}), map[string]string{}},
		{"número inválido", in(AtributoValorIn{ID: "VOLTAGEM", Valor: "doze"}), in(AtributoValorIn{ID: "VOLTAGEM", Valor: "doze"}),
			map[string]string{"atributos.VOLTAGEM": "Informe um número."}},
		{"número só com código de opção", in(AtributoValorIn{ID: "VOLTAGEM", ValorID: "-1"}), in(AtributoValorIn{ID: "VOLTAGEM"}),
			map[string]string{"atributos.VOLTAGEM": "Informe um número."}},
		{"número com unidade da lista", in(AtributoValorIn{ID: "PESO", Valor: "0,5", Unidade: "kg"}),
			in(AtributoValorIn{ID: "PESO", Valor: "0.5", Unidade: "kg"}), map[string]string{}},
		{"unidade de fora", in(AtributoValorIn{ID: "PESO", Valor: "2", Unidade: "lb"}), in(AtributoValorIn{ID: "PESO", Valor: "2", Unidade: "lb"}),
			map[string]string{"atributos.PESO": "Escolha a unidade."}},
		{"sem unidade", in(AtributoValorIn{ID: "PESO", Valor: "2"}), in(AtributoValorIn{ID: "PESO", Valor: "2"}),
			map[string]string{"atributos.PESO": "Escolha a unidade."}},
		{"texto no teto conta letras, não bytes", in(AtributoValorIn{ID: "MARCA", Valor: "ççççç", ValorID: "x", Unidade: "y"}),
			in(AtributoValorIn{ID: "MARCA", Valor: "ççççç"}), map[string]string{}},
		{"texto acima do teto", in(AtributoValorIn{ID: "MARCA", Valor: "çççççç"}), in(AtributoValorIn{ID: "MARCA", Valor: "çççççç"}),
			map[string]string{"atributos.MARCA": "Use até 5 caracteres."}},
		{"sem teto", in(AtributoValorIn{ID: "LINHA", Valor: strings.Repeat("a", 500)}), in(AtributoValorIn{ID: "LINHA", Valor: strings.Repeat("a", 500)}), map[string]string{}},
	} {
		p := &pubPronta{Campos: map[string]string{}, Pedido: pedidoPub{Atributos: c.pedido}}
		(&Service{}).validarAtributos(p, defs)
		if !reflect.DeepEqual(p.Campos, c.campos) {
			t.Errorf("%s: campos %v, quer %v", c.nome, p.Campos, c.campos)
		}
		if !reflect.DeepEqual(p.Pedido.Atributos, c.saida) {
			t.Errorf("%s: saída %+v, quer %+v", c.nome, p.Pedido.Atributos, c.saida)
		}
	}
}

func TestValidarAtributosObrigatorios(t *testing.T) {
	defs := []conector.AtributoCanal{
		{ID: "MARCA", Tipo: conector.AtribTexto, Obrigatorio: true},
		{ID: "COR", Tipo: conector.AtribLista, Obrigatorio: true, Opcoes: []conector.OpcaoAtributo{{ID: "1"}}},
		{ID: "LINHA", Tipo: conector.AtribTexto},
	}
	p := &pubPronta{Campos: map[string]string{}, Pedido: pedidoPub{Atributos: []AtributoValorIn{{ID: "MARCA", Valor: "   "}}}}
	(&Service{}).validarAtributos(p, defs)
	quer := map[string]string{"atributos.MARCA": "Obrigatório nesta categoria.", "atributos.COR": "Obrigatório nesta categoria."}
	if !reflect.DeepEqual(p.Campos, quer) {
		t.Errorf("vazio e ausente faltam, o opcional não: %v", p.Campos)
	}
	p = &pubPronta{Campos: map[string]string{}, Pedido: pedidoPub{Atributos: []AtributoValorIn{{ID: "MARCA", Valor: "Acme"}, {ID: "COR", ValorID: "7"}}}}
	(&Service{}).validarAtributos(p, defs)
	if !reflect.DeepEqual(p.Campos, map[string]string{"atributos.COR": "Escolha uma das opções."}) {
		t.Errorf("o obrigatório preenchido errado mostra o erro do valor, não «obrigatório»: %v", p.Campos)
	}
}
