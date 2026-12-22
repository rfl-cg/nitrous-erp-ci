package sped

// EFD Contribuições (PIS/Pasep e Cofins), Lucro Real não cumulativo (CT-05).
//
// Leiaute: Guia Prático da EFD-Contribuições versão 1.34 (registros e campos), COD_VER «006» (leiaute 3.2.0, vigente desde
// 01/01/2020 e ainda o vigente em 2026; Tabela 3.1.1 do Anexo Único do ADE Cofis nº 34/2010 e alterações). Fontes: Portal do SPED
// (gov.br/sped, EFD-Contribuições › Documentos técnicos). NT EFD-Contribuições nº 11/2026 (descontinuidade): não há mudança de leiaute
// em 2026; a apuração regular de PIS/Cofins termina em 31/12/2026 (CBS a partir de 2027). NT nº 13/2026 (adequações da transição para
// a CBS; resumo: documentacao.senior.com.br, notícia de 09/11/2026): sem registros novos, só regras de validação e tabelas; a escrituração
// segue em 2027 para o controle dos saldos de crédito acumulados em 31/12/2026 (registros 1100/1500, LC 214/2025, art. 378), os créditos
// presumidos de CBS (arts. 380 e 381) e o regime de caixa (art. 408). Por isso o Nitrous BLOQUEIA a apuração de receita de PIS/Cofins em
// competência a partir de 01/2027 e mantém só o controle de saldos. Versões do PVA para o saldo (fim de nov/2026) e para a CBS (2ª quinzena
// de dez/2026) são esperadas: confirmar no Portal do SPED antes de janeiro. O Nitrous só GERA o arquivo.
//
// O arquivo é por pessoa jurídica (matriz), não por inscrição estadual: o registro 0000 leva o CNPJ da matriz e cada loja vira um 0140.
// A apuração (M100, M105, M200, M205, M210, M400, M410 e os espelhos de Cofins) e o controle de créditos (1100 e 1500) são montados aqui
// a partir dos blocos A, C e F, como o PVA faz em «Gerar Apurações»; o contador pode refazer a apuração no PVA e comparar.

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/token"
)

// VersaoLeiauteContrib devolve o COD_VER do registro 0000 da EFD Contribuições e o texto do guia, por vigência (docs/modulos/contabilidade.md §9).
func VersaoLeiauteContrib(ini time.Time) (cod string, guia string) {
	switch {
	case ini.Year() >= 2020:
		return "006", "Guia Prático EFD-Contribuições 1.34 (leiaute 006, versão 3.2.0)"
	case ini.Year() == 2019:
		return "005", "Guia Prático EFD-Contribuições (leiaute 005, versão 3.1.0)"
	}
	return "004", "Guia Prático EFD-Contribuições (leiaute 004, versão 3.0.0)"
}

// Alíquotas básicas do regime não cumulativo (Leis 10.637/2002 e 10.833/2003).
var (
	AliqPIS    = decimal.RequireFromString("1.65")
	AliqCofins = decimal.RequireFromString("7.60")
	cem        = decimal.NewFromInt(100)
)

// ContribEstab é um 0140 (uma loja com CNPJ).
type ContribEstab struct{ CNPJ, Nome, UF, IE, CodMun, IM string }

// ContribItem é um item de nota (C170, A170).
type ContribItem struct {
	Num                  int
	CodItem, Descr, Unid string
	Qtd, VlItem, VlDesc  decimal.Decimal
	CSTICMS, CFOP        string
	BCICMS, AliqICMS     decimal.Decimal
	VlICMS               decimal.Decimal
	CSTPIS               string
	BCPIS, AliqPIS       decimal.Decimal
	VlPIS                decimal.Decimal
	CSTCofins            string
	BCCofins, AliqCof    decimal.Decimal
	VlCofins             decimal.Decimal
}

