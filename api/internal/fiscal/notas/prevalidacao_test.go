package notas

import (
	"errors"
	"testing"

	"nitrous/api/internal/fiscal/rejeicoes"
	"nitrous/api/internal/platform/apperr"
)

// notaValidaPrevalidacao é uma NF-e de saída dentro de SP, sem nenhum defeito que as regras da FIS-01 enxerguem.
func notaValidaPrevalidacao() NotaFiscal {
	return NotaFiscal{
		Modelo: NFe, TipoOperacao: 1, ConsumidorFinal: false, Destino: 1,
		Destinatario: &NotaDestinatario{Documento: "11222333000181", IndicadorIE: 1, IE: "111222333", CEP: "01310100", UF: "SP", CodigoMunicipio: "3550308"},
		Itens: []NotaItem{{Ordem: 1, NCM: "10063021", CFOP: "5102", EAN: "7891000100103", CEST: "",
			Impostos: ImpostosItem{ICMS: ICMSItem{Situacao: "102"}, TributosAprox: "1.50"}}},
		Totais: NotaTotais{Tributos: "1.50"},
	}
}

func TestPrevalidacaoNotaValidaPassa(t *testing.T) {
	if ps := ConferirNota(notaValidaPrevalidacao(), "SP"); len(ps) != 0 {
		t.Fatalf("nota válida não deve ter problema: %+v", ps)
	}
	if err := erroPrevalidacao(nil); err != nil {
		t.Fatalf("sem problema não há erro: %v", err)
	}
}

