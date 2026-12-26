package sefaz

import (
	"context"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"nitrous/api/internal/fiscal"
)

// X-36: o grupo YC (gPgtoVinc) da NT 2026.006 passa no esquema oficial PL 010h v1.03 na NF-e e na NFC-e, com e sem vínculo, sai na
// posição certa (depois de pag e infIntermed, antes de infAdic) e não mexe nos pagamentos YA.
func TestXSDOficialVinculoPagamento(t *testing.T) {
	vinculos := []fiscal.PagamentoVinculado{
		{NPag: 1, IDTransacao: "E12345678202612011200abcdef12345", Meio: "17", CNPJReceb: "11222333000181", CNPJBasePSP: "00416968"},
		{NPag: 2, IDTransacao: "boleto-0001", Meio: "15", CNPJReceb: "12ABC34501DE35", CNPJBasePSP: "12ABC345"},
	}
	for _, modelo := range []int{55, 65} {
		cfg := ConfigNFCe{}
		if modelo == 65 {
			cfg = ConfigNFCe{IDToken: 1, CSC: "SEGREDO-TESTE", URLQRCode: "https://consulta.nitrous.test/qr", URLConsulta: "https://consulta.nitrous.test/chave"}
		}
		c, chamadas := clienteOficial(t, modelo, cfg)
		for _, cs := range []struct {
			nome string
			v    []fiscal.PagamentoVinculado
		}{{"sem_vinculo", nil}, {"um_vinculo", vinculos[:1]}, {"dois_vinculos", vinculos}} {
			t.Run(map[int]string{55: "nfe_", 65: "nfce_"}[modelo]+cs.nome, func(t *testing.T) {
				n := notaTeste()
				n.Modelo = modelo
				if modelo == 65 {
					n.Destinatario = nil
				}
				n.Pagamentos = []fiscal.Pagamento{{Meio: "17", Valor: "10.00"}}
				n.InformacoesAdicionais = "Teste"
				n.VinculosPagamento = cs.v
				xml, _, err := c.AssinarNota(n)
				if err != nil {
					t.Fatal(err)
				}
				if err = c.validarXSD(context.Background(), "nfe_v4.00.xsd", xml); err != nil {
					t.Fatalf("nfe_v4.00.xsd reprovou o gPgtoVinc: %v\n%s", err, detalheXSD(filepath.Join("schemas", "nfe_v4.00.xsd"), xml))
				}
				antes := chamadas.Load()
				_, err = c.Autorizar(context.Background(), n)
				passou(t, chamadas, antes, err, func() string { return detalheXSD(filepath.Join("schemas", "enviNFe_v4.00.xsd"), xml) })
				s := string(xml)
				if len(cs.v) == 0 {
					if strings.Contains(s, "gPgtoVinc") {
						t.Fatal("nota sem vínculo não pode trazer gPgtoVinc")
					}
					return
				}
				g := regexp.MustCompile(`<gPgtoVinc>.*?</gPgtoVinc>`).FindString(s)
				want := `<gPgtoVinc><gPgto nPag="1" idTransacao="E12345678202612011200abcdef12345"><tpMeioPgto>17</tpMeioPgto><CNPJReceb>11222333000181</CNPJReceb><CNPJBasePSP>00416968</CNPJBasePSP></gPgto>`
				if !strings.HasPrefix(g, want) {
					t.Fatalf("gPgtoVinc difere do dourado:\n got %s\nwant %s...", g, want)
				}
				if got := strings.Count(g, "<gPgto "); got != len(cs.v) {
					t.Fatalf("gPgto: %d, esperado %d", got, len(cs.v))
				}
				if i, j, k := strings.Index(s, "</pag>"), strings.Index(s, "<gPgtoVinc>"), strings.Index(s, "<infAdic>"); !(i < j && j < k) {
					t.Fatalf("ordem errada: pag %d, gPgtoVinc %d, infAdic %d", i, j, k)
				}
				if !strings.Contains(s, "<detPag><tPag>17</tPag><vPag>10.00</vPag></detPag>") {
					t.Fatal("o YA (detPag) mudou com o vínculo")
				}
			})
		}
	}
}

// O esquema barra nPag e idTransacao duplicados (rejeição 215, YC03-10 e YC04-20) e nPag com zero à esquerda; o motor barra antes
// de assinar (ValidarNota).
func TestXSDOficialVinculoPagamentoReprovaInvalido(t *testing.T) {
	c, _ := clienteOficial(t, 55, ConfigNFCe{})
	n := notaTeste()
	n.VinculosPagamento = []fiscal.PagamentoVinculado{
		{NPag: 1, IDTransacao: "tx-0001", Meio: "17", CNPJReceb: "11222333000181", CNPJBasePSP: "00416968"},
		{NPag: 2, IDTransacao: "tx-0002", Meio: "15", CNPJReceb: "11222333000181", CNPJBasePSP: "00416968"},
	}
	xml, _, err := c.AssinarNota(n)
	if err != nil {
		t.Fatal(err)
	}
	for nome, ruim := range map[string]string{
		"nPag duplicado":        strings.Replace(string(xml), `nPag="2"`, `nPag="1"`, 1),
		"idTransacao duplicado": strings.Replace(string(xml), `idTransacao="tx-0002"`, `idTransacao="tx-0001"`, 1),
		"nPag com zero":         strings.Replace(string(xml), `nPag="2"`, `nPag="02"`, 1),
		"id curto":              strings.Replace(string(xml), `idTransacao="tx-0002"`, `idTransacao="x"`, 1),
		"base do PSP com 7":     strings.Replace(string(xml), `<CNPJBasePSP>00416968</CNPJBasePSP></gPgto></gPgtoVinc>`, `<CNPJBasePSP>0041696</CNPJBasePSP></gPgto></gPgtoVinc>`, 1),
		"sem CNPJReceb":         strings.Replace(string(xml), `<CNPJReceb>11222333000181</CNPJReceb>`, ``, 1),
	} {
		if ruim == string(xml) {
			t.Fatalf("%s: o teste não alterou o XML", nome)
		}
		if err := c.validarXSD(context.Background(), "nfe_v4.00.xsd", []byte(ruim)); err == nil {
			t.Fatalf("%s deveria ser reprovado pelo esquema", nome)
		}
	}
	n.VinculosPagamento[1].Meio = "03"
	if _, _, err := c.AssinarNota(n); err == nil || !strings.Contains(err.Error(), "1273") {
		t.Fatalf("meio inválido deve ser barrado antes de assinar (1273): %v", err)
	}
	n.VinculosPagamento[1].Meio, n.VinculosPagamento[1].CNPJReceb = "15", "11222333000180"
	if _, _, err := c.AssinarNota(n); err == nil || !strings.Contains(err.Error(), "1274") {
		t.Fatalf("CNPJ inválido deve ser barrado antes de assinar (1274): %v", err)
	}
}