// ContribDoc é o C100 (NF-e 55 ou NFC-e 65; entrada, devolução de venda ou saída).
type ContribDoc struct {
	CNPJ                                       string // estabelecimento (C010)
	Oper                                       string // 0 entrada, 1 saída
	Emit                                       string // 0 própria, 1 terceiros
	CodPart                                    string
	Mod                                        string
	Sit                                        string // 00 regular, 02 cancelada, 04 denegada
	Ser, Num, Chave                            string
	DtDoc, DtES                                time.Time
	VlDoc, VlDesc, VlMerc, VlFrt, VlSeg, VlOut decimal.Decimal
	IndFrt                                     string
	BCICMS, ICMS, BCST, ST, IPI, PIS, Cofins   decimal.Decimal
	Itens                                      []ContribItem
	Devolucao                                  bool // devolução de venda (crédito com NAT_BC_CRED 12)
}

// ContribServico é o A100 (NFS-e prestada) com um A170.
type ContribServico struct {
	CNPJ, CodPart, Sit, Ser, Num, Chave string
	DtDoc, DtExe                        time.Time
	VlDoc, VlDesc                       decimal.Decimal
	BCPIS, PIS, BCCofins, Cofins        decimal.Decimal
	Item                                ContribItem
}

// ContribF100 é uma operação de crédito (despesa com direito a crédito) do bloco F.
type ContribF100 struct {
	CNPJ, Oper, CodItem string
	Dt                  time.Time
	VlOper              decimal.Decimal
	CSTPIS              string
	BCPIS, AliqPIS      decimal.Decimal
	VlPIS               decimal.Decimal
	CSTCofins           string
	BCCofins, AliqCof   decimal.Decimal
	VlCofins            decimal.Decimal
	Nat, CodCta, Desc   string
}

// SaldoCredito é um saldo de crédito de um período anterior (1100/1500), levado de uma geração para a seguinte.
type SaldoCredito struct {
	Periodo    string          `json:"periodo" doc:"MMAAAA"`
	CodCred    string          `json:"cod_cred"`
	Apurado    decimal.Decimal `json:"apurado"`
	Disponivel decimal.Decimal `json:"disponivel"`
}

// ContribContas são os códigos contábeis (COD_CTA) que o contador informa enquanto o de-para do plano de contas (CT-06) não existe.
type ContribContas struct {
	Receita, Servicos, Compras, Despesa string
}

type ParamsContrib struct {
	CodRecPIS, CodRecCofins string            // código de receita da DCTF (6 dígitos) do PIS e da Cofins a recolher
	NatRec                  map[string]string // CST → NAT_REC das receitas não tributadas (M410)
	Contas                  ContribContas
	SaldosPIS, SaldosCofins []SaldoCredito
}

type EntradaContrib struct {
	Ini, Fim          time.Time
	Matriz            Estabelecimento // 0000
	Contador          Contador
	Estabs            []ContribEstab
	Participantes     []Participante
	Produtos          []Produto
	Docs              []ContribDoc
	Servicos          []ContribServico
	F100              []ContribF100
	Params            ParamsContrib
	Retificadora      bool
	NumReciboAnterior string
}

// ApuTributo são os totais de PIS ou de Cofins, devolvidos para o resumo e para o saldo do mês seguinte.
type ApuTributo struct {
	Contribuicao      decimal.Decimal `json:"contribuicao"`
	Credito           decimal.Decimal `json:"credito"`
	CreditoDescontado decimal.Decimal `json:"credito_descontado"`
	CreditoAnterior   decimal.Decimal `json:"credito_anterior_descontado"`
	Recolher          decimal.Decimal `json:"recolher"`
	ReceitaNaoTrib    decimal.Decimal `json:"receita_nao_tributada"`
	Saldos            []SaldoCredito  `json:"saldos"`
}

type ApuracaoContrib struct{ PIS, Cofins ApuTributo }

type ResultadoContrib struct {
	Linhas   [][]string
	Conteudo []byte
	SHA256   string
	Contagem map[string]int `json:"-"`
	Apuracao ApuracaoContrib
}

// ---------- tabelas do leiaute ----------

