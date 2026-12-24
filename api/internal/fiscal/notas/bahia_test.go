package notas

import "testing"

func TestBahiaCalculoRegimeNormal(t *testing.T) {
	for _, tc := range []struct{ cst, base, valor, st string }{{"00", "90.00", "18.45", "0.00"}, {"10", "90.00", "18.45", "7.38"}, {"20", "81.00", "16.61", "0.00"}, {"40", "0.00", "0.00", "0.00"}, {"41", "0.00", "0.00", "0.00"}, {"51", "81.00", "8.30", "0.00"}, {"60", "0.00", "0.00", "0.00"}, {"70", "81.00", "16.61", "9.22"}, {"90", "81.00", "16.61", "9.22"}} {
		t.Run(tc.cst, func(t *testing.T) {
			rg := regra(tc.cst, "01")
			rg.ICMS.Aliquota = "20.5"
			rg.ICMS.Reducao = "10"
			rg.ICMS.Diferimento = "50"
			rg.ICMS.AliquotaST = "20.5"
			rg.ICMS.MVA = "40"
			rg.PIS.Aliquota = "1.65"
			rg.COFINS.Aliquota = "7.6"
			r := CalcularItem(entrada(3, rg))
			if r.ICMS.Base != tc.base || r.ICMS.Valor != tc.valor || r.ICMS.ValorST != tc.st || r.PIS.Valor != "1.49" || r.COFINS.Valor != "6.84" {
				t.Fatalf("%+v", r)
			}
			f := &problemas{}
			_ = icmsParaMotor(NotaItem{Impostos: r}, f)
			if len(f.lista) > 0 {
				t.Fatal(f.lista)
			}
		})
	}
}
func TestBahiaDIFAL(t *testing.T) {
	rg := regra("00", "01")
	rg.ICMS.PartilhaInterestadual = true
	rg.ICMS.Aliquota = "12"
	rg.ICMS.AliquotaDestino = "20.5"
	rg.ICMS.AliquotaFCP = "2"
	e := entrada(3, rg)
	e.Interestadual = true
	e.ConsumidorFinal = true
	e.NaoContribuinte = true
	r := CalcularItem(e)
	if len(r.BloqueiosEmissao) > 0 || r.DIFAL == nil || r.DIFAL.ValorDestino != "7.65" || r.DIFAL.ValorFCP != "1.80" || r.ICMS.ValorFCP != "0.00" {
		t.Fatalf("%+v", r)
	}
	e.Regra.IPI = RegraIPI{Situacao: "50", Aliquota: "10"}
	r = CalcularItem(e)
	if r.ICMS.Base != "99.00" || r.ICMS.Valor != "11.88" || r.DIFAL.ValorDestino != "8.42" || r.DIFAL.ValorFCP != "1.98" {
		t.Fatalf("IPI no consumo final: %+v", r)
	}
}

func TestSTRetidaExigeAquisicao(t *testing.T) {
	for _, cst := range []string{"60", "500"} {
		crt := 3
		if cst == "500" {
			crt = 1
		}
		e := entrada(crt, regra(cst, "49"))
		r := CalcularItem(e)
		if len(r.BloqueiosEmissao) != 0 || r.ICMS.ValorSTRetido != "" || r.ICMS.BaseSTRetida != "" {
			t.Fatalf("sem os valores da aquisição não estima ST nem bloqueia: o grupo opcional sai omitido: %+v", r)
		}
		e.RetencaoST = &RetencaoST{Base: "120", Aliquota: "20.5", Valor: "14.6", Substituto: "10"}
		r = CalcularItem(e)
		if len(r.BloqueiosEmissao) > 0 || r.ICMS.BaseSTRetida != "120.00" || r.ICMS.ValorSTRetido != "14.60" || r.ICMS.ValorSubstituto != "10.00" {
			t.Fatalf("retencao: %+v", r)
		}
	}
}

func TestSTSemAliquotaBloqueiaEmissao(t *testing.T) {
	r := CalcularItem(entrada(3, regra("10", "01")))
	if len(r.BloqueiosEmissao) == 0 {
		t.Fatal("grupo modelo de ST sem alíquota não pode emitir")
	}
}

func TestAvisosNFCeBABloqueiaSemDocumento(t *testing.T) {
	cpf := &NotaDestinatario{Documento: "52998224725"}
	cpfEndereco := &NotaDestinatario{Documento: "52998224725", Logradouro: "Rua A", Numero: "10", CEP: "40020-000"}
	nfce := func(total string, presenca int, dest *NotaDestinatario) NotaFiscal {
		return NotaFiscal{Modelo: NFCe, Totais: NotaTotais{Total: total}, Presenca: presenca, Destinatario: dest}
	}
	for _, tc := range []struct {
		nome string
		n    NotaFiscal
		uf   string
		qtd  int
	}{
		{"499,99 sem documento passa", nfce("499.99", 1, nil), "BA", 0},
		{"500,00 sem documento bloqueia", nfce("500.00", 1, nil), "BA", 1},
		{"500,00 com CPF passa", nfce("500.00", 1, cpf), "BA", 0},
		{"500,00 com documento inválido bloqueia", nfce("500.00", 1, &NotaDestinatario{Documento: "11111111111"}), "BA", 1},
		{"entrega em domicílio sem documento bloqueia", nfce("20.00", 4, nil), "BA", 1},
		{"entrega em domicílio com CPF e sem endereço bloqueia", nfce("20.00", 4, cpf), "BA", 1},
		{"entrega em domicílio com CPF e endereço passa", nfce("20.00", 4, cpfEndereco), "BA", 0},
		{"entrega em domicílio com endereço e sem documento bloqueia", nfce("20.00", 4, &NotaDestinatario{Logradouro: "Rua A", Numero: "10", CEP: "40020000"}), "BA", 1},
		{"fora da Bahia a regra não vale", nfce("900.00", 4, nil), "SP", 0},
		{"NF-e não é NFC-e", NotaFiscal{Modelo: NFe, Totais: NotaTotais{Total: "900.00"}}, "BA", 0},
	} {
		if got := avisosNFCeBA(tc.n, tc.uf); len(got) != tc.qtd {
			t.Errorf("%s: %v", tc.nome, got)
		}
	}
}

func TestVersaoQRPadraoPorUF(t *testing.T) {
	tres := 3
	loja := FiscalConfig{UF: "BA"}
	if loja.versaoQRDaLoja(1, 0) != 2 || loja.versaoQRDaLoja(2, 0) != 2 {
		t.Fatal("BA usa o QR 2.00 até a homologação confirmar a 3.x")
	}
	loja.NFCe.QRVersaoHomologacao = &tres
	if loja.versaoQRDaLoja(2, 0) != 3 || loja.versaoQRDaLoja(1, 0) != 2 {
		t.Fatal("a escolha da loja vale só no ambiente dela")
	}
	if loja.versaoQRDaLoja(2, 2) != 2 {
		t.Fatal("a trava global vence a escolha da loja")
	}
	regrasPorUF["XX"] = RegrasUF{QRVersaoPadrao: 3}
	defer delete(regrasPorUF, "XX")
	if (FiscalConfig{UF: "XX"}).versaoQRDaLoja(1, 0) != 3 {
		t.Fatal("o padrão da UF vem de regrasPorUF")
	}
}
