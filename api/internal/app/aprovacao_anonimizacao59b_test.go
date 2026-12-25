package app_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/platform/authctx"
)

// APROV-59B: anonimizar o cliente mexe nos pedidos dele, mas não no que foi aprovado: o limite aprovado (PERM-09) continua valendo.
// Qualquer outra mudança no pedido, antes ou depois, segue derrubando a aprovação.
func TestAprovacaoLimiteNaAnonimizacao(t *testing.T) {
	h := setup(t)
	const empresa, outraEmpresa = "Aprov 59b", "Aprov 59b Outra"

	type cen struct {
		x         cenario9
		aprovador *client
	}
	montar := func(nome string) cen {
		x := montar9(t, h, nome)
		x.modo(`{"vendas":"ativo"}`)
		x.limites(linha8("vendas.desconto_item_pct", "valor", "5", "20"))
		ap, _ := usuarioNoGrupo(t, h, x.k.dono, "Aprovador 59b "+nome, []string{"alcada.aprovar", "alcada.ver"})
		return cen{x, ap}
	}
	orcamento := func(k cen) string { // desconto de 10%: só com aprovação
		r := k.x.vendedor.do("POST", "/v1/orcamentos", k.x.pedido("2", "10", nil))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	decidir := func(k cen, ap string) {
		expect(t, k.aprovador.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), 200)
	}
	aprovado := func(k cen) string {
		id := orcamento(k)
		decidir(k, solicitar(t, k.x.vendedor, "venda", id))
		return id
	}
	converter := func(k cen, id string) resp {
		return k.x.vendedor.do("POST", "/v1/orcamentos/"+id+"/gerar-venda", map[string]any{"situacao_id": k.x.k.x.sitVen["Concretizada"]})
	}

	a, b := montar(empresa), montar(outraEmpresa)
	// outra empresa: nada dela pode mudar
	deFora := aprovado(b)

	intocado := aprovado(a)
	mexidoAntes := aprovado(a)
	h.sysExec(t, `UPDATE pedidos SET observacoes_internas = 'trocar a entrega' WHERE id = $1`, mexidoAntes)
	mexidoData, mexidoObs, mexidoItem, segunda := aprovado(a), aprovado(a), aprovado(a), aprovado(a)
	pendente := orcamento(a)
	pedidoPendente := solicitar(t, a.x.vendedor, "venda", pendente)

	cen57L{h: h, c: a.x.k.dono}.anonimizar(t, empresa, "clientes", a.x.k.x.cliente)

	// o que já estava aprovado segue aprovado: pedir de novo é recusado e a venda sai
	expect(t, a.x.vendedor.do("POST", "/v1/aprovacoes", map[string]any{"tipo": "venda", "alvo_id": intocado}), 409)
	expect(t, converter(a, intocado), 200)
	// o que ainda esperava decisão é decidido sobre o mesmo pedido
	decidir(a, pedidoPendente)
	expect(t, converter(a, pendente), 200)
	// mexido antes de anonimizar: continua sem valer
	expect(t, converter(a, mexidoAntes), 422)
	// mexido depois: data, texto e item derrubam
	h.sysExec(t, `UPDATE pedidos SET data_orcamento = data_orcamento - 1 WHERE id = $1`, mexidoData)
	h.sysExec(t, `UPDATE pedidos SET observacoes = 'outra condição' WHERE id = $1`, mexidoObs)
	h.sysExec(t, `UPDATE pedido_itens SET quantidade = quantidade + 1 WHERE pedido_id = $1`, mexidoItem)
	for _, id := range []string{mexidoData, mexidoObs, mexidoItem} {
		expect(t, converter(a, id), 422)
	}

	// uma segunda anonimização (parcial e depois completa) mexe de novo no pedido e a aprovação acompanha
	tenant := h.tenantDe(t, empresa)
	ctx := authctx.With(context.Background(), authctx.Principal{Tipo: "usuario", TenantID: uuid.MustParse(tenant), UserID: uuid.New(), Nome: "Teste"})
	if err := h.db.Tx(ctx, func(tx pgx.Tx) error {
		marcar, err := aprovacao.PreservarNaAnonimizacao(ctx, tx, uuid.MustParse(a.x.k.x.cliente))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE pedidos SET busca = busca || ' de novo' WHERE cliente_id = $1`, a.x.k.x.cliente); err != nil {
			return err
		}
		return marcar()
	}); err != nil {
		t.Fatal(err)
	}
	expect(t, converter(a, segunda), 200)
	// quem já tinha caído não volta
	for _, id := range []string{mexidoAntes, mexidoData, mexidoObs} {
		expect(t, converter(a, id), 422)
	}

	if n := h.sysInt(t, `SELECT count(*) FROM aprovacoes WHERE tenant_id = $1 AND versao_preservada IS NOT NULL`, h.tenantDe(t, outraEmpresa)); n != 0 {
		t.Errorf("a anonimização mexeu em %d aprovação(ões) de outra empresa", n)
	}
	expect(t, converter(b, deFora), 200)
}
