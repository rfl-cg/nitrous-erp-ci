package cargaapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Fronteiras do orçamento (PERF-02): p95 igual ao teto passa, 1 ms acima reprova; 0,5% de erro reprova, abaixo passa.
func TestCargaOrcamentoFronteiras(t *testing.T) {
	o := &Orcamento{Fator: 1, Grupos: map[string]Meta{"vendas": {P95: 100 * time.Millisecond}}, Cenarios: map[string]Meta{"lento": {P95: time.Second, Lacuna: "gap"}}, Mistura: 5 * time.Second}
	casos := []struct {
		nome, grupo, cen string
		m                Medida
		reprova          bool
		trecho           string
	}{
		{"no teto", "vendas", "x", Medida{P95: 100 * time.Millisecond, OK: 200}, false, ""},
		{"1 ms acima", "vendas", "x", Medida{P95: 101 * time.Millisecond, OK: 200}, true, "p95 101.0 ms > 100.0 ms"},
		{"0,45% de erro", "vendas", "x", Medida{P95: time.Millisecond, OK: 1991, Erros: 9}, false, ""},
		{"0,5% de erro em 2000", "vendas", "x", Medida{P95: time.Millisecond, OK: 1990, Erros: 10}, true, "erros 10/2000"},
		{"0,5% de erro", "vendas", "x", Medida{P95: time.Millisecond, OK: 199, Erros: 1}, true, "erros 1/200"},
		{"tudo com erro", "vendas", "x", Medida{OK: 0, Erros: 5}, true, "erros 5/5"},
		{"sem resposta", "vendas", "x", Medida{}, true, "nenhuma resposta"},
		{"grupo sem orçamento", "novo", "x", Medida{P95: time.Millisecond, OK: 10}, true, "sem orçamento"},
		{"cenário próprio vence o grupo", "vendas", "lento", Medida{P95: 900 * time.Millisecond, OK: 10}, false, "gap"},
		{"cenário próprio também reprova", "vendas", "lento", Medida{P95: 1001 * time.Millisecond, OK: 10}, true, "p95"},
	}
	for _, c := range casos {
		v := o.Avaliar(c.grupo, c.cen, c.m)
		if v.Reprovado() != c.reprova || !strings.Contains(v.Texto(), c.trecho) {
			t.Errorf("%s: reprovado=%v texto=%q", c.nome, v.Reprovado(), v.Texto())
		}
	}
	o.Fator = 2
	if v := o.Avaliar("vendas", "x", Medida{P95: 200 * time.Millisecond, OK: 10}); v.Reprovado() {
		t.Errorf("fator 2 deveria dobrar o teto: %s", v.Texto())
	}
	if v := o.AvaliarMistura(Medida{P95: 5 * time.Second * 2, OK: 10}); v.Reprovado() {
		t.Errorf("mistura no teto com fator: %s", v.Texto())
	}
}

// Todo grupo de cenário do gerador tem orçamento (ou o cenário tem o próprio): cenário novo sem teto não passa batido.
func TestCargaOrcamentoCobreTodosOsCenarios(t *testing.T) {
	o := OrcamentoPadrao()
	for _, c := range cenarios() {
		if v := o.Avaliar(c.Grupo, c.Nome, Medida{P95: time.Millisecond, OK: 10}); v.Reprovado() {
			t.Errorf("%s (%s): %s", c.Nome, c.Grupo, v.Texto())
		}
	}
	extras := map[string]bool{ // montados pelo teste de carga
		"POST /painel/dados (faturamento, clientes e produtos)": true, "POST /fiscal/nfce/{id}/emitir (simulada)": true,
	}
	for nome := range o.Cenarios {
		achou := extras[nome]
		for _, c := range cenarios() {
			achou = achou || c.Nome == nome
		}
		if !achou {
			t.Errorf("orçamento de cenário que não existe: %q", nome)
		}
	}
}

