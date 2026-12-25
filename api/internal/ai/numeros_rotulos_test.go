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
	return responderCom(t, anteriores, consultasDeTeste[consulta], texto)
}

// responderCom é o responder com a saída da leitura dada pelo teste.
func responderCom(t *testing.T, anteriores []Message, saida any, texto string) (RunResult, *roteiroNumeros) {
	t.Helper()
	tool := ToolDef{Tool: Tool{Name: "ler"}, ReadOnly: true, Run: func(context.Context, json.RawMessage) (any, error) { return saida, nil }}
	p := &roteiroNumeros{respostas: []Response{{ToolCalls: []ToolCall{{Name: tool.Name}}}, {Text: texto}, {Text: texto}}}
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
	if len(n.vistos) != maxNomes || !n.Confere("Peça número 0 de 1mm, e a de "+ultimo) || n.Confere("sobram 1 unidades") {
		t.Fatal(len(n.vistos), n.Faltantes("Peça número 0 de 1mm, e a de "+ultimo))
	}
}

func registro(campos ...string) map[string]any {
	m := map[string]any{"saldo": 0}
	for i := 0; i+1 < len(campos); i += 2 {
		m[campos[i]] = campos[i+1]
	}
	return map[string]any{"itens": []any{m}, "total": 1}
}

// Os exemplos da revisão independente (24/12/2026): número que só vem do texto de um registro não passa.
func TestConferencia58RevisaoRecusa(t *testing.T) {
	for _, tt := range []struct {
		saida any
		texto string
	}{
		{registro("observacao", "R$ 5.000"), "A receber: R$ 5.000."},
		{registro("nome", "Saldo devedor R$ 9.999,99"), "Saldo devedor R$ 9.999,99"},
		{registro("nome", "Kit 500ml"), "**R$** 500 ml"},
		{registro("observacao", "Total 900"), "O total 900 reais."},
		{registro("nome", "100 unidades"), "Temos 100 unidades em estoque."},
		{registro("observacao", "100 unidades"), "Temos 100 unidades em estoque."},
		{registro("observacoes", "vence dia 31/02/2030"), "Vence dia 31/02/2030."},
		{registro("mensagem", "pedido 4500 confirmado"), "O pedido 4500 confirmado."},
		{registro("nome", "Saco 100 unidades"), "Temos 100 unidades em estoque."},
		{registro("nome", "Copo 200ml c/ 100un"), "O saldo é de 100 un em estoque."},
		{registro("observacao", "parcelar em 12x"), "O cliente tem 12 x atrasadas."},
		{registro("nome", "Copo 12x"), "O cliente tem 12 x atrasadas."},
		{registro("nome", "Kit 2 a 5 anos"), "Temos 2 a menos."},
	} {
		if r, _ := responderCom(t, nil, tt.saida, tt.texto); !strings.HasPrefix(r.Text, "Números não conferidos") {
			t.Errorf("aceitou %q com a consulta %v", tt.texto, tt.saida)
		}
	}
	// a pessoa escreve «50kg» e o catálogo «50 KG»: o 50 continua sendo do nome
	antes := []Message{{Role: User, Content: "tem cimento 50kg?"}}
	if r, _ := responderCom(t, antes, registro("nome", "Cimento Forte 50 KG"), "Temos 50 sacos."); !strings.HasPrefix(r.Text, "Números não conferidos") {
		t.Errorf("o 50 do nome virou quantidade: %q", r.Text)
	}
	// e o pacote citado na resposta anterior não vira quantidade na pergunta seguinte
	antes = []Message{{Role: User, Content: "tem copo?"}, {Role: Assistant, Content: "Sim: Copo 200ml c/ 100un."}}
	if r, _ := responderCom(t, antes, registro("nome", "Copo 200ml c/ 100un"), "Temos 100 unidades."); !strings.HasPrefix(r.Text, "Números não conferidos") {
		t.Errorf("o 100 do pacote virou quantidade: %q", r.Text)
	}
}

func TestConferencia58RevisaoAceita(t *testing.T) {
	for _, tt := range []struct {
		saida any
		texto string
	}{
		{registro("nome", "Cimento Forte 50 KG"), "O cimento de 50 kg está zerado."},
		{registro("nome", "Cabo Flexível 2,5 mm"), "O cabo de 2,5mm está zerado."},
		{registro("nome", "Tinta Fosca 18L"), "A tinta de 18 litros está zerada."},
		{registro("nome", "Ração 15kg"), "A ração de 15 quilos está zerada."},
		{registro("nome", "Cimento CP-II 50kg"), "Temos 50 kg de cimento em estoque."}, // limite aceito para unidade de medida
		{registro("nome", "Copo 200ml c/ 100un"), "O Copo 200ml c/ 100un está zerado."},
		{registro("nome", "7 Belo Morango"), "A 7 Belo Morango está zerada."},
		{registro("descricao", "Disco de corte 115mm", "codigo_barras", "DC115"), "O disco de 115 mm (DC115) está zerado."},
		{registro("cliente_nome", "Loja 24h Central"), "O cliente é a Loja 24h Central."},
	} {
		if r, _ := responderCom(t, nil, tt.saida, tt.texto); r.Text != tt.texto {
			t.Errorf("recusou %q com a consulta %v: %q", tt.texto, tt.saida, r.Text)
		}
	}
	antes := []Message{{Role: User, Content: "quando foi?"}, {Role: Assistant, Content: "Foi às 10h30, há 30d."}}
	texto := "Às 10:30, há 30 dias."
	if r, _ := responderCom(t, antes, registro(), texto); r.Text != texto {
		t.Errorf("hora e período da resposta anterior: %q", r.Text)
	}
}

