package itens

import (
	"testing"

	"github.com/google/uuid"
)

// TEST-122: a migração por planilha atualiza o item existente refazendo o ItemInput dele (inputDe) e sobrepondo só o que a linha
// da planilha trouxe (sobreporItem). O que ela não sobrepõe aqui é tratado à parte pelo chamador (valor de venda e preço padrão
// pela coluna «valor de venda»), ou não vem da planilha (código, fornecedores, lojas).
func TestSobreporItemSobrepoeSoOQueVeio(t *testing.T) {
	g1, g2, u1, u2 := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	o1, o2 := 1, 5
	sim, nao := true, false
	base := ItemInput{
		Nome: "Arroz 5kg", Codigo: "A1", CodigoBarras: "789", ComissaoPct: "2", Custo: "10.00", DespesasAcessorias: "0.50", OutrasDespesas: "0.25",
		PesoBruto: "5.2", PesoLiquido: "5", Largura: "10", Altura: "20", Comprimento: "30", Descricao: "pacote", NCM: "10063021", CEST: "1700100",
		GrupoID: &g1, UnidadeID: &u1, Origem: &o1, Ativo: &sim, ValorVenda: "99.00", FatorCompra: "12",
		Precos:       []PrecoInput{{TabelaID: uuid.New()}},
		Fornecedores: []FornecedorItem{{FornecedorID: uuid.New()}},
		Lojas:        []EstoqueLoja{{LojaID: uuid.New()}},
	}
	novo := ItemInput{
		Nome: "Arroz Integral 5kg", Codigo: "OUTRO", CodigoBarras: "790", ComissaoPct: "3", Custo: "11.00", DespesasAcessorias: "0.60", OutrasDespesas: "0.30",
		PesoBruto: "5.3", PesoLiquido: "5.1", Largura: "11", Altura: "21", Comprimento: "31", Descricao: "pacote novo", NCM: "10063099", CEST: "1700200",
		GrupoID: &g2, UnidadeID: &u2, Origem: &o2, Ativo: &nao, ValorVenda: "1.00", FatorCompra: "6",
		Precos:       []PrecoInput{{TabelaID: uuid.New()}, {TabelaID: uuid.New()}},
		Fornecedores: nil, Lojas: nil,
	}
	got := sobreporItem(base, novo)

	textos := map[string][2]string{ // campo: obtido, esperado
		"Nome": {got.Nome, "Arroz Integral 5kg"}, "CodigoBarras": {got.CodigoBarras, "790"}, "ComissaoPct": {got.ComissaoPct, "3"}, "Custo": {got.Custo, "11.00"},
		"DespesasAcessorias": {got.DespesasAcessorias, "0.60"}, "OutrasDespesas": {got.OutrasDespesas, "0.30"}, "PesoBruto": {got.PesoBruto, "5.3"},
		"PesoLiquido": {got.PesoLiquido, "5.1"}, "Largura": {got.Largura, "11"}, "Altura": {got.Altura, "21"}, "Comprimento": {got.Comprimento, "31"},
		"Descricao": {got.Descricao, "pacote novo"}, "NCM": {got.NCM, "10063099"}, "CEST": {got.CEST, "1700200"},
	}
	for campo, v := range textos {
		if v[0] != v[1] {
			t.Errorf("%s = %q, esperava %q (sobreposto)", campo, v[0], v[1])
		}
	}
	if got.GrupoID != &g2 || got.UnidadeID != &u2 || got.Origem != &o2 || got.Ativo != &nao {
		t.Errorf("grupo, unidade, origem e ativo têm que vir da planilha: %v %v %v %v", got.GrupoID, got.UnidadeID, got.Origem, got.Ativo)
	}

	// O que NÃO é sobreposto: segue o cadastro. Fixa o contrato; o valor de venda e o preço padrão entram depois, pelo chamador.
	if got.Codigo != "A1" {
		t.Errorf("código = %q: a planilha não troca o código do cadastro", got.Codigo)
	}
	if got.ValorVenda != "99.00" {
		t.Errorf("valor de venda = %q: sobreporItem não o toca (o chamador o troca pela coluna própria)", got.ValorVenda)
	}
	if got.FatorCompra != "12" {
		t.Errorf("fator de compra = %q: não é sobreposto", got.FatorCompra)
	}
	if len(got.Precos) != 1 || len(got.Fornecedores) != 1 || len(got.Lojas) != 1 {
		t.Errorf("preços, fornecedores e lojas ficam como no cadastro: %d, %d, %d", len(got.Precos), len(got.Fornecedores), len(got.Lojas))
	}
}

