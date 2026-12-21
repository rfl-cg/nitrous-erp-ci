package assistente

import (
	"encoding/json"
	"strings"
	"testing"

	"nitrous/api/internal/ai"
)

// TEST-101: a estimativa de entrada reserva o pior caso no teto diário antes de chamar o provedor. Request montado à mão, sem
// provedor nem rede.
func TestEstimarEntrada(t *testing.T) {
	const folga = 200 // base de estimarEntrada: n/3 + 200
	imagem := ai.Anexo{MediaType: "image/png", Data: []byte("x")}
	pdf := ai.Anexo{MediaType: "application/pdf", Data: []byte("x")}
	casos := []struct {
		nome string
		req  ai.Request
		want int
	}{
		{"request vazio", ai.Request{}, folga},
		{"só system", ai.Request{System: strings.Repeat("a", 300)}, 100 + folga},
		{"mensagens", ai.Request{Messages: []ai.Message{{Content: strings.Repeat("a", 150)}, {Content: strings.Repeat("b", 150)}}}, 100 + folga},
		{"chamada de ferramenta conta nome e argumentos", ai.Request{Messages: []ai.Message{{ToolCalls: []ai.ToolCall{{Name: "abc", Args: json.RawMessage(`{"a":1}`)}}}}}, (3+7)/3 + folga},
		{"ferramentas declaradas", ai.Request{Tools: []ai.Tool{{Name: "abc", Description: "dddddd", Schema: json.RawMessage(`{}`)}}}, (3+6+2)/3 + folga},
		{"imagem", ai.Request{Messages: []ai.Message{{Anexos: []ai.Anexo{imagem}}}}, 4800/3 + folga},
		{"PDF vale o dobro", ai.Request{Messages: []ai.Message{{Anexos: []ai.Anexo{pdf}}}}, 9600/3 + folga},
		{"bytes do anexo não entram, só o tipo", ai.Request{Messages: []ai.Message{{Anexos: []ai.Anexo{{MediaType: "image/png", Data: make([]byte, 100000)}}}}}, 4800/3 + folga},
		{"vários anexos", ai.Request{Messages: []ai.Message{{Anexos: []ai.Anexo{imagem, pdf}}, {Anexos: []ai.Anexo{imagem}}}}, (4800+9600+4800)/3 + folga},
		{"tudo junto", ai.Request{
			System:   strings.Repeat("s", 30),
			Messages: []ai.Message{{Content: strings.Repeat("m", 30), ToolCalls: []ai.ToolCall{{Name: "ab", Args: json.RawMessage(`{}`)}}}, {Anexos: []ai.Anexo{imagem}}},
			Tools:    []ai.Tool{{Name: "ab", Description: "cd", Schema: json.RawMessage(`[]`)}},
		}, (30+30+2+2+2+2+2+4800)/3 + folga},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			if got := estimarEntrada(c.req); got != c.want {
				t.Fatalf("got %d, quero %d", got, c.want)
			}
		})
	}
	t.Run("só cresce quando entra mais coisa", func(t *testing.T) {
		req := ai.Request{System: "oi"}
		antes := estimarEntrada(req)
		req.Messages = append(req.Messages, ai.Message{Content: strings.Repeat("a", 3000)})
		if depois := estimarEntrada(req); depois <= antes {
			t.Fatalf("%d → %d", antes, depois)
		}
	})
}
