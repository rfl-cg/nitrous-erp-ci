package notas

import (
	"encoding/json"
	"testing"
)

func TestDIFALDesoneracaoBloqueiamEmissao(t *testing.T) {
	for _, campo := range []string{"partilha_interestadual", "descontar_desonerado"} {
		rg := regra("20", "49")
		if campo == "partilha_interestadual" {
			rg.ICMS.PartilhaInterestadual = true
		} else {
			rg.ICMS.DescontarDesonerado = true
		}
		r := CalcularItem(entrada(3, rg))
		raw, _ := json.Marshal(r)
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		bloqueios, _ := m["bloqueios_emissao"].([]any)
		if len(bloqueios) == 0 || len(r.Avisos) == 0 {
			t.Fatalf("%s precisa bloquear emissão, preservando rascunho: %s", campo, raw)
		}
		n := NotaFiscal{Status: "rascunho", Itens: []NotaItem{{Ordem: 1, Impostos: r}}}
		n.prepararEmissao()
		if n.Emitivel || n.ValidarEmissao() == nil {
			t.Fatalf("%s passou pela validação de emissão", campo)
		}
	}
}

func TestAutorizadosXMLVaoParaOMotorSoComDigitos(t *testing.T) {
	cfg := FiscalConfig{XMLAutorizados: []string{"11.444.777/0001-61", "", "529.982.247-25"}}
	got := autorizadosXML(cfg, NFe)
	if len(got) != 2 || got[0] != "11444777000161" || got[1] != "52998224725" {
		t.Fatalf("autorizados: %v", got)
	}
	if len(autorizadosXML(FiscalConfig{}, NFe)) != 0 {
		t.Fatal("sem configuração não há autorizados")
	}
}

// X-08: a SEFAZ-BA rejeitou a NF-e sem autXML (486) e manda informar o CNPJ dela
// quando a loja não tem escritório de contabilidade.
func TestAutorizadosXMLNaBahia(t *testing.T) {
	ba := FiscalConfig{UF: "BA"}
	if got := autorizadosXML(ba, NFe); len(got) != 1 || got[0] != "13937073000156" {
		t.Fatalf("NF-e da BA sem autorizado: %v", got)
	}
	if got := autorizadosXML(ba, NFCe); len(got) != 0 {
		t.Fatalf("a NFC-e não leva o CNPJ da SEFAZ-BA: %v", got)
	}
	ba.XMLAutorizados = []string{"11.444.777/0001-61"}
	if got := autorizadosXML(ba, NFe); len(got) != 1 || got[0] != "11444777000161" {
		t.Fatalf("o escritório configurado substitui o CNPJ da SEFAZ-BA: %v", got)
	}
}
