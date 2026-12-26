package app_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// O período «de/até» é um dia de Brasília. O que foi gravado entre 21h e 24h já é o dia seguinte em UTC, e sumia da lista de
// «hoje» (falha do E2E do lote 35 às 22h49). Datas fixas, nas duas viradas do dia 10/03: o teste não depende do relógio.
var (
	instantesBR = []struct{ quando, dia string }{
		{"2026-03-10 00:30:00-03:00", "2026-03-10"}, // começo do «de»
		{"2026-03-10 23:30:00-03:00", "2026-03-10"}, // fim do «ate»: em UTC já é 11/03
		{"2026-03-11 00:30:00-03:00", "2026-03-11"}, // já é o dia seguinte ao «ate»
	}
	diasConferidos = []string{"2026-03-09", "2026-03-10", "2026-03-11"}
)

// confereDias leva as linhas da empresa a cada instante e confere que só a lista do dia de Brasília dele as traz.
func confereDias(t *testing.T, h *harness, tenant any, tabela, coluna string, contar func(periodo string) int) {
	t.Helper()
	for _, i := range instantesBR {
		tag, err := h.db.Sys.Exec(context.Background(), `UPDATE `+tabela+` SET `+coluna+` = $2::timestamptz WHERE tenant_id = $1`, tenant, i.quando)
		if err != nil {
			t.Fatal(err)
		}
		if tag.RowsAffected() == 0 {
			t.Fatalf("%s: nenhuma linha para datar", tabela)
		}
		for _, dia := range diasConferidos {
			quero := 0
			if dia == i.dia {
				quero = 1
			}
			if n := contar("?de=" + dia + "&ate=" + dia); n != quero {
				t.Errorf("%s gravado em %s, período %s: %d, quero %d", tabela, i.quando, dia, n, quero)
			}
		}
	}
}

func totalDaLista(t *testing.T, c *client, rota string) func(string) int {
	return func(periodo string) int {
		t.Helper()
		r := c.do("GET", rota+periodo, nil)
		expect(t, r, 200)
		var pg struct{ Total int }
		r.JSON(&pg)
		return pg.Total
	}
}

func TestPeriodoEstoqueNoHorarioDeBrasilia(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado da Noite")
	b := carregarBase(t, c)
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Loja Shopping"})
	expect(t, r, 201)
	shopping := r.M()["id"].(string)
	r = c.do("POST", "/v1/produtos", produto(b, "Arroz", nil)) // movimento «saldo inicial»
	expect(t, r, 201)
	arroz := r.M()["id"].(string)
	var tenant uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id FROM itens WHERE id = $1`, arroz).Scan(&tenant); err != nil {
		t.Fatal(err)
	}

	confereDias(t, h, tenant, "estoque_movimentos", "created_at", func(periodo string) int {
		var mov struct {
			Lojas []struct{ Itens []map[string]any }
		}
		r := c.do("GET", "/v1/produtos/"+arroz+"/movimentacoes"+periodo, nil)
		expect(t, r, 200)
		r.JSON(&mov)
		n := 0
		for _, l := range mov.Lojas {
			n += len(l.Itens)
		}
		return n
	})

	expect(t, c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "itens": []map[string]any{{"item_id": arroz, "quantidade": "1"}}}), 201)
	confereDias(t, h, tenant, "estoque_ajustes", "created_at", totalDaLista(t, c, "/v1/ajustes-estoque"))

	expect(t, c.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": b.loja, "loja_destino_id": shopping,
		"itens": []map[string]any{{"item_id": arroz, "quantidade": "1"}}}), 201)
	confereDias(t, h, tenant, "transferencias", "created_at", totalDaLista(t, c, "/v1/transferencias"))

	expect(t, c.do("POST", "/v1/contagens", map[string]any{"nome": "Corredor", "area": "Corredor 1"}), 201)
	confereDias(t, h, tenant, "contagens", "iniciada_em", totalDaLista(t, c, "/v1/contagens"))
}

func TestPeriodoDevolucoesNoHorarioDeBrasilia(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja da Noite")
	x := montarVendas(t, c)
	venda := vendaArroz(t, c, x, "1", nil)["id"].(string)
	expect(t, c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": venda, "tipo": "devolucao", "destino": "estorno",
		"itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}}), 201)
	var tenant uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id FROM pedidos WHERE id = $1`, venda).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	confereDias(t, h, tenant, "devolucoes", "created_at", totalDaLista(t, c, "/v1/devolucoes"))
}

func TestPeriodoRepassesNoHorarioDeBrasilia(t *testing.T) {
	x := novoCenarioPedidos(t, "Canais Repasses Noite", comFalsa(&sefazFalsa{}))
	conta := x.contaPronta(t)
	x.produto(t, conta, "Camiseta", "CAM-01", "30", "60", "MLB1")
	x.mundo.AdicionarPedido(pedidoML("2000001", "pago", "MLB1", "CAM-01", 1, "60", "0", cpfComprador))
	x.importarPedidos(t, conta)
	confereDias(t, x.h, x.tenant, "mkt_pedidos", "criado_canal_em", totalDaLista(t, x.c, "/v1/canais/repasses"))
}
