package app_test

import (
	"context"
	"testing"
	"time"

	"nitrous/api/internal/platform/br"
)

// VU-30: «Fazer pedido» no check-in não é venda. A visita fica em andamento e só vira «pedido» quando o pedido do cliente existir.

func TestRotasVisitaSoViraPedidoQuandoOPedidoExiste(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Visita Aguarda Pedido")
	item := c.produtos(t, "Arroz Aguarda")[0]
	hoje := br.Hoje()
	c.montar(t, hoje, c.clientes[0], c.clientes[1], c.clientes[2])
	pedir := func(cliente, vendedor string) {
		body := map[string]any{"cliente_id": cliente, "data": hoje, "itens": []map[string]any{{"item_id": item, "quantidade": "1"}}}
		if vendedor != "" {
			body["vendedor_id"] = vendedor
		}
		expect(t, c.x.admin.do("POST", "/v1/orcamentos", body), 201)
	}
	checkin := func(cliente string, extra map[string]any) string {
		in := visitaIn(cliente, &pontoBase, 10, extra)
		r := c.vend.do("POST", "/v1/campo/visitas", in)
		expect(t, r, 200)
		return in["id"].(string)
	}
	espera := map[string]any{"resultado": "em_andamento", "aguarda_pedido": true}
	resultado := func(id string) string {
		var res string
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT resultado FROM visitas WHERE id = $1`, id).Scan(&res); err != nil {
			t.Fatal(err)
		}
		return res
	}
	parada := func(cliente string) map[string]any {
		r := c.vend.do("GET", "/v1/campo/rota", nil)
		expect(t, r, 200)
		for _, p := range r.M()["dias"].([]any)[0].(map[string]any)["paradas"].([]any) {
			if m := p.(map[string]any); m["cliente_id"] == cliente {
				return m
			}
		}
		t.Fatalf("sem a parada %s: %s", cliente, r.Body)
		return nil
	}

	// desistiu: sem pedido a visita não é venda; pedido de outro cliente não conta
	a := checkin(c.clientes[0], espera)
	if p := parada(c.clientes[0]); resultado(a) != "em_andamento" || p["aguarda_pedido"] != true || p["em_andamento"] != true {
		t.Fatalf("antes do pedido: %v", p)
	}
	pedir(c.clientes[1], c.vendID)
	if resultado(a) != "em_andamento" {
		t.Fatal("o pedido de outro cliente não vale")
	}
	// o pedido do cliente, do mesmo vendedor: vira «pedido» sozinha, sem check-out (como antes)
	pedir(c.clientes[0], c.vendID)
	if p := parada(c.clientes[0]); resultado(a) != "pedido" || p["em_andamento"] == true || p["aguarda_pedido"] == true {
		t.Fatalf("depois do pedido: %v", p)
	}

	// o pedido subiu antes do check-in chegar (fila sem sinal): a visita já nasce «pedido»
	antes := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	b := checkin(c.clientes[1], map[string]any{"resultado": "em_andamento", "aguarda_pedido": true, "checkin_em": antes})
	if resultado(b) != "pedido" {
		t.Fatalf("pedido anterior ao envio do check-in: %s", resultado(b))
	}

	// «Só iniciar a visita» continua esperando o check-out, com ou sem pedido
	d := checkin(c.clientes[2], map[string]any{"resultado": "em_andamento"})
	pedir(c.clientes[2], c.vendID)
	if resultado(d) != "em_andamento" {
		t.Fatal("sem a marca, o pedido não fecha a visita")
	}
	// o check-out vale mais que a espera: «não vendeu» continua assim mesmo que um pedido chegue depois
	e := checkin(c.clientes[2], espera)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE visitas SET aguarda_pedido = true, resultado = 'em_andamento' WHERE id = $1`, e); err != nil {
		t.Fatal(err)
	}
	expect(t, c.vend.do("POST", "/v1/campo/visitas/"+e+"/checkout", map[string]any{"checkout_em": time.Now().UTC().Format(time.RFC3339), "resultado": "sem_pedido", "motivo_sem_pedido": "Preço"}), 200)
	pedir(c.clientes[2], c.vendID)
	if resultado(e) != "sem_pedido" {
		t.Fatalf("depois do check-out: %s", resultado(e))
	}

	// o envio de aplicativo antigo, já como «pedido», não muda
	if v := checkin(c.clientes[0], map[string]any{"resultado": "pedido"}); resultado(v) != "pedido" {
		t.Fatal("«pedido» direto continua valendo")
	}
}

func TestCRMMetasDiasUteisDoMes(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Metas Dias Uteis")
	var r struct {
		DiasUteis []string `json:"dias_uteis"`
	}
	c.vend.do("GET", "/v1/crm-campo/metas", nil).JSON(&r)
	hoje := br.DataISOOu(br.Hoje(), time.Time{})
	var esperado []string
	for d := hoje; d.Month() == hoje.Month(); d = d.AddDate(0, 0, 1) {
		if br.DiaUtil(d, "") {
			esperado = append(esperado, d.Format("2006-01-02"))
		}
	}
	if len(r.DiasUteis) != len(esperado) || (len(esperado) > 0 && (r.DiasUteis[0] != esperado[0] || r.DiasUteis[len(esperado)-1] != esperado[len(esperado)-1])) {
		t.Fatalf("dias úteis: %v, esperava %v", r.DiasUteis, esperado)
	}
	r.DiasUteis = nil
	c.vend.do("GET", "/v1/crm-campo/metas?mes=2020-01", nil).JSON(&r)
	if len(r.DiasUteis) != 0 {
		t.Fatalf("mês passado não tem dias pela frente: %v", r.DiasUteis)
	}
}
