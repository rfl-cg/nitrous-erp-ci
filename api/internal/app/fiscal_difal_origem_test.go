package app_test

import (
	"context"
	"strings"
	"testing"
)

func TestFiscalDIFALBeneficiosPersistemBasesIndependentes(t *testing.T) {
	for _, tc := range []struct {
		nome, cst, icms, difal, base string
		origem, destino              bool
	}{
		{nome: "isenção só na origem", cst: "40", origem: true, icms: "0.00", difal: "8.50", base: "100.00"},
		{nome: "isenção só no destino", cst: "00", destino: true, icms: "12.00", difal: "0.00", base: "0.00"},
	} {
		t.Run(tc.nome, func(t *testing.T) {
			h := setup(t)
			c, _ := h.empresa("DIFAL Benefício Origem")
			x := montarFiscal(t, c)
			expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3})), 200)
			r := c.do("POST", "/v1/fiscal/tributacoes", map[string]any{
				"nome": tc.nome,
				"regras": []map[string]any{{
					"ufs": []string{},
					"icms": map[string]any{"situacao": tc.cst, "origem": 0, "aliquota": "12", "aliquota_destino": "20.5", "aliquota_fcp": "2", "partilha_interestadual": true,
						"beneficio_difal": map[string]any{"fundamento_legal": "Benefício confirmado para a operação de teste", "isento_origem": tc.origem, "isento_destino": tc.destino}},
					"ipi": map[string]any{"situacao": ""}, "pis": map[string]any{"situacao": "49"}, "cofins": map[string]any{"situacao": "49"},
					"ibscbs": map[string]any{"situacao": "000", "cbs": map[string]any{}, "ibs_estadual": map[string]any{}, "ibs_municipal": map[string]any{}},
				}},
			})
			expect(t, r, 201)
			body := notaBody(x, "Venda de mercadoria", map[string]any{
				"documento": "11444777000161", "nome": "Consumidor Final de Teste", "indicador_ie": 9,
				"logradouro": "Rua de Teste", "numero": "1", "bairro": "Centro", "cidade": "Belo Horizonte", "codigo_municipio": "3106200", "uf": "MG",
			}, "1", "100")
			body["consumidor_final"] = true
			body["itens"].([]map[string]any)[0]["grupo_id"] = r.M()["id"]
			r = c.do("POST", "/v1/fiscal/nfe", body)
			expect(t, r, 201)
			id := r.M()["id"].(string)
			r = c.do("GET", "/v1/fiscal/nfe/"+id, nil)
			expect(t, r, 200)
			imp := r.M()["itens"].([]any)[0].(map[string]any)["impostos"].(map[string]any)
			ic, difal := imp["icms"].(map[string]any), imp["difal"].(map[string]any)
			if ic["valor"] != tc.icms || difal["valor_destino"] != tc.difal || difal["base"] != tc.base || difal["base_fcp"] != "100.00" || difal["valor_fcp"] != "2.00" || difal["aliquota_interestadual"] != "12.0000" {
				t.Fatalf("persistência da operação 100 (%s): %v", tc.nome, imp)
			}
			if tc.destino {
				// Simula um rascunho calculado pela versão anterior, com base
				// cheia e DIFAL zero. Não pode reservar envio nem ficar incerto.
				_, err := h.db.Sys.Exec(context.Background(), `UPDATE nota_itens SET tributos=jsonb_set(tributos,'{difal,base}','"100.00"') WHERE nota_id=$1`, id)
				if err != nil {
					t.Fatal(err)
				}
				r = c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
				expect(t, r, 422)
				if !strings.Contains(string(r.Body), "815") {
					t.Fatalf("precisa explicar divergência NA15-10: %s", r.Body)
				}
				r = c.do("GET", "/v1/fiscal/nfe/"+id, nil)
				if r.M()["status"] != "rascunho" || r.M()["emissao_incerta"] != false || r.M()["transmitindo"] != false {
					t.Fatalf("validação reservou envio indevidamente: %s", r.Body)
				}
			}
		})
	}
}
