package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// Sonda 1: o clique «liberar o limite» do pedido do agente resolve a recusa da alteração?
func TestRevisao58CliqueDoAgente(t *testing.T) {
	k := montar57L(t, "Rev58 Clique", false)
	id := k.compraLancada(t)
	aprov, _ := usuarioNoGrupo(t, k.h, k.c, "Aprovador Compra", append(slices.Clone(perfilAprovador), "alcada.aprovar", "alcada.ver", "estoque.compras.ver", "estoque.compras.editar"))
	regrasMCP(t, k.c, true, map[string]string{"vendas_compras": "pedir"})
	ligarLiberacao(t, k.c, true)
	ag, _ := novoAgente(t, k.h, k.c, "Agente Compra")
	compra := k.al.compra(k.al.confirm, "20")
	compra["fornecedor_id"] = fornecedor(t, k.c, "11444777000161", "Outro Fornecedor")
	pedido := pendenteDe(t, ag.chama("atualizar_compra", map[string]any{"id": id, "compra": compra}))
	r := aprov.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/aprovar", map[string]any{})
	expect(t, r, 200)
	t.Logf("aprovar: %s", r.Body)
	d := aprov.do("GET", "/v1/aprovacoes-mcp/"+pedido, nil)
	t.Logf("detalhe: %s", d.Body)
	r = liberarMCP(aprov, pedido)
	t.Logf("liberar: %d %s", r.Status, r.Body)
	if r.Status != 200 || r.M()["estado"] != "aprovada" {
		t.Errorf("SONDA1: o clique de liberar não executa a alteração: %d %s", r.Status, r.Body)
	}
}

// Sonda 2: quem não pode ver custo lê o custo unitário na descrição do pedido?
func TestRevisao58CustoNaDescricao(t *testing.T) {
	k := montar57L(t, "Rev58 Custo", false)
	id := k.compraLancada(t)
	menos := k.al.compra(k.al.confirm, "15")
	recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+id, menos), "menos", "itens")
	expect(t, pedirAlteracao(k.c, "compra", id), 201)
	cego, _ := usuarioNoGrupo(t, k.h, k.c, "Sem Custo", []string{"alcada.ver", "estoque.compras.ver"})
	expect(t, campos17(k.c, "empresa", "", map[string]string{"custo": "ocultar"}), 200)
	me := k.c.do("GET", "/v1/auth/me", nil).M()
	if _, err := k.h.db.Sys.Exec(context.Background(), `UPDATE acesso_config SET modo = '{"*":"ativo"}' WHERE tenant_id = (SELECT tenant_id FROM users WHERE id = $1)`, me["user_id"]); err != nil {
		t.Fatal(err)
	}
	c := cego.do("GET", "/v1/compras-produtos/"+id, nil)
	t.Logf("compra: %d %s", c.Status, c.Body)
	l := cego.do("GET", "/v1/aprovacoes?estado=pendente", nil)
	t.Logf("aprovacoes: %d %s", l.Status, l.Body)
	if strings.Contains(string(l.Body), "a R$") {
		t.Errorf("SONDA2: custo unitário aparece na descrição para quem não vê custo")
	}
}

// Sonda 3: limite só de pagamento, compra paga no ato: voltar ao fornecedor de antes reaproveita a aprovação já usada?
// Sonda 4: a tela da compra enxerga o pedido de alteração (que é de pagamento)?
func TestRevisao58ReusoPagaNoAto(t *testing.T) {
	for nome, ativo := range map[string]bool{"Padrao": false, "Ativo": true} {
		t.Run(nome, func(t *testing.T) {
			k := montar57L(t, "Rev58 Reuso "+nome, ativo)
			pix := formasPorTipo(t, k.c)["pix"]
			expect(t, k.c.do("PUT", "/v1/financeiro/formas-pagamento/"+pix, map[string]any{"nome": "Pix", "tipo": "pix", "confirmacao_automatica": "sempre"}), 200)
			definirAlcada(t, k.c, "pagamento", "500,00", true, nil)
			r := k.c.do("POST", "/v1/compras-produtos", k.al.compraAuto(k.al.emAberto, "100"))
			expect(t, r, 201)
			id := r.M()["id"].(string)
			k.aprovar(t, "pagamento", id)
			expect(t, k.lancar(id), 200)
			m := k.al.compraAuto(k.al.confirm, "100")
			m["fornecedor_id"] = fornecedor(t, k.c, "11444777000161", "Outro Fornecedor")
			recusaAlteracao(t, k.c.do("PUT", "/v1/compras-produtos/"+id, m), "trocar", "fornecedor")
			r = pedirAlteracao(k.c, "compra", id)
			expect(t, r, 201)
			t.Logf("SONDA4 situacao compra: %s", k.ap.do("GET", "/v1/aprovacoes/situacao?tipo=compra&alvo_id="+id, nil).Body)
			t.Logf("SONDA4 situacao pagamento: %s", k.ap.do("GET", "/v1/aprovacoes/situacao?tipo=pagamento&alvo_id="+id, nil).Body)
			expect(t, k.decidir(r.M()["id"].(string)), 200)
			expect(t, k.c.do("PUT", "/v1/compras-produtos/"+id, m), 200)
			volta := k.al.compraAuto(k.al.confirm, "100")
			if r := k.c.do("PUT", "/v1/compras-produtos/"+id, volta); r.Status != 409 {
				t.Errorf("SONDA3: voltar ao fornecedor de antes gravou sem nova aprovação: %d", r.Status)
			}
		})
	}
}

// Sonda 5: renomear a unidade no cadastro trava uma edição só de observações?
func TestRevisao58UnidadeRenomeada(t *testing.T) {
	k := montar57L(t, "Rev58 Unidade", false)
	id := k.compraLancada(t)
	me := k.c.do("GET", "/v1/auth/me", nil).M()
	if _, err := k.h.db.Sys.Exec(context.Background(), `UPDATE unidades SET sigla = 'UNID' WHERE tenant_id = (SELECT tenant_id FROM users WHERE id = $1)
		AND id = (SELECT unidade_id FROM itens WHERE id = $2)`, me["user_id"], k.al.prod); err != nil {
		t.Fatal(err)
	}
	m := k.al.compra(k.al.confirm, "20")
	m["observacoes"] = "só uma observação"
	r := k.c.do("PUT", "/v1/compras-produtos/"+id, m)
	t.Logf("SONDA5: %d %s", r.Status, r.Body)
	if r.Status != 200 {
		t.Errorf("SONDA5: edição só de observação recusada depois de renomear a unidade: %d", r.Status)
	}
}
