package fiscal

import (
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
)

// Regras de entrada das notas técnicas (auditoria X-15, docs/modulos/07-fiscal-motor.md): rejeições da SEFAZ que o XSD não pega e
// que o motor barra antes de assinar, com a mensagem em pt-BR.

// ufsRejeicao805 é a lista de UFs da RV E16a-30 (rejeição 805, NT 2025.001 v1.03, em produção na BA desde 13/10/2025): a NF-e
// (modelo 55) com indIEDest=2 (contribuinte isento) para destinatário nessas UFs é rejeitada, em operação interna e interestadual.
var ufsRejeicao805 = map[string]bool{
	"AL": true, "AM": true, "BA": true, "CE": true, "DF": true, "ES": true, "GO": true, "MG": true, "MS": true,
	"MT": true, "PB": true, "PE": true, "RJ": true, "RN": true, "RS": true, "SE": true, "SP": true,
}

// limiteNFCeSemDestinatario é o valor máximo da NFC-e sem destinatário identificado (NT 2026.002, RV W16-40, rejeição 750, em
// produção desde 15/06/2026). A NT admite limite menor por UF, mas a tabela não foi publicada: vale o padrão da NT.
var limiteNFCeSemDestinatario = decimal.NewFromInt(10000)

// vigenciaReferenciasCupom é a data de produção das RVs BA02-35 e I08-180 (NT 2026.002 v1.11).
var vigenciaReferenciasCupom = time.Date(2026, 12, 14, 3, 0, 0, 0, time.UTC)

// Em homologação a SEFAZ aplica as mesmas regras antes (NT 2026.002, coluna de teste): BA02-35 para
// NFC-e e CF-e desde 01/07/2026; BA02-35 para DANFE simplificado (tpImp=6) e I08-180 desde 01/09/2026.
var (
	vigenciaCupomHomologacao  = time.Date(2026, 7, 1, 3, 0, 0, 0, time.UTC)
	vigenciaTpImp6Homologacao = time.Date(2026, 9, 1, 3, 0, 0, 0, time.UTC)
)

// vigeReferenciaCupom diz se a regra vale para a nota, conforme o ambiente; tpImp6 cobre a parte do
// DANFE simplificado da BA02-35 e a I08-180.
func vigeReferenciaCupom(n Nota, tpImp6 bool) bool {
	if n.Ambiente == Homologacao {
		if tpImp6 {
			return !n.Emissao.Before(vigenciaTpImp6Homologacao)
		}
		return !n.Emissao.Before(vigenciaCupomHomologacao)
	}
	return !n.Emissao.Before(vigenciaReferenciasCupom)
}

// itemComST: o item tem ICMS-ST ou ICMS-ST retido (vICMSST ou vICMSSTRet), exceção da RV 805.
func itemComST(i ICMS) bool {
	if icmsComST(i) {
		return true
	}
	for _, s := range []string{i.ValorST, i.ValorSTRetido} {
		if d, err := decimal.NewFromString(strings.TrimSpace(s)); err == nil && d.IsPositive() {
			return true
		}
	}
	return false
}

// itemSemICMS805: CST 40/41 ou CSOSN 103/300/400, as demais exceções da RV 805.
func itemSemICMS805(i ICMS) bool {
	switch i.CST {
	case "40", "41":
		return true
	}
	switch i.CSOSN {
	case "103", "300", "400":
		return true
	}
	return false
}

// regrasNT confere as regras das NTs vigentes: rejeições 805, 750, 255 e 679/375.
func (v *validador) regrasNT(n Nota) {
	nfce := n.Modelo == 65
	v.intermediador(n)
	v.exclusivoIBSCBS(n)
	for _, e := range ValidarVinculosPagamento(n.VinculosPagamento) {
		v.add("%s", e)
	}
	v.icmsPrevisto(n)
	v.locais(n)

	// 805: NF-e com destinatário contribuinte isento (indIEDest 2) em UF da lista. A UF conferida é a do destinatário (a do
	// emitente, quando a nota não traz o endereço dele); basta um item com ST ou com CST 40/41 / CSOSN 103/300/400 para a SEFAZ aceitar.
	if n.Modelo == 55 && n.Destinatario != nil && n.Destinatario.IndicadorIE == 2 {
		uf := strings.ToUpper(strings.TrimSpace(n.UF))
		if e := n.Destinatario.Endereco; e != nil && strings.TrimSpace(e.UF) != "" {
			uf = strings.ToUpper(strings.TrimSpace(e.UF))
		}
		if ufsRejeicao805[uf] {
			excecao := false
			for _, it := range n.Itens {
				if itemComST(it.ICMS) || itemSemICMS805(it.ICMS) {
					excecao = true
					break
				}
			}
			if !excecao {
				v.add("Destinatário isento de inscrição estadual (indIEDest 2) em %s: a SEFAZ rejeita a NF-e (rejeição 805, NT 2025.001) quando nenhum item tem ICMS-ST nem CST 40/41 (CSOSN 103/300/400). Informe a inscrição estadual do destinatário (contribuinte) ou marque-o como não contribuinte (indIEDest 9), se for consumidor final.", uf)
			}
		}
	}

	// 750: NFC-e acima do limite exige o destinatário identificado (CPF, CNPJ ou identificação de estrangeiro).
	if nfce {
		if total, err := decimal.NewFromString(strings.TrimSpace(n.Totais.Nota)); err == nil && total.GreaterThan(limiteNFCeSemDestinatario) {
			if n.Destinatario == nil || strings.TrimSpace(n.Destinatario.Documento) == "" {
				v.add("A NFC-e de %s excede %s e exige o destinatário identificado (CPF ou CNPJ): a SEFAZ rejeita sem ele (rejeição 750, NT 2026.002). Informe o CPF/CNPJ do consumidor ou emita uma NF-e.", br.Reais(total), br.Reais(limiteNFCeSemDestinatario))
			}
		}
	}

	v.referenciasDevolucao(n)

	v.referenciasCupom(n)
}

