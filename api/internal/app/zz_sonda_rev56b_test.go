package app_test

import (
	"context"
	"slices"
	"testing"
)

// Sonda da revisão: a compra muda entre a decisão dada no clique e a execução. O clique não pode executar outro documento.
func TestSondaRev56bCompraTrocadaDepoisDoClique(t *testing.T) {
	for _, modo := range []string{"compat", "ativo"} {
		t.Run(modo, func(t *testing.T) {
			ctx := context.Background()
			h := setup(t)
			c, email := h.empresa("Sonda Clique Compra")
			x := montarAlcada(t, c)
			outro := fornecedor(t, c, "11222333000181", "Outro Fornecedor")
			definirAlcada(t, c, "compra", "500,00", true, nil)
			modosPERM19(t, h, tenantDe(t, h, email), `{"compras":"`+modo+`"}`)
			aprov, _ := usuarioNoGrupo(t, h, c, "Aprovador Sonda", append(slices.Clone(perfilAprovador), "alcada.aprovar", "alcada.ver", "estoque.compras.ver", "estoque.compras.editar"))
			regrasMCP(t, c, true, map[string]string{"vendas_compras": "pedir"})
			ligarLiberacao(t, c, true)
			ag, _ := novoAgente(t, h, c, "Agente Sonda")
			r := c.do("POST", "/v1/compras-produtos", x.compra(x.emAberto, "100"))
			expect(t, r, 201)
			id := r.M()["id"].(string)
			pedido := pendenteDe(t, ag.chama("trocar_situacao_compra", map[string]any{"id": id, "situacao_id": x.confirm}))
			expect(t, aprov.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/aprovar", map[string]any{}), 200)
			// simula a edição de outra pessoa que grava logo depois da decisão do clique e antes da execução
			for _, q := range []string{
				`CREATE FUNCTION sonda_troca() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
					UPDATE compras SET fornecedor_id = '` + outro + `' WHERE id = NEW.alvo_id; RETURN NEW; END $$`,
				`CREATE TRIGGER sonda_troca AFTER UPDATE ON aprovacoes FOR EACH ROW
					WHEN (OLD.estado = 'aprovada' AND NEW.estado = 'aprovada' AND NEW.consumida_em IS NULL) EXECUTE FUNCTION sonda_troca()`,
			} {
				if _, err := h.db.Sys.Exec(ctx, q); err != nil {
					t.Fatal(err)
				}
			}
			t.Cleanup(func() { _, _ = h.db.Sys.Exec(ctx, `DROP FUNCTION IF EXISTS sonda_troca() CASCADE`) })
			r = liberarMCP(aprov, pedido)
			trocadas := contar8(t, h, `SELECT count(*) FROM compras WHERE id = $1::uuid AND fornecedor_id = $2::uuid`, id, outro)
			contas := contar8(t, h, `SELECT count(*) FROM lancamentos WHERE origem_id = $1::uuid AND pessoa_id = $2::uuid AND deleted_at IS NULL`, id, outro)
			t.Logf("modo=%s status=%d estado=%v erro=%v trocada=%d contas_no_outro_fornecedor=%d", modo, r.Status, r.M()["estado"], r.M()["erro_execucao"], trocadas, contas)
			if trocadas != 1 {
				t.Fatalf("a sonda não disparou: %s", r.Body)
			}
			if contas != 0 {
				t.Fatalf("o clique executou um documento que quem liberou não viu (%d contas no outro fornecedor)", contas)
			}
		})
	}
}
