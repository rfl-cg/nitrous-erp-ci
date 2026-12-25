package app_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
)

// regraICMS monta o grupo de tributação de um item com o ICMS pedido e PIS/COFINS/IBS/CBS neutros.
func regraICMS(icms map[string]any) map[string]any {
	return map[string]any{"ufs": []string{}, "icms": icms, "ipi": map[string]any{"situacao": ""}, "pis": map[string]any{"situacao": "49"}, "cofins": map[string]any{"situacao": "49"},
		"ibscbs": map[string]any{"situacao": "000", "classificacao": "000001", "cbs": map[string]any{}, "ibs_estadual": map[string]any{}, "ibs_municipal": map[string]any{}}}
}

func grupoICMS(t *testing.T, c *client, nome string, icms map[string]any) string {
	t.Helper()
	r := c.do("POST", "/v1/fiscal/tributacoes", map[string]any{"nome": nome, "regras": []map[string]any{regraICMS(icms)}})
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func corpoNFCe(x cenarioFiscal, grupo, pago string) map[string]any {
	b := notaBody(x, "Venda balcão", nil, "1", "100")
	b["itens"].([]map[string]any)[0]["grupo_id"] = grupo
	b["pagamentos"] = []map[string]any{{"meio": "01", "valor": pago}}
	return b
}

// A tributação que a NFC-e proíbe (MOC N12-30/34 e N12a-20/40) tem de barrar a emissão ANTES de reservar o envio:
// a nota continua rascunho, editável, e sai normalmente depois de corrigida.
func TestFiscalNFCeTributacaoProibidaNaoPrendeANota(t *testing.T) {
	for _, tc := range []struct {
		nome   string
		crt    int
		icms   map[string]any
		valido map[string]any
	}{
		{"CSOSN 900 com ST", 1, map[string]any{"situacao": "900", "origem": 0, "aliquota": "12", "mva": "40", "aliquota_st": "20.5"}, map[string]any{"situacao": "102", "origem": 0}},
		{"CST 10 em loja CRT 3", 3, map[string]any{"situacao": "10", "origem": 0, "aliquota": "12", "mva": "40", "aliquota_st": "20.5"}, map[string]any{"situacao": "00", "origem": 0, "aliquota": "20.5"}},
		{"CSOSN 101", 1, map[string]any{"situacao": "101", "origem": 0, "aliquota_credito": "2"}, map[string]any{"situacao": "102", "origem": 0}},
		{"CSOSN 900 com FCP próprio", 1, map[string]any{"situacao": "900", "origem": 0, "aliquota": "12", "aliquota_fcp": "2"}, map[string]any{"situacao": "102", "origem": 0}},
	} {
		t.Run(tc.nome, func(t *testing.T) {
			f := &sefazFalsa{}
			_, c, x := cenarioEmissao(t, "NFCe Proibida "+tc.nome, comFalsa(f), false)
			expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": tc.crt, "csc": "CSC-DE-TESTE-0123456789"})), 200)
			ruim := grupoICMS(t, c, "Proibido "+tc.nome, tc.icms)
			bom := grupoICMS(t, c, "Corrigido "+tc.nome, tc.valido)
			r := c.do("POST", "/v1/fiscal/nfce", corpoNFCe(x, ruim, "100.00"))
			expect(t, r, 201)
			id := r.M()["id"].(string)
			// O pagamento cobre o total (com ST ele passa de 100): a recusa tem de vir da tributação, não da conferência dos pagamentos.
			total := r.M()["totais"].(map[string]any)["total"].(string)
			expect(t, c.do("PUT", "/v1/fiscal/nfce/"+id, corpoNFCe(x, ruim, total)), 200)
			for i := 0; i < 2; i++ { // a segunda tentativa prova que a primeira não reservou o envio
				r = c.do("POST", "/v1/fiscal/nfce/"+id+"/emitir", nil)
				expect(t, r, 422)
				if strings.Contains(string(r.Body), "soma dos pagamentos") {
					t.Fatalf("a recusa deveria ser da tributação: %s", r.Body)
				}
				r = c.do("GET", "/v1/fiscal/nfce/"+id, nil)
				expect(t, r, 200)
				if r.M()["status"] != "rascunho" || r.M()["editavel"] != true || r.M()["emissao_incerta"] != false || r.M()["transmitindo"] != false {
					t.Fatalf("a nota não pode ficar presa: %s", r.Body)
				}
			}
			if f.autorizar.Load() != 0 {
				t.Fatal("não deveria transmitir")
			}
			expect(t, c.do("PUT", "/v1/fiscal/nfce/"+id, corpoNFCe(x, bom, "100.00")), 200)
			r = c.do("POST", "/v1/fiscal/nfce/"+id+"/emitir", nil)
			expect(t, r, 200)
			if r.M()["status"] != "autorizada" {
				t.Fatalf("depois de corrigida a nota precisa emitir: %s", r.Body)
			}
		})
	}
}

// Se o XML não puder ser montado ou assinado, o erro volta como 422 antes de reservar o envio: a nota não fica presa.
func TestFiscalEmissaoEnsaioDaAssinaturaAntesDeReservar(t *testing.T) {
	f := novoRoteiro()
	_, c, x := cenarioEmissao(t, "Ensaio assinatura", comRoteiro(f), false)
	id := novaNFe(t, c, x, nil)["id"].(string)
	f.assinarErro = errors.New("certificado fora da validade")
	r := c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "certificado fora da validade") {
		t.Fatalf("o erro da assinatura precisa aparecer: %s", r.Body)
	}
	if f.autorizar.Load() != 0 {
		t.Fatal("não deve transmitir")
	}
	n := lerNotaJSON(t, c, id)
	if n["status"] != "rascunho" || n["editavel"] != true || n["emissao_incerta"] != false || n["transmitindo"] != false {
		t.Fatalf("a nota não pode ficar presa: %v", n)
	}
	f.assinarErro = nil
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 200)
}

