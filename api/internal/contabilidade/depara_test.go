package contabilidade

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/planilha"
)

func TestNormNomeETiraAcentoEMaiusculo(t *testing.T) {
	if normNome("  Energia  Elétrica ") != "energia eletrica" {
		t.Fatalf("normNome: %q", normNome("  Energia  Elétrica "))
	}
}

func TestLerCSVSeparadores(t *testing.T) {
	for nome, texto := range map[string]string{
		"ponto e vírgula": "\xef\xbb\xbfcodigo;nome\n1.1.01;Caixa\n",
		"vírgula":         "codigo,nome\n1.1.01,Caixa\n",
		"tabulação":       "codigo\tnome\n1.1.01\tCaixa\n",
	} {
		l, err := lerCSV(texto)
		if err != nil || len(l) != 2 || l[1][0] != "1.1.01" || l[1][1] != "Caixa" {
			t.Errorf("%s: %v %v", nome, l, err)
		}
	}
}

func TestCSVDeParaVoltaPeloMesmoFormato(t *testing.T) {
	d := ContabDePara{
		Contas: []ContabDeParaLinha{{Origem: "plano_conta", Codigo: "2.1.01", Nome: "Aluguel", Tipo: "pagamento", CodCta: "4.1.02", NomeCta: "Despesa com aluguel"}},
		Apoio:  []ContabApoioLinha{{Chave: "clientes", Nome: "Clientes (a receber)", CodCta: "1.1.02"}},
	}
	b := montarCSVDePara(d)
	if !strings.HasPrefix(string(b), "\xef\xbb\xbforigem;codigo_erp;nome_erp;cod_cta;nome_cta\n") {
		t.Fatalf("cabeçalho: %q", b)
	}
	l, err := lerCSV(string(b))
	if err != nil || len(l) != 3 || l[1][3] != "4.1.02" || l[2][0] != "apoio" || l[2][1] != "clientes" || l[2][3] != "1.1.02" {
		t.Fatalf("volta: %v %v", l, err)
	}
}

// ROB-145: o CSV exportado traz todas as contas, a maioria sem código. Código vazio só remove (e só conta como gravado) quando há
// mapeamento; o resto é ignorado e não entra no lote.
func TestCasarDeParaIgnoraVazioSemMapeamento(t *testing.T) {
	mapeada, livre, banco, legado := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	d := ContabDePara{
		Contas: []ContabDeParaLinha{
			{Origem: "plano_conta", ID: mapeada, Codigo: "2.1.01", Nome: "Aluguel", CodCta: "4.1.02", gravada: true},
			{Origem: "plano_conta", ID: livre, Codigo: "2.1.02", Nome: "Energia"},
			{Origem: "conta_bancaria", ID: banco, Nome: "Caixa"},
			// só o «código contábil» antigo da conta bancária: aparece no arquivo, mas não há o que remover
			{Origem: "conta_bancaria", ID: legado, Codigo: "77", Nome: "Banco", CodCta: "77"},
		},
		Apoio: []ContabApoioLinha{{Chave: "clientes", CodCta: "1.1.02"}, {Chave: "fornecedores"}},
	}
	casar := func(csv string) (ContabDeParaInput, ContabImportacao) {
		t.Helper()
		l, err := lerCSV(csv)
		if err != nil {
			t.Fatal(err)
		}
		var out ContabImportacao
		return casarDePara(d, l[1:], &out), out
	}
	exportado := string(montarCSVDePara(d))

	// como exportado: grava a conta do plano, o código antigo do banco e a conta de apoio; as três vazias ficam de fora
	g, out := casar(exportado)
	if len(g.Itens) != 2 || len(g.Apoio) != 1 || out.Ignoradas != 3 || out.Removidas != 0 {
		t.Fatalf("como exportado: %+v %+v", g, out)
	}

	// limpar um código mapeado remove; limpar o código antigo do banco não remove nada
	g, out = casar(strings.NewReplacer(";4.1.02;", ";;", ";77;Banco;77;", ";77;Banco;;").Replace(exportado))
	if len(g.Itens) != 1 || g.Itens[0].ID != mapeada || g.Itens[0].CodCta != "" || len(g.Apoio) != 1 || out.Ignoradas != 4 || out.Removidas != 1 {
		t.Fatalf("limpando um código: %+v %+v", g, out)
	}

	// a mesma conta duas vezes: vale o que as linhas anteriores do arquivo deixaram
	g, out = casar("origem;codigo_erp;nome_erp;cod_cta;nome_cta\n" +
		"plano_conta;2.1.02;Energia;4.9;\nplano_conta;2.1.02;Energia;;\nplano_conta;2.1.02;Energia;;\n" +
		"apoio;clientes;Clientes;;\napoio;clientes;Clientes;;\n")
	if len(g.Itens) != 2 || len(g.Apoio) != 1 || out.Ignoradas != 2 || out.Removidas != 2 {
		t.Fatalf("repetidas: %+v %+v", g, out)
	}
}

