package fiscal

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// notaValida: NF-e normal (CRT 3) com dois itens que exercitam ICMS, IPI, PIS, COFINS, ST, frete e desconto; todos os totais fecham.
func notaValida() Nota {
	return Nota{
		Modelo: 55, Serie: 1, Numero: 1, Ambiente: Homologacao, UF: "SP", Emissao: time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC),
		TipoOperacao: 1, Destino: 1, Finalidade: 1, ConsumidorFinal: 1, Presenca: 1, IndIntermed: &indIntermedZero, // B25c-10: saída normal com indPres 1 leva indIntermed 0
		Itens: []Item{
			{Codigo: "1", Descricao: "PRODUTO UM", NCM: "61091000", CFOP: "5102", Unidade: "UN", Quantidade: "3.0000", ValorUnitario: "33.3333333333", ValorTotal: "100.00",
				Frete: "5.00", Desconto: "10.00",
				ICMS: ICMS{CST: "00", Base: "95.00", Aliquota: "18.0000", Valor: "17.10"},
				IPI:  &IPI{CST: "50", Enquadramento: "999", Base: "100.00", Aliquota: "5.0000", Valor: "5.00"},
				PIS:  Contribuicao{CST: "01", Base: "77.90", Aliquota: "1.6500", Valor: "1.29"}, COFINS: Contribuicao{CST: "01", Base: "77.90", Aliquota: "7.6000", Valor: "5.92"}},
			{Codigo: "2", Descricao: "PRODUTO DOIS", NCM: "61091000", CFOP: "5405", Unidade: "UN", Quantidade: "2.0000", ValorUnitario: "50.0000000000", ValorTotal: "100.00", Seguro: "2.00", OutrasDespesas: "1.00",
				ICMS: ICMS{CST: "10", Base: "103.00", Aliquota: "12.0000", Valor: "12.36", ModalidadeBCST: "4", BaseST: "130.00", AliquotaST: "18.0000", ValorST: "11.04"},
				PIS:  Contribuicao{CST: "07"}, COFINS: Contribuicao{CST: "07"}},
		},
		Totais: Totais{BaseICMS: "198.00", ICMS: "29.46", BaseST: "130.00", ST: "11.04", Produtos: "200.00", Frete: "5.00", Seguro: "2.00", Desconto: "10.00", IPI: "5.00", PIS: "1.29", COFINS: "5.92", OutrasDespesas: "1.00",
			Nota: "214.04", ICMSDesonerado: "0.00", Tributos: "20.00"},
		Pagamentos: []Pagamento{{Meio: "01", Valor: "214.04"}},
	}
}

var indIntermedZero = 0

func notaNFCeValida() Nota {
	return Nota{
		Modelo: 65, Serie: 1, Numero: 1, Ambiente: Homologacao, UF: "SP", Emissao: time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC),
		TipoOperacao: 1, Destino: 1, Finalidade: 1, ConsumidorFinal: 1, Presenca: 1, IndIntermed: &indIntermedZero,
		Itens: []Item{{Codigo: "1", Descricao: "BALA", NCM: "17049020", CFOP: "5102", Unidade: "UN", Quantidade: "4.0000", ValorUnitario: "2.5000000000", ValorTotal: "10.00",
			ICMS: ICMS{CSOSN: "102"}, PIS: Contribuicao{CST: "49", Base: "0.00", Aliquota: "0.0000", Valor: "0.00"}, COFINS: Contribuicao{CST: "49", Base: "0.00", Aliquota: "0.0000", Valor: "0.00"}}},
		Totais:     Totais{Produtos: "10.00", Nota: "10.00"},
		Pagamentos: []Pagamento{{Meio: "01", Valor: "20.00"}},
	}
}

