package app_test

// tetos-57 (L8): os tetos de pagamentos no dia e de compras no mês também se liberam por aprovação remota, pela mesma alçada.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"nitrous/api/internal/platform/br"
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

// auditado confere os dois lados da trilha: o documento que consumiu o teto (a compra, ou cada conta paga) aponta a aprovação, e a
// aprovação registra o uso.
func (k cen57) auditado(t *testing.T, pedido string) {
	t.Helper()
	if n := contar8(t, k.h, `SELECT count(*) FROM audit_log WHERE acao = 'teto_liberado_aprovacao' AND dados->>'aprovacao_id' = $1`, pedido); n == 0 {
		t.Fatal("a trilha do documento não aponta a aprovação")
	}
	if n := contar8(t, k.h, `SELECT count(*) FROM audit_log WHERE entidade = 'aprovacao' AND entidade_id = $1::uuid AND acao = 'teto_usado'`, pedido); n != 1 {
		t.Fatalf("a aprovação deveria registrar um uso, registrou %d", n)
	}
}

// doisTetos põe na pessoa os dois tetos de uma vez (a lista de limites é substituída inteira a cada gravação).
func (k cen57) doisTetos(t *testing.T) {
	t.Helper()
	expect(t, limites8(k.admin, "usuario", k.a.id, linha8(comprMes56, "valor", "100", "800"), linha8(pagDia56, "valor", "100", "800")), 200)
}

// pixSozinho confirma o pix na hora: a compra lançada com parcela vencida em pix é paga no ato.
func (k cen57) pixSozinho(t *testing.T) {
	t.Helper()
	pix := formasPorTipo(t, k.admin)["pix"]
	expect(t, k.admin.do("PUT", "/v1/financeiro/formas-pagamento/"+pix, map[string]any{"nome": "Pix", "tipo": "pix", "confirmacao_automatica": "sempre"}), 200)
}

func (k cen57) semAprovacaoGasta(t *testing.T, alvo string) {
	t.Helper()
	if n := contar8(t, k.h, `SELECT count(*) FROM aprovacoes WHERE alvo_id = $1::uuid AND estado = 'aprovada' AND consumida_em IS NULL`, alvo); n != 1 {
		t.Fatalf("a alçada comum deveria continuar valendo, restam %d", n)
	}
}

