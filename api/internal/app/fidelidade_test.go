package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/fidelidade"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/mail"
)

// FID-01: pontos de fidelidade (ganho na venda, estorno na devolução e no cancelamento, resgate em vale-compra, expiração e aviso).

func ligarFidelidade(t *testing.T, c *client, loja string, extra map[string]any) {
	t.Helper()
	body := map[string]any{"ativo": true, "pontos_por_real": "1", "pontos_resgate": 100, "valor_resgate": "5,00", "validade_meses": 12, "avisar_dias": 30}
	for k, v := range extra {
		body[k] = v
	}
	expect(t, c.do("PUT", "/v1/fidelidade/config/"+loja, body), 200)
}

// vendaPontos é a vendaArroz com a data de hoje (Brasília): o programa só pontua a venda a partir do dia em que foi ligado, e as
// datas do teste acompanham o relógio do dia, para o teste não envelhecer.
func vendaPontos(t *testing.T, c *client, x cenarioVenda, qtd string, extra map[string]any) map[string]any {
	t.Helper()
	corpo := map[string]any{"data": diaRelogio(0)}
	for k, v := range extra {
		corpo[k] = v
	}
	return vendaArroz(t, c, x, qtd, corpo)
}

// ativoDesde leva a data de ativação do programa para trás direto no banco (a API só grava «agora»).
func ativoDesde(t *testing.T, h *harness, dia string) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE fidelidade_config SET ativo_desde = $1::date::timestamptz`, dia); err != nil {
		t.Fatal(err)
	}
}

func saldoPontos(t *testing.T, c *client, cliente string) int {
	t.Helper()
	r := c.do("GET", "/v1/clientes/"+cliente+"/fidelidade", nil)
	expect(t, r, 200)
	return int(r.M()["saldo"].(float64))
}

// o saldo é sempre a soma do livro (invariante)
func conferirLivro(t *testing.T, h *harness, c *client, cliente string) {
	t.Helper()
	var soma int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT coalesce(sum(pontos), 0) FROM fidelidade_movimentos WHERE cliente_id = $1`, cliente).Scan(&soma); err != nil {
		t.Fatal(err)
	}
	if got := saldoPontos(t, c, cliente); got != soma {
		t.Fatalf("saldo %d != soma do livro %d", got, soma)
	}
}