func TestValidarNotaAceitaNotasBoas(t *testing.T) {
	if err := ValidarNota(notaValida()); err != nil {
		t.Fatalf("NF-e válida recusada: %v", err)
	}
	n := notaNFCeValida()
	n.Totais.Troco = "10.00"
	if err := ValidarNota(n); err != nil {
		t.Fatalf("NFC-e válida (com troco) recusada: %v", err)
	}
	n = notaNFCeValida()
	n.Pagamentos = []Pagamento{{Meio: "01", Valor: "4.00"}, {Meio: "04", Valor: "6.00"}}
	if err := ValidarNota(n); err != nil {
		t.Fatalf("NFC-e com dois pagamentos recusada: %v", err)
	}
	// Tolerância de R$ 0,01 em vProd = qCom × vUnCom (arredondamento de vUnCom com 10 casas).
	n = notaValida()
	n.Itens[0].ValorTotal = "99.99"
	n.Totais.Produtos, n.Totais.Nota = "199.99", "214.03"
	n.Pagamentos[0].Valor = "214.03"
	if err := ValidarNota(n); err != nil {
		t.Fatalf("vProd dentro da tolerância de 1 centavo recusado: %v", err)
	}
	// NF-e sem pagamento: meio 90 com valor zero.
	n = notaValida()
	n.Pagamentos = []Pagamento{{Meio: "90", Valor: "0.00"}}
	if err := ValidarNota(n); err != nil {
		t.Fatalf("NF-e sem pagamento recusada: %v", err)
	}
	// NF-e a prazo: meio 91 (pagamento posterior, NT 2025.001 v1.03) com valor zero.
	n = notaValida()
	n.Pagamentos = []Pagamento{{Meio: "91", Valor: "0.00"}}
	if err := ValidarNota(n); err != nil {
		t.Fatalf("NF-e com pagamento posterior (91) recusada: %v", err)
	}
}

