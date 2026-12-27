package fiscal

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/shopspring/decimal"
	"nitrous/api/internal/platform/br"
)

// ErroValidacao lista TODAS as divergências aritméticas e de regra encontradas na nota, em pt-BR. A nota que recebe este
// erro nunca é assinada nem enviada à SEFAZ.
type ErroValidacao struct{ Divergencias []string }

func (e *ErroValidacao) Error() string {
	n := len(e.Divergencias)
	if n == 1 {
		return "A nota tem 1 divergência e não foi enviada à SEFAZ: " + e.Divergencias[0]
	}
	return fmt.Sprintf("A nota tem %d divergências e não foi enviada à SEFAZ: %s", n, strings.Join(e.Divergencias, " "))
}

// tolerância de arredondamento da SEFAZ para vProd = qCom × vUnCom, vICMS = vBC × pICMS etc. (R$ 0,01).
var tolerancia = decimal.New(1, -2)

type validador struct{ div []string }

func (v *validador) add(f string, a ...any) { v.div = append(v.div, fmt.Sprintf(f, a...)) }

// num lê um decimal do motor: vazio vale zero; texto que não é número vira divergência.
func (v *validador) num(onde, s string) decimal.Decimal {
	s = strings.TrimSpace(s)
	if s == "" {
		return decimal.Zero
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		v.add("%s: valor «%s» não é um número.", onde, s)
		return decimal.Zero
	}
	return d
}

func (v *validador) naoNegativo(onde, s string) decimal.Decimal {
	d := v.num(onde, s)
	if d.IsNegative() {
		v.add("%s: o valor não pode ser negativo (%s).", onde, d.StringFixed(2))
	}
	return d
}

// igual compara dois valores em reais (2 casas) exatamente: os totais da nota são somas de valores já arredondados.
func (v *validador) igual(campo string, informado, esperado decimal.Decimal) {
	if !informado.Round(2).Equal(esperado.Round(2)) {
		v.add("%s informado (%s) difere da soma dos itens (%s).", campo, informado.Round(2).StringFixed(2), esperado.Round(2).StringFixed(2))
	}
}

// aproximado confere valor = base × alíquota / 100 com a tolerância de R$ 0,01.
func (v *validador) aproximado(onde string, valor, base, aliquota decimal.Decimal) {
	esperado := base.Mul(aliquota).Div(decimal.NewFromInt(100))
	if valor.Sub(esperado).Abs().GreaterThan(tolerancia) {
		v.add("%s: o valor (%s) não confere com base × alíquota (base %s, alíquota %s%%, esperado %s).", onde, valor.StringFixed(2), base.StringFixed(2), aliquota.String(), esperado.Round(2).StringFixed(2))
	}
}

func (v *validador) tributoIBSCBS(onde string, base decimal.Decimal, trib IBSCBSTributo) (decimal.Decimal, decimal.Decimal) {
	valor := v.naoNegativo(onde+" (valor)", trib.Valor)
	diferido := v.naoNegativo(onde+" (vDif)", trib.VDif)
	aliquota := v.naoNegativo(onde+" (alíquota)", trib.Aliquota)
	if trib.PRedAliq != "" {
		aliquota = v.naoNegativo(onde+" (pAliqEfet)", trib.PAliqEfet)
	}
	v.aproximado(onde+" antes do diferimento", valor.Add(diferido), base, aliquota)
	if trib.PDif != "" {
		perc := v.naoNegativo(onde+" (pDif)", trib.PDif)
		bruto := base.Mul(aliquota).Shift(-2)
		v.aproximado(onde+" (vDif)", diferido, bruto, perc)
	}
	return valor, diferido
}

// icmsComBase diz se o grupo ICMS do CST/CSOSN carrega vBC e vICMS (e entra nos totais vBC e vICMS).
func icmsComBase(i ICMS) bool {
	switch i.CST {
	case "00", "10", "20", "51", "70", "90":
		return true
	}
	return i.CSOSN == "900"
}

// icmsComST diz se o grupo ICMS sai com vBCST e vICMSST (mesma regra de sefaz.icmsXML).
func icmsComST(i ICMS) bool {
	switch i.CST {
	case "10", "30", "70":
		return true
	case "90":
		return i.BaseST != "" && i.BaseST != "0.00"
	}
	switch i.CSOSN {
	case "201", "202", "203":
		return true
	case "900":
		return i.BaseST != "" && i.BaseST != "0.00"
	}
	return false
}