func mensagemCodigo57(t *testing.T, r resp, passo, parte string) {
	t.Helper()
	exigeCodigo57(t, r, passo)
	if msg := camposDe(t, r)[codigoCampo]; !strings.Contains(msg, parte) {
		t.Fatalf("%s: a mensagem deveria dizer %q: %s", passo, parte, msg)
	}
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
	// quem decide vê o que já foi usado, os limites e até quando vale
	resumo, _ := r.M()["teto_resumo"].(string)
	for _, parte := range []string{"Teto mensal de compras de ", "já usado R$ 0,00 · livre R$ 100,00 · máximo R$ 800,00 · com esta fica R$ 200,00", "Libera só esta operação, até "} {
		if !strings.Contains(resumo, parte) {
			t.Fatalf("resumo do teto sem %q: %q", parte, resumo)
		}
	}
	// o segundo pedido com o primeiro pendente devolve o mesmo
	r = pedirTeto57(k.a.c, "compra", grande)
	expect(t, r, 201)
	if r.M()["id"] != pedido {
		t.Fatalf("o pendente deveria ser reaproveitado: %s", r.Body)
	}
	exigeCodigo57(t, k.lancar(k.a.c, grande), "pendente não libera")

	expect(t, decidir57(k.b.c, pedido), 200)
	// quem pediu e quem aprovou veem a mesma coisa
	for quem, c := range map[string]*client{"quem pediu": k.a.c, "quem aprovou": k.b.c} {
		if s := situacao57(t, c, "compra", grande); s["liberada"] != true {
			t.Fatalf("%s deveria ver liberada: %v", quem, s)
		}
	}
	expect(t, k.lancar(k.a.c, grande), 200)
	if k.usadas(t, grande) != 1 || k.consumido(t, k.a.id, comprMes56) != 20000 {
		t.Fatalf("usadas %d, saldo %d", k.usadas(t, grande), k.consumido(t, k.a.id, comprMes56))
	}
	k.auditado(t, pedido)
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

// A liberação vale para o documento que vai ficar gravado: trocar o fornecedor, os itens ou o valor no mesmo salvar que lança a
// derruba, tanto a da compra quanto a do pagamento no ato; o mesmo conteúdo lançado pelo salvar passa.
func TestAcessoTetos57TrocaNoMesmoSalvar(t *testing.T) {
	k := montar57(t, "Tetos 57 Salvar", append(slices.Clone(perms56Compra), perms56Fin...))
	k.pixSozinho(t)
	k.doisTetos(t)
	outro := fornecedor(t, k.admin, "11444777000161", "Outro Fornecedor")

	k.modo(t, `{"compras":"ativo"}`)
	id := k.compraAberta(t, k.a.c, "20")
	pedido := k.aprovado(t, "compra", id)
	corpo := k.al.compra(k.al.confirm, "1")
	corpo["fornecedor_id"] = outro
	corpo["itens"] = []map[string]any{{"item_id": k.al.prod, "quantidade": "1", "custo_unit": "199,00"}}
	mensagemCodigo57(t, k.a.c.do("PUT", "/v1/compras-produtos/"+id, corpo), "trocar e lançar no mesmo salvar", "salve sem lançar")
	if k.usadas(t, id) != 0 || k.consumido(t, k.a.id, comprMes56) != 0 {
		t.Fatalf("nada deveria ter sido gasto: usadas %d, saldo %d", k.usadas(t, id), k.consumido(t, k.a.id, comprMes56))
	}
	expect(t, k.a.c.do("PUT", "/v1/compras-produtos/"+id, k.al.compra(k.al.confirm, "20")), 200)
	k.auditado(t, pedido)

	k.modo(t, `{"financeiro":"ativo"}`)
	m := k.al.compra(k.al.emAberto, "20")
	m["forma_pagamento"] = "avista"
	m["parcelas"] = []map[string]any{{"vencimento": "2026-11-12", "valor": "200,00", "forma": "pix"}}
	r := k.a.c.do("POST", "/v1/compras-produtos", m)
	expect(t, r, 201)
	paga := r.M()["id"].(string)
	k.aprovado(t, "pagamento", paga)
	original := m["fornecedor_id"]
	m["situacao_id"], m["fornecedor_id"] = k.al.confirm, outro
	mensagemCodigo57(t, k.a.c.do("PUT", "/v1/compras-produtos/"+paga, m), "trocar o fornecedor e pagar no mesmo salvar", "salve sem lançar")
	if k.usadas(t, paga) != 0 || k.consumido(t, k.a.id, pagDia56) != 0 {
		t.Fatalf("o dinheiro não saiu para o outro: usadas %d, saldo %d", k.usadas(t, paga), k.consumido(t, k.a.id, pagDia56))
	}
	m["fornecedor_id"] = original
	expect(t, k.a.c.do("PUT", "/v1/compras-produtos/"+paga, m), 200)
	if k.usadas(t, paga) != 1 || k.consumido(t, k.a.id, pagDia56) != 20000 {
		t.Fatalf("mesmo conteúdo: usadas %d, saldo %d", k.usadas(t, paga), k.consumido(t, k.a.id, pagDia56))
	}
}

// Compra paga no ato em duas parcelas: uma operação, uma liberação.
func TestAcessoTetos57Parcelas(t *testing.T) {
	k := montar57(t, "Tetos 57 Parcelas", append(slices.Clone(perms56Compra), perms56Fin...))
	k.pixSozinho(t)
	k.teto(t, k.a.id, pagDia56, 100, 800)
	k.modo(t, `{"financeiro":"ativo"}`)
	m := k.al.compra(k.al.emAberto, "40")
	m["forma_pagamento"] = "parcelado"
	m["parcelas"] = []map[string]any{{"vencimento": "2026-11-12", "valor": "200,00", "forma": "pix"}, {"vencimento": "2026-12-12", "valor": "200,00", "forma": "pix"}}
	r := k.a.c.do("POST", "/v1/compras-produtos", m)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	mensagemCodigo57(t, k.lancar(k.a.c, id), "parcelas sem liberação", "no documento salvo")
	pedido := k.aprovado(t, "pagamento", id)
	expect(t, k.lancar(k.a.c, id), 200)
	if k.usadas(t, id) != 1 || k.consumido(t, k.a.id, pagDia56) != 40000 {
		t.Fatalf("usadas %d, saldo %d", k.usadas(t, id), k.consumido(t, k.a.id, pagDia56))
	}
	k.auditado(t, pedido)
}

// Alçada comum junto com o teto: o uso do teto não gasta a aprovação, que continua valendo para o recebimento e a baixa seguintes.
func TestAcessoTetos57AlcadaEParcial(t *testing.T) {
	for _, comCodigo := range []bool{false, true} {
		k := montar57(t, fmt.Sprint("Tetos 57 Parcial ", comCodigo), perms56Compra)
		k.teto(t, k.a.id, comprMes56, 100, 800)
		k.modo(t, `{"compras":"ativo"}`)
		definirAlcada(t, k.admin, "compra", "100,00", true, nil)
		id := k.compraAberta(t, k.a.c, "20")
		k.aprovado(t, "compra", id)
		primeiro := comGerente56(map[string]any{"itens": []map[string]any{{"ordem": 1, "quantidade": "5"}}}, comCodigo)
		expect(t, k.a.c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", primeiro), 201)
		expect(t, k.a.c.do("POST", "/v1/compras-produtos/"+id+"/recebimentos", map[string]any{"restante": true}), 201)
		if k.consumido(t, k.a.id, comprMes56) != 20000 {
			t.Fatalf("o total conta uma vez: %d", k.consumido(t, k.a.id, comprMes56))
		}
		k.semAprovacaoGasta(t, id)
	}

	k := montar57(t, "Tetos 57 Duas Baixas", perms56Fin)
	k.teto(t, k.a.id, pagDia56, 100, 800)
	k.modo(t, `{"financeiro":"ativo"}`)
	definirAlcada(t, k.admin, "pagamento", "100,00", true, nil)
	conta := k.conta(t, k.al.fin, "200,00", nil)
	paga := func(v string, codigo bool) resp {
		return k.a.c.do("POST", "/v1/financeiro/contas-a-pagar/"+conta+"/baixas", comGerente56(map[string]any{"valor": v}, codigo))
	}
	k.aprovado(t, "pagamento", conta)
	expect(t, paga("150,00", false), 200)
	// a alçada continua aprovada (senão seria 409); o teto já foi usado e pede outra liberação ou o código
	exigeCodigo57(t, paga("50,00", false), "segunda baixa")
	expect(t, paga("50,00", true), 200)
	if k.consumido(t, k.a.id, pagDia56) != 20000 {
		t.Fatalf("saldo %d", k.consumido(t, k.a.id, pagDia56))
	}
}

// Com N de M, o primeiro voto ainda não libera e não abre um segundo pedido.
func TestAcessoTetos57SegundaAprovacao(t *testing.T) {
	k := montar57(t, "Tetos 57 N de M", perms56Compra)
	k.teto(t, k.a.id, comprMes56, 100, 800)
	k.modo(t, `{"compras":"ativo"}`)
	expect(t, k.admin.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "compra", "limite": "100000,00", "ativo": true,
		"fluxo": map[string]any{"niveis": []map[string]any{{"quem": "permissao", "necessarios": 2}}}}), 200)
	id := k.compraAberta(t, k.a.c, "20")
	r := pedirTeto57(k.a.c, "compra", id)
	expect(t, r, 201)
	pedido := r.M()["id"].(string)
	r = decidir57(k.b.c, pedido)
	expect(t, r, 200)
	if r.M()["estado"] != "pendente" {
		t.Fatalf("um voto de dois: %s", r.Body)
	}
	exigeCodigo57(t, k.lancar(k.a.c, id), "com um voto")
	r = pedirTeto57(k.a.c, "compra", id)
	expect(t, r, 201)
	if r.M()["id"] != pedido {
		t.Fatalf("o pendente deveria ser o mesmo: %s", r.Body)
	}
	expect(t, decidir57(k.admin, pedido), 200)
	expect(t, k.lancar(k.a.c, id), 200)
	if k.usadas(t, id) != 1 {
		t.Fatalf("usadas %d", k.usadas(t, id))
	}
}

