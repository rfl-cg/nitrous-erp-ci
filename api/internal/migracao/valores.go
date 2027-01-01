package migracao

import (
	"regexp"
	"slices"
	"strings"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/texto"
)

var reNumero = regexp.MustCompile(`^-?\d+(\.\d+)?$`)

// decimalDe converte o texto de uma célula em número com ponto decimal. Vale a regra das importações (num.DaPlanilha, ROB-142:
// "1.234,56" → "1234.56", "1.234" → "1234", "1.5" fica, milhar fora de lugar é recusado) e mais duas tolerâncias da migração: o
// formato inglês com os dois separadores ("1,234.56" → "1234.56") e o espaço no meio ("1 234,56"). Vazio devolve ("", true):
// campo não informado.
func decimalDe(s string) (string, bool) {
	s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "R$"))
	s = strings.ReplaceAll(strings.ReplaceAll(s, " ", ""), "\u00a0", "")
	if s == "" {
		return "", true
	}
	if virgula := strings.LastIndex(s, ","); virgula >= 0 && strings.LastIndex(s, ".") > virgula { // inglês: o ponto vem por último
		s = strings.ReplaceAll(s, ",", "")
	} else {
		s = num.DaPlanilha(s)
	}
	if !reNumero.MatchString(s) {
		return "", false
	}
	return s, true
}

// dataDe converte a data da célula em AAAA-MM-DD (texto dd/mm/aaaa e variações, ou número de série do XLSX).
func dataDe(s string) (string, bool) { return cadastros.DataDaPlanilha(s) }

// simNao entende "Sim/Não", "S/N", "Ativo/Inativo", "1/0". Desconhecido ou vazio devolve nil.
func simNao(s string) *bool {
	v := true
	f := false
	switch br.Normalize(s) {
	case "sim", "s", "1", "ativo", "true", "verdadeiro", "yes", "y":
		return &v
	case "nao", "n", "0", "inativo", "false", "falso", "no":
		return &f
	}
	return nil
}

// colunaInativo diz se a coluna pergunta o contrário do campo «ativo» («Inativo», «Cliente desativado»): a resposta «Sim» dela
// vale inativo (ROB-142). «Ativo/Inativo», que traz as duas palavras, segue o campo.
func colunaInativo(coluna string) bool {
	palavras := strings.Fields(chaveColuna(coluna))
	if slices.Contains(palavras, "ativo") || slices.Contains(palavras, "ativa") {
		return false
	}
	return slices.ContainsFunc(palavras, func(p string) bool {
		return p == "inativo" || p == "inativa" || p == "desativado" || p == "desativada"
	})
}

// inverter troca «sim» por «não» numa coluna «Inativo». Quem se descreve sozinho («Ativo», «Inativo») e o desconhecido ficam.
func inverter(celula string) string {
	switch br.Normalize(celula) {
	case "ativo", "inativo":
		return celula
	}
	switch a := simNao(celula); {
	case a == nil:
		return celula
	case *a:
		return "Não"
	default:
		return "Sim"
	}
}

// chaveColuna reduz o nome de uma coluna a palavras minúsculas sem acento nem pontuação:
// "Nome/Razão Social" e "nome  razao social" viram "nome razao social".
func chaveColuna(s string) string {
	n := br.Normalize(s)
	var b strings.Builder
	for _, r := range n {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteRune(' ')
		}
	}
	return texto.Espacos(b.String())
}