func TestFidelidadeGanhoDevolucaoCancelamentoEResgate(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Fidelidade")
	x := montarVendas(t, c)
	loja := x.b.loja

	// desligado por padrão: a venda não rende pontos
	cfg := lista(t, c, "/v1/fidelidade/config")[0]
	if cfg["ativo"] != false || cfg["pontos_resgate"].(float64) != 100 || cfg["valor_resgate"] != "5.00" || cfg["validade_meses"].(float64) != 12 {
		t.Fatalf("padrão: %v", cfg)
	}
	vendaPontos(t, c, x, "1", map[string]any{})
	if n := saldoPontos(t, c, x.cliente); n != 0 {
		t.Fatalf("programa desligado não rende pontos: %d", n)
	}

	ligarFidelidade(t, c, loja, nil)
	v1 := vendaPontos(t, c, x, "2", map[string]any{}) // 31,20 -> 31 pontos
	if n := saldoPontos(t, c, x.cliente); n != 31 {
		t.Fatalf("ganho: %d", n)
	}
	// editar a venda não lança de novo
	expect(t, c.do("PUT", "/v1/vendas/"+v1["id"].(string), map[string]any{"cliente_id": x.cliente, "data": diaRelogio(0), "observacoes": "x", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}}}), 200)
	if n := saldoPontos(t, c, x.cliente); n != 31 {
		t.Fatalf("editar não pode duplicar pontos: %d", n)
	}
	v2 := vendaPontos(t, c, x, "10", map[string]any{}) // 156,00 -> 156 pontos
	if n := saldoPontos(t, c, x.cliente); n != 187 {
		t.Fatalf("ganho 2: %d", n)
	}

	// devolução parcial: metade da venda 2, metade dos pontos
	expect(t, c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": v2["id"], "tipo": "devolucao", "destino": "vale", "itens": []map[string]any{{"ordem": 1, "quantidade": "5"}}}), 201)
	if n := saldoPontos(t, c, x.cliente); n != 109 {
		t.Fatalf("estorno proporcional: %d", n)
	}
	// devolve o resto: fecha sem sobra de arredondamento
	expect(t, c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": v2["id"], "tipo": "devolucao", "destino": "vale", "itens": []map[string]any{{"ordem": 1, "quantidade": "5"}}}), 201)
	if n := saldoPontos(t, c, x.cliente); n != 31 {
		t.Fatalf("estorno total: %d", n)
	}

	// cancelar a venda 1 tira o que restava; cancelar de novo não tira de novo; reativar lança de novo
	trocar := func(sit string) {
		expect(t, c.do("PUT", "/v1/vendas/"+v1["id"].(string)+"/situacao", map[string]any{"situacao_id": x.sitVen[sit]}), 200)
	}
	trocar("Cancelada")
	if n := saldoPontos(t, c, x.cliente); n != 0 {
		t.Fatalf("cancelamento: %d", n)
	}
	trocar("Cancelada")
	trocar("Concretizada")
	if n := saldoPontos(t, c, x.cliente); n != 31 {
		t.Fatalf("reativar: %d", n)
	}
	conferirLivro(t, h, c, x.cliente)

	// o que foi pago com vale não rende pontos
	vale := c.do("POST", "/v1/vales-compra", map[string]any{"valor": "15,60"})
	expect(t, vale, 201)
	f := formasPorTipo(t, c)
	vendaPontos(t, c, x, "1", map[string]any{"parcelas": []map[string]any{{"vencimento": diaRelogio(1), "valor": "15,60", "forma_id": f["vale"], "vale_codigo": vale.M()["codigo"]}}})
	if n := saldoPontos(t, c, x.cliente); n != 31 {
		t.Fatalf("venda paga com vale não rende pontos: %d", n)
	}
	// venda sem cliente não rende pontos
	var antes, depois int
	contar := func(n *int) {
		h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM fidelidade_movimentos WHERE tenant_id = (SELECT id FROM tenants WHERE nome = 'Loja Fidelidade')`).Scan(n)
	}
	contar(&antes)
	// desde que o PDV saiu (11/11/2026) a venda sempre tem cliente: sem ele a API recusa e nada entra no livro de pontos
	expect(t, c.do("POST", "/v1/vendas", map[string]any{"data": diaRelogio(0), "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}}), 422)
	if contar(&depois); antes != depois {
		t.Fatalf("venda sem cliente não rende pontos: %d -> %d", antes, depois)
	}

	// resgate: só em blocos, só com saldo
	res := func(pts int) resp {
		return c.do("POST", "/v1/clientes/"+x.cliente+"/fidelidade/resgatar", map[string]any{"loja_id": loja, "pontos": pts})
	}
	expect(t, res(30), 422)
	expect(t, res(100), 409)
	v3 := vendaPontos(t, c, x, "10", map[string]any{}) // +156 = 187
	_ = v3
	r := res(100)
	expect(t, r, 201)
	if r.M()["saldo"].(float64) != 87 {
		t.Fatalf("resgate: %s", r.Body)
	}
	if r.M()["valor"] != "5.00" || r.M()["saldo"].(float64) != 87 {
		t.Fatalf("resgate: %s", r.Body)
	}
	cod := r.M()["vale_codigo"].(string)
	vr := c.do("GET", "/v1/vales-compra/codigo/"+cod, nil)
	expect(t, vr, 200)
	if vr.M()["saldo"] != "5.00" || vr.M()["origem"] != "fidelidade" {
		t.Fatalf("o resgate vira vale-compra pelo serviço de vales: %s", vr.Body)
	}
	// o extrato mostra os lançamentos, do mais novo ao mais antigo
	ex := c.do("GET", "/v1/clientes/"+x.cliente+"/fidelidade", nil)
	expect(t, ex, 200)
	mv := ex.M()["movimentos"].(map[string]any)["items"].([]any)
	if mv[0].(map[string]any)["tipo"] != "resgate" || mv[0].(map[string]any)["vale_codigo"] != cod {
		t.Fatalf("extrato: %s", ex.Body)
	}
	// devolver a venda cujos pontos já foram gastos: o saldo fica negativo e o resgate é bloqueado até ganhar de volta (decisão M2)
	expect(t, c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": v3["id"], "tipo": "devolucao", "destino": "vale", "itens": []map[string]any{{"ordem": 1, "quantidade": "10"}}}), 201)
	if n := saldoPontos(t, c, x.cliente); n != -69 {
		t.Fatalf("saldo negativo esperado: %d", n)
	}
	expect(t, res(100), 409)
	conferirLivro(t, h, c, x.cliente)
	// cancelar o vale de fidelidade sem uso devolve os pontos do resgate (uma vez só)
	expect(t, c.do("POST", "/v1/vales-compra/"+vr.M()["id"].(string)+"/cancelar", nil), 200)
	if n := saldoPontos(t, c, x.cliente); n != 31 {
		t.Fatalf("cancelar o vale devolve os pontos: %d", n)
	}
	expect(t, c.do("POST", "/v1/vales-compra/"+vr.M()["id"].(string)+"/cancelar", nil), 409)
	if n := saldoPontos(t, c, x.cliente); n != 31 {
		t.Fatalf("cancelar de novo não devolve de novo: %d", n)
	}
	// loja com o programa desligado não resgata
	ligarFidelidade(t, c, loja, map[string]any{"ativo": false})
	expect(t, res(100), 409)
	conferirLivro(t, h, c, x.cliente)

	// o livro é imutável
	if _, err := h.db.App.Exec(context.Background(), `UPDATE fidelidade_movimentos SET pontos = 1`); err == nil {
		t.Fatal("o livro de pontos não pode ser alterado")
	}

	// MCP: saldo_fidelidade só leitura, mesmo service
	s := h.sessaoMCPNome(t, c, "Agente fidelidade", "mcp:read")
	out, _ := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "saldo_fidelidade", Arguments: map[string]any{"cliente_id": x.cliente}})
	if out.IsError || !strings.Contains(textoMCP(out), fmt.Sprintf(`"saldo":%d`, saldoPontos(t, c, x.cliente))) {
		t.Fatalf("saldo_fidelidade: %+v", out)
	}
}

func TestFidelidadeResgatesSimultaneosNaoGastamDemais(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Fidelidade Concorrencia")
	x := montarVendas(t, c)
	ligarFidelidade(t, c, x.b.loja, map[string]any{"pontos_por_real": "10"})
	vendaPontos(t, c, x, "1", map[string]any{}) // 15,60 -> 156 pontos: dá para um bloco de 100
	var wg sync.WaitGroup
	status := make([]int, 6)
	for i := range status {
		wg.Add(1)
		go func() {
			defer wg.Done()
			status[i] = c.do("POST", "/v1/clientes/"+x.cliente+"/fidelidade/resgatar", map[string]any{"loja_id": x.b.loja, "pontos": 100}).Status
		}()
	}
	wg.Wait()
	ok := 0
	for _, s := range status {
		if s == 201 {
			ok++
		} else if s != 409 {
			t.Fatalf("status inesperado %d", s)
		}
	}
	var vales int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM vales_compra WHERE origem = 'fidelidade' AND cliente_id = $1`, x.cliente).Scan(&vales)
	if ok != 1 || vales != 1 || saldoPontos(t, c, x.cliente) != 56 {
		t.Fatalf("resgates simultâneos: %d ok, %d vales, saldo %d", ok, vales, saldoPontos(t, c, x.cliente))
	}
	conferirLivro(t, h, c, x.cliente)
}

func TestFidelidadeExpiracaoEAvisoComConsentimento(t *testing.T) {
	h := setup(t)
	preparaTempo(t, h)
	c, _ := h.empresa("Loja Fidelidade Validade")
	x := montarVendas(t, c)
	ligarFidelidade(t, c, x.b.loja, nil)
	vendaPontos(t, c, x, "10", map[string]any{}) // venda de hoje: 156 pontos até daqui a 12 meses
	vence := relogioFixo(t).AddDate(0, 12, 0)    // meio-dia de Brasília do dia do vencimento
	aviso, depois := vence.AddDate(0, 0, -19), vence.AddDate(0, 0, 12)
	var tenant uuid.UUID
	h.db.Sys.QueryRow(context.Background(), `SELECT id FROM tenants WHERE nome = 'Loja Fidelidade Validade'`).Scan(&tenant)
	cli := uuid.MustParse(x.cliente)

	// sem consentimento não há aviso
	rodaTempo(t, h, aviso)
	if n := len(eventosDe(t, h, tenant, eventos.FidelidadePontosVencendo)); n != 0 {
		t.Fatalf("sem consentimento não avisa: %d", n)
	}
	h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET promo_email_consentimento = true WHERE id = $1`, cli)
	// endereço bloqueado no marketing (descadastro, spam…) também não recebe
	h.db.Sys.Exec(context.Background(), `INSERT INTO mk_bloqueios (tenant_id, email_normalizado, motivo) VALUES ($1, 'compras@serra.nitrous.test', 'descadastro')`, tenant)
	novaRodada(t, h)
	rodaTempo(t, h, aviso)
	if n := len(eventosDe(t, h, tenant, eventos.FidelidadePontosVencendo)); n != 0 {
		t.Fatalf("endereço bloqueado não recebe aviso: %d", n)
	}
	h.db.Sys.Exec(context.Background(), `DELETE FROM mk_bloqueios WHERE tenant_id = $1`, tenant)
	novaRodada(t, h)
	rodaTempo(t, h, aviso)
	ev := eventosDe(t, h, tenant, eventos.FidelidadePontosVencendo)
	if len(ev) != 1 || ev[0].Agregado != cli || ev[0].Carga["pontos"].(float64) != 156 || ev[0].Carga["vence_em"] != br.DataEm(vence) {
		t.Fatalf("aviso: %+v", ev)
	}
	novaRodada(t, h)
	rodaTempo(t, h, aviso.Add(6*time.Hour))
	if n := len(eventosDe(t, h, tenant, eventos.FidelidadePontosVencendo)); n != 1 {
		t.Fatalf("a marca impede o aviso repetido: %d", n)
	}
	if n := saldoPontos(t, c, x.cliente); n != 156 {
		t.Fatalf("antes de vencer: %d", n)
	}

	// o consumidor manda o e-mail, uma vez só
	memoria := &mail.Memoria{}
	cons := fidelidade.New(h.api, nil, memoria, func(_, _ uuid.UUID, email string) string { return "https://app.nitrous.test/d/tok-" + email }).Consumidor()
	e := eventos.EventoSistema{ID: uuid.New(), TenantID: tenant, Tipo: eventos.FidelidadePontosVencendo, AgregadoID: cli}
	e.Carga, _ = json.Marshal(ev[0].Carga)
	for range 2 {
		if err := cons.Tratar(authctx.With(context.Background(), authctx.Principal{TenantID: tenant}), e); err != nil {
			t.Fatal(err)
		}
	}
	if m := memoria.Todas(); len(m) != 1 || m[0].Para != "compras@serra.nitrous.test" || !strings.Contains(m[0].Corpo, "156 pontos") || !m[0].Aviso || !strings.Contains(m[0].Corpo, "/d/tok-compras@serra.nitrous.test") {
		t.Fatalf("e-mail: %+v", m)
	}

	// vencido: expira, uma vez só
	novaRodada(t, h)
	rodaTempo(t, h, depois)
	if n := saldoPontos(t, c, x.cliente); n != 0 {
		t.Fatalf("expiração: %d", n)
	}
	novaRodada(t, h)
	rodaTempo(t, h, depois.Add(6*time.Hour))
	var exp int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM fidelidade_movimentos WHERE cliente_id = $1 AND tipo = 'expiracao'`, cli).Scan(&exp)
	if exp != 1 {
		t.Fatalf("expirar duas vezes: %d", exp)
	}
	conferirLivro(t, h, c, x.cliente)
}

