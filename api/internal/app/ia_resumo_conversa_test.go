package app_test

import (
	"context"
	"strings"
	"testing"
)

// IA-V2-03: conversa longa com o recurso ligado guarda um resumo do começo (sem dados pessoais); desligado, nada é resumido.
func TestIAResumoConversa(t *testing.T) {
	h := setup(t)
	appIAFake(t, h)
	c, _ := h.empresa("IA Resumo")
	ctx := context.Background()

	rodar := func(n int) string {
		var id string
		for i := 0; i < n; i++ {
			// Faça o tempo do histórico avançar sem esperar e sem desativar o limite por minuto.
			if i > 0 && i%10 == 0 {
				if _, err := h.db.Sys.Exec(ctx, `UPDATE ia_mensagens SET created_at=created_at-interval '2 minutes' WHERE conversa_id=$1`, id); err != nil {
					t.Fatal(err)
				}
			}
			msg := "pergunta qualquer sobre o caixa"
			if i == 0 {
				msg = "Lembre que a padaria Estrela prefere boleto e o contato é ana@nitrous.test"
			}
			r := c.do("POST", "/v1/ia/conversar", map[string]any{"mensagem": msg, "conversa_id": id})
			expect(t, r, 200)
			id, _ = r.M()["conversa_id"].(string)
		}
		return id
	}

	// desligado: nenhuma conversa é resumida
	semResumo := rodar(10)
	var resumo string
	if err := h.db.Sys.QueryRow(ctx, `SELECT coalesce(resumo, '') FROM ia_conversas WHERE id = $1`, semResumo).Scan(&resumo); err != nil || resumo != "" {
		t.Fatalf("sem o recurso não há resumo: %q %v", resumo, err)
	}

	expect(t, c.do("PUT", "/v1/ia/recursos", map[string]any{"ligados": []string{"resumo"}}), 200)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE ia_mensagens SET created_at=created_at-interval '2 minutes' WHERE conversa_id=$1`, semResumo); err != nil {
		t.Fatal(err)
	}
	id := rodar(40)
	var cobertas int
	if err := h.db.Sys.QueryRow(ctx, `SELECT coalesce(resumo, ''), resumo_msgs FROM ia_conversas WHERE id = $1`, id).Scan(&resumo, &cobertas); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ToLower(resumo), "padaria estrela") || cobertas < 65 || len([]rune(resumo)) > 2000 {
		t.Fatalf("o resumo deveria guardar o fato do começo: %q (%d)", resumo, cobertas)
	}
	if strings.Contains(resumo, "@") || strings.Contains(resumo, "ana") {
		t.Fatalf("o resumo não pode guardar dados pessoais: %q", resumo)
	}
}
