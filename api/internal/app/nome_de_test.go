package app_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/db"
)

// DUP-133: db.NomeDe roda na transação da empresa; a RLS esconde o registro de outra empresa e o filtro de «não excluído» vale para
// itens e pessoas (NomeDeComExcluidos ainda os mostra).
func TestNomeDeComRLS(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Nome De Alfa")
	h.empresa("Nome De Beta")
	ba := carregarBase(t, a)
	itemA := prodComSaldo(t, a, ba, "Parafuso Alfa", "1")
	rc := a.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente Alfa"})
	expect(t, rc, 201)
	pessoaA := rc.M()["id"].(string)
	var userA, lojaA uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT u.id, l.id FROM users u JOIN tenants t ON t.id = u.tenant_id JOIN lojas l ON l.tenant_id = t.id
		WHERE t.nome = 'Nome De Alfa' LIMIT 1`).Scan(&userA, &lojaA); err != nil {
		t.Fatal(err)
	}
	ids := map[string]uuid.UUID{"lojas": lojaA, "users": userA, "itens": uuid.MustParse(itemA), "pessoas": uuid.MustParse(pessoaA)}
	nomes := map[string]string{"itens": "Parafuso Alfa", "pessoas": "Cliente Alfa"}

	leia := func(tenant string, fn func(ctx context.Context, tx pgx.Tx) error) {
		t.Helper()
		if err := numTx(t, h, tenant, uuid.Nil, fn); err != nil {
			t.Fatal(err)
		}
	}
	// dentro da empresa: acha
	leia("Nome De Alfa", func(ctx context.Context, tx pgx.Tx) error {
		for tab, id := range ids {
			nome, achou, err := db.NomeDe(ctx, tx, tab, id)
			if err != nil || !achou || nome == "" || (nomes[tab] != "" && nome != nomes[tab]) {
				t.Errorf("%s: nome=%q achou=%v err=%v", tab, nome, achou, err)
			}
		}
		if _, achou, err := db.NomeDe(ctx, tx, "lojas", uuid.New()); achou || err != nil {
			t.Errorf("id inexistente: achou=%v err=%v", achou, err)
		}
		if _, _, err := db.NomeDe(ctx, tx, "pedidos", uuid.New()); err == nil {
			t.Error("tabela fora da lista deveria dar erro")
		}
		return nil
	})
	// outra empresa: a RLS devolve «sem linha»
	leia("Nome De Beta", func(ctx context.Context, tx pgx.Tx) error {
		for tab, id := range ids {
			if nome, achou, err := db.NomeDe(ctx, tx, tab, id); achou || err != nil || nome != "" {
				t.Errorf("%s de outra empresa: nome=%q achou=%v err=%v", tab, nome, achou, err)
			}
			if _, achou, err := db.NomeDeComExcluidos(ctx, tx, tab, id); achou || err != nil {
				t.Errorf("%s de outra empresa (com excluídos): achou=%v err=%v", tab, achou, err)
			}
		}
		return nil
	})
	// excluído (soft delete): NomeDe não acha; NomeDeComExcluidos acha
	expect(t, a.do("DELETE", "/v1/clientes/"+pessoaA, nil), 204)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE itens SET deleted_at = now() WHERE id = $1`, itemA); err != nil {
		t.Fatal(err)
	}
	leia("Nome De Alfa", func(ctx context.Context, tx pgx.Tx) error {
		for _, tab := range []string{"itens", "pessoas"} {
			if _, achou, err := db.NomeDe(ctx, tx, tab, ids[tab]); achou || err != nil {
				t.Errorf("%s excluído: achou=%v err=%v", tab, achou, err)
			}
			if nome, achou, err := db.NomeDeComExcluidos(ctx, tx, tab, ids[tab]); !achou || err != nil || nome != nomes[tab] {
				t.Errorf("%s excluído (com excluídos): nome=%q achou=%v err=%v", tab, nome, achou, err)
			}
		}
		return nil
	})
}
