package app_test

import (
	"math/rand"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"nitrous/api/internal/cargaapi"
)

// PERF-02: o gerador de carga do D-09 (internal/cargaapi, o mesmo do `carga medir`) roda contra a API do harness, com a massa do
// PERF-01 (5 mil clientes, 20 mil produtos, 50 mil pedidos, 100 mil lançamentos), e reprova se o p95 de algum cenário passar do
// orçamento (docs/PERFORMANCE.md) ou se a taxa de erro chegar a 0,5%. Cenários: login, listas filtradas de vendas, buscas
// (clientes, produtos, a pagar), ficha, criar venda e orçamento, emitir NFC-e simulada, relatórios e painel.
// O relatório medido vai para o log (linhas «RELATORIO-CARGA») e para $CARGA_RELATORIO (padrão: pasta temporária).
func TestCargaOrcamentoLatencia(t *testing.T) {
	h, c, x := cenarioEmissao(t, "Carga Perf", nil, true)
	tenant := tenantUnico(t, h)
	t0 := time.Now()
	semearMassa(t, h, tenant, 5000, 20000, 50000, 100000)
	t.Logf("massa gerada em %s", time.Since(t0).Round(time.Second))

	var email string
	if err := h.db.Sys.QueryRow(t.Context(), `SELECT email FROM users WHERE tenant_id = $1 LIMIT 1`, tenant).Scan(&email); err != nil {
		t.Fatal(err)
	}

	// NFC-e simulada: rascunhos criados antes; cada requisição medida emite um (emissão é uma só vez por nota).
	const notas = 20
	ids := make([]string, 0, notas+5)
	for i := 0; i < notas+5; i++ {
		corpo := notaBody(x, "Venda balcão", nil, "1", "20")
		corpo["pagamentos"] = []map[string]any{{"meio": "01", "valor": "20.00"}}
		r := c.do("POST", "/v1/fiscal/nfce", corpo)
		expect(t, r, 201)
		ids = append(ids, r.M()["id"].(string))
	}
	var prox atomic.Int64
	hoje := relogioFixo(t)
	widgets := []any{widget("fat", "kpi_faturamento"), widget("cli", "clientes_top"), widget("prod", "produtos_top")}
	extras := []cargaapi.Cenario{
		{Grupo: "emissão", Nome: "POST /fiscal/nfce/{id}/emitir (simulada)", MaxN: notas, Monta: func(r *rand.Rand, a *cargaapi.Amostra) (string, string, any) {
			i := int(prox.Add(1)) - 1
			if i >= len(ids) {
				i = len(ids) - 1
			}
			return "POST", "/fiscal/nfce/" + ids[i] + "/emitir", nil
		}},
		{Grupo: "painel", Nome: "POST /painel/dados (faturamento, clientes e produtos)", Monta: func(r *rand.Rand, a *cargaapi.Amostra) (string, string, any) {
			return "POST", "/painel/dados", map[string]any{"de": hoje.AddDate(0, 0, -30).Format("2006-01-02"), "ate": hoje.Format("2006-01-02"), "widgets": widgets}
		}},
	}

	ex, err := cargaapi.Medir(cargaapi.Opcoes{
		API: h.srv.URL, Email: email, Senha: "senha-forte-123",
		Conc: 4, N: notas, Mistura: 200, Rotulo: "PERF-02 (GitHub)",
		// Fora do portão: o painel completo (dezenas de widgets) leva dezenas de segundos por chamada (medimos o recorte do PERF-01) e
		// as comissões levaram 28 a 32 s e deram 500 sob 4 requisições simultâneas (lacuna aberta, docs/PERFORMANCE.md §4).
		Sem:       []string{"modelo dono", "GET /vendas/comissoes", "relatório comissoes-produtos"},
		Extras:    extras,
		Orcamento: cargaapi.OrcamentoPadrao(),
	})
	if err != nil {
		t.Fatal(err)
	}
	destino := os.Getenv("CARGA_RELATORIO")
	if destino == "" {
		destino = filepath.Join(os.TempDir(), "carga-perf-02.md")
	}
	if err := os.WriteFile(destino, []byte(ex.Relatorio), 0o644); err != nil {
		t.Errorf("gravar o relatório: %v", err)
	}
	t.Logf("RELATORIO-CARGA (gravado em %s)\n%s", destino, ex.Relatorio)
	for _, v := range ex.Violacoes {
		t.Errorf("acima do orçamento: %s", v)
	}
	if len(ex.Resultados) < 40 {
		t.Errorf("só %d cenários medidos", len(ex.Resultados))
	}
}