func TestValidarNotaRegras(t *testing.T) {
	casos := []struct {
		nome  string
		ajus  func(n *Nota)
		falha string // trecho esperado na mensagem
	}{
		{"vProd diferente de qCom×vUnCom", func(n *Nota) { n.Itens[0].ValorTotal = "100.02" }, "vProd (100.02) difere de quantidade × valor unitário"},
		{"quantidade zero", func(n *Nota) { n.Itens[0].Quantidade = "0" }, "a quantidade deve ser maior que zero"},
		{"valor não numérico", func(n *Nota) { n.Itens[0].Frete = "abc" }, "não é um número"},
		{"valor negativo", func(n *Nota) { n.Itens[0].Desconto = "-1.00" }, "não pode ser negativo"},
		{"xProd longo", func(n *Nota) { n.Itens[0].Descricao = strings.Repeat("A", 121) }, "de 1 a 120 caracteres"},
		{"xProd vazio", func(n *Nota) { n.Itens[0].Descricao = " " }, "de 1 a 120 caracteres"},
		{"NCM curto", func(n *Nota) { n.Itens[0].NCM = "6109" }, "NCM deve ter 8 dígitos"},
		{"CFOP não combina com idDest", func(n *Nota) { n.Destino = 2 }, "não é compatível com a operação (idDest 2)"},
		{"mais de 990 itens", func(n *Nota) {
			for len(n.Itens) < 991 {
				n.Itens = append(n.Itens, n.Itens[0])
			}
		}, "o máximo é 990"},
		{"vICMS ≠ vBC×pICMS", func(n *Nota) { n.Itens[0].ICMS.Valor = "17.20" }, "(ICMS): o valor (17.20) não confere com base × alíquota"},
		{"vIPI ≠ base×alíquota", func(n *Nota) { n.Itens[0].IPI.Valor = "5.50" }, "(IPI): o valor (5.50)"},
		{"vPIS ≠ base×alíquota", func(n *Nota) { n.Itens[0].PIS.Valor = "1.50" }, "(PIS): o valor (1.50)"},
		{"vCOFINS ≠ base×alíquota", func(n *Nota) { n.Itens[0].COFINS.Valor = "6.50" }, "(COFINS): o valor (6.50)"},
		{"total vProd", func(n *Nota) { n.Totais.Produtos = "199.00" }, "vProd do total informado (199.00) difere da soma dos itens (200.00)"},
		{"total vDesc", func(n *Nota) { n.Totais.Desconto = "0.00" }, "vDesc do total"},
		{"total vFrete", func(n *Nota) { n.Totais.Frete = "0.00" }, "vFrete do total"},
		{"total vSeg", func(n *Nota) { n.Totais.Seguro = "0.00" }, "vSeg do total"},
		{"total vOutro", func(n *Nota) { n.Totais.OutrasDespesas = "0.00" }, "vOutro do total"},
		{"total vBC", func(n *Nota) { n.Totais.BaseICMS = "100.00" }, "vBC do total"},
		{"total vICMS", func(n *Nota) { n.Totais.ICMS = "29.47" }, "vICMS do total"},
		{"total vBCST", func(n *Nota) { n.Totais.BaseST = "0.00" }, "vBCST do total"},
		{"total vST", func(n *Nota) { n.Totais.ST = "11.05" }, "vST do total"},
		{"total vIPI", func(n *Nota) { n.Totais.IPI = "0.00" }, "vIPI do total"},
		{"total vPIS", func(n *Nota) { n.Totais.PIS = "0.00" }, "vPIS do total"},
		{"total vCOFINS", func(n *Nota) { n.Totais.COFINS = "0.00" }, "vCOFINS do total"},
		{"total vFCP", func(n *Nota) { n.Totais.FCP = "1.00" }, "vFCP do total"},
		{"vNF fora da fórmula", func(n *Nota) { n.Totais.Nota = "214.05"; n.Pagamentos[0].Valor = "214.05" }, "vNF (214.05) difere da fórmula"},
		{"vTotTrib negativo", func(n *Nota) { n.Totais.Tributos = "-1.00" }, "vTotTrib"},
		{"desoneração sem itens", func(n *Nota) { n.Totais.ICMSDesonerado = "1.00" }, "vICMSDeson do total"},
		{"pagamentos menores que vNF", func(n *Nota) { n.Pagamentos[0].Valor = "200.00" }, "soma dos pagamentos (200.00) é menor que o valor da nota (214.04)"},
		{"sem pagamento", func(n *Nota) { n.Pagamentos = nil }, "ao menos um pagamento"},
		{"meio 91 com valor", func(n *Nota) { n.Pagamentos = []Pagamento{{Meio: "91", Valor: "1.00"}} }, "meio de pagamento 91 (pagamento posterior) deve ter valor zero"},
		{"meio 90 com valor", func(n *Nota) { n.Pagamentos = []Pagamento{{Meio: "90", Valor: "1.00"}} }, "meio de pagamento 90 (sem pagamento) deve ter valor zero"},
		{"IBSCBSTot ausente", func(n *Nota) {
			n.Itens[0].IBSCBS = &IBSCBS{CST: "000", Classificacao: "000001", Grupo: grupoIBS()}
		}, "não tem o total IBSCBSTot"},
		{"IBSCBSTot sem itens", func(n *Nota) { n.Totais.IBSCBS = &IBSCBSTotais{} }, "nenhum item tem os valores de IBS/CBS"},
		{"vIBS ≠ UF+Mun", func(n *Nota) {
			g := grupoIBS()
			g.ValorIBS = "0.50"
			n.Itens[0].IBSCBS = &IBSCBS{CST: "000", Classificacao: "000001", Grupo: g}
			n.Totais.IBSCBS = totaisIBS()
		}, "vIBS (0.50) difere de vIBSUF + vIBSMun"},
		{"IBSCBSTot ≠ itens", func(n *Nota) {
			n.Itens[0].IBSCBS = &IBSCBS{CST: "000", Classificacao: "000001", Grupo: grupoIBS()}
			t := totaisIBS()
			t.CBS = "0.01"
			t.Base = "1.00"
			n.Totais.IBSCBS = t
		}, "vCBS do total"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			n := notaValida()
			c.ajus(&n)
			err := ValidarNota(n)
			var ev *ErroValidacao
			if !errors.As(err, &ev) {
				t.Fatalf("esperava *ErroValidacao, veio %v", err)
			}
			if !strings.Contains(err.Error(), c.falha) {
				t.Fatalf("faltou %q em:\n%s", c.falha, err)
			}
		})
	}
}

