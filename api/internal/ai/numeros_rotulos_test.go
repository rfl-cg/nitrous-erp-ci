package ai

// conferencia-58: repetir um nome ou código como a consulta devolveu passa; quantidade inventada continua barrada. As respostas
// aceitas são as que o DeepSeek deu na avaliação real de 24/12/2026 e a conferência antiga recusava.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func produtoDeTeste(codigo, nome, preco string, saldo, minimo int) map[string]any {
	return map[string]any{"codigo": codigo, "nome": nome, "preco": preco, "saldo": saldo, "minimo": minimo}
}

// consultasDeTeste são as respostas das leituras, no formato das do mundo da avaliação.
var consultasDeTeste = map[string]any{
	"produtos": map[string]any{"total": 7, "itens": []any{
		produtoDeTeste("P001", "Parafuso Sextavado 8mm", "0.45", 1200, 200),
		produtoDeTeste("P002", "Tinta Acrílica 18L Branca", "289.90", 14, 5),
		produtoDeTeste("P003", "Cimento CP-II 50kg", "38.50", 0, 30),
		produtoDeTeste("P004", "Martelo Unha 27mm", "52.00", 7, 10),
		produtoDeTeste("P005", "Furadeira de Impacto 650W", "349.00", 5, 2),
		produtoDeTeste("P006", "Luva de Raspa", "14.90", 230, 40),
		produtoDeTeste("P007", "Fita Veda Rosca 18mm", "6.50", 3, 20),
	}},
	"resumo": map[string]any{"periodo": "dezembro de 2026", "resultado_previsto": "5519.48",
		"a_receber": map[string]any{"total": "17181.65"}, "a_pagar": map[string]any{"total": "11662.17"}},
}