// O teto do dia vira: a liberação e o pedido de ontem não servem hoje.
func TestAcessoTetos57ViradaDoDia(t *testing.T) {
	k := montar57(t, "Tetos 57 Dia", perms56Fin)
	k.teto(t, k.a.id, pagDia56, 60, 1000)
	k.modo(t, `{"financeiro":"ativo"}`)
	rel := fixarRelogio56(t, 2026, 3, 10, 12, 0)
	aprovada, pendente := k.conta(t, k.al.fin, "200,00", nil), k.conta(t, k.al.fin, "200,00", nil)
	antiga := k.aprovado(t, "pagamento", aprovada)
	r := pedirTeto57(k.a.c, "pagamento", pendente)
	expect(t, r, 201)
	ontem := r.M()["id"]
	rel.agora = rel.agora.AddDate(0, 0, 1)
	exigeCodigo57(t, k.a.c.do("POST", "/v1/financeiro/contas-a-pagar/"+aprovada+"/baixas", map[string]any{"valor": "200,00"}), "liberação de ontem")
	if k.usadas(t, aprovada) != 0 {
		t.Fatal("a liberação de ontem não se gasta")
	}
	for alvo, velho := range map[string]any{aprovada: antiga, pendente: ontem} {
		r = pedirTeto57(k.a.c, "pagamento", alvo)
		expect(t, r, 201)
		if r.M()["id"] == velho {
			t.Fatalf("o de ontem não serve hoje: %s", r.Body)
		}
	}
}