func grupoIBS() *IBSCBSGrupo {
	return &IBSCBSGrupo{Base: "100.00", IBSUF: IBSCBSTributo{Aliquota: "0.10", Valor: "0.10"}, IBSMun: IBSCBSTributo{Aliquota: "0.00", Valor: "0.00"}, CBS: IBSCBSTributo{Aliquota: "0.90", Valor: "0.90"}, ValorIBS: "0.10"}
}
func totaisIBS() *IBSCBSTotais {
	return &IBSCBSTotais{Base: "100.00", IBSUF: "0.10", IBSMun: "0.00", IBS: "0.10", CBS: "0.90", DifIBSUF: "0.00", DifIBSMun: "0.00", DifCBS: "0.00"}
}

func TestValidarNotaIBSCBSFechando(t *testing.T) {
	n := notaValida()
	n.Itens[0].IBSCBS = &IBSCBS{CST: "000", Classificacao: "000001", Grupo: grupoIBS()}
	n.Totais.IBSCBS = &IBSCBSTotais{Base: "100.00", IBSUF: "0.10", IBSMun: "0.00", IBS: "0.10", CBS: "0.90", DifIBSUF: "0.00", DifIBSMun: "0.00", DifCBS: "0.00"}
	if err := ValidarNota(n); err != nil {
		t.Fatalf("IBS/CBS fechando recusado: %v", err)
	}
	// O vNF não muda com IBS/CBS (NT 2025.002): somar o IBS/CBS ao vNF é divergência.
	n.Totais.Nota = "215.04"
	n.Pagamentos[0].Valor = "215.04"
	if err := ValidarNota(n); err == nil || !strings.Contains(err.Error(), "vNF") {
		t.Fatalf("vNF com IBS/CBS somado deveria divergir: %v", err)
	}
}

func TestValidarNotaListaTodasAsDivergencias(t *testing.T) {
	n := notaValida()
	n.Itens[0].ValorTotal = "1.00"
	n.Totais.Nota = "1.00"
	n.Totais.BaseICMS = "0.00"
	var ev *ErroValidacao
	if !errors.As(ValidarNota(n), &ev) || len(ev.Divergencias) < 3 {
		t.Fatalf("deveria listar várias divergências, veio %+v", ev)
	}
}

func TestValidarNotaNFCe(t *testing.T) {
	casos := []struct {
		nome  string
		ajus  func(n *Nota)
		falha string
	}{
		{"idDest interestadual", func(n *Nota) { n.Destino = 2; n.Itens[0].CFOP = "6102" }, "é válida apenas em operação interna"},
		{"entrada", func(n *Nota) { n.TipoOperacao = 0 }, "só documenta saída"},
		{"não é consumidor final", func(n *Nota) { n.ConsumidorFinal = 0 }, "consumidor final"},
		{"finalidade de devolução", func(n *Nota) { n.Finalidade = 4 }, "finalidade normal"},
		{"indPres zero", func(n *Nota) { n.Presenca = 0 }, "exige indPres"},
		{"indPres pela internet", func(n *Nota) { n.Presenca = 2 }, "exige indPres"},
		{"entrega sem endereço", func(n *Nota) { n.Presenca = 4 }, "entrega em domicílio"},
		{"com IE do destinatário", func(n *Nota) { n.Destinatario = &Destinatario{Documento: "12345678909", IE: "123456", IndicadorIE: 1} }, "não aceita inscrição estadual"},
		{"destinatário contribuinte", func(n *Nota) { n.Destinatario = &Destinatario{Documento: "12345678909", IndicadorIE: 2} }, "não contribuinte"},
		{"data de saída", func(n *Nota) { n.DataSaida = time.Now() }, "dhSaiEnt"},
		{"DIFAL", func(n *Nota) { n.Itens[0].DIFAL = &DIFAL{} }, "NFC-e não tem DIFAL"},
		{"sem pagamento", func(n *Nota) { n.Pagamentos = []Pagamento{{Meio: "90", Valor: "0.00"}} }, "menor que o valor da nota"},
		{"pagamento menor", func(n *Nota) { n.Pagamentos[0].Valor = "9.99" }, "menor que o valor da nota"},
		// O troco exato é regra só da NFC-e (na NF-e basta Σ vPag ≥ vNF; ver TestValidarNotaExcecoesDeRegra).
		{"troco sem excesso", func(n *Nota) { n.Totais.Troco = "5.00" }, "troco informado (5.00)"},
		{"excesso sem troco", func(n *Nota) { n.Totais.Troco = "0.00" }, "troco informado (0.00)"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			n := notaNFCeValida()
			n.Totais.Troco = "10.00"
			if c.nome == "pagamento menor" || c.nome == "sem pagamento" {
				n.Totais.Troco = ""
			}
			c.ajus(&n)
			err := ValidarNota(n)
			if err == nil || !strings.Contains(err.Error(), c.falha) {
				t.Fatalf("faltou %q em: %v", c.falha, err)
			}
		})
	}
	// Entrega em domicílio com endereço é válida; consumidor sem identificação também.
	n := notaNFCeValida()
	n.Totais.Troco = "10.00"
	n.Presenca = 4
	n.Destinatario = &Destinatario{Documento: "12345678909", IndicadorIE: 9, Endereco: &Endereco{Logradouro: "Rua"}}
	if err := ValidarNota(n); err != nil {
		t.Fatalf("NFC-e com entrega e endereço recusada: %v", err)
	}
}

