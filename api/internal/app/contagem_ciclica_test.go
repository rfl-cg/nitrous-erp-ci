package app_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/eventos"
)

// EST-01: contagem cíclica. A Curva ABC é fixada (Service.ClasseABC) para provar a escolha: classe A a cada 30 dias, B a cada 90,
// C a cada 180, divergência da última contagem e saldo negativo de novo depois de 14 dias, e nada repetido dentro da frequência.

type cenarioCiclica struct {
	cenarioContagem
	tenant uuid.UUID
	numero int
}

func montarCiclica(t *testing.T, h *harness, nome string) *cenarioCiclica {
	t.Helper()
	x := &cenarioCiclica{cenarioContagem: montarContagem(t, h, nome), numero: 900}
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT tenant_id FROM lojas WHERE id = $1`, x.b.loja).Scan(&x.tenant); err != nil {
		t.Fatal(err)
	}
	return x
}

// contadoHa grava uma contagem fechada há `dias` dias com o ajuste do produto (0 = bateu).
func (x *cenarioCiclica) contadoHa(t *testing.T, item string, dias int, ajuste string) {
	t.Helper()
	ctx := context.Background()
	x.numero++
	id := uuid.New()
	if _, err := x.h.db.Sys.Exec(ctx, `INSERT INTO contagens (id, tenant_id, loja_id, numero, nome, status, iniciada_em, fechada_em)
		VALUES ($1, $2, $3, $4, 'Anterior', 'fechada', now() - make_interval(days => $5), now() - make_interval(days => $5))`, id, x.tenant, x.b.loja, x.numero, dias); err != nil {
		t.Fatal(err)
	}
	if _, err := x.h.db.Sys.Exec(ctx, `INSERT INTO contagem_itens (id, tenant_id, contagem_id, item_id, contado, ajuste, lancado) VALUES (gen_random_uuid(), $1, $2, $3, 1, $4::numeric, $4::numeric <> 0)`, x.tenant, id, item, ajuste); err != nil {
		t.Fatal(err)
	}
}

func (x *cenarioCiclica) sugestao(t *testing.T) map[string]any {
	t.Helper()
	r := x.c.do("GET", "/v1/contagens/ciclica", nil)
	expect(t, r, 200)
	return r.M()
}

func nomesDaRodada(sug map[string]any) []string {
	var out []string
	for _, i := range sug["itens"].([]any) {
		m := i.(map[string]any)
		out = append(out, fmt.Sprintf("%s:%s", m["nome"], m["motivo"]))
	}
	return out
}

func igual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestContagemCiclicaEscolheEOrdena(t *testing.T) {
	h := setup(t)
	x := montarCiclica(t, h, "Mercado Ciclica")
	ctx := context.Background()
	// O arroz do cenário (saldo 8, nunca contado) fica fora da rodada: o teste só olha os produtos dele.
	if _, err := h.db.Sys.Exec(ctx, `UPDATE itens SET ativo = false WHERE id = $1`, x.arroz); err != nil {
		t.Fatal(err)
	}
	p := func(nome string) string { return x.produto(t, nome, "5", "10") }
	a1, a2, a3 := p("A1 nunca"), p("A2 recente"), p("A3 vencido")
	b1, b2 := p("B1 recente"), p("B2 vencido")
	c1, c2 := p("C1 nunca"), p("C2 recente")
	d1, d2, n1 := p("D1 divergiu há 5 dias"), p("D2 divergiu há 20 dias"), p("N1 negativo")
	sem := p("S1 sem venda")
	// kit, produto-pai de variações e serviço nunca entram na rodada (só o produto que se conta na prateleira)
	kit, pai, serv := p("K1 kit"), p("V1 pai de variações"), p("Z1 serviço")
	for col, id := range map[string]string{"possui_composicao = true": kit, "possui_variacoes = true": pai, "tipo = 'servico', movimenta_estoque = false": serv} {
		if _, err := h.db.Sys.Exec(ctx, `UPDATE itens SET `+col+` WHERE id = $1`, id); err != nil {
			t.Fatal(err)
		}
	}
	classes := map[string]string{a1: "A", a2: "A", a3: "A", b1: "B", b2: "B", c1: "C", c2: "C", d1: "C", d2: "C", n1: "C"}
	h.app.Estoque.ClasseABC = func(context.Context, pgx.Tx, uuid.UUID) (map[uuid.UUID]string, error) {
		out := map[uuid.UUID]string{}
		for id, cl := range classes {
			out[uuid.MustParse(id)] = cl
		}
		return out, nil
	}
	t.Cleanup(func() { h.app.Estoque.ClasseABC = nil })
	x.contadoHa(t, a2, 10, "0")
	x.contadoHa(t, a3, 40, "0")
	x.contadoHa(t, b1, 60, "0")
	x.contadoHa(t, b2, 100, "0")
	x.contadoHa(t, c2, 100, "0")
	x.contadoHa(t, d1, 5, "-2")
	x.contadoHa(t, d2, 20, "1")
	if _, err := h.db.Sys.Exec(ctx, `UPDATE item_lojas SET atual = -3 WHERE item_id = $1 AND loja_id = $2`, n1, x.b.loja); err != nil {
		t.Fatal(err)
	}

	// desligada por padrão: nada é sugerido e nada pode ser gerado
	sug := x.sugestao(t)
	if sug["config"].(map[string]any)["ligado"] != false || len(sug["itens"].([]any)) != 0 {
		t.Fatalf("desligada por padrão: %v", sug)
	}
	expect(t, x.c.do("POST", "/v1/contagens/ciclica", map[string]any{}), 409)

	cfg := map[string]any{"ligado": true, "freq_a_dias": 30, "freq_b_dias": 90, "freq_c_dias": 180, "divergencia_dias": 14, "tamanho_rodada": 30}
	expect(t, x.c.do("PUT", "/v1/contagens/ciclica/config", cfg), 200)

	// C2 (contado há 100 dias, C = 180), A2, B1 e D1 (recontado há 5 dias, dentro dos 14) ficam de fora.
	want := []string{"N1 negativo:saldo_negativo", "D2 divergiu há 20 dias:divergencia", "A1 nunca:curva", "A3 vencido:curva", "B2 vencido:curva", "C1 nunca:curva", "S1 sem venda:curva"}
	sug = x.sugestao(t)
	if got := nomesDaRodada(sug); !igual(got, want) {
		t.Fatalf("rodada:\n got %v\nwant %v", got, want)
	}
	_ = sem
	if int(sug["vencidos"].(float64)) != len(want) {
		t.Fatalf("vencidos: %v", sug["vencidos"])
	}

	// tamanho da rodada: corta pela prioridade e informa quantos estão devendo
	cfg["tamanho_rodada"] = 3
	expect(t, x.c.do("PUT", "/v1/contagens/ciclica/config", cfg), 200)
	sug = x.sugestao(t)
	if got := nomesDaRodada(sug); !igual(got, want[:3]) || int(sug["vencidos"].(float64)) != len(want) {
		t.Fatalf("rodada de 3: %v vencidos %v", got, sug["vencidos"])
	}
	cfg["tamanho_rodada"] = 30
	expect(t, x.c.do("PUT", "/v1/contagens/ciclica/config", cfg), 200)

	// aceitar gera a contagem pelo fluxo da LX-08, com os produtos da rodada
	r := x.c.do("POST", "/v1/contagens/ciclica", map[string]any{})
	expect(t, r, 201)
	det := r.M()
	id := det["id"].(string)
	if len(det["sugeridos"].([]any)) != len(want) || det["status"] != "aberta" {
		t.Fatalf("contagem gerada: %v", det)
	}
	// uma contagem aberta segura a próxima rodada
	expect(t, x.c.do("POST", "/v1/contagens/ciclica", map[string]any{}), 409)
	if s := x.sugestao(t); s["contagem_aberta_id"] != id || len(s["itens"].([]any)) != 0 {
		t.Fatalf("com contagem aberta: %v", s)
	}
	// quem conta enxerga a rodada sem saldo
	r = x.contador.do("GET", "/v1/contagens/"+id+"/minhas", nil)
	expect(t, r, 200)
	semSaldo(t, "minhas", r.Body)
	if n := len(r.M()["rodada"].([]any)); n != len(want) {
		t.Fatalf("rodada de quem conta: %d", n)
	}

	// conta A1 (bateu) e fecha: o ajuste é o do fluxo comum e A1 não volta dentro dos 30 dias
	expect(t, x.ler(t, x.contador, id, a1, "5", nil), 201)
	expect(t, x.c.do("POST", "/v1/contagens/"+id+"/fechar", map[string]any{}), 200)
	got := nomesDaRodada(x.sugestao(t))
	for _, n := range got {
		if n == "A1 nunca:curva" {
			t.Fatalf("A1 acabou de ser contado e voltou: %v", got)
		}
	}
	if len(got) != len(want)-1 {
		t.Fatalf("depois de fechar: %v", got)
	}
	// aceitar só parte: um produto fora da rodada é recusado
	expect(t, x.c.do("POST", "/v1/contagens/ciclica", map[string]any{"item_ids": []string{a2}}), 422)
	expect(t, x.c.do("POST", "/v1/contagens/ciclica", map[string]any{"item_ids": []string{n1, d2}}), 201)
}

func TestContagemCiclicaPermissoesEMCP(t *testing.T) {
	h := setup(t)
	x := montarCiclica(t, h, "Mercado Ciclica Perm")
	// quem só conta não vê saldo, sugestão nem configuração
	expect(t, x.contador.do("GET", "/v1/contagens/ciclica", nil), 403)
	expect(t, x.contador.do("GET", "/v1/contagens/ciclica/config", nil), 403)
	expect(t, x.contador.do("PUT", "/v1/contagens/ciclica/config", map[string]any{"ligado": true, "freq_a_dias": 30, "freq_b_dias": 90, "freq_c_dias": 180, "divergencia_dias": 14, "tamanho_rodada": 30}), 403)
	expect(t, x.contador.do("POST", "/v1/contagens/ciclica", map[string]any{}), 403)
	// gerir sem ver não aceita a rodada que não pode ver
	soGerir := usuarioComLojas(t, h, x.c, "So gerir", []string{"estoque.contagens.gerir"}, []string{x.b.loja})
	expect(t, soGerir.do("POST", "/v1/contagens/ciclica", map[string]any{}), 403)
	expect(t, x.c.do("PUT", "/v1/contagens/ciclica/config", map[string]any{"ligado": true, "freq_a_dias": 0, "freq_b_dias": 90, "freq_c_dias": 180, "divergencia_dias": 14, "tamanho_rodada": 30}), 422)

	leitor, _ := novoAgente(t, h, x.c, "Agente leitor", "mcp:read")
	r := leitor.chama("sugestao_contagem_ciclica", map[string]any{})
	if r.IsError {
		t.Fatalf("sugestao_contagem_ciclica: %s", textoMCP(r))
	}
	lista, err := leitor.s.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range lista.Tools {
		if f.Name == "sugestao_contagem_ciclica" && (f.Annotations == nil || !f.Annotations.ReadOnlyHint) {
			t.Fatal("sugestao_contagem_ciclica tem de ser só leitura")
		}
	}
}

// O sino avisa uma vez por semana e por loja, só com a contagem cíclica ligada e sem contagem aberta.
func TestContagemCiclicaAvisoSemanal(t *testing.T) {
	h := setup(t)
	x := montarCiclica(t, h, "Mercado Ciclica Sino")
	preparaTempo(t, h)
	r := rodaTempo(t, h, relogioFixo(t))
	if r.Ciclica != 0 || len(eventosDe(t, h, x.tenant, eventos.ContagemCiclicaSugerida)) != 0 {
		t.Fatalf("desligada: nada de aviso: %d", r.Ciclica)
	}
	expect(t, x.c.do("PUT", "/v1/contagens/ciclica/config", map[string]any{"ligado": true, "freq_a_dias": 30, "freq_b_dias": 90, "freq_c_dias": 180, "divergencia_dias": 14, "tamanho_rodada": 30}), 200)
	novaRodada(t, h)
	if r := rodaTempo(t, h, relogioFixo(t)); r.Ciclica != 1 {
		t.Fatalf("ligada: um aviso: %d", r.Ciclica)
	}
	novaRodada(t, h)
	if r := rodaTempo(t, h, relogioFixo(t)); r.Ciclica != 0 {
		t.Fatalf("a mesma semana não repete: %d", r.Ciclica)
	}
	if n := len(eventosDe(t, h, x.tenant, eventos.ContagemCiclicaSugerida)); n != 1 {
		t.Fatalf("eventos: %d", n)
	}
	// semana seguinte, mas tudo contado há pouco: nada devendo, sem aviso
	x.contadoHa(t, x.arroz, 1, "0")
	novaRodada(t, h)
	if r := rodaTempo(t, h, relogioFixo(t).AddDate(0, 0, 8)); r.Ciclica != 0 {
		t.Fatalf("nada devendo: %d", r.Ciclica)
	}
	// com contagem aberta: sem aviso
	x.abrir(t, "Aberta")
	novaRodada(t, h)
	if r := rodaTempo(t, h, relogioFixo(t).AddDate(0, 0, 8)); r.Ciclica != 0 {
		t.Fatalf("com contagem aberta: %d", r.Ciclica)
	}
}

func TestIsolamentoContagemCiclica(t *testing.T) {
	h := setup(t)
	a := montarCiclica(t, h, "Mercado Ciclica Iso A")
	b := montarCiclica(t, h, "Mercado Ciclica Iso B")
	ctx := context.Background()
	cfg := map[string]any{"ligado": true, "freq_a_dias": 7, "freq_b_dias": 90, "freq_c_dias": 180, "divergencia_dias": 14, "tamanho_rodada": 5}
	expect(t, a.c.do("PUT", "/v1/contagens/ciclica/config", cfg), 200)
	// a configuração da A não vale para a B
	if r := b.c.do("GET", "/v1/contagens/ciclica/config", nil); r.M()["ligado"] != false || r.M()["freq_a_dias"].(float64) != 30 {
		t.Fatalf("B vê a configuração da A: %v", r.M())
	}
	expect(t, b.c.do("PUT", "/v1/contagens/ciclica/config", map[string]any{"loja_id": a.b.loja, "ligado": true, "freq_a_dias": 1, "freq_b_dias": 1, "freq_c_dias": 1, "divergencia_dias": 1, "tamanho_rodada": 1}), 422)
	expect(t, b.c.do("GET", "/v1/contagens/ciclica?loja_id="+a.b.loja, nil), 422)
	// a rodada aceita da A fica na A
	a.c.do("PUT", "/v1/contagens/ciclica/config", cfg)
	idA := a.abrir(t, "Da A")
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO contagem_sugeridos (tenant_id, contagem_id, item_id, motivo) VALUES ($1, $2, $3, 'curva')`, a.tenant, idA, a.arroz); err != nil {
		t.Fatal(err)
	}
	expect(t, b.c.do("GET", "/v1/contagens/"+idA, nil), 404)
	for _, tabela := range []string{"contagem_ciclica_config", "contagem_sugeridos"} {
		var n int
		if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s sem empresa: %d %v", tabela, n, err)
		}
	}
	// FK composta: tenant da B com contagem, produto ou loja da A
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO contagem_sugeridos (tenant_id, contagem_id, item_id, motivo) VALUES ($1, $2, $3, 'curva')`, b.tenant, idA, b.arroz); err == nil {
		t.Fatal("a FK composta (tenant_id, contagem_id) tem de recusar contagem de outra empresa")
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO contagem_sugeridos (tenant_id, contagem_id, item_id, motivo) VALUES ($1, $2, $3, 'curva')`, a.tenant, idA, b.arroz); err == nil {
		t.Fatal("a FK composta (tenant_id, item_id) tem de recusar produto de outra empresa")
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO contagem_ciclica_config (tenant_id, loja_id) VALUES ($1, $2)`, b.tenant, a.b.loja); err == nil {
		t.Fatal("a FK composta (tenant_id, loja_id) tem de recusar loja de outra empresa")
	}
}
