package app_test

// tetos-57 (L8): os tetos de pagamentos no dia e de compras no mês também se liberam por aprovação remota, pela mesma alçada.

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// cen57 são duas pessoas: a compra ou paga (e pede), a outra aprova. O dono configura.
type cen57 struct {
	cenario56
	al   cenarioAlcada
	a, b pessoa56
}

func montar57(t *testing.T, nome string, permsA []string) cen57 {
	t.Helper()
	permsA = append(slices.Clone(permsA), "alcada.solicitar")
	x := montar56(t, nome, permsA)
	k := cen57{cenario56: x, al: montarAlcada(t, x.admin), a: x.a}
	k.b.c, k.b.id = x.pessoa(t, "Aprova57", append(slices.Clone(permsA), "alcada.aprovar", "alcada.ver"))
	return k
}

func (k cen57) compraAberta(t *testing.T, c *client, qtd string) string {
	t.Helper()
	r := c.do("POST", "/v1/compras-produtos", k.al.compra(k.al.emAberto, qtd))
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func (k cen57) lancar(c *client, id string) resp {
	return c.do("PUT", "/v1/compras-produtos/"+id+"/situacao", map[string]any{"situacao_id": k.al.confirm})
}

func pedirTeto57(c *client, tipo, alvo string) resp {
	return c.do("POST", "/v1/aprovacoes", map[string]any{"tipo": tipo, "alvo_id": alvo, "motivo": "Passa do teto"})
}

func decidir57(c *client, id string) resp {
	return c.do("POST", "/v1/aprovacoes/"+id+"/aprovar", map[string]any{})
}

func situacao57(t *testing.T, c *client, tipo, alvo string) map[string]any {
	t.Helper()
	r := c.do("GET", "/v1/aprovacoes/situacao?tipo="+tipo+"&alvo_id="+alvo, nil)
	expect(t, r, 200)
	return r.M()
}

func (k cen57) usadas(t *testing.T, alvo string) int {
	t.Helper()
	return contar8(t, k.h, `SELECT count(*) FROM aprovacoes WHERE alvo_id = $1::uuid AND teto_usada_em IS NOT NULL`, alvo)
}

// teto57 pede, aprova por b e devolve o id do pedido.
func (k cen57) aprovado(t *testing.T, tipo, alvo string) string {
	t.Helper()
	r := pedirTeto57(k.a.c, tipo, alvo)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, decidir57(k.b.c, id), 200)
	return id
}

func exigeCodigo57(t *testing.T, r resp, passo string) {
	t.Helper()
	if r.Status != 422 || camposDe(t, r)[codigoCampo] == "" {
		t.Fatalf("%s: esperava o pedido do código de gerente, veio %d: %s", passo, r.Status, r.Body)
	}
}

func TestAcessoTetos57Compra(t *testing.T) {
	k := montar57(t, "Tetos 57 Compra", perms56Compra)
	k.teto(t, k.a.id, comprMes56, 100, 800)
	grande := k.compraAberta(t, k.a.c, "20") // R$ 200, sem lançar

	// fora de «ativo» nada muda: não há o que pedir
	expect(t, pedirTeto57(k.a.c, "compra", grande), 409)
	k.modo(t, `{"compras":"ativo"}`)

	r := k.lancar(k.a.c, grande)
	exigeCodigo57(t, r, "lançar acima do teto")
	if !strings.Contains(camposDe(t, r)[codigoCampo], "aprovação de quem tem alçada") {
		t.Fatalf("a mensagem deveria apontar a aprovação remota: %s", r.Body)
	}
	if s := situacao57(t, k.a.c, "compra", grande); s["exigida"] != true || s["liberada"] != false || s["teto"] != "Teto mensal de compras" {
		t.Fatalf("situação antes de pedir: %v", s)
	}
	// abaixo do teto não há pedido
	expect(t, pedirTeto57(k.a.c, "compra", k.compraAberta(t, k.a.c, "5")), 409)

	r = pedirTeto57(k.a.c, "compra", grande)
	expect(t, r, 201)
	pedido := r.M()["id"].(string)
	if r.M()["teto"] != "Teto mensal de compras" {
		t.Fatalf("o pedido deveria dizer o que libera: %s", r.Body)
	}
	// o segundo pedido com o primeiro pendente devolve o mesmo
	r = pedirTeto57(k.a.c, "compra", grande)
	expect(t, r, 201)
	if r.M()["id"] != pedido {
		t.Fatalf("o pendente deveria ser reaproveitado: %s", r.Body)
	}
	exigeCodigo57(t, k.lancar(k.a.c, grande), "pendente não libera")

	expect(t, decidir57(k.b.c, pedido), 200)
	if s := situacao57(t, k.a.c, "compra", grande); s["liberada"] != true {
		t.Fatalf("aprovada deveria aparecer liberada: %v", s)
	}
	expect(t, k.lancar(k.a.c, grande), 200)
	if k.usadas(t, grande) != 1 || k.consumido(t, k.a.id, comprMes56) != 20000 {
		t.Fatalf("usadas %d, saldo %d", k.usadas(t, grande), k.consumido(t, k.a.id, comprMes56))
	}
	if n := contar8(t, k.h, `SELECT count(*) FROM audit_log WHERE entidade_id = $1::uuid AND acao = 'teto_liberado_aprovacao'`, grande); n != 1 {
		t.Fatalf("auditoria no documento: %d", n)
	}
	// uma aprovação, uma operação: voltar a compra e lançar de novo pede outra
	expect(t, k.a.c.do("PUT", "/v1/compras-produtos/"+grande+"/situacao", map[string]any{"situacao_id": k.al.emAberto}), 200)
	exigeCodigo57(t, k.lancar(k.a.c, grande), "segunda vez com a mesma aprovação")
}

