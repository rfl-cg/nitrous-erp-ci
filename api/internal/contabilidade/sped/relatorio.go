package sped

import (
	"fmt"
	"slices"
	"strings"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/fiscal"
)

// Relatórios de conferência (CT-08): entradas e saídas por CFOP e CST. Só leem os documentos que o arquivo usaria (autorizados), então
// o contador compara com o que o PVA mostra. Sem banco: testável direto.

// LinhaCFOP agrupa os itens por operação, CFOP e CST do ICMS.
type LinhaCFOP struct {
	Operacao   string          `json:"operacao" enum:"entrada,saida"`
	CFOP       string          `json:"cfop"`
	CST        string          `json:"cst" doc:"CST do ICMS (origem + situação)"`
	Devolucao  bool            `json:"devolucao" doc:"CFOP de devolução: reduz o sentido contrário ao do documento nos totais líquidos"`
	Documentos int             `json:"documentos"`
	Itens      int             `json:"itens"`
	ValorItens decimal.Decimal `json:"valor_itens"`
	BaseICMS   decimal.Decimal `json:"base_icms"`
	ICMS       decimal.Decimal `json:"icms"`
	BaseST     decimal.Decimal `json:"base_st"`
	ST         decimal.Decimal `json:"st"`
	IPI        decimal.Decimal `json:"ipi"`
}

// LinhaCSTPisCofins agrupa os itens por operação e pelos CST de PIS e de Cofins.
type LinhaCSTPisCofins struct {
	Operacao   string          `json:"operacao" enum:"entrada,saida"`
	CSTPIS     string          `json:"cst_pis" doc:"Vazio = item sem CST"`
	CSTCofins  string          `json:"cst_cofins"`
	Itens      int             `json:"itens"`
	BasePIS    decimal.Decimal `json:"base_pis"`
	PIS        decimal.Decimal `json:"pis"`
	BaseCofins decimal.Decimal `json:"base_cofins"`
	Cofins     decimal.Decimal `json:"cofins"`
}

// cfopsDevolucao são os CFOP de devolução da tabela oficial (Ajuste SINIEF 07/01, anexo): devolução de venda nas entradas (1/2) e de compra nas
// saídas (5/6), finais 201 a 204, 208 a 210, 410 a 413, 553 e 556, mais 1660 a 1662 e 2660 a 2662 (devolução de venda de combustível com ST). As devoluções de importação e exportação (3xxx e 7xxx, como 3201, 3202, 3211, 7201, 7202, 7210) não estão aqui: sem fonte oficial conferida, ficam adiadas (docs/LOTE-30.md). Retornos
// (x414, x415, x918, x919) e 1503/1504 (remessa para formação de lote) não são devolução.
var cfopsDevolucao = func() map[string]bool {
	m := map[string]bool{"1660": true, "1661": true, "1662": true, "2660": true, "2661": true, "2662": true}
	for _, p := range "1256" {
		for _, f := range []string{"201", "202", "203", "204", "208", "209", "210", "410", "411", "412", "413", "553", "556"} {
			m[string(p)+f] = true
		}
	}
	return m
}()

// CFOPDevolucao diz se o CFOP é de devolução.
func CFOPDevolucao(c string) bool { return cfopsDevolucao[c] }

func nomeOper(o string) string {
	if o == "0" {
		return "entrada"
	}
	return "saida"
}