func TestFidelidadeResgateConsomeOsMaisAntigosAntesDeExpirar(t *testing.T) {
	h := setup(t)
	preparaTempo(t, h)
	c, _ := h.empresa("Loja Fidelidade Fifo")
	x := montarVendas(t, c)
	ligarFidelidade(t, c, x.b.loja, map[string]any{"pontos_por_real": "10"})
	vendaPontos(t, c, x, "1", map[string]any{}) // 156 pontos, vencem daqui a 12 meses
	expect(t, c.do("POST", "/v1/clientes/"+x.cliente+"/fidelidade/resgatar", map[string]any{"loja_id": x.b.loja, "pontos": 100}), 201)
	rodaTempo(t, h, relogioFixo(t).AddDate(0, 12, 12))
	if n := saldoPontos(t, c, x.cliente); n != 0 { // o resgate gastou os mais antigos; só 56 venciam
		t.Fatalf("expira só o que sobrou: %d", n)
	}
	conferirLivro(t, h, c, x.cliente)
}

func TestFidelidadeIsolamentoEPermissoes(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Fidelidade A")
	b, _ := h.empresa("Fidelidade B")
	xa := montarVendas(t, a)
	ligarFidelidade(t, a, xa.b.loja, nil)
	vendaPontos(t, a, xa, "10", map[string]any{})
	if saldoPontos(t, a, xa.cliente) != 156 {
		t.Fatal("A deveria ter pontos")
	}
	// B não vê o cliente de A nem configura a loja de A
	expect(t, b.do("GET", "/v1/clientes/"+xa.cliente+"/fidelidade", nil), 404)
	expect(t, b.do("POST", "/v1/clientes/"+xa.cliente+"/fidelidade/resgatar", map[string]any{"loja_id": xa.b.loja, "pontos": 100}), 404)
	expect(t, b.do("PUT", "/v1/fidelidade/config/"+xa.b.loja, map[string]any{"ativo": true, "pontos_por_real": "1", "pontos_resgate": 100, "valor_resgate": "5", "validade_meses": 12, "avisar_dias": 30}), 404)
	ctx := context.Background()
	var tenantB, lojaB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Fidelidade B'`).Scan(&tenantB)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM lojas WHERE tenant_id = $1`, tenantB).Scan(&lojaB)
	// a FK composta barra misturar empresas
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO fidelidade_movimentos (id, tenant_id, loja_id, cliente_id, tipo, motivo, pontos) VALUES (gen_random_uuid(), $1, $2, $3, 'ganho', 'resgate_cancelado', 10)`, tenantB, lojaB, xa.cliente); err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
	for _, tabela := range []string{"fidelidade_config", "fidelidade_movimentos"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Fatalf("RLS falhou em %s: %d linhas sem tenant", tabela, n)
		}
	}
	// quem só tem a permissão de ver não configura nem resgata
	vendedor := usuarioComLojas(t, h, a, "Fidelidade So Ver", []string{"marketing.fidelidade.ver", "cadastros.clientes.ver"}, []string{xa.b.loja})
	expect(t, vendedor.do("GET", "/v1/clientes/"+xa.cliente+"/fidelidade", nil), 200)
	expect(t, vendedor.do("PUT", "/v1/fidelidade/config/"+xa.b.loja, map[string]any{"ativo": false, "pontos_por_real": "1", "pontos_resgate": 100, "valor_resgate": "5", "validade_meses": 12, "avisar_dias": 30}), 403)
	expect(t, vendedor.do("POST", "/v1/clientes/"+xa.cliente+"/fidelidade/resgatar", map[string]any{"loja_id": xa.b.loja, "pontos": 100}), 403)
}

func TestFidelidadeEdicaoDaVendaAjustaOsPontos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Fidelidade Edicao")
	x := montarVendas(t, c)
	ligarFidelidade(t, c, x.b.loja, nil)
	// A venda que lança o financeiro (e por isso rende pontos) tem os itens travados, como na referência: a quantidade só muda
	// voltando a venda para «Em aberto» (os pontos do ciclo são estornados), editando e concretizando de novo (ciclo novo).
	trocar := func(id, situacao string) {
		t.Helper()
		expect(t, c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen[situacao]}), 200)
	}
	editar := func(id, qtd string) {
		t.Helper()
		trocar(id, "Em aberto")
		expect(t, c.do("PUT", "/v1/vendas/"+id, map[string]any{"cliente_id": x.cliente, "data": diaRelogio(0), "itens": []map[string]any{{"item_id": x.arroz, "quantidade": qtd}}}), 200)
		trocar(id, "Concretizada")
	}
	linhasDe := func(id string) (n int) {
		h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM fidelidade_movimentos WHERE pedido_id = $1`, id).Scan(&n)
		return n
	}
	// confirma pequeno e edita para cima
	v := vendaPontos(t, c, x, "2", map[string]any{}) // 31,20 -> 31
	id := v["id"].(string)
	if saldoPontos(t, c, x.cliente) != 31 {
		t.Fatal("ganho inicial")
	}
	editar(id, "4") // 62,40 -> 62
	if n := saldoPontos(t, c, x.cliente); n != 62 {
		t.Fatalf("edição para cima: %d", n)
	}
	// gravar de novo a venda concretizada (itens travados) não muda a base: nada novo no livro
	antes := linhasDe(id)
	expect(t, c.do("PUT", "/v1/vendas/"+id, map[string]any{"cliente_id": x.cliente, "data": diaRelogio(0), "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "4"}}}), 200)
	if linhas := linhasDe(id); linhas != antes {
		t.Fatalf("editar sem mudar a base não lança nada: %d linhas (eram %d)", linhas, antes)
	}
	// a base não muda por outro caminho: com a venda travada, quantidade, desconto e frete enviados na edição são ignorados e o livro
	// não recebe lançamento de «ajuste» (o ramo de ajuste de pontos.ajustarVenda só vale para base que mude com o ciclo ativo; hoje a
	// venda que rende pontos tem itens, desconto, frete e parcelas travados, então este teste fixa essa porta fechada)
	expect(t, c.do("PUT", "/v1/vendas/"+id, map[string]any{"cliente_id": x.cliente, "data": diaRelogio(0), "desconto": "10", "desconto_tipo": "valor", "frete": "7,00",
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "9"}}}), 200)
	if linhas := linhasDe(id); linhas != antes {
		t.Fatalf("editar desconto, frete e itens da venda travada lançou no livro: %d linhas (eram %d)", linhas, antes)
	}
	var ajustes int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM fidelidade_movimentos WHERE pedido_id = $1 AND motivo = 'ajuste'`, id).Scan(&ajustes); err != nil || ajustes != 0 {
		t.Fatalf("a venda travada não gera ajuste de pontos: %d %v", ajustes, err)
	}
	if n := saldoPontos(t, c, x.cliente); n != 62 {
		t.Fatalf("a edição da venda travada mexeu nos pontos: %d", n)
	}
	// confirma grande e edita para baixo
	editar(id, "1") // 15,60 -> 15
	if n := saldoPontos(t, c, x.cliente); n != 15 {
		t.Fatalf("edição para baixo: %d", n)
	}
	// cancelar tira só o que restou do ciclo; a devolução depois da edição segue proporcional
	expect(t, c.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.sitVen["Cancelada"]}), 200)
	if n := saldoPontos(t, c, x.cliente); n != 0 {
		t.Fatalf("cancelamento depois das edições: %d", n)
	}
	conferirLivro(t, h, c, x.cliente)
}

func TestFidelidadeCancelamentosSimultaneosEstornamUmaVez(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Fidelidade Cancela")
	x := montarVendas(t, c)
	ligarFidelidade(t, c, x.b.loja, nil)
	v := vendaPontos(t, c, x, "10", map[string]any{})
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.do("PUT", "/v1/vendas/"+v["id"].(string)+"/situacao", map[string]any{"situacao_id": x.sitVen["Cancelada"]})
		}()
	}
	wg.Wait()
	var marcas int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM fidelidade_movimentos WHERE pedido_id = $1 AND motivo = 'cancelamento'`, v["id"]).Scan(&marcas)
	if marcas != 1 || saldoPontos(t, c, x.cliente) != 0 {
		t.Fatalf("cancelamento simultâneo: %d marcas, saldo %d", marcas, saldoPontos(t, c, x.cliente))
	}
	// o índice único barra um segundo ganho de venda no mesmo ciclo
	_, err := h.db.Sys.Exec(context.Background(), `INSERT INTO fidelidade_movimentos (id, tenant_id, loja_id, cliente_id, tipo, motivo, pontos, pedido_id, ciclo)
		SELECT gen_random_uuid(), tenant_id, loja_id, cliente_id, 'ganho', 'venda', 1, pedido_id, ciclo FROM fidelidade_movimentos WHERE pedido_id = $1 AND motivo = 'venda'`, v["id"])
	if err == nil {
		t.Fatal("o banco deveria barrar dois ganhos de venda no mesmo ciclo")
	}
}

