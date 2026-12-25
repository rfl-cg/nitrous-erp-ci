package app_test

import "testing"

// PERM-16b: achados da quinta revisão. Enquanto o documento está cancelado, o liberado só fica ou encolhe (só código ou aprovação o
// aumentam), e o crédito devolvido deixa de contar como liberado no teto do mês.

type mensal5 struct {
	cenarioCredito
	sit, cancelada string
}

// montarMensal5: item livre, teto de desconto de R$ 10 no mês para o grupo e R$ 30 de crédito do vendedor.
func montarMensal5(t *testing.T, h *harness, nome string) mensal5 {
	t.Helper()
	x := montarCredito(t, h, nome)
	x.ligar()
	x.limites(linha8("vendas.desconto_item_pct", "valor", "100", ""))
	grupo := ""
	if err := h.db.Sys.QueryRow(t.Context(), `SELECT grupo_id::text FROM users WHERE id = $1`, x.vendedorID).Scan(&grupo); err != nil {
		t.Fatal(err)
	}
	expect(t, limites8(x.k.dono, "grupo", grupo, linha8("vendas.desconto_mensal_valor", "valor", "10", "1000")), 200)
	expect(t, x.conceder(x.k.dono, "30", nil), 201)
	return mensal5{cenarioCredito: x, sit: x.situacaoEditavel(), cancelada: x.situacaoCancelada("venda")}
}

// corpo é a venda de 10 arrozes (R$ 156,00) com o desconto em reais.
func (x mensal5) corpo(sit, desconto string, extra map[string]any) map[string]any {
	m := x.venda(sit, []linhaRevisao{{10, 0, 0}}, map[string]any{"desconto": desconto, "desconto_tipo": "valor"})
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func (x mensal5) nova(desconto string, reservado int) string {
	x.t.Helper()
	r := x.vendedor.do("POST", "/v1/vendas", x.corpo(x.sit, desconto, nil))
	expect(x.t, r, 201)
	id := r.M()["id"].(string)
	if got := x.usadoNo(id); got != reservado {
		x.t.Fatalf("venda de %s: reservado %d, esperava %d", desconto, got, reservado)
	}
	return id
}

func (x mensal5) situacao(id, sit string) resp {
	return x.vendedor.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": sit})
}

// Achado M2: quem não tem autoridade salva a venda como cancelada com mais desconto e a reativação não passa de graça.
func TestCreditoRodada5CanceladaPorOutro(t *testing.T) {
	casos := []struct {
		nome, desconto string
		reserva        int
		cancelaAntes   bool // cancela pela situação e o colega edita a cancelada
		salvando       bool // reativa salvando, não pela troca de situação
	}{
		{"colega salva como cancelada", "20", 1000, false, false},
		{"colega edita a cancelada", "20", 1000, true, false},
		{"reativa salvando", "20", 1000, false, true},
		{"venda sem registro de crédito", "10", 0, true, true},
		{"venda sem registro, pela situação", "10", 0, true, false},
	}
	h := setup(t)
	for i, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			x := montarMensal5(t, h, "Credito Outro "+string(rune('A'+i)))
			colega, _ := x.colega("100")
			id := x.nova(c.desconto, c.reserva)
			if c.cancelaAntes {
				x.passo(x.situacao(id, x.cancelada), 200, id, 0, "cancela")
			}
			x.passo(colega.do("PUT", "/v1/vendas/"+id, x.corpo(x.cancelada, "150", nil)), 200, id, 0, "colega salva a cancelada")
			if c.salvando {
				x.passo(x.vendedor.do("PUT", "/v1/vendas/"+id, x.corpo(x.sit, "150", nil)), 422, id, 0, "reativa salvando")
			} else {
				x.passo(x.situacao(id, x.sit), 422, id, 0, "reativa pela situação")
			}
		})
	}
}

// Achado F1: a venda salva cancelada com menos desconto não guarda a liberação maior de antes.
func TestCreditoRodada5CanceladaEncolhe(t *testing.T) {
	h := setup(t)
	x := montarMensal5(t, h, "Credito Encolhe")
	id := x.nova("20", 1000)
	x.passo(x.vendedor.do("PUT", "/v1/vendas/"+id, x.corpo(x.sit, "60", map[string]any{"codigo_gerente": "7070"})), 200, id, 1000, "gerente libera")
	x.passo(x.situacao(id, x.cancelada), 200, id, 0, "cancela")
	x.passo(x.vendedor.do("PUT", "/v1/vendas/"+id, x.corpo(x.cancelada, "10", nil)), 200, id, 0, "diminui cancelada")
	x.passo(x.vendedor.do("PUT", "/v1/vendas/"+id, x.corpo(x.cancelada, "60", nil)), 200, id, 0, "aumenta cancelada")
	x.passo(x.situacao(id, x.sit), 422, id, 0, "reativa sem a liberação antiga")
}

// O crédito devolvido deixa de contar como liberado: a venda seguinte não ganha o teto de graça.
func TestCreditoRodada5DevolvidoNaoLibera(t *testing.T) {
	h := setup(t)
	x := montarMensal5(t, h, "Credito Devolvido")
	a := x.nova("10", 0)
	b := x.nova("5", 500)
	x.passo(x.situacao(a, x.cancelada), 200, a, 0, "cancela a primeira")
	x.passo(x.vendedor.do("PUT", "/v1/vendas/"+b, x.corpo(x.sit, "5", nil)), 200, b, 0, "a segunda devolve o crédito")
	x.nova("10", 500)
}