// ST já retida (CSOSN 500 e CST 60) sem os valores da aquisição emite com o grupo opcional omitido.
func TestFiscalSTRetidaSemValoresOmiteOGrupo(t *testing.T) {
	for _, tc := range []struct {
		modelo string
		crt    int
		sit    string
	}{{"nfce", 1, "500"}, {"nfe", 1, "500"}, {"nfce", 3, "60"}, {"nfe", 3, "60"}} {
		t.Run(fmt.Sprintf("%s CRT%d CSOSN/CST %s", tc.modelo, tc.crt, tc.sit), func(t *testing.T) {
			f := novoRoteiro()
			_, c, x := cenarioEmissao(t, fmt.Sprintf("ST retida %s %d", tc.modelo, tc.crt), comRoteiro(f), false)
			expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": tc.crt, "csc": "CSC-DE-TESTE-0123456789"})), 200)
			g := grupoICMS(t, c, "ST retida", map[string]any{"situacao": tc.sit, "origem": 0})
			var b map[string]any
			if tc.modelo == "nfce" {
				b = corpoNFCe(x, g, "100.00")
			} else {
				b = notaBody(x, "Venda de mercadoria", destCompleto, "1", "100")
				b["itens"].([]map[string]any)[0]["grupo_id"] = g
			}
			r := c.do("POST", "/v1/fiscal/"+tc.modelo, b)
			expect(t, r, 201)
			if r.M()["emitivel"] != true {
				t.Fatalf("sem os valores da ST retida a nota ainda deve ser emitível: %s", r.Body)
			}
			id := r.M()["id"].(string)
			r = c.do("POST", "/v1/fiscal/"+tc.modelo+"/"+id+"/emitir", nil)
			expect(t, r, 200)
			if r.M()["status"] != "autorizada" {
				t.Fatalf("emissão: %s", r.Body)
			}
			var n fiscal.Nota
			select {
			case n = <-f.notasVistas:
			case <-time.After(5 * time.Second):
				t.Fatal("emissor não recebeu a nota")
			}
			xml, _, err := sefaz.GerarXML(n)
			s := string(xml)
			if err != nil || !strings.Contains(s, "<CSOSN>"+tc.sit+"</CSOSN>") && !strings.Contains(s, "<CST>"+tc.sit+"</CST>") {
				t.Fatalf("XML: %v %s", err, xml)
			}
			for _, tag := range []string{"vBCSTRet", "pST", "vICMSSubstituto", "vICMSSTRet"} {
				if strings.Contains(s, "<"+tag+">") {
					t.Fatalf("o grupo de ST retida deveria sair omitido (%s): %s", tag, xml)
				}
			}
		})
	}
}
