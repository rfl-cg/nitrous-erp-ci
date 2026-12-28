package assistente

import (
	"bytes"
	"context"
	"encoding/json"
	"strconv"

	"nitrous/api/internal/ai"
)

// IA-V2-04: resultados enxutos. Uma lista com centenas de linhas custa tokens a cada rodada e não ajuda o modelo: ele precisa do total, das primeiras linhas
// e de saber quanto ficou de fora. Este é o ÚNICO afunilador de resultados de leitura do Assistente; o MCP externo continua recebendo o resultado inteiro.
// Os números seguem exatos (json.Number, sem passar por float) e o afunilamento acontece ANTES da conferência dos números citados (ai.RunVerified),
// então o modelo só pode citar o que viu.

// linhasMaximas é quantas linhas de cada lista voltam ao modelo.
const linhasMaximas = 25

// profundidadeMaxima é até onde procuramos listas dentro do resultado (objeto → lista de objetos → …).
const profundidadeMaxima = 4

// EnxugarResultado afunila o resultado de uma ferramenta de leitura: listas de objetos com mais de max linhas ficam com as max primeiras, o total
// e o resto («<campo>_total» e «<campo>_mais»); lista na raiz vira {"linhas","total_linhas","mais_linhas","aviso"}; colunas nulas ou vazias saem.
// Valor que não é JSON de objeto ou lista volta como veio.
func EnxugarResultado(v any, max int) any {
	x, ok := resultadoJSON(v)
	if !ok {
		return v
	}
	switch raiz := x.(type) {
	case []any:
		total := len(raiz)
		linhas := enxugarValor(raiz[:min(total, max)], max, 1).([]any)
		if total <= max {
			return linhas
		}
		return map[string]any{"linhas": linhas, "total_linhas": total, "mais_linhas": total - max, "aviso": "Lista cortada: faltam " + strconv.Itoa(total-max) + " registros. Refine o filtro para ver outros."}
	case map[string]any:
		return enxugarValor(raiz, max, 0)
	}
	return x
}

func enxugarValor(x any, max, nivel int) any {
	switch v := x.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, e := range v {
			if e == nil || e == "" {
				continue // coluna sem valor: não gasta token
			}
			if l, ok := e.([]any); ok && nivel < profundidadeMaxima && len(l) > max && listaDeObjetos(l) {
				out[k] = enxugarValor(l[:max], max, nivel+1)
				out[k+"_total"] = len(l)
				out[k+"_mais"] = len(l) - max
				continue
			}
			out[k] = enxugarValor(e, max, nivel+1)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = enxugarValor(e, max, nivel+1)
		}
		return out
	}
	return x
}

func listaDeObjetos(l []any) bool {
	_, ok := l[0].(map[string]any)
	return ok
}

// EnxugarFerramentas devolve cópias das ferramentas de leitura cujo resultado já sai afunilado. As originais (do MCP) não mudam.
func EnxugarFerramentas(tools []ai.ToolDef) []ai.ToolDef {
	out := make([]ai.ToolDef, len(tools))
	for i, t := range tools {
		out[i] = t
		if !t.ReadOnly {
			continue
		}
		run := t.Run
		out[i].Run = func(ctx context.Context, args json.RawMessage) (any, error) {
			v, err := run(ctx, args)
			if err != nil {
				return v, err
			}
			return EnxugarResultado(v, linhasMaximas), nil
		}
	}
	return out
}

// resultadoJSON preserva números exatos nos dois tratamentos do resultado (corte e referências).
func resultadoJSON(v any) (any, bool) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, false
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var x any
	if dec.Decode(&x) != nil {
		return nil, false
	}
	return x, true
}