func TestFidelidadeEstornoDescontaDoLoteCerto(t *testing.T) {
	h := setup(t)
	preparaTempo(t, h)
	c, _ := h.empresa("Loja Fidelidade Lotes")
	x := montarVendas(t, c)
	ligarFidelidade(t, c, x.b.loja, nil)
	vendaPontos(t, c, x, "10", map[string]any{})                            // lote A: 156 pontos, vence daqui a 12 meses
	b := vendaPontos(t, c, x, "10", map[string]any{"data": diaRelogio(60)}) // lote B: venda 60 dias à frente, vence 60 dias depois do lote A
	expect(t, c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": b["id"], "tipo": "devolucao", "destino": "vale", "itens": []map[string]any{{"ordem": 1, "quantidade": "5"}}}), 201)
	if n := saldoPontos(t, c, x.cliente); n != 234 { // 312 - 78
		t.Fatalf("antes de vencer: %d", n)
	}
	rodaTempo(t, h, relogioFixo(t).AddDate(0, 12, 12)) // depois de A vencer e antes de B
	// o estorno saiu do lote B: o lote A vence inteiro (156) e sobram os 78 do lote B
	if n := saldoPontos(t, c, x.cliente); n != 78 {
		t.Fatalf("expiração do lote certo: %d", n)
	}
	conferirLivro(t, h, c, x.cliente)
}

func TestFidelidadePontosVencidosNaoSaoResgataveis(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Fidelidade Vencidos")
	x := montarVendas(t, c)
	ligarFidelidade(t, c, x.b.loja, map[string]any{"pontos_por_real": "10"})
	// A venda antiga já nasceria vencida e não rende pontos (ganharVenda); o lote que venceu sem a rotina ter rodado se prepara no banco:
	// 1560 pontos de hoje, com a validade empurrada para o passado.
	vendaPontos(t, c, x, "10", map[string]any{})
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE fidelidade_movimentos SET expira_em = $1::date WHERE tipo = 'ganho' AND expira_em IS NOT NULL`, diaRelogio(-30)); err != nil {
		t.Fatal(err)
	}
	r := c.do("GET", "/v1/clientes/"+x.cliente+"/fidelidade", nil)
	expect(t, r, 200)
	if r.M()["saldo"].(float64) != 1560 || r.M()["disponivel"].(float64) != 0 {
		t.Fatalf("saldo x disponível: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/clientes/"+x.cliente+"/fidelidade/resgatar", map[string]any{"loja_id": x.b.loja, "pontos": 100}), 409)
}

// FID-01: o agente só pede o resgate; os pontos saem e o vale nasce quando uma pessoa aprova na fila (dinheiro a favor do cliente, regra 9).
func TestFidelidadeResgateMCPSoPelaAprovacao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Fidelidade MCP")
	x := montarVendas(t, c)
	ligarFidelidade(t, c, x.b.loja, nil)
	vendaPontos(t, c, x, "10", map[string]any{}) // 156 pontos
	if n := saldoPontos(t, c, x.cliente); n != 156 {
		t.Fatalf("ganho: %d", n)
	}
	args := map[string]any{"cliente_id": x.cliente, "loja_id": x.b.loja, "pontos": 100}

	ag, _ := novoAgente(t, h, c, "Agente resgate")
	pedido := pendenteDe(t, ag.chama("resgatar_pontos_fidelidade", args))
	if n := saldoPontos(t, c, x.cliente); n != 156 {
		t.Fatalf("os pontos não podem sair antes da aprovação: %d", n)
	}
	expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/rejeitar", map[string]any{"motivo": "Teste sem resgate"}), 200)
	if n := saldoPontos(t, c, x.cliente); n != 156 {
		t.Fatalf("pedido rejeitado não resgata: %d", n)
	}
	pedido = pendenteDe(t, ag.chama("resgatar_pontos_fidelidade", args))
	aprovarPedidoMCP(t, c, pedido)
	if n := saldoPontos(t, c, x.cliente); n != 56 {
		t.Fatalf("aprovado: saldo %d, queria 56", n)
	}
	var origem string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT origem FROM vales_compra WHERE cliente_id = $1`, x.cliente).Scan(&origem); err != nil || origem != "fidelidade" {
		t.Fatalf("vale do resgate: %q %v", origem, err)
	}
	conferirLivro(t, h, c, x.cliente)

	// chave só de leitura não abre pedido
	leitor, _ := novoAgente(t, h, c, "Leitor resgate", "mcp:read")
	if res := leitor.chama("resgatar_pontos_fidelidade", args); !res.IsError {
		t.Fatalf("chave só de leitura não resgata: %s", textoMCP(res))
	}
}

