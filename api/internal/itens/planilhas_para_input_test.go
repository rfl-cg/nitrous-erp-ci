package itens

// TEST-127: paraInput decide o que é gravado numa importação de produtos e serviços. Sem banco: o contexto é montado à mão.

import (
	"reflect"
	"slices"
	"testing"

	"github.com/google/uuid"
)

// paraInputDe monta o mapeamento «coluna = campo» (o nome da coluna é o próprio campo) e roda paraInput.
func paraInputDe(c contextoItens, tipo Tipo, celulas [][2]string) (linhaItem, []string) {
	var colunas, row []string
	mapa := map[string]string{}
	for _, par := range celulas {
		colunas = append(colunas, par[0])
		mapa[par[0]] = par[0]
		row = append(row, par[1])
	}
	return c.paraInput(tipo, colunas, mapa, row)
}

var (
	idTabela = uuid.UUID{15: 1}
	idLojaA  = uuid.UUID{15: 2}
	idLojaB  = uuid.UUID{15: 3}
	idUN     = uuid.UUID{15: 4}
	idCX     = uuid.UUID{15: 5}
	idGrupo  = uuid.UUID{15: 6}
)

func contextoDeTeste() contextoItens {
	return contextoItens{
		padrao:   &idTabela,
		lojas:    []uuid.UUID{idLojaA, idLojaB},
		unidades: map[string]uuid.UUID{"UN": idUN, "CX": idCX},
		unPadrao: &idUN,
		grupos:   map[string]uuid.UUID{"bebidas frias": idGrupo},
	}
}

func TestParaInputProdutoCompleto(t *testing.T) {
	origem, preco := 2, "1234.56"
	quer := ItemInput{
		Nome: "Suco de teste", Codigo: "A-1", CodigoBarras: "7890000000017", Custo: "1000.50", ComissaoPct: "2.5", Descricao: "caixa",
		NCM: "22021000", CEST: "0300100", PesoBruto: "1.250", Origem: &origem, UnidadeID: &idCX, GrupoID: &idGrupo,
		Precos: []PrecoInput{{TabelaID: idTabela, Valor: &preco}},
		// o estoque da planilha entra só na primeira loja; nas demais o item só fica disponível
		Lojas: []EstoqueLoja{{LojaID: idLojaA, Atual: "12", Minimo: "3.5"}, {LojaID: idLojaB}},
	}
	li, erros := paraInputDe(contextoDeTeste(), Produto, [][2]string{
		{"nome", "  Suco de teste "}, {"codigo", "A-1"}, {"codigo_barras", "7890000000017"}, {"custo", "R$ 1.000,50"}, {"comissao", "2,5"},
		{"descricao", "caixa"}, {"ncm", "22021000"}, {"cest", "0300100"}, {"peso_bruto", "1,250"}, {"origem", "2 - Estrangeira"},
		{"unidade", "cx"}, {"grupo", " BEBIDAS  Frias "}, {"valor_venda", "R$ 1.234,56"}, {"estoque", "12"}, {"estoque_minimo", "3,5"},
	})
	if len(erros) != 0 || li.grupo != "" {
		t.Fatalf("erros=%v grupo=%q", erros, li.grupo)
	}
	if !reflect.DeepEqual(li.in, quer) {
		t.Fatalf("entrada:\ngot  %+v\nquer %+v", li.in, quer)
	}
}

func TestParaInputServico(t *testing.T) {
	li, erros := paraInputDe(contextoDeTeste(), Servico, [][2]string{
		{"nome", "Instalação de teste"}, {"valor_venda", "80,00"}, {"estoque", "9"}, {"estoque_minimo", "1"},
	})
	quer := ItemInput{Nome: "Instalação de teste", ValorVenda: "80.00", Lojas: []EstoqueLoja{{LojaID: idLojaA}, {LojaID: idLojaB}}}
	if len(erros) != 0 || !reflect.DeepEqual(li.in, quer) {
		t.Fatalf("erros=%v\ngot  %+v\nquer %+v", erros, li.in, quer)
	}
}

// Coluna sem mapeamento, mapeada como «ignorar» ou além do fim da linha não preenche nada.
func TestParaInputColunasFaltandoOuIgnoradas(t *testing.T) {
	colunas := []string{"Nome", "Custo", "Solta", "Ignorada", "Preço"}
	mapa := map[string]string{"Nome": "nome", "Custo": "custo", "Ignorada": "", "Preço": "valor_venda"}
	c := contextoDeTeste()
	c.lojas = nil
	li, erros := c.paraInput(Produto, colunas, mapa, []string{"Item curto", "", "x", "y"}) // a linha acaba antes de «Preço»
	quer := ItemInput{Nome: "Item curto", UnidadeID: &idUN}
	if len(erros) != 0 || !reflect.DeepEqual(li.in, quer) {
		t.Fatalf("erros=%v\ngot  %+v\nquer %+v", erros, li.in, quer)
	}
}