// A liberação de pagamento é de quem pediu: outra pessoa não a gasta, nem herda o pedido pendente, e pode pedir a própria.
func TestAcessoTetos57PagamentoDeOutraPessoa(t *testing.T) {
	k := montar57(t, "Tetos 57 Outra", perms56Fin)
	c, cid := k.pessoa(t, "Gama57", append(slices.Clone(perms56Fin), "alcada.solicitar"))
	k.teto(t, k.a.id, pagDia56, 60, 1000)
	k.teto(t, cid, pagDia56, 10, 1000)
	k.modo(t, `{"financeiro":"ativo"}`)
	conta := k.conta(t, k.al.fin, "200,00", nil)
	paga := func() resp {
		return c.do("POST", "/v1/financeiro/contas-a-pagar/"+conta+"/baixas", map[string]any{"valor": "200,00"})
	}
	r := pedirTeto57(k.a.c, "pagamento", conta)
	expect(t, r, 201)
	doA := r.M()["id"].(string)
	r = pedirTeto57(c, "pagamento", conta)
	if r.Status != 409 || !strings.Contains(string(r.Body), "libera só para essa pessoa") {
		t.Fatalf("pendente de outra pessoa: %d %s", r.Status, r.Body)
	}
	expect(t, decidir57(k.b.c, doA), 200)
	if s := situacao57(t, c, "pagamento", conta); s["liberada"] != false {
		t.Fatalf("a liberação de outra pessoa não aparece como de quem olha: %v", s)
	}
	if s := situacao57(t, k.b.c, "pagamento", conta); s["liberada"] != true {
		t.Fatalf("quem aprovou vê o que liberou: %v", s)
	}
	exigeCodigo57(t, paga(), "liberação de outra pessoa")
	if k.usadas(t, conta) != 0 {
		t.Fatal("a liberação continua para quem pediu")
	}
	r = pedirTeto57(c, "pagamento", conta)
	expect(t, r, 201)
	if r.M()["id"] == doA {
		t.Fatalf("esperava um pedido novo: %s", r.Body)
	}
	expect(t, decidir57(k.b.c, r.M()["id"].(string)), 200)
	expect(t, paga(), 200)
	if k.usadas(t, conta) != 1 || k.consumido(t, cid, pagDia56) != 20000 {
		t.Fatalf("usadas %d, saldo %d", k.usadas(t, conta), k.consumido(t, cid, pagDia56))
	}
}

