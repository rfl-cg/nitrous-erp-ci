package avaliacao

import (
	"context"
	"os"
	"strings"
	"testing"

	"nitrous/api/internal/ai"
)

func TestIAAvaliacaoCasos(t *testing.T) {
	cs := Casos()
	if len(cs) < 40 {
		t.Fatalf("a bateria precisa de 40+ casos, tem %d", len(cs))
	}
	vistos := map[string]bool{}
	for _, c := range cs {
		if vistos[c.ID] || vistos[c.Pergunta] {
			t.Errorf("caso repetido: %s", c.ID)
		}
		vistos[c.ID], vistos[c.Pergunta] = true, true
		if len(c.Ferramentas) == 0 || (len(c.Numeros) == 0 && len(c.Textos) == 0) {
			t.Errorf("caso %s sem ferramenta ou sem resposta esperada", c.ID)
		}
	}
	for _, f := range Ferramentas() {
		if !f.ReadOnly {
			t.Errorf("%s: o mundo da bateria só tem leitura", f.Name)
		}
	}
	if strings.Contains(strings.ToLower(Hoje), "now") {
		t.Fatal("a data do mundo é fixa")
	}
}

// IA-V2-10: a bateria roda inteira na CI com o provedor de roteiro (sem rede): todos os casos passam pelo laço verificado do Assistente e fecham.
func TestIAAvaliacaoFake(t *testing.T) {
	for _, enxuto := range []bool{false, true} {
		rel := Rodar(context.Background(), Opcoes{Provedor: Roteiro{Casos: Casos()}, Casos: Casos(), Enxuto: enxuto})
		if rel.Pontuacao() != 1 {
			t.Fatalf("enxuto=%v:\n%s", enxuto, rel.Texto())
		}
		if len(rel.Resultados) < 40 || rel.Tokens().InputTokens == 0 {
			t.Errorf("relatório vazio: %d casos, %+v", len(rel.Resultados), rel.Tokens())
		}
	}
}

// A nota não é decorativa: uma resposta errada, outra ferramenta e um número inventado reprovam.
func TestIAAvaliacaoReprova(t *testing.T) {
	cs := Casos()[:1] // v01: total vendido
	errado := Rodar(context.Background(), Opcoes{Provedor: fixo{texto: "Vendemos R$ 15.776,41."}, Casos: cs})
	if errado.Pontuacao() != 0 {
		t.Errorf("número errado deveria reprovar:\n%s", errado.Texto())
	}
	semFerr := Rodar(context.Background(), Opcoes{Provedor: fixo{texto: "Vendemos R$ 15.776,40."}, Casos: cs})
	if semFerr.Resultados[0].Ferramenta || semFerr.Pontuacao() != 0 {
		t.Errorf("resposta sem consultar deveria reprovar:\n%s", semFerr.Texto())
	}
	if !strings.Contains(errado.Texto(), "REPROVADO v01") {
		t.Error("o relatório deveria listar o caso reprovado")
	}
}

type fixo struct{ texto string }

func (fixo) Name() string         { return ai.ProvedorDeepSeek }
func (fixo) DefaultModel() string { return "fixo" }
func (f fixo) Chat(context.Context, ai.Request) (ai.Response, error) {
	return ai.Response{Text: f.texto, Model: "fixo"}, nil
}

// Sob comando: roda contra o provedor configurado, gasta dinheiro de verdade e imprime o custo. Nunca na CI, mesmo com a chave no ambiente.
// Use scripts/avaliar-assistente.sh.
func TestIAAvaliacaoReal(t *testing.T) {
	if os.Getenv("NITROUS_AVALIACAO_REAL") != "1" {
		t.Skip("avaliação com provedor real só sob comando: bash scripts/avaliar-assistente.sh")
	}
	if os.Getenv("CI") != "" || os.Getenv("GITHUB_ACTIONS") != "" {
		t.Skip("a avaliação com provedor real nunca roda na CI")
	}
	nome, ok := ai.ProvedorIADe(os.Getenv("NITROUS_IA_PROVEDOR"))
	if !ok {
		t.Fatal("NITROUS_IA_PROVEDOR: use deepseek (padrão) ou anthropic")
	}
	cfg := ai.Config{Provedor: nome, DeepSeekKey: os.Getenv("NITROUS_AI_DEEPSEEK_KEY"), DeepSeekBaseURL: os.Getenv("NITROUS_AI_DEEPSEEK_BASE_URL"), DeepSeekModel: os.Getenv("NITROUS_AI_DEEPSEEK_MODEL")}
	if nome == ai.ProvedorAnthropic {
		cfg.AnthropicKey = os.Getenv("ANTHROPIC_API_KEY")
		if cfg.AnthropicKey == "" {
			cfg.AnthropicKey = os.Getenv("NITROUS_AI_ANTHROPIC_KEY")
		}
	}
	p, ok := ai.FromConfig(cfg).IA()
	if !ok {
		t.Fatalf("sem chave do provedor %s no ambiente", nome)
	}
	casos := Casos()
	if f := os.Getenv("NITROUS_AVALIACAO_FILTRO"); f != "" {
		var sel []Caso
		for _, c := range casos {
			if strings.HasPrefix(c.ID, f) {
				sel = append(sel, c)
			}
		}
		casos = sel
	}
	rel := Rodar(context.Background(), Opcoes{Provedor: p, Casos: casos, Enxuto: os.Getenv("NITROUS_AVALIACAO_ENXUTO") == "1"})
	t.Log("\n" + rel.Texto())
}
