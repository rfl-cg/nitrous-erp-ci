package app_test

import (
	"testing"
)

// PERM-16b: achados da segunda revisão. A reserva antiga só cobre o que ainda seria dado agora, o que um gerente ou uma aprovação liberou não
// gasta crédito e o orçamento que cresceu com o crédito parado é refeito na conversão.

func (x cenarioCredito) outroCliente() string {
	x.t.Helper()
	r := x.k.dono.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Outro cliente", "documento": "86288366757"})
	expect(x.t, r, 201)
	return r.M()["id"].(string)
}

// comDesconto liga o desconto máximo do pedido (5% livres, 30% de teto) do grupo do vendedor e libera o do item.
func (x cenarioCredito) comDesconto() {
	x.t.Helper()
	grupo := ""
	if err := x.h.db.Sys.QueryRow(x.t.Context(), `SELECT grupo_id::text FROM users WHERE id = $1`, x.vendedorID).Scan(&grupo); err != nil {
		x.t.Fatal(err)
	}
	x.limites(linha8("vendas.desconto_item_pct", "valor", "100", ""))
	expect(x.t, limites8(x.k.dono, "grupo", grupo, linha8("vendas.desconto_pedido_pct", "valor", "5", "30")), 200)
}

func (x cenarioCredito) passo(r resp, status int, pedido string, reservado int, caso string) {
	x.t.Helper()
	if r.Status != status {
		x.t.Errorf("%s: %d, esperava %d: %s", caso, r.Status, status, r.Body)
	}
	if got := x.usadoNo(pedido); got != reservado {
		x.t.Errorf("%s: reservado %d, esperava %d", caso, got, reservado)
	}
}