// FID-01: só a venda a partir do dia em que o programa foi ligado rende pontos; ligar de novo reinicia a data (decisão de 17/12/2026).
func TestFidelidadeSoPontuaDepoisDeLigarOPrograma(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Fidelidade AtivoDesde")
	x := montarVendas(t, c)
	loja := x.b.loja
	desde := func() string { return lista(t, c, "/v1/fidelidade/config")[0]["ativo_desde"].(string) }
	if desde() != "" {
		t.Fatalf("nunca ligado: ativo_desde vazio, veio %q", desde())
	}
	// venda de antes de ligar o programa (programa desligado: nada), depois reeditada e com a situação trocada, já com o programa ligado
	velha := vendaPontos(t, c, x, "10", map[string]any{"data": diaRelogio(-1)})
	ligarFidelidade(t, c, loja, nil)
	if desde() != diaRelogio(0) {
		t.Fatalf("ativo_desde = %q, queria hoje %q", desde(), diaRelogio(0))
	}
	editar := func(id, data, qtd string) {
		t.Helper()
		expect(t, c.do("PUT", "/v1/vendas/"+id, map[string]any{"cliente_id": x.cliente, "data": data, "itens": []map[string]any{{"item_id": x.arroz, "quantidade": qtd}}}), 200)
	}
	editar(velha["id"].(string), diaRelogio(-1), "5")
	if n := saldoPontos(t, c, x.cliente); n != 0 {
		t.Fatalf("venda antiga reeditada depois de ligar não rende pontos: %d", n)
	}
	expect(t, c.do("PUT", "/v1/vendas/"+velha["id"].(string)+"/situacao", map[string]any{"situacao_id": x.sitVen["Cancelada"]}), 200)
	expect(t, c.do("PUT", "/v1/vendas/"+velha["id"].(string)+"/situacao", map[string]any{"situacao_id": x.sitVen["Concretizada"]}), 200)
	if n := saldoPontos(t, c, x.cliente); n != 0 {
		t.Fatalf("reativar a venda antiga não rende pontos: %d", n)
	}
	// venda de hoje (a partir da ativação) rende; cancelar estorna o que rendeu
	nova := vendaPontos(t, c, x, "10", map[string]any{})
	if n := saldoPontos(t, c, x.cliente); n != 156 {
		t.Fatalf("venda a partir de ligar rende: %d", n)
	}
	// editar a venda antiga depois de a nova pontuar continua sem render nada
	editar(velha["id"].(string), diaRelogio(-1), "7")
	if n := saldoPontos(t, c, x.cliente); n != 156 {
		t.Fatalf("a venda antiga segue sem pontos: %d", n)
	}
	expect(t, c.do("PUT", "/v1/vendas/"+nova["id"].(string)+"/situacao", map[string]any{"situacao_id": x.sitVen["Cancelada"]}), 200)
	if n := saldoPontos(t, c, x.cliente); n != 0 {
		t.Fatalf("o cancelamento estorna o que a venda rendeu: %d", n)
	}

	// desligar mantém a data; ligar de novo grava outra vez
	ativoDesde(t, h, diaRelogio(-10))
	ligarFidelidade(t, c, loja, map[string]any{"ativo": true, "avisar_dias": 20}) // ligado -> ligado: mantém
	if desde() != diaRelogio(-10) {
		t.Fatalf("salvar com o programa ligado não mexe na data: %q", desde())
	}
	ligarFidelidade(t, c, loja, map[string]any{"ativo": false})
	if desde() != diaRelogio(-10) {
		t.Fatalf("desligar mantém a data: %q", desde())
	}
	ligarFidelidade(t, c, loja, nil)
	if desde() != diaRelogio(0) {
		t.Fatalf("desligado -> ligado grava de novo: %q", desde())
	}
	// uma venda do intervalo em que o programa esteve ligado antes, agora anterior à nova ativação, não pontua
	vendaPontos(t, c, x, "10", map[string]any{"data": diaRelogio(-5)})
	if n := saldoPontos(t, c, x.cliente); n != 0 {
		t.Fatalf("venda anterior à nova ativação não rende: %d", n)
	}
	conferirLivro(t, h, c, x.cliente)
}
