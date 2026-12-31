package fiscal

import (
	_ "embed"
	"fmt"
	"strings"
)

// X-41: NF-e do contribuinte exclusivo de IBS/CBS sem inscrição estadual (NT 2026.007 v1.11, IT 2023.002 v2.00).
// Regras locais: 156 (NFC-e sem IE segue vedada até 2032), 157/158 (CNPJ do emitente), 159 (CFOP da coluna indExcIBSCBS),
// 161 (ICMS e ICMSUFDest vedados) e 162 (det/imposto/IBSCBS obrigatório). Devolução (finNFe 4) e nota de crédito tipo 03 dispensam
// 159, 161 e 162.

// PerfilExclusivoIBSCBS é o valor de fiscal_lojas.perfil_emissor; PerfilNormal é o padrão.
const (
	PerfilNormal                 = "normal"
	PerfilExclusivoIBSCBS        = "exclusivo_ibscbs"
	cfopExclusivoIBSCBSEsperados = 84 // IT 2023.002 v2.00: total de CFOP com indExcIBSCBS=1
)

//go:embed dados/cfop_exc_ibscbs.txt
var cfopExclusivoIBSCBSTexto string

// cfopExclusivoIBSCBS é a lista oficial embutida; vazia enquanto a planilha do Portal não for incorporada.
var cfopExclusivoIBSCBS = func() map[string]bool {
	m := map[string]bool{}
	for _, l := range strings.Split(cfopExclusivoIBSCBSTexto, "\n") {
		l = strings.TrimSpace(l)
		if l != "" && !strings.HasPrefix(l, "#") {
			m[l] = true
		}
	}
	return m
}()

// ListaCFOPExclusivoIBSCBSCompleta diz se a lista oficial (84 códigos) está embutida; sem ela a regra 159 não bloqueia.
func ListaCFOPExclusivoIBSCBSCompleta() bool {
	return len(cfopExclusivoIBSCBS) == cfopExclusivoIBSCBSEsperados
}

// AvisoListaCFOPExclusivo é o aviso de prontidão enquanto a lista oficial está pendente.
const AvisoListaCFOPExclusivo = "Lista oficial de CFOP (indExcIBSCBS) pendente: a regra 159 da SEFAZ ainda não é conferida antes do envio."

// DispensaExclusivoIBSCBS: devolução (finNFe 4) e nota de crédito tipo 03 não seguem as regras 159, 161 e 162.
func DispensaExclusivoIBSCBS(n Nota) bool {
	return n.Finalidade == 4 || (n.Finalidade == 5 && n.TipoNotaCredito == "03")
}

func itemTemICMS(i ICMS) bool { return i.CST != "" || i.CSOSN != "" || i.Previsto }

func (v *validador) exclusivoIBSCBS(n Nota) {
	if !n.Emitente.ExclusivoIBSCBS {
		return
	}
	if n.Modelo == 65 {
		v.add("A NFC-e exige inscrição estadual do emitente (rejeição 156, até 2032): o perfil de contribuinte exclusivo de IBS/CBS só emite NF-e (modelo 55).")
		return
	}
	if d := strings.TrimSpace(n.Emitente.CNPJ); len(d) != 14 {
		v.add("O contribuinte exclusivo de IBS/CBS sem IE precisa de CNPJ no emitente (rejeições 157 e 158).")
	}
	if DispensaExclusivoIBSCBS(n) {
		return
	}
	for i, it := range n.Itens {
		p := fmt.Sprintf("Item %d", i+1)
		if itemTemICMS(it.ICMS) || it.DIFAL != nil {
			v.add("%s: NF-e sem IE não informa ICMS nem ICMSUFDest (rejeição 161, NT 2026.007).", p)
		}
		if it.IBSCBS == nil {
			v.add("%s: o grupo IBSCBS é obrigatório na NF-e do contribuinte exclusivo de IBS/CBS (rejeição 162, NT 2026.007).", p)
		}
		if ListaCFOPExclusivoIBSCBSCompleta() && !cfopExclusivoIBSCBS[strings.ReplaceAll(it.CFOP, ".", "")] {
			v.add("%s: o CFOP %s não consta entre os autorizados ao contribuinte exclusivo de IBS/CBS (rejeição 159, IT 2023.002).", p, it.CFOP)
		}
	}
}
