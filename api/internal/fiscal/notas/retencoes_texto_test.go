package notas

import (
	"strings"
	"testing"

	"nitrous/api/internal/fiscal"
)

// sobras-55: a retenção que a pessoa já escreveu à mão nas informações complementares não sai de novo na linha automática. Só o
// tributo escrito com o mesmo valor (e a mesma base, quando há) sai da linha: na dúvida o documento repete, nunca omite.
func TestRetencaoEscritaAMaoSaiUmaVez(t *testing.T) {
	ret := &fiscal.RetencoesFederaisNFe{PIS: "6.50", COFINS: "1030.00", IRRF: "15.00", BaseIRRF: "1000.00", Previdencia: "11.00"}
	linha := "Retenções na fonte: PIS R$ 6,50; COFINS R$ 1030,00; IRRF R$ 15,00 (base R$ 1000,00); Previdência R$ 11,00."
	semPIS := "Retenções na fonte: COFINS R$ 1030,00; IRRF R$ 15,00 (base R$ 1000,00); Previdência R$ 11,00."
	info := func(texto string) string {
		return infoComplementar(NotaFiscal{InfoComplementar: texto, RetencoesFederais: ret}, 3)
	}
	casos := []struct{ digitado, quer string }{
		// sem nada escrito (ou escrito sem falar em retenção) a saída é a de sempre
		{"", linha},
		{"Entregar pela manhã.", "Entregar pela manhã. " + linha},
		{"PIS R$ 6,50 destacado.", "PIS R$ 6,50 destacado. " + linha},
		{"Sujeito a retenção na fonte.", "Sujeito a retenção na fonte. " + linha},
		// valor diferente não conta
		{"Retenção de PIS R$ 6,5 e COFINS R$ 30,00.", "Retenção de PIS R$ 6,5 e COFINS R$ 30,00. " + linha},
		// só o que foi escrito sai
		{"Valor retido: PIS R$ 6,50.", "Valor retido: PIS R$ 6,50. Retenções na fonte: COFINS R$ 1030,00; IRRF R$ 15,00 (base R$ 1000,00); Previdência R$ 11,00."},
		{"Retenções: PIS 6,50; Cofins: R$ 1.030,00; IRRF R$ 15,00; INSS retido R$ 11,00.", "Retenções: PIS 6,50; Cofins: R$ 1.030,00; IRRF R$ 15,00; INSS retido R$ 11,00. Retenções na fonte: IRRF R$ 15,00 (base R$ 1000,00)."},
		// tudo escrito (o texto copiado da própria linha): nada se repete
		{linha, linha},
		// as formas diretas, junto do tributo
		{"PIS retido R$ 6,50.", "PIS retido R$ 6,50. " + semPIS},
		{"Retenção na fonte de PIS: R$ 6,50 conforme a lei.", "Retenção na fonte de PIS: R$ 6,50 conforme a lei. " + semPIS},
		// percentual não é valor
		{"Retenção de INSS 11,00%.", "Retenção de INSS 11,00%. " + linha},
		{"Retenções: INSS 11,00 %.", "Retenções: INSS 11,00 %. " + linha},
		// o PIS próprio, ao lado de uma retenção de outro tributo, não some
		{"ICMS retido anteriormente por ST. PIS R$ 6,50.", "ICMS retido anteriormente por ST. PIS R$ 6,50. " + linha},
		{"ICMS retido anteriormente por ST; PIS R$ 6,50.", "ICMS retido anteriormente por ST; PIS R$ 6,50. " + linha},
		{"Retenções: conforme contrato. PIS R$ 6,50.", "Retenções: conforme contrato. PIS R$ 6,50. " + linha},
		{"Retenções: ver anexo; PIS R$ 6,50.", "Retenções: ver anexo; PIS R$ 6,50. " + linha},
		// negada: repete
		{"Não há retenção de PIS R$ 6,50.", "Não há retenção de PIS R$ 6,50. " + linha},
	}
	for _, c := range casos {
		if got := info(c.digitado); got != c.quer {
			t.Errorf("%q\n got: %s\nquer: %s", c.digitado, got, c.quer)
		}
	}
	// o que o limite de 2.000 caracteres cortaria do texto digitado não conta como escrito
	longo := strings.Repeat("a ", 1100) + linha
	if got := info(longo); !strings.HasSuffix(got, linha) {
		t.Errorf("linha omitida depois do corte: …%s", got[len(got)-200:])
	}
}
