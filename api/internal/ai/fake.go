package ai

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"

	"nitrous/api/internal/platform/espera"
	"nitrous/api/internal/platform/texto"
)

var reQtdTermo = regexp.MustCompile(`(\d+)\s+([\p{L}][\p{L} ]*)`)

// Fake é o provedor falso dos testes de ponta a ponta (NITROUS_AI_FAKE=true, nunca em produção): responde por regras fixas, sem rede
// e sem custo, no lugar da DeepSeek. «cadastre o cliente chamado X» vira uma proposta de criar_cliente; qualquer outra frase vira texto.
// ID vazio responde como a DeepSeek; «anthropic» responde como a Anthropic (IA-V2-11: o E2E e os testes exercitam as duas escolhas do servidor sem rede).
type Fake struct{ ID string }

func (f Fake) Name() string {
	if f.ID == ProvedorAnthropic {
		return ProvedorAnthropic
	}
	return ProvedorDeepSeek
}

func (f Fake) DefaultModel() string {
	if f.ID == ProvedorAnthropic {
		return ModeloAnthropicChat
	}
	return "deepseek-flash"
}

func (f Fake) Chat(_ context.Context, req Request) (Response, error) {
	r := Response{Model: f.DefaultModel(), Usage: Usage{InputTokens: 120, OutputTokens: 20}}
	// IA-V2-02: numa conversa que continua, parte da entrada «vem do cache», como nos provedores de verdade.
	if slices.ContainsFunc(req.Messages, func(m Message) bool { return m.Role == Assistant }) {
		r.Usage.CachedTokens = 60
	}
	var ultima string
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i].Role == User {
			ultima = req.Messages[i].Content
			break
		}
	}
	if n := len(req.Messages); n > 0 && req.Messages[n-1].Role == ToolRole {
		if strings.Contains(strings.ToLower(ultima), "fonte do cliente") { // IA-V2-06: cita o primeiro registro da consulta
			r.Text = "Esse é o cliente que você pediu. [[fonte:ra]]"
			return r, nil
		}
		r.Text = "Deixei a proposta pronta: confira o cartão e confirme se estiver certo."
		return r, nil
	}
	if i := strings.Index(strings.ToLower(ultima), "fonte do cliente "); i >= 0 && slices.ContainsFunc(req.Tools, func(t Tool) bool { return t.Name == "buscar_clientes" }) {
		args, _ := json.Marshal(map[string]any{"busca": strings.TrimSpace(ultima[i+len("fonte do cliente "):])})
		r.ToolCalls = []ToolCall{{ID: "fake-f", Name: "buscar_clientes", Args: args}}
		return r, nil
	}
	// IA-03: o resumo diário pede um JSON com a abertura, a ordem e uma frase por item; o falso responde sem inventar números.
	if strings.Contains(req.System, "resumo diário de um ERP") {
		var e struct {
			Itens []struct{ Tipo, Titulo string } `json:"itens"`
		}
		if i, j := strings.Index(ultima, "{"), strings.LastIndex(ultima, "}"); i >= 0 && j > i {
			_ = json.Unmarshal([]byte(ultima[i:j+1]), &e)
		}
		saida := map[string]any{"intro": "O provedor de teste leu os dados do dia.", "ordem": []string{}, "itens": map[string]string{}}
		if len(e.Itens) == 0 {
			saida["intro"] = "Nada pede atenção hoje."
		}
		for _, it := range e.Itens {
			saida["ordem"] = append(saida["ordem"].([]string), it.Tipo)
			saida["itens"].(map[string]string)[it.Tipo] = "Resumo de teste: " + strings.ToLower(it.Titulo) + "."
		}
		b, _ := json.Marshal(saida)
		r.Text = string(b)
		return r, nil
	}
	// IA-V2-03: o resumo da conversa; o falso guarda o começo do que recebeu, sem inventar nada
	if strings.Contains(req.System, "Você resume a conversa") {
		r.Text = "Resumo de teste: " + texto.Espacos(strings.TrimPrefix(ultima, "RESUMO ATUAL:"))
		if rs := []rune(r.Text); len(rs) > 700 {
			r.Text = string(rs[:700])
		}
		return r, nil
	}
	baixa := strings.ToLower(ultima)
	for _, t := range req.Tools {
		if t.Name == FerramentaRascunhoLancamento { // FIN-02: «paguei 350 de luz da loja 2 ontem» vira campos de texto
			args, _ := json.Marshal(fakeRascunho(ultima))
			r.ToolCalls = []ToolCall{{ID: "fake-r", Name: t.Name, Args: args}}
			return r, nil
		}
		if t.Name == "traduzir_comandos" { // CO-01: tradução da fala do vendedor; «me arruma 4 parafusos» → adicionar 4 «parafusos»
			if m := reQtdTermo.FindStringSubmatch(baixa); m != nil {
				args, _ := json.Marshal(map[string]any{"comandos": []map[string]any{{"acao": "adicionar", "quantidade": m[1], "termo": strings.TrimSpace(m[2])}}})
				r.ToolCalls = []ToolCall{{ID: "fake-t", Name: t.Name, Args: args}}
				return r, nil
			}
			args, _ := json.Marshal(map[string]any{"comandos": []any{}})
			r.ToolCalls = []ToolCall{{ID: "fake-t", Name: t.Name, Args: args}}
			return r, nil
		}
	}
	if strings.Contains(baixa, "cadastr") && strings.Contains(baixa, "cliente") {
		nome := "Cliente do Assistente"
		if i := strings.Index(baixa, "chamado "); i >= 0 {
			nome = strings.TrimSpace(ultima[i+len("chamado "):])
		}
		for _, t := range req.Tools {
			if t.Name == "propor_criar_cliente" {
				args, _ := json.Marshal(map[string]any{"tipo_pessoa": "PF", "nome": nome})
				r.ToolCalls = []ToolCall{{ID: "fake1", Name: t.Name, Args: args}}
				return r, nil
			}
		}
		r.Text = "Não tenho permissão para propor o cadastro de clientes para você."
		return r, nil
	}
	if strings.Contains(baixa, "com sugestoes") { // IA-V2-07: a resposta traz quatro sugestões (o servidor fica com três)
		r.Text = "Resposta pronta. [[sugestao:Quais contas vencem esta semana?]] [[sugestao:Quanto vendi este mês?]] [[sugestao:Cadastrar um cliente]] [[sugestao:Quarta sugestão que será cortada]]"
		return r, nil
	}
	if strings.Contains(baixa, "com memoria") { // IA-V2-09: o modelo propõe uma lembrança (a pessoa confirma depois)
		r.Text = "Posso guardar essa preferência. [[memoria:Prefere ver os números por loja]] [[memoria:Meu fornecedor principal é a Distribuidora Aurora]]"
		return r, nil
	}
	if strings.Contains(baixa, "texto longo") { // IA-V2-05: uma resposta comprida, para o E2E ver o texto chegar aos poucos e parar no meio
		r.Text = TextoLongoFake
		return r, nil
	}
	r.Text = "Entendi o seu pedido, mas neste ambiente de teste só sei cadastrar clientes."
	return r, nil
}

