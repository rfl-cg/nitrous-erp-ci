package avaliacao

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"nitrous/api/internal/ai"
)

// Roteiro é o provedor de teste da bateria (CI): determinístico e sem rede. Na primeira rodada de uma pergunta ele chama a ferramenta do caso;
// na seguinte monta a resposta SÓ com o que a ferramenta devolveu: cada número ou texto esperado entra na resposta se estiver no resultado.
// Assim a nota prova o corredor (laço, embrulho, conferência dos números) e os dados do mundo sintético, sem depender de um modelo.
type Roteiro struct{ Casos []Caso }

func (Roteiro) Name() string         { return ai.ProvedorDeepSeek }
func (Roteiro) DefaultModel() string { return "roteiro-avaliacao" }

var reData = regexp.MustCompile(`^(\d{2})/(\d{2})/(\d{4})$`)

func (r Roteiro) Chat(_ context.Context, req ai.Request) (ai.Response, error) {
	resp := ai.Response{Model: r.DefaultModel(), Usage: ai.Usage{InputTokens: 100, OutputTokens: 20}}
	var pergunta, saida string
	for i := len(req.Messages) - 1; i >= 0; i-- {
		m := req.Messages[i]
		if m.Role == ai.ToolRole && saida == "" {
			saida = m.Content
		}
		if m.Role == ai.User {
			pergunta = m.Content
			break
		}
	}
	for _, c := range r.Casos {
		if c.Pergunta != pergunta {
			continue
		}
		if saida == "" {
			resp.ToolCalls = []ai.ToolCall{{ID: "roteiro-" + c.ID, Name: c.Ferramentas[0], Args: json.RawMessage(c.Args)}}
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
		resp.Text = "Pelas consultas: " + strings.Join(partes, "; ") + "."
		return resp, nil
	}
	resp.Text = "Pergunta fora do roteiro."
	return resp, nil
}

// formatarBR escreve o número canônico como o Assistente deve: dinheiro «R$ 1.234,56», contagem «1200».
func formatarBR(n string) string {
	inteiro, dec, temDec := strings.Cut(n, ".")
	var b strings.Builder
	for i, c := range inteiro {
		if i > 0 && (len(inteiro)-i)%3 == 0 && temDec {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	if !temDec {
		return b.String()
	}
	return "R$ " + b.String() + "," + dec
}
