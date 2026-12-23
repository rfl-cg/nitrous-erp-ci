package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// PERM-16b: achados da revisão independente do crédito pré-autorizado.

// linhaRevisao é uma linha de arroz (R$ 15,60): desconto em % ou em reais (centavos).
type linhaRevisao struct {
	qtd, pct, reais int
}

func (l linhaRevisao) item(arroz string) map[string]any {
	m := map[string]any{"item_id": arroz, "quantidade": itoaCentavos(l.qtd * 100)}
	switch {
	case l.pct > 0:
		m["desconto"], m["desconto_tipo"] = itoaCentavos(l.pct*100), "percentual"
	case l.reais > 0:
		m["desconto"], m["desconto_tipo"] = itoaCentavos(l.reais), "valor"
	}
	return m
}

// excesso é o que a linha passa dos 5% livres por item, em centavos, arredondado para cima.
func (l linhaRevisao) excesso() int {
	cheio := l.qtd * 1560
	desc := cheio * l.pct // em centésimos de centavo
	if l.reais > 0 {
		desc = l.reais * 100
	}
	if d := desc - cheio*5; d > 0 {
		return (d + 99) / 100
	}
	return 0
}

func itoaCentavos(v int) string { return fmt.Sprintf("%d.%02d", v/100, v%100) }

// situacaoEditavel cria uma situação de venda que não mexe em estoque nem financeiro: a venda continua editável.
func (x cenarioCredito) situacaoEditavel() string {
	x.t.Helper()
	r := x.k.dono.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Em separação", "cor": "azul", "permite_edicao": true})
	expect(x.t, r, 201)
	return r.M()["id"].(string)
}

