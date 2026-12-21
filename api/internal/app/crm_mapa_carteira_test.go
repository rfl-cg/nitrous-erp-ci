package app_test

import (
	"context"
	"testing"

	"nitrous/api/internal/rotas"
)

// CRM-G06: mapa da carteira (situação, curva ABC, prospecções, buracos de cobertura, rota de amanhã) e agendamento em lote.

func (c cenarioRotas) prospeccaoAberta(t *testing.T, h *harness, nome, bairro string, p rotas.Ponto) {
	t.Helper()
	_, err := h.db.Sys.Exec(context.Background(), `INSERT INTO prospeccoes (id, tenant_id, loja_id, nome, porte, bairro, lat, lng, foto, vendedor_id)
		SELECT gen_random_uuid(), tenant_id, id, $2, 'M', $3, $4, $5, '\x010203'::bytea, $6 FROM lojas WHERE id = $1`, c.x.lojaA, nome, bairro, p.Lat, p.Lng, c.vendID)
	if err != nil {
		t.Fatal(err)
	}
}

type mapaResp struct {
	Hoje, Amanha string
	Clientes     []map[string]any
	Prospeccoes  []map[string]any
	Buracos      []map[string]any
	Totais       map[string]any
	Cidades      []string
	Bairros      []string
}

func mapaDe(t *testing.T, cl *client, query string) mapaResp {
	t.Helper()
	r := cl.do("GET", "/v1/crm-campo/mapa-carteira"+query, nil)
	expect(t, r, 200)
	var m mapaResp
	r.JSON(&m)
	return m
}

