package avaliacao

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"nitrous/api/internal/ai"
	"nitrous/api/internal/assistente"
	"nitrous/api/internal/platform/br"
)

// Roteiro é o provedor de teste da bateria (CI): determinístico e sem rede. Na primeira rodada de uma pergunta ele chama a ferramenta do caso
// (ou buscar_ferramentas antes, quando ela está sob demanda fora do núcleo); na seguinte monta a resposta SÓ com o que a ferramenta devolveu:
// cada número ou texto esperado entra na resposta se estiver no resultado. Assim a nota prova o corredor (laço, embrulho, conferência dos números,
// sob demanda) e os dados do mundo sintético, sem depender de um modelo.
type Roteiro struct {
	Casos    []Caso
	Provedor string // vazio = deepseek
}

func (r Roteiro) Name() string {
	if r.Provedor != "" {
		return r.Provedor
	}
	return ai.ProvedorDeepSeek
}

func (Roteiro) DefaultModel() string { return "roteiro-avaliacao" }

var reData = regexp.MustCompile(`^(\d{2})/(\d{2})/(\d{4})$`)

// reRotulo pega os textos de identificação do resultado da ferramenta (JSON).
var reRotulo = regexp.MustCompile(`"(?:nome|codigo|cliente|pessoa|periodo)":"([^"\\]+)"`)

func (r Roteiro) Chat(_ context.Context, req ai.Request) (ai.Response, error) {
	resp := ai.Response{Model: r.DefaultModel(), Usage: ai.Usage{InputTokens: assistente.EstimarEntrada(req), OutputTokens: 20}}
	var pergunta string
	userIdx := -1
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i].Role == ai.User {
			pergunta = req.Messages[i].Content
			userIdx = i
			break
		}
	}
	for _, c := range r.Casos {
		if c.Pergunta != pergunta {
			continue
		}
		saida := ""
		alvo := c.Ferramentas[0]
		if userIdx >= 0 {
			idsAlvo := map[string]bool{}
			for _, m := range req.Messages[userIdx+1:] {
				if m.Role == ai.Assistant {
					for _, tc := range m.ToolCalls {
						if slices.Contains(c.Ferramentas, tc.Name) {
							idsAlvo[tc.ID] = true
						}
					}
				}
				if m.Role == ai.ToolRole && idsAlvo[m.ToolCallID] {
					saida = m.Content
				}
			}
		}
		if saida == "" {
			temAlvo := slices.ContainsFunc(req.Tools, func(t ai.Tool) bool { return t.Name == alvo })
			if !temAlvo && slices.ContainsFunc(req.Tools, func(t ai.Tool) bool { return t.Name == assistente.NomeBuscaFerramentas }) {
				consulta := c.Busca
				if consulta == "" {
					consulta = alvo
				}
				args, _ := json.Marshal(map[string]string{"consulta": consulta})
				resp.ToolCalls = []ai.ToolCall{{ID: "busca-" + c.ID, Name: assistente.NomeBuscaFerramentas, Args: args}}
				return resp, nil
			}
			resp.ToolCalls = []ai.ToolCall{{ID: "roteiro-" + c.ID, Name: alvo, Args: json.RawMessage(c.Args)}}
			return resp, nil
		}
		vistos := ai.NumerosDoTexto(saida)
		var partes []string
		for _, n := range c.Numeros {
			if vistos.Confere(n) {
				partes = append(partes, formatarBR(n))
			}
		}
		for _, t := range c.Textos {
			if m := reData.FindStringSubmatch(t); m != nil {
				t2 := m[3] + "-" + m[2] + "-" + m[1]
				if strings.Contains(saida, t2) {
					partes = append(partes, t)
				}
			} else if strings.Contains(strings.ToLower(saida), strings.ToLower(t)) {
				partes = append(partes, t)
			}
		}
		// um modelo de verdade cita nomes, códigos e períodos inteiros, com os dígitos que eles têm («Cimento CP-II 50kg (P003)»)
		var citados []string
		for _, m := range reRotulo.FindAllStringSubmatch(saida, -1) {
			if !slices.Contains(citados, m[1]) {
				citados = append(citados, m[1])
			}
		}
		resp.Text = "Pelas consultas: " + strings.Join(partes, "; ") + "."
		if len(citados) > 0 {
			resp.Text += " Itens consultados: " + strings.Join(citados, "; ") + "."
		}
		return resp, nil
	}
	resp.Text = "Pergunta fora do roteiro."
	return resp, nil
}

// formatarBR escreve o número canônico como o Assistente deve: dinheiro «R$ 1.234,56», contagem «1200».
func formatarBR(n string) string {
	if !strings.Contains(n, ".") {
		return n
	}
	return "R$ " + br.Moeda(n)
}
