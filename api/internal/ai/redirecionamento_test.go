package ai

import (
	"context"
	"testing"

	"nitrous/api/internal/platform/rede/redetest"
)

// SEG-31: os provedores de IA usam o httpClient do pacote, que não segue o 302: x-api-key (Anthropic) e Authorization (compatíveis
// com OpenAI) não chegam ao endereço novo, mesmo com BaseURL configurável.
func TestProvedoresNaoSeguemRedirecionamento(t *testing.T) {
	req := Request{MaxTokens: 10, Messages: []Message{{Role: User, Content: "oi"}}}
	casos := map[string]struct {
		cabecalho string
		chat      func(base string) error
	}{
		"anthropic": {"x-api-key", func(base string) error {
			_, err := (&Anthropic{APIKey: "segredo-ia", Model: "m", BaseURL: base}).Chat(context.Background(), req)
			return err
		}},
		"openai-compat": {"Authorization", func(base string) error {
			_, err := (&OpenAICompat{ID: "x", APIKey: "segredo-ia", Model: "m", BaseURL: base}).Chat(context.Background(), req)
			return err
		}},
	}
	for nome, c := range casos {
		t.Run(nome, func(t *testing.T) {
			r := redetest.Novo(t)
			if err := c.chat(r.Origem.URL); err == nil {
				t.Fatal("o 302 deveria virar erro")
			}
			r.Conferir(t, c.cabecalho)
		})
	}
}
