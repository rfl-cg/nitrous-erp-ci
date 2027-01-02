package aprovacaomcp

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"nitrous/api/internal/platform/num"
	pt "nitrous/api/internal/platform/texto"
)

// MCP-68: ferramenta que grava por cima de um registro que já existe. Quem aprova precisa ver o que o pedido apaga ou
// reativa sem citar: o campo que a ferramenta aceita, tem valor hoje e não veio.

// vazioDepois é o «Depois» do campo omitido que fica sem valor.
const vazioDepois = "(vazio)"

// CampoAceito é um campo que a ferramenta aceita (do esquema de entrada); Filhos são os de um objeto (lista não desce).
type CampoAceito struct {
	Nome   string
	Filhos []CampoAceito
}

// Gravacao diz como a ferramenta grava. Os caminhos de Mantem, Padrao e De são relativos ao envelope, com ponto.
type Gravacao struct {
	Envelope  string            // argumento que leva os dados («compra»); vazio = no topo
	Substitui bool              // o campo omitido se perde (ou volta ao padrão); false: só o que vem muda
	Mantem    []string          // omitidos que continuam como estão
	Padrao    map[string]string // o que o omitido vira, quando não é «vazio»
	Junto     map[string]string // omitido que se mantém só se este outro campo também não vier
	De        map[string]string // nome do campo no estado, quando difere do pedido
	SeTravado []string          // omitidos que continuam quando o registro está travado pela situação («travado» no estado)
	Herda     map[string]Herdado
	Campos    []CampoAceito // preenchido pelo servidor MCP com o esquema de entrada
}

// Herdado: com o campo Com no pedido, o service preenche o omitido de outra fonte (atividade, rateio, cadastro).
type Herdado struct{ Com, Vira string }

// caminho tira o envelope do caminho de um campo do pedido; false quando o campo é de fora dele (id, tipo).
func (g *Gravacao) caminho(campo string) (string, bool) {
	if g == nil || g.Envelope == "" {
		return campo, true
	}
	return strings.CutPrefix(campo, g.Envelope+".")
}

// doEstado é o caminho do campo do pedido no estado lido.
func (g *Gravacao) doEstado(campo string) string {
	if g == nil {
		return strings.TrimPrefix(campo, "campos.")
	}
	c, _ := g.caminho(campo)
	raiz, resto := c, ""
	if i := strings.IndexAny(c, ".["); i >= 0 {
		raiz, resto = c[:i], c[i:]
	}
	if d, ok := g.De[raiz]; ok {
		return d + resto
	}
	return c
}

// aceita diz se o campo do pedido é um dos campos do registro.
func (g *Gravacao) aceita(campo string) bool {
	c, ok := g.caminho(campo)
	if !ok {
		return false
	}
	lista := g.Campos
	partes := strings.Split(c, ".")
	for i, p := range partes {
		j := slices.IndexFunc(lista, func(x CampoAceito) bool { return x.Nome == p })
		if j < 0 {
			return false
		}
		if i == len(partes)-1 {
			return true
		}
		lista = lista[j].Filhos
	}
	return false
}

// omitidos são os campos que o pedido não traz e que hoje têm valor; e as listas que vão ficar menores.
func (g *Gravacao) omitidos(pedido, estado map[string]any) []McpDetalhe {
	// sem o envelope no pedido, os campos vieram no topo (formato antigo de atualizar_loja)
	if g.Envelope != "" {
		if m, ok := pedido[g.Envelope].(map[string]any); ok {
			pedido = m
		}
	}
	out := []McpDetalhe{}
	raiz, travado := pedido, estado["travado"] == true
	var anda func(campos []CampoAceito, pedido, estado map[string]any, prefixo string)
	anda = func(campos []CampoAceito, pedido, estado map[string]any, prefixo string) {
		for _, c := range campos {
			caminho := prefixo + c.Nome
			if c.Nome == "id" || slices.Contains(g.Mantem, caminho) || travado && slices.Contains(g.SeTravado, caminho) {
				continue
			}
			if outro, ok := g.Junto[caminho]; ok && pedido[outro] == nil {
				continue
			}
			nome := c.Nome
			if d, ok := g.De[caminho]; ok {
				nome = d
			}
			hoje := pega(estado, nome)
			rot := caminho
			if g.Envelope != "" && g.Envelope != "campos" {
				rot = g.Envelope + "." + caminho
			}
			veio := pedido[c.Nome]
			if veio == nil {
				padrao, temPadrao := g.Padrao[caminho]
				if h, ok := g.Herda[caminho]; ok && preenchido(pega(raiz, h.Com)) {
					if !preenchido(hoje) {
						continue // nada a perder: o que a outra fonte trouxer não apaga dado
					}
					padrao, temPadrao = h.Vira, true
				}
				if n := nomeDoID(estado, nome); n != "" && hoje != nil {
					hoje = n
				}
				out = append(out, g.perde(c, caminho, rot, hoje, padrao, temPadrao)...)
				continue
			}
			switch v := veio.(type) {
			case map[string]any:
				h, ok := hoje.(map[string]any)
				switch {
				case !ok:
				case len(c.Filhos) > 0:
					anda(c.Filhos, v, h, caminho+".")
				default:
					// mapa livre (campos_extras): a chave que não veio se perde junto
					out = append(out, chavesPerdidas(h, v, rot)...)
				}
			case []any:
				// lista de objetos menor que a de hoje: as linhas do fim não aparecem na comparação por posição
				if h, ok := hoje.([]any); ok && len(v) < len(h) && temObjeto(h) {
					out = append(out, McpDetalhe{Campo: rotulo(rot), Antes: itens(len(h)), Depois: itens(len(v))})
				}
			}
		}
	}
	anda(g.Campos, pedido, estado, "")
	return out
}

