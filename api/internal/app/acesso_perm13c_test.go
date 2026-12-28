package app_test

import (
	"context"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/platform/authctx"
)

// PERM-13: dois aprovadores no mesmo instante, um só nível: só um voto vale e o pedido fecha uma vez.
func TestAcessoPERM13VotosConcorrentes(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Votos Concorrentes")
	x := montarVendas(t, c)
	a, _ := usuarioNoGrupo(t, h, c, "Concorrente A", []string{"alcada.aprovar", "alcada.ver"})
	b, _ := usuarioNoGrupo(t, h, c, "Concorrente B", []string{"alcada.aprovar", "alcada.ver"})
	modosPERM19(t, h, tenantDe(t, h, email), `{"vendas":"ativo"}`)
	expect(t, c.do("PUT", "/v1/config/alcada", map[string]any{"tipo": "venda", "limite_desconto": "5,00", "ativo": true,
		"fluxo": map[string]any{"niveis": []map[string]any{{"quem": "permissao", "necessarios": 1}}}}), 200)
	ap := solicitar(t, c, "venda", orcamentoAlcadaVenda(t, c, x, "5", "12", "68,64"))
	var wg, prontos sync.WaitGroup
	prontos.Add(2)
	inicio := make(chan struct{})
	status := make([]int, 2)
	for i, u := range []*client{a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			prontos.Done()
			<-inicio
			status[i] = u.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}).Status
		}()
	}
	prontos.Wait()
	close(inicio)
	wg.Wait()
	ok := 0
	for _, s := range status {
		if s == 200 {
			ok++
		} else if s != 409 {
			t.Fatalf("a segunda decisão deveria ser recusada (409), veio %d", s)
		}
	}
	if ok != 1 {
		t.Fatalf("exatamente uma decisão vale, valeram %d (%v)", ok, status)
	}
	if n := contar8(t, h, `SELECT count(*) FROM aprovacao_votos WHERE aprovacao_id=$1`, ap); n != 1 {
		t.Fatalf("votos gravados: %d", n)
	}
	if e := getEstado(t, h, ap); e != "aprovada" {
		t.Fatalf("estado %s", e)
	}
}

// PERM-14: com o módulo desligado o registro presencial não grava nada (nem aprovação, nem auditoria); ligado, grava uma vez.
func TestAcessoPERM14PresencialNaoGravaDesligado(t *testing.T) {
	h := setup(t)
	_, email := h.empresa("Presencial Desligado")
	ctx := authctx.With(context.Background(), authctx.Principal{Tipo: "usuario", TenantID: tenantDe(t, h, email), UserID: uuid.New(), Nome: "Teste"})
	antes := contar8(t, h, `SELECT count(*) FROM aprovacoes`) + contar8(t, h, `SELECT count(*) FROM audit_log WHERE acao='presencial'`)
	err := h.db.Tx(ctx, func(tx pgx.Tx) error {
		return aprovacao.Presencial(ctx, tx, uuid.New(), uuid.New(), "limite", false)
	})
	if err != nil {
		t.Fatal(err)
	}
	if depois := contar8(t, h, `SELECT count(*) FROM aprovacoes`) + contar8(t, h, `SELECT count(*) FROM audit_log WHERE acao='presencial'`); depois != antes {
		t.Fatalf("desligado gravou %d linhas", depois-antes)
	}
}

// PERM-14: código errado não libera; código válido libera e registra a aprovação presencial uma vez (ligado) ou nenhuma (desligado).
func TestAcessoPERM14Codigos(t *testing.T) {
	h := setup(t)
	x := montar9(t, h, "Perm14 Codigos")
	x.limites(linha8("vendas.desconto_item_pct", "valor", "5", "20"))
	presenciais := func() int {
		return contar8(t, h, `SELECT count(*) FROM aprovacoes WHERE tenant_id=$1 AND canal_decisao='presencial'`, x.tenant)
	}
	vender := func(codigo string) resp {
		return x.vendedor.do("POST", "/v1/vendas", x.pedido("2", "10", map[string]any{"codigo_gerente": codigo}))
	}
	// desligado: o código vale como sempre e nada vai para a tabela de aprovações
	expect(t, vender("7070"), 201)
	if n := presenciais(); n != 0 {
		t.Fatalf("desligado gravou %d aprovações presenciais", n)
	}
	x.modo(`{"vendas":"ativo"}`)
	if r := vender("0000"); r.Status == 201 {
		t.Fatal("código errado liberou a venda")
	}
	if n := presenciais(); n != 0 {
		t.Fatalf("código errado registrou %d aprovações", n)
	}
	expect(t, vender("7070"), 201)
	if n := presenciais(); n != 1 {
		t.Fatalf("código válido deveria registrar uma aprovação presencial, registrou %d", n)
	}
}
