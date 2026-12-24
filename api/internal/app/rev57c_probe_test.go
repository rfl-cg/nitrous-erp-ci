package app_test

// Sondas da re-revisão independente do tetos-57. Só registram o que o servidor faz; não vão para o repositório.

import (
	"slices"
	"sync"
	"testing"
)

func log57c(t *testing.T, passo string, r resp) {
	t.Helper()
	t.Logf("SONDA %s => %d %.600s", passo, r.Status, r.Body)
}

// R1: comprador A acima do MÁXIMO, quem lança é B (sem teto) e precisa da alçada comum. Com o teto desligado (controle) e ligado.
func TestRev57cCompradorAcimaDoMaximoOutroLanca(t *testing.T) {
	for n, modo := range []string{`{"compras":"compat"}`, `{"compras":"ativo"}`} {
		k := montar57(t, "Rev57 R1 "+[]string{"compat", "ativo"}[n], perms56Compra)
		k.teto(t, k.a.id, comprMes56, 100, 800)
		k.modo(t, modo)
		definirAlcada(t, k.admin, "compra", "100,00", true, nil)
		id := k.compraAberta(t, k.a.c, "90")
		s := situacao57(t, k.b.c, "compra", id)
		t.Logf("SONDA R1 %s situacao de B: exigida=%v liberada=%v teto=%v negado=%v", modo, s["exigida"], s["liberada"], s["teto"], s["teto_negado"])
		log57c(t, "R1 "+modo+" B lança sem pedido", k.lancar(k.b.c, id))
		r := pedirTeto57(k.b.c, "compra", id)
		log57c(t, "R1 "+modo+" B pede a alçada comum", r)
		if r.Status == 201 {
			log57c(t, "R1 "+modo+" dono aprova", decidir57(k.admin, r.M()["id"].(string)))
			log57c(t, "R1 "+modo+" B lança aprovado", k.lancar(k.b.c, id))
		}
	}
}

// R2: B tem uma aprovação comum (teto não pedia nada dele): A passa só do livre. O que B vê e o que o pedido vira.
func TestRev57cCompradorAcimaDoLivreOutroLanca(t *testing.T) {
	k := montar57(t, "R2", perms56Compra)
	k.teto(t, k.a.id, comprMes56, 100, 800)
	k.modo(t, `{"compras":"ativo"}`)
	definirAlcada(t, k.admin, "compra", "100,00", true, nil)
	id := k.compraAberta(t, k.a.c, "20")
	s := situacao57(t, k.b.c, "compra", id)
	t.Logf("SONDA R2 situacao de B: exigida=%v liberada=%v teto=%v", s["exigida"], s["liberada"], s["teto"])
	r := pedirTeto57(k.b.c, "compra", id)
	log57c(t, "R2 B pede", r)
}

// R3: liberação de compra pedida por A e usada por C, que tem teto próprio; e C com máximo menor que a compra.
func TestRev57cOutroLancadorComTeto(t *testing.T) {
	for _, maximo := range []float64{1000, 150} {
		k := montar57(t, "R3", perms56Compra)
		c, cid := k.pessoa(t, "Gama57", perms56Compra)
		k.modo(t, `{"compras":"ativo"}`)
		expect(t, limites8(k.admin, "usuario", k.a.id, linha8(comprMes56, "valor", "100", "800")), 200)
		m := "1000"
		if maximo == 150 {
			m = "150"
		}
		expect(t, limites8(k.admin, "usuario", cid, linha8(comprMes56, "valor", "10", m)), 200)
		id := k.compraAberta(t, k.a.c, "20")
		k.aprovado(t, "compra", id)
		log57c(t, "R3 máximo de C "+m+": C lança com a liberação de A", k.lancar(c, id))
		t.Logf("SONDA R3 usadas=%d A=%d C=%d", k.usadas(t, id), k.consumido(t, k.a.id, comprMes56), k.consumido(t, cid, comprMes56))
	}
}

