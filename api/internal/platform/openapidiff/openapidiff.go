// Package openapidiff compara duas especificações OpenAPI e lista as quebras de
// compatibilidade para clientes existentes (API-01). Adições passam.
//
// Quebra: operação ou resposta removida; na resposta, campo removido, campo
// obrigatório que virou opcional, valor de enum novo, tipo ampliado ou membro novo
// de oneOf/anyOf; na requisição, campo ou parâmetro novo obrigatório, valor de enum
// removido, campo removido com additionalProperties:false, tipo estreitado, corpo ou
// tipo de conteúdo removido, membro de oneOf/anyOf removido. Renomear parâmetro de
// caminho ({id}→{pedido}) e reordenar oneOf/anyOf não quebram. Sem dependências externas: a spec é lida como JSON genérico.
package openapidiff

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

type spec = map[string]any

var metodos = []string{"get", "put", "post", "delete", "patch", "head", "options"}

// Comparar devolve as quebras de `novo` em relação a `antigo` (ordenadas).
func Comparar(antigo, novo []byte) ([]string, error) {
	var a, n spec
	if err := json.Unmarshal(antigo, &a); err != nil {
		return nil, fmt.Errorf("spec base: %w", err)
	}
	if err := json.Unmarshal(novo, &n); err != nil {
		return nil, fmt.Errorf("spec nova: %w", err)
	}
	c := &comp{a: a, n: n, vistos: map[string]bool{}}
	c.paths()
	sort.Strings(c.quebras)
	return c.quebras, nil
}

type comp struct {
	a, n    spec
	vistos  map[string]bool
	quebras []string
}

func (c *comp) quebra(f string, args ...any) { c.quebras = append(c.quebras, fmt.Sprintf(f, args...)) }

func mapa(v any) map[string]any { m, _ := v.(map[string]any); return m }

func (c *comp) paths() {
	pa, pn := c.normalizar(mapa(c.a["paths"])), c.normalizar(mapa(c.n["paths"]))
	for rota, itemA := range pa {
		itemN := mapa(pn[rota].item)
		for _, m := range metodos {
			opA := mapa(mapa(itemA.item)[m])
			if opA == nil {
				continue
			}
			opN := mapa(itemN[m])
			if opN == nil {
				c.quebra("operação removida: %s %s", strings.ToUpper(m), rota)
				continue
			}
			c.operacao(strings.ToUpper(m)+" "+rota, opA, opN, itemA.params, pn[rota].params)
		}
	}
}

type rotaNorm struct {
	item   any
	params map[string]int // nome do parâmetro de caminho -> posição
}

// normalizar troca {nome} por {} nas chaves de paths e guarda a posição de cada parâmetro.
func (c *comp) normalizar(paths map[string]any) map[string]rotaNorm {
	out := map[string]rotaNorm{}
	for rota, item := range paths {
		pos := map[string]int{}
		var sb strings.Builder
		for i := 0; i < len(rota); i++ {
			if rota[i] != '{' {
				sb.WriteByte(rota[i])
				continue
			}
			j := strings.IndexByte(rota[i:], '}')
			if j < 0 {
				sb.WriteString(rota[i:])
				break
			}
			pos[rota[i+1:i+j]] = len(pos)
			sb.WriteString("{}")
			i += j
		}
		out[sb.String()] = rotaNorm{item: item, params: pos}
	}
	return out
}

func (c *comp) operacao(nome string, a, n map[string]any, posA, posN map[string]int) {
	pa := parametros(a["parameters"], c.a, posA)
	for chave, pn := range parametros(n["parameters"], c.n, posN) {
		antigo, existia := pa[chave]
		if !existia {
			if obrig, _ := pn["required"].(bool); obrig {
				c.quebra("%s: parâmetro obrigatório novo %s", nome, chave)
			}
			continue
		}
		if ao, _ := antigo["required"].(bool); !ao {
			if no, _ := pn["required"].(bool); no {
				c.quebra("%s: parâmetro %s passou a ser obrigatório", nome, chave)
			}
		}
		c.schema(nome+" parâmetro "+chave, mapa(antigo["schema"]), mapa(pn["schema"]), false)
	}
	if ra, rn := mapa(a["requestBody"]), mapa(n["requestBody"]); ra != nil {
		if rn == nil {
			c.quebra("%s: corpo da requisição removido", nome)
		} else {
			c.conteudo(nome+" requisição", mapa(c.resolver(ra, c.a)["content"]), mapa(c.resolver(rn, c.n)["content"]), false)
		}
	} else if rn != nil {
		if obrig, _ := rn["required"].(bool); obrig {
			c.quebra("%s: corpo da requisição passou a ser obrigatório", nome)
		}
	}
	respA, respN := mapa(a["responses"]), mapa(n["responses"])
	for status, ra := range respA {
		rn, ok := respN[status]
		if !ok {
			c.quebra("%s: resposta %s removida", nome, status)
			continue
		}
		c.conteudo(fmt.Sprintf("%s resposta %s", nome, status),
			mapa(c.resolver(mapa(ra), c.a)["content"]), mapa(c.resolver(mapa(rn), c.n)["content"]), true)
	}
}

