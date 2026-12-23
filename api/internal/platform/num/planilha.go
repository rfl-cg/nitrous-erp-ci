package num

import (
	"regexp"
	"strings"
)

// reSoMilhar: número sem vírgula em que os pontos só podem ser de milhar: grupos de exatamente três dígitos, sem zero à esquerda.
var reSoMilhar = regexp.MustCompile(`^[+-]?[1-9]\d{0,2}(\.\d{3})+$`)

// SemMilhar apara os espaços e o «R$» de uma célula e tira os pontos quando eles são de milhar sem vírgula («1.500» → «1500»,
// «1.234.567» → «1234567»). Nos demais casos o texto volta como está: «1500.5», «1500.00», «0.750», «12.5» e tudo o que tem vírgula.
func SemMilhar(s string) string {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "R$"))
	if reSoMilhar.MatchString(s) {
		return strings.ReplaceAll(s, ".", "")
	}
	return s
}

// DaPlanilha põe o número de uma célula de planilha (XLSX ou CSV) no formato de ponto decimal. É a regra das importações (ROB-142):
//   - com vírgula, é o formato brasileiro: a vírgula é o decimal e os pontos são milhar («1.500,50» → «1500.50»);
//   - sem vírgula, ponto seguido de grupos de três dígitos, sem zero à esquerda, é milhar («1.500» → «1500»);
//   - nos demais casos o ponto é decimal («1500.5», «1500.00», «0.75», «1.5»).
//
// A célula numérica do XLSX tem sempre ponto decimal: o leitor (cadastros.LerPlanilha) já reescreve com vírgula a que teria três
// casas, e por isso ela não cai na regra do milhar. O que não é número volta como veio, e o cadastro recusa.
// Não serve a formulário nem à API, onde «1.500» é 1,5 (Dec e Texto).
func DaPlanilha(s string) string { return Normalizar(SemMilhar(s)) }
