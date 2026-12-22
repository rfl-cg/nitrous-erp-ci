package sped

// Decisão de crédito de PIS/Cofins na aquisição para revenda (CT-05).
//
// Fontes (pesquisa própria, 01/12/2026; sem contador):
//   - Leis 10.637/2002 e 10.833/2003, art. 3º: crédito sobre bens adquiridos para revenda, exceto os de que tratam os §§ 1º-A e seguintes
//     (produtos de incidência monofásica: sem crédito para o revendedor).
//   - Lei 10.147/2000 (medicamentos, perfumaria, higiene), Lei 10.485/2002 (veículos, máquinas, autopeças, pneus), Leis 9.718/1998,
//     11.116/2005 e 10.560/2002 (combustíveis e lubrificantes) e Lei 13.097/2015 (bebidas): incidência monofásica.
//   - Fornecedor do Simples Nacional: dá crédito ao comprador do Lucro Real à alíquota cheia sobre o custo de aquisição (Solução de
//     Consulta COSIT/8ª RF nº 8005/2020; art. 3º das Leis 10.637 e 10.833; ADI RFB nº 15/2007: o crédito não depende do que o
//     fornecedor recolhe).
//
// A tabela de NCM é uma lista PARCIAL por prefixo (as listas oficiais são longas e mudam): o que casa aqui nunca gera crédito;
// o que não casa ainda é barrado pela regra das alíquotas (fornecedor cobrando mais que a básica = incidência concentrada).
// Atualize `TabelaMonofasicaVersao` junto com a lista.

import (
	"strings"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
)

// TabelaMonofasicaVersao identifica a edição da lista de prefixos de NCM monofásicos.
const TabelaMonofasicaVersao = "2026-12-01"

type ncmMonofasico struct{ Prefixo, Fonte string }

var tabelaMonofasica = []ncmMonofasico{
	{"30021", "Lei 10.147/2000, art. 1º, I"}, {"30022", "Lei 10.147/2000, art. 1º, I"}, {"3003", "Lei 10.147/2000, art. 1º, I"}, {"3004", "Lei 10.147/2000, art. 1º, I"},
	{"300510", "Lei 10.147/2000, art. 1º, I"}, {"300630", "Lei 10.147/2000, art. 1º, I"}, {"300660", "Lei 10.147/2000, art. 1º, I"},
	{"3303", "Lei 10.147/2000, art. 1º, II"}, {"3304", "Lei 10.147/2000, art. 1º, II"}, {"3305", "Lei 10.147/2000, art. 1º, II"}, {"3306", "Lei 10.147/2000, art. 1º, II"},
	{"3307", "Lei 10.147/2000, art. 1º, II"}, {"34011190", "Lei 10.147/2000, art. 1º, II"}, {"34012010", "Lei 10.147/2000, art. 1º, II"}, {"96032100", "Lei 10.147/2000, art. 1º, II"},
	{"4011", "Lei 10.485/2002, art. 5º (pneus)"}, {"4013", "Lei 10.485/2002, art. 5º (câmaras de ar)"},
	{"8701", "Lei 10.485/2002, art. 1º"}, {"8702", "Lei 10.485/2002, art. 1º"}, {"8703", "Lei 10.485/2002, art. 1º"}, {"8704", "Lei 10.485/2002, art. 1º"},
	{"8705", "Lei 10.485/2002, art. 1º"}, {"8706", "Lei 10.485/2002, art. 1º"}, {"8711", "Lei 10.485/2002, art. 1º"}, {"8429", "Lei 10.485/2002, art. 1º"},
	{"8432", "Lei 10.485/2002, art. 1º"}, {"8433", "Lei 10.485/2002, art. 1º"}, {"8708", "Lei 10.485/2002, arts. 1º e 3º (autopeças)"},
	{"2710", "Leis 9.718/1998 (art. 4º), 10.560/2002 e 11.116/2005 (combustíveis e lubrificantes)"}, {"271112", "Lei 9.718/1998, art. 4º (GLP)"},
	{"271113", "Lei 9.718/1998, art. 4º (GLP)"}, {"271119", "Lei 9.718/1998, art. 4º (GLP)"}, {"2207", "Lei 9.718/1998, art. 5º (álcool)"},
	{"2201", "Lei 13.097/2015, arts. 14 a 17 (bebidas)"}, {"220210", "Lei 13.097/2015, arts. 14 a 17 (bebidas)"}, {"220291", "Lei 13.097/2015, arts. 14 a 17 (bebidas)"},
	{"2203", "Lei 13.097/2015, arts. 14 a 17 (bebidas)"}, {"21069010", "Lei 13.097/2015, arts. 14 a 17 (bebidas)"},
}

// NCMMonofasico diz se o NCM (8 dígitos) cai na lista parcial de produtos de incidência monofásica e devolve a fonte legal.
func NCMMonofasico(ncm string) (bool, string) {
	ncm = br.Digits(ncm)
	if ncm == "" {
		return false, ""
	}
	for _, t := range tabelaMonofasica {
		if strings.HasPrefix(ncm, t.Prefixo) {
			return true, t.Fonte
		}
	}
	return false, ""
}

// Motivos de não haver crédito na compra (`CreditoCompra`).
const (
	SemCreditoMonofasico    = "monofasico"
	SemCreditoAliquotaMaior = "aliquota_maior"
	SemCreditoCST           = "cst_fornecedor"
)

// CreditoCompra decide se a compra de mercadoria para revenda gera crédito (CST 50). `simples` é fornecedor CRT 1 ou 2 no XML.
//   - NCM monofásico: nunca.
//   - Fornecedor do Simples: gera crédito (CST do XML 49, 99, 01 ou 02, ou vazio), à alíquota básica sobre o custo.
//   - Demais: só com CST 01 ou 02 nos dois tributos e alíquotas do fornecedor menores ou iguais às básicas (acima delas é sinal de
//     incidência concentrada, monofásica ou substituição).
func CreditoCompra(ncm, cstPIS, cstCofins string, aliqPIS, aliqCofins decimal.Decimal, simples bool) (bool, string) {
	if mono, _ := NCMMonofasico(ncm); mono {
		return false, SemCreditoMonofasico
	}
	if simples {
		ok := func(c string) bool { return c == "" || c == "49" || c == "99" || c == "01" || c == "02" }
		if !ok(cstPIS) || !ok(cstCofins) {
			return false, SemCreditoCST
		}
		return true, ""
	}
	if !(cstPIS == "01" || cstPIS == "02") || !(cstCofins == "01" || cstCofins == "02") {
		return false, SemCreditoCST
	}
	if aliqPIS.GreaterThan(AliqPIS) || aliqCofins.GreaterThan(AliqCofins) {
		return false, SemCreditoAliquotaMaior
	}
	return true, ""
}
