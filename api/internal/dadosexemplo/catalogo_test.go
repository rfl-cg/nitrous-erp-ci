package dadosexemplo

import (
	"strconv"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

// O catálogo é o contrato da carga: contagens do pedido do Rafael, chaves únicas (é o que impede duplicar), nenhum dado pessoal de
// verdade e vendas que cabem no estoque inicial.
func TestCatalogoContagensEChavesUnicas(t *testing.T) {
	if len(clientes) != QtdClientes || len(fornecedores) != QtdFornecedores || len(produtos) != QtdProdutos ||
		len(vendasCatalogo()) != QtdVendas || len(lancamentosCatalogo()) != QtdLancamentos {
		t.Fatalf("o catálogo não bate com as constantes: %d/%d/%d/%d/%d", len(clientes), len(fornecedores), len(produtos), len(vendasCatalogo()), len(lancamentosCatalogo()))
	}
	if got := CatalogoTotal(); got.Total() != 52 {
		t.Fatalf("total da carga: %+v", got)
	}
	vistas := map[string]bool{}
	veja := func(chave string) {
		t.Helper()
		if chave == "" || len(chave) > 60 || vistas[chave] {
			t.Fatalf("chave vazia, longa ou repetida: %q", chave)
		}
		vistas[chave] = true
	}
	for _, p := range append(append([]pessoaExemplo{}, clientes...), fornecedores...) {
		veja(p.Chave)
	}
	for _, p := range produtos {
		veja(p.Chave)
	}
	for _, v := range vendasCatalogo() {
		veja(v.Chave)
	}
	for _, l := range lancamentosCatalogo() {
		veja(l.Chave)
	}
}

func TestCatalogoSemDadoPessoalDeVerdade(t *testing.T) {
	for _, p := range append(append([]pessoaExemplo{}, clientes...), fornecedores...) {
		if !emailExemplo(p.Email) {
			t.Errorf("%s: e-mail fora de @nitrous.test: %s", p.Chave, p.Email)
		}
		if !strings.Contains(p.Nome, "(exemplo)") {
			t.Errorf("%s: o nome precisa dizer que é exemplo: %s", p.Chave, p.Nome)
		}
		if p.Tipo != "PF" && p.Tipo != "PJ" {
			t.Errorf("%s: tipo %s", p.Chave, p.Tipo)
		}
		if p.Tipo == "PJ" && p.Razao == "" {
			t.Errorf("%s: PJ sem razão social", p.Chave)
		}
	}
	for _, p := range produtos {
		if !strings.Contains(p.Nome, "(exemplo)") {
			t.Errorf("%s: o nome precisa dizer que é exemplo: %s", p.Chave, p.Nome)
		}
	}
}

func TestCatalogoVendasCabemNoEstoqueEUsamIndicesValidos(t *testing.T) {
	estoque, _ := decimal.NewFromString(estoqueInicial)
	gasto := map[int]decimal.Decimal{}
	ultimo := 31
	for _, v := range vendasCatalogo() {
		if v.Cliente < 0 || v.Cliente >= len(clientes) || v.HaDias < 0 || v.HaDias > JanelaDias || v.HaDias > ultimo {
			t.Fatalf("%s: cliente %d ou data (há %d dias) inválidos ou fora de ordem", v.Chave, v.Cliente, v.HaDias)
		}
		ultimo = v.HaDias
		if len(v.Linhas) == 0 || len(v.Linhas) > 3 {
			t.Fatalf("%s: %d linhas", v.Chave, len(v.Linhas))
		}
		dentro := map[int]bool{}
		for _, l := range v.Linhas {
			if l.Produto < 0 || l.Produto >= len(produtos) || dentro[l.Produto] {
				t.Fatalf("%s: produto %d inválido ou repetido na venda", v.Chave, l.Produto)
			}
			dentro[l.Produto] = true
			q, err := strconv.Atoi(l.Qtd)
			if err != nil || q < 1 {
				t.Fatalf("%s: quantidade %q", v.Chave, l.Qtd)
			}
			gasto[l.Produto] = gasto[l.Produto].Add(decimal.NewFromInt(int64(q)))
		}
	}
	for i, g := range gasto {
		if g.GreaterThanOrEqual(estoque) {
			t.Errorf("%s: as vendas gastam %s do estoque de %s", produtos[i].Chave, g, estoque)
		}
	}
	// a primeira venda é de 29 dias atrás e a última é de hoje: as vendas cobrem os últimos 30 dias
	if vs := vendasCatalogo(); vs[0].HaDias != 29 || vs[len(vs)-1].HaDias != 0 {
		t.Fatalf("janela das vendas: %d..%d", vs[0].HaDias, vs[len(vs)-1].HaDias)
	}
}

func TestCatalogoLancamentosApontamParaPessoasValidas(t *testing.T) {
	var pagar, receber int
	for _, l := range lancamentosCatalogo() {
		lista := fornecedores
		switch l.Tipo {
		case "pagar":
			pagar++
		case "receber":
			receber++
			lista = clientes
		default:
			t.Fatalf("%s: tipo %s", l.Chave, l.Tipo)
		}
		if l.Pessoa < -1 || l.Pessoa >= len(lista) {
			t.Errorf("%s: pessoa %d fora da lista", l.Chave, l.Pessoa)
		}
		if v, err := decimal.NewFromString(l.Valor); err != nil || !v.IsPositive() {
			t.Errorf("%s: valor %q", l.Chave, l.Valor)
		}
		if l.Dias < -JanelaDias || l.Dias > JanelaDias {
			t.Errorf("%s: vencimento a %d dias de hoje, fora da janela", l.Chave, l.Dias)
		}
	}
	if pagar == 0 || receber == 0 {
		t.Fatalf("contas a pagar %d, a receber %d", pagar, receber)
	}
}

func TestContagemSomaPorEntidade(t *testing.T) {
	var c ContagemExemplo
	for _, e := range []string{EntCliente, EntFornecedor, EntProduto, EntProduto, EntVenda, EntLancamento, "desconhecida"} {
		c.soma(e)
	}
	if c != (ContagemExemplo{Clientes: 1, Fornecedores: 1, Produtos: 2, Vendas: 1, Lancamentos: 1}) || c.Total() != 6 {
		t.Fatalf("soma: %+v", c)
	}
}
