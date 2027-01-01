package app_test

import (
	"context"
	"strings"
	"testing"
)

// X-17: uma nota com aritmética divergente (rascunho adulterado no banco, como um dado antigo ou um bug de cálculo) é recusada ANTES
// de reservar o envio e de assinar: nada vai à SEFAZ, a nota continua rascunho e a mensagem lista as divergências.
func TestFiscalEmissaoRecusaNotaComAritmeticaDivergente(t *testing.T) {
	f := &sefazFalsa{}
	h, c, x := cenarioEmissao(t, "Mercado Aritmetica", comFalsa(f), false)
	emissaoEm2026(h) // o total de PIS adulterado só existe em nota de 2026
	id := novaNFe(t, c, x, nil)["id"].(string)

	// O que o service gravou fecha: o ensaio de assinatura passa (a nota emitiria).
	// Agora o valor unitário muda sem o subtotal (vProd ≠ qCom × vUnCom) e o total do ICMS fica diferente da soma dos itens.
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE nota_itens SET valor_unit = valor_unit + 1 WHERE nota_id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE notas_fiscais SET total_bc_icms = total_bc_icms + 5, total_pis = total_pis + 1 WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ { // a segunda tentativa prova que a primeira não reservou o envio
		r := c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
		expect(t, r, 422)
		corpo := string(r.Body)
		for _, esperado := range []string{"A nota não pode ser emitida", "vProd", "difere de quantidade × valor unitário", "vBC do total", "vPIS do total"} {
			if !strings.Contains(corpo, esperado) {
				t.Fatalf("a recusa deveria citar %q: %s", esperado, corpo)
			}
		}
		r = c.do("GET", "/v1/fiscal/nfe/"+id, nil)
		expect(t, r, 200)
		if r.M()["status"] != "rascunho" || r.M()["editavel"] != true || r.M()["emissao_incerta"] != false || r.M()["transmitindo"] != false {
			t.Fatalf("a nota não pode ficar presa: %s", r.Body)
		}
	}
	if f.autorizar.Load() != 0 {
		t.Fatal("nota divergente não pode ser transmitida")
	}
}

// A NFC-e também: pagamentos que não cobrem o total e indPres inválido saem na mesma lista, e a nota segue editável.
func TestFiscalEmissaoNFCeRecusaRegrasDaNFCe(t *testing.T) {
	f := &sefazFalsa{}
	h, c, x := cenarioEmissao(t, "NFCe Regras X17", comFalsa(f), false)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 1, "csc": "CSC-DE-TESTE-0123456789"})), 200)
	grupo := grupoICMS(t, c, "Simples X17", map[string]any{"situacao": "102", "origem": 0})
	r := c.do("POST", "/v1/fiscal/nfce", corpoNFCe(x, grupo, "100.00"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE notas_fiscais SET presenca = 2 WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	r = c.do("POST", "/v1/fiscal/nfce/"+id+"/emitir", nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "indPres") {
		t.Fatalf("a recusa deveria citar indPres: %s", r.Body)
	}
	if f.autorizar.Load() != 0 {
		t.Fatal("não deveria transmitir")
	}
}