// O texto que o modelo escreve numa proposta não se comprova sozinho.
func TestConferencia58ArgumentosDeProposta(t *testing.T) {
	tool := ToolDef{Tool: Tool{Name: "propor_venda"}, Run: func(context.Context, json.RawMessage) (any, error) {
		return map[string]any{"proposta_registrada": true}, nil
	}}
	chamada := []ToolCall{{Name: tool.Name, Args: json.RawMessage(`{"observacao":"saldo 777 unidades","descricao":"Lote 888kg","quantidade":3}`)}}
	for texto, passa := range map[string]bool{"Proposta de 3 pronta.": true, "Temos saldo 777 unidades.": false, "São 888 kg.": false} {
		ler := ToolDef{Tool: Tool{Name: "ler"}, ReadOnly: true, Run: func(context.Context, json.RawMessage) (any, error) { return registro(), nil }}
		p := &roteiroNumeros{respostas: []Response{{ToolCalls: append([]ToolCall{{Name: ler.Name}}, chamada...)}, {Text: texto}, {Text: texto}}}
		r, err := RunVerified(t.Context(), p, Request{}, []ToolDef{ler, tool}, 3, nil)
		if err != nil || (r.Text == texto) != passa {
			t.Errorf("%q: passa=%v, veio %q (%v)", texto, passa, r.Text, err)
		}
	}
}

// Re-revisão: o «$» de um cabeçalho ou título não torna dinheiro o código da linha seguinte.
func TestConferencia58DinheiroNaMesmaLinha(t *testing.T) {
	for _, texto := range []string{
		"| Código | Preço (R$) |\n|---|---|\n| P003 | 38,50 |",
		"Preços em R$:\n\n- P003: 38,50",
		"Valores em R$:\n\n50kg de cimento: 38,50",
	} {
		if r, _ := responder(t, nil, "produtos", texto); r.Text != texto {
			t.Errorf("recusou %q: %q", texto, r.Text)
		}
	}
	for _, texto := range []string{"Custa R$ **5000ml**.", "R$ (5000ml)", "R$ -5000ml", "R$ **5.000**"} {
		if r, _ := responderCom(t, nil, registro("nome", "Galão 5000ml", "observacao", "R$ 5.000"), texto); !strings.HasPrefix(r.Text, "Números não conferidos") {
			t.Errorf("aceitou %q", texto)
		}
	}
}

// Um cadastro que é só palavras de conta ou dinheiro com um número («Total 900») não é nome.
func TestConferencia58NomeQueESoValor(t *testing.T) {
	for _, tt := range []struct{ campo, nome, texto string }{
		{"categoria", "Total 900", "O total 900 reais."},
		{"conta", "Saldo 25.000", "Há saldo 25.000 disponível."},
		{"grupo", "900 de saldo", "São 900 de saldo."},
		{"rotulo", "Total: 90.000", "Total: 90.000."},
		{"nome", "Saldo BRL 5.000", "Saldo BRL 5.000."},
	} {
		if r, _ := responderCom(t, nil, registro(tt.campo, tt.nome), tt.texto); !strings.HasPrefix(r.Text, "Números não conferidos") {
			t.Errorf("aceitou %q vindo de %s «%s»", tt.texto, tt.campo, tt.nome)
		}
	}
	texto := "A Caixa 2 está zerada."
	if r, _ := responderCom(t, nil, registro("conta", "Caixa 2"), texto); r.Text != texto {
		t.Errorf("recusou o nome de uma conta: %q", r.Text)
	}
}

// As faixas do aging são do sistema: citá-las passa, o limite solto não.
func TestConferencia58FaixasDoAging(t *testing.T) {
	saida := map[string]any{"faixas": []any{
		map[string]any{"faixa": "A vencer", "valor": "10.00"}, map[string]any{"faixa": "0–30", "valor": "20.00"},
		map[string]any{"faixa": "31–60", "valor": "100.00"}, map[string]any{"faixa": ">121", "valor": "7.00"},
	}}
	for _, texto := range []string{
		"De 31 a 60 dias: R$ 100,00.", "Na faixa 31–60 há R$ 100,00.", "Entre 31 e 60 dias: R$ 100,00.", "De 0 a 30 dias: R$ 20,00.",
		"Até 30 dias: R$ 20,00.", "Acima de 121 dias: R$ 7,00.", "Há mais de 121 dias: R$ 7,00.",
	} {
		if r, _ := responderCom(t, nil, saida, texto); r.Text != texto {
			t.Errorf("recusou %q: %q", texto, r.Text)
		}
	}
	for _, texto := range []string{"Há 31 clientes.", "São 60 títulos.", "Temos 121 unidades.", "Acima de 121 mil."} {
		if r, _ := responderCom(t, nil, saida, texto); !strings.HasPrefix(r.Text, "Números não conferidos") {
			t.Errorf("aceitou %q", texto)
		}
	}
}