func TestAcessoTetos57CompraMudadaViradaETeto(t *testing.T) {
	k := montar57(t, "Tetos 57 Mudada", perms56Compra)
	k.teto(t, k.a.id, comprMes56, 100, 800)
	k.modo(t, `{"compras":"ativo"}`)
	rel := fixarRelogio56(t, 2026, 3, 10, 12, 0)

	// documento mudado depois da aprovação (mesmo total, outro fornecedor)
	mudada := k.compraAberta(t, k.a.c, "20")
	k.aprovado(t, "compra", mudada)
	outro := fornecedor(t, k.admin, "11444777000161", "Outro Fornecedor")
	corpo := k.al.compra(k.al.emAberto, "20")
	corpo["fornecedor_id"] = outro
	expect(t, k.a.c.do("PUT", "/v1/compras-produtos/"+mudada, corpo), 200)
	exigeCodigo57(t, k.lancar(k.a.c, mudada), "documento mudado")
	if k.usadas(t, mudada) != 0 {
		t.Fatal("a aprovação de outro conteúdo não se gasta")
	}

	// virada do mês: a aprovação de março não vale em abril; o pendente de março dá lugar a um novo
	virada := k.compraAberta(t, k.a.c, "20")
	k.aprovado(t, "compra", virada)
	pendente := k.compraAberta(t, k.a.c, "20")
	r := pedirTeto57(k.a.c, "compra", pendente)
	expect(t, r, 201)
	marco := r.M()["id"]
	rel.agora = rel.agora.AddDate(0, 1, 0)
	exigeCodigo57(t, k.lancar(k.a.c, virada), "período virado")
	r = pedirTeto57(k.a.c, "compra", pendente)
	expect(t, r, 201)
	if r.M()["id"] == marco {
		t.Fatalf("o pedido do mês passado não serve para este: %s", r.Body)
	}

	// o consumo sobe entre a aprovação e a execução: o documento aprovado passa, até o teto máximo
	entre := k.compraAberta(t, k.a.c, "20")
	k.aprovado(t, "compra", entre)
	expect(t, k.a.c.do("POST", "/v1/compras-produtos", comGerente56(k.al.compra(k.al.confirm, "30"), true)), 201)
	expect(t, k.lancar(k.a.c, entre), 200)
	// acima do teto máximo nem a aprovação libera
	alem := k.compraAberta(t, k.a.c, "20")
	r = pedirTeto57(k.a.c, "compra", alem) // 500 + 200 ≤ 800
	expect(t, r, 201)
	expect(t, decidir57(k.b.c, r.M()["id"].(string)), 200)
	expect(t, k.a.c.do("POST", "/v1/compras-produtos", comGerente56(k.al.compra(k.al.confirm, "20"), true)), 201)
	r = k.lancar(k.a.c, alem) // 700 + 200 > 800
	if r.Status != 409 || !strings.Contains(string(r.Body), "limite-negado") || k.usadas(t, alem) != 0 {
		t.Fatalf("o teto máximo continua sem liberação: %d %s", r.Status, r.Body)
	}
}

