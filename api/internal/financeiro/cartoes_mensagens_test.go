package financeiro

import "testing"

// UX-70: os resumos da importação e da busca de arquivos das adquirentes concordam com cada quantidade (0 e 2 no plural, 1 no singular).
func TestMensagensDosCartoesConcordamComONumero(t *testing.T) {
	casos := []struct {
		n                               int
		importacao, evento, sincronismo string
	}{
		{0, "0 vendas lidas: 0 novas, 0 atualizadas, 0 repasses novos.",
			"0 arquivos novos até 05/01/2026: 0 vendas novas, 0 repasses",
			"0 dias conferidos: 0 arquivos novos, 0 já importados; 0 vendas novas e 0 repasses."},
		{1, "1 venda lida: 1 nova, 1 atualizada, 1 repasse novo.",
			"1 arquivo novo até 05/01/2026: 1 venda nova, 1 repasse",
			"1 dia conferido: 1 arquivo novo, 1 já importado; 1 venda nova e 1 repasse."},
		{2, "2 vendas lidas: 2 novas, 2 atualizadas, 2 repasses novos.",
			"2 arquivos novos até 05/01/2026: 2 vendas novas, 2 repasses",
			"2 dias conferidos: 2 arquivos novos, 2 já importados; 2 vendas novas e 2 repasses."},
	}
	for _, c := range casos {
		out := SincronizacaoAdquirente{Dias: c.n, Arquivos: c.n, Repetidos: c.n, Novas: c.n, Pagamentos: c.n}
		for nome, par := range map[string][2]string{
			"importação":  {mensagemImportacaoCartoes(c.n, c.n, c.n, c.n), c.importacao},
			"evento":      {eventoSincronizacaoCartoes(out, "05/01/2026"), c.evento},
			"sincronismo": {mensagemSincronizacaoCartoes(out), c.sincronismo},
		} {
			if par[0] != par[1] {
				t.Errorf("%s com %d:\n got  %q\n quer %q", nome, c.n, par[0], par[1])
			}
		}
	}
}

// UX-70: o bloqueio do repasse conta todas as parcelas sem conta, mesmo mostrando só três NSU.
func TestAvisoParcelasSemContaContaTodas(t *testing.T) {
	const fim = "): vincule antes de conciliar."
	for _, c := range []struct {
		nsus []string
		quer string
	}{
		{[]string{"A"}, "1 parcela deste repasse ainda não tem conta a receber (NSU A" + fim},
		{[]string{"A", "B", "C"}, "3 parcelas deste repasse ainda não têm conta a receber (NSU A, B, C" + fim},
		{[]string{"A", "B", "C", "D", "E"}, "5 parcelas deste repasse ainda não têm conta a receber (NSU A, B, C, …" + fim},
	} {
		if got := avisoParcelasSemConta(c.nsus); got != c.quer {
			t.Errorf("com %d:\n got  %q\n quer %q", len(c.nsus), got, c.quer)
		}
	}
}
