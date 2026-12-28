package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// ROB-25: a lista que passa do teto fixo devolve o teto e o cabeçalho X-Lista-Truncada com o valor do teto; no teto exato, sem cabeçalho.

const cabecalhoTruncada = "X-Lista-Truncada"

func TestListaTruncadaRotas(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Lista Truncada Rotas")
	ctx := context.Background()
	semear := func(n int) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO rotas_visita (tenant_id, loja_id, vendedor_id, data)
			SELECT l.tenant_id, l.id, $2, DATE '2020-01-01' + g FROM lojas l, generate_series(0, $3 - 1) g WHERE l.id = $1`, c.x.lojaA, c.vendID, n); err != nil {
			t.Fatal(err)
		}
	}
	semear(500)
	r := c.ger.do("GET", "/v1/rotas-visita?de=2020-01-01&ate=2024-12-31", nil)
	expect(t, r, 200)
	var l []map[string]any
	r.JSON(&l)
	if len(l) != 500 || r.Header.Get(cabecalhoTruncada) != "" {
		t.Fatalf("no teto exato: %d rotas, cabeçalho %q", len(l), r.Header.Get(cabecalhoTruncada))
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO rotas_visita (tenant_id, loja_id, vendedor_id, data) SELECT tenant_id, id, $2, DATE '2022-06-01' FROM lojas WHERE id = $1`, c.x.lojaA, c.vendID); err != nil {
		t.Fatal(err)
	}
	r = c.ger.do("GET", "/v1/rotas-visita?de=2020-01-01&ate=2024-12-31", nil)
	expect(t, r, 200)
	l = nil
	r.JSON(&l)
	if len(l) != 500 || r.Header.Get(cabecalhoTruncada) != "500" {
		t.Fatalf("acima do teto: %d rotas, cabeçalho %q", len(l), r.Header.Get(cabecalhoTruncada))
	}
}

// A auditoria (audit.List, teto 200) alimenta as abas «Eventos» de todas as fichas: o cabeçalho sai em cada família.
func TestListaTruncadaAuditoria(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Lista Truncada Auditoria")
	ctx := context.Background()
	// PEN01-F04: o histórico de registro que não existe responde 404; fornecedor e produto precisam ser de verdade.
	fornID := fornecedor(t, c.x.admin, "42407426000104", "Fornecedor Eventos")
	rp := c.x.admin.do("POST", "/v1/produtos", produto(carregarBase(t, c.x.admin), "Produto Eventos", nil))
	expect(t, rp, 201)
	for _, f := range []struct{ entidade, rota string }{
		{"funcionario", "/v1/funcionarios/" + c.vendID + "/eventos"},
		{"cliente", "/v1/clientes/" + c.clientes[0] + "/eventos"},
		{"fornecedor", "/v1/fornecedores/" + fornID + "/eventos"},
		{"produto", "/v1/produtos/" + rp.M()["id"].(string) + "/eventos"},
	} {
		id := f.rota[strings.LastIndex(f.rota[:len(f.rota)-len("/eventos")], "/")+1 : len(f.rota)-len("/eventos")]
		semear := func(n int) {
			t.Helper()
			if _, err := h.db.Sys.Exec(ctx, `INSERT INTO audit_log (id, tenant_id, entidade, entidade_id, acao, ator_tipo, canal)
				SELECT gen_random_uuid(), l.tenant_id, $4, $2, 'teste', 'sistema', 'api' FROM lojas l, generate_series(1, $3) WHERE l.id = $1`, c.x.lojaA, id, n, f.entidade); err != nil {
				t.Fatal(err)
			}
		}
		var ja int
		if err := h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entidade = $1 AND entidade_id = $2`, f.entidade, id).Scan(&ja); err != nil {
			t.Fatal(err)
		}
		semear(200 - ja)
		for _, caso := range []struct {
			cabecalho string
			depois    func()
		}{{"", func() { semear(1) }}, {"200", nil}} {
			r := c.x.admin.do("GET", f.rota, nil)
			expect(t, r, 200)
			var l []map[string]any
			r.JSON(&l)
			if len(l) != 200 || r.Header.Get(cabecalhoTruncada) != caso.cabecalho {
				t.Fatalf("%s: %d eventos, cabeçalho %q (esperava %q)", f.entidade, len(l), r.Header.Get(cabecalhoTruncada), caso.cabecalho)
			}
			if caso.depois != nil {
				caso.depois()
			}
		}
	}
}

// semearVisitas grava n visitas contestadas do vendedor do cenário na loja A em 10/06/2026.
func semearVisitas(t *testing.T, h *harness, c cenarioRotas, n int) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO visitas (id, tenant_id, loja_id, vendedor_id, pessoa_id, dia, checkin_em, raio_m, status, motivo, resultado)
		SELECT gen_random_uuid(), l.tenant_id, l.id, $2, $3, DATE '2026-06-10', TIMESTAMPTZ '2026-06-10 12:00-03' + g * interval '1 second', 100, 'contestada', 'sem_gps', 'sem_pedido'
		FROM lojas l, generate_series(1, $4) g WHERE l.id = $1`, c.x.lojaA, c.vendID, c.clientes[0], n); err != nil {
		t.Fatal(err)
	}
}