// ValidarNota confere a aritmética e as regras que o XSD não pega e que a SEFAZ rejeita (cStat 5xx/6xx), ANTES de assinar.
// Usa decimal (nunca float). Devolve *ErroValidacao com todas as divergências, ou nil.
//
// Confere: dados básicos e limites dos itens; vProd = qCom × vUnCom (±R$ 0,01); vICMS, vIPI, vPIS e vCOFINS contra base × alíquota
// (±R$ 0,01); cada total de ICMSTot contra a soma dos itens; a fórmula do vNF; IBSCBSTot contra os itens; pagamentos e troco; e
// as regras da NFC-e. As regras das NTs (rejeições 805, 750, 255 e 679/375) estão em validar_nt.go; o limite por UF da NFC-e sem destinatário usa o padrão da NT (R$ 10.000,00) até haver tabela oficial.
func ValidarNota(n Nota) error {
	v := &validador{}
	nfce := n.Modelo == 65

	if n.Modelo != 55 && n.Modelo != 65 {
		v.add("Modelo %d inválido: use 55 (NF-e) ou 65 (NFC-e).", n.Modelo)
	}
	if len(n.Itens) == 0 {
		v.add("A nota não tem itens.")
	}
	if len(n.Itens) > 990 {
		v.add("A nota tem %d itens; o máximo é 990.", len(n.Itens))
	}

	var prod, desc, frete, seg, outro, bc, icms, bcst, st, fcp, ipi, ipiDev, pis, cofins decimal.Decimal
	var ibsBase, ibsUF, ibsMun, ibsDifUF, ibsDifMun, cbs, cbsDif, impostoSeletivo, snIBS, snCBS decimal.Decimal
	temIBS, temIS, temSN := false, false, false
	var produtosLiquidos decimal.Decimal
	temLiquido := false
	for i, it := range n.Itens {
		p := fmt.Sprintf("Item %d", i+1)
		if it.Codigo == "" || utf8.RuneCountInString(it.Codigo) > 60 {
			v.add("%s: o código do produto deve ter de 1 a 60 caracteres.", p)
		}
		if l := utf8.RuneCountInString(strings.TrimSpace(it.Descricao)); l < 1 || l > 120 {
			v.add("%s: a descrição (xProd) deve ter de 1 a 120 caracteres (tem %d).", p, l)
		}
		if !br.DigitosExatos(it.NCM, 8) {
			v.add("%s: o NCM deve ter 8 dígitos.", p)
		}
		if !br.DigitosExatos(it.CFOP, 4) {
			v.add("%s: o CFOP deve ter 4 dígitos.", p)
		} else if d := n.Destino; d >= 1 && d <= 3 && it.CFOP != "5929" && it.CFOP != "6929" {
			// 5929/6929 (lançamento efetuado em decorrência de emissão de cupom fiscal) não acompanham idDest: ficam de fora.
			// O primeiro dígito do CFOP acompanha idDest: 1/5 interna, 2/6 interestadual, 3/7 exterior.
			if esperado := [][2]byte{{'1', '5'}, {'2', '6'}, {'3', '7'}}[d-1]; it.CFOP[0] != esperado[0] && it.CFOP[0] != esperado[1] {
				v.add("%s: o CFOP %s não é compatível com a operação (idDest %d).", p, it.CFOP, d)
			}
		}
		q := v.num(p+" (qCom)", it.Quantidade)
		vu := v.naoNegativo(p+" (vUnCom)", it.ValorUnitario)
		vp := v.naoNegativo(p+" (vProd)", it.ValorTotal)
		// NF-e complementar (finNFe 2) e de ajuste (finNFe 3) podem ter qCom e vProd zerados ou sem relação com vUnCom.
		if complementar := n.Finalidade == 2 || n.Finalidade == 3; !complementar {
			if !q.IsPositive() {
				v.add("%s: a quantidade deve ser maior que zero.", p)
			}
			// Tolerância R$ 0,01 + meio milionésimo por unidade: vUnCom tem até 10 casas, mas a SEFAZ confere vProd contra
			// qCom × vUnCom arredondado, e em quantidades grandes o arredondamento de vUnCom passa de 1 centavo.
			tol := tolerancia.Add(q.Abs().Mul(decimal.New(5, -7)))
			if esperado := q.Mul(vu); vp.Sub(esperado).Abs().GreaterThan(tol) {
				v.add("%s: vProd (%s) difere de quantidade × valor unitário (quantidade %s, valor unitário %s, esperado %s).", p, vp.StringFixed(2), q.String(), vu.String(), esperado.Round(2).StringFixed(2))
			}
		}
		if it.ValorUnitarioLiquido != "" || it.ValorTotalLiquido != "" {
			if it.ValorUnitarioLiquido == "" || it.ValorTotalLiquido == "" {
				v.add("%s: informe vUnComLiq e vProdLiq juntos.", p)
			}
			unitario := v.naoNegativo(p+" (vUnComLiq)", it.ValorUnitarioLiquido)
			liquido := v.naoNegativo(p+" (vProdLiq)", it.ValorTotalLiquido)
			if (n.Finalidade == 0 || n.Finalidade == 1) && it.ValorUnitarioLiquido != "" && it.ValorTotalLiquido != "" {
				esperado := q.Mul(unitario)
				if liquido.Sub(esperado).Abs().GreaterThan(tolerancia) {
					v.add("%s: rejeição 1279, vProdLiq (%s) difere de vUnComLiq × qCom (%s).", p, liquido.StringFixed(2), esperado.String())
				}
			}
			if it.ValorTotalLiquido != "" {
				temLiquido = true
				produtosLiquidos = produtosLiquidos.Add(liquido)
			}
		}
		prod = prod.Add(vp)
		frete = frete.Add(v.naoNegativo(p+" (vFrete)", it.Frete))
		seg = seg.Add(v.naoNegativo(p+" (vSeg)", it.Seguro))
		desc = desc.Add(v.naoNegativo(p+" (vDesc)", it.Desconto))
		outro = outro.Add(v.naoNegativo(p+" (vOutro)", it.OutrasDespesas))

		ic := it.ICMS
		if icmsComBase(ic) {
			b, vi := v.naoNegativo(p+" (vBC do ICMS)", ic.Base), v.naoNegativo(p+" (vICMS)", ic.Valor)
			bc, icms = bc.Add(b), icms.Add(vi)
			if ic.CST != "51" { // diferimento: vICMS = vICMSOp − vICMSDif, não base × alíquota
				v.aproximado(p+" (ICMS)", vi, b, v.num(p+" (pICMS)", ic.Aliquota))
			}
			fcp = fcp.Add(v.naoNegativo(p+" (vFCP)", ic.ValorFCP))
		}
		if icmsComST(ic) {
			bcst = bcst.Add(v.naoNegativo(p+" (vBCST)", ic.BaseST))
			st = st.Add(v.naoNegativo(p+" (vICMSST)", ic.ValorST))
		}
		if ip := it.IPI; ip != nil {
			switch ip.CST {
			case "00", "49", "50", "99":
				vi := v.naoNegativo(p+" (vIPI)", ip.Valor)
				ipi = ipi.Add(vi)
				v.aproximado(p+" (IPI)", vi, v.num(p+" (vBC do IPI)", ip.Base), v.num(p+" (pIPI)", ip.Aliquota))
			}
		}
		for _, c := range []struct {
			nome string
			c    Contribuicao
			soma *decimal.Decimal
		}{{"PIS", it.PIS, &pis}, {"COFINS", it.COFINS, &cofins}} {
			if c.c.CST == "04" || c.c.CST == "05" || c.c.CST == "06" || c.c.CST == "07" || c.c.CST == "08" || c.c.CST == "09" {
				continue // grupo NT: sem valores
			}
			vc := v.naoNegativo(p+" (v"+c.nome+")", c.c.Valor)
			*c.soma = c.soma.Add(vc)
			v.aproximado(p+" ("+c.nome+")", vc, v.num(p+" (vBC do "+c.nome+")", c.c.Base), v.num(p+" (p"+c.nome+")", c.c.Aliquota))
		}
		if it.DIFAL != nil && !nfce && n.Destino != 2 {
			v.add("%s: DIFAL só existe em operação interestadual (idDest 2).", p)
		}
		if ip := it.IPIDevolvido; ip != nil {
			ipiDev = ipiDev.Add(v.naoNegativo(p+" (vIPIDevol)", ip.Valor))
			percentual := v.num(p+" (pDevol)", ip.Percentual)
			if n.Modelo != 55 || n.Finalidade != 4 || !percentual.IsPositive() || percentual.GreaterThan(decimal.NewFromInt(100)) {
				v.add("%s: o IPI devolvido exige finalidade 4 e percentual de devolução maior que zero e até 100.", p)
			}
		}
		// NT 2025.002 v1.53, UB11-10 (p. 40), seguida ao pé da letra (decisão do Rafael, 26/11/2026):
		// vIS = vBCIS × (pIS / 100) + qTrib × (pISEspec / 100), com tolerância de 0,01. A alíquota específica é a
		// tag adRemIS do leiaute (UB07, p. 18, 3v2-4; a regra ainda a chama pISEspec) e também é dividida por 100.
		if is := it.IS; is != nil && is.Valor != "" {
			temIS = true
			valor := v.naoNegativo(p+" (vIS)", is.Valor)
			impostoSeletivo = impostoSeletivo.Add(valor)
			base := v.naoNegativo(p+" (vBCIS)", is.Base)
			aliquota := v.naoNegativo(p+" (pIS)", is.Aliquota)
			esperado := base.Mul(aliquota).Shift(-2)
			if is.AliquotaEspecifica != "" {
				adRem := v.naoNegativo(p+" (alíquota específica do IS)", is.AliquotaEspecifica)
				quantidade := v.naoNegativo(p+" (qTrib do IS)", is.QuantidadeTributavel)
				esperado = esperado.Add(adRem.Mul(quantidade).Shift(-2))
			}
			if valor.Sub(esperado).Abs().GreaterThan(tolerancia) {
				v.add("%s: vIS (%s) difere do cálculo do Imposto Seletivo (%s).", p, valor.StringFixed(2), esperado.StringFixed(2))
			}
		}
		if g := it.IBSCBS; g != nil && g.TribSN != nil {
			temSN = true
			sn := g.TribSN
			if sn.PIBSSN != "" {
				v.naoNegativo(p+" (pIBSSN)", sn.PIBSSN)
				snIBS = snIBS.Add(v.naoNegativo(p+" (vIBSSN)", sn.VIBSSN))
			} else if sn.VIBSSN != "" {
				v.add("%s: vIBSSN informado sem a alíquota pIBSSN.", p)
			}
			v.naoNegativo(p+" (pCBSSN)", sn.PCBSSN)
			snCBS = snCBS.Add(v.naoNegativo(p+" (vCBSSN)", sn.VCBSSN))
		}
		if g := it.IBSCBS; g != nil && g.Grupo != nil {
			temIBS = true
			gr := g.Grupo
			base := v.naoNegativo(p+" (vBC do IBS/CBS)", gr.Base)
			ibsBase = ibsBase.Add(base)
			vUF, difUF := v.tributoIBSCBS(p+" (IBS UF)", base, gr.IBSUF)
			vMun, difMun := v.tributoIBSCBS(p+" (IBS município)", base, gr.IBSMun)
			vCBS, difCBS := v.tributoIBSCBS(p+" (CBS)", base, gr.CBS)
			if !v.num(p+" (vIBS)", gr.ValorIBS).Equal(vUF.Add(vMun)) {
				v.add("%s: vIBS (%s) difere de vIBSUF + vIBSMun (%s).", p, gr.ValorIBS, vUF.Add(vMun).StringFixed(2))
			}
			ibsUF, ibsMun, cbs = ibsUF.Add(vUF), ibsMun.Add(vMun), cbs.Add(vCBS)
			ibsDifUF, ibsDifMun, cbsDif = ibsDifUF.Add(difUF), ibsDifMun.Add(difMun), cbsDif.Add(difCBS)
		}
	}

	// Totais do ICMSTot contra a soma dos itens.
	t := n.Totais
	tProd, tDesc, tFrete, tSeg, tOutro := v.num("vProd total", t.Produtos), v.num("vDesc total", t.Desconto), v.num("vFrete total", t.Frete), v.num("vSeg total", t.Seguro), v.num("vOutro total", t.OutrasDespesas)
	tST, tFCPST, tIPI := v.num("vST total", t.ST), v.num("vFCPST total", t.FCPST), v.num("vIPI total", t.IPI)
	tDeson, tII, tIPIDev := v.num("vICMSDeson total", t.ICMSDesonerado), v.num("vII total", t.II), v.num("vIPIDevol total", t.IPIDevolvido)
	nf := v.num("vNF", t.Nota)
	if temLiquido && t.ProdutosLiquidos == "" {
		v.add("Rejeição 1282: informe vProdLiqTot quando houver vProdLiq em algum item.")
	}
	if t.ProdutosLiquidos != "" {
		liquido := v.naoNegativo("vProdLiqTot", t.ProdutosLiquidos)
		if !liquido.Equal(produtosLiquidos) {
			v.add("Rejeição 1283: vProdLiqTot (%s) difere da soma dos vProdLiq (%s).", liquido.StringFixed(2), produtosLiquidos.StringFixed(2))
		}
	}
	v.igual("vProd do total", tProd, prod)
	v.igual("vDesc do total", tDesc, desc)
	v.igual("vFrete do total", tFrete, frete)
	v.igual("vSeg do total", tSeg, seg)
	v.igual("vOutro do total", tOutro, outro)
	v.igual("vBC do total", v.num("vBC total", t.BaseICMS), bc)
	v.igual("vICMS do total", v.num("vICMS total", t.ICMS), icms)
	v.igual("vBCST do total", v.num("vBCST total", t.BaseST), bcst)
	v.igual("vST do total", tST, st)
	v.igual("vFCP do total", v.num("vFCP total", t.FCP), fcp)
	v.igual("vIPI do total", tIPI, ipi)
	v.igual("vIPIDevol do total", tIPIDev, ipiDev)
	v.igual("vPIS do total", v.num("vPIS total", t.PIS), pis)
	v.igual("vCOFINS do total", v.num("vCOFINS total", t.COFINS), cofins)
	// Sem campo equivalente nos itens: o motor não emite desoneração, FCP-ST, II nem FCP-ST retido.
	for _, c := range []struct {
		nome string
		d    decimal.Decimal
	}{{"vICMSDeson", tDeson}, {"vFCPST", tFCPST}, {"vII", tII}, {"vFCPSTRet", v.num("vFCPSTRet total", t.FCPSTRetido)}} {
		if !c.d.IsZero() {
			v.add("%s do total (%s) não tem itens que o sustentem: o Nitrous ainda não emite este valor.", c.nome, c.d.StringFixed(2))
		}
	}
	if t.Tributos != "" {
		v.naoNegativo("vTotTrib total", t.Tributos)
	}
	// vNF = vProd − vDesc − vICMSDeson + vST + vFCPST + vFrete + vSeg + vOutro + vII + vIPI + vIPIDevol (IBS/CBS não entram no vNF).
	formula := tProd.Sub(tDesc).Sub(tDeson).Add(tST).Add(tFCPST).Add(tFrete).Add(tSeg).Add(tOutro).Add(tII).Add(tIPI).Add(tIPIDev)
	if !nf.Round(2).Equal(formula.Round(2)) {
		v.add("vNF (%s) difere da fórmula vProd − vDesc + vST + vFrete + vSeg + vOutro + vIPI (%s).", nf.Round(2).StringFixed(2), formula.Round(2).StringFixed(2))
	}
	if nf.IsNegative() {
		v.add("vNF não pode ser negativo.")
	}

	// Simples Nacional na RTC: tpRegimeIBSCBS e cAtivSN coerentes com o CRT (NT 2026.005 §2.1 e §2.2).
	for _, p := range ConferirSimplesRTC(&n) {
		v.add("%s", p)
	}

	// ISTot e IBSCBSTot contra os itens.
	switch {
	case t.IS == "" && temIS:
		v.add("Os itens têm IS, mas a nota não tem o total ISTot.")
	case t.IS != "" && !temIS:
		v.add("A nota tem o total ISTot, mas nenhum item tem valor de IS.")
	case t.IS != "":
		v.igual("vIS do total", v.naoNegativo("vIS total", t.IS), impostoSeletivo)
	}

	switch ti := t.IBSCBS; {
	case ti == nil && temIBS:
		v.add("Os itens têm IBS/CBS, mas a nota não tem o total IBSCBSTot.")
	case ti != nil && !temIBS && !temSN:
		v.add("A nota tem o total IBSCBSTot, mas nenhum item tem os valores de IBS/CBS.")
	case ti != nil && ti.SemGIBSCBS && temIBS:
		v.add("Os itens têm o grupo gIBSCBS, mas o total IBSCBSTot foi gerado sem os grupos gIBS e gCBS.")
	case ti != nil:
		v.igual("vBCIBSCBS do total", v.num("vBCIBSCBS", ti.Base), ibsBase)
		v.igual("vIBSUF do total", v.num("vIBSUF", ti.IBSUF), ibsUF)
		v.igual("vIBSMun do total", v.num("vIBSMun", ti.IBSMun), ibsMun)
		v.igual("vIBS do total", v.num("vIBS", ti.IBS), ibsUF.Add(ibsMun))
		v.igual("vCBS do total", v.num("vCBS", ti.CBS), cbs)
		v.igual("vDif do IBS UF do total", v.num("vDif IBS UF", ti.DifIBSUF), ibsDifUF)
		v.igual("vDif do IBS município do total", v.num("vDif IBS município", ti.DifIBSMun), ibsDifMun)
		v.igual("vDif da CBS do total", v.num("vDif CBS", ti.DifCBS), cbsDif)
	}

	// gTribSN do total contra os itens (NT 2026.005, RVs W59h-10, W59h-20, W59i-10 e W59j-10).
	var totalSN *TribSNTotais
	if t.IBSCBS != nil {
		totalSN = t.IBSCBS.TribSN
	}
	switch {
	case totalSN == nil && temSN:
		v.add("Rejeição 1275: há item com o grupo gTribSN (IBS/CBS do Simples Nacional), mas o total IBSCBSTot não tem o gTribSN.")
	case totalSN != nil && !temSN:
		v.add("Rejeição 1276: o total IBSCBSTot tem o gTribSN (IBS/CBS do Simples Nacional), mas nenhum item tem esse grupo.")
	case totalSN != nil:
		if tv := v.naoNegativo("vIBSSN do total", totalSN.VIBSSN); !tv.Round(2).Equal(snIBS.Round(2)) {
			v.add("Rejeição 1277: o total do IBS do Simples Nacional (vIBSSN %s) difere da soma dos itens (%s).", tv.Round(2).StringFixed(2), snIBS.Round(2).StringFixed(2))
		}
		if tv := v.naoNegativo("vCBSSN do total", totalSN.VCBSSN); !tv.Round(2).Equal(snCBS.Round(2)) {
			v.add("Rejeição 1284: o total da CBS do Simples Nacional (vCBSSN %s) difere da soma dos itens (%s).", tv.Round(2).StringFixed(2), snCBS.Round(2).StringFixed(2))
		}
	}

	// Pagamentos: Σ vPag ≥ vNF e vTroco = Σ vPag − vNF. Os meios 90 (sem pagamento) e 91 (pagamento posterior, NT 2025.001 v1.03)
	// exigem vPag zero (rejeição 904).
	var pag, semPag decimal.Decimal
	todos90 := len(n.Pagamentos) > 0
	meioSemPag := ""
	for i, pg := range n.Pagamentos {
		vp := v.naoNegativo(fmt.Sprintf("Pagamento %d (vPag)", i+1), pg.Valor)
		pag = pag.Add(vp)
		if pg.Meio == "90" || pg.Meio == "91" {
			semPag = semPag.Add(vp)
			if meioSemPag == "" {
				meioSemPag = pg.Meio
			}
		} else {
			todos90 = false
		}
	}
	troco := v.naoNegativo("vTroco", t.Troco)
	switch {
	case len(n.Pagamentos) == 0:
		v.add("Informe ao menos um pagamento (na NF-e sem pagamento use o meio 90, ou 91 para pagamento posterior, com valor zero).")
	case todos90 && !nfce:
		if !semPag.IsZero() {
			nome := "sem pagamento"
			if meioSemPag == "91" {
				nome = "pagamento posterior"
			}
			v.add("O meio de pagamento %s (%s) deve ter valor zero (tem %s).", meioSemPag, nome, semPag.StringFixed(2))
		}
		if !troco.IsZero() {
			v.add("Sem pagamento não há troco (vTroco %s).", troco.StringFixed(2))
		}
	default:
		if pag.Round(2).LessThan(nf.Round(2)) {
			v.add("A soma dos pagamentos (%s) é menor que o valor da nota (%s).", pag.Round(2).StringFixed(2), nf.Round(2).StringFixed(2))
		} else if esperado := pag.Sub(nf); nfce && !troco.Round(2).Equal(esperado.Round(2)) {
			// Só a NFC-e fecha o troco exato; na NF-e basta Σ vPag ≥ vNF (a SEFAZ não confere vTroco contra os pagamentos).
			v.add("O troco informado (%s) não confere com pagamentos − valor da nota (%s − %s = %s).", troco.Round(2).StringFixed(2), pag.Round(2).StringFixed(2), nf.Round(2).StringFixed(2), esperado.Round(2).StringFixed(2))
		}
	}

	if nfce {
		v.nfce(n)
	}
	v.regrasNT(n)
	v.transporteERetencoes(n)
	v.exportacao(n)
	if len(v.div) == 0 {
		return nil
	}
	return &ErroValidacao{Divergencias: v.div}
}