// responder roda uma pergunta: o modelo lê a consulta, responde «texto» e, se recusado, repete o mesmo texto na correção.
func responder(t *testing.T, anteriores []Message, consulta, texto string) (RunResult, *roteiroNumeros) {
	t.Helper()
	tool := ToolDef{Tool: Tool{Name: consulta}, ReadOnly: true, Run: func(context.Context, json.RawMessage) (any, error) { return consultasDeTeste[consulta], nil }}
	p := &roteiroNumeros{respostas: []Response{{ToolCalls: []ToolCall{{Name: consulta}}}, {Text: texto}, {Text: texto}}}
	r, err := RunVerified(t.Context(), p, Request{Messages: anteriores}, []ToolDef{tool}, 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	return r, p
}

func TestConferencia58NomesECodigos(t *testing.T) {
	for _, tt := range []struct{ consulta, texto string }{
		{"produtos", "O Cimento CP-II 50kg (código P003) está com saldo 0 e o mínimo é 30. Preço de venda: R$ 38,50."},
		{"produtos", "Só um produto está sem estoque: Cimento CP-II 50kg (código P003), preço R$ 38,50, saldo 0 e mínimo 30."},
		{"produtos", "Três produtos estão abaixo do estoque mínimo:\n\nCimento CP-II 50kg (P003): saldo 0, mínimo 30, preço R$ 38,50.\nMartelo Unha 27mm (P004): saldo 7, mínimo 10, preço R$ 52,00.\nFita Veda Rosca 18mm (P007): saldo 3, mínimo 20, preço R$ 6,50."},
		{"produtos", "Temos 5 unidades da Furadeira de Impacto 650W (código P005), com estoque mínimo de 2 e preço de R$ 349,00."},
		{"produtos", "A Tinta Acrílica 18L Branca (código P002) está com preço de R$ 289,90 e tem 14 unidades em estoque."},
		{"produtos", "Você tem 1.200 unidades do Parafuso Sextavado 8mm (código P001) em estoque. O mínimo definido é 200."},
		{"produtos", "O Martelo Unha 27mm (código P004) custa R$ 52,00. O saldo atual é de 7 unidades, abaixo do mínimo de 10."},
		{"produtos", "A Luva de Raspa (código P006) está com saldo de 230 unidades, acima do mínimo de 40. Preço: R$ 14,90."},
		{"produtos", "A fita veda rosca 18 mm (p007) tem estoque mínimo de 20 unidades e saldo 3."},
		{"produtos", "O cimento  cp-ii 50 KG está zerado; o mínimo é 30."},
		{"resumo", "O resultado previsto de dezembro de 2026 é R$ 5.519,48.\n\nA receber: R$ 17.181,65. A pagar: R$ 11.662,17."},
	} {
		if r, _ := responder(t, nil, tt.consulta, tt.texto); r.Text != tt.texto {
			t.Errorf("recusou uma resposta certa: %q -> %q", tt.texto, r.Text)
		}
	}
}

func TestConferencia58QuantidadeInventada(t *testing.T) {
	for _, texto := range []string{
		"Temos 50 sacos de cimento.",                // 50 só existe em «50kg»
		"Temos 50 sacos do Cimento CP-II 50kg.",     // nome certo, quantidade inventada
		"Há 650 unidades em estoque.",               // 650 só em «650W»
		"A furadeira é a de 650 V.",                 // outra unidade
		"O cimento vem em sacos de 50 km.",          // outra unidade
		"O produto P008 custa R$ 38,50.",            // código que nenhuma consulta devolveu
		"Temos 27 martelos.",                        // 27 só em «27mm»
		"A diferença é de R$ 50 kg.",                // dinheiro não vira rótulo
		"Custa R$ 650W.",                            // idem
		"Faltam 18 rolos de fita.",                  // 18 só em «18mm» e «18L»
		"Vendemos 4 sacos de Cimento CP-II 50kg.",   // 4 só em «P004»
		"Há 8 parafusos.",                           // 8 só em «8mm»
		"Temos 2026 unidades da Luva de Raspa.",     // ano de outra consulta, que aqui não foi feita
		"Cimento CP-II 50kg: saldo 50.",             //
		"Parafuso Sextavado 8mm: estoque 8 caixas.", //
	} {
		if r, _ := responder(t, nil, "produtos", texto); !strings.HasPrefix(r.Text, "Números não conferidos") {
			t.Errorf("aceitou quantidade inventada: %q", texto)
		}
	}
	// o ano do período não vira quantidade
	if r, _ := responder(t, nil, "resumo", "Foram vendidas 2026 unidades."); !strings.HasPrefix(r.Text, "Números não conferidos") {
		t.Errorf("aceitou o ano como quantidade: %q", r.Text)
	}
}

// A resposta anterior (que já pode citar nomes) não transforma o dígito do nome em número solto na pergunta seguinte.
func TestConferencia58Historico(t *testing.T) {
	antes := []Message{{Role: User, Content: "tem cimento 50kg?"}, {Role: Assistant, Content: "Sim: Cimento CP-II 50kg (P003), saldo 0."}}
	if r, _ := responder(t, antes, "produtos", "Temos 50 sacos."); !strings.HasPrefix(r.Text, "Números não conferidos") {
		t.Errorf("o 50 do nome virou quantidade: %q", r.Text)
	}
	texto := "O de 50kg está com saldo 0."
	if r, _ := responder(t, antes, "produtos", texto); r.Text != texto {
		t.Errorf("repetir o que a pessoa escreveu devia passar: %q", r.Text)
	}
	// quantidade que a pessoa escreveu junto da unidade continua valendo quando nenhuma consulta a traz como nome
	texto = "Anotado: 5 quilos."
	if r, _ := responder(t, []Message{{Role: User, Content: "quero 5kg de prego"}}, "produtos", texto); r.Text != texto {
		t.Errorf("a quantidade da pessoa foi recusada: %q", r.Text)
	}
}

// A correção pede só a resposta reescrita: comentário sobre a conferência não é para a pessoa.
func TestConferencia58PedidoDeCorrecao(t *testing.T) {
	_, p := responder(t, nil, "produtos", "Temos 99 sacos.")
	m := p.pedidos[2].Messages
	ultimo := m[len(m)-1].Content
	for _, pedaco := range []string{"99", "apenas", "não comente", "a pessoa não vê"} {
		if !strings.Contains(strings.ToLower(ultimo), strings.ToLower(pedaco)) {
			t.Errorf("o pedido de correção não diz «%s»: %s", pedaco, ultimo)
		}
	}
}

// O código que a pessoa escreveu em maiúsculas continua não sendo quantidade.
func TestConferencia58CodigoDaPessoa(t *testing.T) {
	antes := []Message{{Role: User, Content: "o ROB04 está cadastrado?"}}
	if r, _ := responder(t, antes, "produtos", "Temos 4 robôs."); !strings.HasPrefix(r.Text, "Números não conferidos") {
		t.Errorf("o 04 do código virou quantidade: %q", r.Text)
	}
	texto := "O ROB04 não aparece na busca."
	if r, _ := responder(t, antes, "produtos", texto); r.Text != texto {
		t.Errorf("repetir o código devia passar: %q", r.Text)
	}
}

// O texto montado com dados (resumo do dia) segue a mesma regra: rótulo se repete, o dígito dele não é número.
func TestConferencia58NumerosDosDados(t *testing.T) {
	n := NumerosDosDados(`{"itens":[{"titulo":"Estoque do Cimento 50kg","fatos":{"produtos":"3","media_30_dias":"R$ 1.234,56"}}]}`)
	for _, s := range []string{"3 produtos", "média de 30 dias: R$ 1.234,56", "o saco de 50kg", "o saco de 50 kg"} {
		if !n.Confere(s) {
			t.Error("recusou", s, n.Faltantes(s))
		}
	}
	for _, s := range []string{"50 sacos", "R$ 50 kg", "4 produtos"} {
		if n.Confere(s) {
			t.Error("aceitou", s)
		}
	}
}

// Muitas linhas não passam do teto de nomes, e os códigos delas seguem valendo.
func TestConferencia58Teto(t *testing.T) {
	linhas := make([]string, 0, maxNomes+10)
	for i := range maxNomes + 10 {
		linhas = append(linhas, fmt.Sprintf(`{"nome":"Peça número %d de %dmm"}`, i, i+1))
	}
	n := Numeros{}
	n.registrar("[" + strings.Join(linhas, ",") + "]")
	ultimo := fmt.Sprintf("%dmm", maxNomes+10)
	if n.total != maxNomes || !n.Confere("Peça número 0 de 1mm, e a de "+ultimo) || n.Confere("sobram 1 unidades") {
		t.Fatal(n.total, n.Faltantes("Peça número 0 de 1mm, e a de "+ultimo))
	}
}
