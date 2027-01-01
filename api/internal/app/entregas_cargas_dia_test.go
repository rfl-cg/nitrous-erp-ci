package app_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/entregas"
)

type sugestaoCargas struct {
	Total     int  `json:"total_vendas"`
	SemPonto  int  `json:"sem_ponto"`
	Truncado  bool `json:"truncado"`
	Elegiveis int  `json:"total_elegiveis"`
	Veiculos  int
	Cargas    []struct {
		VeiculoID    string `json:"veiculo_id"`
		VeiculoPlaca string `json:"veiculo_placa"`
		EntregadorID string `json:"entregador_id"`
		Regioes      []string
		Paradas      []struct {
			PedidoID string `json:"pedido_id"`
			Bairro   string
			Receber  bool
			TemPonto bool `json:"tem_ponto"`
		}
	}
}

// ENT-02: veículos, sugestão automática das cargas por região, ajuste (arrastar vendas entre cargas) e criação de todas de uma vez.
func TestEntregasCargasDoDia(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas Cargas Dia")
	hoje := diaRelativo(0)

	// sem veículo não há o que sugerir
	expect(t, k.c.do("GET", "/v1/entregas/sugerir-cargas?hoje_atrasados=true", nil), 422)

	// cadastro: placa válida e única, só quem edita as opções auxiliares cadastra
	expect(t, k.c.do("POST", "/v1/entregas/veiculos", map[string]any{"placa": "ABC12", "descricao": "curta"}), 422)
	expect(t, k.diego.do("POST", "/v1/entregas/veiculos", map[string]any{"placa": "ABC1D23"}), 403)
	expect(t, k.c.do("POST", "/v1/entregas/veiculos", map[string]any{"placa": "ABC1D23", "entregador_id": "00000000-0000-0000-0000-000000000001"}), 422)
	r := k.c.do("POST", "/v1/entregas/veiculos", map[string]any{"placa": "abc-1d23", "descricao": "Fiorino branca", "entregador_id": k.diegoFunc})
	expect(t, r, 201)
	v1 := r.M()["id"].(string)
	if r.M()["placa"] != "ABC1D23" || r.M()["entregador_nome"] != "Diego" || r.M()["ativo"] != true {
		t.Fatalf("veículo: %s", r.Body)
	}
	expect(t, k.c.do("POST", "/v1/entregas/veiculos", map[string]any{"placa": "ABC1D23"}), 409)
	r = k.c.do("POST", "/v1/entregas/veiculos", map[string]any{"placa": "XYZ9876", "descricao": "Moto"})
	expect(t, r, 201)
	v2 := r.M()["id"].(string)
	r = k.c.do("POST", "/v1/entregas/veiculos", map[string]any{"placa": "QWE1234", "ativo": false})
	expect(t, r, 201)
	vOff := r.M()["id"].(string)
	var lv struct{ Items []map[string]any }
	k.diego.do("GET", "/v1/entregas/veiculos", nil).JSON(&lv)
	if len(lv.Items) != 3 {
		t.Fatalf("lista de veículos: %v", lv.Items)
	}
	expect(t, k.c.do("PUT", "/v1/entregas/veiculos/"+v2, map[string]any{"placa": "XYZ9876", "descricao": "Moto 150", "entregador_id": k.diegoFunc}), 200)
	expect(t, k.c.do("PUT", "/v1/entregas/veiculos/"+v2, map[string]any{"placa": "XYZ9876", "descricao": "Moto 150"}), 200) // sem entregador padrão de novo

	// quatro vendas: duas na Barra, uma na Pituba, uma em Lauro de Freitas
	barra1 := k.vendaPara(t, k.clienteEm(t, "Ana", "Rua A", "Barra", "Salvador"), hoje)
	barra2 := k.vendaPara(t, k.clienteEm(t, "Bia", "Rua B", "Barra", "Salvador"), hoje)
	pituba := k.vendaPara(t, k.clienteEm(t, "Caio", "Rua C", "Pituba", "Salvador"), hoje)
	lauro := k.vendaPara(t, k.clienteEm(t, "Davi", "Rua D", "Centro", "Lauro de Freitas"), hoje)
	_ = k.vendaPara(t, k.clienteEm(t, "Eva", "Rua E", "Centro", "Salvador"), diaRelativo(3)) // fora do filtro

	sugerir := func(q string) sugestaoCargas {
		var s sugestaoCargas
		r := k.diego.do("GET", "/v1/entregas/sugerir-cargas?"+q, nil) // quem só vê as entregas também sugere
		expect(t, r, 200)
		r.JSON(&s)
		return s
	}
	s := sugerir("hoje_atrasados=true")
	if s.Total != 4 || s.Veiculos != 2 || len(s.Cargas) != 2 || s.SemPonto != 4 {
		t.Fatalf("sugestão: %+v", s)
	}
	// sem corte: truncado falso e o total real é o das vendas que entraram (ENT-09)
	if s.Truncado || s.Elegiveis != 4 {
		t.Fatalf("sem corte: %+v", s)
	}
	// teto reduzido para 3 (de 4 elegíveis): só 3 entram, truncado e o total real aparece
	restaura := entregas.TetoSugestaoParaTeste(3)
	corte := sugerir("hoje_atrasados=true")
	restaura()
	if !corte.Truncado || corte.Total != 3 || corte.Elegiveis != 4 {
		t.Fatalf("com corte: %+v", corte)
	}
	// a Barra nunca é partida e a carga 1 vai no veículo de placa menor (ABC1D23), com o entregador padrão
	onde := map[string]int{}
	for i, c := range s.Cargas {
		for _, p := range c.Paradas {
			onde[p.PedidoID] = i
		}
		if len(c.Paradas) > 0 && !c.Paradas[0].Receber {
			t.Fatalf("receber sugerido: %+v", c.Paradas[0])
		}
	}
	if onde[barra1] != onde[barra2] || len(onde) != 4 || s.Cargas[0].VeiculoPlaca != "ABC1D23" || s.Cargas[0].EntregadorID != k.diegoFunc || s.Cargas[1].VeiculoPlaca != "XYZ9876" {
		t.Fatalf("regiões: %v %+v", onde, s.Cargas)
	}
	// determinístico, e só os veículos escolhidos entram (inativo recusado)
	if s2 := sugerir("hoje_atrasados=true"); s2.Cargas[0].Paradas[0].PedidoID != s.Cargas[0].Paradas[0].PedidoID || len(s2.Cargas) != 2 {
		t.Fatal("a sugestão mudou entre duas chamadas")
	}
	if um := sugerir("hoje_atrasados=true&veiculo_ids=" + v1); len(um.Cargas) != 1 || len(um.Cargas[0].Paradas) != 4 {
		t.Fatalf("um veículo: %+v", um)
	}
	expect(t, k.c.do("GET", "/v1/entregas/sugerir-cargas?veiculo_ids="+vOff, nil), 422)
	// o ponto guardado do cliente passa a contar
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO cliente_ancoras (tenant_id, pessoa_id, lat, lng, origem) SELECT tenant_id, cliente_id, -12.97, -38.5, 'manual' FROM pedidos WHERE id = $1`, pituba); err != nil {
		t.Fatal(err)
	}
	if c := sugerir("hoje_atrasados=true"); c.SemPonto != 3 {
		t.Fatalf("sem ponto: %+v", c)
	}

	// ajuste feito arrastando: a venda de Lauro de Freitas passa para a carga da Barra (que já tem o entregador padrão)
	corpo := func(a, b []string) map[string]any {
		par := func(ids []string) []map[string]any {
			var o []map[string]any
			for _, id := range ids {
				o = append(o, map[string]any{"pedido_id": id, "receber": true})
			}
			return o
		}
		return map[string]any{"cargas": []map[string]any{
			{"veiculo_id": v1, "paradas": par(a)},
			{"veiculo_id": v2, "entregador_id": k.diegoFunc, "observacao": "tarde", "paradas": par(b)},
		}}
	}
	// permissão: só ver e editar não monta
	expect(t, k.diego.do("POST", "/v1/entregas/cargas-do-dia", corpo([]string{barra1}, []string{pituba})), 403)
	// tudo ou nada: venda repetida em duas cargas, ou fora do filtro, não cria carga nenhuma
	expect(t, k.c.do("POST", "/v1/entregas/cargas-do-dia", corpo([]string{barra1, lauro}, []string{lauro})), 422)
	expect(t, k.c.do("POST", "/v1/entregas/cargas-do-dia", corpo([]string{barra1}, []string{"00000000-0000-0000-0000-000000000009"})), 422)
	expect(t, k.c.do("POST", "/v1/entregas/cargas-do-dia", map[string]any{"cargas": []map[string]any{{"veiculo_id": v1, "paradas": []map[string]any{{"pedido_id": barra1}}}, {"paradas": []map[string]any{{"pedido_id": barra2}}}}}), 422) // sem entregador
	var pg struct{ Total int }
	k.c.do("GET", "/v1/entregas", nil).JSON(&pg)
	if pg.Total != 0 {
		t.Fatalf("carga criada apesar do erro: %d", pg.Total)
	}
	// veículo 1 sem entregador informado usa o padrão dele
	r = k.c.do("POST", "/v1/entregas/cargas-do-dia", corpo([]string{barra1, barra2, lauro}, []string{pituba}))
	expect(t, r, 201)
	var criadas struct{ Cargas []map[string]any }
	r.JSON(&criadas)
	if len(criadas.Cargas) != 2 {
		t.Fatalf("cargas: %s", r.Body)
	}
	c1 := criadas.Cargas[0]
	ps := c1["paradas"].([]any)
	if c1["veiculo_placa"] != "ABC1D23" || c1["veiculo_id"] != v1 || c1["entregador_nome"] != "Diego" || len(ps) != 3 || ps[2].(map[string]any)["pedido_id"] != lauro || ps[0].(map[string]any)["pedido_id"] != barra1 {
		t.Fatalf("carga 1: %v", c1)
	}
	// o que foi ajustado ficou gravado
	var ler map[string]any
	k.c.do("GET", "/v1/entregas/"+c1["id"].(string), nil).JSON(&ler)
	if ler["veiculo_placa"] != "ABC1D23" || len(ler["paradas"].([]any)) != 3 {
		t.Fatalf("carga lida: %v", ler)
	}
	c2 := criadas.Cargas[1]
	if c2["veiculo_placa"] != "XYZ9876" || c2["observacao"] != "tarde" || len(c2["paradas"].([]any)) != 1 || c2["a_receber"] != "15.60" {
		t.Fatalf("carga 2: %v", c2)
	}
	// as vendas saíram da lista de elegíveis
	if s := sugerir("hoje_atrasados=true"); s.Total != 0 || len(s.Cargas) != 0 {
		t.Fatalf("vendas ainda elegíveis: %+v", s)
	}
	// veículo removido: some da lista, a carga guarda a placa
	expect(t, k.diego.do("DELETE", "/v1/entregas/veiculos/"+v1, nil), 403)
	expect(t, k.c.do("DELETE", "/v1/entregas/veiculos/"+v1, nil), 204)
	expect(t, k.c.do("DELETE", "/v1/entregas/veiculos/"+v1, nil), 404)
	k.c.do("GET", "/v1/entregas/"+c1["id"].(string), nil).JSON(&ler)
	if ler["veiculo_placa"] != "ABC1D23" {
		t.Fatalf("placa da carga: %v", ler["veiculo_placa"])
	}
}

// Duas montagens simultâneas com a mesma venda: só uma cria a carga, a outra é recusada (a venda trava até o fim da transação).
func TestEntregasCargasDoDiaConcorrente(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas Cargas Concorrente")
	r := k.c.do("POST", "/v1/entregas/veiculos", map[string]any{"placa": "ABC1D23", "entregador_id": k.diegoFunc})
	expect(t, r, 201)
	v := k.vendaPara(t, k.clienteEm(t, "Ana", "Rua A", "Barra", "Salvador"), diaRelativo(0))
	corpo := map[string]any{"cargas": []map[string]any{{"paradas": []map[string]any{{"pedido_id": v}}, "entregador_id": k.diegoFunc}}}
	const n = 4
	status := make([]int, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			status[i] = k.c.do("POST", "/v1/entregas/cargas-do-dia", corpo).Status
		}(i)
	}
	wg.Wait()
	ok := 0
	for _, s := range status {
		if s == 201 {
			ok++
		} else if s != 422 && s != 409 {
			t.Fatalf("status inesperado: %v", status)
		}
	}
	var pg struct{ Total int }
	k.c.do("GET", "/v1/entregas", nil).JSON(&pg)
	if ok != 1 || pg.Total != 1 {
		t.Fatalf("esperava uma única carga: status %v, cargas %d", status, pg.Total)
	}
	// o erro de uma carga do lote aponta a carga: cargas[1].paradas[0].pedido_id
	v2 := k.vendaPara(t, k.clienteEm(t, "Bia", "Rua B", "Barra", "Salvador"), diaRelativo(0))
	r = k.c.do("POST", "/v1/entregas/cargas-do-dia", map[string]any{"cargas": []map[string]any{
		{"paradas": []map[string]any{{"pedido_id": v2}}, "entregador_id": k.diegoFunc},
		{"paradas": []map[string]any{{"pedido_id": v}}, "entregador_id": k.diegoFunc}}})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "cargas[1].paradas[0].pedido_id") {
		t.Fatalf("o erro deveria apontar a carga 2: %s", r.Body)
	}
}

func TestIsolamentoEntregaVeiculos(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Veiculos Isola A")
	b, _ := h.empresa("Veiculos Isola B")
	r := k.c.do("POST", "/v1/entregas/veiculos", map[string]any{"placa": "ABC1D23", "entregador_id": k.diegoFunc})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	var lv struct{ Items []map[string]any }
	b.do("GET", "/v1/entregas/veiculos", nil).JSON(&lv)
	if len(lv.Items) != 0 {
		t.Fatal("B viu veículos da A")
	}
	expect(t, b.do("PUT", "/v1/entregas/veiculos/"+id, map[string]any{"placa": "ABC1D23"}), 404)
	expect(t, b.do("DELETE", "/v1/entregas/veiculos/"+id, nil), 404)
	// B pode usar a mesma placa (a unicidade é por empresa)
	expect(t, b.do("POST", "/v1/entregas/veiculos", map[string]any{"placa": "ABC1D23"}), 201)

	ctx := context.Background()
	var tenantB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Veiculos Isola B'`).Scan(&tenantB)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO entrega_veiculos (tenant_id, placa, entregador_id) VALUES ($1, 'ZZZ9999', $2)`, tenantB, k.diegoFunc)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta do entregador do veículo deveria barrar: %v", err)
	}
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM entrega_veiculos`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("RLS falhou em entrega_veiculos: %d linhas sem tenant", n)
	}
}

