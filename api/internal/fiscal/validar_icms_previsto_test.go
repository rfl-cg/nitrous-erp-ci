package fiscal

import (
	"strings"
	"testing"
	"time"
)

func divergenciasPrevisto(n Nota) string {
	v := &validador{}
	v.icmsPrevisto(n)
	return strings.Join(v.div, "\n")
}

func notaDebito06() Nota {
	n := notaValida()
	n.Finalidade, n.TipoNotaDebito = 6, "06"
	n.Itens = n.Itens[:1]
	n.Itens[0].ICMS = ICMS{Previsto: true, ValorPrevisto: "0.00"}
	n.Itens[0].IPI = nil
	n.Itens[0].PIS, n.Itens[0].COFINS = Contribuicao{}, Contribuicao{}
	return n
}

func TestICMSPrevistoAceitaOsDoisCenarios(t *testing.T) {
	if d := divergenciasPrevisto(notaDebito06()); d != "" {
		t.Fatalf("débito 06 com NB01 recusado: %s", d)
	}
	g := notaValida()
	g.Itens = g.Itens[:1]
	g.CompraGov = &CompraGov{TipoEnte: 2, Redutor: "10.0000", TipoOperacao: 4}
	g.Itens[0].ICMS = ICMS{Previsto: true, ValorPrevisto: "3.60"}
	if d := divergenciasPrevisto(g); d != "" {
		t.Fatalf("tpOperGov 4 com NB01 recusado: %s", d)
	}
	// Exceções 2 e 3 da B25-80: débito 06 em 2026 aceita PIS/COFINS e IPI.
	n := notaDebito06()
	n.Itens[0].PIS, n.Itens[0].COFINS = Contribuicao{CST: "07"}, Contribuicao{CST: "07"}
	n.Itens[0].IPI = &IPI{CST: "50"}
	if d := divergenciasPrevisto(n); d != "" {
		t.Fatalf("exceções da B25-80 recusadas: %s", d)
	}
}

func TestICMSPrevistoRejeicoes(t *testing.T) {
	casos := []struct {
		nome, esperado string
		ajus           func(n *Nota)
	}{
		{"nfce_1280", "1280", func(n *Nota) { *n = notaNFCeValida(); n.Itens[0].ICMS = ICMS{Previsto: true, ValorPrevisto: "0.00"} }},
		{"nfe_normal_1280", "1280", func(n *Nota) { *n = notaValida(); n.Itens[0].ICMS = ICMS{Previsto: true, ValorPrevisto: "0.00"} }},
		{"debito_07_com_nb01_1280", "1280", func(n *Nota) { n.TipoNotaDebito = "07" }},
		{"oper_gov_1_com_nb01_1280", "1280", func(n *Nota) {
			n.Finalidade, n.TipoNotaDebito = 1, ""
			n.CompraGov = &CompraGov{TipoEnte: 1, Redutor: "0", TipoOperacao: 1}
		}},
		{"nb01_ausente_em_producao_1281", "1281", func(n *Nota) {
			n.Ambiente, n.Emissao = Producao, time.Date(2027, 3, 1, 3, 0, 0, 0, time.UTC)
			n.Itens[0].ICMS = ICMS{}
		}},
		{"nb01_ausente_em_homologacao_1281", "1281", func(n *Nota) {
			n.Emissao = time.Date(2027, 2, 1, 3, 0, 0, 0, time.UTC)
			n.Itens[0].ICMS = ICMS{}
		}},
		{"nb01_com_cst", "substitui o CST", func(n *Nota) { n.Itens[0].ICMS.CST = "00" }},
		{"nb01_sem_valor", "obrigatório", func(n *Nota) { n.Itens[0].ICMS.ValorPrevisto = "" }},
		{"nb01_valor_negativo", "negativo", func(n *Nota) { n.Itens[0].ICMS.ValorPrevisto = "-1.00" }},
		{"debito_com_icms_1001", "1001", func(n *Nota) { n.Itens[0].ICMS = ICMS{CST: "00"} }},
		{"debito_06_com_pis_em_2027_1001", "1001", func(n *Nota) {
			n.Emissao = time.Date(2027, 1, 5, 12, 0, 0, 0, time.UTC)
			n.Itens[0].PIS = Contribuicao{CST: "07"}
		}},
		{"credito_01_com_ipi_1001", "1001", func(n *Nota) {
			n.Finalidade, n.TipoNotaDebito, n.TipoNotaCredito = 5, "", "01"
			n.Itens[0].ICMS = ICMS{}
			n.Itens[0].IPI = &IPI{CST: "50"}
		}},
		{"oper_gov_2_com_icms_1001", "1001", func(n *Nota) {
			*n = notaValida()
			n.CompraGov = &CompraGov{TipoEnte: 1, Redutor: "0", TipoOperacao: 2, DFeAnteriores: []string{strings.Repeat("1", 44)}}
		}},
		{"debito_sem_tipo", "exige o tipo", func(n *Nota) { n.TipoNotaDebito = "" }},
		{"debito_tipo_fora_da_tabela", "tpNFDebito", func(n *Nota) { n.TipoNotaDebito = "09" }},
		{"tipo_debito_em_nota_normal", "tpNFDebito", func(n *Nota) { n.Finalidade = 1 }},
		{"credito_em_nota_de_debito", "tpNFCredito", func(n *Nota) { n.TipoNotaCredito = "01" }},
		{"oper_gov_3_sem_referencia", "refDFeAnt", func(n *Nota) {
			n.CompraGov = &CompraGov{TipoEnte: 1, Redutor: "0", TipoOperacao: 3}
		}},
		{"oper_gov_4_com_referencia", "vedado", func(n *Nota) {
			n.CompraGov = &CompraGov{TipoEnte: 1, Redutor: "0", TipoOperacao: 4, DFeAnteriores: []string{strings.Repeat("1", 44)}}
		}},
		{"redutor_invalido", "pRedutor", func(n *Nota) { n.CompraGov = &CompraGov{TipoEnte: 1, Redutor: "10.5", TipoOperacao: 4} }},
		{"ente_invalido", "tpEnteGov", func(n *Nota) { n.CompraGov = &CompraGov{TipoEnte: 7, Redutor: "0", TipoOperacao: 4} }},
		{"antecipacao_chave_invalida", "antecipação", func(n *Nota) { n.PagamentosAntecipados = []string{"123"} }},
	}
	for _, cs := range casos {
		t.Run(cs.nome, func(t *testing.T) {
			n := notaDebito06()
			cs.ajus(&n)
			if d := divergenciasPrevisto(n); !strings.Contains(d, cs.esperado) {
				t.Fatalf("esperava «%s», veio: %q", cs.esperado, d)
			}
		})
	}
}

func TestICMSPrevistoAntesDaVigenciaNaoExigeNB01(t *testing.T) {
	n := notaDebito06()
	n.Itens[0].ICMS = ICMS{}
	n.Ambiente, n.Emissao = Producao, time.Date(2027, 2, 28, 12, 0, 0, 0, time.UTC)
	if d := divergenciasPrevisto(n); d != "" {
		t.Fatalf("NB01-30 ainda não vige em produção: %s", d)
	}
}

func TestValidarNotaChamaICMSPrevisto(t *testing.T) {
	n := notaValida()
	n.Itens[0].ICMS = ICMS{Previsto: true, ValorPrevisto: "0.00"}
	if err := ValidarNota(n); err == nil || !strings.Contains(err.Error(), "1280") {
		t.Fatalf("ValidarNota devia recusar NB01 em NF-e normal: %v", err)
	}
}
