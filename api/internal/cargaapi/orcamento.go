package cargaapi

import (
	"fmt"
	"strings"
	"time"
)

// PERF-02: orçamento de latência por cenário. Uma rodada reprova quando o p95 passa do orçamento do cenário ou quando a taxa
// de erro chega a 0,5%. Os números e o porquê de cada lacuna estão em docs/PERFORMANCE.md; mexa nos dois juntos.

// TaxaErroMaxima é o limite (exclusivo) de requisições com erro: 0,5%.
const TaxaErroMaxima = 0.005

// Medida é o que o orçamento confere de um cenário.
type Medida struct {
	P95       time.Duration
	OK, Erros int
}

// Meta é o orçamento de um cenário. Lacuna != "" marca um ponto lento já conhecido: o orçamento é um teto para não piorar,
// não uma aprovação do tempo.
type Meta struct {
	P95    time.Duration
	Lacuna string
}

// Orcamento reúne os tetos de p95: por cenário (nome exato) e, para os demais, por grupo. Fator multiplica todos (massas
// maiores que a da CI, máquinas mais lentas).
type Orcamento struct {
	Fator    float64
	Cenarios map[string]Meta
	Grupos   map[string]Meta
	Mistura  time.Duration
}

func ms100(n int) time.Duration { return time.Duration(n) * time.Millisecond }

// OrcamentoPadrao é o orçamento vigente. Regra: teto do p95 = o maior entre 300 ms e 3 vezes o pior p95 medido no executor do
// GitHub (2 vCPU, Postgres no mesmo host, massa do PERF-01, 4 simultâneas), arredondado para cima. Os grupos ficam no piso de
// 300 ms; Cenarios traz só quem passa disso. A folga de 3 vezes cobre a variação entre executores (até 2 vezes). Medidas em
// docs/PERFORMANCE.md §3; ao mudar um número, mude lá também.
func OrcamentoPadrao() *Orcamento {
	grupos := map[string]Meta{}
	for _, g := range []string{"autenticação", "painel", "vendas", "cadastros", "itens", "financeiro", "fiscal", "relatórios", "escrita", "emissão"} {
		grupos[g] = Meta{P95: ms100(300)}
	}
	// teto é um cenário acima do piso; lacuna, um ponto lento conhecido (BACKLOG).
	teto := func(n int) Meta { return Meta{P95: ms100(n)} }
	lacuna := func(n int, motivo string) Meta { return Meta{P95: ms100(n), Lacuna: motivo} }
	const texto = "busca de texto sem índice trigrama (PERF-04)"
	const comissao = "comissões leem venda por venda (PERF-03)"
	return &Orcamento{
		Fator:  1,
		Grupos: grupos,
		Cenarios: map[string]Meta{
			// Lacunas. No relatório de comissões o teto passa do prazo de 30 s da API: quem o segura é o limite de erros.
			"relatório comissoes-produtos":              lacuna(61300, comissao),
			"GET /vendas/comissoes":                     lacuna(23700, comissao),
			"relatório extrato":                         lacuna(23800, "extrato de 1 ano (PERF-04); exportável"),
			"relatório estoque":                         lacuna(14500, "estoque por loja (PERF-04); exportável"),
			"GET /financeiro/contas-a-pagar (busca q=)": lacuna(16200, texto),
			"GET /produtos (busca q=)":                  lacuna(10800, texto),
			"GET /vendas (busca q=)":                    lacuna(3000, texto),
			"GET /financeiro/dre (12 meses)":            lacuna(4000, "DRE de 12 meses (PERF-04)"),

			"relatório curva-abc-produtos":                                teto(3700),
			"relatório movimentacoes-estoque":                             teto(3300),
			"GET /estoque/reposicao":                                      teto(2700),
			"GET /produtos (estoque abaixo do mínimo)":                    teto(2100),
			"GET /financeiro/fluxo-de-caixa (diário)":                     teto(2000),
			"POST /vendas (criar)":                                        teto(2700),
			"GET /clientes/resumo":                                        teto(1900),
			"GET /financeiro/contas-a-receber (atrasadas)":                teto(1800),
			"GET /financeiro/contas-a-receber (1ª página)":                teto(1700),
			"relatório produtos-vendidos":                                 teto(1400),
			"relatório curva-abc-clientes":                                teto(1300),
			"GET /produtos/resumo":                                        teto(1300),
			"GET /financeiro/resumo":                                      teto(1200),
			"GET /vendas (página funda, 2000)":                            teto(1000),
			"GET /vendas (1ª página)":                                     teto(1000),
			"GET /financeiro/contas-bancarias (saldo)":                    teto(1000),
			"GET /clientes (página funda)":                                teto(900),
			"GET /clientes (1ª página)":                                   teto(1200),
			"GET /vendas (vendedor + loja)":                               teto(900),
			"relatório vendas":                                            teto(700),
			"POST /orcamentos (criar)":                                    teto(700),
			"GET /itens/sugestoes (autocomplete)":                         teto(700),
			"POST /auth/login":                                            teto(900),
			"GET /financeiro/contas-a-receber (período, ordem por valor)": teto(600),
			"relatório contas-a-receber":                                  teto(600),
			"GET /financeiro/contas-a-pagar (período)":                    teto(500),
			"relatório contas-a-pagar":                                    teto(500),
			"GET /clientes (situação financeira atrasado)":                teto(400),
			"relatório clientes-inativos":                                 teto(400),

			// Cenários extras, montados pelo teste de carga.
			"POST /painel/dados (faturamento, clientes e produtos)": teto(700),
			"POST /fiscal/nfce/{id}/emitir (simulada)":              teto(500),
		},
		Mistura: ms100(16000),
	}
}

