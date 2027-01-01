package fiscal

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

// notaNFeSimples: NF-e de um item, CSOSN 102, que fecha todos os totais e não tem ST (base dos casos da RV 805).
func notaNFeSimples() Nota {
	n := notaNFCeValida()
	n.Modelo = 55
	n.Pagamentos = []Pagamento{{Meio: "01", Valor: "10.00"}}
	return n
}

// chaveDoModelo monta uma chave de acesso do modelo pedido, com dígito verificador correto (módulo 11, como em
// sefaz.DigitoVerificador; o pacote sefaz importa este, por isso o cálculo fica aqui).
func chaveDoModelo(mod string) string {
	base := "35261112345678000195" + mod + "001000000001100000001"
	soma, peso := 0, 2
	for i := len(base) - 1; i >= 0; i-- {
		soma += int(base[i]-'0') * peso
		if peso++; peso == 10 {
			peso = 2
		}
	}
	dv := 11 - soma%11
	if dv >= 10 {
		dv = 0
	}
	return base + strconv.Itoa(dv)
}

func TestValidarNotaRegrasNT(t *testing.T) {
	semIE := func(uf string) func(n *Nota) {
		return func(n *Nota) {
			n.Destinatario = &Destinatario{Documento: "12345678909", Nome: "CLIENTE", IndicadorIE: 2, Endereco: &Endereco{UF: uf}}
		}
	}
	apos679 := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	casos := []struct {
		nome  string
		base  func() Nota
		ajus  func(n *Nota)
		falha string // vazio = a nota passa
	}{
		// 805: indIEDest 2 em UF da lista (BA inclusa).
		{"805 isento na BA", notaNFeSimples, func(n *Nota) { n.UF = "BA"; semIE("BA")(n) }, "rejeição 805"},
		{"805 isento em SP", notaNFeSimples, semIE("SP"), "rejeição 805"},
		{"805 isento só com a UF do emitente (sem endereço)", notaNFeSimples, func(n *Nota) {
			n.UF = "BA"
			n.Destinatario = &Destinatario{Documento: "12345678909", IndicadorIE: 2}
		}, "rejeição 805"},
		{"805 UF fora da lista (PR)", notaNFeSimples, semIE("PR"), ""},
		{"805 contribuinte (indIEDest 1) na BA", notaNFeSimples, func(n *Nota) {
			n.Destinatario = &Destinatario{Documento: "12345678000195", IE: "123456", IndicadorIE: 1, Endereco: &Endereco{UF: "BA"}}
		}, ""},
		{"805 isento com CSOSN 300 passa", notaNFeSimples, func(n *Nota) { semIE("BA")(n); n.Itens[0].ICMS = ICMS{CSOSN: "300"} }, ""},
		{"805 isento com CST 40 passa", notaNFeSimples, func(n *Nota) { semIE("BA")(n); n.Itens[0].ICMS = ICMS{CST: "40"} }, ""},
		{"805 isento com ST passa", notaValida, func(n *Nota) { semIE("BA")(n) }, ""},
		{"805 NFC-e não confere (modelo 65)", notaNFCeValida, func(n *Nota) {
			n.Destinatario = &Destinatario{Documento: "12345678909", IndicadorIE: 2, Endereco: &Endereco{UF: "BA"}}
		}, "não contribuinte"}, // só a regra própria da NFC-e; sem a 805
		// 750: NFC-e acima de R$ 10.000,00 sem destinatário.
		{"750 NFC-e acima de 10 mil sem destinatário", notaNFCeValida, func(n *Nota) {
			n.Totais.Produtos, n.Totais.Nota = "10000.01", "10000.01"
			n.Itens[0].ValorTotal = "10000.01"
			n.Itens[0].ValorUnitario = "2500.0025"
			n.Pagamentos[0].Valor = "10000.01"
		}, "rejeição 750"},
		{"750 NFC-e acima de 10 mil com CPF", notaNFCeValida, func(n *Nota) {
			n.Totais.Produtos, n.Totais.Nota = "10000.01", "10000.01"
			n.Itens[0].ValorTotal, n.Itens[0].ValorUnitario = "10000.01", "2500.0025"
			n.Pagamentos[0].Valor = "10000.01"
			n.Destinatario = &Destinatario{Documento: "12345678909", IndicadorIE: 9}
		}, ""},
		{"750 NFC-e de exatos 10 mil sem destinatário passa", notaNFCeValida, func(n *Nota) {
			n.Totais.Produtos, n.Totais.Nota = "10000.00", "10000.00"
			n.Itens[0].ValorTotal, n.Itens[0].ValorUnitario = "10000.00", "2500.0000"
			n.Pagamentos[0].Valor = "10000.00"
		}, ""},
		// 255: devolução com mais de uma chave no cabeçalho.
		{"255 devolução com duas chaves", notaNFeSimples, func(n *Nota) {
			n.Finalidade = 4
			n.NFeReferenciadas = []string{chaveDoModelo("55"), chaveDoModelo("55")}
		}, "rejeição 255"},
		{"255 devolução com uma chave passa", notaNFeSimples, func(n *Nota) {
			n.Finalidade = 4
			n.NFeReferenciadas = []string{chaveDoModelo("55")}
		}, ""},
		// 679: NF-e de saída referenciando NFC-e (65) ou CF-e (59) a partir de 14/12/2026.
		{"679 NF-e de saída com NFC-e referenciada", notaNFeSimples, func(n *Nota) { n.Emissao = apos679; n.NFeReferenciadas = []string{chaveDoModelo("65")} }, "referencia uma NFC-e"},
		{"679 NF-e de saída com CF-e referenciado", notaNFeSimples, func(n *Nota) { n.Emissao = apos679; n.NFeReferenciadas = []string{chaveDoModelo("59")} }, "referencia uma CF-e"},
		{"679 antes de 14/12/2026 ainda passa em produção", notaNFeSimples, func(n *Nota) {
			n.Ambiente = Producao
			n.NFeReferenciadas = []string{chaveDoModelo("65")}
		}, ""},
		{"679 devolução pode referenciar NFC-e", notaNFeSimples, func(n *Nota) {
			n.Emissao, n.Finalidade = apos679, 4
			n.NFeReferenciadas = []string{chaveDoModelo("65")}
		}, ""},
		{"679 complementar pode referenciar NFC-e", notaNFeSimples, func(n *Nota) {
			n.Emissao, n.Finalidade = apos679, 2
			n.Itens[0].ValorTotal = "10.00"
			n.NFeReferenciadas = []string{chaveDoModelo("65")}
		}, ""},
		{"679 NF-e referenciando NF-e (55) passa", notaNFeSimples, func(n *Nota) { n.Emissao = apos679; n.NFeReferenciadas = []string{chaveDoModelo("55")} }, ""},
		{"679 NF-e de entrada não confere", notaNFeSimples, func(n *Nota) {
			n.Emissao, n.TipoOperacao = apos679, 0
			n.NFeReferenciadas = []string{chaveDoModelo("65")}
		}, ""},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			n := c.base()
			c.ajus(&n)
			err := ValidarNota(n)
			if c.falha == "" {
				if err != nil {
					t.Fatalf("nota válida recusada: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.falha) {
				t.Fatalf("esperava a divergência %q, veio: %v", c.falha, err)
			}
		})
	}
}

