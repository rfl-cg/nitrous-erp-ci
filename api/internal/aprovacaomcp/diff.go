package aprovacaomcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"nitrous/api/internal/platform/apperr"
	pt "nitrous/api/internal/platform/texto"
)

const (
	maxLinhas = 60
	maxValor  = 300
)

// McpDetalhe é uma linha do «o que vai mudar»: o campo e o valor antes e depois.
type McpDetalhe struct {
	Campo  string `json:"campo"`
	Antes  string `json:"antes" doc:"«—» quando o campo não existia ou o pedido cria um registro novo"`
	Depois string `json:"depois"`
}

type par struct{ campo, valor string }

// achatar transforma o JSON dos argumentos em linhas «campo: valor» (objetos viram caminho com ponto; listas de valores
// simples viram uma linha só; listas de objetos viram campo[1].subcampo).
func achatar(raw []byte) []par { return achatarAte(raw, maxLinhas) }

// achatarSemTeto é para o estado atual: cortado em maxLinhas, o campo que vem depois na ordem perderia o «antes».
func achatarSemTeto(raw []byte) []par { return achatarAte(raw, 0) }

func achatarAte(raw []byte, teto int) []par {
	v, ok := decodifica(raw)
	if !ok {
		return nil
	}
	var out []par
	desce(v, "", teto, &out)
	return out
}

func decodifica(raw []byte) (any, bool) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return nil, false
	}
	return v, true
}

func objeto(raw []byte) (map[string]any, bool) {
	v, _ := decodifica(raw)
	m, ok := v.(map[string]any)
	return m, ok
}

// desce acrescenta as linhas de v (teto 0 = sem limite).
func desce(v any, caminho string, teto int, out *[]par) {
	if teto > 0 && len(*out) >= teto {
		return
	}
	switch x := v.(type) {
	case map[string]any:
		chaves := make([]string, 0, len(x))
		for k := range x {
			chaves = append(chaves, k)
		}
		sort.Strings(chaves)
		for _, k := range chaves {
			c := k
			if caminho != "" {
				c = caminho + "." + k
			}
			desce(x[k], c, teto, out)
		}
	case []any:
		simples := true
		for _, e := range x {
			switch e.(type) {
			case map[string]any, []any:
				simples = false
			}
		}
		if simples || len(x) > 12 {
			if !simples {
				*out = append(*out, par{caminho, fmt.Sprintf("%d itens", len(x))})
				return
			}
			partes := make([]string, 0, len(x))
			for _, e := range x {
				partes = append(partes, texto(e))
			}
			*out = append(*out, par{caminho, strings.Join(partes, ", ")})
			return
		}
		for i, e := range x {
			desce(e, fmt.Sprintf("%s[%d]", caminho, i+1), teto, out)
		}
	default:
		*out = append(*out, par{caminho, texto(x)})
	}
}

func texto(v any) string {
	s := "—"
	switch x := v.(type) {
	case nil:
	case string:
		// TEST-19: quebra de linha ou caractere de controle no valor não pode forjar linhas no que a pessoa aprova
		if x = apperr.LimpaControle(x); strings.TrimSpace(x) != "" {
			s = x
		}
	case json.Number:
		s = x.String()
	case bool:
		s = map[bool]string{true: "sim", false: "não"}[x]
	case float64:
		s = strconv.FormatFloat(x, 'f', -1, 64)
	default:
		b, _ := json.Marshal(x)
		s = string(b)
	}
	return pt.Reticencias(s, maxValor+1) // até maxValor runas do valor e o «…»
}

// rotulo deixa o caminho legível: «campos.tipo_pessoa» vira «Tipo pessoa».
func rotulo(caminho string) string {
	c := apperr.LimpaControle(strings.TrimPrefix(caminho, "campos."))
	c = strings.ReplaceAll(strings.ReplaceAll(c, "_", " "), ".", " › ")
	if c == "" {
		return caminho
	}
	r := []rune(c)
	if r[0] >= 'a' && r[0] <= 'z' {
		r[0] -= 'a' - 'A'
	}
	return string(r)
}

// Detalhes monta o «antes e depois». antes é o estado atual do registro (nil: pedido que cria). Em pedido que altera, só
// entram os campos que mudam. Com g (ferramenta que grava por cima, MCP-68), o «antes» é procurado também dentro do
// envelope do pedido e, se ela substitui o registro, o campo omitido que hoje tem valor aparece com o que vai virar.
func Detalhes(argumentos, antes []byte, g *Gravacao) []McpDetalhe {
	depois := achatar(argumentos)
	var anteriores map[string]string
	var estado map[string]any
	if len(antes) > 0 {
		anteriores = map[string]string{}
		for _, p := range achatarSemTeto(antes) {
			anteriores[p.campo] = p.valor
		}
		estado, _ = objeto(antes)
	}
	substitui := g != nil && g.Substitui && estado != nil
	out := []McpDetalhe{}
	for _, p := range depois {
		if p.campo == "id" && anteriores != nil {
			continue
		}
		campo := g.doEstado(p.campo)
		a := "—"
		if anteriores != nil {
			// «null» num campo que o registro substituído perde é o mesmo que omitir: sai na parte dos omitidos
			if substitui && p.valor == "—" && g.aceita(p.campo) {
				continue
			}
			if v, ok := anteriores[campo]; ok {
				a = v
			}
			if a == p.valor {
				continue
			}
		}
		out = append(out, McpDetalhe{Campo: rotulo(p.campo), Antes: a, Depois: p.valor})
	}
	if substitui {
		if pedido, ok := objeto(argumentos); ok {
			out = append(out, g.omitidos(pedido, estado)...)
		}
	}
	return out
}

// resumo é a linha da fila: os primeiros campos do pedido.
func resumo(argumentos []byte) string {
	var partes []string
	for _, p := range achatar(argumentos) {
		if p.valor == "—" || strings.HasSuffix(p.campo, "id") || strings.Contains(p.campo, "_id") {
			continue
		}
		partes = append(partes, rotulo(p.campo)+": "+p.valor)
		if len(partes) == 4 {
			break
		}
	}
	return pt.Reticencias(strings.Join(partes, " · "), 221) // até 220 runas e o «…»
}
