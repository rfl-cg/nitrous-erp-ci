package sefaz

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/beevik/etree"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/br"
)

// IBS e CBS na NF-e/NFC-e (NT 2025.002, grupo UB12 `det/imposto/IBSCBS` e `total/IBSCBSTot`). Os números chegam prontos e
// arredondados de fiscal/ibscbs; aqui só viram XML, na ordem do XSD (DFeTiposBasicos_v1.00.xsd, TTribNFe e TIBSCBSMonoTot).

var (
	rtcValor   = regexp.MustCompile(`^(0|0\.[0-9]{2}|[1-9][0-9]{0,12}(\.[0-9]{2})?)$`)    // TDec1302RTC
	rtcAliquot = regexp.MustCompile(`^(0|0\.[0-9]{2,4}|[1-9][0-9]{0,2}(\.[0-9]{2,4})?)$`) // TDec_0302_04RTC
)

func rtcV(p *etree.Element, k, v string) error {
	if v == "" {
		v = "0.00"
	}
	if !rtcValor.MatchString(v) {
		return fmt.Errorf("IBS/CBS: valor inválido em %s: %q", k, v)
	}
	tag(p, k, v)
	return nil
}

func rtcP(p *etree.Element, k, v string) error {
	if v == "" {
		v = "0.00"
	}
	if !rtcAliquot.MatchString(v) {
		return fmt.Errorf("IBS/CBS: alíquota inválida em %s: %q", k, v)
	}
	tag(p, k, v)
	return nil
}

func rtcTributo(p *etree.Element, nome string, t fiscal.IBSCBSTributo, pTag, vTag string) error {
	e := p.CreateElement(nome)
	if err := rtcP(e, pTag, t.Aliquota); err != nil {
		return err
	}
	if t.PDif != "" {
		g := e.CreateElement("gDif")
		if err := rtcP(g, "pDif", t.PDif); err != nil {
			return err
		}
		if err := rtcV(g, "vDif", t.VDif); err != nil {
			return err
		}
	}
	if t.PRedAliq != "" {
		g := e.CreateElement("gRed")
		if err := rtcP(g, "pRedAliq", t.PRedAliq); err != nil {
			return err
		}
		if err := rtcP(g, "pAliqEfet", t.PAliqEfet); err != nil {
			return err
		}
	}
	return rtcV(e, vTag, t.Valor)
}

func ibscbsItemXML(imp *etree.Element, v *fiscal.IBSCBS) error {
	if !br.DigitosExatos(v.CST, 3) || !br.DigitosExatos(v.Classificacao, 6) {
		return fmt.Errorf("IBS/CBS: CST de 3 dígitos e cClassTrib de 6 dígitos são obrigatórios")
	}
	e := imp.CreateElement("IBSCBS")
	tag(e, "CST", v.CST)
	tag(e, "cClassTrib", v.Classificacao)
	if g := v.Grupo; g != nil {
		gi := e.CreateElement("gIBSCBS")
		if err := rtcV(gi, "vBC", g.Base); err != nil {
			return err
		}
		if err := rtcTributo(gi, "gIBSUF", g.IBSUF, "pIBSUF", "vIBSUF"); err != nil {
			return err
		}
		if err := rtcTributo(gi, "gIBSMun", g.IBSMun, "pIBSMun", "vIBSMun"); err != nil {
			return err
		}
		if err := rtcV(gi, "vIBS", g.ValorIBS); err != nil {
			return err
		}
		if err := rtcTributo(gi, "gCBS", g.CBS, "pCBS", "vCBS"); err != nil {
			return err
		}
	}
	if v.TribSN != nil {
		return tribSNXML(e, v.TribSN)
	}
	return nil
}

// tribSNXML escreve o gTribSN do item (NT 2026.005, UB115a a UB115g; TTribSN): logo depois do gIBSCBS (ou do cClassTrib, sem ele).
func tribSNXML(p *etree.Element, t *fiscal.TribSN) error {
	e := p.CreateElement("gTribSN")
	if t.PIBSSN != "" {
		g := e.CreateElement("gIBSSN")
		if err := rtcP(g, "pIBSSN", t.PIBSSN); err != nil {
			return err
		}
		if err := rtcV(g, "vIBSSN", t.VIBSSN); err != nil {
			return err
		}
	}
	g := e.CreateElement("gCBSSN")
	if err := rtcP(g, "pCBSSN", t.PCBSSN); err != nil {
		return err
	}
	return rtcV(g, "vCBSSN", t.VCBSSN)
}

// ibscbsTotalXML escreve total/IBSCBSTot logo depois do ICMSTot (ISSQNtot, retTrib e ISTot não são gerados).
func ibscbsTotalXML(total *etree.Element, t *fiscal.IBSCBSTotais) error {
	e := total.CreateElement("IBSCBSTot")
	if err := rtcV(e, "vBCIBSCBS", t.Base); err != nil {
		return err
	}
	if !t.SemGIBSCBS {
		if err := ibscbsTotalGrupos(e, t); err != nil {
			return err
		}
	}
	if sn := t.TribSN; sn != nil { // W59h, depois de gCBS (gMono e gEstornoCred não são gerados)
		g := e.CreateElement("gTribSN")
		if err := rtcV(g, "vIBSSN", sn.VIBSSN); err != nil {
			return err
		}
		return rtcV(g, "vCBSSN", sn.VCBSSN)
	}
	return nil
}

func ibscbsTotalGrupos(e *etree.Element, t *fiscal.IBSCBSTotais) error {
	gi := e.CreateElement("gIBS")
	uf := gi.CreateElement("gIBSUF")
	for _, c := range [][2]string{{"vDif", t.DifIBSUF}, {"vDevTrib", "0.00"}, {"vIBSUF", t.IBSUF}} {
		if err := rtcV(uf, c[0], c[1]); err != nil {
			return err
		}
	}
	mun := gi.CreateElement("gIBSMun")
	for _, c := range [][2]string{{"vDif", t.DifIBSMun}, {"vDevTrib", "0.00"}, {"vIBSMun", t.IBSMun}} {
		if err := rtcV(mun, c[0], c[1]); err != nil {
			return err
		}
	}
	for _, c := range [][2]string{{"vIBS", t.IBS}, {"vCredPres", "0.00"}, {"vCredPresCondSus", "0.00"}} {
		if err := rtcV(gi, c[0], c[1]); err != nil {
			return err
		}
	}
	gc := e.CreateElement("gCBS")
	for _, c := range [][2]string{{"vDif", t.DifCBS}, {"vDevTrib", "0.00"}, {"vCBS", t.CBS}, {"vCredPres", "0.00"}, {"vCredPresCondSus", "0.00"}} {
		if err := rtcV(gc, c[0], c[1]); err != nil {
			return err
		}
	}
	return nil
}

// AliquotaRTC formata uma alíquota (pontos percentuais) no padrão TDec_0302_04RTC: de 2 a 4 casas, sem zeros à direita além de 2.
func AliquotaRTC(s string) string {
	if !strings.Contains(s, ".") {
		return s + ".00"
	}
	p := strings.SplitN(s, ".", 2)
	f := strings.TrimRight(p[1], "0")
	for len(f) < 2 {
		f += "0"
	}
	return p[0] + "." + f
}
