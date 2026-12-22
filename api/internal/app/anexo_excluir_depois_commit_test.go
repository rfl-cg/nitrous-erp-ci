package app_test

// ROB-66: o arquivo do anexo só é apagado depois do commit. Com a auditoria recusada (gatilho de teste), a exclusão falha, a linha volta e o
// arquivo continua abrindo; sem falha, a linha e o arquivo somem, como sempre.

import (
	"context"
	"testing"
)

const (
	funcRecusaAuditoriaAnexo = `CREATE OR REPLACE FUNCTION rob66_recusa_auditoria() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'rob66: banco recusou a auditoria'; END $$`
	gatilhoRecusaAuditoriaAnexo = `CREATE TRIGGER rob66_recusa_auditoria BEFORE INSERT ON audit_log
		FOR EACH ROW WHEN (NEW.acao = 'anexo_removido') EXECUTE FUNCTION rob66_recusa_auditoria()`
)

func TestAnexoExcluirSoApagaOArquivoDepoisDoCommit(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Anexo Commit")
	ctx := context.Background()
	id := c.do("POST", "/v1/clientes", clientePJ("38392730000158", "Anexo Commit")).M()["id"].(string)
	r := c.upload("/v1/anexos?entidade=cliente&entidade_id="+id, "contrato.txt", []byte("conteudo do contrato"))
	expect(t, r, 201)
	aid := r.M()["id"].(string)

	// auditoria recusada: a transação desfaz, a linha volta e o arquivo continua lá.
	for _, ddl := range []string{funcRecusaAuditoriaAnexo, gatilhoRecusaAuditoriaAnexo} {
		if _, err := h.db.Sys.Exec(ctx, ddl); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = h.db.Sys.Exec(context.Background(), `DROP TRIGGER IF EXISTS rob66_recusa_auditoria ON audit_log`) //ignora:ok limpeza do teste
		_, _ = h.db.Sys.Exec(context.Background(), `DROP FUNCTION IF EXISTS rob66_recusa_auditoria()`)           //ignora:ok limpeza do teste
	})
	if r := c.do("DELETE", "/v1/anexos/"+aid, nil); r.Status < 500 {
		t.Fatalf("com a auditoria recusada a exclusão devia falhar: %d %s", r.Status, r.Body)
	}
	r = c.do("GET", "/v1/anexos/"+aid, nil)
	expect(t, r, 200)
	if string(r.Body) != "conteudo do contrato" {
		t.Fatalf("o arquivo devia continuar abrindo: %s", r.Body)
	}
	var lista []map[string]any
	c.do("GET", "/v1/anexos?entidade=cliente&entidade_id="+id, nil).JSON(&lista)
	if len(lista) != 1 {
		t.Fatalf("a linha do anexo devia ter voltado: %v", lista)
	}

	// sem a falha: some a linha e o arquivo.
	if _, err := h.db.Sys.Exec(ctx, `DROP TRIGGER rob66_recusa_auditoria ON audit_log`); err != nil {
		t.Fatal(err)
	}
	expect(t, c.do("DELETE", "/v1/anexos/"+aid, nil), 204)
	expect(t, c.do("GET", "/v1/anexos/"+aid, nil), 404)
}
