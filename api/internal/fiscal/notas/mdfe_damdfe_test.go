package notas

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func damdfeDeTeste(status string, simulado bool) damdfe {
	chave := "35261211222333000181580010000000171482139770"
	itens := []MDFeItem{
		{Chave: "35261111222333000181550010000000011200000011", MunicipioCodigo: "3550308", Municipio: "SÃO PAULO", UF: "SP", Valor: "31.20"},
		{Chave: "35261111222333000181550010000000021200000022", MunicipioCodigo: "3509502", Municipio: "CAMPINAS", UF: "SP", Valor: "31.20"},
	}
	agora := time.Date(2026, 12, 2, 9, 0, 0, 0, time.FixedZone("BRT", -3*3600))
	d := MDFeDocumento{ID: uuid.New(), Serie: 1, Numero: 17, Ambiente: 2, Status: status, Chave: chave, Protocolo: "135260000000777", UFInicio: "SP", UFFim: "SP", Placa: "ABC1D23",
		Reboques: []string{"XYZ9876"}, Condutores: []MDFeCondutor{{Nome: "João da Silva", CPF: "52998224725"}}, Lacres: []string{"L1"}, PesoKG: "25.5000", ValorCarga: "62.40", QtdNFe: 2,
		Simulado: simulado, Emissao: agora, AutorizadoEm: &agora, Itens: itens,
		Eventos: []MDFeEventoRegistro{{Tipo: "110114", Aceito: true, Protocolo: "135260000000888", CriadoEm: agora}}}
	cfg := FiscalConfig{FiscalConfigDados: FiscalConfigDados{RazaoSocial: "Mercado Fiscal Ltda", Fantasia: "Mercado Fiscal", CNPJ: "11222333000181", IE: "123456789", Logradouro: "Rua do Comércio", Numero: "100", Bairro: "Centro", Cidade: "São Paulo", UF: "SP"}}
	return damdfe{Doc: d, Emitente: cfg, Itens: itens}
}

func TestDAMDFERenderiza(t *testing.T) {
	for _, st := range []string{"autorizado", "cancelado", "pendente", "rejeitado", "encerrado"} {
		b, err := renderizarDAMDFE(damdfeDeTeste(st, false))
		if err != nil || !bytes.HasPrefix(b, []byte("%PDF")) || len(b) < 2000 {
			t.Fatalf("%s: %v (%d bytes)", st, err, len(b))
		}
	}
	// muitas NF-e quebram em mais páginas sem estourar
	d := damdfeDeTeste("autorizado", true)
	for i := 0; i < 120; i++ {
		d.Itens = append(d.Itens, MDFeItem{Chave: d.Doc.Chave, Municipio: "CAMPINAS", UF: "SP", Valor: "10.00"})
	}
	b, err := renderizarDAMDFE(d)
	if err != nil || strings.Count(string(b), "/Type /Page\n") < 2 && strings.Count(string(b), "/Type /Page") < 3 {
		t.Fatalf("várias páginas: %v", err)
	}
}

func TestRotuloStatusMDFe(t *testing.T) {
	if f, m := rotuloStatusMDFe(MDFeDocumento{Status: "cancelado"}); !strings.Contains(f, "CANCELADO") || m != "MDF-e CANCELADO" {
		t.Fatal(f, m)
	}
	if _, m := rotuloStatusMDFe(MDFeDocumento{Status: "autorizado", Simulado: true}); m != "SIMULAÇÃO" {
		t.Fatal(m)
	}
	if f, _ := rotuloStatusMDFe(MDFeDocumento{Status: "autorizado"}); !strings.Contains(f, "HOMOLOGAÇÃO") {
		t.Fatal(f)
	}
}