func TestCRMMapaDaCarteira(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM Mapa")
	it := c.produtos(t, "Leite Mapa")
	for i, cli := range c.clientes {
		c.ancora(t, cli, aoNorte(pontoBase, float64(500*(i+1))))
	}
	// 0: comprou hoje (positivado, curva A); 1: comprou há 70 dias (em risco); 2: nunca comprou (sem compra)
	c.vendaCampo(t, h, c.clientes[0], c.vendID, 901, 0, "1000.00", it[0])
	c.vendaCampo(t, h, c.clientes[1], c.vendID, 902, 70, "100.00", it[0])
	c.prospeccaoAberta(t, h, "Mercadinho Novo", "Pituba", aoNorte(pontoBase, 5000))
	c.prospeccaoAberta(t, h, "Bar do Centro", "Centro", aoNorte(pontoBase, 700))

	m := mapaDe(t, c.ger, "")
	if len(m.Clientes) != 3 || m.Totais["positivados"] != float64(1) || m.Totais["em_risco"] != float64(1) || m.Totais["sem_compra"] != float64(1) || m.Totais["sem_ponto"] != float64(0) {
		t.Fatalf("totais: %+v", m)
	}
	por := map[string]map[string]any{}
	for _, x := range m.Clientes {
		por[x["id"].(string)] = x
	}
	if por[c.clientes[0]]["situacao"] != "positivado" || por[c.clientes[0]]["curva"] != "A" || por[c.clientes[1]]["situacao"] != "em_risco" || por[c.clientes[1]]["curva"] != "C" || por[c.clientes[2]]["situacao"] != "sem_compra" || por[c.clientes[2]]["curva"] != "" {
		t.Fatalf("clientes: %v", por)
	}
	if por[c.clientes[1]]["dias_sem_compra"] != float64(70) || por[c.clientes[0]]["lat"] == nil {
		t.Fatalf("dias e ponto: %v", por[c.clientes[1]])
	}
	// prospecções abertas e o buraco: Pituba tem prospecção e nenhum cliente; Centro tem os dois
	if len(m.Prospeccoes) != 2 || len(m.Buracos) != 1 || m.Buracos[0]["bairro"] != "Pituba" || m.Buracos[0]["prospeccoes"] != float64(1) {
		t.Fatalf("prospecções e buracos: %+v", m)
	}
	if len(m.Cidades) != 1 || m.Cidades[0] != "Salvador" || len(m.Bairros) != 1 {
		t.Fatalf("filtros de região: %v %v", m.Cidades, m.Bairros)
	}

	// filtros: curva, situação, região
	if x := mapaDe(t, c.ger, "?curva=A"); len(x.Clientes) != 1 || x.Clientes[0]["id"] != c.clientes[0] {
		t.Fatalf("curva A: %+v", x.Clientes)
	}
	if x := mapaDe(t, c.ger, "?situacao=em_risco"); len(x.Clientes) != 1 || x.Clientes[0]["id"] != c.clientes[1] || x.Totais["positivados"] != float64(1) {
		t.Fatalf("situação: %+v", x)
	}
	if x := mapaDe(t, c.ger, "?bairro=pituba"); len(x.Clientes) != 0 || len(x.Prospeccoes) != 1 || len(x.Buracos) != 1 {
		t.Fatalf("bairro: %+v", x)
	}
	if x := mapaDe(t, c.ger, "?cidade=Feira"); len(x.Clientes) != 0 {
		t.Fatalf("cidade: %+v", x)
	}
	// o limite de dias muda a situação: sem compra há 60 dias+ vira «sem compra» só até o corte de risco (60)
	if x := mapaDe(t, c.ger, "?vendedor_id="+c.vendID); len(x.Clientes) != 3 {
		t.Fatalf("vendedor: %+v", x)
	}
	if x := mapaDe(t, c.ger, "?vendedor_id="+"00000000-0000-0000-0000-000000000001"); len(x.Clientes) != 0 || len(x.Buracos) != 0 {
		t.Fatalf("outro vendedor: %+v", x)
	}
	expect(t, c.ger.do("GET", "/v1/crm-campo/mapa-carteira?curva=Z", nil), 422)

	// cliente sem ponto no mapa: não vira pino, entra na contagem
	n := c.x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Sem Ponto Mapa", "vendedor_id": c.vendID})
	expect(t, n, 201)
	if x := mapaDe(t, c.ger, ""); len(x.Clientes) != 3 || x.Totais["sem_ponto"] != float64(1) {
		t.Fatalf("sem ponto: %+v", x.Totais)
	}

	// rota de amanhã
	amanha := c.dias(1)
	c.montar(t, amanha, c.clientes[2])
	if x := mapaDe(t, c.ger, "?rota_amanha=true"); x.Amanha != amanha || len(x.Clientes) != 1 || x.Clientes[0]["id"] != c.clientes[2] || x.Clientes[0]["na_rota_amanha"] != true {
		t.Fatalf("rota de amanhã: %+v", x)
	}

	// permissões: o vendedor vê a própria carteira; não escolhe a de outro; sem permissão de rotas, nada
	if x := mapaDe(t, c.vend, ""); len(x.Clientes) != 3 {
		t.Fatalf("vendedor vê a própria carteira: %+v", x.Clientes)
	}
	outro, _ := funcionarioComAcesso(t, h, c.x.admin, "Outro Mapa", []string{"rotas.visitar"}, []string{c.x.lojaA})
	expect(t, outro.do("GET", "/v1/crm-campo/mapa-carteira?vendedor_id="+c.vendID, nil), 403)
	if x := mapaDe(t, outro, ""); len(x.Clientes) != 0 || len(x.Buracos) != 0 {
		t.Fatalf("a carteira do outro está vazia: %+v", x)
	}
	expect(t, c.x.soA.do("GET", "/v1/crm-campo/mapa-carteira", nil), 403)
	// usuário restrito à loja B: a prospecção é da loja A, então ele não a vê nem vê buraco (os clientes são da empresa)
	soB, _ := funcionarioComAcesso(t, h, c.x.admin, "Gestor Loja B Mapa", []string{"rotas.ver"}, []string{c.x.lojaB})
	if x := mapaDe(t, soB, ""); len(x.Prospeccoes) != 0 || len(x.Buracos) != 0 || len(x.Clientes) != 3 {
		t.Fatalf("restrito à loja B: %+v", x)
	}
	// bairro sem acento, caixa nem espaços nas pontas vale como o mesmo: «  pituba » acha «Pituba»; um cliente em «Pitúba» tapa o buraco
	if x := mapaDe(t, c.ger, "?bairro=%20PITUBA%20"); len(x.Prospeccoes) != 1 {
		t.Fatalf("bairro normalizado: %+v", x)
	}
	n2 := c.x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente Pitúba Mapa", "vendedor_id": c.vendID,
		"enderecos": []map[string]any{{"principal": true, "logradouro": "Rua P", "numero": "1", "bairro": "Pitúba", "cidade": "Salvador", "uf": "BA"}}})
	expect(t, n2, 201)
	if x := mapaDe(t, c.ger, ""); len(x.Buracos) != 0 || x.Totais["sem_ponto"] != float64(2) {
		t.Fatalf("buraco coberto por «Pitúba»: %+v", x)
	}
	// cliente sem vendedor: contado, fora do mapa
	n3 := c.x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Sem Vendedor Mapa"})
	expect(t, n3, 201)
	if x := mapaDe(t, c.ger, ""); x.Totais["sem_vendedor"] != float64(1) || len(x.Clientes) != 3 {
		t.Fatalf("sem vendedor: %+v", x.Totais)
	}
	// outra empresa não enxerga nada daqui
	b := novoCenarioRotas(t, h, "CRM Mapa B")
	// (os 3 clientes da B não têm ponto: contam em «sem_ponto» e não aparecem; nenhum ponto da A pode vazar)
	if x := mapaDe(t, b.ger, ""); len(x.Clientes) != 0 || len(x.Prospeccoes) != 0 || x.Totais["sem_ponto"] != float64(3) {
		t.Fatalf("isolamento: %+v", x)
	}
}

