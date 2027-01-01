package cupons

import (
	"strconv"
	"strings"

	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/br"
)

// descrever é o texto do benefício, o mesmo na prévia pública e no console.
func descrever(t termos) string {
	switch t.Tipo {
	case iam.CupomPercentual:
		return strings.ReplaceAll(semZeros(t.Percentual), ".", ",") + "% de desconto na mensalidade" + duracao(t)
	case iam.CupomValor:
		return "R$ " + br.Moeda(t.Valor) + " de desconto na mensalidade" + duracao(t)
	case iam.CupomMesesGratis:
		return quantos(t.Meses, "mês", "meses") + " sem mensalidade"
	case iam.CupomPrecoMantido:
		return "Preço do plano mantido" + duracao(t)
	case iam.CupomTesteAmpliado:
		return "Período de teste de " + quantos(t.Dias, "dia", "dias")
	case iam.CupomModulo:
		return "Serviço " + nomeOu(t.ServicoNome, t.Servico) + " incluído" + duracao(t)
	case iam.CupomLiberacao:
		return "Plano " + nomeOu(t.PlanoNome, t.Plano) + " sem pagamento" + duracao(t)
	}
	return ""
}

// duracao: meses contados do uso; sem meses, a data final; sem nenhum, sem prazo.
func duracao(t termos) string {
	switch {
	case t.SemPrazo:
		return ", sem prazo"
	case t.Meses > 0:
		return " por " + quantos(t.Meses, "mês", "meses")
	case t.Ate != "":
		return " até " + br.DataBR(t.Ate)
	}
	return ""
}

func quantos(n int, um, varios string) string {
	if n == 1 {
		return "1 " + um
	}
	return strconv.Itoa(n) + " " + varios
}

func nomeOu(nome, codigo string) string {
	if nome != "" {
		return nome
	}
	return codigo
}

// semZeros tira os zeros finais de um decimal em texto («20.000» → «20»).
func semZeros(s string) string {
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s
}
