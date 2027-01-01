package app_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// PERM-40 (§23.14): a retenção mais curta das camadas vale na lista e ao abrir a conversa pelo id; nada é apagado (ia_expurgo segue falso).
func TestAcessoPERM40Retencao(t *testing.T) {
	x := novoP22(t, "PERM40 retenção")
	c, u := x.pessoa(t, "Ana", []string{"vendas.vendas.ver", "ia.usar"})
	g := x.grupo(t, "Vendedores", "papel", []string{"vendas.vendas.ver", "ia.usar"}, nil)
	expect(t, x.atribuir(t, x.admin, u, g), 200)
	conversa := func(titulo string, dias int) string {
		id := uuid.NewString()
		if _, err := x.h.db.Sys.Exec(context.Background(), `INSERT INTO ia_conversas(id,tenant_id,usuario_id,titulo,created_at,ultima_mensagem_em) VALUES($1,$2,$3,$4,now()-make_interval(days=>$5),now()-make_interval(days=>$5))`, id, x.tenant, u, titulo, dias); err != nil {
			t.Fatal(err)
		}
		return id
	}
	recente, media, velha := conversa("recente", 2), conversa("média", 20), conversa("velha", 60)
	itens := func() int {
		r := c.do("GET", "/v1/ia/conversas", nil)
		expect(t, r, 200)
		var l []any
		r.JSON(&l)
		return len(l)
	}
	// compat: o comportamento de hoje (90 dias na lista, qualquer conversa abre pelo id)
	if itens() != 3 {
		t.Fatalf("compat: %d", itens())
	}
	expect(t, c.do("GET", "/v1/ia/conversas/"+velha, nil), 200)
	// ativo, sem política: o padrão de 90 dias
	x.modo(t, `{"ia":"ativo"}`)
	if itens() != 3 {
		t.Fatalf("ativo 90: %d", itens())
	}
	// empresa 45 dias e grupo 10: vence a mais curta
	for _, p := range []struct {
		tipo, id string
		dias     int
	}{{"empresa", x.tenant.String(), 45}, {"grupo", g, 10}} {
		if _, err := x.h.db.Sys.Exec(context.Background(), `INSERT INTO politica_ia(tenant_id,sujeito_tipo,sujeito_id,retencao_dias) VALUES($1,$2,$3,$4)`, x.tenant, p.tipo, p.id, p.dias); err != nil {
			t.Fatal(err)
		}
	}
	if n := itens(); n != 1 {
		t.Fatalf("retenção de 10 dias: %d", n)
	}
	expect(t, c.do("GET", "/v1/ia/conversas/"+recente, nil), 200)
	expect(t, c.do("GET", "/v1/ia/conversas/"+media, nil), 404)
	expect(t, c.do("GET", "/v1/ia/conversas/"+velha, nil), 404)
	r := c.do("GET", "/v1/eu/ia/uso", nil)
	expect(t, r, 200)
	if r.M()["retencao_dias"] != float64(10) {
		t.Fatal(string(r.Body))
	}
	// nada foi apagado e o expurgo segue desligado
	var n int
	x.h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM ia_conversas WHERE tenant_id=$1`, x.tenant).Scan(&n)
	var exp bool
	x.h.db.Sys.QueryRow(context.Background(), `SELECT coalesce((SELECT ia_expurgo FROM acesso_config WHERE tenant_id=$1),false)`, x.tenant).Scan(&exp)
	if n != 3 || exp {
		t.Fatalf("apagou ou ligou o expurgo: %d %v", n, exp)
	}
}