func TestNT2026002ReferenciasCupom(t *testing.T) {
	inicio := time.Date(2026, 12, 14, 3, 0, 0, 0, time.UTC)
	for _, caso := range []struct {
		nome, modelo, cfop      string
		tipo, finalidade, tpImp int
		emissao                 time.Time
		rejeita375, rejeita679  bool
		ambiente                Ambiente
	}{
		{"antes da vigência", "65", "5929", 1, 1, 0, inicio.Add(-time.Second), false, false, 0},
		{"duas regras", "65", "5929", 1, 1, 0, inicio, true, true, 0},
		{"CFOP interestadual em complementar", "65", "6929", 1, 2, 0, inicio, true, false, 0},
		{"CFOP em devolução", "65", "5929", 1, 4, 0, inicio, true, false, 0},
		{"CFOP em entrada", "65", "5929", 0, 1, 0, inicio, true, false, 0},
		{"CF-e só rejeita 679", "59", "5929", 1, 1, 0, inicio, false, true, 0},
		{"NFC-e com CFOP comum só rejeita 679", "65", "5102", 1, 1, 0, inicio, false, true, 0},
		{"NF-e tipo 2", "55", "5102", 1, 1, 6, inicio, false, true, 0},
		{"NF-e tipo 2 em devolução", "55", "5102", 1, 4, 6, inicio, false, false, 0},
		{"NF-e tipo 1", "55", "5102", 1, 1, 1, inicio, false, false, 0},
		{"NF-e sem XML conhecido", "55", "5102", 1, 1, 0, inicio, false, false, 0},
		// Homologação aplica antes (NT 2026.002, coluna de teste).
		{"homologação: NFC-e desde 01/07/2026", "65", "5102", 1, 1, 0, time.Date(2026, 7, 1, 3, 0, 0, 0, time.UTC), false, true, Homologacao},
		{"homologação: antes de 01/07/2026", "65", "5102", 1, 1, 0, time.Date(2026, 7, 1, 2, 59, 59, 0, time.UTC), false, false, Homologacao},
		{"homologação: I08-180 só desde 01/09/2026", "65", "5929", 1, 1, 0, time.Date(2026, 8, 31, 12, 0, 0, 0, time.UTC), false, true, Homologacao},
		{"homologação: I08-180 em 01/09/2026", "65", "5929", 1, 1, 0, time.Date(2026, 9, 1, 3, 0, 0, 0, time.UTC), true, true, Homologacao},
		{"homologação: tipo 2 antes de 01/09/2026", "55", "5102", 1, 1, 6, time.Date(2026, 8, 31, 12, 0, 0, 0, time.UTC), false, false, Homologacao},
		{"homologação: tipo 2 em 01/09/2026", "55", "5102", 1, 1, 6, time.Date(2026, 9, 1, 3, 0, 0, 0, time.UTC), false, true, Homologacao},
	} {
		t.Run(caso.nome, func(t *testing.T) {
			n := notaNFeSimples()
			n.Emissao, n.TipoOperacao, n.Finalidade = caso.emissao, caso.tipo, caso.finalidade
			n.Ambiente = Producao
			if caso.ambiente != 0 {
				n.Ambiente = caso.ambiente
			}
			n.Itens[0].CFOP = caso.cfop
			chave := chaveDoModelo(caso.modelo)
			n.NFeReferenciadas = []string{chave}
			if caso.tpImp != 0 {
				n.OrigensDFe = map[string]OrigemDFe{chave: {TipoImpressao: caso.tpImp}}
			}
			err := ValidarNota(n)
			msg := ""
			if err != nil {
				msg = err.Error()
			}
			if strings.Contains(msg, "I08-180") != caso.rejeita375 || strings.Contains(msg, "BA02-35") != caso.rejeita679 {
				t.Fatalf("esperava 375=%v e 679=%v, veio: %s", caso.rejeita375, caso.rejeita679, msg)
			}
		})
	}
}