// Revisão X-17: regras que não podem barrar venda legítima (a SEFAZ decide o resto).
func TestValidarNotaExcecoesDeRegra(t *testing.T) {
	// CFOP 5929/6929 não acompanham idDest.
	for _, c := range []struct {
		cfop    string
		destino int
	}{{"6929", 1}, {"5929", 2}} {
		n := notaValida()
		n.Destino = c.destino
		n.Itens[0].CFOP = c.cfop
		n.Itens[1].CFOP = c.cfop
		if err := ValidarNota(n); err != nil && strings.Contains(err.Error(), "não é compatível com a operação") {
			t.Fatalf("CFOP %s com idDest %d não deveria divergir: %v", c.cfop, c.destino, err)
		}
	}
	// ...mas um CFOP comum fora do lugar continua barrado.
	n := notaValida()
	n.Itens[0].CFOP = "6102"
	if err := ValidarNota(n); err == nil || !strings.Contains(err.Error(), "não é compatível com a operação") {
		t.Fatalf("CFOP 6102 em operação interna deveria divergir: %v", err)
	}

	// NF-e: basta Σ vPag ≥ vNF; o troco exato só é regra da NFC-e.
	n = notaValida()
	n.Pagamentos[0].Valor = "250.00"
	n.Totais.Troco = "0.00"
	if err := ValidarNota(n); err != nil {
		t.Fatalf("NF-e com pagamento maior e troco diferente recusada: %v", err)
	}
	n.Pagamentos[0].Valor = "200.00"
	if err := ValidarNota(n); err == nil || !strings.Contains(err.Error(), "menor que o valor da nota") {
		t.Fatalf("NF-e com pagamento menor deveria divergir: %v", err)
	}
	nc := notaNFCeValida()
	nc.Totais.Troco = "0.00"
	if err := ValidarNota(nc); err == nil || !strings.Contains(err.Error(), "troco informado") {
		t.Fatalf("NFC-e com troco errado deveria divergir: %v", err)
	}

	// finNFe 2/3 (complementar/ajuste): qCom e vProd não seguem a regra de quantidade positiva nem de qCom × vUnCom.
	for _, fin := range []int{2, 3} {
		n = notaValida()
		n.Finalidade = fin
		n.Itens[0].Quantidade = "0"
		n.Itens[0].ValorUnitario = "0"
		if err := ValidarNota(n); err != nil && (strings.Contains(err.Error(), "quantidade deve ser maior") || strings.Contains(err.Error(), "difere de quantidade")) {
			t.Fatalf("finNFe %d não deveria aplicar as regras de qCom/vProd: %v", fin, err)
		}
	}
	n = notaValida()
	n.Itens[0].Quantidade = "0"
	if err := ValidarNota(n); err == nil || !strings.Contains(err.Error(), "quantidade deve ser maior") {
		t.Fatalf("finNFe 1 com qCom zero deveria divergir: %v", err)
	}

	// Quantidade grande com vUnCom de 6 casas: 50000 × 0,333333 = 16666,65; vProd 16666,67 (arredondamento do vUnCom) passa;
	// um erro de verdade (R$ 1) continua barrado.
	n = notaValida()
	n.Itens[0] = Item{Codigo: "9", Descricao: "GRANEL", NCM: "61091000", CFOP: "5102", Unidade: "KG", Quantidade: "50000.0000", ValorUnitario: "0.333333", ValorTotal: "16666.67",
		ICMS: ICMS{CSOSN: "102"}, PIS: Contribuicao{CST: "07"}, COFINS: Contribuicao{CST: "07"}}
	n.Itens = n.Itens[:1]
	n.Totais = Totais{Produtos: "16666.67", Nota: "16666.67"}
	n.Pagamentos = []Pagamento{{Meio: "01", Valor: "16666.67"}}
	if err := ValidarNota(n); err != nil {
		t.Fatalf("grande quantidade com vUnCom de 6 casas recusada: %v", err)
	}
	n.Itens[0].ValorTotal = "16667.68"
	n.Totais = Totais{Produtos: "16667.68", Nota: "16667.68"}
	n.Pagamentos[0].Valor = "16667.68"
	if err := ValidarNota(n); err == nil || !strings.Contains(err.Error(), "difere de quantidade") {
		t.Fatalf("vProd errado em R$ 1 deveria divergir: %v", err)
	}
}