func (v *validador) referenciasCupom(n Nota) {
	if n.Modelo != 55 || !vigeReferenciaCupom(n, false) {
		return
	}
	temNFCe := false
	for i, chave := range n.NFeReferenciadas {
		if len(chave) != 44 {
			continue
		}
		modelo := chave[20:22]
		temNFCe = temNFCe || modelo == "65"

		// BA02-35: as exceções são exclusivas desta regra (rejeição 679).
		if n.TipoOperacao != 1 || n.Finalidade == 2 || n.Finalidade == 4 {
			continue
		}
		var documento string
		switch {
		case modelo == "65":
			documento = "NFC-e"
		case modelo == "59":
			documento = "CF-e"
		case modelo == "55" && n.OrigensDFe[chave].TipoImpressao == 6 && vigeReferenciaCupom(n, true):
			documento = "NF-e com DANFE Simplificado Tipo 2"
		default:
			continue
		}
		v.add("Referência %d: a NF-e de saída referencia uma %s (rejeição 679, BA02-35, NT 2026.002). Revise a chave referenciada.", i+1, documento)
	}
	if !temNFCe || !vigeReferenciaCupom(n, true) {
		return
	}
	// I08-180: basta um item com CFOP de lançamento de cupom e uma NFC-e no cabeçalho.
	for i, it := range n.Itens {
		if it.CFOP == "5929" || it.CFOP == "6929" {
			v.add("Item %d: o CFOP %s de lançamento relativo a cupom fiscal não pode ser usado em NF-e com NFC-e referenciada (rejeição 375, I08-180, NT 2026.002). Revise o CFOP e a chave referenciada.", i+1, it.CFOP)
		}
	}
}

var cnpjIntermediador = regexp.MustCompile(`^[0-9A-Z]{12}[0-9]{2}$`)

// CFOPSemIndicadorIntermediador diz se o CFOP está na exceção da B25c-10 do MOC (5205-5207, 5251-5258 e 5301-5307): a nota só
// dispensa o indIntermed quando todos os itens têm CFOP assim.
func CFOPSemIndicadorIntermediador(cfop string) bool {
	if len(cfop) != 4 || cfop[0] != '5' {
		return false
	}
	n := cfop[1:]
	return n == "205" || n == "206" || n == "207" || (n >= "251" && n <= "258") || (n >= "301" && n <= "307")
}

// intermediador confere o indicador de intermediador (NT 2020.006, campos B25c e grupo YB01): indIntermed é obrigatório com indPres
// 1, 2, 3, 4 ou 9 em nota de saída normal (B25c-10, rejeição 434; salvo CFOP da exceção) e proibido com indPres 0 ou 5 (B25c-20,
// rejeição 435); o grupo infIntermed (CNPJ e identificador no intermediador) vai junto com indIntermed=1 e não pode existir sem ele.
// O motor barra isso antes de assinar.
func (v *validador) intermediador(n Nota) {
	comIndicador := n.Presenca == 1 || n.Presenca == 2 || n.Presenca == 3 || n.Presenca == 4 || n.Presenca == 9
	if n.IndIntermed == nil {
		if n.Intermediador != nil {
			v.add("O grupo do intermediador (infIntermed) só pode ser informado com o indicador de intermediador 1 (indIntermed).")
		}
		if comIndicador && n.TipoOperacao == 1 && n.Finalidade == 1 && len(n.Itens) > 0 {
			excecao := true
			for _, it := range n.Itens {
				if !CFOPSemIndicadorIntermediador(it.CFOP) {
					excecao = false
					break
				}
			}
			if !excecao {
				v.add("Informe o indicador de intermediador (indIntermed): a SEFAZ rejeita nota de saída normal com indPres %d sem ele (rejeição 434, B25c-10). Use 0 quando não houver intermediador.", n.Presenca)
			}
		}
		return
	}
	ind := *n.IndIntermed
	if ind != 0 && ind != 1 {
		v.add("O indicador de intermediador (indIntermed) deve ser 0 (sem intermediador) ou 1 (site ou plataforma de terceiros); informado: %d.", ind)
		return
	}
	if !comIndicador {
		v.add("O indicador de intermediador (indIntermed) não pode ser informado com indPres %d (rejeição 435, B25c-20): só é permitido com indPres 1, 2, 3, 4 ou 9.", n.Presenca)
	}
	if ind == 0 {
		if n.Intermediador != nil {
			v.add("Operação sem intermediador (indIntermed 0) não pode trazer o grupo do intermediador (infIntermed).")
		}
		return
	}
	if n.Intermediador == nil {
		v.add("Operação em site ou plataforma de terceiros (indIntermed 1) exige o CNPJ e o identificador do intermediador (infIntermed).")
		return
	}
	if !cnpjIntermediador.MatchString(n.Intermediador.CNPJ) {
		v.add("CNPJ do intermediador inválido: informe os 14 caracteres (12 numéricos ou letras maiúsculas e 2 dígitos verificadores).")
	}
	if t := utf8.RuneCountInString(strings.TrimSpace(n.Intermediador.IDCadastro)); t < 2 || t > 60 {
		v.add("O identificador do cadastro no intermediador (idCadIntTran) deve ter de 2 a 60 caracteres.")
	}
}
