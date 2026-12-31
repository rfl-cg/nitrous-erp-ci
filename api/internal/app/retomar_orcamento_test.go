package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// ORC-02: orçamento sem resposta ou perto da validade vira item da Agenda do vendedor e aviso no sino, uma vez, sem enviar nada ao cliente.

type orcRetomar struct {
	Itens []struct {
		ID     string `json:"id"`
		Numero int64  `json:"numero"`
		Motivo string `json:"motivo"`
	} `json:"itens"`
}

func (o orcRetomar) tem(id string) bool {
	for _, i := range o.Itens {
		if i.ID == id {
			return true
		}
	}
	return false
}

func TestRetomarOrcamentoAgendaESino(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Retomar Orc")
	c := x.admin
	vx := montarVendas(t, c)
	ctx := context.Background()
	preparaTempo(t, h)
	itens := []map[string]any{{"item_id": vx.arroz, "quantidade": "2"}}
	novo := func(extra map[string]any) string {
		in := map[string]any{"cliente_id": vx.cliente, "data": diaRelogio(0), "itens": itens}
		for k, v := range extra {
			in[k] = v
		}
		r := c.do("POST", "/v1/orcamentos", in)
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	parado := novo(nil)
	recente := novo(nil)
	vence := novo(map[string]any{"validade_ate": diaRelogio(2)})
	longe := novo(map[string]any{"validade_ate": diaRelogio(10)})
	cancelado := novo(nil)
	apagado := novo(nil)
	sys := func(q string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	// Parado há 8 dias: o orçamento «recente» foi mexido ontem; o que vence tem a validade em 2 dias e a última mudança de hoje.
	// sem gatilhos: o de versão trocaria o updated_at retroagido por agora (e a troca de situação logo abaixo também andaria a data)
	semGatilhos(t, h, `UPDATE pedidos SET updated_at = now() - interval '8 days' WHERE id = ANY($1::uuid[])`, []string{parado, cancelado, apagado})
	semGatilhos(t, h, `UPDATE pedidos SET updated_at = now() - interval '1 day' WHERE id = $1`, recente)
	semGatilhos(t, h, `UPDATE pedidos SET situacao_orcamento_id = (SELECT id FROM situacoes_pedido WHERE tenant_id = pedidos.tenant_id AND etapa = 'orcamento' AND nome = 'Cancelado') WHERE id = $1`, cancelado)
	var tenant uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id FROM pedidos WHERE id = $1`, parado).Scan(&tenant); err != nil {
		t.Fatal(err)
	}

	diaConcluido := func(quando string) {
		t.Helper()
		var ultima string
		var pend int
		if err := h.db.Sys.QueryRow(ctx, `SELECT coalesce(ultima_rodada::text, ''), cardinality(dias_pendentes) FROM eventos_tempo WHERE tenant_id = $1`, tenant).Scan(&ultima, &pend); err != nil {
			t.Fatal(err)
		}
		if ultima != diaRelogio(0) || pend != 0 {
			t.Fatalf("%s: o dia não foi concluído (ultima_rodada=%s, pendentes=%d)", quando, ultima, pend)
		}
	}

	// Desligado (padrão): nada é criado e a camada fica vazia.
	var cfg map[string]any
	r := c.do("GET", "/v1/vendas-config", nil)
	expect(t, r, 200)
	r.JSON(&cfg)
	if cfg["retomar_ativo"] != false || cfg["retomar_dias_sem_resposta"] != float64(7) || cfg["retomar_antecedencia_dias"] != float64(2) {
		t.Fatalf("configuração padrão da retomada: %v", cfg)
	}
	if res := rodaTempo(t, h, time.Now()); res.Retomada != 0 || len(eventosDe(t, h, tenant, "orcamento.parado")) != 0 {
		t.Fatalf("desligado não cria aviso: %+v", res)
	}
	diaConcluido("rotina desligada")
	if v := agendaDe(t, c, "de="+diaRelogio(0)+"&ate="+diaRelogio(0)); func() int { n, _, _ := v.tipo("orcamento_retomar"); return n }() != 0 {
		t.Fatalf("desligado não mostra na agenda: %+v", v.Itens)
	}

	// Ligado: o parado há 8 dias e o que vence em 2 dias entram; o mexido ontem, o que vence em 10, o cancelado não.
	sys(`UPDATE vendas_config SET config = config || '{"retomar_ativo": true}'::jsonb WHERE tenant_id = $1`, tenant)
	sys(`UPDATE pedidos SET deleted_at = now() WHERE id = $1`, apagado)
	novaRodada(t, h)
	if res := rodaTempo(t, h, time.Now()); res.Retomada != 2 {
		t.Fatalf("esperava 2 orçamentos para retomar, veio %+v", res)
	}
	diaConcluido("rotina ligada")
	evs := eventosDe(t, h, tenant, "orcamento.parado")
	if len(evs) != 2 || !tem(t, evs, uuid.MustParse(parado)) || !tem(t, evs, uuid.MustParse(vence)) {
		t.Fatalf("eventos de orçamento parado: %+v", evs)
	}
	for _, e := range evs {
		if e.Agregado.String() == vence && e.Carga["motivo"] != "vencendo" {
			t.Errorf("motivo do que vence: %v", e.Carga)
		}
		if e.Agregado.String() == parado && e.Carga["motivo"] != "sem_resposta" {
			t.Errorf("motivo do parado: %v", e.Carga)
		}
	}
	// Idempotente: repetir a rotina no mesmo dia não duplica o evento.
	novaRodada(t, h)
	if res := rodaTempo(t, h, time.Now()); res.Retomada != 0 || len(eventosDe(t, h, tenant, "orcamento.parado")) != 2 {
		t.Fatalf("repetir a rotina duplicou: %+v", res)
	}

	// Sino: só o vendedor (quem criou) recebe, um aviso por orçamento.
	entregaTudo(t, h)
	av := notifs(t, c, "")
	n := 0
	for _, a := range av.Items {
		if a.Aviso == "orcamento_parado" {
			n++
			if !strings.HasPrefix(a.Titulo, "Retomar orçamento nº") || !strings.HasPrefix(a.Link, "/orcamentos/") {
				t.Errorf("aviso mal montado: %+v", a)
			}
		}
	}
	if n != 2 {
		t.Fatalf("esperava 2 avisos no sino, vieram %d: %+v", n, av.Items)
	}
	outro := usuarioComLojas(t, h, c, "Outro Vendedor", []string{"agenda.ver", "vendas.orcamentos.ver"}, []string{x.lojaA})
	for _, a := range notifs(t, outro, "").Items {
		if a.Aviso == "orcamento_parado" {
			t.Fatalf("o aviso é do vendedor do orçamento, não de todos: %+v", a)
		}
	}

	// Agenda: dois itens para o dono; nenhum para outro vendedor; a lista do MCP/API traz os mesmos.
	v := agendaDe(t, c, "de="+diaRelogio(0)+"&ate="+diaRelogio(0))
	if n, _, dia := v.tipo("orcamento_retomar"); n != 2 || dia != diaRelogio(0) {
		t.Fatalf("agenda do vendedor: %d itens %+v", n, v.Itens)
	}
	for _, it := range v.Itens {
		if it.Tipo == "orcamento_retomar" && (it.Camada != "retomadas" || !it.SomenteLeitura || !strings.HasPrefix(it.Link, "/orcamentos/")) {
			t.Errorf("item da retomada: %+v", it)
		}
	}
	vo := agendaDe(t, outro, "de="+diaRelogio(0)+"&ate="+diaRelogio(0))
	if n, _, _ := vo.tipo("orcamento_retomar"); n != 0 {
		t.Fatalf("outro vendedor não vê os meus: %+v", vo.Itens)
	}
	var lista orcRetomar
	r = c.do("GET", "/v1/orcamentos/retomar", nil)
	expect(t, r, 200)
	r.JSON(&lista)
	if len(lista.Itens) != 2 || !lista.tem(parado) || !lista.tem(vence) || lista.tem(recente) || lista.tem(longe) || lista.tem(cancelado) {
		t.Fatalf("lista de retomar: %+v", lista)
	}

	// Virou venda: sai da lista na hora.
	sys(`UPDATE pedidos SET etapa = 'venda', numero_venda = 9001 WHERE id = $1`, parado)
	r = c.do("GET", "/v1/orcamentos/retomar", nil)
	expect(t, r, 200)
	r.JSON(&lista)
	if len(lista.Itens) != 1 || !lista.tem(vence) {
		t.Fatalf("depois de virar venda: %+v", lista)
	}
	if n, _, _ := agendaDe(t, c, "de="+diaRelogio(0)+"&ate="+diaRelogio(0)).tipo("orcamento_retomar"); n != 1 {
		t.Fatalf("a agenda também tira o que virou venda: %d", n)
	}
}
