package assistente

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"nitrous/api/internal/ai"
)

type linhaVenda struct {
	ID    int    `json:"id"`
	Nome  string `json:"nome"`
	Valor string `json:"valor"`
	Obs   string `json:"obs"`
	Nota  *int   `json:"nota"`
}

func listaDeVendas(n int) []linhaVenda {
	out := make([]linhaVenda, n)
	for i := range out {
		out[i] = linhaVenda{ID: i + 1, Nome: fmt.Sprintf("Cliente %d", i+1), Valor: "12345678901234567890.12"}
	}
	return out
}

// IA-V2-04: uma lista de 500 linhas volta com o total, as primeiras linhas e o resto; os números seguem exatos.
func TestIAResultadoEnxuto(t *testing.T) {
	tool := ai.ToolDef{Tool: ai.Tool{Name: "listar_vendas"}, ReadOnly: true,
		Run: func(context.Context, json.RawMessage) (any, error) {
			return map[string]any{"itens": listaDeVendas(500), "total_geral": json.Number("98765432109876543210.55"), "pagina": 1}, nil
		}}
	raiz := ai.ToolDef{Tool: ai.Tool{Name: "listar_raiz"}, ReadOnly: true,
		Run: func(context.Context, json.RawMessage) (any, error) { return listaDeVendas(500), nil }}
	curta := ai.ToolDef{Tool: ai.Tool{Name: "listar_curta"}, ReadOnly: true,
		Run: func(context.Context, json.RawMessage) (any, error) { return listaDeVendas(3), nil }}
	escrita := ai.ToolDef{Tool: ai.Tool{Name: "propor_x"},
		Run: func(context.Context, json.RawMessage) (any, error) { return listaDeVendas(500), nil }}
	orig := []ai.ToolDef{tool, raiz, curta, escrita}
	env := EnxugarFerramentas(orig)

	roda := func(td ai.ToolDef) map[string]json.RawMessage {
		v, err := td.Run(context.Background(), nil)
		if err != nil {
			panic(err)
		}
		b, _ := json.Marshal(v)
		var m map[string]json.RawMessage
		_ = json.Unmarshal(b, &m)
		return m
	}
	var n int
	m := roda(env[0])
	_ = json.Unmarshal(m["itens_total"], &n)
	if n != 500 {
		t.Errorf("itens_total = %d", n)
	}
	_ = json.Unmarshal(m["itens_mais"], &n)
	if n != 500-linhasMaximas {
		t.Errorf("itens_mais = %d", n)
	}
	var itens []map[string]any
	_ = json.Unmarshal(m["itens"], &itens)
	if len(itens) != linhasMaximas {
		t.Errorf("linhas = %d, quero %d", len(itens), linhasMaximas)
	}
	if _, tem := itens[0]["obs"]; tem {
		t.Error("coluna vazia deveria sair")
	}
	if _, tem := itens[0]["nota"]; tem {
		t.Error("coluna nula deveria sair")
	}
	if string(m["total_geral"]) != "98765432109876543210.55" {
		t.Errorf("número perdeu a exatidão: %s", m["total_geral"])
	}
	if s, _ := itens[0]["valor"].(string); s != "12345678901234567890.12" {
		t.Errorf("valor em texto mudou: %v", itens[0]["valor"])
	}
	// lista na raiz: ganha o envelope com o resto; lista curta volta sem envelope
	r := roda(env[1])
	_ = json.Unmarshal(r["mais_linhas"], &n)
	if err := json.Unmarshal(r["linhas"], &itens); err != nil || len(itens) != linhasMaximas {
		t.Fatalf("raiz sem corte: %d linhas (%v)", len(itens), err)
	}
	if n != 475 || r["aviso"] == nil {
		t.Errorf("raiz: %v", r)
	}
	if v, _ := env[2].Run(context.Background(), nil); len(v.([]any)) != 3 {
		t.Errorf("lista curta mudou: %v", v)
	}
	// escrita (proposta) não passa pelo afunilador; as ferramentas originais (as do MCP externo) seguem devolvendo tudo
	if v, _ := env[3].Run(context.Background(), nil); len(v.([]linhaVenda)) != 500 {
		t.Error("ferramenta que não é de leitura foi afunilada")
	}
	if v, _ := orig[0].Run(context.Background(), nil); len(v.(map[string]any)["itens"].([]linhaVenda)) != 500 {
		t.Error("a ferramenta original foi alterada")
	}
}
