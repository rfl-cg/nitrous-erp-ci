package contabilidade

import "testing"

// Os bytes do CSV do de-para não mudam (DUP-47): BOM, ";" e fim de linha "\n", com as células de texto protegidas.
func TestMontarCSVDeParaBytes(t *testing.T) {
	d := ContabDePara{
		Contas: []ContabDeParaLinha{{Origem: "plano_conta", Codigo: "1.01", Nome: "=Caixa", CodCta: "10", NomeCta: "Caixa"}},
		Apoio:  []ContabApoioLinha{{Chave: "clientes", Nome: "Clientes", CodCta: "20", NomeCta: "Clientes a receber"}},
	}
	quer := "\xEF\xBB\xBForigem;codigo_erp;nome_erp;cod_cta;nome_cta\n" +
		"plano_conta;1.01;'=Caixa;10;Caixa\n" +
		"apoio;clientes;Clientes;20;Clientes a receber\n"
	if got := string(montarCSVDePara(d)); got != quer {
		t.Fatalf("bytes do CSV:\n%q\nquer\n%q", got, quer)
	}
	if got := string(montarCSVDePara(ContabDePara{})); got != "\xEF\xBB\xBForigem;codigo_erp;nome_erp;cod_cta;nome_cta\n" {
		t.Fatalf("CSV vazio: %q", got)
	}
}
