package notas

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/fiscal/sefaz"
)

// vol-55: a quantidade é inteira, os pesos têm até 3 casas e os textos até 60 caracteres; o que passa fica no formato do XML.
func TestArrumarVolume(t *testing.T) {
	for _, c := range []struct{ entrada, sai, erro string }{
		{"1", "1", ""}, {"1,00", "1", ""}, {"2.0", "2", ""}, {"1.000", "1000", ""}, {" 3 ", "3", ""}, {"0", "0", ""},
		{"1,5", "1,5", "quantidade"}, {"-1", "-1", "quantidade"}, {"duas", "duas", "quantidade"}, {"1234567890123456", "1234567890123456", "quantidade"},
	} {
		var erro string
		v := arrumarVolume(NotaVolume{Quantidade: c.entrada}, func(campo, _ string) { erro = campo })
		if v.Quantidade != c.sai || erro != c.erro {
			t.Errorf("quantidade %q = %q (%q), esperado %q (%q)", c.entrada, v.Quantidade, erro, c.sai, c.erro)
		}
	}
	for _, c := range []struct{ entrada, sai, erro string }{
		{"12,5", "12.500", ""}, {"1.234,567", "1234.567", ""}, {"0", "0.000", ""}, {"0,5", "0.500", ""}, {"13.000", "13.000", ""},
		{"1,2345", "1,2345", "peso_bruto"}, {"-2", "-2", "peso_bruto"}, {"10 kg", "10 kg", "peso_bruto"}, {"1234567890123", "1234567890123", "peso_bruto"},
	} {
		var erro string
		v := arrumarVolume(NotaVolume{PesoBruto: c.entrada}, func(campo, _ string) { erro = campo })
		if v.PesoBruto != c.sai || erro != c.erro {
			t.Errorf("peso %q = %q (%q), esperado %q (%q)", c.entrada, v.PesoBruto, erro, c.sai, c.erro)
		}
	}
	var campos []string
	longo := strings.Repeat("a", 61)
	arrumarVolume(NotaVolume{Especie: longo, Marca: longo, Numeracao: longo}, func(campo, _ string) { campos = append(campos, campo) })
	if strings.Join(campos, ",") != "especie,marca,numeracao" {
		t.Fatalf("textos longos: %v", campos)
	}
	// Quem monta a entrada a partir de nota gravada descarta o que não passa.
	if v := volumeAproveitavel(NotaVolume{Quantidade: "1,5", PesoBruto: "2,5", Especie: longo}); v.Quantidade != "" || v.PesoBruto != "2.500" || len(v.Especie) != 60 {
		t.Fatalf("aproveitável: %+v", v)
	}
	if volumeParaMotor(NotaVolume{Especie: "  "}) != nil || volumeParaMotor(NotaVolume{}) != nil {
		t.Fatal("sem campo preenchido não há grupo")
	}
}