// CV-02: indIntermed e infIntermed (NT 2020.006).
func TestValidarIntermediador(t *testing.T) {
	um, zero := 1, 0
	inter := &Intermediador{CNPJ: "03007331000141", IDCadastro: "LOJA-1"}
	casos := []struct {
		nome  string
		ajus  func(n *Nota)
		falha string
	}{
		{"sem indicador em atendimento sem campo (0)", func(n *Nota) {
			n.Presenca = 0
			n.IndIntermed = nil
		}, ""},
		{"sem indicador com indPres 1 em saída normal (434)", func(n *Nota) {
			n.Presenca, n.TipoOperacao, n.Finalidade = 1, 1, 1
			n.IndIntermed = nil
		}, "rejeição 434"},
		{"sem indicador com indPres 2 em saída normal (434)", func(n *Nota) {
			n.Presenca, n.TipoOperacao, n.Finalidade = 2, 1, 1
			n.IndIntermed = nil
		}, "rejeição 434"},
		{"sem indicador com indPres 5 passa", func(n *Nota) {
			n.Presenca, n.TipoOperacao, n.Finalidade = 5, 1, 1
			n.IndIntermed = nil
		}, ""},
		{"sem indicador em finalidade complementar passa", func(n *Nota) {
			n.Presenca, n.TipoOperacao, n.Finalidade = 1, 1, 2
			n.IndIntermed = nil
		}, ""},
		{"sem indicador em entrada passa", func(n *Nota) {
			n.Presenca, n.TipoOperacao, n.Finalidade = 1, 0, 1
			n.IndIntermed = nil
		}, ""},
		{"sem indicador com todos os CFOP da exceção", func(n *Nota) {
			n.Presenca, n.TipoOperacao, n.Finalidade, n.IndIntermed = 1, 1, 1, nil
			for i := range n.Itens {
				n.Itens[i].CFOP = "5258"
			}
		}, ""},
		{"indicador em indPres 1 (presencial)", func(n *Nota) { n.Presenca, n.IndIntermed = 1, &zero }, ""},
		{"indicador 0 em operação não presencial", func(n *Nota) { n.Presenca, n.IndIntermed = 2, &zero }, ""},
		{"indicador 1 com grupo", func(n *Nota) { n.Presenca, n.IndIntermed, n.Intermediador = 2, &um, inter }, ""},
		{"indicador 1 em entrega a domicílio (4) e outros (9)", func(n *Nota) { n.Presenca, n.IndIntermed, n.Intermediador = 9, &um, inter }, ""},
		{"indicador com indPres 0 (435)", func(n *Nota) { n.Presenca, n.IndIntermed = 0, &zero }, "rejeição 435"},
		{"indicador em presencial fora do estabelecimento (435)", func(n *Nota) { n.Presenca, n.IndIntermed, n.Intermediador = 5, &um, inter }, "rejeição 435"},
		{"indicador 1 sem grupo", func(n *Nota) { n.Presenca, n.IndIntermed = 2, &um }, "exige o CNPJ e o identificador"},
		{"indicador 0 com grupo", func(n *Nota) { n.Presenca, n.IndIntermed, n.Intermediador = 2, &zero, inter }, "não pode trazer o grupo"},
		{"grupo sem indicador", func(n *Nota) { n.Presenca, n.IndIntermed, n.Intermediador = 2, nil, inter }, "só pode ser informado com o indicador"},
		{"indicador fora de 0 e 1", func(n *Nota) { two := 2; n.Presenca, n.IndIntermed = 2, &two }, "deve ser 0"},
		{"CNPJ inválido", func(n *Nota) {
			n.Presenca, n.IndIntermed, n.Intermediador = 2, &um, &Intermediador{CNPJ: "123", IDCadastro: "LOJA-1"}
		}, "CNPJ do intermediador inválido"},
		{"identificador curto", func(n *Nota) {
			n.Presenca, n.IndIntermed, n.Intermediador = 2, &um, &Intermediador{CNPJ: "03007331000141", IDCadastro: "X"}
		}, "idCadIntTran"},
		{"identificador longo", func(n *Nota) {
			n.Presenca, n.IndIntermed, n.Intermediador = 2, &um, &Intermediador{CNPJ: "03007331000141", IDCadastro: strings.Repeat("A", 61)}
		}, "idCadIntTran"},
	}
	for _, cs := range casos {
		t.Run(cs.nome, func(t *testing.T) {
			n := notaNFeSimples()
			cs.ajus(&n)
			err := ValidarNota(n)
			if cs.falha == "" {
				if err != nil {
					t.Fatalf("esperava passar: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), cs.falha) {
				t.Fatalf("esperava %q, veio %v", cs.falha, err)
			}
		})
	}
}