// TextoLongoFake é a resposta do provedor de teste a «texto longo»: 60 palavras em ordem (palavraaa … palavrach), para o teste conferir a ordem.
var TextoLongoFake = func() string {
	p := make([]string, 60)
	for i := range p {
		p[i] = "palavra" + string(rune('a'+i/26)) + string(rune('a'+i%26)) // sem dígitos: a conferência de números do laço não pode reprovar o texto
	}
	return strings.Join(p, " ")
}()

// PassoFluxoFake é o intervalo entre os pedaços do fluxo do provedor de teste (o E2E precisa de tempo para ver o texto crescer e clicar em «Parar»).
const PassoFluxoFake = 40 * time.Millisecond

// ChatStream entrega a mesma resposta de Chat em pedaços (uma palavra de cada vez), parando se o contexto for cancelado (IA-V2-05).
func (f Fake) ChatStream(ctx context.Context, req Request, onTexto func(string)) (Response, error) {
	r, err := f.Chat(ctx, req)
	if err != nil || r.Text == "" || onTexto == nil {
		return r, err
	}
	palavras := strings.SplitAfter(r.Text, " ")
	var enviado strings.Builder
	for _, w := range palavras {
		if err := espera.Dormir(ctx, PassoFluxoFake); err != nil {
			parcial := r
			parcial.Text = enviado.String()
			parcial.Usage.OutputTokens = max(1, len(parcial.Text)/3)
			return parcial, err
		}
		enviado.WriteString(w)
		onTexto(w)
	}
	return r, nil
}