// Achado N1: o crédito só de um cliente não acompanha a venda que muda de cliente; um que vale para todos cobre.
func TestCreditoRodada2TrocaDeCliente(t *testing.T) {
	h := setup(t)
	x := montarCredito(t, h, "Credito Cliente")
	x.ligar()
	outro := x.outroCliente()
	expect(t, x.conceder(x.k.dono, "20", map[string]any{"cliente_id": x.k.x.cliente}), 201)
	sit := x.situacaoEditavel()
	vc := x.vendedor
	venda := func(pct int, extra map[string]any) map[string]any {
		return x.venda(sit, []linhaRevisao{{5, pct, 0}}, extra)
	}
	nova := func() string {
		r := vc.do("POST", "/v1/vendas", venda(12, nil))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	paraOutro := map[string]any{"cliente_id": outro}

	id := nova()
	x.passo(vc.do("PUT", "/v1/vendas/"+id, venda(14, paraOutro)), 422, id, 546, "outro cliente com desconto maior")
	x.passo(vc.do("PUT", "/v1/vendas/"+id, venda(12, paraOutro)), 422, id, 546, "outro cliente com o mesmo desconto")
	x.passo(vc.do("PUT", "/v1/vendas/"+id, venda(12, map[string]any{"observacoes": "mesmo cliente"})), 200, id, 546, "só a observação")
	x.passo(vc.do("PUT", "/v1/vendas/"+id, venda(12, map[string]any{"cliente_id": outro, "codigo_gerente": "7070"})), 200, id, 0, "outro cliente com o código")

	segunda := nova()
	expect(t, x.conceder(x.k.dono, "20", nil), 201)
	x.passo(vc.do("PUT", "/v1/vendas/"+segunda, venda(12, paraOutro)), 200, segunda, 546, "outro cliente com crédito geral")
}

// Achado N1: o crédito revogado só segura a venda enquanto ela não piora (desconto maior, mais quantidade ou outro item acima do limite).
func TestCreditoRodada2CreditoRevogado(t *testing.T) {
	h := setup(t)
	x := montarCredito(t, h, "Credito Revogado")
	x.ligar()
	expect(t, x.conceder(x.k.dono, "20", nil), 201)
	sit := x.situacaoEditavel()
	vc := x.vendedor
	venda := func(qtd, pct int, extra map[string]any) map[string]any {
		return x.venda(sit, []linhaRevisao{{qtd, pct, 0}}, extra)
	}
	r := vc.do("POST", "/v1/vendas", venda(5, 12, nil))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	h.sysExec(t, `UPDATE creditos_preautorizados SET revogado_em = now() WHERE tenant_id = $1`, x.tenant)

	troca := venda(5, 12, nil)
	troca["itens"].([]map[string]any)[0]["item_id"] = x.k.x.copo
	x.passo(vc.do("PUT", "/v1/vendas/"+id, venda(5, 12, map[string]any{"observacoes": "só a observação"})), 200, id, 546, "observação")
	x.passo(vc.do("PUT", "/v1/vendas/"+id, venda(5, 14, nil)), 422, id, 546, "desconto maior")
	x.passo(vc.do("PUT", "/v1/vendas/"+id, venda(6, 12, nil)), 422, id, 546, "mais quantidade")
	x.passo(vc.do("PUT", "/v1/vendas/"+id, troca), 422, id, 546, "outro item acima do limite")
	x.passo(vc.do("PUT", "/v1/vendas/"+id, venda(4, 12, nil)), 200, id, 437, "menos quantidade")
}

// Achado N2: o orçamento pago em parte pelo crédito e em parte pelo código não pede o código de novo ao salvar sem piorar.
func TestCreditoRodada2OrcamentoPagoPeloCodigo(t *testing.T) {
	h := setup(t)
	x := montarCredito(t, h, "Credito Codigo")
	x.ligar()
	x.comDesconto()
	expect(t, x.conceder(x.k.dono, "10", nil), 201)
	vc := x.vendedor
	corpo := func(qtd string, extra map[string]any) map[string]any {
		m := x.pedido(qtd, "", map[string]any{"desconto": "20", "desconto_tipo": "percentual"})
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	o := vc.do("POST", "/v1/orcamentos", corpo("3", nil))
	expect(t, o, 201)
	id := o.M()["id"].(string)
	x.passo(vc.do("PUT", "/v1/orcamentos/"+id, corpo("10", nil)), 422, id, 702, "além do crédito sem o código")
	x.passo(vc.do("PUT", "/v1/orcamentos/"+id, corpo("10", map[string]any{"codigo_gerente": "7070"})), 200, id, 702, "com o código")
	x.passo(vc.do("PUT", "/v1/orcamentos/"+id, corpo("10", map[string]any{"observacoes": "só a observação"})), 200, id, 702, "observação depois do código")
}

// Achado N3: o que o gerente liberou não sai do crédito; a edição seguinte gasta só o que passou disso.
func TestCreditoRodada2LiberadoNaoGasta(t *testing.T) {
	h := setup(t)
	x := montarCredito(t, h, "Credito Liberado")
	x.ligar()
	sit := x.situacaoEditavel()
	vc := x.vendedor
	venda := func(qtd, pct int, extra map[string]any) map[string]any {
		return x.venda(sit, []linhaRevisao{{qtd, pct, 0}}, extra)
	}
	codigo := map[string]any{"codigo_gerente": "7070"}

	// liberada pelo gerente antes de haver crédito: piorar gasta só a diferença
	r := vc.do("POST", "/v1/vendas", venda(5, 12, codigo))
	expect(t, r, 201)
	antiga := r.M()["id"].(string)
	expect(t, x.conceder(x.k.dono, "20", nil), 201)
	x.passo(vc.do("PUT", "/v1/vendas/"+antiga, venda(5, 14, nil)), 200, antiga, 156, "desconto maior que o liberado")

	// parte no crédito, parte no código: crescer um pouco gasta só o que cresceu
	r = vc.do("POST", "/v1/vendas", venda(5, 12, nil))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	x.passo(vc.do("PUT", "/v1/vendas/"+id, venda(20, 12, codigo)), 200, id, 546, "com o código")
	x.passo(vc.do("PUT", "/v1/vendas/"+id, venda(21, 12, nil)), 200, id, 655, "cresceu um pouco")
	x.passo(vc.do("PUT", "/v1/vendas/"+id, venda(40, 12, nil)), 422, id, 655, "cresceu além do saldo")
}

// Achado N4: o orçamento que cresceu enquanto o crédito não valia é refeito na conversão: o crédito de volta paga, ou pede a aprovação.
func TestCreditoRodada2OrcamentoCresceuParado(t *testing.T) {
	for _, caso := range []struct {
		nome, credito string
		status, usado int
	}{{"saldo cobre", "30", 200, 2340}, {"saldo não cobre", "10", 422, 702}} {
		t.Run(caso.nome, func(t *testing.T) {
			h := setup(t)
			x := montarCredito(t, h, "Credito Parado")
			x.ligar()
			x.comDesconto()
			expect(t, x.conceder(x.k.dono, caso.credito, nil), 201)
			vc := x.vendedor
			corpo := func(qtd string) map[string]any {
				return x.pedido(qtd, "", map[string]any{"desconto": "20", "desconto_tipo": "percentual"})
			}
			o := vc.do("POST", "/v1/orcamentos", corpo("3"))
			expect(t, o, 201)
			id := o.M()["id"].(string)
			h.sysExec(t, `UPDATE creditos_preautorizados SET validade = validade - 2 WHERE tenant_id = $1`, x.tenant)
			x.passo(vc.do("PUT", "/v1/orcamentos/"+id, corpo("10")), 200, id, 702, "cresceu com o crédito vencido")
			h.sysExec(t, `UPDATE creditos_preautorizados SET validade = validade + 2 WHERE tenant_id = $1`, x.tenant)
			x.passo(vc.do("POST", "/v1/orcamentos/"+id+"/gerar-venda", map[string]any{}), caso.status, id, caso.usado, "conversão")
			if caso.status != 422 {
				return
			}
			// convertida pelo gerente, mexer só na observação não pede o código de novo nem gasta o que ele liberou
			x.passo(vc.do("POST", "/v1/orcamentos/"+id+"/gerar-venda", map[string]any{"codigo_gerente": "7070"}), 200, id, 702, "conversão com o código")
			depois := corpo("10")
			depois["observacoes"] = "só a observação"
			x.passo(vc.do("PUT", "/v1/vendas/"+id, depois), 200, id, 702, "observação depois da conversão")
		})
	}
}

// Pendência da revisão: a conversão que uma aprovação cobre não gasta crédito.
func TestCreditoRodada2AprovacaoNaoGasta(t *testing.T) {
	h := setup(t)
	x := montarCredito(t, h, "Credito Aprovacao")
	x.ligar()
	vc := x.vendedor
	o := vc.do("POST", "/v1/orcamentos", x.pedido("5", "12", nil))
	expect(t, o, 201)
	id := o.M()["id"].(string)
	expect(t, x.conceder(x.k.dono, "20", nil), 201)
	aprovador, _ := usuarioNoGrupo(t, h, x.k.dono, "Aprovador 16b", []string{"alcada.aprovar", "alcada.ver"})
	ap := solicitar(t, vc, "venda", id)
	expect(t, aprovador.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), 200)
	x.passo(vc.do("POST", "/v1/orcamentos/"+id+"/gerar-venda", map[string]any{}), 200, id, 0, "conversão aprovada")
}
