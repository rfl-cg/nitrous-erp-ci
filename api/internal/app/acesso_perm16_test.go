package app_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"nitrous/api/internal/platform/br"
)

func TestAcessoPERM16(t *testing.T) {
	h := setup(t)
	x := montar9(t, h, "Perm16 Campo")
	x.limites(linha8("vendas.desconto_item_pct", "valor", "5", "20"), linha8("vendas.valor_max_dia", "valor", "60", "120"))
	enviar := func(qtd, desc string) string {
		chave := uuid.NewString()
		body := x.pedido(qtd, desc, map[string]any{"offline_id": chave})
		fazer := func() resp { return x.vendedor.doChave("POST", "/v1/orcamentos", chave, body) }
		r := fazer()
		expect(t, r, 201)
		id := r.M()["id"].(string)
		repetida := fazer()
		expect(t, repetida, 201)
		if repetida.M()["id"] != id || repetida.Header.Get("Idempotent-Replayed") != "true" {
			t.Fatal("repetição gerou outro pedido")
		}
		if n := contar(t, h, `SELECT count(*) FROM pedidos WHERE tenant_id=$1 AND etapa='venda'`, x.tenant); n != 0 {
			t.Fatal("a sincronização criou uma venda")
		}
		n := contar(t, h, `SELECT count(*) FROM aprovacoes WHERE tenant_id=$1 AND alvo_id=$2 AND offline_id=$3 AND estado='pendente'`, x.tenant, id, chave)
		if n == 0 {
			return ""
		}
		if n != 1 || r.M()["aviso_aprovacao"] != "Aguardando aprovação" {
			t.Fatal("aprovação sem aviso ou repetida")
		}
		return id
	}
	if enviar("2", "12") != "" {
		t.Fatal("abriu em compat")
	}
	x.modo(`{"vendas":"ativo"}`)
	if enviar("2", "") != "" {
		t.Fatal("abriu sem excesso")
	}
	for _, id := range []string{enviar("2", "12"), enviar("5", "")} {
		if id == "" {
			t.Fatal("faltou aprovação de limite por item ou acumulado")
		}
	}
	// O extra de ontem venceu e o de hoje já foi todo consumido. Nenhum libera o próximo pedido.
	hoje := br.HojeData()
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO limite_consumos(tenant_id,usuario_id,chave,periodo,consumido,aprovado_extra)
    VALUES ($1,$2,'vendas.valor_max_dia',$3,0,50),($1,$2,'vendas.valor_max_dia',$4,20,20)`, x.tenant, x.vendedorID, hoje.AddDate(0, 0, -1), hoje); err != nil {
		t.Fatal(err)
	}
	if enviar("5", "") == "" {
		t.Fatal("extra vencido ou consumido dispensou a aprovação")
	}
	if n := contar(t, h, `SELECT count(*) FROM limite_consumo_eventos WHERE tenant_id=$1`, x.tenant); n != 0 {
		t.Fatal("orçamento consumiu limite")
	}
}