func TestMCPCargasDoDia(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas MCP Cargas")
	expect(t, k.c.do("POST", "/v1/entregas/veiculos", map[string]any{"placa": "ABC1D23", "entregador_id": k.diegoFunc}), 201)
	v1 := k.vendaPara(t, k.clienteEm(t, "Ana", "Rua A", "Barra", "Salvador"), diaRelativo(0))
	ro := k.c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Leitura", "escopos": []string{"mcp:read"}})
	rw := k.c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Escrita", "escopos": []string{"mcp:read", "mcp:write"}})
	ctx := context.Background()

	sl, err := mcpSession(t, h, ro.M()["chave"].(string))
	if err != nil {
		t.Fatal(err)
	}
	defer sl.Close()
	res, _ := sl.CallTool(ctx, &mcp.CallToolParams{Name: "sugerir_cargas_do_dia", Arguments: map[string]any{"hoje_atrasados": true}})
	if res.IsError || !strings.Contains(textoMCP(res), `"veiculo_placa":"ABC1D23"`) || !strings.Contains(textoMCP(res), v1) {
		t.Fatalf("sugerir_cargas_do_dia: %s", textoMCP(res))
	}
	res, _ = sl.CallTool(ctx, &mcp.CallToolParams{Name: "listar_veiculos_entrega", Arguments: map[string]any{}})
	if res.IsError || !strings.Contains(textoMCP(res), "ABC1D23") {
		t.Fatalf("listar_veiculos_entrega: %s", textoMCP(res))
	}
	arg := map[string]any{"cargas": []map[string]any{{"paradas": []map[string]any{{"pedido_id": v1}}, "entregador_id": k.diegoFunc}}}
	if res, err := sl.CallTool(ctx, &mcp.CallToolParams{Name: "criar_cargas", Arguments: arg}); err == nil && !res.IsError {
		t.Fatalf("criar_cargas sem mcp:write passou: %s", textoMCP(res))
	}
	se, err := mcpSession(t, h, rw.M()["chave"].(string))
	if err != nil {
		t.Fatal(err)
	}
	defer se.Close()
	res, _ = se.CallTool(ctx, &mcp.CallToolParams{Name: "criar_cargas", Arguments: arg})
	if res.IsError || !strings.Contains(textoMCP(res), `"numero":1`) {
		t.Fatalf("criar_cargas: %s", textoMCP(res))
	}
}
