package financeiro

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/br"
)

// TEST-124: `linhaParaInput`, a conversão pura de uma linha da planilha de contas (sem banco).

var (
	impPlano  = uuid.MustParse("00000000-0000-0000-0000-000000000001")
	impCentro = uuid.MustParse("00000000-0000-0000-0000-000000000002")
	impForma  = uuid.MustParse("00000000-0000-0000-0000-000000000003")
	impForma2 = uuid.MustParse("00000000-0000-0000-0000-000000000004")
	impConta  = uuid.MustParse("00000000-0000-0000-0000-000000000005")
	impConta2 = uuid.MustParse("00000000-0000-0000-0000-000000000006")
	impJose   = uuid.MustParse("00000000-0000-0000-0000-000000000007")
	impAlfa   = uuid.MustParse("00000000-0000-0000-0000-000000000008")
	impHomon  = uuid.MustParse("00000000-0000-0000-0000-000000000009")
)

// As chaves já vêm normalizadas (minúsculas, sem acento), como `carregarLookup` as grava.
func lookupTeste() importLookup {
	forma, conta := impForma, impConta
	return importLookup{
		planos:        map[string]uuid.UUID{"1.2.3": impPlano, "agua e esgoto": impPlano},
		planosNome:    map[uuid.UUID]string{impPlano: "1.2.3 Água e esgoto"},
		centros:       map[string]uuid.UUID{"administracao": impCentro},
		formas:        map[string]uuid.UUID{"dinheiro": impForma, "cartao de credito": impForma2},
		contas:        map[string]uuid.UUID{"caixa": impConta, "poupanca": impConta2},
		pessoaDoc:     map[string]uuid.UUID{"52998224725": impJose, "11222333000181": impHomon},
		pessoaNome:    map[string]uuid.UUID{"jose da silva": impJose, "maria souza": impHomon},
		pessoaAmbigua: map[string]bool{"maria souza": true},
		formaPadrao:   &forma,
		contaPadrao:   &conta,
	}
}

var impColunas = []string{"descricao", "vencimento", "valor", "plano", "pessoa", "competencia", "centro", "forma", "conta", "desconto", "juros", "nfe", "observacao"}

// linhaImp monta a linha na ordem de impColunas; a base é uma linha válida e `muda` troca as células citadas.
func linhaImp(muda map[string]string) ([]string, map[string]string) {
	base := map[string]string{"descricao": "Conta de água", "vencimento": "15/03/2026", "valor": "100,00", "plano": "1.2.3"}
	mapa := map[string]string{}
	row := make([]string, len(impColunas))
	for i, c := range impColunas {
		mapa[c] = c
		if v, ok := muda[c]; ok {
			row[i] = v
		} else {
			row[i] = base[c]
		}
	}
	return row, mapa
}

// temErros confere que há exatamente um erro por trecho pedido (o texto inteiro não é fixado).
func temErros(t *testing.T, erros []string, trechos ...string) {
	t.Helper()
	if len(erros) != len(trechos) {
		t.Fatalf("erros = %q, esperava %d (%q)", erros, len(trechos), trechos)
	}
	for _, tr := range trechos {
		if !slices.ContainsFunc(erros, func(e string) bool { return strings.Contains(e, tr) }) {
			t.Errorf("erros = %q, faltou %q", erros, tr)
		}
	}
}

