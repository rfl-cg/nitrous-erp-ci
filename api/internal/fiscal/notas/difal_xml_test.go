package notas

import (
	"strings"
	"testing"
	"time"

	"github.com/beevik/etree"
	"github.com/shopspring/decimal"
	"nitrous/api/internal/fiscal/sefaz"
)

// Exercita o caminho real cálculo -> conversão da nota -> XML. O oráculo lê
// os números serializados, sem reutilizar calcularDIFAL para validar NA15-10.
func TestDIFALBeneficiosNoXMLENA1510(t *testing.T) {
	for _, tc := range []struct {
		nome, cst, redOrigem, redDestino, redFCP, aliquotaFCP, baseDestino, baseFCP, difal, fcp string
		isentoOrigem, isentoDestino, semGrupo                                                   bool
	}{
		{nome: "normal", cst: "00", aliquotaFCP: "2", baseDestino: "100.00", baseFCP: "100.00", difal: "8.50", fcp: "2.00"},
		{nome: "isencao_destino_CST00", cst: "00", isentoDestino: true, aliquotaFCP: "2", baseDestino: "0.00", baseFCP: "100.00", difal: "0.00", fcp: "2.00"},
		{nome: "isencao_destino_FCP_tambem_dispensado", cst: "00", isentoDestino: true, aliquotaFCP: "0", baseDestino: "0.00", baseFCP: "100.00", difal: "0.00", fcp: "0.00"},
		{nome: "isencao_origem_NA15_nao_aplicavel_CST40", cst: "40", isentoOrigem: true, aliquotaFCP: "2", baseDestino: "100.00", baseFCP: "100.00", difal: "8.50", fcp: "2.00"},
		{nome: "reducao_origem_NA15_nao_aplicavel_CST20", cst: "20", redOrigem: "50", aliquotaFCP: "2", baseDestino: "100.00", baseFCP: "100.00", difal: "8.50", fcp: "2.00"},
		{nome: "isencao_ambas_FCP_devido", cst: "40", isentoOrigem: true, isentoDestino: true, aliquotaFCP: "2", baseDestino: "0.00", baseFCP: "100.00", difal: "0.00", fcp: "2.00"},
		{nome: "isencao_ambas_sem_FCP", cst: "40", isentoOrigem: true, isentoDestino: true, aliquotaFCP: "0", semGrupo: true},
		{nome: "reducao_destino_25_CST00", cst: "00", redDestino: "25", aliquotaFCP: "2", baseDestino: "75.00", baseFCP: "100.00", difal: "3.38", fcp: "2.00"},
		{nome: "reducao_ambas_FCP_independente", cst: "20", redOrigem: "50", redDestino: "25", redFCP: "50", aliquotaFCP: "2", baseDestino: "75.00", baseFCP: "50.00", difal: "3.38", fcp: "1.00"},
	} {
		t.Run(tc.nome, func(t *testing.T) {
			rg := regra(tc.cst, "49")
			rg.ICMS = RegraICMS{Situacao: tc.cst, Aliquota: "12", AliquotaDestino: "20.5", AliquotaFCP: tc.aliquotaFCP, Reducao: tc.redOrigem, PartilhaInterestadual: true}
			if tc.nome != "normal" {
				rg.ICMS.BeneficioDIFAL = &BeneficioDIFAL{FundamentoLegal: "Benefício confirmado para o cenário de teste", IsentoOrigem: tc.isentoOrigem, IsentoDestino: tc.isentoDestino, ReducaoDestino: tc.redDestino, ReducaoFCP: tc.redFCP}
			}
			e := entrada(3, rg)
			e.Quantidade, e.ValorUnit, e.Desconto = dd("1"), dd("100"), dd("0")
			e.Interestadual, e.ConsumidorFinal, e.NaoContribuinte = true, true, true
			imp := CalcularItem(e)
			if len(imp.BloqueiosEmissao) > 0 {
				t.Fatal(imp.BloqueiosEmissao)
			}
			n := NotaFiscal{Modelo: 55, Serie: 1, Numero: 123, Status: "rascunho", NaturezaNome: "VENDA", TipoOperacao: 1, Destino: 2, Finalidade: 1, ConsumidorFinal: true, Presenca: 1, Emissao: time.Now(),
				Destinatario: &NotaDestinatario{Documento: "11444777000161", Nome: "Consumidor Teste", IndicadorIE: 9, Logradouro: "Rua de Teste", Numero: "1", Bairro: "Centro", Cidade: "Sao Paulo", CodigoMunicipio: "3550308", UF: "SP", CEP: "01001000"},
				Transporte:   NotaTransporte{Modalidade: 9}, Itens: []NotaItem{{Ordem: 1, Codigo: "1", Descricao: "Produto Teste", NCM: "61091000", CFOP: "6102", Unidade: "UN", Quantidade: "1", ValorUnit: "100", Subtotal: "100.00", Impostos: imp}},
				Totais: NotaTotais{Produtos: "100.00", BaseICMS: imp.ICMS.Base, ICMS: imp.ICMS.Valor, Total: "100.00"}}
			cfg := FiscalConfig{FiscalConfigDados: FiscalConfigDados{RazaoSocial: "Empresa Teste", CNPJ: "11222333000181", IE: "123456789", CRT: 3, UF: "BA", CodigoMunicipio: "2927408", Cidade: "Salvador", Logradouro: "Rua de Teste", Numero: "1", Bairro: "Centro", CEP: "40000000"}}
			motor, problemas := (&Service{}).paraNotaFiscal(t.Context(), n, cfg, 2, "12345678", time.Now())
			if len(problemas.lista) > 0 {
				t.Fatal(problemas.lista)
			}
			raw, _, err := sefaz.GerarXML(motor)
			if err != nil {
				t.Fatal(err)
			}
			doc := etree.NewDocument()
			if err = doc.ReadFromBytes(raw); err != nil {
				t.Fatal(err)
			}
			g := doc.FindElement("//ICMSUFDest")
			if tc.semGrupo {
				if g != nil {
					t.Fatal("isenção em ambas sem FCP deve dispensar o grupo")
				}
				return
			}
			if g == nil {
				t.Fatal("grupo ICMSUFDest ausente")
			}
			ler := func(p *etree.Element, k string) decimal.Decimal {
				t.Helper()
				v := p.FindElement(k)
				if v == nil {
					t.Fatalf("campo %s ausente", k)
				}
				d, err := decimal.NewFromString(v.Text())
				if err != nil {
					t.Fatal(err)
				}
				return d
			}
			if tc.cst == "00" {
				// NT 2020.005 v1.21: só CST 00 e saída. Cada produto é
				// arredondado em duas casas; tolerância oficial de R$ 0,01.
				proprio := doc.FindElement("//ICMS00")
				dest := ler(g, "vBCUFDest").Mul(ler(g, "pICMSUFDest")).Div(dd("100")).Round(2)
				inter := ler(proprio, "vBC").Mul(ler(g, "pICMSInter")).Div(dd("100")).Round(2)
				esperado := dest.Sub(inter).Mul(ler(g, "pICMSInterPart")).Div(dd("100")).Round(2)
				if esperado.IsNegative() {
					esperado = decimal.Zero
				}
				if ler(g, "vICMSUFDest").Sub(esperado).Abs().GreaterThan(dd("0.01")) {
					t.Errorf("NA15-10/815: XML informa %s, fórmula calcula %s", ler(g, "vICMSUFDest"), esperado)
				}
			}
			for k, want := range map[string]string{"vBCUFDest": tc.baseDestino, "vBCFCPUFDest": tc.baseFCP, "vICMSUFDest": tc.difal, "vFCPUFDest": tc.fcp} {
				if g.FindElement(k).Text() != want {
					t.Errorf("%s: recebido %s, esperado %s", k, g.FindElement(k).Text(), want)
				}
			}
			if !ler(g, "vFCPUFDest").Equal(ler(g, "vBCFCPUFDest").Mul(ler(g, "pFCPUFDest")).Div(dd("100")).Round(2)) {
				t.Fatal("FCP do XML não fecha com sua base independente")
			}
			if tc.isentoDestino && tc.cst == "00" {
				legado := n
				legado.Itens = append([]NotaItem(nil), n.Itens...)
				antigo := *imp.DIFAL
				antigo.Base = "100.00"
				legado.Itens[0].Impostos.DIFAL = &antigo
				_, p := (&Service{}).paraNotaFiscal(t.Context(), legado, cfg, 2, "12345678", time.Now())
				if !strings.Contains(p.texto(), "815") {
					t.Fatal("rascunho legado deve bloquear na conversão, antes da reserva de envio")
				}
			}
		})
	}
}
