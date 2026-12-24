package app_test

// sonda de revisão (descartável): «desfazer» recusa sem motivo no fluxo comum de ditar e desfazer?

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

func TestSondaRev57Desfazer(t *testing.T) {
	h := setup(t)
	r0 := novoCenarioReserva(t, h, "Sonda Desfazer")
	r0.ligar(t, true) // reserva de estoque ligada: a gravação também reserva
	c, x := r0.c, r0.x

	manda := func(in map[string]any) (int, string) {
		t.Helper()
		r := c.do("POST", "/v1/ia/pedido-vivo/comando", in)
		if r.Status != 200 {
			return r.Status, fmt.Sprint(r.M()["detail"])
		}
		o := r.M()
		q := ""
		for _, l := range linhasVivo(o) {
			q += fmt.Sprint(l.(map[string]any)["quantidade"]) + " "
		}
		p := pedidoVivoDe(o)
		return 200, fmt.Sprintf("%v | pedido=%v cli=%v total=%v itens=[%s]", o["mensagem"], p["pedido_id"] != nil, p["cliente_nome"], p["total"], q)
	}
	passo := func(nome string, in map[string]any) int {
		t.Helper()
		s, m := manda(in)
		t.Logf("%s: %d %s", nome, s, m)
		return s
	}
	diz := func(frase string) int { t.Helper(); return passo("«"+frase+"»", map[string]any{"texto": frase}) }
	desfazTudo := func() {
		t.Helper()
		for i := 0; i < 12; i++ {
			s, m := manda(map[string]any{"toque": map[string]any{"tipo": "desfazer"}})
			t.Logf("  desfazer(toque): %d %s", s, m)
			if s != 200 {
				return
			}
		}
	}
	novo := func(titulo string) { t.Helper(); manda(map[string]any{"texto": "cancela tudo"}); t.Logf("=== %s", titulo) }

	novo("F1 cliente, itens, à vista, desconto, quantidade, remover")
	diz("cliente mercado serra")
	diz("2 arroz")
	diz("1 copo")
	diz("1 copo")
	diz("à vista")
	diz("dá 5% de desconto")
	passo("toque quantidade", map[string]any{"toque": map[string]any{"tipo": "quantidade", "linha": 0, "quantidade": "3"}})
	passo("toque remover", map[string]any{"toque": map[string]any{"tipo": "remover", "linha": 1}})
	diz("tira o último")
	desfazTudo()

	novo("F2 itens antes do cliente")
	diz("2 arroz")
	diz("1 copo")
	diz("cliente mercado serra")
	diz("tira o último")
	desfazTudo()

	novo("F3 condição parcelada e repetir o último pedido")
	r0.orcamento(t, x.copo, "4", nil)
	var conds []map[string]any
	g := c.do("GET", "/v1/condicoes-pagamento", nil)
	if g.Status == 200 && len(g.Body) > 0 && g.Body[0] == '[' {
		g.JSON(&conds)
	}
	diz("cliente mercado serra")
	diz("2 arroz")
	diz("repetir o último pedido")
	for _, cd := range conds {
		passo(fmt.Sprintf("toque condicao %v", cd["nome"]), map[string]any{"toque": map[string]any{"tipo": "condicao", "condicao_id": cd["id"]}})
		break
	}
	diz("dá 3% de desconto")
	desfazTudo()

	novo("F4 ler arquivo (sem conversa) e desfazer")
	diz("cliente mercado serra")
	rs := c.do("POST", "/v1/ia/pedido-vivo/ler-arquivo/aplicar", map[string]any{"linhas": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}, {"item_id": x.copo, "quantidade": "2"}}})
	t.Logf("ler arquivo: %d", rs.Status)
	diz("1 copo")
	rs = c.do("POST", "/v1/ia/pedido-vivo/ler-arquivo/aplicar", map[string]any{"linhas": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	t.Logf("ler arquivo: %d", rs.Status)
	desfazTudo()

	novo("F5 dois «desfaz» ao mesmo tempo")
	diz("cliente mercado serra")
	diz("2 arroz")
	diz("1 copo")
	diz("1 copo")
	var wg sync.WaitGroup
	var mu sync.Mutex
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := c.do("POST", "/v1/ia/pedido-vivo/comando", map[string]any{"texto": "desfaz"})
			mu.Lock()
			defer mu.Unlock()
			t.Logf("simultâneo: %d %s", r.Status, r.M()["detail"])
		}()
	}
	wg.Wait()
	desfazTudo()

	novo("F6 gerar venda pela tela e desfazer")
	diz("cliente mercado serra")
	diz("2 arroz")
	pid := ""
	var est map[string]any
	c.do("GET", "/v1/ia/pedido-vivo", nil).JSON(&est)
	pid, _ = pedidoVivoDe(est)["pedido_id"].(string)
	rs = c.do("POST", "/v1/orcamentos/"+pid+"/gerar-venda", map[string]any{"situacao_id": x.sitVen["Concretizada"]})
	t.Logf("gerar venda: %d", rs.Status)
	diz("desfaz")
	diz("1 copo")
	diz("tira o último")
	var o map[string]any
	c.do("GET", "/v1/vendas/"+pid, nil).JSON(&o)
	t.Logf("venda depois: etapa=%v itens=%d total=%v", o["etapa"], len(strings.Fields(strings.Repeat("x ", lenAny(o["itens"])))), o["total"])

	novo("F7 cliente trocado por fala e desfazer")
	novaPessoa(t, c, "clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Padaria Lua"})
	diz("cliente mercado serra")
	diz("2 arroz")
	diz("cliente padaria lua")
	diz("1 copo")
	desfazTudo()
}

func lenAny(v any) int { l, _ := v.([]any); return len(l) }
