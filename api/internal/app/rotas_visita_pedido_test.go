package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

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

// doCampo é o envio do app de campo: a chave é o rascunho e, quando há, o momento em que o vendedor confirmou o pedido.
func (c *client) doCampo(chave string, confirmado time.Time, body any) resp {
	c.h.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", c.h.srv.URL+"/v1/orcamentos", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", chave)
	req.Header.Set("Authorization", "Bearer "+c.token)
	if !confirmado.IsZero() {
		req.Header.Set("X-Confirmado-Em", confirmado.UTC().Format("2006-01-02T15:04:05.000Z07:00"))
	}
	return c.send(req)
}

// F1 (revisão do vendedor-dia-59): o pedido confirmado sem sinal conta na visita dele, mesmo subindo depois. A data do pedido
// continua a do envio: o momento da confirmação só serve para achar a visita.
func TestRotasPedidoConfirmadoSemSinalContaNaVisita(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Visita Sem Sinal")
	item := c.produtos(t, "Arroz Sem Sinal")[0]
	hoje := br.Hoje()
	ontemAoMeioDia := relogioDia().Add(-24 * time.Hour)
	novoCliente := func(nome string) string {
		r := c.x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": nome, "vendedor_id": c.vendID})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	checkin := func(cliente string, em time.Time) map[string]any {
		in := visitaIn(cliente, &pontoBase, 10, map[string]any{"resultado": "em_andamento", "aguarda_pedido": true, "checkin_em": em.UTC().Format(time.RFC3339)})
		expect(t, c.vend.do("POST", "/v1/campo/visitas", in), 200)
		return in
	}
	ver := func(in map[string]any) map[string]any {
		r := c.vend.do("POST", "/v1/campo/visitas", in) // o mesmo check-in devolve a visita como está
		expect(t, r, 200)
		return r.M()
	}
	corpo := func(chave, cliente, itemID string) map[string]any {
		return map[string]any{"offline_id": chave, "cliente_id": cliente, "data": hoje, "vendedor_id": c.vendID, "itens": []map[string]any{{"item_id": itemID, "quantidade": "1"}}}
	}
	pedir := func(cliente string, confirmado time.Time) map[string]any {
		chave := uuid.NewString()
		r := c.x.admin.doCampo(chave, confirmado, corpo(chave, cliente, item))
		expect(t, r, 201)
		return r.M()
	}
	espera := func(nome string, v map[string]any, quero string) {
		t.Helper()
		if got := ver(v)["resultado"]; got != quero {
			t.Fatalf("%s: resultado %v, esperava %s", nome, got, quero)
		}
	}

	// confirmado e enviado no mesmo dia
	a := checkin(novoCliente("Mesmo Dia"), time.Now())
	pedir(a["cliente_id"].(string), time.Now())
	espera("mesmo dia", a, "pedido")

	// confirmado ontem, subiu hoje: conta na visita de ontem, o pedido continua com a data de hoje e a visita mostra qual é
	cli := novoCliente("Dia Seguinte")
	b := checkin(cli, ontemAoMeioDia)
	p := pedir(cli, ontemAoMeioDia.Add(5*time.Minute))
	espera("dia seguinte", b, "pedido")
	if p["data_orcamento"] != hoje {
		t.Fatalf("a data do pedido não muda: %v", p["data_orcamento"])
	}
	if ver(b)["pedido_id"] != p["id"] {
		t.Fatalf("a visita mostra o pedido dela: %v", ver(b)["pedido_id"])
	}

	// o fim do dia já tinha fechado a visita como «sem check-out»
	cli = novoCliente("Fechada No Fim Do Dia")
	d := checkin(cli, ontemAoMeioDia)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE visitas SET resultado = 'sem_checkout', motivo_sem_pedido = 'Sem check-out' WHERE id = $1`, d["id"]); err != nil {
		t.Fatal(err)
	}
	pedir(cli, ontemAoMeioDia.Add(5*time.Minute))
	espera("fechada no fim do dia", d, "pedido")

	// o pedido chega antes do check-in
	cli = novoCliente("Pedido Antes")
	pedir(cli, ontemAoMeioDia.Add(5*time.Minute))
	espera("pedido antes do check-in", checkin(cli, ontemAoMeioDia), "pedido")

	// sem o momento da confirmação (aplicativo antigo), o pedido de hoje não mexe na visita de ontem
	cli = novoCliente("Sem Momento")
	e := checkin(cli, ontemAoMeioDia)
	pedir(cli, time.Time{})
	espera("sem o momento", e, "em_andamento")

	// recusado pelo sistema: a visita espera; corrigido e reenviado, conta
	cli = novoCliente("Recusado")
	f := checkin(cli, ontemAoMeioDia)
	chave := uuid.NewString()
	expect(t, c.x.admin.doCampo(chave, ontemAoMeioDia.Add(5*time.Minute), corpo(chave, cli, uuid.NewString())), 422)
	espera("recusado", f, "em_andamento")
	expect(t, c.x.admin.doCampo(chave, ontemAoMeioDia.Add(5*time.Minute), corpo(chave, cli, item)), 201)
	espera("corrigido", f, "pedido")

	// duas visitas ao mesmo cliente: o pedido conta na que veio antes dele, nunca na de outro dia nem na feita depois
	cli = novoCliente("Duas Visitas")
	cedo := checkin(cli, ontemAoMeioDia.Add(-3*time.Hour))
	agora := checkin(cli, time.Now())
	pedir(cli, ontemAoMeioDia.Add(-2*time.Hour))
	tarde := checkin(cli, ontemAoMeioDia.Add(3*time.Hour))
	espera("visita antes do pedido", cedo, "pedido")
	espera("visita depois do pedido", tarde, "em_andamento")
	espera("visita de outro dia", agora, "em_andamento")

	// confirmação com mais de 30 dias (mais que a vida de um rascunho) não é guardada
	gravado := func(dias int) bool {
		p := pedir(novoCliente(fmt.Sprintf("Confirmado Ha %d Dias", dias)), time.Now().Add(-time.Duration(dias)*24*time.Hour))
		var tem bool
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT confirmado_em IS NOT NULL FROM pedidos WHERE id = $1`, p["id"]).Scan(&tem); err != nil {
			t.Fatal(err)
		}
		return tem
	}
	if !gravado(29) || gravado(31) {
		t.Fatal("o momento vale por 30 dias")
	}

	// relógio do aparelho adiantado: vale a hora do sistema
	cli = novoCliente("Relogio Adiantado")
	g := checkin(cli, time.Now())
	pedir(cli, time.Now().Add(72*time.Hour))
	espera("relógio adiantado", g, "pedido")
}

