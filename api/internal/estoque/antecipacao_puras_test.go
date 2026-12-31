package estoque

import (
	"slices"
	"testing"
)

// nfeMinima monta uma NF-e de aquisição mínima (raiz NFe, sem protocolo) só com os itens dados.
func nfeMinima(itens ...string) string {
	s := `<NFe xmlns="http://www.portalfiscal.inf.br/nfe"><infNFe Id="NFe35261112345678000195550010000001231123456788" versao="4.00">`
	for _, it := range itens {
		s += it
	}
	return s + `</infNFe></NFe>`
}

// TEST-118: o ICMS próprio destacado por linha é a base da antecipação parcial. Os valores abaixo estão no texto do XML, não saem da função.
func TestICMSDasLinhasDoXML(t *testing.T) {
	icms00 := `<det nItem="1"><prod><vProd>100.00</vProd></prod><imposto><ICMS><ICMS00><orig>0</orig><CST>00</CST><vBC>100.00</vBC><pICMS>12.00</pICMS><vICMS>12.00</vICMS></ICMS00></ICMS></imposto></det>`
	simples := `<det nItem="2"><prod><vProd>20.00</vProd></prod><imposto><ICMS><ICMSSN102><orig>0</orig><CSOSN>102</CSOSN></ICMSSN102></ICMS></imposto></det>`
	cst40 := `<det nItem="3"><prod><vProd>7.50</vProd></prod><imposto><ICMS><ICMS40><orig>0</orig><CST>40</CST></ICMS40></ICMS></imposto></det>`
	semICMS := `<det nItem="4"><prod><vProd>9.00</vProd></prod><imposto><PIS><PISNT><CST>07</CST></PISNT></PIS></imposto></det>`

	t.Run("linha com vICMS, de Simples, de CST sem imposto e sem grupo ICMS", func(t *testing.T) {
		got := icmsDasLinhasDoXML(nfeMinima(icms00, simples, cst40, semICMS))
		if len(got) != 3 {
			t.Fatalf("esperava 3 linhas (a sem grupo ICMS fica de fora), veio %d: %+v", len(got), got)
		}
		if l := got[1]; l.vICMS.String() != "12" || l.vProd.String() != "100" {
			t.Errorf("linha 1: vICMS %s, vProd %s; esperava 12 e 100", l.vICMS, l.vProd)
		}
		if l := got[2]; !l.vICMS.IsZero() || l.vProd.String() != "20" {
			t.Errorf("linha 2 (Simples): vICMS %s, vProd %s; esperava 0 e 20", l.vICMS, l.vProd)
		}
		if l := got[3]; !l.vICMS.IsZero() || l.vProd.String() != "7.5" {
			t.Errorf("linha 3 (CST 40): vICMS %s, vProd %s; esperava 0 e 7.5", l.vICMS, l.vProd)
		}
		if _, ok := got[4]; ok {
			t.Error("a linha sem grupo ICMS não devia entrar no mapa")
		}
	})

	t.Run("nItem repetido: a última linha vence", func(t *testing.T) {
		dup := `<det nItem="1"><prod><vProd>5.00</vProd></prod><imposto><ICMS><ICMS00><vICMS>0.60</vICMS></ICMS00></ICMS></imposto></det>`
		got := icmsDasLinhasDoXML(nfeMinima(icms00, dup))
		if len(got) != 1 || got[1].vICMS.String() != "0.6" || got[1].vProd.String() != "5" {
			t.Errorf("esperava só a linha 1 com vICMS 0.6 e vProd 5, veio %+v", got)
		}
	})

	for nome, xml := range map[string]string{
		"vazio":                  "",
		"só espaços":             "  \n\t ",
		"texto qualquer":         "isto não é XML",
		"XML cortado":            `<NFe><infNFe Id="NFe1"><det nItem="1">`,
		"raiz desconhecida":      `<outra><infNFe Id="NFe1"/></outra>`,
		"sem chave":              `<NFe><infNFe><det nItem="1"><imposto><ICMS><ICMS00><vICMS>1.00</vICMS></ICMS00></ICMS></imposto></det></infNFe></NFe>`,
		"nItem que não é número": nfeMinima(`<det nItem="um"><imposto><ICMS><ICMS00><vICMS>1.00</vICMS></ICMS00></ICMS></imposto></det>`),
	} {
		t.Run("entrada inválida: "+nome, func(t *testing.T) {
			got := icmsDasLinhasDoXML(xml)
			if got == nil || len(got) != 0 {
				t.Errorf("esperava mapa vazio e não nulo, veio %#v", got)
			}
		})
	}
}