// A mensagem só oferece a aprovação à distância onde ela pode mesmo ser pedida e usada.
func TestAcessoTetos57Saidas(t *testing.T) {
	k := montar57(t, "Tetos 57 Saidas", append(slices.Clone(perms56Compra), perms56Fin...))
	k.doisTetos(t)
	k.modo(t, `{"financeiro":"ativo","compras":"ativo"}`)
	fin := k.al.fin

	mensagemCodigo57(t, k.a.c.do("POST", "/v1/financeiro/contas-a-pagar", fin.pagar(map[string]any{"valor": "200,00", "forma_pagamento_id": fin.din,
		"pago": true, "data_pagamento": br.Hoje()})), "conta nova já paga", "salve sem pagar")
	mensagemCodigo57(t, k.a.c.do("POST", "/v1/compras-produtos", k.al.compra(k.al.confirm, "20")), "compra nova já lançada", "salve sem lançar")

	r := k.a.c.do("POST", "/v1/compras-produtos", k.al.compra(k.al.confirm, "5"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	mensagemCodigo57(t, k.a.c.do("PUT", "/v1/compras-produtos/"+id, k.al.compra(k.al.confirm, "20")), "edição de compra que já conta", "só o código do gerente libera")
	expect(t, pedirTeto57(k.a.c, "compra", id), 409)

	forn := fornecedor(t, k.admin, "11444777000161", "Adiantado Fornecedor")
	r = k.a.c.do("POST", "/v1/financeiro/adiantamentos", map[string]any{"fornecedor_id": forn, "valor": "200,00",
		"forma_pagamento_id": fin.din, "conta_bancaria_id": fin.conta2})
	exigeCodigo57(t, r, "adiantamento")
	if msg := camposDe(t, r)[codigoCampo]; strings.Contains(msg, "aprovação") {
		t.Fatalf("adiantamento só tem o código: %s", msg)
	}

	// a devolução de um crédito de cliente tem documento: dá para pedir nele e usar
	r = k.admin.do("POST", "/v1/clientes", clientePJ("11222333000181", "Cliente Credor"))
	expect(t, r, 201)
	r = k.admin.do("POST", "/v1/financeiro/creditos-cliente", map[string]any{"cliente_id": r.M()["id"], "valor": "200,00", "data": br.Hoje(),
		"conta_bancaria_id": fin.conta, "forma_pagamento_id": fin.din})
	expect(t, r, 201)
	credito := r.M()["id"].(string)
	devolve := func() resp {
		return k.a.c.do("POST", "/v1/financeiro/creditos-cliente/"+credito+"/devolver", map[string]any{"valor": "150,00"})
	}
	mensagemCodigo57(t, devolve(), "devolução sem liberação", "no documento salvo")
	k.aprovado(t, "pagamento", credito)
	expect(t, devolve(), 200)
	if k.usadas(t, credito) != 1 {
		t.Fatalf("devolução: usadas %d", k.usadas(t, credito))
	}
}

// Acima do máximo nada libera, e a resposta diz o que fazer.
func TestAcessoTetos57AcimaDoMaximo(t *testing.T) {
	k := montar57(t, "Tetos 57 Maximo", append(slices.Clone(perms56Compra), perms56Fin...))
	k.doisTetos(t)
	k.modo(t, `{"financeiro":"ativo","compras":"ativo"}`)
	compra := k.compraAberta(t, k.a.c, "90")
	conta := k.conta(t, k.al.fin, "900,00", nil)
	for _, x := range []struct{ tipo, alvo, texto string }{
		{"compra", compra, "A compra excede o máximo do teto mensal de compras (ficaria em R$ 900,00; máximo R$ 800,00): nem aprovação nem código do gerente liberam. Diminua o valor, aguarde o próximo mês ou solicite ao responsável pelos limites para aumentar o teto."},
		{"pagamento", conta, "O pagamento excede o máximo do teto de pagamentos no dia (ficaria em R$ 900,00; máximo R$ 800,00): nem aprovação nem código do gerente liberam. Diminua o valor, aguarde até amanhã ou solicite ao responsável pelos limites para aumentar o teto."},
	} {
		r := pedirTeto57(k.a.c, x.tipo, x.alvo)
		if r.Status != 409 || !strings.Contains(string(r.Body), x.texto) {
			t.Fatalf("%s: %d %s", x.tipo, r.Status, r.Body)
		}
		if s := situacao57(t, k.a.c, x.tipo, x.alvo); s["teto_negado"] != x.texto || s["liberada"] != false {
			t.Fatalf("%s: situação %v", x.tipo, s)
		}
	}
}

// O teto do comprador é dele (revisão 57): não barra a alçada de outra pessoa, não aparece como se fosse dela e a aprovação comum
// que ela tem basta para lançar.
func TestAcessoTetos57TetoDoComprador(t *testing.T) {
	// a é o comprador (teto livre 100, máximo 800, quando teto); b não tem teto; a alçada de compra é de R$ 100,00
	montar := func(t *testing.T, nome string, teto bool) cen57 {
		k := montar57(t, nome, perms56Compra)
		if teto {
			k.teto(t, k.a.id, comprMes56, 100, 800)
		}
		k.modo(t, `{"compras":"ativo"}`)
		definirAlcada(t, k.admin, "compra", "100,00", true, nil)
		return k
	}
	aprovaEAdmin := func(t *testing.T, k cen57, alvo string) {
		t.Helper()
		r := pedirTeto57(k.b.c, "compra", alvo)
		expect(t, r, 201)
		expect(t, decidir57(k.admin, r.M()["id"].(string)), 200)
	}

	for nome, teto := range map[string]bool{"AcimaDoMaximoDoComprador": true, "SemTeto": false} {
		t.Run(nome, func(t *testing.T) {
			k := montar(t, "Tetos 57 "+nome, teto)
			id := k.compraAberta(t, k.a.c, "90") // R$ 900
			if s := situacao57(t, k.b.c, "compra", id); s["teto"] != nil || s["teto_negado"] != nil || s["exigida"] != true {
				t.Fatalf("o máximo do comprador não é o de b: %v", s)
			}
			aprovaEAdmin(t, k, id)
			expect(t, k.lancar(k.b.c, id), 200)
			if teto { // o próprio comprador segue barrado
				r := pedirTeto57(k.a.c, "compra", k.compraAberta(t, k.a.c, "90"))
				if r.Status != 409 || !strings.Contains(string(r.Body), "excede o máximo") {
					t.Fatalf("o máximo de a: %d %s", r.Status, r.Body)
				}
			}
		})
	}

	t.Run("AcimaDoLivreDoComprador", func(t *testing.T) {
		k := montar(t, "Tetos 57 Livre Comprador", true)
		ve, _ := k.pessoa(t, "Ve57", []string{"estoque.compras.ver", "alcada.solicitar"})
		id := k.compraAberta(t, k.a.c, "20") // R$ 200
		if s := situacao57(t, k.b.c, "compra", id); s["teto"] != "Teto mensal de compras" || s["teto_de"] != "do comprador" || s["liberada"] != false {
			t.Fatalf("o teto é do comprador: %v", s)
		}
		if s := situacao57(t, k.a.c, "compra", id); s["teto_de"] != nil {
			t.Fatalf("para o comprador o teto é o dele: %v", s)
		}
		r := pedirTeto57(k.b.c, "compra", id)
		expect(t, r, 201)
		pedido := r.M()["id"].(string)
		if resumo, _ := r.M()["teto_resumo"].(string); r.M()["teto"] != "Teto mensal de compras do comprador" || !strings.Contains(resumo, "do comprador") ||
			!strings.Contains(resumo, "alçada desta compra") {
			t.Fatalf("quem decide precisa ver de quem é o teto e o que libera: %s", r.Body)
		}
		// o consumo e os limites do comprador: só para quem decide, quem pediu e o próprio comprador
		resumoDe := func(c *client) string {
			ap, _ := situacao57(t, c, "compra", id)["aprovacao"].(map[string]any)
			s, _ := ap["teto_resumo"].(string)
			return s
		}
		for quem, c := range map[string]*client{"quem decide": k.admin, "quem pediu": k.b.c, "o comprador": k.a.c} {
			if resumoDe(c) == "" {
				t.Fatalf("%s deveria ver o resumo do teto", quem)
			}
		}
		if s := resumoDe(ve); s != "" {
			t.Fatalf("quem só consulta não vê o resumo do teto: %q", s)
		}
		// pedir de novo devolve o pedido que já está aberto, sem o resumo
		r = pedirTeto57(ve, "compra", id)
		expect(t, r, 201)
		if r.M()["id"] != pedido || r.M()["teto_resumo"] != nil {
			t.Fatalf("o pedido devolvido a quem só consulta não leva o resumo: %s", r.Body)
		}
		expect(t, decidir57(k.admin, pedido), 200)
		if s := situacao57(t, k.b.c, "compra", id); s["liberada"] != true {
			t.Fatalf("depois de aprovada: %v", s)
		}
		expect(t, k.lancar(k.b.c, id), 200)
	})

	// o comprador já pediu e hoje passa do máximo: a tela de outra pessoa segue com o que ela pode fazer
	t.Run("PedidoDeQuemPassouDoMaximo", func(t *testing.T) {
		k := montar(t, "Tetos 57 Pediu E Passou", true)
		id := k.compraAberta(t, k.a.c, "20")
		expect(t, pedirTeto57(k.a.c, "compra", id), 201)
		k.teto(t, k.a.id, comprMes56, 100, 150)
		if s := situacao57(t, k.a.c, "compra", id); s["teto_negado"] == nil {
			t.Fatalf("o comprador segue barrado: %v", s)
		}
		if s := situacao57(t, k.b.c, "compra", id); s["teto_negado"] != nil || s["teto"] != nil || s["exigida"] != true {
			t.Fatalf("o máximo de quem pediu não é o de b: %v", s)
		}
		expect(t, pedirTeto57(k.b.c, "compra", id), 201)
	})

	t.Run("AprovacaoComumQueJaTinha", func(t *testing.T) {
		k := montar(t, "Tetos 57 Comum Antes", false)
		id := k.compraAberta(t, k.a.c, "20")
		aprovaEAdmin(t, k, id)
		k.teto(t, k.a.id, comprMes56, 100, 800) // o comprador ganhou o teto depois
		if s := situacao57(t, k.b.c, "compra", id); s["liberada"] != true || s["teto_de"] != "do comprador" {
			t.Fatalf("a aprovação comum basta para b lançar: %v", s)
		}
		expect(t, k.lancar(k.b.c, id), 200)
	})
}