func TestLinhaParaInputCompleta(t *testing.T) {
	row, mapa := linhaImp(map[string]string{
		"descricao": "  Conta de água  ", "valor": "R$ 1.234,56", "plano": "ÁGUA E ESGOTO", "pessoa": "JOSÉ DA SILVA",
		"competencia": "01/03/2026", "centro": "Administração", "forma": "Cartão de Crédito", "conta": "Poupança",
		"desconto": "1.500", "juros": "0,01", "nfe": "123", "observacao": "março",
	})
	in, pre, erros := lookupTeste().linhaParaInput(impColunas, mapa, row)
	temErros(t, erros)
	if in.Descricao != "Conta de água" || in.Vencimento != "2026-03-15" || in.Competencia != "2026-03-01" {
		t.Errorf("descrição e datas = %q %q %q", in.Descricao, in.Vencimento, in.Competencia)
	}
	if in.Valor != "1.234,56" || in.Desconto != "1500" || in.Juros != "0,01" || in.NFe != "123" || in.Observacao != "março" {
		t.Errorf("valor=%q desconto=%q juros=%q nfe=%q obs=%q", in.Valor, in.Desconto, in.Juros, in.NFe, in.Observacao)
	}
	if in.PlanoContaID == nil || *in.PlanoContaID != impPlano || in.CentroCustoID == nil || *in.CentroCustoID != impCentro {
		t.Errorf("plano=%v centro=%v", in.PlanoContaID, in.CentroCustoID)
	}
	if in.FormaPagamentoID != impForma2 || in.ContaBancariaID != impConta2 {
		t.Errorf("forma=%v conta=%v", in.FormaPagamentoID, in.ContaBancariaID)
	}
	if in.PessoaID == nil || *in.PessoaID != impJose {
		t.Errorf("pessoa=%v", in.PessoaID)
	}
	if in.Pago == nil || *in.Pago {
		t.Error("a importação é de contas em aberto")
	}
	if pre.Nome != "Conta de água" || pre.Vencimento != "2026-03-15" || pre.Valor != "1234.56" || pre.Plano != "1.2.3 Água e esgoto" || pre.Pessoa != "JOSÉ DA SILVA" {
		t.Errorf("prévia = %+v", pre)
	}
}

func TestLinhaParaInputPadroesEColunasSoltas(t *testing.T) {
	// linha curta, coluna sem ligação e coluna ligada a campo vazio: nada disso entra
	colunas := []string{"descricao", "vencimento", "valor", "plano", "sobra", "ignorada", "juros"}
	mapa := map[string]string{"descricao": "descricao", "vencimento": "vencimento", "valor": "valor", "plano": "plano", "ignorada": "", "juros": "juros"}
	in, _, erros := lookupTeste().linhaParaInput(colunas, mapa, []string{"Aluguel", "46096", "0", "1.2.3", "x", "y"})
	temErros(t, erros)
	if in.Vencimento != "2026-03-15" { // número de série do Excel
		t.Errorf("vencimento = %q", in.Vencimento)
	}
	if in.Juros != "" || in.Observacao != "" || in.PessoaID != nil || in.CentroCustoID != nil {
		t.Errorf("campos vazios = %+v", in)
	}
	if in.FormaPagamentoID != impForma || in.ContaBancariaID != impConta {
		t.Errorf("padrões: forma=%v conta=%v", in.FormaPagamentoID, in.ContaBancariaID)
	}
}

func TestLinhaParaInputValores(t *testing.T) {
	for _, c := range []struct{ nome, valor, entrada, previa string }{
		{"vazio", "", "", ""},
		{"zero passa daqui; quem recusa é a validação", "0", "0", "0.00"},
		{"um centavo", "0,01", "0,01", "0.01"},
		{"negativo passa daqui", "-10,00", "-10,00", "-10.00"},
		{"milhar sem vírgula", "1.500", "1500", "1500.00"},
		{"fração de centavo fica sem prévia", "10,001", "10,001", ""},
		{"texto", "abc", "abc", ""},
	} {
		row, mapa := linhaImp(map[string]string{"valor": c.valor})
		in, pre, _ := lookupTeste().linhaParaInput(impColunas, mapa, row)
		if in.Valor != c.entrada || pre.Valor != c.previa {
			t.Errorf("%s: valor=%q prévia=%q", c.nome, in.Valor, pre.Valor)
		}
	}
}