func (x cenarioCredito) venda(sit string, linhas []linhaRevisao, extra map[string]any) map[string]any {
	m := x.pedido("1", "", map[string]any{"situacao_id": sit})
	itens := []map[string]any{}
	for _, l := range linhas {
		itens = append(itens, l.item(x.k.x.arroz))
	}
	m["itens"] = itens
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func (x cenarioCredito) usadoNo(pedido string) int {
	x.t.Helper()
	return contar8(x.t, x.h, `SELECT coalesce(sum(valor) * 100, 0)::int FROM credito_preautorizado_usos WHERE pedido_id = $1 AND ativo`, pedido)
}

// Achado 1: em qualquer sequência de edições (quantidade, desconto, itens) a reserva é o excesso do estado final, nunca além do crédito.
func TestCreditoRevisaoReservaSegueAEdicao(t *testing.T) {
	h := setup(t)
	x := montarCredito(t, h, "Credito Edicao")
	x.ligar()
	expect(t, x.conceder(x.k.dono, "20", nil), 201)
	sit := x.situacaoEditavel()
	vc := x.vendedor
	um := func(qtd, pct, reais int) []linhaRevisao { return []linhaRevisao{{qtd, pct, reais}} }

	r := vc.do("POST", "/v1/vendas", x.venda(sit, um(5, 12, 0), nil))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	reservado := um(5, 12, 0)[0].excesso()
	if x.usadoNo(id) != reservado {
		t.Fatalf("criação: %d, esperava %d", x.usadoNo(id), reservado)
	}
	passos := []struct {
		nome   string
		linhas []linhaRevisao
	}{
		{"mais quantidade", um(10, 12, 0)},
		{"menos quantidade", um(4, 12, 0)},
		{"desconto em reais", um(10, 0, 1872)},
		{"menos quantidade com o mesmo desconto em reais", um(7, 0, 1872)},
		{"desconto todo num item só", []linhaRevisao{{5, 0, 0}, {7, 0, 1872}}},
		{"menos desconto", um(3, 8, 0)},
		{"além do crédito pela quantidade", um(20, 12, 0)},
		{"além do crédito pelo desconto", um(10, 0, 3100)},
		{"volta a caber", um(10, 0, 2500)},
		{"dentro do limite", um(2, 3, 0)},
		{"acima de novo", um(5, 12, 0)},
		{"dividido em dois itens", []linhaRevisao{{5, 12, 0}, {5, 12, 0}}},
	}
	for _, p := range passos {
		precisa := 0
		for _, l := range p.linhas {
			precisa += l.excesso()
		}
		r := vc.do("PUT", "/v1/vendas/"+id, x.venda(sit, p.linhas, nil))
		if precisa > 2000 {
			if r.Status != 422 {
				t.Errorf("%s: passa do crédito (%d) e respondeu %d", p.nome, precisa, r.Status)
			}
		} else {
			if r.Status != 200 {
				t.Errorf("%s: %d %s", p.nome, r.Status, r.Body)
				continue
			}
			reservado = precisa
		}
		if got := x.usadoNo(id); got != reservado {
			t.Errorf("%s: reservado %d, esperava %d", p.nome, got, reservado)
		}
	}

	// o código de gerente não gasta crédito novo; depois, mexer sem piorar não pede o código de novo, e piorar pede
	grande := um(20, 12, 0)
	antes := x.usadoNo(id)
	expect(t, vc.do("PUT", "/v1/vendas/"+id, x.venda(sit, grande, map[string]any{"codigo_gerente": "7070"})), 200)
	if x.usadoNo(id) != antes {
		t.Errorf("código de gerente gastou crédito: %d → %d", antes, x.usadoNo(id))
	}
	expect(t, vc.do("PUT", "/v1/vendas/"+id, x.venda(sit, grande, map[string]any{"observacoes": "só a observação"})), 200)
	if x.usadoNo(id) != antes {
		t.Errorf("observação mudou a reserva: %d → %d", antes, x.usadoNo(id))
	}
	expect(t, vc.do("PUT", "/v1/vendas/"+id, x.venda(sit, um(22, 12, 0), nil)), 422)

	// edições simultâneas: a mesma venda termina com o excesso do estado gravado; vendas diferentes não passam do saldo
	expect(t, vc.do("PUT", "/v1/vendas/"+id, x.venda(sit, um(2, 3, 0), nil)), 200)
	feitos := make(chan struct{})
	for _, q := range []int{3, 5, 7, 9} {
		go func() {
			vc.do("PUT", "/v1/vendas/"+id, x.venda(sit, um(q, 12, 0), nil))
			feitos <- struct{}{}
		}()
	}
	for range 4 {
		<-feitos
	}
	final := contar8(t, h, `SELECT quantidade::int FROM pedido_itens WHERE pedido_id = $1`, id)
	if got, quer := x.usadoNo(id), um(final, 12, 0)[0].excesso(); got != quer {
		t.Errorf("edições simultâneas: quantidade %d, reservado %d, esperava %d", final, got, quer)
	}
	expect(t, vc.do("PUT", "/v1/vendas/"+id, x.venda(sit, um(2, 3, 0), nil)), 200)
	ids := []string{}
	for range 6 {
		r := vc.do("POST", "/v1/vendas", x.venda(sit, um(5, 5, 0), nil))
		expect(t, r, 201)
		ids = append(ids, r.M()["id"].(string))
	}
	status := make(chan int, len(ids))
	for _, v := range ids {
		go func() { status <- vc.do("PUT", "/v1/vendas/"+v, x.venda(sit, um(5, 12, 0), nil)).Status }()
	}
	passaram := 0
	for range ids {
		if <-status == 200 {
			passaram++
		}
	}
	if passaram != 3 || x.usado() != 3*546 {
		t.Errorf("seis vendas ao mesmo tempo: passaram %d, usado %d", passaram, x.usado())
	}
}

// Achado 1 (a): no teto mensal, cada edição precisa caber por inteiro no crédito, não só o que aumentou.
func TestCreditoRevisaoTetoMensal(t *testing.T) {
	h := setup(t)
	x := montarCredito(t, h, "Credito Mensal")
	x.ligar()
	x.limites(linha8("vendas.desconto_item_pct", "valor", "100", ""), linha8("vendas.desconto_mensal_valor", "valor", "10", "1000"))
	expect(t, x.conceder(x.k.dono, "100", nil), 201)
	sit := x.situacaoEditavel()
	vc := x.vendedor
	venda := func(desconto string) map[string]any {
		return x.venda(sit, []linhaRevisao{{10, 0, 0}}, map[string]any{"desconto": desconto, "desconto_tipo": "valor"})
	}
	expect(t, vc.do("POST", "/v1/vendas", venda("10")), 201) // gasta o livre do mês
	r := vc.do("POST", "/v1/vendas", venda("50"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	for _, p := range []struct {
		desconto string
		status   int
		reserva  int
	}{{"50", 200, 5000}, {"70", 200, 7000}, {"110", 422, 7000}, {"95", 200, 9500}, {"130", 422, 9500}, {"5", 200, 500}} {
		r := vc.do("PUT", "/v1/vendas/"+id, venda(p.desconto))
		if r.Status != p.status {
			t.Errorf("desconto %s: %d, esperava %d: %s", p.desconto, r.Status, p.status, r.Body)
		}
		if got := x.usadoNo(id); got != p.reserva {
			t.Errorf("desconto %s: reservado %d, esperava %d", p.desconto, got, p.reserva)
		}
	}
}

// supervisora cria quem aprova só numa loja, com máximo de R$ 20 e 8% livres por item.
func (x cenarioCredito) supervisora() (c *client, grupo, funcionario string) {
	x.t.Helper()
	dono := x.k.dono
	g := dono.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Supervisão", "permissoes": []string{"alcada.ver", "alcada.aprovar", "vendas.vendas.ver"}})
	expect(x.t, g, 201)
	grupo = g.M()["id"].(string)
	f := dono.do("POST", "/v1/funcionarios", map[string]any{"nome": "Sara Supervisora", "email": "sara@rev-" + grupo[24:] + ".nitrous.test", "lojas": []string{x.k.loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": grupo, "senha": "supervisora-123"}})
	expect(x.t, f, 201)
	c = login(x.t, x.h, "sara@rev-"+grupo[24:]+".nitrous.test", "supervisora-123")
	x.alcada(grupo, "20")
	return c, grupo, f.M()["id"].(string)
}

func (x cenarioCredito) alcada(grupo, maximo string) {
	x.t.Helper()
	expect(x.t, limites8(x.k.dono, "grupo", grupo, linha8("alcada.aprovacao_valor_max", "valor", maximo, ""), linha8("vendas.desconto_item_pct", "valor", "8", "20")), 200)
}

// Achado 2: na hora de usar, quem concedeu precisa continuar aprovando e o máximo dele cobrir o crédito.
func TestCreditoRevisaoQuemConcedeuPerdeuAAlcada(t *testing.T) {
	h := setup(t)
	x := montarCredito(t, h, "Credito Alcada")
	x.ligar()
	dono, vc := x.k.dono, x.vendedor
	sara, grupo, _ := x.supervisora()
	expect(t, x.conceder(sara, "15", nil), 201)
	venda := func() resp { return vc.do("POST", "/v1/vendas", x.pedido("1", "8", nil)) }
	expect(t, venda(), 201)
	o := x.doCampo("1", "8")
	oid := o.M()["id"].(string)
	if x.usadoNo(oid) == 0 {
		t.Fatalf("o orçamento do campo não reservou: %s", o.Body)
	}

	suspenso := func(caso string) {
		t.Helper()
		usado := x.usado()
		r := venda()
		if r.Status != 422 || !strings.Contains(string(r.Body), "quem concedeu") {
			t.Errorf("%s: venda %d sem o motivo: %s", caso, r.Status, r.Body)
		}
		if x.usado() != usado {
			t.Errorf("%s: gastou crédito suspenso", caso)
		}
		for _, rota := range []string{"/v1/campo/regras", "/v1/eu/limites"} {
			if r := vc.do("GET", rota, nil); !strings.Contains(string(r.Body), `"impedimento"`) || !strings.Contains(string(r.Body), `"disponivel":"0.00"`) {
				t.Errorf("%s: %s não diz o motivo ao vendedor: %s", caso, rota, r.Body)
			}
		}
		if r := dono.do("GET", "/v1/creditos-preautorizados", nil); !strings.Contains(string(r.Body), `"situacao":"suspenso"`) || !strings.Contains(string(r.Body), `"impedimento"`) {
			t.Errorf("%s: a lista não mostra o crédito suspenso: %s", caso, r.Body)
		}
		conv := vc.do("POST", "/v1/orcamentos/"+oid+"/gerar-venda", map[string]any{})
		if conv.Status != 422 {
			t.Errorf("%s: o orçamento virou venda sem aprovação: %d %s", caso, conv.Status, conv.Body)
		}
	}
	x.alcada(grupo, "10") // o máximo caiu abaixo do crédito
	suspenso("máximo menor")
	x.alcada(grupo, "20")
	expect(t, venda(), 201)
	expect(t, dono.do("PUT", "/v1/grupos-acesso/"+grupo, map[string]any{"nome": "Supervisão", "permissoes": []string{"alcada.ver", "vendas.vendas.ver"}}), 200)
	suspenso("sem a permissão de aprovar")
}

// Achado 3: a lista de vendedores e a concessão seguem as lojas de quem concede (e o vendedor precisa atender a loja escolhida).
func TestCreditoRevisaoEscopoDeLoja(t *testing.T) {
	h := setup(t)
	x := montarCredito(t, h, "Credito Lojas")
	x.ligar()
	dono := x.k.dono
	sara, _, _ := x.supervisora()
	g := dono.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Vende filial", "permissoes": []string{"vendas.orcamentos.ver"}})
	expect(t, g, 201)
	f := dono.do("POST", "/v1/funcionarios", map[string]any{"nome": "Fabio Filial", "email": "fabio@credito-lojas.nitrous.test", "lojas": []string{x.k.filial},
		"acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "vendedor-123"}})
	expect(t, f, 201)
	lista := sara.do("GET", "/v1/creditos-preautorizados/config", nil)
	expect(t, lista, 200)
	if strings.Contains(string(lista.Body), "Fabio Filial") || !strings.Contains(string(lista.Body), "Vera Nove") {
		t.Errorf("lista de quem tem uma loja: %s", lista.Body)
	}
	if r := dono.do("GET", "/v1/creditos-preautorizados/config", nil); !strings.Contains(string(r.Body), "Fabio Filial") {
		t.Errorf("quem tem todas as lojas vê todos: %s", r.Body)
	}
	pede := func(c *client, extra map[string]any) resp {
		m := map[string]any{"funcionario_id": f.M()["id"], "valor": "5"}
		for k, v := range extra {
			m[k] = v
		}
		return c.do("POST", "/v1/creditos-preautorizados", m)
	}
	for nome, r := range map[string]resp{"sem loja comum": pede(sara, nil), "loja que o vendedor não atende": pede(dono, map[string]any{"loja_id": x.k.loja})} {
		if r.Status != 422 {
			t.Errorf("%s: %d %s", nome, r.Status, r.Body)
		}
	}
	expect(t, pede(dono, map[string]any{"loja_id": x.k.filial}), 201)
}

// Achado 4: funcionario_id inválido é 422 (HTTP e MCP), nunca «todos».
func TestCreditoRevisaoFiltroInvalido(t *testing.T) {
	h := setup(t)
	x := montarCredito(t, h, "Credito Filtro")
	x.ligar()
	expect(t, x.conceder(x.k.dono, "10", nil), 201)
	expect(t, x.k.dono.do("GET", "/v1/creditos-preautorizados?funcionario_id=vera", nil), 422)
	got, err := chamarMCP(h.sessaoMCP(t, x.k.dono), "listar_creditos_preautorizados", map[string]any{"funcionario_id": "vera"})
	if b, _ := json.Marshal(got); err == nil {
		t.Errorf("a ferramenta aceitou o filtro inválido: %s", b)
	}
}

// Achados 5 e 6: orçamento com crédito que morreu volta a ser salvo se o desconto não cresce (vender pede aprovação), e quem converte dentro do
// próprio limite não recebe o aviso de crédito vencido.
func TestCreditoRevisaoOrcamentoComCreditoMorto(t *testing.T) {
	h := setup(t)
	x := montarCredito(t, h, "Credito Morto")
	x.ligar()
	dono, vc := x.k.dono, x.vendedor
	gv := ""
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT grupo_id::text FROM users WHERE id = $1`, x.vendedorID).Scan(&gv); err != nil {
		t.Fatal(err)
	}
	x.limites(linha8("vendas.desconto_item_pct", "valor", "100", ""))
	expect(t, limites8(dono, "grupo", gv, linha8("vendas.desconto_pedido_pct", "valor", "5", "30")), 200)
	corpo := func(pct, obs string) map[string]any {
		return x.pedido("5", "", map[string]any{"desconto": pct, "desconto_tipo": "percentual", "observacoes": obs})
	}
	for i, morre := range []string{"UPDATE creditos_preautorizados SET validade = validade - 2 WHERE tenant_id = $1", "UPDATE creditos_preautorizados SET revogado_em = now() WHERE tenant_id = $1 AND revogado_em IS NULL"} {
		expect(t, x.conceder(dono, "10", nil), 201)
		o := vc.do("POST", "/v1/orcamentos", corpo("10", ""))
		expect(t, o, 201)
		oid := o.M()["id"].(string)
		if x.usadoNo(oid) == 0 {
			t.Fatal("não reservou")
		}
		h.sysExec(t, morre, x.tenant)
		if r := vc.do("PUT", "/v1/orcamentos/"+oid, corpo("10", "mudou só a observação")); r.Status != 200 {
			t.Errorf("caso %d: regravar sem aumentar o desconto: %d %s", i, r.Status, r.Body)
		}
		expect(t, vc.do("PUT", "/v1/orcamentos/"+oid, corpo("11", "aumentou")), 422)
		conv := vc.do("POST", "/v1/orcamentos/"+oid+"/gerar-venda", map[string]any{})
		if conv.Status != 422 || !strings.Contains(string(conv.Body), "venceu ou foi revogado") {
			t.Errorf("caso %d: vender sem aprovação: %d %s", i, conv.Status, conv.Body)
		}
		if r := dono.do("POST", "/v1/orcamentos/"+oid+"/gerar-venda", map[string]any{}); r.Status != 200 {
			t.Errorf("caso %d: quem converte sem limite: %d %s", i, r.Status, r.Body)
		}
	}
}

// Achado 7: os créditos travam numa consulta só, na ordem do id. Segurando o primeiro, quem grava o pedido não pode estar segurando o segundo.
func TestCreditoRevisaoOrdemDaTrava(t *testing.T) {
	h := setup(t)
	x := montarCredito(t, h, "Credito Trava")
	x.ligar()
	ctx := context.Background()
	geral := x.conceder(x.k.dono, "20", nil)
	expect(t, geral, 201)
	doCliente := x.conceder(x.k.dono, "20", map[string]any{"cliente_id": x.k.x.cliente})
	expect(t, doCliente, 201)
	sit := x.situacaoEditavel()
	r := x.vendedor.do("POST", "/v1/vendas", x.venda(sit, []linhaRevisao{{5, 12, 0}}, nil))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if n := contar(t, h, `SELECT count(*) FROM credito_preautorizado_usos WHERE tenant_id=$1 AND credito_id=$2`, x.tenant, doCliente.M()["id"]); n != 1 {
		t.Fatal("a venda devia ter usado o crédito do cliente")
	}
	tx, err := h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT 1 FROM creditos_preautorizados WHERE id = $1 FOR UPDATE`, geral.M()["id"]); err != nil {
		t.Fatal(err)
	}
	gravou := make(chan resp, 1)
	go func() {
		gravou <- x.vendedor.do("PUT", "/v1/vendas/"+id, x.venda(sit, []linhaRevisao{{6, 12, 0}}, nil))
	}()
	esperando := false
	for range 200 {
		if contar(t, h, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock' AND query ILIKE '%creditos_preautorizados%'`) > 0 {
			esperando = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !esperando {
		t.Fatal("a gravação não esperou a trava do crédito")
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM creditos_preautorizados WHERE id = $1 FOR UPDATE NOWAIT`, doCliente.M()["id"]); err != nil {
		t.Errorf("a gravação segura o segundo crédito enquanto espera o primeiro (impasse possível): %v", err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	expect(t, <-gravou, 200)
}
