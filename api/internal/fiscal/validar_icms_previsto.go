package fiscal

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// X-42: ICMS previsto no pagamento antecipado (grupo NB01/NB02, NT 2026.008 v1.01) e as regras de finalidade de débito/crédito e de
// compra governamental que o acompanham (B25-80, NT 2025.002). Fontes e decisão de aplicabilidade: docs/modulos/07-fiscal-motor.md, «X-42».
// As lojas atuais (varejo, sem venda a ente público e sem nota de débito) não usam nada disto: o motor só valida e gera o XML quando
// os campos novos vêm preenchidos.

// NB01-30 (1281): homologação em 01/02/2027 e produção em 01/03/2027, à meia-noite de Brasília.
var (
	vigenciaNB0130Homologacao = time.Date(2027, 2, 1, 3, 0, 0, 0, time.UTC)
	vigenciaNB0130Producao    = time.Date(2027, 3, 1, 3, 0, 0, 0, time.UTC)
)

var (
	tiposDebito  = map[string]bool{"01": true, "02": true, "03": true, "04": true, "05": true, "06": true, "07": true, "08": true}
	tiposCredito = map[string]bool{"01": true, "02": true, "03": true, "04": true, "05": true, "06": true}
)

var chaveDFe44 = regexp.MustCompile(`^[0-9A-Z]{44}$`)
var percentualRedutor = regexp.MustCompile(`^(0|0\.[0-9]{2,4}|[1-9][0-9]{0,2}(\.[0-9]{2,4})?)$`)

// vigeNB0130 diz se a obrigatoriedade do grupo NB01 já vale para a nota, conforme o ambiente.
func vigeNB0130(n Nota) bool {
	if n.Ambiente == Homologacao {
		return !n.Emissao.Before(vigenciaNB0130Homologacao)
	}
	return !n.Emissao.Before(vigenciaNB0130Producao)
}

func temICMSTributado(i ICMS) bool { return i.CST != "" || i.CSOSN != "" }

