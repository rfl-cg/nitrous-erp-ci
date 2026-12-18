package ai

import (
	"encoding/json"
	"maps"
	"regexp"
	"sort"

	"nitrous/api/internal/platform/br"
	"strings"
)

// Numeros guarda valores decimais exatos. Confere presença, não o significado do indicador.
type Numeros map[string]bool

var reNumero = regexp.MustCompile(`(?:(?:^|\s)[-−](?:R\$\s*)?)?\d+(?:[.,]\d+)*`)
var decimalDados = regexp.MustCompile(`^-?\d+(?:[.,]\d+)?$`)

// NumerosDoTexto lê a apresentação brasileira do resumo e do assistente.
func NumerosDoTexto(s string) Numeros {

	out := Numeros{}
	for _, m := range reNumero.FindAllString(s, -1) {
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
	if strings.Contains(m, ".") {
		m = strings.TrimRight(strings.TrimRight(m, "0"), ".")
	}
	return m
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
	n.adicionar(v)
	b, _ := json.Marshal(v)
	return string(b)
}

func (n Numeros) adicionar(v any) {
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			n.adicionar(e)
		}
	case map[string]any:
		for k, e := range x {
			if campoPessoal.MatchString(k) {
				delete(x, k)
				continue
			}
			if k != "id" && !strings.HasSuffix(k, "_id") {
				n.adicionar(e)
			}
		}
	case json.Number:
		n[normalizar(x.String())] = true
	case string:
		if dia, _, _ := strings.Cut(x, "T"); len(dia) == 10 {
			if d, ok := br.DataISO(dia); ok {
				maps.Copy(n, NumerosDoTexto(br.DataBRDe(d)))
				return
			}
		}
		if decimalDados.MatchString(x) {
			n[normalizar(x)] = true
		}
	}
}