// Texto vazio ou só espaços e ponteiro nulo não apagam o que está no cadastro; o resto da planilha continua valendo.
func TestSobreporItemVazioMantemABase(t *testing.T) {
	g1, u1 := uuid.New(), uuid.New()
	o1 := 3
	sim := true
	base := ItemInput{Nome: "Feijão", CodigoBarras: "1", Custo: "4.00", NCM: "07133319", GrupoID: &g1, UnidadeID: &u1, Origem: &o1, Ativo: &sim}
	got := sobreporItem(base, ItemInput{Nome: "   ", CodigoBarras: "", Custo: " \t", NCM: "", Descricao: "novo texto"})
	if got.Nome != "Feijão" || got.CodigoBarras != "1" || got.Custo != "4.00" || got.NCM != "07133319" {
		t.Errorf("campos vazios não podem apagar a base: %+v", got)
	}
	if got.GrupoID != &g1 || got.UnidadeID != &u1 || got.Origem != &o1 || got.Ativo != &sim {
		t.Errorf("ponteiros nulos não podem apagar a base: %+v", got)
	}
	if got.Descricao != "novo texto" {
		t.Errorf("o campo preenchido tem que valer: %q", got.Descricao)
	}
	// «ativo» e «origem» apontando para o valor zero (inativo, origem 0) são valores, não ausência.
	nao, zero := false, 0
	got = sobreporItem(base, ItemInput{Ativo: &nao, Origem: &zero})
	if got.Ativo == nil || *got.Ativo || got.Origem == nil || *got.Origem != 0 {
		t.Errorf("ativo=false e origem=0 informados têm que valer: ativo %v, origem %v", got.Ativo, got.Origem)
	}
}

// O texto sobreposto não é aparado: o que a planilha trouxe é o que vale (só a decisão «veio ou não veio» usa o espaço aparado).
func TestSobreporItemNaoApara(t *testing.T) {
	got := sobreporItem(ItemInput{Nome: "A"}, ItemInput{Nome: "  Novo  "})
	if got.Nome != "  Novo  " {
		t.Errorf("nome = %q, esperava o texto da planilha como veio", got.Nome)
	}
}

// inputDe leva o item gravado inteiro para o ItemInput (a migração e o reajuste regravam a partir dele).
func TestInputDeItemGravado(t *testing.T) {
	grupo, un, tab1, tab2, forn, loja := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	origem := 2
	it := Item{
		Tipo: Produto, Nome: "Café", Codigo: "C1", CodigoBarras: "7891", GrupoID: &grupo, UnidadeID: &un, FatorCompra: "10",
		Ativo: true, MovimentaEstoque: true, EmiteNota: false, VendidoSeparado: true, ComissaoPct: "1.5", Custo: "8.00",
		ValorVenda: "12.00", NCM: "09012100", Origem: &origem,
		Precos:        []Preco{{TabelaID: tab1, Valor: "12.00", LucroPct: "50", TabelaNome: "Varejo"}, {TabelaID: tab2, Valor: "10.00"}},
		Fornecedores:  []FornecedorItem{{FornecedorID: forn}},
		Lojas:         []EstoqueLoja{{LojaID: loja, Minimo: "2"}},
		FiscalServico: FiscalServico{Atividade: "não deve aparecer em produto"},
	}
	got := inputDe(it)
	if got.Nome != "Café" || got.Codigo != "C1" || got.CodigoBarras != "7891" || got.GrupoID != &grupo || got.UnidadeID != &un || got.FatorCompra != "10" {
		t.Errorf("identificação: %+v", got)
	}
	if got.Ativo == nil || !*got.Ativo || got.MovimentaEstoque == nil || !*got.MovimentaEstoque || got.EmiteNota == nil || *got.EmiteNota || got.VendidoSeparado == nil || !*got.VendidoSeparado {
		t.Errorf("bandeiras: ativo %v, movimenta %v, emite %v, separado %v", got.Ativo, got.MovimentaEstoque, got.EmiteNota, got.VendidoSeparado)
	}
	if got.ComissaoPct != "1.5" || got.Custo != "8.00" || got.ValorVenda != "12.00" || got.NCM != "09012100" || got.Origem != &origem {
		t.Errorf("valores e fiscal: %+v", got)
	}
	if got.FiscalServico != nil {
		t.Errorf("produto não leva dados fiscais de serviço: %+v", got.FiscalServico)
	}
	if len(got.Precos) != 2 || got.Precos[0].TabelaID != tab1 || got.Precos[0].Valor == nil || *got.Precos[0].Valor != "12.00" || got.Precos[0].LucroPct != nil ||
		got.Precos[1].TabelaID != tab2 || *got.Precos[1].Valor != "10.00" {
		t.Errorf("preços voltam pelo valor (a margem não vai junto): %+v", got.Precos)
	}
	if len(got.Fornecedores) != 1 || got.Fornecedores[0].FornecedorID != forn || len(got.Lojas) != 1 || got.Lojas[0].LojaID != loja {
		t.Errorf("fornecedores e lojas: %+v %+v", got.Fornecedores, got.Lojas)
	}
	// O ponteiro de ativo é uma cópia: mudar o input não mexe no item.
	*got.Ativo = false
	if !it.Ativo {
		t.Errorf("inputDe não pode aliasar o item de origem")
	}

	// Serviço leva os dados fiscais de serviço, copiados.
	svc := Item{Tipo: Servico, Nome: "Instalação", FiscalServico: FiscalServico{Atividade: "instalação", CodigoServico: "14.01"}}
	gs := inputDe(svc)
	if gs.FiscalServico == nil || gs.FiscalServico.Atividade != "instalação" || gs.FiscalServico.CodigoServico != "14.01" {
		t.Errorf("serviço: fiscal = %+v", gs.FiscalServico)
	}
}
