package fiscal

import (
	"fmt"
	"nitrous/api/internal/platform/br"
	"slices"
	"time"
)

// Simples Nacional na Reforma Tributária (NT 2026.005 v1.00, leiaute da NF-e/NFC-e no Pacote de Liberação 010h v1.03, 13/11/2026):
// `emit/tpRegimeIBSCBS` (C21a) e `det/prod/cAtivSN` (I17d). Os dois campos só existem no esquema 010h; antes de a SEFAZ publicá-lo o
// XML com eles seria reprovado pelo XSD (cStat 225), então o motor só os gera a partir de InicioSimplesRTC.

// InicioSimplesRTC é o primeiro instante de emissão (meia-noite de Brasília) em que os campos da NT 2026.005 saem no XML.
// A NT diz produção em 16/11/2026, mas o aviso da SVRS de 12/11/2026 fixa o esquema e as RVs em 14/12/2026; vale a data mais
// conservadora (a do aviso), para não enviar campo que o ambiente de produção ainda reprova. Uma só constante: mude aqui.
var InicioSimplesRTC = time.Date(2026, 12, 14, 0, 0, 0, 0, br.Local())

// SimplesRTCVigente diz se uma nota emitida em `emissao` leva os campos da NT 2026.005.
func SimplesRTCVigente(emissao time.Time) bool { return !emissao.Before(InicioSimplesRTC) }

// Valores de tpRegimeIBSCBS (NT 2026.005 §2.1); 0 = a tag não é informada.
const (
	RegimeIBSCBSNenhum          = 0
	RegimeIBSCBSSimplesRegular  = 1 // CRT 1 ou 2 com opção pelo regime regular do IBS/CBS
	RegimeIBSCBSPendenteCRT1    = 2 // CRT 3 com opção pendente pelo Simples (CRT 1), sem regime regular
	RegimeIBSCBSPendenteCRT2    = 3 // CRT 3 com opção pendente pelo Simples (CRT 2, excesso de sublimite), sem regime regular
	RegimeIBSCBSPendenteRegular = 4 // CRT 3 com opção pendente pelo Simples (CRT 1 ou 2), com regime regular
)

// InicioIBSCBSSimples é 00h de 01/01/2027 na Bahia (UTC−03): começo do IBS/CBS do Simples Nacional (LC 214, art. 348) e da opção pelo
// regime regular. Antes disso nenhuma nota leva gTribSN nem tpRegimeIBSCBS = 1, nem o cAtivSN 90 é sugerido.
var InicioIBSCBSSimples = time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC)

// IBSCBSSimplesVigente diz se a nota emitida em `emissao` já está no IBS/CBS do Simples (2027 em diante).
func IBSCBSSimplesVigente(emissao time.Time) bool { return !emissao.Before(InicioIBSCBSSimples) }

// RegimeIBSCBSNaEmissao omite a opção pelo regime regular antes de ela produzir efeitos.
func RegimeIBSCBSNaEmissao(regime int, emissao time.Time) int {
	if regime == RegimeIBSCBSSimplesRegular && !IBSCBSSimplesVigente(emissao) {
		return RegimeIBSCBSNenhum
	}
	return regime
}

// AtividadesSN são os valores de cAtivSN (NT 2026.005 §3, I17d).
var AtividadesSN = []string{"01", "02", "03", "04", "90"}

// RegimeIBSCBSValido confere tpRegimeIBSCBS contra o CRT (NT 2026.005 §2.1): 1 só com CRT 1 ou 2; 2, 3 e 4 só com CRT 3; o MEI (CRT 4) não informa.
func RegimeIBSCBSValido(crt, regime int) bool {
	switch regime {
	case RegimeIBSCBSNenhum:
		return true
	case RegimeIBSCBSSimplesRegular:
		return crt == 1 || crt == 2
	case RegimeIBSCBSPendenteCRT1, RegimeIBSCBSPendenteCRT2, RegimeIBSCBSPendenteRegular:
		return crt == 3
	}
	return false
}

// ExigeAtividadeSN diz se cada item leva o cAtivSN (NT 2026.005 §2.2): optantes do Simples (CRT 1 ou 2) e CRT 3 com opção pendente (tpRegimeIBSCBS 2, 3 ou 4).
func ExigeAtividadeSN(crt, regime int) bool {
	return crt == 1 || crt == 2 || (crt == 3 && (regime == RegimeIBSCBSPendenteCRT1 || regime == RegimeIBSCBSPendenteCRT2 || regime == RegimeIBSCBSPendenteRegular))
}

// AtividadeSNValida confere um valor de cAtivSN.
func AtividadeSNValida(v string) bool { return slices.Contains(AtividadesSN, v) }

// AtividadeSNNaoTributavel é o cAtivSN 90, «Operações não Tributáveis» (NT 2026.005, I17d).
const AtividadeSNNaoTributavel = "90"

