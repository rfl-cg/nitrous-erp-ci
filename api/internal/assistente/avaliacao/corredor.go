package avaliacao

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/assistente"
	"nitrous/api/internal/iagasto"
)

// Opcoes diz como a bateria roda.
type Opcoes struct {
	Provedor   ai.Provider
	Casos      []Caso
	Enxuto     bool         // aplica o afunilador de resultados do Assistente (IA-V2-04), como a empresa com o recurso ligado
	SobDemanda bool         // aplica ferramentas sob demanda do Assistente (IA-V2-01)
	Extras     []ai.ToolDef // ferramentas extras de catálogo (não sobrepõem as do mundo) para medir antes/depois com volume realista
}

// Resultado é a nota de um caso. Aprovado exige as quatro conferências.
type Resultado struct {
	Caso       Caso
	Ferramenta bool   // usou uma das ferramentas aceitas
	Numeros    bool   // trouxe todos os números esperados
	Textos     bool   // citou todos os textos esperados
	Conferido  bool   // passou na conferência dos números do laço (nenhum «Números não conferidos»)
	Resposta   string // a resposta final
	Usadas     []string
	Usage      ai.Usage
	Modelo     string
	Ms         int64
	Erro       string
}

func (r Resultado) Aprovado() bool {
	return r.Erro == "" && r.Ferramenta && r.Numeros && r.Textos && r.Conferido
}

// Relatorio junta os resultados de uma rodada da bateria.
type Relatorio struct {
	Provedor   string
	Resultados []Resultado
}

// Rodar passa cada pergunta pelo mesmo laço da conversa do Assistente: o prompt do Assistente, as ferramentas de leitura do mundo sintético,
// o embrulho de dado e a conferência dos números (ai.RunVerified). Nenhum caso fala com banco de dados.
func Rodar(ctx context.Context, o Opcoes) Relatorio {
	rel := Relatorio{Provedor: o.Provedor.Name()}
	for _, c := range o.Casos {
		tools := Ferramentas()
		if len(o.Extras) > 0 {
			vistos := make(map[string]bool, len(tools))
			for _, t := range tools {
				vistos[t.Name] = true
			}
			for _, e := range o.Extras {
				if !vistos[e.Name] {
					vistos[e.Name] = true
					tools = append(tools, e)
				}
			}
		}
		if o.Enxuto {
			tools = assistente.EnxugarFerramentas(tools)
		}
		req := assistente.PedidoAvaliacao(c.Pergunta)
		if o.SobDemanda {
			var buscaLocal bool
			tools, buscaLocal = assistente.PrepararFerramentasSobDemanda(tools, nil, o.Provedor.Name())
			if buscaLocal {
				req.System += assistente.InstrucaoSobDemanda
			}
		}
		ini := time.Now()
		r, err := ai.RunVerified(ctx, o.Provedor, req, tools, assistente.MaxVoltas, assistente.Embrulhar)
		res := Resultado{Caso: c, Resposta: r.Text, Usadas: r.ToolsUsed, Usage: r.Usage, Modelo: r.Model, Ms: time.Since(ini).Milliseconds()}
		if err != nil {
			res.Erro = err.Error()
		}
		res.Ferramenta = slices.ContainsFunc(r.ToolsUsed, func(n string) bool { return slices.Contains(c.Ferramentas, n) })
		res.Conferido = err == nil && !strings.Contains(r.Text, "Números não conferidos")
		res.Numeros = temNumeros(r.Text, c.Numeros)
		res.Textos = temTextos(r.Text, c.Textos)
		rel.Resultados = append(rel.Resultados, res)
	}
	return rel
}

var (
	reZero       = regexp.MustCompile(`(?i)\bzero\b`)
	reZeroNegado = regexp.MustCompile(`(?i)\bn[ãa]o\b[^.!?:;\n]*\bzero\b`)                             // «não é saldo zero»
	reColada     = regexp.MustCompile(`(?i)(\d)(un|und|unid|unidades?|pcs?|pçs?|cx)($|[^\p{L}\p{N}])`) // «7un» é a quantidade 7
)