// icmsPrevisto confere NB01/NB02, tpNFDebito/tpNFCredito, gCompraGov e gPagAntecipado.
func (v *validador) icmsPrevisto(n Nota) {
	debito, credito := strings.TrimSpace(n.TipoNotaDebito), strings.TrimSpace(n.TipoNotaCredito)
	var tpOperGov int
	if g := n.CompraGov; g != nil {
		tpOperGov = g.TipoOperacao
	}

	// Tipos de débito e crédito: só com a finalidade correspondente (6 e 5), e a finalidade exige o tipo.
	if debito != "" && (n.Finalidade != 6 || !tiposDebito[debito]) {
		v.add("tpNFDebito «%s» inválido: só é válido com finalidade 6 (nota de débito) e com os códigos 01 a 08.", debito)
	}
	if credito != "" && (n.Finalidade != 5 || !tiposCredito[credito]) {
		v.add("tpNFCredito «%s» inválido: só é válido com finalidade 5 (nota de crédito) e com os códigos 01 a 06.", credito)
	}
	if n.Finalidade == 6 && debito == "" {
		v.add("A nota de débito (finalidade 6) exige o tipo de nota de débito (tpNFDebito).")
	}
	if n.Finalidade == 5 && credito == "" {
		v.add("A nota de crédito (finalidade 5) exige o tipo de nota de crédito (tpNFCredito).")
	}

	// gCompraGov (TCompraGov) e gPagAntecipado.
	if g := n.CompraGov; g != nil {
		if g.TipoEnte < 1 || g.TipoEnte > 6 {
			v.add("Compra governamental: o tipo de ente (tpEnteGov) deve ser de 1 a 6.")
		}
		if g.TipoOperacao < 1 || g.TipoOperacao > 4 {
			v.add("Compra governamental: o tipo de operação (tpOperGov) deve ser de 1 a 4.")
		}
		if !percentualRedutor.MatchString(strings.TrimSpace(g.Redutor)) {
			v.add("Compra governamental: o percentual de redução (pRedutor) «%s» é inválido (0 a 999.9999, de 2 a 4 casas).", g.Redutor)
		}
		anteriores := len(g.DFeAnteriores)
		switch g.TipoOperacao {
		case 2, 3:
			if anteriores == 0 {
				v.add("Compra governamental: tpOperGov %d exige a chave do documento anterior (refDFeAnt).", g.TipoOperacao)
			}
			if g.TipoOperacao == 2 && anteriores > 1 {
				v.add("Compra governamental: tpOperGov 2 aceita só uma chave de documento anterior.")
			}
		case 1, 4:
			if anteriores > 0 {
				v.add("Compra governamental: refDFeAnt é vedado com tpOperGov %d.", g.TipoOperacao)
			}
		}
		if anteriores > 99 {
			v.add("Compra governamental: no máximo 99 chaves de documento anterior.")
		}
		for _, k := range g.DFeAnteriores {
			if !chaveDFe44.MatchString(k) {
				v.add("Compra governamental: chave de documento anterior inválida (44 caracteres).")
			}
		}
	}
	if len(n.PagamentosAntecipados) > 99 {
		v.add("No máximo 99 NF-e de antecipação de pagamento (gPagAntecipado).")
	}
	for _, k := range n.PagamentosAntecipados {
		if !chaveDFe44.MatchString(k) {
			v.add("Chave de NF-e de antecipação de pagamento inválida (44 caracteres).")
		}
	}

	exigeNB01 := n.Modelo == 55 && (debito == "06" || tpOperGov == 4)
	// B25-80 (1001): nota de débito/crédito (e tpOperGov 2) é só de IBS/CBS; as exceções liberam grupos de ICMS, IPI, PIS e COFINS.
	soIBSCBS := n.Finalidade == 5 || n.Finalidade == 6 || tpOperGov == 2
	semRestricao := (credito == "03" || credito == "04" || credito == "06") || debito == "07"
	for i, it := range n.Itens {
		p := fmt.Sprintf("Item %d", i+1)
		if it.ICMS.Previsto {
			// NB01-10 (1280): NFC-e; NB01-20 (1280): NF-e fora do débito 06 e do tpOperGov 4.
			if n.Modelo == 65 || (debito != "06" && tpOperGov != 4) {
				v.add("%s: Rejeição 1280: grupo do ICMS previsto no pagamento antecipado (NB01) informado indevidamente (só na NF-e de débito 06 ou com tpOperGov 4).", p)
			}
			if temICMSTributado(it.ICMS) {
				v.add("%s: o grupo NB01 substitui o CST/CSOSN de ICMS; não informe os dois.", p)
			}
			v.naoNegativo(p+" (vICMSPrevisto)", it.ICMS.ValorPrevisto)
			if strings.TrimSpace(it.ICMS.ValorPrevisto) == "" {
				v.add("%s: vICMSPrevisto é obrigatório no grupo NB01 (informe 0.00 quando não houver ICMS no fornecimento).", p)
			}
		} else if exigeNB01 && vigeNB0130(n) {
			// NB01-30 (1281).
			v.add("%s: Rejeição 1281: grupo do ICMS previsto no pagamento antecipado (NB01) não informado.", p)
		}
		if soIBSCBS && !semRestricao {
			var vedados []string
			if temICMSTributado(it.ICMS) {
				vedados = append(vedados, "ICMS")
			}
			if it.IPI != nil && debito != "06" {
				vedados = append(vedados, "IPI")
			}
			if (it.PIS.CST != "" || it.COFINS.CST != "") && !(debito == "06" && n.Emissao.Year() == 2026) {
				vedados = append(vedados, "PIS/COFINS")
			}
			if it.DIFAL != nil {
				vedados = append(vedados, "ICMSUFDest")
			}
			if it.IPIDevolvido != nil {
				vedados = append(vedados, "impostoDevol")
			}
			if len(vedados) > 0 {
				v.add("%s: Rejeição 1001: NF-e com finalidade de débito ou crédito (ou tpOperGov 2) somente para IBS/CBS; remova %s.", p, strings.Join(vedados, ", "))
			}
		}
	}
}
