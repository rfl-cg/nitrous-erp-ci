package notasservico

// TEST-123: o que falta para poder emitir a NFS-e (avisosNota). Sem banco.

import (
	"slices"
	"strings"
	"testing"
)

const (
	avDescricao = "Descrição do serviço"
	avCodigo    = "Código de tributação nacional do serviço (6 números), na atividade ou na nota"
	avValor     = "Valor dos serviços"
	avDeducoes  = "Valor das deduções ou da redução da base (natureza TRBC)"
	avImunidade = "Tipo de imunidade"
	avProcesso  = "Número do processo da exigibilidade suspensa"
	avRetido    = "Tomador com CPF ou CNPJ (o ISS retido exige o tomador identificado)"
	avTomador   = "Tomador: CPF/CNPJ e nome, ou deixe o tomador em branco"
	avTamanho   = "Informações complementares: as da loja e as da nota, somadas, excedem 2000 caracteres"
	avLatin1    = "Informações complementares: na produção a Sefin só aceita letras, números e pontuação comuns (sem travessão, aspas curvas ou emoji)"
	avAliquota  = "Alíquota do ISS"
)

func notaServicoCompleta() (NotaServico, ConfigNFSe) {
	n := NotaServico{Descricao: "Serviço de teste", CodigoTributacao: "010101", Natureza: "tributacao_municipio", Ambiente: 2,
		Deducoes: "0.00", AliquotaISS: "0.00"}
	n.Totais.Servicos = "100.00"
	var c ConfigNFSe
	c.Regime, c.Apuracao = "sn", 1
	return n, c
}

func conferirAvisos(t *testing.T, n NotaServico, c ConfigNFSe, quer ...string) {
	t.Helper()
	if got := avisosNota(n, c); got == nil || !slices.Equal(got, append([]string{}, quer...)) {
		t.Fatalf("avisos = %q, esperado %q", got, quer)
	}
}

func TestAvisosNotaDeServico(t *testing.T) {
	imunidade := 2
	for _, tc := range []struct {
		nome string
		muda func(n *NotaServico, c *ConfigNFSe)
		quer []string
	}{
		{"completa", func(*NotaServico, *ConfigNFSe) {}, nil},
		{"pendências da loja vêm antes", func(n *NotaServico, c *ConfigNFSe) {
			c.Pendencias, n.Descricao = []string{"Certificado digital A1 da loja"}, ""
		}, []string{"Certificado digital A1 da loja", avDescricao}},
		{"descrição só com espaços", func(n *NotaServico, _ *ConfigNFSe) { n.Descricao = " \n " }, []string{avDescricao}},
		{"código com 5 números", func(n *NotaServico, _ *ConfigNFSe) { n.CodigoTributacao = "01010" }, []string{avCodigo}},
		{"código com letra", func(n *NotaServico, _ *ConfigNFSe) { n.CodigoTributacao = "01010A" }, []string{avCodigo}},
		{"código com ponto", func(n *NotaServico, _ *ConfigNFSe) { n.CodigoTributacao = "01.01.01" }, []string{avCodigo}},
		{"valor zero", func(n *NotaServico, _ *ConfigNFSe) { n.Totais.Servicos = "0.00" }, []string{avValor}},
		{"um centavo já é valor", func(n *NotaServico, _ *ConfigNFSe) { n.Totais.Servicos = "0.01" }, nil},
		{"TRBC sem dedução", func(n *NotaServico, _ *ConfigNFSe) { n.Natureza = "trbc" }, []string{avDeducoes}},
		{"TRBC com dedução", func(n *NotaServico, _ *ConfigNFSe) { n.Natureza, n.Deducoes = "trbc", "0.01" }, nil},
		{"imune sem tipo", func(n *NotaServico, _ *ConfigNFSe) { n.Natureza = "imune" }, []string{avImunidade}},
		{"imune com tipo", func(n *NotaServico, _ *ConfigNFSe) { n.Natureza, n.TipoImunidade = "imune", &imunidade }, nil},
		{"suspensão judicial sem processo", func(n *NotaServico, _ *ConfigNFSe) { n.Natureza = "susp_judicial" }, []string{avProcesso}},
		{"suspensão administrativa sem processo", func(n *NotaServico, _ *ConfigNFSe) { n.Natureza = "susp_procedimento" }, []string{avProcesso}},
		{"suspensão com processo", func(n *NotaServico, _ *ConfigNFSe) { n.Natureza, n.ProcessoSuspensao = "susp_judicial", "0001" }, nil},
		{"ISS retido sem tomador", func(n *NotaServico, _ *ConfigNFSe) { n.ISSRetido = true }, []string{avRetido}},
		{"ISS retido com tomador sem documento", func(n *NotaServico, _ *ConfigNFSe) {
			n.ISSRetido, n.Tomador = true, &TomadorServico{Nome: "Cliente"}
		}, []string{avRetido, avTomador}},
		{"ISS retido com tomador completo", func(n *NotaServico, _ *ConfigNFSe) {
			n.ISSRetido, n.Tomador = true, &TomadorServico{Documento: "52998224725", Nome: "Cliente"}
		}, nil},
		{"tomador sem nome", func(n *NotaServico, _ *ConfigNFSe) { n.Tomador = &TomadorServico{Documento: "52998224725"} }, []string{avTomador}},
		{"tomador sem documento", func(n *NotaServico, _ *ConfigNFSe) { n.Tomador = &TomadorServico{Nome: "Cliente"} }, []string{avTomador}},
		{"nota vazia junta tudo", func(n *NotaServico, _ *ConfigNFSe) {
			n.Descricao, n.CodigoTributacao, n.Totais.Servicos = "", "", "0.00"
		}, []string{avDescricao, avCodigo, avValor}},
	} {
		t.Run(tc.nome, func(t *testing.T) {
			n, c := notaServicoCompleta()
			tc.muda(&n, &c)
			conferirAvisos(t, n, c, tc.quer...)
		})
	}
}