// natBCCredDeCFOP devolve a natureza da base de cálculo do crédito (Tabela 4.3.7) para o CFOP de entrada, a mesma que o PVA deduz
// da «Tabela CFOP – Operações Geradoras de Crédito» do Portal do SPED. Vazio = CFOP que não gera crédito conhecido.
func natBCCredDeCFOP(cfop string) string {
	switch cfop {
	case "1102", "1113", "1117", "1118", "1121", "1403", "1652", "2102", "2113", "2117", "2118", "2121", "2403", "2652", "3102":
		return "01" // aquisição de bens para revenda
	case "1101", "1111", "1116", "1120", "1122", "1401", "1651", "2101", "2111", "2116", "2120", "2122", "2401", "2651", "3101":
		return "02" // bens utilizados como insumo
	case "1201", "1202", "1203", "1204", "1410", "1411", "2201", "2202", "2203", "2204", "2410", "2411":
		return "12" // devolução de vendas sujeitas à incidência não cumulativa
	}
	return ""
}

// NatBCCred é exportada para a coleta e os testes.
func NatBCCred(cfop string) string { return natBCCredDeCFOP(cfop) }

// codCredDeCST: tipo de crédito (Tabela 4.3.6) para o CST de crédito, método de apropriação direta. CST 50 → receita tributada no mercado
// interno, alíquota básica; 51 → não tributada; 52 → exportação. Os CST de crédito comum (53 a 56, 63 a 66) pedem rateio e os presumidos
// (60 a 62) outros códigos: ficam fora (a validação bloqueia).
func codCredDeCST(cst string) string {
	switch cst {
	case "50":
		return "101"
	case "51":
		return "201"
	case "52":
		return "301"
	}
	return ""
}

func ehCredito(cst string) bool { return len(cst) == 2 && cst >= "50" && cst <= "66" }

func ehNaoTributada(cst string) bool {
	switch cst {
	case "04", "06", "07", "08", "09":
		return true
	}
	return false
}

// ---------- formatação ----------

func Aliq4(d decimal.Decimal) string { return br.VirgulaDe(d, 4) }

func Qtd5(d decimal.Decimal) string { return br.VirgulaDe(d, 5) }

func opcVal(d decimal.Decimal) string {
	if d.IsZero() {
		return ""
	}
	return Val(d)
}

func serie3(s string, mod string) string {
	s = strings.TrimSpace(s)
	if mod == "55" || mod == "65" {
		if s == "" {
			return "000"
		}
		for len(s) < 3 {
			s = "0" + s
		}
	}
	return s
}

// ---------- geração ----------

// linhaApu é uma linha de débito ou crédito vinda dos blocos A, C ou F, na mesma forma para PIS e Cofins.
type linhaApu struct {
	cst                  string
	rec, bc, aliq, valor decimal.Decimal
	nat                  string // NAT_BC_CRED (créditos)
	cfop                 string
}

