package ai

import (
	"encoding/json"
	"maps"
	"regexp"
	"sort"
	"strings"
	"time"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
)

// Numeros guarda valores decimais exatos. Confere presença, não o significado do indicador.
type Numeros map[string]bool

// Códigos alfanuméricos como ROB04 não são quantidades. Preserve números isolados.
var codigoAlfanumerico = regexp.MustCompile(`\b[A-Z]{2,}[0-9]+\b`)

// marcaEstruturada é uma marca que o servidor lê e tira da resposta antes de mostrá-la.
var marcaEstruturada = regexp.MustCompile(`\[\[[a-z]+:[^\]]*\]\]`)
var reNumero = regexp.MustCompile(`(?:(?:^|\s)[-−](?:R\$\s*)?)?\d+(?:[.,]\d+)*`)
var decimalDados = regexp.MustCompile(`^-?\d+(?:[.,]\d+)?$`)

// NumerosDoTexto lê a apresentação brasileira do resumo e do assistente.
func NumerosDoTexto(s string) Numeros {
	out := Numeros{}
	s = marcaEstruturada.ReplaceAllString(s, " ") // «[[fonte:…]]» e «[[sugestao:…]]» (IA-V2-06/07) não são números da resposta
	for _, m := range reNumero.FindAllString(codigoAlfanumerico.ReplaceAllString(s, " "), -1) {
		m = strings.TrimSpace(m)
		m = strings.ReplaceAll(m, "−", "-")
		if valor, ok := strings.CutPrefix(m, "-R$"); ok {
			m = "-" + strings.TrimSpace(valor)
		}
		if strings.Contains(m, ",") || strings.Count(m, ".") > 1 || len(m) > 4 && m[len(m)-4] == '.' {
			m = strings.ReplaceAll(m, ".", "")
		}
		out[normalizar(m)] = true
	}
	return out
}

func normalizar(m string) string {
	m = strings.ReplaceAll(m, ",", ".")
	m = num.SemZeros(m)
	valor, negativo := strings.CutPrefix(m, "-")
	valor = strings.TrimLeft(valor, "0")
	if valor == "" {
		return "0"
	}
	if strings.HasPrefix(valor, ".") {
		valor = "0" + valor
	}
	if negativo {
		return "-" + valor
	}
	return valor
}

func (n Numeros) Confere(s string) bool {
	return len(n.faltantes(s)) == 0
}

func (n Numeros) faltantes(s string) []string {
	var faltam []string
	for m := range NumerosDoTexto(s) {
		if !n[m] {
			faltam = append(faltam, m)
		}
	}
	sort.Strings(faltam)
	return faltam
}

// Só escalares numéricos, inclusive decimais serializados como string.
// Não extrair dígitos de nomes, UUIDs, chaves ou texto livre.
func (n Numeros) registrar(saida string) string {
	dec := json.NewDecoder(strings.NewReader(saida))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return "{}"
	}
	v = n.adicionar(v, true)
	b, _ := json.Marshal(v)
	return string(b)
}

func (n Numeros) adicionar(v any, registrar bool) any {
	switch x := v.(type) {
	case []any:
		for i, e := range x {
			x[i] = n.adicionar(e, registrar)
		}
	case map[string]any:
		for k, e := range x {
			if campoPessoal.MatchString(k) && !indicador.MatchString(k) {
				delete(x, k)
				continue
			}
			x[k] = n.adicionar(e, registrar && k != "id" && !strings.HasSuffix(k, "_id"))
		}
	case json.Number:
		if registrar {
			n[normalizar(x.String())] = true
		}
	case string:
		if registrar {
			if d, err := time.Parse(time.RFC3339, x); err == nil {
				maps.Copy(n, NumerosDoTexto(br.DataHoraBRDe(d)))
			} else if d, ok := br.DataISO(x); ok {
				maps.Copy(n, NumerosDoTexto(br.DataBRDe(d)))
			} else if decimalDados.MatchString(x) {
				n[normalizar(x)] = true
			}
		}
		return RemoverDadosPessoais(x)
	}
	return v
}