// Nomes que só diferem em acento ou maiúscula são contas distintas: a linha de uma não pode trocar nem remover o mapeamento da outra.
func TestCasarDeParaContasBancariasDeNomeParecido(t *testing.T) {
	um, dois := uuid.New(), uuid.New()
	d := ContabDePara{Contas: []ContabDeParaLinha{
		{Origem: "conta_bancaria", ID: um, Nome: "Caixa", CodCta: "1.1.01", gravada: true},
		{Origem: "conta_bancaria", ID: dois, Nome: "CAIXA"},
	}}
	casar := func(csv string) (ContabDeParaInput, ContabImportacao) {
		t.Helper()
		l, err := lerCSV(csv)
		if err != nil {
			t.Fatal(err)
		}
		var out ContabImportacao
		return casarDePara(d, l[1:], &out), out
	}
	g, out := casar(string(montarCSVDePara(d)))
	if len(g.Itens) != 1 || g.Itens[0].ID != um || g.Itens[0].CodCta != "1.1.01" || out.Ignoradas != 1 || out.Removidas != 0 || len(out.Avisos) != 0 {
		t.Fatalf("como exportado: %+v %+v", g, out)
	}
	g, out = casar("origem;codigo_erp;nome_erp;cod_cta;nome_cta\nconta_bancaria;;caixa;;\n")
	if len(g.Itens) != 0 || out.Ignoradas != 1 || out.Removidas != 0 || len(out.Avisos) != 1 || !strings.Contains(out.Avisos[0], "mais de uma conta") {
		t.Fatalf("nome ambíguo: %+v %+v", g, out)
	}
}

func TestApoioOuUsaOPadraoSemDePara(t *testing.T) {
	m := mapaDePara{apoio: map[string]cta{"clientes": {Cod: "1.1.02"}}}
	if m.apoioOu("clientes", "Clientes") != "1.1.02" || m.apoioOu("fornecedores", "Fornecedores") != "Fornecedores" {
		t.Fatal("apoioOu")
	}
}

func TestCSVSeguroBarraFormula(t *testing.T) {
	for _, s := range []string{"=1+1", "+cmd", "-2", "@SUM(A1)", "\tx", "\rx"} {
		if got := planilha.SeguroTexto(s); got != "'"+s {
			t.Errorf("SeguroTexto(%q) = %q", s, got)
		}
		if planilha.DesfazerSeguroCSV(planilha.SeguroTexto(s)) != s {
			t.Errorf("a importação não desfaz o apóstrofo de %q", s)
		}
	}
	for _, s := range []string{"", "4.1.02", "Aluguel", "1-2", "'texto"} {
		if planilha.SeguroTexto(s) != s {
			t.Errorf("SeguroTexto(%q) mudou um texto comum", s)
		}
	}
	b := string(montarCSVDePara(ContabDePara{
		Contas: []ContabDeParaLinha{{Origem: "plano_conta", Codigo: "1", Nome: "=HYPERLINK(\"http://x\")", CodCta: "+9", NomeCta: "@a"}},
		Apoio:  []ContabApoioLinha{{Chave: "clientes", Nome: "Clientes", CodCta: "-1", NomeCta: "=2"}},
	}))
	for _, ruim := range []string{";=HYPERLINK", ";+9;", ";@a", ";-1;", ";=2"} {
		if strings.Contains(b, ruim) {
			t.Errorf("CSV com célula de fórmula %q:\n%s", ruim, b)
		}
	}
}

// O caso de umaLinha («Olá\r\nBcc: …») foi com o helper para texto.TestUmaLinha (DUP-70).
