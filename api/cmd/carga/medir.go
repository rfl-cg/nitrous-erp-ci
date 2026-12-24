package main

import (
	"flag"
	"fmt"
	"os"

	"nitrous/api/internal/cargaapi"
)

// medir é a linha de comando do `carga medir`; o motor (cenários, medição, relatório e orçamento) fica em internal/cargaapi,
// o mesmo que o teste `TestCargaOrcamentoLatencia` roda no GitHub (PERF-02).
func medir(args []string) error {
	fs := flag.NewFlagSet("medir", flag.ExitOnError)
	api := fs.String("api", "http://127.0.0.1:18481", "URL da API de teste")
	conc := fs.Int("c", 10, "requisições simultâneas (máx. 20)")
	n := fs.Int("n", 60, "requisições por cenário")
	mistura := fs.Int("mistura", 600, "requisições na rodada mista (todos os cenários sorteados)")
	saida := fs.String("saida", "", "arquivo Markdown do relatório (além da tela)")
	filtro := fs.String("so", "", "só cenários cujo nome contém este texto")
	rotulo := fs.String("rotulo", "", "rótulo da rodada no relatório (ex.: antes, depois)")
	widgets := fs.Bool("widgets", false, "D-10: só mede cada widget do painel sozinho (3 chamadas seguidas, mostra a mediana)")
	orc := fs.Bool("orcamento", false, "PERF-02: confere o p95 de cada cenário e a taxa de erro (< 0,5%) com o orçamento de docs/PERFORMANCE.md; sai com erro se estourar")
	fator := fs.Float64("orcamento-fator", 1, "multiplica os tetos do orçamento (massa maior que a da CI)")
	fs.Parse(args)
	o := cargaapi.Opcoes{API: *api, Conc: *conc, N: *n, Mistura: *mistura, Filtro: *filtro, Rotulo: *rotulo, Widgets: *widgets}
	if *orc {
		o.Orcamento = cargaapi.OrcamentoPadrao()
		o.Orcamento.Fator = *fator
	}
	ex, err := cargaapi.Medir(o)
	if err != nil || ex == nil {
		return err
	}
	fmt.Println(ex.Relatorio)
	if *saida != "" {
		if err := os.WriteFile(*saida, []byte(ex.Relatorio), 0o644); err != nil {
			return err
		}
	}
	if len(ex.Violacoes) > 0 {
		return fmt.Errorf("%d cenário(s) acima do orçamento", len(ex.Violacoes))
	}
	return nil
}
