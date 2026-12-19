package notas

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/migrations"
)

func TestValorLiquidoCalculo(t *testing.T) {
	ligado := true
	inicio := time.Date(2026, 12, 14, 0, 0, 0, 0, fusoUF("BA"))
	for _, c := range []struct {
		nome, override, unitario, total string
		opcao                           *bool
		crt                             int
		data                            time.Time
		ambiente                        fiscal.Ambiente
	}{
		{"padrão desligado", "", "", "", nil, 3, inicio, fiscal.Producao},
		{"cálculo de 2026", "", "28.8585", "173.16", &ligado, 3, inicio, fiscal.Producao},
		{"produção antes do aviso", "", "", "", &ligado, 3, inicio.Add(-time.Second), fiscal.Producao},
		{"homologação antes da produção", "", "28.8585", "173.16", &ligado, 3, inicio.Add(-time.Second), fiscal.Homologacao},
		{"cálculo de 2027", "", "31.8", "190.80", &ligado, 3, inicio.AddDate(1, 0, 0), fiscal.Producao},
		{"omissão no Simples", "true", "", "", &ligado, 1, inicio, fiscal.Producao},
		{"override desliga", "false", "", "", &ligado, 3, inicio, fiscal.Producao},
		{"override liga", "true", "28.8585", "173.16", nil, 3, inicio, fiscal.Producao},
	} {
		t.Run(c.nome, func(t *testing.T) {
			t.Setenv("NITROUS_FISCAL_VALOR_LIQUIDO", c.override)
			item := fiscal.Item{Quantidade: "3.0000", ValorUnitario: "40.00", ValorTotal: "120.00", Desconto: "12.00", Frete: "10.00",
				ICMS: fiscal.ICMS{CST: "00", Aliquota: "20.5", Valor: "24.19"},
				PIS:  fiscal.Contribuicao{CST: "01", Aliquota: "1.65", Valor: "1.55"}, COFINS: fiscal.Contribuicao{CST: "01", Aliquota: "7.6", Valor: "7.13"}}
			n := fiscal.Nota{Emissao: c.data, Ambiente: c.ambiente, TipoOperacao: 1, Finalidade: 1,
				Emitente: fiscal.Emitente{CRT: c.crt}, Itens: []fiscal.Item{item, item},
				Totais: fiscal.Totais{Produtos: "240.00", Nota: "236.00"}}
			param := NotaItem{Impostos: ImpostosItem{Parametros: &ParametrosTributarios{ICMSForaBasePISCOFINS: true}}}
			(&Service{}).preencherValorLiquido(t.Context(), &n, []NotaItem{param, param}, FiscalConfig{FiscalConfigDados: FiscalConfigDados{ValorLiquido: c.opcao}})
			if n.Itens[0].ValorUnitarioLiquido != c.unitario || n.Totais.ProdutosLiquidos != c.total {
				t.Fatalf("unitário %q, somatório %q", n.Itens[0].ValorUnitarioLiquido, n.Totais.ProdutosLiquidos)
			}
			if n.Itens[0].ValorTotal != "120.00" || n.Totais.Produtos != "240.00" || n.Totais.Nota != "236.00" {
				t.Fatal("o líquido alterou os valores tradicionais")
			}
		})
	}
}

func TestValorLiquidoOmiteOpcaoPendentePeloSimples(t *testing.T) {
	t.Setenv("NITROUS_FISCAL_VALOR_LIQUIDO", "true")
	regime := 2
	item := fiscal.Item{Quantidade: "1.0000", ValorUnitario: "40.00",
		ICMS: fiscal.ICMS{CST: "00", Aliquota: "20.50"}, PIS: fiscal.Contribuicao{CST: "07"}, COFINS: fiscal.Contribuicao{CST: "07"}}
	n := fiscal.Nota{Emissao: time.Date(2026, 11, 1, 0, 0, 0, 0, fusoUF("BA")), Ambiente: fiscal.Homologacao,
		Finalidade: 1, TipoOperacao: 1, Emitente: fiscal.Emitente{CRT: 3}, Itens: []fiscal.Item{item}}
	param := NotaItem{Impostos: ImpostosItem{Parametros: &ParametrosTributarios{}}}
	(&Service{}).preencherValorLiquido(t.Context(), &n, []NotaItem{param}, FiscalConfig{FiscalConfigDados: FiscalConfigDados{IBSCBSRegime: &regime}})
	if n.Itens[0].ValorTotalLiquido != "" || n.Totais.ProdutosLiquidos != "" {
		t.Fatal("a opção pendente pelo Simples já impede a emissão do líquido antes da vigência de tpRegimeIBSCBS")
	}
}