// R4: duas baixas parciais ao mesmo tempo com uma liberação só.
func TestRev57cDoisUsosAoMesmoTempo(t *testing.T) {
	k := montar57(t, "R4", perms56Fin)
	k.teto(t, k.a.id, pagDia56, 100, 800)
	k.modo(t, `{"financeiro":"ativo"}`)
	for i := 0; i < 3; i++ {
		conta := k.conta(t, k.al.fin, "400,00", nil)
		k.teto(t, k.a.id, pagDia56, 100, 8000)
		k.aprovado(t, "pagamento", conta)
		var wg sync.WaitGroup
		res := make([]resp, 2)
		for j := range res {
			wg.Add(1)
			go func() {
				defer wg.Done()
				res[j] = k.a.c.do("POST", "/v1/financeiro/contas-a-pagar/"+conta+"/baixas", map[string]any{"valor": "150,00"})
			}()
		}
		wg.Wait()
		t.Logf("SONDA R4.%d => %d %d usadas=%d", i, res[0].Status, res[1].Status, k.usadas(t, conta))
	}
}

// R5: parcelas trocadas (mesmo total) depois de aprovado, no mesmo salvar que lança; e antes dele.
func TestRev57cParcelasTrocadas(t *testing.T) {
	k := montar57(t, "R5", slices.Clone(perms56Compra))
	k.teto(t, k.a.id, comprMes56, 100, 800)
	k.modo(t, `{"compras":"ativo"}`)
	m := k.al.compra(k.al.emAberto, "20")
	m["forma_pagamento"] = "parcelado"
	p := func(a, b string) []map[string]any {
		return []map[string]any{{"vencimento": "2026-11-12", "valor": a, "forma": "pix"}, {"vencimento": "2026-12-12", "valor": b, "forma": "pix"}}
	}
	m["parcelas"] = p("100,00", "100,00")
	r := k.a.c.do("POST", "/v1/compras-produtos", m)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	k.aprovado(t, "compra", id)
	m["parcelas"] = p("199,00", "1,00")
	m["situacao_id"] = k.al.confirm
	log57c(t, "R5 trocar as parcelas e lançar no mesmo PUT", k.a.c.do("PUT", "/v1/compras-produtos/"+id, m))
	m["situacao_id"] = k.al.emAberto
	log57c(t, "R5 trocar as parcelas antes", k.a.c.do("PUT", "/v1/compras-produtos/"+id, m))
	log57c(t, "R5 lançar depois", k.lancar(k.a.c, id))
	t.Logf("SONDA R5 usadas=%d", k.usadas(t, id))
}

// R6: quem só pode solicitar vê, na lista, o teto e o consumo de outra pessoa?
func TestRev57cResumoParaQuemNaoAprova(t *testing.T) {
	k := montar57(t, "R6", perms56Compra)
	c, _ := k.pessoa(t, "Gama57", []string{"alcada.solicitar"})
	k.teto(t, k.a.id, comprMes56, 100, 800)
	k.modo(t, `{"compras":"ativo"}`)
	id := k.compraAberta(t, k.a.c, "20")
	expect(t, pedirTeto57(k.a.c, "compra", id), 201)
	log57c(t, "R6 lista de quem só solicita", c.do("GET", "/v1/aprovacoes?estado=pendente", nil))
}

// R7: quem só vê compras abre a situação do pedido de outra pessoa.
func TestRev57cResumoNaSituacao(t *testing.T) {
	k := montar57(t, "Rev57 R7", perms56Compra)
	c, _ := k.pessoa(t, "Delta57", []string{"estoque.compras.ver", "alcada.solicitar"})
	k.teto(t, k.a.id, comprMes56, 100, 800)
	k.modo(t, `{"compras":"ativo"}`)
	id := k.compraAberta(t, k.a.c, "20")
	expect(t, pedirTeto57(k.a.c, "compra", id), 201)
	ap, _ := situacao57(t, c, "compra", id)["aprovacao"].(map[string]any)
	t.Logf("SONDA R7 outra pessoa: pode_decidir=%v resumo=%v", ap["pode_decidir"], ap["teto_resumo"])
}