func TestListaTruncadaVisitas(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Lista Truncada Visitas")
	semear := func(n int) { t.Helper(); semearVisitas(t, h, c, n) }
	rota := "/v1/rotas-visita/visitas?de=2026-06-10&ate=2026-06-10"
	semear(1000)
	r := c.ger.do("GET", rota, nil)
	expect(t, r, 200)
	var l []map[string]any
	r.JSON(&l)
	if len(l) != 1000 || r.Header.Get(cabecalhoTruncada) != "" {
		t.Fatalf("no teto exato: %d, cabeçalho %q", len(l), r.Header.Get(cabecalhoTruncada))
	}
	semear(1)
	r = c.ger.do("GET", rota, nil)
	expect(t, r, 200)
	l = nil
	r.JSON(&l)
	if len(l) != 1000 || r.Header.Get(cabecalhoTruncada) != "1000" {
		t.Fatalf("acima do teto: %d, cabeçalho %q", len(l), r.Header.Get(cabecalhoTruncada))
	}
}

// semeadorAgenda devolve quem grava n lembretes do dono da empresa do cenário no dia dado (06:00 de Brasília em diante, um por minuto).
func semeadorAgenda(t *testing.T, h *harness, c cenarioRotas, dia string) func(n int) {
	t.Helper()
	ctx := context.Background()
	var dono string
	if err := h.db.Sys.QueryRow(ctx, `SELECT u.id::text FROM users u JOIN lojas l ON l.tenant_id = u.tenant_id WHERE l.id = $1 ORDER BY u.created_at LIMIT 1`, c.x.lojaA).Scan(&dono); err != nil {
		t.Fatal(err)
	}
	return func(n int) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO agenda_itens (tenant_id, tipo, titulo, inicio, dono_id)
			SELECT l.tenant_id, 'lembrete', 'Item ' || g, ($4::date + time '06:00') AT TIME ZONE 'America/Sao_Paulo' + g * interval '1 minute', $2::uuid
			FROM lojas l, generate_series(1, $3) g WHERE l.id = $1`, c.x.lojaA, dono, n, dia); err != nil {
			t.Fatal(err)
		}
	}
}

func TestListaTruncadaAgenda(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Lista Truncada Agenda")
	semear := semeadorAgenda(t, h, c, "2026-06-10")
	rota := "/v1/agenda?de=2026-06-10&ate=2026-06-10&camadas=meus"
	ag, _ := novoAgente(t, h, c.x.admin, "Agente Truncada Agenda", "mcp:read")
	listar := map[string]any{"de": "2026-06-10", "ate": "2026-06-10", "camadas": "meus"}
	semear(1000)
	r := c.x.admin.do("GET", rota, nil)
	expect(t, r, 200)
	if r.Header.Get(cabecalhoTruncada) != "" {
		t.Fatalf("no teto exato: cabeçalho %q", r.Header.Get(cabecalhoTruncada))
	}
	avisoMCP(t, ag, "listar_agenda", listar, "itens", 1000, "")
	semear(1)
	r = c.x.admin.do("GET", rota, nil)
	expect(t, r, 200)
	var v struct {
		Itens []map[string]any `json:"itens"`
	}
	r.JSON(&v)
	if len(v.Itens) != 1000 || r.Header.Get(cabecalhoTruncada) != "1000" {
		t.Fatalf("acima do teto: %d itens, cabeçalho %q", len(v.Itens), r.Header.Get(cabecalhoTruncada))
	}
	avisoMCP(t, ag, "listar_agenda", listar, "itens", 1000, avisoTeto(1000))
}

// ROB-35: /rotas-visita/{id} e /campo/rota trazem as visitas do dia (teto 1000) e /agenda/hoje parte da agenda do dia
// (teto 1000): o HTTP dá o mesmo cabeçalho que as listas, como o MCP já avisa.

func TestListaTruncadaRotaECampo(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Lista Truncada Rota Campo")
	var rota string
	if err := h.db.Sys.QueryRow(context.Background(), `INSERT INTO rotas_visita (tenant_id, loja_id, vendedor_id, data)
		SELECT tenant_id, id, $2, DATE '2026-06-10' FROM lojas WHERE id = $1 RETURNING id::text`, c.x.lojaA, c.vendID).Scan(&rota); err != nil {
		t.Fatal(err)
	}
	confere := func(cabecalho string) {
		t.Helper()
		r := c.ger.do("GET", "/v1/rotas-visita/"+rota, nil)
		expect(t, r, 200)
		var v struct {
			Visitas []map[string]any `json:"visitas"`
		}
		r.JSON(&v)
		if len(v.Visitas) != 1000 || r.Header.Get(cabecalhoTruncada) != cabecalho {
			t.Fatalf("rota: %d visitas, cabeçalho %q (esperava %q)", len(v.Visitas), r.Header.Get(cabecalhoTruncada), cabecalho)
		}
		r = c.vend.do("GET", "/v1/campo/rota?data=2026-06-10", nil)
		expect(t, r, 200)
		var campo struct {
			Dias []struct {
				Visitas []map[string]any `json:"visitas"`
			} `json:"dias"`
		}
		r.JSON(&campo)
		if len(campo.Dias) != 1 || len(campo.Dias[0].Visitas) != 1000 || r.Header.Get(cabecalhoTruncada) != cabecalho {
			t.Fatalf("campo: %+v dias, cabeçalho %q (esperava %q)", len(campo.Dias), r.Header.Get(cabecalhoTruncada), cabecalho)
		}
	}
	semearVisitas(t, h, c, 1000)
	confere("")
	semearVisitas(t, h, c, 1)
	confere("1000")
}

func TestListaTruncadaAgendaHoje(t *testing.T) {
	h := setup(t)
	c := novoCenarioRotas(t, h, "Lista Truncada Agenda Hoje")
	dia := diaRelogio(0)
	// O teto de 1000 é da camada «meus»; o que as outras camadas já trazem hoje (rotas de visita só em dia útil, por exemplo) não entra na
	// conta: contar todas as camadas fazia o teste depender do dia da semana.
	r := c.x.admin.do("GET", "/v1/agenda?de="+dia+"&ate="+dia+"&camadas=meus", nil)
	expect(t, r, 200)
	var v struct {
		Itens []map[string]any `json:"itens"`
	}
	r.JSON(&v)
	semear := semeadorAgenda(t, h, c, dia)
	semear(1000 - len(v.Itens))
	r = c.x.admin.do("GET", "/v1/agenda/hoje", nil)
	expect(t, r, 200)
	if r.Header.Get(cabecalhoTruncada) != "" {
		t.Fatalf("no teto exato: cabeçalho %q", r.Header.Get(cabecalhoTruncada))
	}
	semear(1)
	r = c.x.admin.do("GET", "/v1/agenda/hoje", nil)
	expect(t, r, 200)
	var hoje struct {
		Data string `json:"data"`
	}
	r.JSON(&hoje)
	if hoje.Data != dia || r.Header.Get(cabecalhoTruncada) != "1000" {
		t.Fatalf("acima do teto: dia %q, cabeçalho %q", hoje.Data, r.Header.Get(cabecalhoTruncada))
	}
}

// ROB-25b: a ferramenta MCP devolve o «aviso» (o mesmo texto de db.SinalTeto.Aviso) quando a lista do service passou do teto.

func avisoTeto(teto int) string {
	return fmt.Sprintf("Exibindo apenas os primeiros %d registros (há mais): refine os filtros.", teto)
}

// avisoMCP chama a ferramenta e confere o tamanho da lista do campo dado e o «aviso» (vazio = ausente).
func avisoMCP(t *testing.T, ag *agenteMCP, ferramenta string, args map[string]any, campo string, n int, aviso string) {
	t.Helper()
	m := mapaMCP(t, ag, ferramenta, args)
	l, _ := m[campo].([]any)
	got, tem := m["aviso"]
	if len(l) != n || (aviso == "" && tem) || (aviso != "" && got != aviso) {
		t.Fatalf("%s: %d em «%s» (esperava %d), aviso %v (esperava %q)", ferramenta, len(l), campo, n, got, aviso)
	}
}

func TestListaTruncadaEventosCompraMCP(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Lista Truncada Compra MCP")
	ctx := context.Background()
	fr := x.admin.do("POST", "/v1/fornecedores", map[string]any{"tipo_pessoa": "PJ", "nome": "Fornecedor Truncada", "documento": "04221987000125"})
	expect(t, fr, 201)
	var compra string
	if err := h.db.Sys.QueryRow(ctx, `INSERT INTO compras (id, tenant_id, loja_id, tipo, numero, fornecedor_id, data_emissao, situacao_id, total)
		SELECT gen_random_uuid(), tenant_id, id, 'produto', 901, $2, '2026-11-08', (SELECT s.id FROM situacoes_compra s WHERE s.tenant_id = lojas.tenant_id LIMIT 1), 100
		FROM lojas WHERE id = $1 RETURNING id::text`, x.lojaA, fr.M()["id"]).Scan(&compra); err != nil {
		t.Fatal(err)
	}
	semear := func(n int) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO audit_log (id, tenant_id, entidade, entidade_id, acao, ator_tipo, canal)
			SELECT gen_random_uuid(), l.tenant_id, 'compra', $2, 'teste', 'sistema', 'api' FROM lojas l, generate_series(1, $3) WHERE l.id = $1`, x.lojaA, compra, n); err != nil {
			t.Fatal(err)
		}
	}
	ag, _ := novoAgente(t, h, x.admin, "Agente Truncada Compra", "mcp:read")
	semear(200)
	avisoMCP(t, ag, "eventos_compra", map[string]any{"id": compra}, "itens", 200, "")
	semear(1)
	avisoMCP(t, ag, "eventos_compra", map[string]any{"id": compra}, "itens", 200, avisoTeto(200))
}

