package app_test

import "testing"

func erroFinanceiroCampo(t *testing.T, r resp, campo string) {
	t.Helper()
	expect(t, r, 422)
	var problema struct{ Errors []struct{ Location string } }
	r.JSON(&problema)
	for _, e := range problema.Errors {
		if e.Location == "body."+campo {
			return
		}
	}
	t.Fatalf("faltou erro por campo %s: %s", campo, r.Body)
}

func TestFinanceiroRegressaoDescontoBaixa(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Reg Desconto")
	b := montarFin(t, c)
	for _, tipo := range []string{"pagar", "receber"} {
		t.Run(tipo, func(t *testing.T) {
			body := b.pagar(nil)
			path := "/v1/financeiro/contas-a-pagar"
			if tipo == "receber" {
				body, path = b.receber(nil), "/v1/financeiro/contas-a-receber"
			}
			r := c.do("POST", path, body)
			expect(t, r, 201)
			path += "/" + r.M()["id"].(string)
			erroFinanceiroCampo(t, c.do("POST", path+"/baixas", map[string]any{"valor": "10", "juros": "2", "multa": "3", "desconto": "15,01"}), "desconto")
			l := c.do("GET", path, nil).M()
			if l["valor_pago"] != "0.00" || len(l["baixas"].([]any)) != 0 || contaSaldo(t, c, b.conta) != "0.00" {
				t.Fatalf("baixa inválida teve efeito: %v", l)
			}
			// O limite admite líquido zero; a tarifa continua sendo despesa separada.
			expect(t, c.do("POST", path+"/baixas", map[string]any{"valor": "10", "juros": "2", "multa": "3", "desconto": "15"}), 200)
			if contaSaldo(t, c, b.conta) != "0.00" {
				t.Fatal("desconto no limite mudou o saldo bancário")
			}
		})
	}
}

func TestFinanceiroRegressaoCentavos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Reg Centavos")
	b := montarFin(t, c)
	path := "/v1/financeiro/contas-a-pagar"
	for _, campo := range []string{"valor", "juros", "desconto"} {
		t.Run(campo, func(t *testing.T) {
			erroFinanceiroCampo(t, c.do("POST", path, b.pagar(map[string]any{campo: "0,005"})), campo)
		})
	}
	t.Run("parcelas explícitas", func(t *testing.T) {
		erroFinanceiroCampo(t, c.do("POST", path, b.pagar(map[string]any{"valor": "0,01", "parcelamento": map[string]any{"itens": []map[string]any{
			{"vencimento": "2099-01-01", "valor": "0,005"}, {"vencimento": "2099-02-01", "valor": "0,005"},
		}}})), "parcelamento.itens[0].valor")
	})
	r := c.do("POST", path, b.pagar(map[string]any{"valor": "0,03", "parcelamento": map[string]any{"quantidade": 3}}))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	for _, campo := range []string{"valor", "juros", "multa", "desconto", "tarifa"} {
		t.Run("baixa "+campo, func(t *testing.T) {
			erroFinanceiroCampo(t, c.do("POST", path+"/"+id+"/baixas", map[string]any{campo: "0.005"}), campo)
		})
	}
	erroFinanceiroCampo(t, c.do("PUT", path+"/"+id, b.pagar(map[string]any{"valor": "0.015"})), "valor")
	pg := c.do("GET", path, nil).M()
	if pg["total"] != float64(3) {
		t.Fatalf("entradas inválidas persistidas: %v", pg)
	}
	for _, it := range pg["items"].([]any) {
		if it.(map[string]any)["valor"] != "0.01" {
			t.Fatalf("parcelamento perdeu centavos: %v", it)
		}
	}
}