// GerarContrib monta o arquivo. A validação (ValidarContrib) é de quem chama; aqui só se monta.
func GerarContrib(in EntradaContrib) ResultadoContrib {
	a := NovoContrib()
	cod, _ := VersaoLeiauteContrib(in.Ini)
	tipo := "0"
	if in.Retificadora {
		tipo = "1"
	}
	m := in.Matriz
	a.Reg("0000", cod, tipo, "", in.NumReciboAnterior, Data(in.Ini), Data(in.Fim), m.Nome, m.CNPJ, m.UF, m.CodMun, m.Suframa, "00", "2")
	a.Reg("0001", "0")
	escreverContador(a, in.Contador)
	// 0110: COD_INC_TRIB 1 (não cumulativo), IND_APRO_CRED 1 (apropriação direta), COD_TIPO_CONT 1 (alíquota básica), IND_REG_CUM vazio
	a.Reg("0110", "1", "1", "1", "")
	estabs := slices.Clone(in.Estabs)
	slices.SortFunc(estabs, func(x, y ContribEstab) int { return strings.Compare(x.CNPJ, y.CNPJ) })
	for _, e := range estabs {
		a.Reg("0140", e.CNPJ, e.Nome, e.CNPJ, e.UF, e.IE, e.CodMun, e.IM, "")
	}
	escreverParticipantes(a, in.Participantes)
	var unids []string
	for _, p := range in.Produtos {
		unids = append(unids, p.Unid)
	}
	for _, d := range in.Docs {
		for _, it := range d.Itens {
			unids = append(unids, it.Unid)
		}
	}
	escreverUnidades(a, unids...)
	escreverProdutos(a, in.Produtos, false)
	// 0500: as contas contábeis que o contador informou (COD_CTA é obrigatório desde nov/2017 para quem tem ECD)
	contas := map[string]string{}
	var ordemContas []string
	addConta := func(cod, nome, nat string) {
		if cod == "" {
			return
		}
		if _, ok := contas[cod]; !ok {
			contas[cod] = nome
			ordemContas = append(ordemContas, cod)
			a.Reg("0500", Data(in.Ini), nat, "A", "1", cod, nome, "", "")
		}
	}
	cc := in.Params.Contas
	addConta(cc.Receita, "Receita de vendas", "04")
	addConta(cc.Servicos, "Receita de serviços", "04")
	addConta(cc.Compras, "Compras de mercadorias para revenda", "04")
	addConta(cc.Despesa, "Despesas com direito a crédito", "04")

	// ---- Bloco A: serviços prestados ----
	linhasPIS, linhasCof := []linhaApu{}, []linhaApu{}
	porEstab := func(cnpj string) []ContribServico {
		var o []ContribServico
		for _, s := range in.Servicos {
			if s.CNPJ == cnpj {
				o = append(o, s)
			}
		}
		return o
	}
	if len(in.Servicos) == 0 {
		a.Reg("A001", "1")
	} else {
		a.Reg("A001", "0")
		for _, e := range estabs {
			servs := porEstab(e.CNPJ)
			if len(servs) == 0 {
				continue
			}
			a.Reg("A010", e.CNPJ)
			for _, s := range servs {
				cancelado := s.Sit != "00"
				if cancelado {
					a.Reg("A100", "1", "0", "", s.Sit, s.Ser, "", s.Num, s.Chave, "", "", "", "", "", "", "", "", "", "", "", "")
					continue
				}
				exe := s.DtExe
				if exe.IsZero() {
					exe = s.DtDoc
				}
				a.Reg("A100", "1", "0", s.CodPart, s.Sit, s.Ser, "", s.Num, s.Chave, Data(s.DtDoc), Data(exe), Val(s.VlDoc), "9", Val(s.VlDesc), Val(s.BCPIS), Val(s.PIS), Val(s.BCCofins), Val(s.Cofins), "", "", "")
				it := s.Item
				a.Reg("A170", fmt.Sprint(max(it.Num, 1)), it.CodItem, it.Descr, Val(it.VlItem), Val(it.VlDesc), "", "", it.CSTPIS, Val(it.BCPIS), Aliq4(it.AliqPIS), Val(it.VlPIS),
					it.CSTCofins, Val(it.BCCofins), Aliq4(it.AliqCof), Val(it.VlCofins), cc.Servicos, "")
				linhasPIS = append(linhasPIS, linhaApu{cst: it.CSTPIS, rec: it.VlItem, bc: it.BCPIS, aliq: it.AliqPIS, valor: it.VlPIS})
				linhasCof = append(linhasCof, linhaApu{cst: it.CSTCofins, rec: it.VlItem, bc: it.BCCofins, aliq: it.AliqCof, valor: it.VlCofins})
			}
		}
	}

	// ---- Bloco C: NF-e e NFC-e ----
	if len(in.Docs) == 0 {
		a.Reg("C001", "1")
	} else {
		a.Reg("C001", "0")
		for _, e := range estabs {
			var docs []ContribDoc
			for _, d := range in.Docs {
				if d.CNPJ == e.CNPJ {
					docs = append(docs, d)
				}
			}
			if len(docs) == 0 {
				continue
			}
			a.Reg("C010", e.CNPJ, "2")
			for _, d := range docs {
				ser := serie3(d.Ser, d.Mod)
				if d.Sit != "00" {
					a.Reg("C100", d.Oper, d.Emit, "", d.Mod, d.Sit, ser, d.Num, d.Chave, "", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "")
					continue
				}
				dtes := d.DtES
				if dtes.IsZero() {
					dtes = d.DtDoc
				}
				if d.Mod == "65" {
					// NFC-e: só C100 e C175, sem participante, ST, IPI, PIS e Cofins no cabeçalho
					a.Reg("C100", d.Oper, d.Emit, "", d.Mod, d.Sit, ser, d.Num, d.Chave, Data(d.DtDoc), Data(dtes), Val(d.VlDoc), "9", Val(d.VlDesc), "", Val(d.VlMerc),
						d.IndFrt, Val(d.VlFrt), Val(d.VlSeg), Val(d.VlOut), Val(d.BCICMS), Val(d.ICMS), "", "", "", "", "", "", "")
					type kc struct{ cfop, cst, cstc, aliq, aliqc string }
					type tot struct{ opr, desc, bc, vl, bcc, vlc decimal.Decimal }
					somas := map[kc]*tot{}
					var ordem []kc
					for _, it := range d.Itens {
						k := kc{it.CFOP, it.CSTPIS, it.CSTCofins, Aliq4(it.AliqPIS), Aliq4(it.AliqCof)}
						g := somas[k]
						if g == nil {
							g = &tot{}
							somas[k] = g
							ordem = append(ordem, k)
						}
						g.opr, g.desc = g.opr.Add(it.VlItem), g.desc.Add(it.VlDesc)
						g.bc, g.vl, g.bcc, g.vlc = g.bc.Add(it.BCPIS), g.vl.Add(it.VlPIS), g.bcc.Add(it.BCCofins), g.vlc.Add(it.VlCofins)
					}
					slices.SortFunc(ordem, func(x, y kc) int {
						return strings.Compare(x.cfop+x.cst+x.cstc+x.aliq+x.aliqc, y.cfop+y.cst+y.cstc+y.aliq+y.aliqc)
					})
					for _, k := range ordem {
						g := somas[k]
						a.Reg("C175", k.cfop, Val(g.opr), opcVal(g.desc), k.cst, Val(g.bc), k.aliq, "", "", Val(g.vl), k.cstc, Val(g.bcc), k.aliqc, "", "", Val(g.vlc), cc.Receita, "")
						rec := g.opr
						linhasPIS = append(linhasPIS, linhaApu{cst: k.cst, rec: rec, bc: g.bc, aliq: num.DecOuZero(k.aliq), valor: g.vl})
						linhasCof = append(linhasCof, linhaApu{cst: k.cstc, rec: rec, bc: g.bcc, aliq: num.DecOuZero(k.aliqc), valor: g.vlc})
					}
					continue
				}
				a.Reg("C100", d.Oper, d.Emit, d.CodPart, d.Mod, d.Sit, ser, d.Num, d.Chave, Data(d.DtDoc), Data(dtes), Val(d.VlDoc), "9", Val(d.VlDesc), "", Val(d.VlMerc),
					d.IndFrt, Val(d.VlFrt), Val(d.VlSeg), Val(d.VlOut), Val(d.BCICMS), Val(d.ICMS), Val(d.BCST), Val(d.ST), Val(d.IPI), Val(d.PIS), Val(d.Cofins), "", "")
				for i, it := range d.Itens {
					n := it.Num
					if n == 0 {
						n = i + 1
					}
					conta := cc.Receita
					if d.Oper == "0" {
						conta = cc.Compras
					}
					a.Reg("C170", fmt.Sprint(n), it.CodItem, it.Descr, Qtd5(it.Qtd), it.Unid, Val(it.VlItem), opcVal(it.VlDesc), "", it.CSTICMS, it.CFOP, "",
						opcVal(it.BCICMS), opcAliq2(it.AliqICMS), opcVal(it.VlICMS), "", "", "", "", "", "", "", "", "",
						it.CSTPIS, opcVal(it.BCPIS), opcAliq4(it.AliqPIS), "", "", opcVal(it.VlPIS),
						it.CSTCofins, opcVal(it.BCCofins), opcAliq4(it.AliqCof), "", "", opcVal(it.VlCofins), conta)
					l := linhaApu{rec: it.VlItem, cfop: it.CFOP}
					lp, lc := l, l
					lp.cst, lp.bc, lp.aliq, lp.valor = it.CSTPIS, it.BCPIS, it.AliqPIS, it.VlPIS
					lc.cst, lc.bc, lc.aliq, lc.valor = it.CSTCofins, it.BCCofins, it.AliqCof, it.VlCofins
					if d.Oper == "0" {
						lp.nat, lc.nat = natBCCredDeCFOP(it.CFOP), natBCCredDeCFOP(it.CFOP)
						lp.rec, lc.rec = decimal.Zero, decimal.Zero
					}
					if d.Oper == "1" || ehCredito(it.CSTPIS) {
						linhasPIS = append(linhasPIS, lp)
					}
					if d.Oper == "1" || ehCredito(it.CSTCofins) {
						linhasCof = append(linhasCof, lc)
					}
				}
			}
		}
	}

	// ---- Bloco D (transportes): sem movimento ----
	a.Reg("D001", "1")

	// ---- Bloco F: demais operações ----
	if len(in.F100) == 0 {
		a.Reg("F001", "1")
	} else {
		a.Reg("F001", "0")
		for _, e := range estabs {
			var ops []ContribF100
			for _, f := range in.F100 {
				if f.CNPJ == e.CNPJ {
					ops = append(ops, f)
				}
			}
			if len(ops) == 0 {
				continue
			}
			a.Reg("F010", e.CNPJ)
			for _, f := range ops {
				a.Reg("F100", f.Oper, "", f.CodItem, Data(f.Dt), Val(f.VlOper), f.CSTPIS, Val(f.BCPIS), Aliq4(f.AliqPIS), Val(f.VlPIS), f.CSTCofins, Val(f.BCCofins), Aliq4(f.AliqCof), Val(f.VlCofins),
					f.Nat, "0", f.CodCta, "", f.Desc)
				lp := linhaApu{cst: f.CSTPIS, rec: f.VlOper, bc: f.BCPIS, aliq: f.AliqPIS, valor: f.VlPIS, nat: f.Nat}
				lc := linhaApu{cst: f.CSTCofins, rec: f.VlOper, bc: f.BCCofins, aliq: f.AliqCof, valor: f.VlCofins, nat: f.Nat}
				if f.Oper == "0" {
					lp.rec, lc.rec = decimal.Zero, decimal.Zero
				}
				linhasPIS = append(linhasPIS, lp)
				linhasCof = append(linhasCof, lc)
			}
		}
	}
	a.Reg("I001", "1")

	// ---- Bloco M: apuração; bloco 1: controle de créditos ----
	a.Reg("M001", "0")
	var ap ApuracaoContrib
	var bloco1 [][]string
	ap.PIS, bloco1 = apurarTributo(a, "PIS", linhasPIS, in, in.Params.SaldosPIS, in.Params.CodRecPIS)
	pis1 := bloco1
	var cof1 [][]string
	ap.Cofins, cof1 = apurarTributo(a, "COFINS", linhasCof, in, in.Params.SaldosCofins, in.Params.CodRecCofins)
	a.Reg("P001", "1")
	if len(pis1)+len(cof1) == 0 {
		a.Reg("1001", "1")
	} else {
		a.Reg("1001", "0")
		for _, l := range pis1 {
			a.Reg(l...)
		}
		for _, l := range cof1 {
			a.Reg(l...)
		}
	}
	linhas := a.Fechar()
	cont := map[string]int{}
	for _, l := range linhas {
		cont[l[0]]++
	}
	b := Bytes(linhas)
	return ResultadoContrib{Linhas: linhas, Conteudo: b, SHA256: token.HashHexDe(b), Contagem: cont, Apuracao: ap}
}