func TestLinhaParaInputErros(t *testing.T) {
	for _, c := range []struct {
		nome   string
		muda   map[string]string
		ajuste func(*importLookup)
		erros  []string
	}{
		{nome: "sem vencimento", muda: map[string]string{"vencimento": "  "}, erros: []string{"Informe o vencimento."}},
		// vencimento ilegível dá um erro só (não repete «informe»)
		{nome: "vencimento inexistente", muda: map[string]string{"vencimento": "31/02/2026"}, erros: []string{"dd/mm/aaaa"}},
		{nome: "competência ilegível", muda: map[string]string{"competencia": "março"}, erros: []string{"Competência"}},
		{nome: "sem plano", muda: map[string]string{"plano": ""}, erros: []string{"Informe o plano de contas."}},
		{nome: "plano desconhecido", muda: map[string]string{"plano": "9.9.9"}, erros: []string{"“9.9.9”"}},
		{nome: "centro desconhecido", muda: map[string]string{"centro": "Fábrica"}, erros: []string{"“Fábrica”"}},
		{nome: "forma desconhecida", muda: map[string]string{"forma": "Escambo"}, erros: []string{"“Escambo”"}},
		{nome: "conta desconhecida", muda: map[string]string{"conta": "Cofre"}, erros: []string{"“Cofre”"}},
		{nome: "empresa sem forma", ajuste: func(l *importLookup) { l.formaPadrao = nil }, erros: []string{"Não há forma de pagamento"}},
		{nome: "loja sem conta", ajuste: func(l *importLookup) { l.contaPadrao = nil }, erros: []string{"Não há conta bancária"}},
		{nome: "tudo vazio", muda: map[string]string{"vencimento": "", "valor": "", "plano": ""}, erros: []string{"Informe o vencimento.", "Informe o plano de contas."}},
		{nome: "nome repetido", muda: map[string]string{"pessoa": "Maria Souza"}, erros: []string{"CPF/CNPJ"}},
		{nome: "pessoa desconhecida", muda: map[string]string{"pessoa": "Ninguém"}, erros: []string{"“Ninguém”"}},
		{nome: "CPF desconhecido", muda: map[string]string{"pessoa": "111.444.777-35"}, erros: []string{"não encontrado"}},
	} {
		t.Run(c.nome, func(t *testing.T) {
			lk := lookupTeste()
			if c.ajuste != nil {
				c.ajuste(&lk)
			}
			row, mapa := linhaImp(c.muda)
			in, _, erros := lk.linhaParaInput(impColunas, mapa, row)
			temErros(t, erros, c.erros...)
			if c.muda["forma"] != "" && in.FormaPagamentoID != uuid.Nil {
				t.Error("forma desconhecida não pode cair na padrão")
			}
			if c.muda["conta"] != "" && in.ContaBancariaID != uuid.Nil {
				t.Error("conta desconhecida não pode cair na padrão")
			}
		})
	}
}

func TestLinhaParaInputPessoaPorDocumento(t *testing.T) {
	for _, c := range []struct {
		pessoa string
		quer   uuid.UUID
	}{
		{"529.982.247-25", impJose},
		{"52998224725", impJose},
		{"11.222.333/0001-81", impHomon}, // o documento resolve o nome repetido
		{"maria  souza x", uuid.Nil},
	} {
		row, mapa := linhaImp(map[string]string{"pessoa": c.pessoa})
		in, _, _ := lookupTeste().linhaParaInput(impColunas, mapa, row)
		var got uuid.UUID
		if in.PessoaID != nil {
			got = *in.PessoaID
		}
		if got != c.quer {
			t.Errorf("pessoa %q = %v, esperava %v", c.pessoa, got, c.quer)
		}
	}
}

// txPessoa entrega a `carregarLookup` uma pessoa só (as outras consultas voltam vazias): o índice por documento é o do código
// real, não uma cópia montada no teste, e os testes abaixo cobrem os dois lados (cadastro e planilha).
type txPessoa struct {
	pgx.Tx // nil: qualquer outro método derruba o teste
	id     uuid.UUID
	doc    string
}

func (t txPessoa) Query(_ context.Context, q string, _ ...any) (pgx.Rows, error) {
	return &rowsPessoa{tx: t, falta: strings.Contains(q, "FROM pessoas")}, nil
}

type rowsPessoa struct {
	pgx.Rows
	tx    txPessoa
	falta bool
}

