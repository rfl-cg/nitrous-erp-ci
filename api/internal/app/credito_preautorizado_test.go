package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// PERM-16b (Q9): crédito de aprovação pré-autorizado. O arroz custa R$ 15,60 na tabela e o vendedor tem 5% livres por item (20% de teto): 5
// unidades com 12% passam R$ 5,46 do limite (9,36 de desconto − 3,90 livres).

type cenarioCredito struct {
	cenario9
	funcionario string // o funcionário do vendedor
}

func montarCredito(t *testing.T, h *harness, nome string) cenarioCredito {
	t.Helper()
	x := cenarioCredito{cenario9: montar9(t, h, nome)}
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM funcionarios WHERE user_id = $1`, x.vendedorID).Scan(&x.funcionario); err != nil {
		t.Fatal(err)
	}
	x.limites(linha8("vendas.desconto_item_pct", "valor", "5", "20"))
	return x
}

func (x cenarioCredito) ligar() {
	x.t.Helper()
	x.modo(`{"vendas":"ativo"}`)
	expect(x.t, x.k.dono.do("PUT", "/v1/creditos-preautorizados/config", map[string]any{"ligado": true}), 200)
}

func (x cenarioCredito) conceder(c *client, valor string, extra map[string]any) resp {
	x.t.Helper()
	m := map[string]any{"funcionario_id": x.funcionario, "valor": valor}
	for k, v := range extra {
		m[k] = v
	}
	return c.do("POST", "/v1/creditos-preautorizados", m)
}

func (x cenarioCredito) usado() int { // em centavos
	x.t.Helper()
	return contar8(x.t, x.h, `SELECT coalesce(sum(valor) * 100, 0)::int FROM credito_preautorizado_usos WHERE tenant_id = $1 AND ativo`, x.tenant)
}

// doCampo envia o pedido como o app de campo (rascunho identificado) e devolve a resposta.
func (x cenarioCredito) doCampo(qtd, desc string) resp {
	x.t.Helper()
	chave := uuid.NewString()
	r := x.vendedor.doChave("POST", "/v1/orcamentos", chave, x.pedido(qtd, desc, map[string]any{"offline_id": chave}))
	expect(x.t, r, 201)
	repetida := x.vendedor.doChave("POST", "/v1/orcamentos", chave, x.pedido(qtd, desc, map[string]any{"offline_id": chave}))
	expect(x.t, repetida, 201)
	if repetida.M()["id"] != r.M()["id"] {
		x.t.Fatal("a repetição gerou outro pedido")
	}
	return r
}

func TestCreditoPreAutorizado(t *testing.T) {
	h := setup(t)
	x := montarCredito(t, h, "Credito Pre")
	dono, vc := x.k.dono, x.vendedor

	// desligado (o padrão): nada muda, nem para quem tem o módulo ativo
	x.modo(`{"vendas":"ativo"}`)
	expect(t, x.conceder(dono, "10", nil), 409)
	if r := vc.do("GET", "/v1/campo/regras", nil); strings.Contains(string(r.Body), `"creditos"`) {
		t.Fatalf("desligado expôs crédito: %s", r.Body)
	}
	r := vc.do("POST", "/v1/vendas", x.pedido("5", "12", nil))
	expect(t, r, 422)
	if camposDe(t, r)["itens.0.desconto"] == "" {
		t.Fatalf("o limite do item não barrou: %s", r.Body)
	}
	// ligado mas com o módulo fora de ativo: também não vale
	x.modo(`{}`)
	expect(t, dono.do("PUT", "/v1/creditos-preautorizados/config", map[string]any{"ligado": true}), 200)
	expect(t, x.conceder(dono, "10", nil), 409)
	expect(t, vc.do("POST", "/v1/vendas", x.pedido("5", "12", nil)), 201)

	x.modo(`{"vendas":"ativo"}`)
	// quem não aprova não concede nem liga
	expect(t, x.conceder(vc, "10", nil), 403)
	expect(t, vc.do("PUT", "/v1/creditos-preautorizados/config", map[string]any{"ligado": false}), 403)
	expect(t, x.conceder(dono, "0", nil), 422)
	expect(t, x.conceder(dono, "10", map[string]any{"validade": "2020-01-01"}), 422)
	c := x.conceder(dono, "10.00", map[string]any{"motivo": "Viagem"})
	expect(t, c, 201)
	if c.M()["situacao"] != "ativo" || c.M()["disponivel"] != "10.00" {
		t.Fatalf("crédito: %s", c.Body)
	}
	// o agente lê o mesmo pela ferramenta
	got, err := chamarMCP(h.sessaoMCP(t, dono), "listar_creditos_preautorizados", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := json.Marshal(got); !strings.Contains(string(b), `"disponivel":"10.00"`) {
		t.Fatalf("MCP: %s", b)
	}
	for _, rota := range []string{"/v1/campo/regras", "/v1/eu/limites"} {
		if r := vc.do("GET", rota, nil); !strings.Contains(string(r.Body), `"disponivel":"10.00"`) {
			t.Fatalf("%s não mostra o crédito: %s", rota, r.Body)
		}
	}

	// o pedido do campo dentro do saldo reserva e não pede aprovação; a repetição não reserva de novo
	primeiro := x.doCampo("5", "12")
	if primeiro.M()["aviso_aprovacao"] != nil && primeiro.M()["aviso_aprovacao"] != "" {
		t.Fatalf("pediu aprovação com saldo: %s", primeiro.Body)
	}
	if x.usado() != 546 {
		t.Fatalf("usado %d, esperava 546", x.usado())
	}
	id := primeiro.M()["id"].(string)
	if n := contar(t, h, `SELECT count(*) FROM aprovacoes WHERE tenant_id=$1 AND alvo_id=$2`, x.tenant, id); n != 0 {
		t.Fatal("abriu aprovação com crédito")
	}
	// o segundo passa do que sobra: sobe aguardando aprovação, como hoje, e não usa crédito
	segundo := x.doCampo("5", "12")
	if segundo.M()["aviso_aprovacao"] != "Aguardando aprovação" || x.usado() != 546 {
		t.Fatalf("sem saldo: %d %s", x.usado(), segundo.Body)
	}
	// a conferência do campo diz quanto usaria e não grava nada
	chave := uuid.NewString()
	r = vc.do("POST", "/v1/campo/conferir", x.pedido("4", "12", map[string]any{"offline_id": chave}))
	expect(t, r, 200)
	if r.M()["credito_usado"] != "4.37" || x.usado() != 546 {
		t.Fatalf("conferência: %d %s", x.usado(), r.Body)
	}

	// virar venda usa a reserva; cancelar devolve e voltar toma de novo
	v := vc.do("POST", "/v1/orcamentos/"+id+"/gerar-venda", map[string]any{})
	expect(t, v, 200)
	if x.usado() != 546 {
		t.Fatalf("conversão: usado %d", x.usado())
	}
	situacao := func(nome string) resp {
		return dono.do("PUT", "/v1/vendas/"+id+"/situacao", map[string]any{"situacao_id": x.k.x.sitVen[nome]})
	}
	expect(t, situacao("Cancelada"), 200)
	if x.usado() != 0 {
		t.Fatalf("cancelada segurou %d", x.usado())
	}
	expect(t, situacao("Em aberto"), 200)
	if x.usado() != 546 {
		t.Fatalf("reativada: %d", x.usado())
	}

	// venda direta: acima do que sobra barra; dentro passa e soma
	expect(t, vc.do("POST", "/v1/vendas", x.pedido("5", "12", nil)), 422)
	direta := vc.do("POST", "/v1/vendas", x.pedido("4", "12", nil))
	expect(t, direta, 201)
	if x.usado() != 983 {
		t.Fatalf("venda direta: %d", x.usado())
	}
	// venda com estoque lançado não muda os itens (regra de hoje): a reserva fica
	did := direta.M()["id"].(string)
	expect(t, vc.do("PUT", "/v1/vendas/"+did, x.pedido("4", "5", nil)), 200)
	if x.usado() != 983 {
		t.Fatalf("venda travada: %d", x.usado())
	}
	// no orçamento, baixar o desconto devolve o que tinha reservado
	expect(t, dono.do("PUT", "/v1/vendas/"+did+"/situacao", map[string]any{"situacao_id": x.k.x.sitVen["Cancelada"]}), 200)
	orc := x.doCampo("4", "12")
	if x.usado() != 983 {
		t.Fatalf("reserva do orçamento: %d", x.usado())
	}
	expect(t, vc.do("PUT", "/v1/orcamentos/"+orc.M()["id"].(string), x.pedido("4", "5", nil)), 200)
	if x.usado() != 546 {
		t.Fatalf("baixar o desconto: %d", x.usado())
	}
	// a venda que usou o crédito segue depois de revogado, mas nada novo usa
	rev := dono.do("POST", "/v1/creditos-preautorizados/"+c.M()["id"].(string)+"/revogar", nil)
	expect(t, rev, 200)
	expect(t, dono.do("POST", "/v1/creditos-preautorizados/"+c.M()["id"].(string)+"/revogar", nil), 409)
	expect(t, vc.do("POST", "/v1/vendas", x.pedido("1", "8", nil)), 422)
	expect(t, vc.do("PUT", "/v1/vendas/"+id, x.pedido("5", "12", map[string]any{"observacoes": "sem mudar o desconto"})), 200)

	// só para um cliente; vencido não vale
	outro := dono.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente do crédito", "documento": "86288366757"})
	expect(t, outro, 201)
	so := x.conceder(dono, "10", map[string]any{"cliente_id": outro.M()["id"]})
	expect(t, so, 201)
	expect(t, vc.do("POST", "/v1/vendas", x.pedido("1", "8", nil)), 422)
	expect(t, vc.do("POST", "/v1/vendas", x.pedido("1", "8", map[string]any{"cliente_id": outro.M()["id"]})), 201)
	h.sysExec(t, `UPDATE creditos_preautorizados SET validade = validade - 2 WHERE tenant_id = $1`, x.tenant)
	expect(t, vc.do("POST", "/v1/vendas", x.pedido("1", "8", map[string]any{"cliente_id": outro.M()["id"]})), 422)
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE tenant_id=$1 AND acao IN ('credito_preautorizado_concedido','credito_preautorizado_revogado','credito_preautorizado_usado','credito_preautorizado_devolvido','credito_preautorizado_configurado')`, x.tenant); n < 6 {
		t.Fatalf("auditoria incompleta: %d", n)
	}
}