// Veredito é a conferência de um cenário contra o orçamento.
type Veredito struct {
	Limite  string // texto do teto em ms ("—" sem orçamento)
	motivos []string
	Lacuna  string
}

// Reprovado diz se o cenário passou do teto, da taxa de erro ou ficou sem orçamento.
func (v Veredito) Reprovado() bool { return len(v.motivos) > 0 }

// Texto resume o veredito para o relatório.
func (v Veredito) Texto() string {
	if v.Reprovado() {
		return "REPROVADO: " + strings.Join(v.motivos, "; ")
	}
	if v.Lacuna != "" {
		return "ok (lacuna: " + v.Lacuna + ")"
	}
	return "ok"
}

func (o *Orcamento) teto(m Meta) time.Duration {
	f := o.Fator
	if f <= 0 {
		f = 1
	}
	return time.Duration(float64(m.P95) * f)
}

// Avaliar confere um cenário: p95 até o teto (inclusive), erros abaixo de 0,5% e pelo menos uma resposta boa.
func (o *Orcamento) Avaliar(grupo, nome string, m Medida) Veredito {
	meta, ok := o.Cenarios[nome]
	if !ok {
		meta, ok = o.Grupos[grupo]
	}
	if !ok {
		return Veredito{Limite: "—", motivos: []string{"sem orçamento (grupo " + grupo + ")"}}
	}
	return o.conferir(meta, m)
}

// AvaliarMistura confere a rodada mista com o teto próprio.
func (o *Orcamento) AvaliarMistura(m Medida) Veredito { return o.conferir(Meta{P95: o.Mistura}, m) }

func (o *Orcamento) conferir(meta Meta, m Medida) Veredito {
	teto := o.teto(meta)
	v := Veredito{Limite: ms(teto), Lacuna: meta.Lacuna}
	total := m.OK + m.Erros
	switch {
	case total == 0:
		v.motivos = append(v.motivos, "nenhuma resposta")
	case float64(m.Erros)/float64(total) >= TaxaErroMaxima:
		v.motivos = append(v.motivos, fmt.Sprintf("erros %d/%d (%.2f%% ≥ 0,5%%)", m.Erros, total, 100*float64(m.Erros)/float64(total)))
	}
	if m.OK > 0 && m.P95 > teto {
		v.motivos = append(v.motivos, fmt.Sprintf("p95 %s ms > %s ms", ms(m.P95), ms(teto)))
	}
	return v
}