func opcAliq2(d decimal.Decimal) string {
	if d.IsZero() {
		return ""
	}
	return Aliq(d)
}

func opcAliq4(d decimal.Decimal) string {
	if d.IsZero() {
		return ""
	}
	return Aliq4(d)
}

// apurarTributo escreve o bloco M de um tributo (PIS: M1xx/M2xx e M4xx; Cofins: M5xx/M6xx e M8xx) e devolve a apuração e as linhas do bloco 1.
type chaveBase struct{ cod, nat, cst string }

func apurarTributo(a *Arquivo, nome string, linhas []linhaApu, in EntradaContrib, saldos []SaldoCredito, codRec string) (ApuTributo, [][]string) {
	pis := nome == "PIS"
	reg := func(pisReg, cofReg string) string {
		if pis {
			return pisReg
		}
		return cofReg
	}
	var ap ApuTributo
	// débito: CST 01 em M210/M610; não tributadas em M400/M410
	type chaveDeb struct{ aliq string }
	deb := map[chaveDeb]*[3]decimal.Decimal{} // receita, base, valor
	var ordemDeb []chaveDeb
	naoTrib := map[string]decimal.Decimal{}
	// crédito: por tipo, e dentro dele por (nat, cst)
	type chaveCred struct{ cod string }
	cred := map[chaveCred]*[3]decimal.Decimal{} // base, valor, (reserva)
	aliqCred := map[chaveCred]map[string]bool{}
	var ordemCred []chaveCred
	bases := map[chaveBase]decimal.Decimal{}
	var ordemBases []chaveBase
	for _, l := range linhas {
		switch {
		case l.cst == "01":
			k := chaveDeb{Aliq4(l.aliq)}
			g := deb[k]
			if g == nil {
				g = &[3]decimal.Decimal{}
				deb[k] = g
				ordemDeb = append(ordemDeb, k)
			}
			g[0], g[1], g[2] = g[0].Add(l.rec), g[1].Add(l.bc), g[2].Add(l.valor)
		case ehNaoTributada(l.cst):
			naoTrib[l.cst] = naoTrib[l.cst].Add(l.rec)
		case ehCredito(l.cst):
			cod := codCredDeCST(l.cst)
			if cod == "" {
				continue
			}
			k := chaveCred{cod}
			g := cred[k]
			if g == nil {
				g = &[3]decimal.Decimal{}
				cred[k] = g
				aliqCred[k] = map[string]bool{}
				ordemCred = append(ordemCred, k)
			}
			g[0], g[1] = g[0].Add(l.bc), g[1].Add(l.valor)
			aliqCred[k][Aliq4(l.aliq)] = true
			nat := l.nat
			if nat == "" {
				nat = "13"
			}
			kb := chaveBase{cod, nat, l.cst}
			if _, ok := bases[kb]; !ok {
				ordemBases = append(ordemBases, kb)
			}
			bases[kb] = bases[kb].Add(l.bc)
		}
	}
	slices.SortFunc(ordemDeb, func(x, y chaveDeb) int { return strings.Compare(x.aliq, y.aliq) })
	slices.SortFunc(ordemCred, func(x, y chaveCred) int { return strings.Compare(x.cod, y.cod) })
	slices.SortFunc(ordemBases, func(x, y chaveBase) int { return strings.Compare(x.cod+x.nat+x.cst, y.cod+y.nat+y.cst) })

	// ---- débitos (os registros M2xx saem depois, pelos totais) ----
	var contrib decimal.Decimal
	var m210s [][]string
	for _, k := range ordemDeb {
		g := deb[k]
		contrib = contrib.Add(g[2])
		m210s = append(m210s, []string{reg("M210", "M610"), "01", Val(g[0]), Val(g[1]), "", "", Val(g[1]), k.aliq, "", "", Val(g[2]), "0,00", "0,00", "", "", Val(g[2])})
	}
	ap.Contribuicao = contrib

	// ---- créditos do período: M100/M105 ----
	var m100s [][]string
	var totalCred decimal.Decimal
	type credLinha struct {
		cod        string
		idx        int
		valor      decimal.Decimal
		descontado decimal.Decimal
	}
	var cl []credLinha
	for _, k := range ordemCred {
		g := cred[k]
		valor := g[1]
		totalCred = totalCred.Add(valor)
		aliq := ""
		if len(aliqCred[k]) == 1 {
			for q := range aliqCred[k] {
				aliq = q
			}
		}
		m100s = append(m100s, []string{reg("M100", "M500"), k.cod, "0", Val(g[0]), aliq, "", "", Val(valor), "0,00", "0,00", "0,00", Val(valor), "0", "", ""})
		cl = append(cl, credLinha{cod: k.cod, idx: len(m100s) - 1, valor: valor})
	}
	ap.Credito = totalCred
	// desconto no próprio período (primeiro) e depois com os saldos anteriores
	restante := contrib
	for i := range cl {
		d := cl[i].valor
		if d.GreaterThan(restante) {
			d = restante
		}
		cl[i].descontado = d
		restante = restante.Sub(d)
	}
	for _, c := range cl {
		l := m100s[c.idx]
		if c.descontado.Equal(c.valor) {
			l[12] = "0"
		} else {
			l[12] = "1"
		}
		l[13] = Val(c.descontado)
		l[14] = Val(c.valor.Sub(c.descontado))
	}
	ap.CreditoDescontado = totalCred.Sub(sumSaldo(cl, func(c credLinha) decimal.Decimal { return c.valor.Sub(c.descontado) }))

	// ---- saldos anteriores (1100/1500) ----
	var bloco1 [][]string
	var descAnt decimal.Decimal
	nReg1 := reg("1100", "1500")
	antigos := slices.Clone(saldos)
	slices.SortFunc(antigos, func(x, y SaldoCredito) int {
		return strings.Compare(x.Periodo[2:]+x.Periodo[:2]+x.CodCred, y.Periodo[2:]+y.Periodo[:2]+y.CodCred)
	})
	for _, s := range antigos {
		d := s.Disponivel
		if d.GreaterThan(restante) {
			d = restante
		}
		restante = restante.Sub(d)
		descAnt = descAnt.Add(d)
		fim := s.Disponivel.Sub(d)
		usadoAntes := s.Apurado.Sub(s.Disponivel)
		bloco1 = append(bloco1, []string{nReg1, s.Periodo, "01", "", s.CodCred, Val(s.Apurado), "", Val(s.Apurado), Val(usadoAntes), "", "", Val(s.Disponivel), Val(d), "", "", "", "", Val(fim)})
		if fim.IsPositive() {
			ap.Saldos = append(ap.Saldos, SaldoCredito{s.Periodo, s.CodCred, s.Apurado, fim})
		}
	}
	ap.CreditoAnterior = descAnt
	// saldo do próprio período que sobrou
	per := in.Ini.Format("012006")
	for _, c := range cl {
		sobra := c.valor.Sub(c.descontado)
		if sobra.IsPositive() {
			// crédito do próprio período com sobra: o desconto já feito no M100 entra no campo 09 e o saldo disponível já o desconta (campo 12)
			bloco1 = append(bloco1, []string{nReg1, per, "01", "", c.cod, Val(c.valor), "", Val(c.valor), Val(c.descontado), "", "", Val(sobra), "0,00", "", "", "", "", Val(sobra)})
			ap.Saldos = append(ap.Saldos, SaldoCredito{per, c.cod, c.valor, sobra})
		}
	}

	// ---- M105/M505 ----
	// ordem do arquivo: M100 → M105 do mesmo tipo; M200 → M205 → M210; M400 → M410
	for i, l := range m100s {
		a.Reg(l...)
		for _, kb := range ordemBases {
			if kb.cod == cl[i].cod {
				v := bases[kb]
				desc := ""
				if kb.nat == "13" {
					desc = "Outras operações com direito a crédito"
				}
				a.Reg(reg("M105", "M505"), kb.nat, kb.cst, Val(v), "", Val(v), Val(v), "", "", desc)
			}
		}
	}
	devida := contrib.Sub(ap.CreditoDescontado).Sub(descAnt)
	ap.Recolher = devida
	a.Reg(reg("M200", "M600"), Val(contrib), Val(ap.CreditoDescontado), Val(descAnt), Val(devida), "0,00", "0,00", Val(devida), "0,00", "0,00", "0,00", "0,00", Val(devida))
	if devida.IsPositive() {
		a.Reg(reg("M205", "M605"), "08", codRec, Val(devida))
	}
	for _, l := range m210s {
		a.Reg(l...)
	}
	// receitas não tributadas
	var csts []string
	for c := range naoTrib {
		csts = append(csts, c)
	}
	slices.Sort(csts)
	for _, c := range csts {
		v := naoTrib[c]
		ap.ReceitaNaoTrib = ap.ReceitaNaoTrib.Add(v)
		a.Reg(reg("M400", "M800"), c, Val(v), in.Params.Contas.Receita, "")
		a.Reg(reg("M410", "M810"), in.Params.NatRec[c], Val(v), in.Params.Contas.Receita, "")
	}
	return ap, bloco1
}

func sumSaldo[T any](l []T, f func(T) decimal.Decimal) decimal.Decimal {
	var s decimal.Decimal
	for _, x := range l {
		s = s.Add(f(x))
	}
	return s
}
