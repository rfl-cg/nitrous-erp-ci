package sped

// Um mês com ICMS-ST e DIFAL/FCP do destino, montado só com os campos que já existiam na origin/main antes do SPED-55: o dourado
// testdata/efd_difal_st_desligada.golden.txt foi gerado rodando esta mesma entrada no código da origin/main (bb0a6b75c).

import (
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

func entradaDouradaDesligada() Entrada {
	d := func(s string) decimal.Decimal { return decimal.RequireFromString(s) }
	ini := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	item := func(cfop, cst string) ItemDoc {
		return ItemDoc{Num: 1, CodItem: "A1", Descr: "Arroz tipo 1 - ação", Unid: "UN", Qtd: d("1"), VlItem: d("100"), CST: cst, CFOP: cfop, BC: d("100"), Aliq: d("12"), Vl: d("12"),
			CSTPIS: "01", BCPIS: d("100"), AliqPIS: d("1.65"), VlPIS: d("1.65"), CSTCofins: "01", BCCofins: d("100"), AliqCofins: d("7.6"), VlCofins: d("7.60")}
	}
	comST := func(cfop string) ItemDoc {
		it := item(cfop, "010")
		it.BCST, it.AliqST, it.VlST = d("140"), d("18"), d("13.20")
		return it
	}
	comFCP := func(cfop string) ItemDoc {
		it := item(cfop, "000")
		it.VlFCPUFDest = d("2")
		return it
	}
	doc := func(oper, emit, part, num string, it ItemDoc) Documento {
		return Documento{Oper: oper, Emit: emit, CodPart: part, Mod: "55", Sit: "00", Ser: "1", Num: num, Chave: strings.Repeat(num[:1], 44), DtDoc: ini, DtES: ini,
			VlDoc: it.VlItem.Add(it.VlST), VlMerc: it.VlItem, IndFrt: "9", BCICMS: it.BC, ICMS: it.Vl, BCST: it.BCST, ST: it.VlST, PIS: it.VlPIS, Cofins: it.VlCofins, Itens: []ItemDoc{it}}
	}
	part := func(cod, mun string) Participante {
		return Participante{Cod: cod, Nome: "P " + cod, CNPJ: cod, IE: "1", CodMun: mun, End: "Rua 1", Num: "10", Bairro: "Centro"}
	}
	return Entrada{Ini: ini, Fim: ini.AddDate(0, 1, -1),
		Estab:         Estabelecimento{Nome: "Loja Teste", CNPJ: "11222333000181", UF: "BA", IE: "123456", CodMun: "2927408", CRT: 3, End: "Rua 2", Num: "1", Bairro: "Centro"},
		Contador:      Contador{Nome: "Contador", CPF: "11144477735", CRC: "BA-1"},
		Participantes: []Participante{part("11111111000191", "3550308"), part("22222222000191", "2611606"), part("33333333000191", "3550308")},
		Produtos:      []Produto{{Cod: "A1", Descr: "Arroz", Unid: "UN", NCM: "10063021"}},
		Docs: []Documento{
			doc("1", "0", "11111111000191", "10", comFCP("6108")), // venda a consumidor de SP, com FCP do destino
			doc("1", "0", "22222222000191", "20", comST("6403")),  // venda com ST para PE
			doc("0", "1", "33333333000191", "30", comST("2403")),  // compra com ST retida
			doc("1", "0", "33333333000191", "40", comST("6411")),  // devolução de compra com ST
			doc("0", "0", "11111111000191", "50", comFCP("2202")), // devolução de venda, entrada própria
			{Oper: "1", Emit: "0", Mod: "55", Sit: "02", Ser: "1", Num: "60", Chave: strings.Repeat("6", 44), IndFrt: "9"},
		},
		ICMS:         ParamsICMS{SaldoCredorAnterior: d("5"), CodReceita: "000", Vencimento: time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC), FECEP: d("3")},
		ItensDeSaida: true,
	}
}
