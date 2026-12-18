package ai

import (
	"encoding/json"
	"regexp"
	"strings"
)

// Numeros guarda valores decimais exatos. Confere presença, não o significado do indicador.
type Numeros map[string]bool

var sinalMoeda = regexp.MustCompile(`[-−]\s*(?:R\$\s*)?`)
var reNumero = regexp.MustCompile(`[-−]?\d+(?:[.,]\d+)*`)
var decimalDados = regexp.MustCompile(`^-?\d+(?:[.,]\d+)?$`)

// NumerosDoTexto lê a apresentação brasileira do resumo e do assistente.
func NumerosDoTexto(s string) Numeros {
	s = sinalMoeda.ReplaceAllString(s, "-")
	out := Numeros{}
	for _, m := range reNumero.FindAllString(s, -1) {
		m = strings.ReplaceAll(m, "−", "-")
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
	for m := range NumerosDoTexto(s) {
		if !n[m] {
			return false
		}
	}
	return true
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
		if decimalDados.MatchString(x) {
			n[normalizar(x)] = true
		}
	}
}

var campoPessoal = regexp.MustCompile(`(?i)cpf|cnpj|telefone|celular|email|endereco|logradouro|bairro|^cep$|complemento|documento|whatsapp|endereços|endereço`)