func TestParaInputSemTabelaPadraoNaoCriaPreco(t *testing.T) {
	c := contextoDeTeste()
	c.padrao = nil
	li, erros := paraInputDe(c, Produto, [][2]string{{"nome", "x"}, {"valor_venda", "10,00"}})
	if len(erros) != 0 || li.in.Precos != nil || li.in.ValorVenda != "" {
		t.Fatalf("erros=%v precos=%v valor=%q", erros, li.in.Precos, li.in.ValorVenda)
	}
}

func TestParaInputOrigemEUnidade(t *testing.T) {
	const erroOrigem = "Origem deve ser um número de 0 a 8."
	casos := []struct {
		origem, unidade string
		querOrigem      int // -1: não preenche
		querErros       []string
	}{
		{"", "", -1, nil},
		{"0", "UN", 0, nil},
		{"8", "un", 8, nil},
		{"9", "", -1, []string{erroOrigem}},
		{"-1", "", -1, []string{erroOrigem}},
		{"nacional", "", -1, []string{erroOrigem}},
		{"", "fardo", -1, []string{"Unidade FARDO não cadastrada."}},
		{"x", "fardo", -1, []string{erroOrigem, "Unidade FARDO não cadastrada."}},
	}
	for _, c := range casos {
		li, erros := paraInputDe(contextoDeTeste(), Produto, [][2]string{{"nome", "x"}, {"origem", c.origem}, {"unidade", c.unidade}})
		if !slices.Equal(erros, c.querErros) {
			t.Errorf("origem %q unidade %q: erros = %v, queria %v", c.origem, c.unidade, erros, c.querErros)
		}
		got := -1
		if li.in.Origem != nil {
			got = *li.in.Origem
		}
		if got != c.querOrigem {
			t.Errorf("origem %q: gravou %d, queria %d", c.origem, got, c.querOrigem)
		}
	}
}

func TestParaInputLixoFicaParaOCadastroRecusar(t *testing.T) {
	li, erros := paraInputDe(contextoDeTeste(), Produto, [][2]string{{"nome", ""}, {"custo", "1.2,3"}, {"valor_venda", "abc"}, {"grupo", "Novidades"}})
	if len(erros) != 0 || li.in.Nome != "" || li.in.Custo != "1.2,3" || li.in.GrupoID != nil || li.grupo != "Novidades" {
		t.Fatalf("erros=%v nome=%q custo=%q grupo=%q", erros, li.in.Nome, li.in.Custo, li.grupo)
	}
	if len(li.in.Precos) != 1 || *li.in.Precos[0].Valor != "abc" {
		t.Fatalf("precos=%v", li.in.Precos)
	}
}

// A origem é um código de 0 a 8, sozinho ou com a descrição: o que não for é recusado, nunca cortado no primeiro dígito (ROB-142).
func TestParaInputOrigemNaoCortaONumero(t *testing.T) {
	for origem, quer := range map[string]int{"2": 2, "2 - Estrangeira": 2, "2-Estrangeira": 2, "2: x": 2, "2) x": 2, "2 Estrangeira": 2, " 8 ": 8} {
		li, erros := paraInputDe(contextoDeTeste(), Produto, [][2]string{{"nome", "x"}, {"origem", origem}})
		if len(erros) != 0 || li.in.Origem == nil || *li.in.Origem != quer {
			t.Errorf("origem %q: erros=%v origem=%v, queria %d", origem, erros, li.in.Origem, quer)
		}
	}
	for _, origem := range []string{"10", "80", "1,5", "1.5", "12 - x", "2 3", "2Estrangeira"} {
		li, erros := paraInputDe(contextoDeTeste(), Produto, [][2]string{{"nome", "x"}, {"origem", origem}})
		if !slices.Equal(erros, []string{"Origem deve ser um número de 0 a 8."}) || li.in.Origem != nil {
			t.Errorf("origem %q: erros=%v origem=%v", origem, erros, li.in.Origem)
		}
	}
}

// ROB-142: o número da planilha de produtos segue a mesma regra da migração: «1.500» é 1500; «1.5» e «1500.00» ficam decimais.
func TestParaInputNumerosDaPlanilha(t *testing.T) {
	for celula, quer := range map[string]string{"1.500": "1500", "1.5": "1.5", "1500.00": "1500.00", "1.500,50": "1500.50", "0.750": "0.750"} {
		li, _ := paraInputDe(contextoDeTeste(), Produto, [][2]string{{"nome", "x"}, {"custo", celula}, {"estoque", celula}})
		if li.in.Custo != quer || li.in.Lojas[0].Atual != quer {
			t.Errorf("%q: custo=%q estoque=%q, queria %q", celula, li.in.Custo, li.in.Lojas[0].Atual, quer)
		}
	}
}
