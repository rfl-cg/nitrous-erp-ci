package ai

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type roteiroNumeros struct {
	Fake
	respostas []Response
}

func (p *roteiroNumeros) Chat(_ context.Context, req Request) (Response, error) {
	r := p.respostas[0]
	p.respostas = p.respostas[1:]
	return r, nil
}

func TestLX15Conferencia(t *testing.T) {
	for _, tt := range []struct{ texto, correcao, esperado string }{
		{"R$ 1.234,56", "", "R$ 1.234,56"},
		{"R$ 123456", "R$ 1.234,56", "R$ 1.234,56"},
		{"R$ 99", "R$ 99", "Números não conferidos"},
		{"-R$ 1.234,56", "R$ 12,34", "Números não conferidos"},
	} {
		leituras := 0
		tool := ToolDef{Tool: Tool{Name: "relatorio"}, ReadOnly: true, Run: func(context.Context, json.RawMessage) (any, error) {
			leituras++
			return map[string]any{"total": "1234.56", "id": 99, "nome": "produto 99"}, nil
		}}
		p := &roteiroNumeros{respostas: []Response{{ToolCalls: []ToolCall{{Name: tool.Name}}}, {Text: tt.texto}, {Text: tt.correcao, Usage: Usage{InputTokens: 10}}}}
		r, err := RunVerified(t.Context(), p, Request{}, []ToolDef{tool}, 2, nil)
		if err != nil || leituras != 1 || !strings.HasPrefix(r.Text, tt.esperado) || (tt.correcao != "") != (r.Usage.InputTokens == 10) {
			t.Fatalf("%+v: %+v %v", tt, r, err)
		}
	}
}

func TestLX15SemEvidencia(t *testing.T) {
	p := &roteiroNumeros{respostas: []Response{{Text: "Total 42"}}}
	r, err := RunVerified(t.Context(), p, Request{Messages: []Message{{Role: User, Content: "42"}}}, nil, 2, nil)
	if err != nil || strings.Contains(r.Text, "42") {
		t.Fatal(r, err)
	}
	n := Numeros{}
	out := n.registrar(`[{"telefone":"12345678","estoque":-2,"saldo":"9007199254740993.00"}]`)
	if strings.Contains(out, "12345678") || n.Confere("12345678") || n.Confere("2") || !n.Confere("-2 e 9007199254740993") {
		t.Fatal(out, n)
	}
}