func (r *rowsPessoa) Next() bool { tem := r.falta; r.falta = false; return tem }
func (r *rowsPessoa) Close()     {}
func (r *rowsPessoa) Err() error { return nil }
func (r *rowsPessoa) Scan(dest ...any) error {
	*dest[0].(*uuid.UUID), *dest[1].(*string), *dest[2].(*string) = r.tx.id, "Alfa Comércio", r.tx.doc
	return nil
}

// lookupComCadastro é o lookupTeste com o índice por documento que `carregarLookup` monta para quem tem `gravado` no cadastro.
func lookupComCadastro(t *testing.T, gravado string) importLookup {
	t.Helper()
	real, err := (&Service{}).carregarLookup(context.Background(), txPessoa{id: impAlfa, doc: gravado}, Pagar)
	if err != nil || len(real.pessoaDoc) != 1 {
		t.Fatalf("carregarLookup: %v, documentos = %v", err, real.pessoaDoc)
	}
	lk := lookupTeste()
	lk.pessoaDoc = real.pessoaDoc
	return lk
}

// pessoaDaLinha importa uma linha cuja célula de pessoa é `celula`, contra um cadastro com o documento `gravado`.
func pessoaDaLinha(t *testing.T, gravado, celula string) (uuid.UUID, []string) {
	t.Helper()
	row, mapa := linhaImp(map[string]string{"pessoa": celula})
	in, _, erros := lookupComCadastro(t, gravado).linhaParaInput(impColunas, mapa, row)
	if in.PessoaID == nil {
		return uuid.Nil, erros
	}
	return *in.PessoaID, erros
}

// ROB-131: o documento casa inteiro (com as letras do CNPJ alfanumérico), dos dois lados.
func TestImportacaoLigaPessoaPeloDocumentoInteiro(t *testing.T) {
	for _, c := range []struct{ nome, gravado, celula string }{
		{"CNPJ alfanumérico com máscara", "12ABC34501DE35", "12.ABC.345/01DE-35"},
		{"CNPJ alfanumérico em minúsculas e rotulado", "12ABC34501DE35", "cnpj: 12abc34501de35"},
		{"cadastro com máscara", "12.ABC.345/01DE-35", "12ABC34501DE35"},
		{"CNPJ numérico com máscara", "11222333000181", "11.222.333/0001-81"},
		{"CNPJ numérico corrido", "11.222.333/0001-81", "11222333000181"},
		{"CPF rotulado", "52998224725", "CPF: 529.982.247-25"},
	} {
		if id, erros := pessoaDaLinha(t, c.gravado, c.celula); id != impAlfa || len(erros) != 0 {
			t.Errorf("%s: pessoa=%v erros=%q", c.nome, id, erros)
		}
	}
}

// ROB-131: o que não é o mesmo documento vira «não encontrado» na prévia, nunca um vínculo pelos dígitos que coincidem.
func TestImportacaoNaoLigaPessoaPorPedacoDoDocumento(t *testing.T) {
	for _, c := range []struct{ nome, gravado, celula string }{
		// os dois CNPJs são válidos e têm os mesmos 11 dígitos
		{"outro CNPJ alfanumérico", "12XYZ345000155", "12.AKE.345/0001-55"},
		{"CPF igual aos dígitos do CNPJ", "12XYZ345000155", "12345000155"},
		{"nome e número", "52998224725", "Fulano 529.982.247-25"},
		{"passaporte na planilha", "52998224725", "X52998224725"},
		{"passaporte no cadastro", "X52998224725", "529.982.247-25"},
	} {
		id, erros := pessoaDaLinha(t, c.gravado, c.celula)
		if id != uuid.Nil {
			t.Errorf("%s: ligou em %v", c.nome, id)
		}
		temErros(t, erros, "não encontrado")
	}
	for _, cnpj := range []string{"12.ABC.345/01DE-35", "12.XYZ.345/0001-55", "12.AKE.345/0001-55"} {
		if !br.ValidCNPJ(cnpj) {
			t.Errorf("CNPJ de teste inválido: %s", cnpj)
		}
	}
}
