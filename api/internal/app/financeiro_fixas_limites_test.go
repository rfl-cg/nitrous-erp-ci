package app_test

import (
	"context"
	"testing"
)

func TestFinanceiroRegressaoReduzirRepeticoes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Reg Fixas")
	b := montarFin(t, c)
	for _, modo := range []string{"vezes", "ate"} {
		t.Run(modo, func(t *testing.T) {
			body := b.pagar(map[string]any{"proximo_vencimento": "2099-01-01", "repeticao": modo, "repeticao_vezes": 4, "repeticao_ate": "2099-04-01"})
			delete(body, "vencimento")
			r := c.do("POST", "/v1/financeiro/contas-fixas", body)
			expect(t, r, 201)
			path := "/v1/financeiro/contas-fixas/" + r.M()["id"].(string)
			body["proximo_vencimento"] = r.M()["proximo_vencimento"]
			body["repeticao_vezes"], body["repeticao_ate"] = 1, "2099-01-01"
			r = c.do("PUT", path, body)
			expect(t, r, 200)
			if r.M()["situacao"] != "encerrada" || r.M()["gerados"] != float64(1) {
				t.Fatalf("reduzir não encerrou: %s", r.Body)
			}
			expect(t, c.do("POST", path+"/gerar-agora", nil), 409)
			// Defesa contra séries antigas que ficaram ativas com o limite excedido.
			if _, err := h.db.Sys.Exec(context.Background(), `UPDATE contas_fixas SET situacao = 'ativa' WHERE id = $1`, r.M()["id"]); err != nil {
				t.Fatal(err)
			}
			expect(t, c.do("POST", path+"/gerar-agora", nil), 409)
			body["repeticao_vezes"], body["repeticao_ate"] = 3, "2099-03-01"
			expect(t, c.do("PUT", path, body), 200)
			r = c.do("POST", path+"/gerar-agora", nil)
			expect(t, r, 200)
			if r.M()["gerados"] != float64(2) {
				t.Fatalf("ampliar não reativou: %s", r.Body)
			}
			// A geração automática também encerra séries antigas sem criar faturas extras.
			if _, err := h.db.Sys.Exec(context.Background(), `UPDATE contas_fixas SET situacao = 'ativa', repeticao = 'vezes', repeticao_vezes = 2, proximo_vencimento = '2020-01-01' WHERE id = $1`, r.M()["id"]); err != nil {
				t.Fatal(err)
			}
			r = c.do("POST", "/v1/financeiro/contas-fixas/gerar", nil)
			expect(t, r, 200)
			if r.M()["gerados"] != float64(0) {
				t.Fatalf("geração automática ultrapassou limite: %s", r.Body)
			}
			r = c.do("GET", path, nil)
			expect(t, r, 200)
			if r.M()["gerados"] != float64(2) || r.M()["situacao"] != "encerrada" {
				t.Fatalf("geração automática não encerrou: %s", r.Body)
			}
		})
	}
}
