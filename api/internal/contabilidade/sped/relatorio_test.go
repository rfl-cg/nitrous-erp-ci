package sped

import "testing"

func TestRelatorioCFOPAgrupaEIgnoraCancelada(t *testing.T) {
	e := entradaModelo()
	a, b := RelatorioCFOP(e.Docs)
	if len(a) != 2 {
		t.Fatalf("esperava 2 linhas (saída 5102 e entrada 1102), veio %v", a)
	}
	if a[0].Operacao != "entrada" || a[0].CFOP != "1102" || a[1].Operacao != "saida" || a[1].CFOP != "5102" {
		t.Fatalf("ordem ou agrupamento: %+v", a)
	}
	if a[1].Documentos != 1 || a[1].Itens != 1 || a[1].ValorItens.String() != "100" || a[1].ICMS.String() != "18" {
		t.Errorf("saída: %+v", a[1])
	}
	if len(b) != 2 || b[1].PIS.String() != "1.65" || b[1].Cofins.String() != "7.6" {
		t.Errorf("PIS/Cofins: %+v", b)
	}
}

func TestSomarICMSEDivergencias(t *testing.T) {
	e := entradaModelo()
	t1 := SomarICMS(e.Docs)
	if !t1.SaidasCabecalho.Equal(t1.SaidasItens) || t1.SaidasCabecalho.String() != "18" {
		t.Errorf("saídas: %+v", t1)
	}
	// CSOSN que sobrou no cadastro de uma empresa do regime normal e saída sem CST de PIS: viram aviso
	e.Docs[0].Itens[0].CST = "101"
	e.Docs[0].Itens[0].CSTPIS = ""
	var cst, pis bool
	for _, p := range Divergencias(e) {
		cst = cst || p.Codigo == "cst_invalido_crt"
		pis = pis || p.Codigo == "saida_sem_cst_pis"
		if p.Gravidade != Aviso {
			t.Errorf("divergência extra não bloqueia: %+v", p)
		}
	}
	if !cst || !pis {
		t.Errorf("faltou a divergência (cst=%v pis=%v)", cst, pis)
	}
}

func TestContaDoDeParaNoC170(t *testing.T) {
	e := entradaModelo()
	e.ContaSaida, e.ContaEntrada = "3.1.01", "1.1.05"
	r := Gerar(e)
	var contas []string
	for _, l := range r.Linhas {
		switch l[0] {
		case "0500":
			if len(l) != 7 {
				t.Errorf("0500 com %d campos: %v", len(l), l)
			}
			contas = append(contas, l[5])
		case "C170":
			if len(l) != 38 {
				t.Errorf("C170 com %d campos", len(l))
			}
		}
	}
	// só a conta citada por algum C170 abre 0500 (a de receita não: as saídas não levam C170 aqui)
	if len(contas) != 1 || contas[0] != "1.1.05" {
		t.Fatalf("0500: %v", contas)
	}
	// só a entrada leva C170 no modelo (saída própria sem ItensDeSaida): COD_CTA é o campo 37 (índice 36)
	achou := false
	for _, l := range r.Linhas {
		if l[0] == "C170" && l[36] == "1.1.05" {
			achou = true
		}
	}
	if !achou {
		t.Error("o C170 da entrada devia citar a conta de compras")
	}
	// sem de-para, nada de 0500
	r = Gerar(entradaModelo())
	for _, l := range r.Linhas {
		if l[0] == "0500" {
			t.Fatal("sem de-para não há 0500")
		}
	}
}

func TestCFOPDevolucao(t *testing.T) {
	want := map[string]bool{"1660": true, "1661": true, "1662": true, "2660": true, "2661": true, "2662": true, "5102": false, "1102": false, "": false, "1503": false, "1504": false, "1414": false, "1415": false, "5414": false, "5415": false, "1918": false, "1919": false, "5918": false, "5919": false, "2918": false, "6919": false, "3201": false}
	for _, f := range []string{"201", "202", "203", "204", "208", "209", "210", "410", "411", "412", "413", "553", "556"} {
		for _, p := range []string{"1", "2", "5", "6"} {
			want[p+f] = true
		}
	}
	for c, w := range want {
		if CFOPDevolucao(c) != w {
			t.Errorf("%q: esperava %v", c, w)
		}
	}
}

func TestRelatorioCFOPMarcaDevolucao(t *testing.T) {
	docs := []Documento{{Oper: "0", Sit: "00", Itens: []ItemDoc{{CFOP: "1202", CST: "000"}, {CFOP: "1102", CST: "000"}}}}
	a, _ := RelatorioCFOP(docs)
	for _, l := range a {
		if l.Devolucao != (l.CFOP == "1202") {
			t.Errorf("devolução errada em %+v", l)
		}
	}
}