// O que a nota guarda vai no XML, volta igual na leitura do XML e sai igual no DANFE de um e de outro.
func TestVolumeNoXMLENaLeitura(t *testing.T) {
	rg := regra("102", "49")
	e := entrada(1, rg)
	e.Quantidade, e.ValorUnit, e.Desconto = dd("1"), dd("100"), dd("0")
	imp := CalcularItem(e)
	n := NotaFiscal{Modelo: 55, Serie: 1, Numero: 123, Status: "rascunho", NaturezaNome: "VENDA", TipoOperacao: 1, Destino: 1, Finalidade: 1, ConsumidorFinal: true, Presenca: 1, Emissao: time.Now(),
		Destinatario: &NotaDestinatario{Documento: "11444777000161", Nome: "Consumidor Teste", IndicadorIE: 9, Logradouro: "Rua de Teste", Numero: "1", Bairro: "Centro", Cidade: "Salvador", CodigoMunicipio: "2927408", UF: "BA", CEP: "40000000"},
		Transporte:   NotaTransporte{Modalidade: 0}, Itens: []NotaItem{{Ordem: 1, Codigo: "1", Descricao: "Produto Teste", NCM: "61091000", CFOP: "5102", Unidade: "UN", Quantidade: "1", ValorUnit: "100", Subtotal: "100.00", Impostos: imp}},
		Totais: NotaTotais{Produtos: "100.00", Total: "100.00"}}
	cfg := FiscalConfig{FiscalConfigDados: FiscalConfigDados{RazaoSocial: "Empresa Teste", CNPJ: "11222333000181", IE: "123456789", CRT: 1, UF: "BA", CodigoMunicipio: "2927408", Cidade: "Salvador", Logradouro: "Rua de Teste", Numero: "1", Bairro: "Centro", CEP: "40000000"}}
	gerar := func(n NotaFiscal) []byte {
		t.Helper()
		motor, problemas := (&Service{}).paraNotaFiscal(t.Context(), n, cfg, 2, "12345678", time.Now())
		if len(problemas.lista) > 0 {
			t.Fatal(problemas.lista)
		}
		raw, _, err := sefaz.GerarXML(motor)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	if x := string(gerar(n)); !strings.Contains(x, "<transp><modFrete>0</modFrete></transp>") {
		t.Fatalf("sem volume o transp não muda: %s", x)
	}
	n.Transporte.Volume = NotaVolume{Quantidade: "3", Especie: "Caixa", Marca: "Serra", Numeracao: "1 a 3", PesoLiquido: "12.500", PesoBruto: "13.000"}
	raw := gerar(n)
	if x := string(raw); !strings.Contains(x, "<vol><qVol>3</qVol><esp>Caixa</esp><marca>Serra</marca><nVol>1 a 3</nVol><pesoL>12.500</pesoL><pesoB>13.000</pesoB></vol></transp>") {
		t.Fatalf("vol no XML: %s", x)
	}
	l, err := lerNFeXML(raw)
	if err != nil {
		t.Fatal(err)
	}
	lida, _, err := (&Service{}).notaDoXML(t.Context(), l, uuid.Nil, raw)
	if err != nil {
		t.Fatal(err)
	}
	if lida.Transporte.Volume != n.Transporte.Volume {
		t.Fatalf("leitura = %+v", lida.Transporte.Volume)
	}
	do, da := dadosDanfe(n).Transporte, dadosDanfe(lida).Transporte
	if !reflect.DeepEqual(do, da) || do.Marca != "Serra" || do.Numeracao != "1 a 3" {
		t.Fatalf("DANFE do rascunho %+v, do XML %+v", do, da)
	}
	// Só um campo preenchido: só ele entra.
	n.Transporte.Volume = NotaVolume{PesoBruto: "2,5"}
	if x := string(gerar(n)); !strings.Contains(x, "<vol><pesoB>2.500</pesoB></vol>") {
		t.Fatalf("só o peso: %s", x)
	}
}

// Revisão do vol-55: o TString do XSD não aceita nada acima de Latin-1; a pontuação que o celular põe sozinho vira a simples no XML
// e o resto é recusado no campo.
func TestVolumeCaracteresDoLeiaute(t *testing.T) {
	recusados := map[string]string{}
	v := arrumarVolume(NotaVolume{Especie: "Caixa 🚚", Marca: "D’Ouro", Numeracao: "1 – 3"}, func(campo, msg string) { recusados[campo] = msg })
	if len(recusados) != 1 || !strings.Contains(recusados["especie"], "não aceita") {
		t.Fatalf("recusados: %v", recusados)
	}
	if v.Marca != "D’Ouro" || v.Numeracao != "1 – 3" {
		t.Fatalf("o digitado fica como veio: %+v", v)
	}
	// «…» vira três pontos no XML: o limite conta o que vai.
	recusados = map[string]string{}
	arrumarVolume(NotaVolume{Marca: strings.Repeat("a", 58) + "…x"}, func(campo, msg string) { recusados[campo] = msg })
	if recusados["marca"] == "" {
		t.Fatal("marca que passa de 60 no XML não foi recusada")
	}
	m := volumeParaMotor(NotaVolume{Especie: "Caixa 🚚", Marca: "D’Ouro “A”", Numeracao: "1 – 3…"})
	if m == nil || m.Especie != "Caixa" || m.Marca != `D'Ouro "A"` || m.Numeracao != "1 - 3..." {
		t.Fatalf("volume do XML: %+v", m)
	}
}

func TestPesoImpresso(t *testing.T) {
	// Só o que está no formato gravado (ponto e 3 casas) ganha a vírgula; texto antigo sai como veio.
	for gravado, quer := range map[string]string{"12.500": "12,500", "13.000": "13,000", "0.250": "0,250", "12,5": "12,5", "1.250,5": "1.250,5", "13": "13", "": ""} {
		if got := pesoImpresso(gravado); got != quer {
			t.Errorf("%q: %q, queria %q", gravado, got, quer)
		}
	}
}
