package notas

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Pacote nota-54: nota sem os campos novos (data de saída, ajuste do total) gera byte a byte o XML de antes. O dourado foi gerado
// por este mesmo teste sobre o código da main, sem o pacote (ATUALIZAR_GOLDEN=1); não o regenere com o código novo.
func TestXMLSemOsCamposNovosIdenticoAoDeAntes(t *testing.T) {
	emissao := time.Date(2026, 12, 1, 13, 0, 0, 0, time.UTC)
	nota := func() NotaFiscal {
		return notaSimplesTeste(emissao, itemSimplesTeste(1, "5102", "01", "2026-12-01", false), itemSimplesTeste(2, "5102", "01", "2026-12-01", false))
	}
	xml, problemas := xmlSimplesTeste(t, nota(), cfgSimplesTeste(""))
	if len(problemas) > 0 {
		t.Fatal(problemas)
	}
	arq := filepath.Join("testdata", "nfe_antes_do_nota54.golden.xml")
	if os.Getenv("ATUALIZAR_GOLDEN") != "" {
		if err := os.WriteFile(arq, []byte(xml), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	esperado, err := os.ReadFile(arq)
	if err != nil {
		t.Fatal(err)
	}
	if xml != string(esperado) {
		t.Fatalf("o XML da nota sem os campos novos mudou:\n%s", xml)
	}
	// e a data de saída acrescenta só a tag dela
	com := nota()
	saida := emissao.Add(time.Hour)
	com.DataSaida = &saida
	novo, problemas := xmlSimplesTeste(t, com, cfgSimplesTeste(""))
	if len(problemas) > 0 {
		t.Fatal(problemas)
	}
	ini, fim := strings.Index(novo, "<dhSaiEnt>"), strings.Index(novo, "</dhSaiEnt>")
	if ini < 0 || novo[:ini]+novo[fim+len("</dhSaiEnt>"):] != xml {
		t.Fatalf("a data de saída mudou mais que a própria tag:\n%s", novo)
	}
}

// Rejeição 506: só na NF-e de saída, com a saída anterior à hora que vale para a emissão.
func TestDataSaidaAntesDaEmissao(t *testing.T) {
	envio := time.Date(2026, 12, 1, 17, 5, 30, 0, time.UTC)
	em := func(d time.Duration) *time.Time { x := envio.Add(d); return &x }
	for nome, c := range map[string]struct {
		n     NotaFiscal
		barra bool
	}{
		"rascunho enviado depois":      {NotaFiscal{Modelo: NFe, TipoOperacao: 1, DataSaida: em(-48 * time.Hour)}, true},
		"«agora» digitado, envio após": {NotaFiscal{Modelo: NFe, TipoOperacao: 1, DataSaida: em(-30 * time.Second)}, true},
		"mesmo segundo":                {NotaFiscal{Modelo: NFe, TipoOperacao: 1, DataSaida: em(0)}, false},
		"futura":                       {NotaFiscal{Modelo: NFe, TipoOperacao: 1, DataSaida: em(time.Hour)}, false},
		"sem saída":                    {NotaFiscal{Modelo: NFe, TipoOperacao: 1}, false},
		"nota de entrada":              {NotaFiscal{Modelo: NFe, TipoOperacao: 0, DataSaida: em(-time.Hour)}, false},
		"NFC-e":                        {NotaFiscal{Modelo: NFCe, TipoOperacao: 1, DataSaida: em(-time.Hour)}, false},
	} {
		p := regraDataSaida(c.n, envio, "BA")
		if (len(p) == 1) != c.barra {
			t.Errorf("%s: %+v", nome, p)
		}
		if c.barra && (p[0].Campo != "data_saida" || p[0].CStat != 506 || p[0].Gravidade != gravErro || !strings.Contains(p[0].Mensagem, "01/12/2026 14:05")) {
			t.Errorf("%s: %+v", nome, p[0])
		}
	}
}