func TestAvisosNotaDeServicoAliquotaForaDoSimples(t *testing.T) {
	for _, tc := range []struct {
		regime   string
		apuracao int
		exige    bool
	}{
		{"normal", 0, true}, {"normal", 1, true},
		{"sn", 1, false}, {"sn", 2, true}, {"sn", 3, true},
		{"sn_excesso", 2, true},
		{"mei", 1, false}, {"mei", 3, false},
	} {
		for _, natureza := range []string{"tributacao_municipio", "tributacao_fora", "trbc", "susp_judicial", "susp_procedimento", "imune"} {
			n, c := notaServicoCompleta()
			imunidade := 1
			// Preenche o que cada natureza cobra, para sobrar só a alíquota.
			n.Natureza, n.Deducoes, n.ProcessoSuspensao, n.TipoImunidade = natureza, "1.00", "0001", &imunidade
			c.Regime, c.Apuracao = tc.regime, tc.apuracao
			exige := tc.exige && natureza != "imune"
			if got := slices.Contains(avisosNota(n, c), avAliquota); got != exige {
				t.Errorf("%s apuração %d, %s: cobra alíquota = %t, esperado %t", tc.regime, tc.apuracao, natureza, got, exige)
			}
			n.AliquotaISS = "0.01"
			if got := avisosNota(n, c); len(got) != 0 {
				t.Errorf("%s apuração %d, %s com alíquota: %q", tc.regime, tc.apuracao, natureza, got)
			}
		}
	}
}

func TestAvisosNotaDeServicoInformacoesComplementares(t *testing.T) {
	letras := func(c string, n int) string { return strings.Repeat(c, n) }
	for _, tc := range []struct {
		nome       string
		loja, nota string
		ambiente   int
		quer       []string
	}{
		{"2000 runas acentuadas só na nota", "", letras("á", 2000), 1, nil},
		{"2001 runas só na nota", "", letras("á", 2001), 1, []string{avTamanho}},
		{"loja e nota com a quebra de linha somam 2000", letras("a", 1000), letras("é", 999), 1, nil},
		{"loja e nota somam 2001", letras("a", 1000), letras("é", 1000), 1, []string{avTamanho}},
		{"espaços nas pontas não contam", "  " + letras("a", 1000) + "  ", "\n" + letras("b", 999) + "\n", 2, nil},
		{"emoji conta como uma runa", "", letras("😀", 2000), 2, nil},
		{"2001 emojis em homologação", "", letras("😀", 2001), 2, []string{avTamanho}},
		{"Latin-1 passa em produção", "Atenção: nº 1ª, 2º § ÁÉÍÕÜ ç ÿ", "", 1, nil},
		{"travessão em produção", "", "a — b", 1, []string{avLatin1}},
		{"travessão nas informações da loja", "a – b", "", 1, []string{avLatin1}},
		{"aspas curvas em produção", "", "“teste”", 1, []string{avLatin1}},
		{"apóstrofo curvo em produção", "", "d’água", 1, []string{avLatin1}},
		{"emoji em produção", "", "ok 😀", 1, []string{avLatin1}},
		{"euro em produção", "", "10 €", 1, []string{avLatin1}},
		{"os mesmos sinais em homologação", "a — b", "“teste” 😀 €", 2, nil},
		{"longo e com travessão junta os dois avisos", "", letras("—", 2001), 1, []string{avTamanho, avLatin1}},
	} {
		t.Run(tc.nome, func(t *testing.T) {
			n, c := notaServicoCompleta()
			n.Ambiente, n.Informacoes, c.InfoComplementar = tc.ambiente, tc.nota, tc.loja
			conferirAvisos(t, n, c, tc.quer...)
		})
	}
}
