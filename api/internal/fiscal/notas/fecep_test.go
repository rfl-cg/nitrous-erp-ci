package notas

import "testing"

func TestFECEPDoNCM(t *testing.T) {
	for _, tc := range []struct {
		uf, ncm, desc, grupo string
	}{
		{"BA", "24022000", "Cigarro", "tabaco"},
		{"BA", "2203.00.00", "Cerveja", "bebidas_alcoolicas"},
		{"BA", "22029100", "Cerveja sem álcool", "cerveja_sem_alcool"},
		{"BA", "22021000", "Refrigerante", "refrigerantes"},
		{"BA", "22029900", "Energético 250 ml", "energeticos_isotonicos"},
		{"BA", "22029900", "Isotônico limão", "energeticos_isotonicos"},
		{"BA", "22029900", "Suco de uva integral", ""},
		{"BA", "21069010", "Preparado composto", ""},
		{"BA", "21069010", "Energético em pó", "energeticos_isotonicos"},
		{"BA", "28470000", "Água oxigenada", ""},
		{"BA", "48182000", "Lenço removedor", ""},
		{"BA", "36020000", "Explosivo", ""},
		{"BA", "93059100", "Partes de armas", ""},
		{"BA", "93062100", "Cartucho", "armas_municoes"},
		{"BA", "88033000", "Partes de avião", ""},
		{"BA", "95062900", "Prancha", ""},
		{"BA", "33049100", "Pó compacto", "cosmeticos"},
		{"BA", "33049990", "Creme hidratante", "cosmeticos"},
		{"BA", "33030010", "Perfume", "perfumes"},
		{"BA", "71131100", "Joia de prata", "joias"},
		{"BA", "71171900", "Bijuteria", ""},
		{"BA", "93012000", "Arma", "armas_municoes"},
		{"BA", "36041000", "Fogos", "polvoras_fogos"},
		{"BA", "88011000", "Balão", "ultraleves"},
		{"BA", "89031000", "Lancha", "embarcacoes_recreio"},
		{"BA", "10063021", "Arroz", ""},
		{"SP", "24022000", "Cigarro", ""},
	} {
		g, aliq := FECEPDoNCM(tc.uf, tc.ncm, tc.desc)
		got := ""
		if g != nil {
			got = g.Codigo
			if aliq != "2.00" || g.BaseLegal == "" {
				t.Errorf("%s %s: alíquota %q ou base legal vazia", tc.uf, tc.ncm, aliq)
			}
		}
		if got != tc.grupo {
			t.Errorf("%s %s %q: grupo %q, esperado %q", tc.uf, tc.ncm, tc.desc, got, tc.grupo)
		}
	}
}

func fecepRegra() RegraTributacao {
	r := regra("00", "01")
	r.ICMS.Aliquota = "20.5"
	return r
}

func TestFECEPCalculoNaNota(t *testing.T) {
	e := func(mut func(*EntradaCalculo)) ImpostosItem {
		in := EntradaCalculo{CRT: 3, UFOrigem: "BA", NCM: "22021000", Descricao: "Refrigerante", Regra: fecepRegra(), Quantidade: dd("1"), ValorUnit: dd("100")}
		if mut != nil {
			mut(&in)
		}
		return CalcularItem(in)
	}
	r := e(nil)
	if r.ICMS.Valor != "20.50" || r.ICMS.Aliquota != "20.5000" || r.ICMS.ValorFCP != "2.00" {
		t.Fatalf("pICMS fica a alíquota base e o FECEP vai à parte: %+v", r.ICMS)
	}
	if r.Parametros == nil || r.Parametros.Regra.ICMS.AliquotaFCP != "2.00" {
		t.Fatal("o pFCP do XML sai dos parâmetros do cálculo")
	}
	f := &problemas{}
	it := NotaItem{Impostos: r}
	ic := icmsParaMotor(it, f)
	if len(f.lista) != 0 || ic.AliquotaFCP != "2.0000" || ic.ValorFCP != "2.00" || ic.BaseFCP != "100.00" {
		t.Fatalf("XML: %+v %v", ic, f.lista)
	}
	temAviso := false
	for _, a := range r.Avisos {
		if a != "" && len(a) > 5 && a[:5] == "FECEP" {
			temAviso = true
		}
	}
	if !temAviso {
		t.Fatal("o cálculo deve explicar de onde veio o FECEP")
	}
	// Base reduzida (CST 20): o FECEP incide sobre a mesma base do ICMS.
	r = e(func(in *EntradaCalculo) { in.Regra.ICMS.Situacao = "20"; in.Regra.ICMS.Reducao = "50" })
	if r.ICMS.Base != "50.00" || r.ICMS.ValorFCP != "1.00" {
		t.Fatalf("CST 20: %+v", r.ICMS)
	}
	// O FCP do grupo vence a tabela (inclusive zero, para a venda de arma à Polícia).
	r = e(func(in *EntradaCalculo) { in.Regra.ICMS.AliquotaFCP = "0" })
	if r.ICMS.ValorFCP != "0.00" {
		t.Fatalf("override zero: %+v", r.ICMS)
	}
	r = e(func(in *EntradaCalculo) { in.Regra.ICMS.AliquotaFCP = "1" })
	if r.ICMS.ValorFCP != "1.00" {
		t.Fatalf("override 1: %+v", r.ICMS)
	}
	// Fora do alcance: Simples (CSOSN não leva FCP), outra UF, operação interestadual, CST sem ICMS próprio, NCM fora da tabela.
	for nome, mut := range map[string]func(*EntradaCalculo){
		"simples":       func(in *EntradaCalculo) { in.CRT = 1; in.Regra = regra("102", "49") },
		"outra UF":      func(in *EntradaCalculo) { in.UFOrigem = "SP" },
		"interestadual": func(in *EntradaCalculo) { in.Interestadual = true },
		"cst 40":        func(in *EntradaCalculo) { in.Regra = regra("40", "01") },
		"ncm fora":      func(in *EntradaCalculo) { in.NCM = "10063021" },
		"sem alíquota":  func(in *EntradaCalculo) { in.Regra.ICMS.Aliquota = "" },
	} {
		if got := e(mut).ICMS.ValorFCP; got != "0.00" {
			t.Errorf("%s: FECEP indevido %s", nome, got)
		}
	}
}