// RelatorioCFOP soma os itens dos documentos regulares (cancelados e denegados não entram).
func RelatorioCFOP(docs []Documento) ([]LinhaCFOP, []LinhaCSTPisCofins) {
	type kc struct{ op, cfop, cst string }
	type kp struct{ op, pis, cof string }
	mc, mp := map[kc]*LinhaCFOP{}, map[kp]*LinhaCSTPisCofins{}
	vistos := map[kc]map[string]bool{}
	for di, d := range docs {
		if d.semMovimento() {
			continue
		}
		for _, it := range d.Itens {
			k := kc{nomeOper(d.Oper), it.CFOP, it.CST}
			l := mc[k]
			if l == nil {
				l = &LinhaCFOP{Operacao: k.op, CFOP: k.cfop, CST: k.cst, Devolucao: CFOPDevolucao(k.cfop)}
				mc[k] = l
				vistos[k] = map[string]bool{}
			}
			if id := fmt.Sprint(di); !vistos[k][id] {
				vistos[k][id] = true
				l.Documentos++
			}
			l.Itens++
			l.ValorItens = l.ValorItens.Add(it.VlItem).Sub(it.VlDesc)
			l.BaseICMS, l.ICMS = l.BaseICMS.Add(it.BC), l.ICMS.Add(it.Vl)
			l.BaseST, l.ST, l.IPI = l.BaseST.Add(it.BCST), l.ST.Add(it.VlST), l.IPI.Add(it.VlIPI)
			p := kp{k.op, it.CSTPIS, it.CSTCofins}
			m := mp[p]
			if m == nil {
				m = &LinhaCSTPisCofins{Operacao: p.op, CSTPIS: p.pis, CSTCofins: p.cof}
				mp[p] = m
			}
			m.Itens++
			m.BasePIS, m.PIS = m.BasePIS.Add(it.BCPIS), m.PIS.Add(it.VlPIS)
			m.BaseCofins, m.Cofins = m.BaseCofins.Add(it.BCCofins), m.Cofins.Add(it.VlCofins)
		}
	}
	a := make([]LinhaCFOP, 0, len(mc))
	for _, l := range mc {
		a = append(a, *l)
	}
	slices.SortFunc(a, func(x, y LinhaCFOP) int {
		return strings.Compare(x.Operacao+x.CFOP+x.CST, y.Operacao+y.CFOP+y.CST)
	})
	b := make([]LinhaCSTPisCofins, 0, len(mp))
	for _, l := range mp {
		b = append(b, *l)
	}
	slices.SortFunc(b, func(x, y LinhaCSTPisCofins) int {
		return strings.Compare(x.Operacao+x.CSTPIS+x.CSTCofins, y.Operacao+y.CSTPIS+y.CSTCofins)
	})
	return a, b
}

// TotaisICMS confere a apuração com os documentos: o ICMS dos cabeçalhos (C100) contra o dos itens (C170/C190), por operação.
type TotaisICMS struct {
	SaidasCabecalho, SaidasItens     decimal.Decimal
	EntradasCabecalho, EntradasItens decimal.Decimal
	STSaidas, STEntradas             decimal.Decimal
}

func SomarICMS(docs []Documento) TotaisICMS {
	var t TotaisICMS
	for _, d := range docs {
		if d.semMovimento() {
			continue
		}
		var itens, st decimal.Decimal
		for _, it := range d.Itens {
			itens, st = itens.Add(it.Vl), st.Add(it.VlST)
		}
		if d.Oper == "1" {
			t.SaidasCabecalho, t.SaidasItens, t.STSaidas = t.SaidasCabecalho.Add(d.ICMS), t.SaidasItens.Add(itens), t.STSaidas.Add(st)
		} else {
			t.EntradasCabecalho, t.EntradasItens, t.STEntradas = t.EntradasCabecalho.Add(d.ICMS), t.EntradasItens.Add(itens), t.STEntradas.Add(st)
		}
	}
	return t
}

var cstICMSValidos = map[string]bool{"00": true, "10": true, "20": true, "30": true, "40": true, "41": true, "50": true, "51": true, "60": true, "70": true, "90": true}

// Divergencias são as checagens extras do relatório de conferência (não bloqueiam o arquivo): CST fora da tabela do regime normal e
// itens de saída sem CST de PIS/Cofins.
func Divergencias(in Entrada) []PendenciaSPED {
	var out []PendenciaSPED
	for _, d := range in.Docs {
		if d.semMovimento() {
			continue
		}
		ref := fmt.Sprintf("NF %s/%s", d.Ser, d.Num)
		for _, it := range d.Itens {
			if len(it.CST) == 3 && !cstICMSValidos[it.CST[1:]] {
				out = append(out, PendenciaSPED{Gravidade: Aviso, Codigo: "cst_invalido_crt", Referencia: fmt.Sprintf("%s item %d", ref, it.Num),
					Texto: fmt.Sprintf("CST %s do ICMS fora da tabela do regime normal (Lucro Real e Presumido não usam CSOSN): confira o cadastro fiscal do item.", it.CST)})
			}
			if d.Oper == "1" && it.CSTPIS == "" && !fiscal.PISCOFINSExtinto(d.DtDoc) {
				out = append(out, PendenciaSPED{Gravidade: Aviso, Codigo: "saida_sem_cst_pis", Referencia: fmt.Sprintf("%s item %d", ref, it.Num), Texto: "Item de saída sem CST de PIS/Cofins."})
			}
		}
	}
	return out
}
