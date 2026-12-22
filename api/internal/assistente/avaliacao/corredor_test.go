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
		for _, sobDemanda := range []bool{false, true} {
			rel := Rodar(context.Background(), Opcoes{Provedor: Roteiro{Casos: Casos()}, Casos: Casos(), Enxuto: enxuto, SobDemanda: sobDemanda})
			if rel.Pontuacao() != 1 {
				t.Fatalf("enxuto=%v sobDemanda=%v:\n%s", enxuto, sobDemanda, rel.Texto())
			}
			if len(rel.Resultados) < 40 || rel.Tokens().InputTokens == 0 {
				t.Errorf("relatório vazio: %d casos, %+v", len(rel.Resultados), rel.Tokens())
			}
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

// IA-V2-01: com muitas ferramentas extras no catálogo (simulando o ERP inteiro), sob_demanda mantém a nota da bateria
// e reduz os tokens de entrada por pergunta, tanto na DeepSeek quanto na Anthropic, inclusive descobrindo ferramenta fora do núcleo.
func TestIAV201AvaliacaoSobDemanda(t *testing.T) {
	extras := make([]ai.ToolDef, 0, 120)
	for i := 0; i < 120; i++ {
		extras = append(extras, tool(
			"consulta_catalogo_"+strings.Repeat("x", 3)+string(rune('a'+i/26))+string(rune('a'+i%26)),
			"Consulta de negócio do ERP com filtros detalhados por loja, período, situação e centro de custo.",
			`{"type":"object","properties":{"de":{"type":"string","description":"data inicial AAAA-MM-DD"},"ate":{"type":"string","description":"data final AAAA-MM-DD"},"loja_id":{"type":"string","description":"identificador da loja"},"busca":{"type":"string","description":"termo de pesquisa"}}}`,
			func(map[string]any) any { return saidaFerramenta{"total": 0} },
		))
	}
	casos := Casos()
	antes := Rodar(context.Background(), Opcoes{Provedor: Roteiro{Casos: casos}, Casos: casos, Extras: extras})
	for _, prov := range []string{ai.ProvedorDeepSeek, ai.ProvedorAnthropic} {
		depois := Rodar(context.Background(), Opcoes{Provedor: Roteiro{Casos: casos, Provedor: prov}, Casos: casos, Extras: extras, SobDemanda: true})
		if depois.Pontuacao() < antes.Pontuacao() || depois.Pontuacao() != 1 {
			t.Fatalf("%s: nota caiu (antes=%.2f depois=%.2f)\n%s", prov, antes.Pontuacao(), depois.Pontuacao(), depois.Texto())
		}
		if depois.TokensPorPergunta() >= antes.TokensPorPergunta()/2 {
			t.Fatalf("%s: esperava queda forte nos tokens/pergunta: antes=%d depois=%d", prov, antes.TokensPorPergunta(), depois.TokensPorPergunta())
		}
	}

	// Casos cujo alvo fica fora do núcleo na DeepSeek: o roteiro descobre via buscar_ferramentas com texto livre pt-BR
	// (linguagem natural, com e sem acento — não o nome exato da ferramenta) e fecha com nota 1.
	extrasAdiados := append(extras,
		tool(
			"listar_notas_fiscais_teste",
			"Lista notas fiscais eletrônicas emitidas no mês.",
			`{"type":"object","properties":{}}`,
			func(map[string]any) any { return saidaFerramenta{"quantidade": 19, "total": "4250.00"} },
		),
		tool(
			"relatorio_comissoes_teste",
			"Relatório de comissões dos vendedores por período.",
			`{"type":"object","properties":{}}`,
			func(map[string]any) any { return saidaFerramenta{"total": "1830.50"} },
		),
		tool(
			"sugestao_reposicao_teste",
			"Sugestão de reposição de estoque baixo por fornecedor.",
			`{"type":"object","properties":{}}`,
			func(map[string]any) any { return saidaFerramenta{"itens": 7} },
		),
	)
	casosAdiados := []Caso{
		{ID: "n01", Categoria: "fiscal", Pergunta: "Quantas notas fiscais emitimos no mês?", Busca: "notas fiscais emitidas", Ferramentas: []string{"listar_notas_fiscais_teste"}, Args: `{}`, Numeros: []string{"19", "4250.00"}},
		{ID: "n02", Categoria: "vendas", Pergunta: "Qual o total de comissão dos vendedores?", Busca: "comissão do vendedor", Ferramentas: []string{"relatorio_comissoes_teste"}, Args: `{}`, Numeros: []string{"1830.50"}},
		{ID: "n03", Categoria: "vendas", Pergunta: "Quanto deu de comissao para a equipe?", Busca: "comissao vendedores", Ferramentas: []string{"relatorio_comissoes_teste"}, Args: `{}`, Numeros: []string{"1830.50"}},
		{ID: "n04", Categoria: "estoque", Pergunta: "Quantos itens precisam de reposição?", Busca: "sugestão de reposição", Ferramentas: []string{"sugestao_reposicao_teste"}, Args: `{}`, Numeros: []string{"7"}},
		{ID: "n05", Categoria: "estoque", Pergunta: "Qual a sugestao de reposicao de estoque?", Busca: "sugestao reposicao", Ferramentas: []string{"sugestao_reposicao_teste"}, Args: `{}`, Numeros: []string{"7"}},
	}
	relAdiado := Rodar(context.Background(), Opcoes{Provedor: Roteiro{Casos: casosAdiados}, Casos: casosAdiados, Extras: extrasAdiados, SobDemanda: true})
	if relAdiado.Pontuacao() != 1 {
		t.Fatalf("casos com busca em texto livre pt-BR deveriam passar via buscar_ferramentas:\n%s", relAdiado.Texto())
	}
	for _, res := range relAdiado.Resultados {
		if len(res.Usadas) < 2 || res.Usadas[0] != "buscar_ferramentas" {
			t.Fatalf("caso %s deveria chamar buscar_ferramentas antes da ferramenta adiada: %v", res.Caso.ID, res.Usadas)
		}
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
	rel := Rodar(context.Background(), Opcoes{Provedor: p, Casos: casos, Enxuto: os.Getenv("NITROUS_AVALIACAO_ENXUTO") == "1", SobDemanda: os.Getenv("NITROUS_AVALIACAO_SOB_DEMANDA") == "1"})
	t.Log("\n" + rel.Texto())
}