func TestPrevalidacaoCadaDefeitoDisparaSoASuaRegra(t *testing.T) {
	st := func(n *NotaFiscal) { n.Itens[0].Impostos.ICMS.Situacao = "60" }
	casos := []struct {
		nome      string
		muda      func(n *NotaFiscal)
		uf        string
		regra     string
		gravidade string
		campo     string
		cstat     int
	}{
		{"CNPJ com dígito errado", func(n *NotaFiscal) { n.Destinatario.Documento = "11222333000182" }, "SP", "documento_destinatario", gravErro, "destinatario.documento", 208},
		{"CPF com dígito errado", func(n *NotaFiscal) { n.Destinatario.Documento = "11144477734" }, "SP", "documento_destinatario", gravErro, "destinatario.documento", 237},
		{"documento com 12 números", func(n *NotaFiscal) { n.Destinatario.Documento = "111444777350" }, "SP", "documento_destinatario", gravErro, "destinatario.documento", 225},
		{"NFC-e sem endereço não confere CEP nem município", func(n *NotaFiscal) {
			n.Modelo = NFCe
			n.Destinatario.Logradouro = ""
			n.Destinatario.CEP = "1"
			n.Destinatario.CodigoMunicipio = "3304557"
		}, "SP", "", "", "", 0},
		{"CPF com todos os números iguais só avisa", func(n *NotaFiscal) { n.Destinatario.Documento = "111.111.111-11" }, "SP", "documento_destinatario", gravAviso, "destinatario.documento", 0},
		{"CPF zerado é erro", func(n *NotaFiscal) { n.Destinatario.Documento = "00000000000" }, "SP", "documento_destinatario", gravErro, "destinatario.documento", 237},
		{"CNPJ alfanumérico válido passa (12.ABC.345/01DE-35)", func(n *NotaFiscal) { n.Destinatario.Documento = "12.ABC.345/01DE-35" }, "SP", "", "", "", 0},
		{"CNPJ alfanumérico com dígito errado", func(n *NotaFiscal) { n.Destinatario.Documento = "12ABC34501DE34" }, "SP", "documento_destinatario", gravErro, "destinatario.documento", 208},
		{"CPF válido passa", func(n *NotaFiscal) { n.Destinatario.Documento = "11144477735" }, "SP", "", "", "", 0},
		{"NFC-e sem CPF/CNPJ não leva o grupo dest: IE, CEP e município não são conferidos", func(n *NotaFiscal) {
			n.Modelo = NFCe
			n.Destinatario.Documento = ""
			n.Destinatario.Logradouro = "Rua A"
			n.Destinatario.IE = "1"
			n.Destinatario.CEP = "1"
			n.Destinatario.CodigoMunicipio = "3304557"
		}, "SP", "", "", "", 0},
		{"NFC-e com CPF e endereço confere o CEP", func(n *NotaFiscal) {
			n.Modelo = NFCe
			n.Destinatario.Documento = "11144477735"
			n.Destinatario.IndicadorIE = 9
			n.Destinatario.IE = ""
			n.Destinatario.Logradouro = "Rua A"
			n.Destinatario.CEP = "1"
		}, "SP", "cep_destinatario", gravErro, "destinatario.cep", 225},
		{"CEP sem nenhum número sai em branco do XML e passa", func(n *NotaFiscal) { n.Destinatario.CEP = "s/n" }, "SP", "", "", "", 0},
		{"produtor rural com IE de letra e traço passa (só os números vão ao XML)", func(n *NotaFiscal) { n.Destinatario.IE = "P-011004243.002" }, "SP", "", "", "", 0},
		{"não contribuinte sem IE e sem documento de IE passa", func(n *NotaFiscal) {
			n.ConsumidorFinal = true
			n.Destinatario.IndicadorIE = 9
			n.Destinatario.IE = ""
		}, "SP", "", "", "", 0},
		{"GTIN-8, 12 e 14 válidos passam", func(n *NotaFiscal) {
			for i, ean := range []string{"96385074", "036000291452", "17891000100100"} {
				n.Itens = append(n.Itens, NotaItem{Ordem: i + 2, NCM: "10063021", CFOP: "5102", EAN: ean, Impostos: ImpostosItem{ICMS: ICMSItem{Situacao: "102"}}})
			}
		}, "SP", "", "", "", 0},
		{"«SEM GTIN» passa", func(n *NotaFiscal) { n.Itens[0].EAN = "SEM GTIN" }, "SP", "", "", "", 0},
		{"código de circulação restrita (prefixo 2) com dígito errado só avisa", func(n *NotaFiscal) { n.Itens[0].EAN = "2000000000001" }, "SP", "gtin", gravAviso, "itens[0].ean", 611},
		{"CFOP de entrada em nota de saída", func(n *NotaFiscal) { n.Itens[0].CFOP = "1102" }, "SP", "cfop_direcao", gravAviso, "itens[0].cfop", 518},
		{"CFOP de saída em nota de entrada", func(n *NotaFiscal) { n.TipoOperacao = 0 }, "SP", "cfop_direcao", gravAviso, "itens[0].cfop", 519},
		{"CFOP interno com destinatário de outro estado", func(n *NotaFiscal) { n.Destinatario.UF = "RJ"; n.Destinatario.CodigoMunicipio = "3304557" }, "SP", "cfop_uf", gravAviso, "itens[0].cfop", 521},
		{"CFOP interestadual no mesmo estado", func(n *NotaFiscal) { n.Itens[0].CFOP = "6102" }, "SP", "cfop_uf", gravAviso, "itens[0].cfop", 523},
		{"NFC-e não confere CFOP × UF", func(n *NotaFiscal) {
			n.Modelo = NFCe
			n.Destinatario.UF = "RJ"
			n.Destinatario.CodigoMunicipio = "3304557"
		}, "SP", "", "", "", 0},
		{"IE grande demais", func(n *NotaFiscal) { n.Destinatario.IE = "123456789012345" }, "SP", "ie_destinatario", gravErro, "destinatario.ie", 225},
		{"IE com indicador de não contribuinte", func(n *NotaFiscal) { n.Destinatario.IndicadorIE = 2 }, "SP", "ie_indicador", gravAviso, "destinatario.indicador_ie", 0},
		{"não contribuinte sem consumidor final", func(n *NotaFiscal) { n.Destinatario.IndicadorIE = 9; n.Destinatario.IE = "" }, "SP", "ie_consumidor_final", gravAviso, "consumidor_final", 0},
		{"CEP com 7 números", func(n *NotaFiscal) { n.Destinatario.CEP = "0131010" }, "SP", "cep_destinatario", gravErro, "destinatario.cep", 225},
		{"CEP zerado", func(n *NotaFiscal) { n.Destinatario.CEP = "00000-000" }, "SP", "cep_destinatario", gravAviso, "destinatario.cep", 0},
		{"município de outro estado", func(n *NotaFiscal) { n.Destinatario.CodigoMunicipio = "3304557" }, "SP", "municipio_destinatario", gravErro, "destinatario.codigo_municipio", 275},
		{"município fora da tabela do IBGE", func(n *NotaFiscal) { n.Destinatario.CodigoMunicipio = "3599999" }, "SP", "municipio_destinatario", gravAviso, "destinatario.codigo_municipio", 274},
		{"GTIN com dígito errado", func(n *NotaFiscal) { n.Itens[0].EAN = "7891000100104" }, "SP", "gtin", gravErro, "itens[0].ean", 611},
		{"código interno com 10 números não é GTIN", func(n *NotaFiscal) { n.Itens[0].EAN = "1234567890" }, "SP", "", "", "", 0},
		{"CEST com 6 números", func(n *NotaFiscal) { n.Itens[0].CEST = "123456" }, "SP", "cest", gravErro, "itens[0].cest", 225},
		{"ICMS-ST sem CEST", st, "SP", "cest", gravAviso, "itens[0].cest", 806},
		{"CST 90 com ICMS-ST sem CEST", func(n *NotaFiscal) {
			n.Itens[0].Impostos.ICMS.Situacao = "90"
			n.Itens[0].Impostos.ICMS.ValorST = "1.00"
		}, "SP", "cest", gravAviso, "itens[0].cest", 806},
		{"CST 90 sem ICMS-ST não pede CEST", func(n *NotaFiscal) {
			n.Itens[0].Impostos.ICMS.Situacao = "90"
			n.Itens[0].Impostos.ICMS.ValorST = "0.00"
		}, "SP", "", "", "", 0},
		{"ICMS-ST com CEST", func(n *NotaFiscal) { st(n); n.Itens[0].CEST = "1700100" }, "SP", "", "", "", 0},
		{"NCM de capítulo inexistente", func(n *NotaFiscal) { n.Itens[0].NCM = "77012345" }, "SP", "ncm_existente", gravAviso, "itens[0].ncm", 778},
		{"total de tributos diferente dos itens", func(n *NotaFiscal) { n.Totais.Tributos = "9.99" }, "SP", "total_tributos", gravAviso, "totais.tributos", 0},
		{"total de tributos com 1 centavo de arredondamento", func(n *NotaFiscal) { n.Totais.Tributos = "1.51" }, "SP", "", "", "", 0},
		{"destinatário no exterior não confere endereço", func(n *NotaFiscal) {
			n.Destinatario.UF = "EX"
			n.Destinatario.CEP = "1"
			n.Destinatario.Documento = "1"
		}, "SP", "", "", "", 0},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			n := notaValidaPrevalidacao()
			c.muda(&n)
			ps := ConferirNota(n, c.uf)
			if c.regra == "" {
				if len(ps) != 0 {
					t.Fatalf("não deveria haver problema: %+v", ps)
				}
				return
			}
			if len(ps) != 1 {
				t.Fatalf("deveria disparar só a regra %s: %+v", c.regra, ps)
			}
			p := ps[0]
			if p.Regra != c.regra || p.Gravidade != c.gravidade || p.Campo != c.campo || p.CStat != c.cstat {
				t.Fatalf("problema inesperado: %+v", p)
			}
			if p.Mensagem == "" || p.Correcao == "" || p.Fonte == "" {
				t.Fatalf("todo problema traz mensagem, correção e fonte: %+v", p)
			}
		})
	}
}