// Quem pede não aprova; o comprador não aprova o teto dele; quem aprovou não gasta a própria aprovação; o recebimento de outra pessoa
// usa a aprovação da compra.
func TestAcessoTetos57QuemAprova(t *testing.T) {
	k := montar57(t, "Tetos 57 Quem", append(slices.Clone(perms56Compra), "alcada.aprovar", "alcada.ver"))
	k.teto(t, k.a.id, comprMes56, 100, 800)
	k.teto(t, k.b.id, comprMes56, 100, 800)
	k.modo(t, `{"compras":"ativo"}`)
	id := k.compraAberta(t, k.a.c, "20")
	r := pedirTeto57(k.a.c, "compra", id)
	expect(t, r, 201)
	pedido := r.M()["id"].(string)
	expect(t, decidir57(k.a.c, pedido), 403)
	expect(t, decidir57(k.b.c, pedido), 200)
	exigeCodigo57(t, k.lancar(k.b.c, id), "quem aprovou usando a própria aprovação")
	if k.usadas(t, id) != 0 {
		t.Fatal("a aprovação continua para quem pediu")
	}
	// b recebe a mercadoria: o teto é o de a (comprador) e a aprovação é a da compra
	expect(t, k.b.c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", map[string]any{"restante": true}), 201)
	if k.usadas(t, id) != 1 || k.consumido(t, k.a.id, comprMes56) != 20000 {
		t.Fatalf("recebimento: usadas %d, saldo %d", k.usadas(t, id), k.consumido(t, k.a.id, comprMes56))
	}

	// pedido por outra pessoa sobre a compra de a: a (comprador) não aprova
	outra := k.compraAberta(t, k.a.c, "20")
	r = pedirTeto57(k.b.c, "compra", outra)
	expect(t, r, 201)
	expect(t, decidir57(k.a.c, r.M()["id"].(string)), 403)
}

func TestAcessoTetos57Pagamento(t *testing.T) {
	k := montar57(t, "Tetos 57 Pagar", perms56Fin)
	fin := k.al.fin
	k.teto(t, k.a.id, pagDia56, 60, 1000)
	conta := k.conta(t, fin, "200,00", nil)
	paga := func(v string) resp {
		return k.a.c.do("POST", "/v1/financeiro/contas-a-pagar/"+conta+"/baixas", map[string]any{"valor": v})
	}
	expect(t, pedirTeto57(k.a.c, "pagamento", conta), 409) // compat
	k.modo(t, `{"financeiro":"ativo"}`)

	exigeCodigo57(t, paga("80"), "acima do teto do dia")
	if s := situacao57(t, k.a.c, "pagamento", conta); s["exigida"] != true || s["teto"] != "Pagamentos no dia" {
		t.Fatalf("situação: %v", s)
	}
	k.aprovado(t, "pagamento", conta)

	// duas baixas ao mesmo tempo com uma liberação: só uma passa
	respostas := make(chan resp, 2)
	for range 2 {
		go func() { respostas <- paga("80") }()
	}
	um, dois := <-respostas, <-respostas
	if um.Status > dois.Status {
		um, dois = dois, um
	}
	expect(t, um, 200)
	exigeCodigo57(t, dois, "a segunda ao mesmo tempo")
	if k.usadas(t, conta) != 1 || k.consumido(t, k.a.id, pagDia56) != 8000 {
		t.Fatalf("usadas %d, saldo %d", k.usadas(t, conta), k.consumido(t, k.a.id, pagDia56))
	}
}

// O pedido do agente parado no teto tem a mesma saída no clique, e a compra criada ao aprovar o pedido do agente conta no teto de quem
// pediu quando é recebida.
func TestAcessoTetos57Agente(t *testing.T) {
	k := montar57(t, "Tetos 57 Agente", append(slices.Clone(perms56Compra), "config.chaves_api"))
	regrasMCP(t, k.admin, true, map[string]string{"vendas_compras": "pedir"})
	ligarLiberacao(t, k.admin, true)
	ag, _ := novoAgente(t, k.h, k.a.c, "Agente 57")
	k.teto(t, k.a.id, comprMes56, 100, 800)
	k.modo(t, `{"compras":"ativo"}`)

	// o agente cria a compra em aberto; o dono aprova: o comprador é quem pediu
	pedido := pendenteDe(t, ag.chama("lancar_compra", map[string]any{"tipo": "produto", "compra": k.al.compra(k.al.emAberto, "20")}))
	r := k.admin.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/aprovar", map[string]any{})
	expect(t, r, 200)
	if r.M()["estado"] != "aprovada" {
		t.Fatalf("criar em aberto: %s", r.Body)
	}
	var id, comprador string
	if err := k.h.db.Sys.QueryRow(context.Background(), `SELECT id::text, coalesce(comprador_id::text, '') FROM compras WHERE tenant_id = $1`, k.tenant).Scan(&id, &comprador); err != nil {
		t.Fatal(err)
	}
	if comprador != k.a.id {
		t.Fatalf("comprador = %q, esperava quem pediu (%s)", comprador, k.a.id)
	}
	exigeCodigo57(t, k.admin.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", map[string]any{"restante": true}), "recebimento conta para quem pediu")

	// o agente pede o lançamento: para no teto, e quem tem alçada libera no clique
	pedido = pendenteDe(t, ag.chama("trocar_situacao_compra", map[string]any{"id": id, "situacao_id": k.al.confirm}))
	r = k.admin.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/aprovar", map[string]any{})
	expect(t, r, 200)
	if r.M()["estado"] != "falhou" {
		t.Fatalf("o teto deveria barrar: %s", r.Body)
	}
	r = liberarMCP(k.admin, pedido)
	expect(t, r, 200)
	if r.M()["estado"] != "aprovada" || k.usadas(t, id) != 1 || k.consumido(t, k.a.id, comprMes56) != 20000 {
		t.Fatalf("liberar no clique: %s (usadas %d, saldo %d)", r.Body, k.usadas(t, id), k.consumido(t, k.a.id, comprMes56))
	}
}
