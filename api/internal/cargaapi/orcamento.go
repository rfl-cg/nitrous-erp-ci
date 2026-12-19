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

// Meta é o orçamento de um cenário. Lacuna != "" marca um ponto lento já conhecido (a meta de 300 ms não vale): o orçamento
// é um teto para não piorar, não uma aprovação do tempo.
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

// OrcamentoPadrao é o orçamento vigente. Medido no executor do GitHub (2 vCPU, Postgres no mesmo host) com a massa do PERF-01;
// os tetos são de 2 a 3 vezes o pior p95 de duas rodadas (o mesmo executor varia até 2 vezes entre rodadas) para não reprovar por ruído e ainda pegar regressão grande.
func OrcamentoPadrao() *Orcamento {
	return &Orcamento{
		Fator: 1,
		Grupos: map[string]Meta{
			"autenticação": {P95: ms100(1500)},
			"painel":       {P95: ms100(3000)},
			"vendas":       {P95: ms100(1000)},
			"cadastros":    {P95: ms100(1500)},
			"itens":        {P95: ms100(2000)},
			"financeiro":   {P95: ms100(2000)},
			"fiscal":       {P95: ms100(1500)},
			"relatórios":   {P95: ms100(3000)},
			"escrita":      {P95: ms100(2000)},
			"emissão":      {P95: ms100(3000)},
		},
		Cenarios: map[string]Meta{
			"GET /vendas (busca q=)":                    {P95: ms100(4000), Lacuna: "busca de texto sem índice trigrama (medido 0,6 a 1,3 s)"},
			"GET /produtos (busca q=)":                  {P95: ms100(8000), Lacuna: "busca de texto sem índice trigrama (medido 1,9 a 3,3 s; PERF-01: 1,5 s)"},
			"GET /financeiro/contas-a-pagar (busca q=)": {P95: ms100(10000), Lacuna: "busca de texto sem índice trigrama (medido 3,0 a 5,0 s; PERF-01: 1,6 s em a receber)"},
			"GET /financeiro/dre (12 meses)":            {P95: ms100(3000), Lacuna: "DRE de 12 meses (medido 0,8 a 1,3 s)"},
			"relatório extrato":                         {P95: ms100(15000), Lacuna: "extrato de 1 ano (medido 4,6 a 7,6 s; PERF-01: 4,1 s); exportável"},
			"relatório estoque":                         {P95: ms100(9000), Lacuna: "estoque por loja (medido 2,5 a 4,3 s; PERF-01: 2,2 s); exportável"},
		},
		Mistura: ms100(5000),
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