func parametros(v any, doc spec, pos map[string]int) map[string]map[string]any {
	out := map[string]map[string]any{}
	l, _ := v.([]any)
	for _, p := range l {
		m := mapa(p)
		if r, ok := m["$ref"].(string); ok {
			m = mapa(resolverRef(doc, r))
		}
		if m == nil {
			continue
		}
		in, _ := m["in"].(string)
		nome, _ := m["name"].(string)
		if i, ok := pos[nome]; ok && in == "path" {
			out[fmt.Sprintf("path:#%d", i)] = m // renomear {id} não quebra
			continue
		}
		out[in+":"+nome] = m
	}
	return out
}

// resolver segue cadeias de $ref (com limite de profundidade).
func (c *comp) resolver(m map[string]any, doc spec) map[string]any {
	for i := 0; i < 32; i++ {
		r, ok := m["$ref"].(string)
		if !ok {
			return m
		}
		x := mapa(resolverRef(doc, r))
		if x == nil {
			return m
		}
		m = x
	}
	return m
}

func resolverRef(doc spec, ref string) any {
	if !strings.HasPrefix(ref, "#/") {
		return nil
	}
	var cur any = doc
	for _, p := range strings.Split(ref[2:], "/") {
		p = strings.ReplaceAll(strings.ReplaceAll(p, "~1", "/"), "~0", "~")
		cur = mapa(cur)[p]
	}
	return cur
}

func (c *comp) conteudo(nome string, a, n map[string]any, resposta bool) {
	for tipo, ma := range a {
		mn, ok := n[tipo]
		if !ok {
			c.quebra("%s: tipo de conteúdo %s removido", nome, tipo)
			continue
		}
		c.schema(nome, mapa(mapa(ma)["schema"]), mapa(mapa(mn)["schema"]), resposta)
	}
}

// schema compara dois schemas. resposta=true: o cliente lê (o novo não pode ampliar);
// resposta=false: o cliente envia (o novo não pode estreitar).
func (c *comp) schema(caminho string, a, n map[string]any, resposta bool) {
	if a == nil || n == nil {
		return // inclui additionalProperties booleano
	}
	refA, _ := a["$ref"].(string)
	refN, _ := n["$ref"].(string)
	if refA != "" || refN != "" {
		chave := fmt.Sprintf("%s|%s|%v", refA, refN, resposta)
		if c.vistos[chave] {
			return
		}
		c.vistos[chave] = true
	}
	a, n = c.resolver(a, c.a), c.resolver(n, c.n)

	c.tipos(caminho, a, n, resposta)
	c.enum(caminho, a, n, resposta)

	pa, pn := mapa(a["properties"]), mapa(n["properties"])
	reqA, reqN := conjunto(a["required"]), conjunto(n["required"])
	semExtras := n["additionalProperties"] == false
	for nome, sa := range pa {
		sn, ok := pn[nome]
		if !ok {
			if resposta {
				c.quebra("%s: campo removido %s", caminho, nome)
			} else if semExtras {
				c.quebra("%s: campo %s removido da requisição (additionalProperties:false rejeita quem ainda o envia)", caminho, nome)
			}
			continue
		}
		c.schema(caminho+"."+nome, mapa(sa), mapa(sn), resposta)
		if resposta && reqA[nome] && !reqN[nome] {
			c.quebra("%s: campo %s deixou de ser obrigatório na resposta", caminho, nome)
		}
	}
	if !resposta {
		for nome := range reqN {
			if !reqA[nome] {
				c.quebra("%s: campo %s passou a ser obrigatório", caminho, nome)
			}
		}
	}
	c.schema(caminho+"[]", mapa(a["items"]), mapa(n["items"]), resposta)
	c.schema(caminho+"{}", mapa(a["additionalProperties"]), mapa(n["additionalProperties"]), resposta)
	for _, k := range []string{"allOf", "anyOf", "oneOf"} {
		c.composicao(caminho, k, a[k], n[k], resposta)
	}
}