// L1/L3: uma regra só para «pedido desta visita». Copiar e refazer são compras novas e contam; agrupar só junta o que já existia.
func TestRotasVisitaPedidoFeitoNoEscritorio(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Visita Escritorio")
	item := c.produtos(t, "Arroz Escritorio")[0]
	antigo := func(etapa, cliente string) string {
		r := c.x.admin.do("POST", "/v1/"+etapa, map[string]any{"cliente_id": cliente, "data": "2026-11-09", "vendedor_id": c.vendID, "itens": []map[string]any{{"item_id": item, "quantidade": "1"}}})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	orc, venda := antigo("orcamentos", c.clientes[0]), antigo("vendas", c.clientes[1])
	g1, g2 := antigo("orcamentos", c.clientes[2]), antigo("orcamentos", c.clientes[2])
	checkin := func(cliente string) map[string]any {
		in := visitaIn(cliente, &pontoBase, 10, map[string]any{"resultado": "em_andamento", "aguarda_pedido": true})
		r := c.vend.do("POST", "/v1/campo/visitas", in)
		expect(t, r, 200)
		if r.M()["resultado"] != "em_andamento" {
			t.Fatalf("pedido antigo não conta: %v", r.M()["resultado"])
		}
		return in
	}
	ver := func(in map[string]any) any {
		r := c.vend.do("POST", "/v1/campo/visitas", in)
		expect(t, r, 200)
		return r.M()["resultado"]
	}
	a, b, d := checkin(c.clientes[0]), checkin(c.clientes[1]), checkin(c.clientes[2])
	expect(t, c.x.admin.do("POST", "/v1/orcamentos/"+orc+"/copia", nil), 201)
	if ver(a) != "pedido" {
		t.Fatal("a cópia feita no escritório no dia é um pedido do cliente")
	}
	expect(t, c.x.admin.do("POST", "/v1/vendas/"+venda+"/recompra", nil), 201)
	if ver(b) != "pedido" {
		t.Fatal("refazer o pedido é um pedido do cliente")
	}
	expect(t, c.x.admin.do("POST", "/v1/orcamentos/agrupar", map[string]any{"ids": []string{g1, g2}}), 201)
	if ver(d) != "em_andamento" {
		t.Fatal("agrupar documentos antigos não é uma venda da visita")
	}

	// o orçamento do dia da visita que vira venda depois continua sendo o pedido dela
	r := c.x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Vira Venda Depois", "vendedor_id": c.vendID})
	expect(t, r, 201)
	cli, ontem := r.M()["id"].(string), relogioDia().AddDate(0, 0, -1)
	v := visitaIn(cli, &pontoBase, 10, map[string]any{"resultado": "em_andamento", "aguarda_pedido": true, "checkin_em": ontem.UTC().Format(time.RFC3339)})
	expect(t, c.vend.do("POST", "/v1/campo/visitas", v), 200)
	r = c.x.admin.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": cli, "data": br.DataEm(ontem), "vendedor_id": c.vendID, "itens": []map[string]any{{"item_id": item, "quantidade": "1"}}})
	expect(t, r, 201)
	orcDaVisita := r.M()["id"].(string)
	link := func() any {
		r := c.vend.do("POST", "/v1/campo/visitas", v)
		expect(t, r, 200)
		return r.M()["pedido_id"]
	}
	if link() != orcDaVisita {
		t.Fatalf("antes de virar venda: %v", link())
	}
	expect(t, c.x.admin.do("POST", "/v1/orcamentos/"+orcDaVisita+"/gerar-venda", map[string]any{}), 200)
	if link() != orcDaVisita {
		t.Fatalf("depois de virar venda a visita perdeu o pedido: %v", link())
	}
}