func TestContainsFold(t *testing.T) {
	for _, c := range []struct {
		lista []string
		v     string
		quer  bool
	}{
		{[]string{"SP", "RJ"}, "sp", true},
		{[]string{"SP", "RJ"}, "Rj", true},
		{[]string{"SP", "RJ"}, "MG", false},
		{[]string{"SP", "RJ"}, "", false},
		{[]string{"SP", ""}, "", true},
		{nil, "SP", false},
		{[]string{"SP"}, "S", false},
		{[]string{"É"}, "é", true},
	} {
		if got := containsFold(c.lista, c.v); got != c.quer {
			t.Errorf("containsFold(%q, %q) = %v, quer %v", c.lista, c.v, got, c.quer)
		}
	}
}

// Datas fixas: o resultado não depende do dia em que o teste roda (diasAtraso recebe «hoje» de fora).
func TestDiasAtraso(t *testing.T) {
	for _, c := range []struct {
		nome, prevista, hoje string
		quer                 int
	}{
		{"hoje é a prevista", "2026-03-10", "2026-03-10", 0},
		{"um dia depois", "2026-03-10", "2026-03-11", 1},
		{"prevista no futuro", "2026-03-10", "2026-03-09", 0},
		{"virada de mês (fev de 2026 tem 28 dias)", "2026-02-27", "2026-03-02", 3},
		{"virada de mês em ano bissexto", "2028-02-28", "2028-03-01", 2},
		{"virada de ano", "2026-12-30", "2027-01-02", 3},
		{"prevista inválida", "2026-02-30", "2026-03-10", 0},
		{"hoje inválido", "2026-03-10", "10/03/2026", 0},
		{"prevista vazia", "", "2026-03-10", 0},
		{"as duas vazias", "", "", 0},
		{"prevista com hora não é data", "2026-03-10T10:00:00", "2026-03-12", 0},
	} {
		if got := diasAtraso(c.prevista, c.hoje); got != c.quer {
			t.Errorf("%s: diasAtraso(%q, %q) = %d, quer %d", c.nome, c.prevista, c.hoje, got, c.quer)
		}
	}
}

func TestDataXML(t *testing.T) {
	for _, c := range []struct{ nome, in, quer string }{
		{"data simples", "2026-03-17", "2026-03-17"},
		{"com hora e fuso", "2026-03-17T10:00:00-03:00", "2026-03-17"},
		{"aparada", "  2026-03-17 ", "2026-03-17"},
		{"29 de fevereiro em ano bissexto", "2028-02-29", "2028-02-29"},
		{"29 de fevereiro fora de ano bissexto", "2026-02-29", ""},
		{"30 de fevereiro", "2026-02-30", ""},
		{"mês 13", "2026-13-01", ""},
		{"vazio", "", ""},
		{"só espaços", "   ", ""},
		{"curto", "2026-03-1", ""},
		{"formato brasileiro", "17/03/2026", ""},
		{"lixo depois da data é ignorado", "2026-03-17abc", "2026-03-17"},
	} {
		if got := dataXML(c.in); got != c.quer {
			t.Errorf("%s: dataXML(%q) = %q, quer %q", c.nome, c.in, got, c.quer)
		}
	}
}

// diferenca diz que lojas ligaram ou desligaram: as que estão só na primeira lista vêm antes das que estão só na segunda.
func TestDiferencaDeLojas(t *testing.T) {
	for _, c := range []struct {
		nome string
		a, b []string
		quer []string
	}{
		{"troca parcial", []string{"a", "b"}, []string{"b", "c"}, []string{"a", "c"}},
		{"iguais", []string{"a", "b"}, []string{"b", "a"}, []string{}},
		{"as duas vazias", nil, nil, []string{}},
		{"só a primeira", []string{"a", "b"}, nil, []string{"a", "b"}},
		{"só a segunda", nil, []string{"x"}, []string{"x"}},
		{"sem nada em comum", []string{"a"}, []string{"b"}, []string{"a", "b"}},
		{"repetido na lista segue repetido (como está)", []string{"a", "a"}, []string{"b"}, []string{"a", "a", "b"}},
	} {
		got := diferenca(c.a, c.b)
		if got == nil || !slices.Equal(got, c.quer) {
			t.Errorf("%s: diferenca(%v, %v) = %#v, quer %#v", c.nome, c.a, c.b, got, c.quer)
		}
	}
}
