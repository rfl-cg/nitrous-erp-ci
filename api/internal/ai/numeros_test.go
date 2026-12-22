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
	pedidos   []Request
}

func (p *roteiroNumeros) Chat(_ context.Context, req Request) (Response, error) {
	p.pedidos = append(p.pedidos, req)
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
	r, err := RunVerified(t.Context(), p, Request{Messages: []Message{{Role: User, Content: "Qual o total?"}}}, nil, 2, nil)
	if err != nil || strings.Contains(r.Text, "42") {
		t.Fatal(r, err)
	}
	n := Numeros{}
	out := n.registrar(`[{"telefone":"12345678","estoque":-2,"saldo":"9007199254740993.00"}]`)
	if strings.Contains(out, "12345678") || n.Confere("12345678") || n.Confere("2") || !n.Confere("-2 e 9007199254740993") {
		t.Fatal(out, n)
	}
}

func TestIALX15Formatos(t *testing.T) {
	n := Numeros{}
	out := n.registrar(`{"data":"2026-12-18","hora":"2025-03-04T10:30:00Z","quantidade":5,"emails_enviados":1234,"numero_documento":77,"EMAIL":"teste@nitrous.test","cpf_cnpj":"privado"}`)
	if strings.Contains(out, "privado") || strings.Contains(out, "nitrous.test") || !strings.Contains(out, "numero_documento") || !strings.Contains(out, "emails_enviados") {
		t.Fatal(out)
	}
	for _, s := range []string{"Matriz - 5 pedidos", "2026-12-18", "18/12/2026", "04/03/2025", "1.234", "77", "Matriz-5"} {
		if !n.Confere(s) {
			t.Error(s, n)
		}
	}
	for _, s := range []string{"-5", "saldo -R$ 5", "1,234", "19/12/2026"} {
		if n.Confere(s) {
			t.Error(s, n)
		}
	}
	n = Numeros{}
	n.registrar(`{"peso":"1.234"}`)
	if n.Confere("1.234") || !n.Confere("1,234") {
		t.Fatal(n)
	}
}

func TestIALX15Contexto(t *testing.T) {
	p := &roteiroNumeros{respostas: []Response{{Text: "Antes 25, agora 30."}}}
	r, err := RunVerified(t.Context(), p, Request{Messages: []Message{{Role: Assistant, Content: "25"}, {Role: User, Content: "30"}}}, nil, 2, nil)
	if err != nil || r.Text != "Antes 25, agora 30." {
		t.Fatal(r, err)
	}
	tool := ToolDef{Tool: Tool{Name: "propor_venda"}, Run: func(context.Context, json.RawMessage) (any, error) { return map[string]int{"parcelas": 2}, nil }}
	p = &roteiroNumeros{respostas: []Response{{ToolCalls: []ToolCall{{Name: tool.Name, Args: json.RawMessage(`{"valor":150}`)}}}, {Text: "Proposta de R$ 150,00 em 2 parcelas pronta."}}}
	r, err = RunVerified(t.Context(), p, Request{}, []ToolDef{tool}, 2, nil)
	if err != nil || !strings.HasPrefix(r.Text, "Proposta") {
		t.Fatal(r, err)
	}
}

func TestIALX15LimiteECorrecao(t *testing.T) {
	leituras := 0
	tool := ToolDef{Tool: Tool{Name: "ler"}, ReadOnly: true, Run: func(context.Context, json.RawMessage) (any, error) { leituras++; return 5, nil }}
	c := ToolCall{Name: tool.Name}
	p := &roteiroNumeros{respostas: []Response{{ToolCalls: []ToolCall{c, c, c, c}}, {Text: "Total 42"}, {ToolCalls: []ToolCall{c}}}}
	r, err := RunVerified(t.Context(), p, Request{}, []ToolDef{tool}, 2, nil)
	if err != nil || leituras != 3 || !strings.Contains(r.Text, "não conferidos") {
		t.Fatal(r, err, leituras)
	}
	req := p.pedidos[2]
	m := req.Messages
	if len(req.Tools) != 1 || !strings.Contains(m[4].Content, "limite de 3 leituras") || m[5].Role != Assistant || m[5].Content != "Total 42" || !strings.Contains(m[6].Content, "42") {
		t.Fatal(req)
	}
}

func TestIALX15PrivacidadeComposta(t *testing.T) {
	for _, k := range strings.Fields("cliente_telefone cliente_documento condutor_cpf loja_cnpj cnpj_receb remetente_email admin_email email_retorno endereco_entrega whatsapp_url documento_formatado") {
		t.Run(k, func(t *testing.T) {
			n := Numeros{}
			if out := n.registrar(`[{"` + k + `":"9876"}]`); out != "[{}]" || n.Confere("9876") {
				t.Fatal(out, n)
			}
		})
	}
	for _, k := range strings.Fields("emails_enviados tem_cpf sem_telefone total_emails pedir_documento numero_documento") {
		in := `{"` + k + `":5}`
		n := Numeros{}
		if out := n.registrar(in); out != in || !n.Confere("5") {
			t.Fatal(out, n)
		}
	}
	n := Numeros{}
	out := n.registrar(`{"notas":["teste@nitrous.test",{"texto":"tel 98765-4321"}]}`)
	if strings.Contains(out, "nitrous.test") || strings.Contains(out, "98765") {
		t.Fatal(out)
	}
}

func TestIALX15HoraEZeros(t *testing.T) {
	n := Numeros{}
	n.registrar(`{"data":"2026-12-18T10:30:00Z","saldo":"-000.50","qtd":"005"}`)
	if !n.Confere("às 10:30, 5 e -0,5") || !n.Confere("05") || n.Confere("10:31") || !NumerosDoTexto("5").Confere("05") {
		t.Fatal(n)
	}
}

func TestIALX15CorrecaoComChamada(t *testing.T) {
	leituras := 0
	tool := ToolDef{Tool: Tool{Name: "ler"}, ReadOnly: true, Run: func(context.Context, json.RawMessage) (any, error) { leituras++; return 5, nil }}
	calls := []ToolCall{{Name: tool.Name}}
	p := &roteiroNumeros{respostas: []Response{{ToolCalls: calls}, {Text: "Total 42"}, {Text: "Total 5", ToolCalls: calls}}}
	r, err := RunVerified(t.Context(), p, Request{}, []ToolDef{tool}, 2, nil)
	if err != nil || leituras != 1 || r.Text != "Total 5" {
		t.Fatal(r, err, leituras)
	}
}

func TestLX15CodigoNaoComprovaEstoque(t *testing.T) {
	n := NumerosDoTexto("Resposta do ROB04.")
	if !n.Confere("Protocolo ERP123.") || n.Confere("Temos 10 unidades.") || n.Confere("Temos 4 unidades.") {
		t.Fatal(n)
	}
}