func TestPrevalidacaoSoErroBarraAEmissao(t *testing.T) {
	n := notaValidaPrevalidacao()
	n.Itens[0].Impostos.ICMS.Situacao = "60" // aviso (CEST)
	n.Totais.Tributos = "9.99"               // aviso
	if err := erroPrevalidacao(ConferirNota(n, "SP")); err != nil {
		t.Fatalf("aviso não barra a emissão: %v", err)
	}
	n.Destinatario.Documento = "11222333000182" // erro
	n.Itens[0].EAN = "7891000100104"            // erro
	err := erroPrevalidacao(ConferirNota(n, "SP"))
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Kind != apperr.KindInvalid {
		t.Fatalf("erro deveria ser 422: %v", err)
	}
	if len(ae.Fields) != 2 || ae.Fields["destinatario.documento"] == "" || ae.Fields["itens[0].ean"] == "" {
		t.Fatalf("os campos com erro vão em errors[]: %+v", ae.Fields)
	}
}

// FIS-01 × FIS-02: o «como corrigir» e a fonte vêm do catálogo de rejeições quando o cStat consta dele (um texto só, regra 8).
func TestPrevalidacaoUsaOTextoDoCatalogoDeRejeicoes(t *testing.T) {
	n := notaValidaPrevalidacao()
	n.Destinatario.Documento = "11222333000182" // CNPJ com dígito errado: cStat 208
	ps := ConferirNota(n, "SP")
	if len(ps) != 1 || ps[0].CStat != 208 {
		t.Fatalf("esperava só o cStat 208: %+v", ps)
	}
	r, ok := rejeicoes.Buscar(208)
	if !ok || ps[0].Correcao != r.Correcao || ps[0].Fonte != r.Fonte {
		t.Fatalf("correção e fonte devem ser as do catálogo: %+v × %+v", ps[0], r)
	}
	if ps[0].Mensagem == "" || ps[0].Campo != "destinatario.documento" {
		t.Fatalf("a mensagem e o campo da regra ficam: %+v", ps[0])
	}
}