// preenchido: o valor existe e não é texto nem lista vazia.
func preenchido(v any) bool {
	if l, ok := v.([]any); ok {
		return len(l) > 0
	}
	return v != nil && v != ""
}

// pega lê um caminho com ponto («situacao.id») no estado.
func pega(m map[string]any, caminho string) any {
	raiz, resto, tem := strings.Cut(caminho, ".")
	if !tem {
		return m[raiz]
	}
	f, ok := m[raiz].(map[string]any)
	if !ok {
		return nil
	}
	return pega(f, resto)
}

// nomeDoID é o nome que o estado leva ao lado de um id («centro_custo_id» → «centro_custo_nome», «situacao.id» →
// «situacao.nome»): quem aprova lê o nome, não o uuid.
func nomeDoID(estado map[string]any, campo string) string {
	for sufixo, troca := range map[string]string{"_id": "_nome", ".id": ".nome"} {
		if base, ok := strings.CutSuffix(campo, sufixo); ok {
			n, _ := pega(estado, base+troca).(string)
			return n
		}
	}
	return ""
}

// perde é a linha (ou as linhas, num objeto) de um campo omitido; nada quando o estado já é o que vai ficar.
func (g *Gravacao) perde(c CampoAceito, caminho, rot string, hoje any, padrao string, temPadrao bool) []McpDetalhe {
	var antes string
	switch h := hoje.(type) {
	case nil:
		return nil
	case map[string]any:
		if len(c.Filhos) == 0 {
			return chavesPerdidas(h, nil, rot)
		}
		out := []McpDetalhe{}
		for _, f := range c.Filhos {
			if slices.Contains(g.Mantem, caminho+"."+f.Nome) {
				continue
			}
			p, tem := g.Padrao[caminho+"."+f.Nome]
			out = append(out, g.perde(f, caminho+"."+f.Nome, rot+"."+f.Nome, h[f.Nome], p, tem)...)
		}
		return out
	case []any:
		if len(h) == 0 {
			return nil
		}
		if temObjeto(h) {
			antes = itens(len(h))
		} else {
			partes := make([]string, 0, len(h))
			for _, e := range h {
				partes = append(partes, texto(e))
			}
			antes = pt.Reticencias(strings.Join(partes, ", "), maxValor+1)
		}
	default:
		antes = texto(h)
	}
	depois := vazioDepois
	switch {
	case temPadrao:
		depois = padrao
		if mesmoValor(antes, depois) {
			return nil
		}
	case semValor(antes):
		return nil
	case hoje == true:
		depois = "não"
	}
	return []McpDetalhe{{Campo: rotulo(rot), Antes: antes, Depois: depois}}
}

// chavesPerdidas são as linhas das chaves de um mapa livre que hoje têm valor e não vieram.
func chavesPerdidas(hoje, veio map[string]any, rot string) []McpDetalhe {
	out := []McpDetalhe{}
	for _, k := range slices.Sorted(maps.Keys(hoje)) {
		if _, ok := veio[k]; ok {
			continue
		}
		if antes := texto(hoje[k]); antes != "—" {
			out = append(out, McpDetalhe{Campo: rotulo(rot + "." + k), Antes: antes, Depois: vazioDepois})
		}
	}
	return out
}

// mesmoValor compara como número quando os dois são («1.0000» e «1»).
func mesmoValor(a, b string) bool {
	x, okA := num.Texto(a)
	y, okB := num.Texto(b)
	return a == b || okA && okB && x.Equal(y)
}

// semValor: o que omitir não muda (vazio, «não» e zero).
func semValor(s string) bool {
	if s == "—" || s == "não" {
		return true
	}
	n, ok := num.Texto(s)
	return ok && n.IsZero()
}

func temObjeto(l []any) bool {
	return slices.ContainsFunc(l, func(e any) bool { _, ok := e.(map[string]any); return ok })
}

func itens(n int) string {
	if n == 1 {
		return "1 item"
	}
	return fmt.Sprintf("%d itens", n)
}
