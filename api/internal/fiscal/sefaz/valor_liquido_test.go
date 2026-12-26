package sefaz

import (
	"context"
	"strings"
	"testing"

	"nitrous/api/internal/fiscal"
)

func TestValorLiquidoXMLDourado(t *testing.T) {
	for _, modelo := range []int{55, 65} {
		n := notaTeste()
		n.Modelo = modelo
		cfg := ConfigNFCe{}
		if modelo == 65 {
			n.Destinatario = nil
			cfg = ConfigNFCe{IDToken: 1, CSC: "SEGREDO-TESTE", URLQRCode: "https://consulta.nitrous.test/qr", URLConsulta: "https://consulta.nitrous.test/chave"}
		}
		n.Emitente.CRT = 3
		n.Itens[0].ICMS = fiscal.ICMS{CST: "00", Base: "10.00", Aliquota: "18.00", Valor: "1.80"}
		n.Totais.BaseICMS, n.Totais.ICMS = "10.00", "1.80"
		c, _ := clienteOficial(t, modelo, cfg)
		for _, ligado := range []bool{false, true} {
			if ligado {
				n.Itens[0].ValorUnitarioLiquido, n.Itens[0].ValorTotalLiquido = "8.2000000001", "8.20"
				n.Totais.ProdutosLiquidos = "8.20"
			}
			xml, _, err := c.AssinarNota(n)
			if err != nil {
				t.Fatal(err)
			}
			if err := c.validarXSD(context.Background(), "nfe_v4.00.xsd", xml); err != nil {
				t.Fatalf("modelo %d, ligado %t: %v", modelo, ligado, err)
			}
			if ligado {
				for _, dourado := range []string{
					"<vProd>10.00</vProd><vUnComLiq>8.2000000001</vUnComLiq><vProdLiq>8.20</vProdLiq><cEANTrib>",
					"<total><vProdLiqTot>8.20</vProdLiqTot><ICMSTot>",
				} {
					if !strings.Contains(string(xml), dourado) {
						t.Errorf("modelo %d: trecho esperado %q", modelo, dourado)
					}
				}
			} else if strings.Contains(string(xml), "vUnComLiq") || strings.Contains(string(xml), "vProdLiq") {
				t.Errorf("modelo %d: líquido saiu com a opção desligada", modelo)
			}
		}
	}
}

func TestValorLiquidoRejeicoes(t *testing.T) {
	for _, c := range []struct {
		nome, unitario, produto, total, erro string
		finalidade                           int
	}{
		{"omissão permitida", "", "", "", "", 1},
		{"limite inferior", "8.20", "8.19", "8.19", "", 1},
		{"limite superior", "8.20", "8.21", "8.21", "", 1},
		{"abaixo do limite", "8.2000000001", "8.19", "8.19", "1279", 1},
		{"acima do limite", "8.1999999999", "8.21", "8.21", "1279", 1},
		{"complementar dispensa multiplicação", "8.20", "8.22", "8.22", "", 2},
		{"par incompleto", "8.20", "", "", "informe vUnComLiq e vProdLiq juntos", 1},
		{"sem total", "8.20", "8.20", "", "1282", 1},
		{"total diferente", "8.20", "8.20", "8.22", "1283", 1},
		{"total sem itens líquidos", "", "", "8.20", "1283", 1},
		{"zero informado sem total", "0", "0.00", "", "1282", 1},
	} {
		t.Run(c.nome, func(t *testing.T) {
			n := notaTeste()
			n.Finalidade = c.finalidade
			n.Itens[0].ValorUnitarioLiquido, n.Itens[0].ValorTotalLiquido = c.unitario, c.produto
			n.Totais.ProdutosLiquidos = c.total
			_, _, err := GerarXML(n)
			if c.erro == "" && err != nil {
				t.Fatal(err)
			}
			if c.erro != "" && (err == nil || !strings.Contains(err.Error(), c.erro)) {
				t.Fatalf("esperava %q, veio %v", c.erro, err)
			}
		})
	}
}