func TestValorLiquidoLerXMLRecebido(t *testing.T) {
	for _, temLiquido := range []bool{true, false} {
		item, total := "", ""
		if temLiquido {
			item = "<vUnComLiq>28.8585000001</vUnComLiq><vProdLiq>86.58</vProdLiq>"
			total = "<vProdLiqTot>86.58</vProdLiqTot>"
		}
		xml := `<nfeProc xmlns="http://www.portalfiscal.inf.br/nfe"><NFe><infNFe Id="NFe35261112345678000195550010000001231123456788">
			<det nItem="1"><prod><vProd>120.00</vProd>` + item + `</prod></det>
			<total>` + total + `<ICMSTot><vNF>118.00</vNF></ICMSTot></total></infNFe></NFe></nfeProc>`
		lida, err := lerNFeXML([]byte(xml))
		if err != nil {
			t.Fatal(err)
		}
		inf := lida.nfe.InfNFe
		prod := inf.Det[0].Prod
		if prod.VProd != "120.00" || inf.Total.ICMSTot.VNF != "118.00" {
			t.Fatal("valores tradicionais não foram lidos")
		}
		if temLiquido {
			if prod.VUnComLiq != "28.8585000001" || prod.VProdLiq != "86.58" || inf.Total.VProdLiqTot != "86.58" {
				t.Fatalf("líquido não lido: %+v, %+v", prod, inf.Total)
			}
		} else if prod.VUnComLiq != "" || prod.VProdLiq != "" || inf.Total.VProdLiqTot != "" {
			t.Fatal("campos ausentes foram preenchidos")
		}
	}
}

func TestValorLiquidoOmiteNotaComItemInelegivel(t *testing.T) {
	t.Setenv("NITROUS_FISCAL_VALOR_LIQUIDO", "true")
	item := fiscal.Item{Quantidade: "1", ValorUnitario: "40.00", ICMS: fiscal.ICMS{CST: "00", Aliquota: "20.50"},
		PIS: fiscal.Contribuicao{CST: "07"}, COFINS: fiscal.Contribuicao{CST: "07"}}
	param := NotaItem{Impostos: ImpostosItem{Parametros: &ParametrosTributarios{}}}
	for _, c := range []struct {
		nome    string
		alterar func(*fiscal.Item)
	}{
		{"ICMS-ST", func(i *fiscal.Item) { i.ICMS.CST = "60" }},
		{"PIS monofásico", func(i *fiscal.Item) { i.PIS.CST = "04" }},
		{"COFINS monofásica", func(i *fiscal.Item) { i.COFINS.CST = "04" }},
	} {
		t.Run(c.nome, func(t *testing.T) {
			n := fiscal.Nota{Emissao: time.Date(2026, 12, 14, 0, 0, 0, 0, fusoUF("BA")), Ambiente: fiscal.Producao,
				Finalidade: 1, TipoOperacao: 1, Emitente: fiscal.Emitente{CRT: 3}, Itens: []fiscal.Item{item, item}}
			c.alterar(&n.Itens[1])
			(&Service{}).preencherValorLiquido(t.Context(), &n, []NotaItem{param, param}, FiscalConfig{})
			verificarOmissaoValorLiquido(t, n)
		})
	}
}

func TestValorLiquidoImpostoSeletivo(t *testing.T) {
	t.Setenv("NITROUS_FISCAL_VALOR_LIQUIDO", "true")
	urls := dbtest.Exigir(t)
	admin, app := urls.Admin, urls.App
	ctx := t.Context()
	dbtest.Travar(t, admin)
	if err := db.Migrate(ctx, admin, migrations.FS); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, app)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	s := &Service{db: &db.DB{App: pool}}
	for _, c := range []struct {
		nome, ncm            string
		contribuinte, omitir bool
	}{
		{"contribuinte com NCM sujeito a IS", "24022000", true, true},
		{"contribuinte com NCM sem IS", "09024000", true, false},
		{"não contribuinte com NCM sujeito a IS", "24022000", false, false},
	} {
		t.Run(c.nome, func(t *testing.T) {
			item := fiscal.Item{Quantidade: "1", ValorUnitario: "40.00", ICMS: fiscal.ICMS{CST: "00", Aliquota: "20.50"}, NCM: "09024000"}
			n := fiscal.Nota{Emissao: time.Date(2027, 1, 1, 0, 0, 0, 0, fusoUF("BA")), Ambiente: fiscal.Producao,
				Finalidade: 1, TipoOperacao: 1, Emitente: fiscal.Emitente{CRT: 3}, Itens: []fiscal.Item{item, item}}
			n.Itens[1].NCM = c.ncm
			param := NotaItem{Impostos: ImpostosItem{Parametros: &ParametrosTributarios{}}}
			s.preencherValorLiquido(ctx, &n, []NotaItem{param, param}, FiscalConfig{FiscalConfigDados: FiscalConfigDados{ContribuinteIS: &c.contribuinte}})
			if c.omitir {
				verificarOmissaoValorLiquido(t, n)
			} else if n.Totais.ProdutosLiquidos != "63.60" {
				t.Fatalf("total líquido = %q, esperado 63.60", n.Totais.ProdutosLiquidos)
			}
		})
	}
}

func verificarOmissaoValorLiquido(t *testing.T, n fiscal.Nota) {
	t.Helper()
	if n.Totais.ProdutosLiquidos != "" {
		t.Fatalf("total líquido parcial: %q", n.Totais.ProdutosLiquidos)
	}
	for i, item := range n.Itens {
		if item.ValorUnitarioLiquido != "" || item.ValorTotalLiquido != "" {
			t.Fatalf("item %d tem valor líquido apesar de a nota ser inelegível", i+1)
		}
	}
}