func TestCRMMapaAgendarEmLote(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "CRM Mapa Agenda")
	for i, cli := range c.clientes {
		c.ancora(t, cli, aoNorte(pontoBase, float64(500*(i+1))))
	}
	dia := c.dias(1)
	r := c.ger.do("POST", "/v1/crm-campo/mapa-carteira/agendar", map[string]any{"data": dia, "cliente_ids": []string{c.clientes[0], c.clientes[1]}})
	expect(t, r, 200)
	if r.M()["agendados"] != float64(2) || len(r.M()["ja_na_rota"].([]any)) != 0 {
		t.Fatalf("agendar: %s", r.Body)
	}
	rot := roteiroDe(t, c.ger, "?vendedor_id="+c.vendID+"&semana="+dia)
	if l := clientesDoDia(diaDoRoteiro(t, rot, dia)); len(l) != 2 {
		t.Fatalf("a rota de amanhã: %v", l)
	}
	// de novo: ninguém repete; o terceiro entra
	r = c.vend.do("POST", "/v1/crm-campo/mapa-carteira/agendar", map[string]any{"data": dia, "cliente_ids": []string{c.clientes[1], c.clientes[2]}})
	expect(t, r, 200)
	if r.M()["agendados"] != float64(1) || len(r.M()["ja_na_rota"].([]any)) != 1 {
		t.Fatalf("repetido: %s", r.Body)
	}
	// data no passado, vazio, cliente de outra empresa, e quem só enxerga não agenda
	expect(t, c.ger.do("POST", "/v1/crm-campo/mapa-carteira/agendar", map[string]any{"data": c.dias(-1), "cliente_ids": []string{c.clientes[0]}}), 422)
	expect(t, c.ger.do("POST", "/v1/crm-campo/mapa-carteira/agendar", map[string]any{"data": dia, "cliente_ids": []string{}}), 422)
	expect(t, c.ger.do("POST", "/v1/crm-campo/mapa-carteira/agendar", map[string]any{"data": c.dias(400), "cliente_ids": []string{c.clientes[0]}}), 422)
	b := novoCenarioRotas(t, h, "CRM Mapa Agenda B")
	expect(t, c.ger.do("POST", "/v1/crm-campo/mapa-carteira/agendar", map[string]any{"data": dia, "cliente_ids": []string{b.clientes[0]}}), 422)
	expect(t, c.soVer.do("POST", "/v1/crm-campo/mapa-carteira/agendar", map[string]any{"data": dia, "cliente_ids": []string{c.clientes[0]}}), 403)
	// o vendedor não agenda cliente da carteira de outro
	outro, outroID := funcionarioComAcesso(t, h, c.x.admin, "Outro Agenda Mapa", []string{"rotas.visitar"}, []string{c.x.lojaA})
	_ = outroID
	expect(t, outro.do("POST", "/v1/crm-campo/mapa-carteira/agendar", map[string]any{"data": c.dias(2), "cliente_ids": []string{c.clientes[0]}}), 403)
}