// SugereAtividadeSN90 diz se o item é operação que não compõe a receita bruta do Simples, para a qual o Nitrous sugere o cAtivSN 90 a
// partir de 2027: nota de devolução (finNFe 4), nota de entrada emitida pela própria loja e, pelo CFOP de saída, transferências
// (x151 a x159, x552, x557), venda de bem do ativo imobilizado (x551), devoluções (x201, x202, x208 a x211, x410 a x413, x503, x553, x555, x556, x660 a x662), remessas, retornos
// e bonificação (x901 a x921, x923 a x925, x934). Não sugere em 5922 (simples faturamento de venda para entrega futura), 5926 a 5933 e
// 5949; o 5929 (nota que acompanha o cupom fiscal) fica com o contador. A lista é a leitura do Nitrous: o contador confirma
// (PENDENCIAS.md, X-30b), e o item sempre pode ser trocado na nota.
func SugereAtividadeSN90(finalidade, tipoOperacao int, cfop string) bool {
	if finalidade == 4 || tipoOperacao == 0 {
		return true
	}
	if len(cfop) != 4 || (cfop[0] != '5' && cfop[0] != '6' && cfop[0] != '7') {
		return false
	}
	c := 0
	for _, r := range cfop[1:] {
		if r < '0' || r > '9' {
			return false
		}
		c = c*10 + int(r-'0')
	}
	switch {
	case c >= 151 && c <= 159, c == 551, c == 552, c == 557:
		return true
	case c == 201, c == 202, c >= 208 && c <= 211, c >= 410 && c <= 413, c == 503, c == 553, c == 555, c == 556, c >= 660 && c <= 662:
		return true
	case c >= 901 && c <= 921, c >= 923 && c <= 925, c == 934:
		return true
	}
	return false
}

// TribSNPermitido diz se a combinação de CRT e tpRegimeIBSCBS informa o gTribSN no item (NT 2026.005 §2.3) e se ele leva o gIBSSN:
// CRT 1 sem regime regular (gIBSSN e gCBSSN), CRT 2 sem regime regular (só gCBSSN), CRT 3 com regime 2 (os dois) e com regime 3 (só gCBSSN).
func TribSNPermitido(crt, regime int) (permitido, comIBS bool) {
	switch {
	case crt == 1 && regime == RegimeIBSCBSNenhum, crt == 3 && regime == RegimeIBSCBSPendenteCRT1:
		return true, true
	case crt == 2 && regime == RegimeIBSCBSNenhum, crt == 3 && regime == RegimeIBSCBSPendenteCRT2:
		return true, false
	}
	return false, false
}

// ConferirSimplesRTC aplica as regras de coerência da NT 2026.005 aos campos que a nota traz (não cobra a ausência: quem monta a nota decide, pela
// data, se os campos saem; assim a conferência não muda com o relógio). Devolve os problemas.
func ConferirSimplesRTC(n *Nota) []string {
	var p []string
	if !RegimeIBSCBSValido(n.Emitente.CRT, n.Emitente.RegimeIBSCBS) {
		p = append(p, fmt.Sprintf("tpRegimeIBSCBS %d não se aplica ao CRT %d (NT 2026.005 §2.1).", n.Emitente.RegimeIBSCBS, n.Emitente.CRT))
	}
	exige := ExigeAtividadeSN(n.Emitente.CRT, n.Emitente.RegimeIBSCBS)
	snPermitido, snComIBS := TribSNPermitido(n.Emitente.CRT, n.Emitente.RegimeIBSCBS)
	for i, it := range n.Itens {
		switch {
		case it.AtividadeSN != "" && !exige:
			p = append(p, fmt.Sprintf("Item %d: cAtivSN só se informa para optante do Simples ou com opção pendente (NT 2026.005 §2.2).", i+1))
		case it.AtividadeSN != "" && !AtividadeSNValida(it.AtividadeSN):
			p = append(p, fmt.Sprintf("Item %d: cAtivSN %q inválido (01, 02, 03, 04 ou 90).", i+1, it.AtividadeSN))
		}
		g := it.IBSCBS
		if g == nil {
			continue
		}
		if n.Emitente.CRT == 4 {
			p = append(p, fmt.Sprintf("Item %d: o MEI (CRT 4) não informa o grupo IBSCBS (NT 2026.005 §2.3).", i+1))
			continue
		}
		if n.Emitente.CRT == 1 && n.Emitente.RegimeIBSCBS == RegimeIBSCBSNenhum && g.Grupo != nil {
			p = append(p, fmt.Sprintf("Item %d: no Simples sem regime regular do IBS/CBS (CRT 1) o item não leva o gIBSCBS, só o gTribSN (NT 2026.005 §2.3).", i+1))
		}
		sn := g.TribSN
		if sn == nil {
			continue
		}
		switch {
		case !IBSCBSSimplesVigente(n.Emissao):
			p = append(p, fmt.Sprintf("Item %d: o grupo gTribSN só vale para notas emitidas a partir de 01/01/2027, quando começa o IBS/CBS do Simples Nacional.", i+1))
		case !snPermitido:
			p = append(p, fmt.Sprintf("Item %d: o grupo gTribSN só se informa no Simples sem regime regular do IBS/CBS (CRT 1 ou 2) ou com opção pendente sem regime regular (tpRegimeIBSCBS 2 ou 3) (NT 2026.005 §2.3).", i+1))
		case snComIBS && sn.PIBSSN == "":
			p = append(p, fmt.Sprintf("Item %d: falta o grupo gIBSSN (alíquota e valor do IBS do Simples) dentro do gTribSN (NT 2026.005 §2.3).", i+1))
		case !snComIBS && (sn.PIBSSN != "" || sn.VIBSSN != ""):
			p = append(p, fmt.Sprintf("Item %d: com excesso de sublimite (CRT 2 ou tpRegimeIBSCBS 3) o gTribSN leva só o gCBSSN; o IBS vai no gIBSCBS (NT 2026.005 §2.3).", i+1))
		}
		if g.CST == "620" {
			p = append(p, fmt.Sprintf("Item %d: com CST 620 (monofásico de combustíveis) o gTribSN não é informado (NT 2026.005 §2.3).", i+1))
		}
	}
	return p
}
