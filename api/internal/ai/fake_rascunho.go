package ai

import (
	"regexp"
	"strings"
)

// FerramentaRascunhoLancamento é a ferramenta que o FIN-02 oferece ao modelo («Adicionar com IA» do Financeiro): o modelo só
// preenche campos de texto; o servidor resolve datas, valores e cadastros e quem confirma é a pessoa, no formulário.
const FerramentaRascunhoLancamento = "montar_rascunho_lancamento"

var (
	reFkLoja   = regexp.MustCompile(`(?:^|\s)(?:(?:da|na|pela|pra|para a|de) )?loja ([\p{L}0-9]+)`)
	reFkConta  = regexp.MustCompile(`(?:^|\s)(?:da|na|pela|pelo|no|do) (?:conta|banco) ([\p{L}0-9]+)`)
	reFkForma  = regexp.MustCompile(`(?:^|\s)(?:no|via|pelo|por) (pix|boleto|dinheiro|cartão|cartao|transferência|transferencia)`)
	reFkData   = regexp.MustCompile(`(?:^|\s)(?:(?:todo m[eê]s |todos os |todo |na |no |em |dia )?)?(anteontem|ontem|hoje|amanhã|amanha|(?:domingo|segunda|terça|terca|quarta|quinta|sexta|sábado|sabado)(?:-feira)?(?: passad[ao]| que vem| próxima| proxima)?|dia \d{1,2}|\d{1,2}/\d{1,2}(?:/\d{2,4})?)`)
	reFkPessoa = regexp.MustCompile(`(?:^|\s)(?:(?:do |ao |pro |pra |para (?:o |a )?)?(?:fornecedor|cliente)|para (?:o |a )?|pro |pra |ao )(.+)$`)
	reFkDesc   = regexp.MustCompile(`\d[\d.,]*\s*(?:mil|k)?\s*(?:reais|real)?\s*(?:de|do|da|com|em)\s+(.+)$`)
	reFkValor  = regexp.MustCompile(`(?:\d+(?:\.\d{3})*(?:,\d{1,2})?|\d+(?:\.\d{1,2})?)(?:\s*(?:mil|k)\b)?`)
	rePagou    = regexp.MustCompile(`\b(paguei|recebi|pago|paga|recebido|recebida)\b`)
)

// fakeRascunho é o «modelo» do E2E e dos testes: regras fixas sobre frases como «paguei 350 de luz da loja 2 ontem». Devolve só texto, como o modelo de verdade.
func fakeRascunho(texto string) map[string]any {
	if i, j := strings.Index(texto, ">"), strings.LastIndex(texto, "</dados>"); i >= 0 && j > i {
		texto = texto[i+1 : j]
	}
	w := " " + strings.ToLower(strings.TrimSpace(texto))
	out := map[string]any{}
	tira := func(re *regexp.Regexp, campo string) {
		if m := re.FindStringSubmatchIndex(w); m != nil {
			if campo != "" {
				out[campo] = strings.TrimSpace(w[m[2]:m[3]])
			}
			w = w[:m[0]] + " " + w[m[1]:]
		}
	}
	out["pago"] = rePagou.MatchString(w)
	tira(reFkLoja, "loja")
	if v, ok := out["loja"].(string); ok {
		out["loja"] = "loja " + v
	}
	tira(reFkConta, "conta")
	tira(reFkForma, "forma")
	tira(reFkData, "data_texto")
	tira(reFkPessoa, "pessoa")
	if m := reFkDesc.FindStringSubmatch(w); m != nil {
		d := strings.TrimSpace(m[1])
		out["descricao"], out["plano"] = d, d
	}
	if m := reFkValor.FindString(w); m != "" {
		out["valor"] = m
	}
	return out
}