func TestValidarNotaRTCPorItem(t *testing.T) {
	n := notaValida()
	grupo := grupoIBS()
	grupo.CBS = IBSCBSTributo{
		Aliquota: "0.90", PRedAliq: "50.00", PAliqEfet: "0.45",
		PDif: "20.00", VDif: "0.09", Valor: "0.36",
	}
	n.Itens[0].IBSCBS = &IBSCBS{CST: "200", Classificacao: "200001", Grupo: grupo}
	n.Totais.IBSCBS = totaisIBS()
	n.Totais.IBSCBS.CBS, n.Totais.IBSCBS.DifCBS = "0.36", "0.09"
	n.Itens[0].IS = &ImpostoSeletivo{Base: "100.00", Aliquota: "5.00", Valor: "5.00"}
	n.Totais.IS = "5.00"
	if err := ValidarNota(n); err != nil {
		t.Fatalf("RTC fechando: %v", err)
	}

	// IS ad rem pela UB11-10 da NT 2025.002 v1.53, ao pé da letra: 100,00 × 5/100 + 2 × 10,00/100 = 5,20.
	n.Itens[0].IS.AliquotaEspecifica = "10.00"
	n.Itens[0].IS.QuantidadeTributavel = "2"
	n.Itens[0].IS.Valor, n.Totais.IS = "5.20", "5.20"
	if err := ValidarNota(n); err != nil {
		t.Fatalf("IS com parcela específica: %v", err)
	}
	// Sem dividir a alíquota específica por 100 (5,00 + 2 × 10,00 = 25,00) a conferência recusa.
	n.Itens[0].IS.Valor, n.Totais.IS = "25.00", "25.00"
	if err := ValidarNota(n); err == nil || !strings.Contains(err.Error(), "vIS (25.00) difere do cálculo do Imposto Seletivo (5.20)") {
		t.Fatalf("ad rem sem dividir por 100 deveria divergir: %v", err)
	}
	// Tolerância de 0,01 da observação 2 da UB11-10.
	n.Itens[0].IS.Valor, n.Totais.IS = "5.21", "5.21"
	if err := ValidarNota(n); err != nil {
		t.Fatalf("IS ad rem dentro da tolerância: %v", err)
	}
	n.Itens[0].IS.AliquotaEspecifica = ""

	// Mesmo com o total correto por soma, o valor errado no item deve ser recusado.
	grupo.CBS.Valor, n.Totais.IBSCBS.CBS = "0.40", "0.40"
	n.Itens[0].IS.Valor, n.Totais.IS = "6.00", "6.00"
	err := ValidarNota(n)
	for _, esperado := range []string{"CBS", "vIS"} {
		if err == nil || !strings.Contains(err.Error(), esperado) {
			t.Fatalf("faltou divergência de %s: %v", esperado, err)
		}
	}

	n.Itens[0].IS.Valor, n.Totais.IS = "5.00", "6.00"
	if err := ValidarNota(n); err == nil || !strings.Contains(err.Error(), "vIS do total") {
		t.Fatalf("faltou divergência do total de IS: %v", err)
	}
}
