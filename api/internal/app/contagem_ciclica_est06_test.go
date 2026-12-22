package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/eventos"
)

// EST-06 sobre o EST-01: dia da semana do aviso, «movimentou desde a contagem», cobertura por classe e o título da Agenda.

func fixaClasses(t *testing.T, h *harness, classes map[string]string) {
	t.Helper()
	h.app.Estoque.ClasseABC = func(context.Context, pgx.Tx, uuid.UUID) (map[uuid.UUID]string, error) {
		out := map[uuid.UUID]string{}
		for id, cl := range classes {
			out[uuid.MustParse(id)] = cl
		}
		return out, nil
	}
	t.Cleanup(func() { h.app.Estoque.ClasseABC = nil })
}

func cfgCiclica(extra map[string]any) map[string]any {
	c := map[string]any{"ligado": true, "freq_a_dias": 30, "freq_b_dias": 90, "freq_c_dias": 180, "divergencia_dias": 14, "tamanho_rodada": 30}
	for k, v := range extra {
		c[k] = v
	}
	return c
}

func TestContagemCiclicaMovimentouCoberturaEAgenda(t *testing.T) {
	h := setup(t)
	x := montarCiclica(t, h, "Mercado Ciclica Est06")
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `UPDATE itens SET ativo = false WHERE id = $1`, x.arroz); err != nil {
		t.Fatal(err)
	}
	a1, a2 := x.produto(t, "A1 movimentou", "5", "10"), x.produto(t, "A2 parado", "5", "10")
	fixaClasses(t, h, map[string]string{a1: "A", a2: "A"})
	x.contadoHa(t, a1, 40, "0")
	x.contadoHa(t, a2, 40, "0")
	// o saldo inicial de A2 é anterior à última contagem; o de A1 (e qualquer venda depois) é posterior
	if _, err := h.db.Sys.Exec(ctx, `UPDATE estoque_movimentos SET created_at = now() - interval '60 days' WHERE item_id = $1`, a2); err != nil {
		t.Fatal(err)
	}
	expect(t, x.c.do("PUT", "/v1/contagens/ciclica/config", cfgCiclica(nil)), 200)

	flag := func(itens []any, id string) bool {
		for _, i := range itens {
			if m := i.(map[string]any); m["item_id"] == id {
				return m["movimentou"].(bool)
			}
		}
		t.Fatalf("item %s fora da lista: %v", id, itens)
		return false
	}
	sug := x.sugestao(t)
	if !flag(sug["itens"].([]any), a1) || flag(sug["itens"].([]any), a2) {
		t.Fatalf("movimentou na sugestão: %v", sug["itens"])
	}
	// aceitar guarda a posição e a última contagem; a marca segue valendo na contagem aberta
	r := x.c.do("POST", "/v1/contagens/ciclica", map[string]any{})
	expect(t, r, 201)
	sugeridos := r.M()["sugeridos"].([]any)
	if len(sugeridos) != 2 || !flag(sugeridos, a1) || flag(sugeridos, a2) || sugeridos[0].(map[string]any)["contado_antes"] == nil {
		t.Fatalf("movimentou na contagem: %v", sugeridos)
	}
	var pos []int
	rows, err := h.db.Sys.Query(ctx, `SELECT posicao FROM contagem_sugeridos WHERE contagem_id = $1 ORDER BY posicao`, r.M()["id"])
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var p int
		if err := rows.Scan(&p); err != nil {
			t.Fatal(err)
		}
		pos = append(pos, p)
	}
	rows.Close()
	if len(pos) != 2 || pos[0] != 1 || pos[1] != 2 {
		t.Fatalf("posições: %v", pos)
	}
	// Agenda: o estoquista vê «Contar 2 itens da curva A»
	ag := x.c.do("GET", "/v1/agenda?de="+br.Hoje()+"&ate="+br.Hoje(), nil)
	expect(t, ag, 200)
	if !strings.Contains(string(ag.Body), "Contar 2 itens da curva A") {
		t.Fatalf("agenda: %s", ag.Body)
	}

	// cobertura: A1 e A2 contados há 40 dias (frequência 30): 0%; depois A2 contado ontem: 50%
	cob := func() map[string]any {
		r := x.c.do("GET", "/v1/contagens/ciclica/cobertura", nil)
		expect(t, r, 200)
		return r.M()["classes"].([]any)[0].(map[string]any)
	}
	if c := cob(); c["classe"] != "A" || c["itens"].(float64) != 2 || c["no_prazo"].(float64) != 0 || c["pct"] != "0.0" || c["dias"].(float64) != 30 {
		t.Fatalf("cobertura inicial: %v", c)
	}
	x.contadoHa(t, a2, 1, "0")
	if c := cob(); c["no_prazo"].(float64) != 1 || c["pct"] != "50.0" {
		t.Fatalf("cobertura depois: %v", c)
	}
	expect(t, x.contador.do("GET", "/v1/contagens/ciclica/cobertura", nil), 403)

	// EST-06c: atrasados (A1 contado há 40 dias; A2 contado ontem; C sem contagem), por classe, paginado, e o MCP
	if c := cob(); c["atrasados"].(float64) != 1 {
		t.Fatalf("atrasados da classe A: %v", c)
	}
	r = x.c.do("GET", "/v1/contagens/ciclica/atrasados?classe=A", nil)
	expect(t, r, 200)
	if r.M()["total"].(float64) != 1 {
		t.Fatalf("atrasados A: %s", r.Body)
	}
	it := r.M()["items"].([]any)[0].(map[string]any)
	if it["item_id"] != a1 || it["classe"] != "A" || it["dias_atraso"].(float64) < 9 || it["ultima_contagem"] == nil {
		t.Fatalf("atrasado A1: %v", it)
	}
	if r := x.c.do("GET", "/v1/contagens/ciclica/atrasados?classe=A&per_page=1&page=2", nil); r.M()["total"].(float64) != 1 || len(r.M()["items"].([]any)) != 0 {
		t.Fatalf("segunda página vazia: %s", r.Body)
	}
	expect(t, x.c.do("GET", "/v1/contagens/ciclica/atrasados?classe=Z", nil), 422)
	expect(t, x.contador.do("GET", "/v1/contagens/ciclica/atrasados", nil), 403)
	leitor, _ := novoAgente(t, h, x.c, "Agente cobertura", "mcp:read")
	m := leitor.chama("cobertura_contagem_ciclica", map[string]any{"classe": "A"})
	if m.IsError || !strings.Contains(textoMCP(m), a1) || !strings.Contains(textoMCP(m), `"atrasados"`) {
		t.Fatalf("cobertura_contagem_ciclica: %s", textoMCP(m))
	}
}