func TestListaTruncadaEventosNFe(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Lista Truncada NFe")
	nota := inserirNotaFixa(t, h, notaFixa{loja: x.lojaA, modelo: 55, numero: 301, status: "autorizada", emissao: "2026-11-05T15:00:00Z", natureza: "Venda de mercadoria", tipoOp: 1, dest: "Cliente Um", total: "10.00"})
	ctx := context.Background()
	semear := func(n int) {
		t.Helper() // «rejeitado» fica fora do índice único da sequência
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO nota_eventos (id, tenant_id, nota_id, tipo, sequencia, texto, status)
			SELECT gen_random_uuid(), tenant_id, id, 'carta_correcao', 1, 'x', 'rejeitado' FROM notas_fiscais, generate_series(1, $2) WHERE id = $1`, nota, n); err != nil {
			t.Fatal(err)
		}
	}
	semear(500)
	r := x.admin.do("GET", "/v1/fiscal/nfe/"+nota+"/cartas", nil)
	expect(t, r, 200)
	var l []map[string]any
	r.JSON(&l)
	if len(l) != 500 || r.Header.Get(cabecalhoTruncada) != "" {
		t.Fatalf("no teto exato: %d, cabeçalho %q", len(l), r.Header.Get(cabecalhoTruncada))
	}
	semear(1)
	r = x.admin.do("GET", "/v1/fiscal/nfe/"+nota+"/cartas", nil)
	expect(t, r, 200)
	l = nil
	r.JSON(&l)
	if len(l) != 500 || r.Header.Get(cabecalhoTruncada) != "500" {
		t.Fatalf("acima do teto: %d, cabeçalho %q", len(l), r.Header.Get(cabecalhoTruncada))
	}
}