// API falsa mínima: o suficiente para a amostra (prepara) e para um cenário lento e outro rápido.
func apiFalsa(t *testing.T, lento time.Duration, falha *atomic.Bool) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	json200 := func(v any) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { _ = json.NewEncoder(w).Encode(v) }
	}
	pagina := map[string]any{"items": []map[string]any{{"id": "11111111-1111-1111-1111-111111111111", "nome": "Ana Silva", "vendedor_id": "22222222-2222-2222-2222-222222222222"}}}
	mux.HandleFunc("/v1/auth/login", json200(map[string]string{"access_token": "tok"}))
	mux.HandleFunc("/v1/lojas", json200([]map[string]string{{"id": "33333333-3333-3333-3333-333333333333"}}))
	for _, p := range []string{"/v1/clientes", "/v1/produtos", "/v1/funcionarios"} {
		mux.HandleFunc(p, json200(pagina))
	}
	mux.HandleFunc("/v1/vendas", func(w http.ResponseWriter, r *http.Request) {
		if falha != nil && falha.Load() && r.URL.Query().Get("per_page") == "20" && r.URL.Query().Get("de") == "" && r.URL.Query().Get("cliente_id") == "" {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		time.Sleep(lento) // espera:ok a API falsa é lenta de propósito, para a medição passar do teto
		_ = json.NewEncoder(w).Encode(pagina)
	})
	mux.HandleFunc("/v1/situacoes-pedido", json200([]map[string]string{{"ID": "s1", "Etapa": "venda"}}))
	mux.HandleFunc("/v1/formas-pagamento", json200([]map[string]string{{"id": "f1"}}))
	mux.HandleFunc("/v1/painel/inicial", json200(map[string]any{"itens": []map[string]any{{"uid": "a", "tipo": "kpi_faturamento"}}}))
	return httptest.NewServer(mux)
}

// Rodada ponta a ponta contra a API falsa: o relatório traz orçamento e veredito, e um cenário lento ou com erro vira violação.
func TestCargaMedirReprovaAcimaDoOrcamentoEDoErro(t *testing.T) {
	var falha atomic.Bool
	srv := apiFalsa(t, 30*time.Millisecond, &falha)
	defer srv.Close()
	orc := &Orcamento{Fator: 1, Grupos: map[string]Meta{"vendas": {P95: 20 * time.Millisecond}}, Mistura: time.Second}
	rodar := func() *Execucao {
		ex, err := Medir(Opcoes{API: srv.URL, Conc: 2, N: 10, Mistura: -1, Filtro: "GET /vendas (1ª página)", Rotulo: "teste", Orcamento: orc})
		if err != nil {
			t.Fatal(err)
		}
		return ex
	}
	ex := rodar()
	if len(ex.Violacoes) != 1 || !strings.Contains(ex.Violacoes[0], "p95") || !strings.Contains(ex.Relatorio, "REPROVADO") || !strings.Contains(ex.Relatorio, "orçamento p95") {
		t.Fatalf("esperava violação de p95: %v\n%s", ex.Violacoes, ex.Relatorio)
	}
	orc.Grupos["vendas"] = Meta{P95: 5 * time.Second}
	if ex = rodar(); len(ex.Violacoes) != 0 || !strings.Contains(ex.Relatorio, "| ok |") {
		t.Fatalf("dentro do orçamento: %v\n%s", ex.Violacoes, ex.Relatorio)
	}
	falha.Store(true)
	if ex = rodar(); len(ex.Violacoes) != 1 || !strings.Contains(ex.Violacoes[0], "erros 10/10") {
		t.Fatalf("esperava violação de erro: %v\n%s", ex.Violacoes, ex.Relatorio)
	}
	// Sem orçamento (Opcoes.Orcamento nil) só mede: mesmo com erro não há violação nem coluna de veredito.
	// Mistura 0 (o `-mistura 0` do `carga medir`) não roda a rodada mista.
	ex, err := Medir(Opcoes{API: srv.URL, Conc: 2, N: 4, Mistura: 0, Filtro: "GET /vendas (1ª página)"})
	if err != nil || ex.Mistura != nil || len(ex.Violacoes) != 0 || strings.Contains(ex.Relatorio, "veredito") {
		t.Fatalf("sem orçamento: %v %v", err, ex)
	}
}

func TestCargaMedirRecusaApiRemota(t *testing.T) {
	for _, api := range []string{"http://example.com", "http://127.0.0.1.example.com", "http://localhost.example.com"} {
		if _, err := Medir(Opcoes{API: api}); err == nil || !strings.Contains(err.Error(), "local") {
			t.Fatalf("esperava recusa de %s: %v", api, err)
		}
	}
	if _, err := Medir(Opcoes{API: "http://127.0.0.1:1", Conc: 21}); err == nil || !strings.Contains(err.Error(), "máxima") {
		t.Fatalf("esperava limite de simultaneidade: %v", err)
	}
}