// Dois aparelhos ou abas ao mesmo tempo: o saldo de R$ 11,00 paga só duas das vendas de R$ 5,46.
func TestCreditoPreAutorizadoConcorrencia(t *testing.T) {
	h := setup(t)
	x := montarCredito(t, h, "Credito Concorrente")
	x.ligar()
	expect(t, x.conceder(x.k.dono, "11", nil), 201)
	respostas := make(chan resp, 12)
	for range 12 {
		go func() { respostas <- x.vendedor.do("POST", "/v1/vendas", x.pedido("5", "12", nil)) }()
	}
	passaram := 0
	for range 12 {
		r := <-respostas
		switch r.Status {
		case 201:
			passaram++
		case 422:
		default:
			t.Errorf("venda: %d %s", r.Status, r.Body)
		}
	}
	if passaram != 2 || x.usado() != 1092 {
		t.Fatalf("passaram %d, usado %d", passaram, x.usado())
	}
}

// Quem concede não dá mais do que aprova nem um percentual maior que o seu; o crédito cobre o desconto do pedido e o teto do mês; revogado depois
// da reserva, o orçamento só vira venda com aprovação.
func TestCreditoPreAutorizadoQuemConcedeEOrcamento(t *testing.T) {
	h := setup(t)
	x := montarCredito(t, h, "Credito Concede")
	x.ligar()
	dono, vc := x.k.dono, x.vendedor
	g := dono.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Supervisão", "permissoes": []string{"alcada.ver", "alcada.aprovar", "vendas.vendas.ver"}})
	expect(t, g, 201)
	grupo := g.M()["id"].(string)
	f := dono.do("POST", "/v1/funcionarios", map[string]any{"nome": "Sara Supervisora", "email": "sara@credito-concede.nitrous.test", "lojas": []string{x.k.loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": grupo, "senha": "supervisora-123"}})
	expect(t, f, 201)
	sara := login(t, h, "sara@credito-concede.nitrous.test", "supervisora-123")
	expect(t, limites8(dono, "grupo", grupo, linha8("alcada.aprovacao_valor_max", "valor", "20", ""), linha8("vendas.desconto_item_pct", "valor", "8", "20")), 200)

	// não para si, nem além do que aprova (somando o que já está em aberto)
	expect(t, sara.do("POST", "/v1/creditos-preautorizados", map[string]any{"funcionario_id": f.M()["id"], "valor": "5"}), 422)
	expect(t, x.conceder(sara, "20.01", nil), 403)
	primeiro := x.conceder(sara, "15", nil)
	expect(t, primeiro, 201)
	if primeiro.M()["loja_id"] != x.k.loja {
		t.Fatalf("quem tem uma loja só concede para ela: %s", primeiro.Body)
	}
	expect(t, x.conceder(sara, "6", nil), 403)
	// 12% é mais do que Sara daria livre (8%): o crédito dela não serve; 8% serve
	expect(t, vc.do("POST", "/v1/vendas", x.pedido("5", "12", nil)), 422)
	expect(t, vc.do("POST", "/v1/vendas", x.pedido("5", "8", nil)), 201)
	if x.usado() != 234 {
		t.Fatalf("usado %d, esperava 234", x.usado())
	}

	// desconto no pedido (o teto do grupo do vendedor) e teto mensal também são cobertos
	gv := ""
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT grupo_id::text FROM users WHERE id = $1`, x.vendedorID).Scan(&gv); err != nil {
		t.Fatal(err)
	}
	x.limites(linha8("vendas.desconto_item_pct", "valor", "100", ""), linha8("vendas.desconto_mensal_valor", "valor", "1", "1000"))
	expect(t, limites8(dono, "grupo", gv, linha8("vendas.desconto_pedido_pct", "valor", "5", "30")), 200)
	expect(t, x.conceder(dono, "50", nil), 201)
	antes := x.usado()
	r := vc.do("POST", "/v1/vendas", x.pedido("5", "", map[string]any{"desconto": "10", "desconto_tipo": "percentual"}))
	expect(t, r, 201)
	// 7,80 de desconto: 3,90 passam do limite do pedido e 6,80 do mês (R$ 1,00 livre; o mês só conta o que foi vendido com o teto já criado).
	// O crédito paga o maior dos excessos, não a soma.
	if x.usado()-antes != 680 {
		t.Fatalf("usado nesta venda %d, esperava 680", x.usado()-antes)
	}

	// orçamento com desconto no pedido reserva; revogado, só vira venda com aprovação
	o := vc.do("POST", "/v1/orcamentos", x.pedido("5", "", map[string]any{"desconto": "10", "desconto_tipo": "percentual"}))
	expect(t, o, 201)
	oid := o.M()["id"].(string)
	if n := contar(t, h, `SELECT count(*) FROM credito_preautorizado_usos WHERE tenant_id=$1 AND pedido_id=$2 AND ativo`, x.tenant, oid); n == 0 {
		t.Fatal("o orçamento acima do limite do pedido não reservou")
	}
	h.sysExec(t, `UPDATE creditos_preautorizados SET revogado_em = now() WHERE tenant_id = $1`, x.tenant)
	conv := vc.do("POST", "/v1/orcamentos/"+oid+"/gerar-venda", map[string]any{})
	expect(t, conv, 422)
	if !strings.Contains(string(conv.Body), "venceu ou foi revogado") {
		t.Fatalf("conversão: %s", conv.Body)
	}
	p := vc.do("POST", "/v1/aprovacoes", map[string]any{"tipo": "venda", "alvo_id": oid})
	expect(t, p, 201)
	expect(t, dono.do("POST", "/v1/aprovacoes/"+p.M()["id"].(string)+"/aprovar", map[string]any{}), 200)
	expect(t, vc.do("POST", "/v1/orcamentos/"+oid+"/gerar-venda", map[string]any{}), 200)
	if n := contar(t, h, `SELECT count(*) FROM credito_preautorizado_usos WHERE tenant_id=$1 AND pedido_id=$2`, x.tenant, oid); n != 0 {
		t.Fatal("a reserva vencida ficou depois de aprovado")
	}
}

func TestIsolamentoCreditosPreAutorizados(t *testing.T) {
	h := setup(t)
	x := montarCredito(t, h, "Credito Iso A")
	x.ligar()
	c := x.conceder(x.k.dono, "10", nil)
	expect(t, c, 201)
	expect(t, x.vendedor.do("POST", "/v1/vendas", x.pedido("5", "12", nil)), 201)
	b, mail := h.empresa("Credito Iso B")
	tb := tenantDe(t, h, mail)
	if r := b.do("GET", "/v1/creditos-preautorizados?situacao=todos", nil); r.M()["total"] != float64(0) {
		t.Fatalf("B viu créditos de A: %s", r.Body)
	}
	expect(t, b.do("POST", "/v1/creditos-preautorizados/"+c.M()["id"].(string)+"/revogar", nil), 404)
	txEmpresa(t, h, tb, false, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, "SELECT (SELECT count(*) FROM creditos_preautorizados)+(SELECT count(*) FROM credito_preautorizado_usos)+(SELECT count(*) FROM credito_preautorizado_pedidos)").Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Fatal("B viu as tabelas de A")
		}
		return nil
	})
	for _, q := range []string{
		"INSERT INTO creditos_preautorizados(id,tenant_id,vendedor_id,valor,validade,criado_por,criado_por_nome) SELECT gen_random_uuid(),$1,vendedor_id,valor,validade,criado_por,'x' FROM creditos_preautorizados WHERE tenant_id=$2",
		"INSERT INTO credito_preautorizado_usos(tenant_id,credito_id,pedido_id,valor) SELECT $1,credito_id,pedido_id,valor FROM credito_preautorizado_usos WHERE tenant_id=$2",
		"INSERT INTO credito_preautorizado_pedidos(tenant_id,pedido_id,vendedor_id,liberado) SELECT $1,pedido_id,vendedor_id,liberado FROM credito_preautorizado_pedidos WHERE tenant_id=$2",
	} {
		if _, err := h.db.Sys.Exec(context.Background(), q, tb, x.tenant); err == nil || !strings.Contains(err.Error(), "tenant_fk") {
			t.Fatalf("FK composta: %v", err)
		}
	}
}