func TestContagemCiclicaDiaDaSemana(t *testing.T) {
	h := setup(t)
	x := montarCiclica(t, h, "Mercado Ciclica Dia")
	// padrão segunda-feira; valor fora de 1 a 7 é recusado; vazio mantém o dia salvo
	expect(t, x.c.do("PUT", "/v1/contagens/ciclica/config", cfgCiclica(map[string]any{"dia_semana": 8})), 422)
	r := x.c.do("PUT", "/v1/contagens/ciclica/config", cfgCiclica(nil))
	expect(t, r, 200)
	if r.M()["dia_semana"].(float64) != 1 {
		t.Fatalf("padrão: %v", r.M())
	}
	r = x.c.do("PUT", "/v1/contagens/ciclica/config", cfgCiclica(map[string]any{"dia_semana": 3}))
	expect(t, r, 200)
	r = x.c.do("PUT", "/v1/contagens/ciclica/config", cfgCiclica(map[string]any{"tamanho_rodada": 20}))
	expect(t, r, 200)
	if r.M()["dia_semana"].(float64) != 3 {
		t.Fatalf("manteve o dia: %v", r.M())
	}

	// o aviso semanal só sai a partir da quarta-feira (dia 3): na segunda e na terça não, na quarta sim, e uma vez só
	preparaTempo(t, h)
	agora := relogioFixo(t).AddDate(0, 0, 7)
	for agora.Weekday() != time.Monday {
		agora = agora.AddDate(0, 0, 1)
	}
	rodaTempo(t, h, agora)
	if n := len(eventosDe(t, h, x.tenant, eventos.ContagemCiclicaSugerida)); n != 0 {
		t.Fatalf("segunda-feira (antes do dia 3): %d avisos", n)
	}
	rodaTempo(t, h, agora.AddDate(0, 0, 1))
	if n := len(eventosDe(t, h, x.tenant, eventos.ContagemCiclicaSugerida)); n != 0 {
		t.Fatalf("terça-feira: %d avisos", n)
	}
	rodaTempo(t, h, agora.AddDate(0, 0, 2))
	if n := len(eventosDe(t, h, x.tenant, eventos.ContagemCiclicaSugerida)); n != 1 {
		t.Fatalf("quarta-feira: %d avisos", n)
	}
	rodaTempo(t, h, agora.AddDate(0, 0, 3))
	if n := len(eventosDe(t, h, x.tenant, eventos.ContagemCiclicaSugerida)); n != 1 {
		t.Fatalf("quinta-feira, mesma semana: %d avisos", n)
	}
}