// tipos: requisição aceita ampliar (integer→number, +null) e reprova estreitar; resposta, o inverso.
func (c *comp) tipos(caminho string, a, n map[string]any, resposta bool) {
	ta, tn := conjuntoTipos(a), conjuntoTipos(n)
	if len(ta) == 0 {
		return
	}
	if len(tn) == 0 {
		if resposta && !temComposicao(n) {
			c.quebra("%s: tipo %s deixou de ser declarado (resposta ampliada)", caminho, nomes(ta))
		}
		return
	}
	cabe := func(menor, maior map[string]bool) bool { // todo tipo de menor cabe em maior
		for t := range menor {
			if !maior[t] && !(t == "integer" && maior["number"]) {
				return false
			}
		}
		return true
	}
	if !resposta && !cabe(ta, tn) {
		c.quebra("%s: tipo da requisição estreitou de %s para %s", caminho, nomes(ta), nomes(tn))
	}
	if resposta && !cabe(tn, ta) {
		c.quebra("%s: tipo da resposta mudou de %s para %s (cliente pode receber valor inesperado)", caminho, nomes(ta), nomes(tn))
	}
	if fa, fn := str(a["format"]), str(n["format"]); fa != "" && fn != "" && fa != fn {
		c.quebra("%s: formato alterado de %s para %s", caminho, fa, fn)
	}
}

func (c *comp) enum(caminho string, a, n map[string]any, resposta bool) {
	ea, en := valoresEnum(a["enum"]), valoresEnum(n["enum"])
	if resposta {
		if ea == nil {
			return
		}
		for v := range en {
			if !ea[v] {
				c.quebra("%s: valor %s adicionado ao enum da resposta", caminho, v)
			}
		}
		return
	}
	if en == nil {
		return
	}
	if ea == nil {
		c.quebra("%s: requisição passou a aceitar só um enum", caminho)
		return
	}
	for v := range ea {
		if !en[v] {
			c.quebra("%s: valor %s removido do enum da requisição", caminho, v)
		}
	}
}

// composicao casa os membros de oneOf/anyOf/allOf por $ref ou tipo, não por posição.
func (c *comp) composicao(caminho, k string, va, vn any, resposta bool) {
	la, _ := va.([]any)
	ln, _ := vn.([]any)
	if len(la) == 0 && len(ln) == 0 {
		return
	}
	ma, mn := membros(la), membros(ln)
	for chave, sa := range ma {
		sn, ok := mn[chave]
		if !ok {
			if !resposta && k != "allOf" {
				c.quebra("%s.%s: membro %s removido da requisição", caminho, k, chave)
			}
			continue
		}
		c.schema(caminho+"."+k+"<"+chave+">", mapa(sa), mapa(sn), resposta)
	}
	if resposta && k != "allOf" {
		for chave := range mn {
			if _, ok := ma[chave]; !ok {
				c.quebra("%s.%s: membro %s novo na resposta", caminho, k, chave)
			}
		}
	}
}

func membros(l []any) map[string]any {
	out := map[string]any{}
	for i, x := range l {
		m := mapa(x)
		chave := str(m["$ref"])
		if chave == "" {
			chave = "tipo:" + tipo(m) + "/" + str(m["format"])
			if tipo(m) == "" {
				chave = fmt.Sprintf("#%d", i)
			}
		}
		for n := 2; out[chave] != nil; n++ {
			chave = fmt.Sprintf("%s~%d", chave, n)
		}
		out[chave] = x
	}
	return out
}

func temComposicao(m map[string]any) bool {
	for _, k := range []string{"allOf", "anyOf", "oneOf", "$ref"} {
		if m[k] != nil {
			return true
		}
	}
	return false
}

func str(v any) string { s, _ := v.(string); return s }

func tipo(m map[string]any) string { return nomes(conjuntoTipos(m)) }

func conjuntoTipos(m map[string]any) map[string]bool {
	out := map[string]bool{}
	switch t := m["type"].(type) {
	case string:
		out[t] = true
	case []any:
		for _, x := range t {
			out[str(x)] = true
		}
	}
	return out
}

func nomes(s map[string]bool) string {
	var ss []string
	for k := range s {
		ss = append(ss, k)
	}
	sort.Strings(ss)
	return strings.Join(ss, "|")
}

func valoresEnum(v any) map[string]bool {
	l, ok := v.([]any)
	if !ok {
		return nil
	}
	out := map[string]bool{}
	for _, x := range l {
		b, _ := json.Marshal(x)
		out[string(b)] = true
	}
	return out
}

func conjunto(v any) map[string]bool {
	out := map[string]bool{}
	l, _ := v.([]any)
	for _, x := range l {
		out[str(x)] = true
	}
	return out
}