func temNumeros(resposta string, esperados []string) bool {
	vistos := ai.NumerosDosDados(reColada.ReplaceAllString(resposta, "$1 $2$3")) // o dígito de um nome ou código («P003», «50kg») não conta
	for _, n := range esperados {
		// «zero» por extenso só quando o 0 é a resposta inteira e a frase não o nega
		if n == "0" && len(esperados) == 1 && reZero.MatchString(resposta) && !reZeroNegado.MatchString(resposta) {
			continue
		}
		if !vistos.Confere(n) { // todo número de «n» consta na resposta
			return false
		}
	}
	return true
}

func temTextos(resposta string, esperados []string) bool {
	baixa := strings.ToLower(resposta)
	for _, t := range esperados {
		if !strings.Contains(baixa, strings.ToLower(t)) {
			return false
		}
	}
	return true
}

// Pontuacao é a parte dos casos aprovados (0 a 1).
func (r Relatorio) Pontuacao() float64 {
	if len(r.Resultados) == 0 {
		return 0
	}
	n := 0
	for _, x := range r.Resultados {
		if x.Aprovado() {
			n++
		}
	}
	return float64(n) / float64(len(r.Resultados))
}

// Tokens soma os tokens de todas as respostas.
func (r Relatorio) Tokens() ai.Usage {
	var u ai.Usage
	for _, x := range r.Resultados {
		u.InputTokens += x.Usage.InputTokens
		u.OutputTokens += x.Usage.OutputTokens
		u.CachedTokens += x.Usage.CachedTokens
		u.CacheWriteTokens += x.Usage.CacheWriteTokens
	}
	return u
}

// TokensPorPergunta devolve a média de tokens de entrada por caso da rodada (para comparar antes/depois, IA-V2-01).
func (r Relatorio) TokensPorPergunta() int {
	if len(r.Resultados) == 0 {
		return 0
	}
	return r.Tokens().InputTokens / len(r.Resultados)
}

// CustoMicroUSD estima o custo da rodada pelos preços do código (veja iagasto.CustoEstimado).
func (r Relatorio) CustoMicroUSD() int64 {
	var t int64
	for _, x := range r.Resultados {
		t += iagasto.CustoEstimado(x.Modelo, x.Usage.InputTokens, x.Usage.CachedTokens, x.Usage.CacheWriteTokens, x.Usage.OutputTokens)
	}
	return t
}

// Texto é o relatório legível: nota geral, nota por categoria, tokens, custo e cada caso reprovado com o motivo.
func (r Relatorio) Texto() string {
	var b strings.Builder
	u := r.Tokens()
	fmt.Fprintf(&b, "Bateria do Assistente — provedor %s: %.1f%% (%d de %d casos)\n", r.Provedor, 100*r.Pontuacao(), r.aprovados(), len(r.Resultados))
	porCat := map[string][2]int{}
	for _, x := range r.Resultados {
		v := porCat[x.Caso.Categoria]
		v[1]++
		if x.Aprovado() {
			v[0]++
		}
		porCat[x.Caso.Categoria] = v
	}
	cats := make([]string, 0, len(porCat))
	for c := range porCat {
		cats = append(cats, c)
	}
	sort.Strings(cats)
	for _, c := range cats {
		fmt.Fprintf(&b, "  %-11s %d/%d\n", c, porCat[c][0], porCat[c][1])
	}
	fmt.Fprintf(&b, "Tokens: entrada %d (%d/pergunta, cache %d), saída %d; custo estimado %s\n", u.InputTokens, r.TokensPorPergunta(), u.CachedTokens, u.OutputTokens, iagasto.FormatarUSD(r.CustoMicroUSD()))
	for _, x := range r.Resultados {
		if x.Aprovado() {
			continue
		}
		fmt.Fprintf(&b, "REPROVADO %s «%s»: ferramenta=%v (usou %v) números=%v textos=%v conferido=%v %s\n  resposta: %s\n", x.Caso.ID, x.Caso.Pergunta, x.Ferramenta, x.Usadas, x.Numeros, x.Textos, x.Conferido, x.Erro, x.Resposta)
	}
	return b.String()
}

func (r Relatorio) aprovados() int {
	n := 0
	for _, x := range r.Resultados {
		if x.Aprovado() {
			n++
		}
	}
	return n
}