// exportacao confere o grupo exporta, quando informado (MOC 7.0, Anexo I: ZA01-20, rejeição 356; ZA01-30, rejeição 814; ZA02 e
// ZA03). A exigência do grupo na exportação (ZA01-10, rejeição 355) fica para quando o Nitrous emitir operações com o exterior.
func (v *validador) exportacao(n Nota) {
	e := n.Exportacao
	if e == nil {
		return
	}
	if n.Modelo != 55 {
		v.add("A NFC-e não aceita o grupo de exportação (rejeição 814).")
	}
	if n.TipoOperacao != 1 || n.Destino != 3 {
		v.add("O local de embarque só vale na saída com destino no exterior (rejeição 356).")
	}
	if !br.UFValida(e.UFSaida) {
		v.add("Informe o estado de embarque (UFSaidaPais; «EX» não é válido).")
	}
	if l := utf8.RuneCountInString(e.LocalEmbarque); l < 1 || l > 60 {
		v.add("O local de embarque deve ter de 1 a 60 caracteres.")
	}
	if utf8.RuneCountInString(e.LocalDespacho) > 60 {
		v.add("O local de despacho deve ter no máximo 60 caracteres.")
	}
}

// nfce reúne as regras exclusivas da NFC-e (MOC, NFC-e): só saída, só operação interna, consumidor final, venda normal
// presencial ou com entrega, sem IE do destinatário, sem data de saída e sem DIFAL.
func (v *validador) nfce(n Nota) {
	if n.TipoOperacao != 1 {
		v.add("A NFC-e só documenta saída (tpNF 1).")
	}
	if n.Destino != 0 && n.Destino != 1 {
		v.add("A NFC-e é válida apenas em operação interna (idDest 1).")
	}
	if n.ConsumidorFinal != 1 {
		v.add("A NFC-e é sempre para consumidor final (indFinal 1).")
	}
	if n.Finalidade != 0 && n.Finalidade != 1 {
		v.add("A NFC-e aceita apenas a finalidade normal (finNFe 1).")
	}
	switch n.Presenca {
	case 1, 5:
	case 4:
		if n.Destinatario == nil || n.Destinatario.Endereco == nil {
			v.add("NFC-e com entrega em domicílio (indPres 4) exige o destinatário com endereço.")
		}
	default:
		v.add("A NFC-e exige indPres 1 (presencial), 4 (entrega em domicílio) ou 5 (presencial fora do estabelecimento); informado: %d.", n.Presenca)
	}
	if !n.DataSaida.IsZero() {
		v.add("A NFC-e não aceita data de saída (dhSaiEnt).")
	}
	if d := n.Destinatario; d != nil {
		if d.IE != "" {
			v.add("A NFC-e não aceita inscrição estadual do destinatário.")
		}
		if d.IndicadorIE != 0 && d.IndicadorIE != 9 {
			v.add("O destinatário da NFC-e deve ser não contribuinte (indIEDest 9).")
		}
	}
	for _, it := range n.Itens {
		if it.DIFAL != nil {
			v.add("A NFC-e não tem DIFAL.")
			break
		}
	}
}
