package notas

import "time"

// Aviso da virada de 2027 (V27-02) para quem administra os impostos: o que a loja precisa ligar e até quando. Não bloqueia nada e não
// muda a configuração: ligar o «Emitir» é sempre uma decisão do administrador. Fontes: LC 214/2025; Atos Conjuntos RFB/CGIBS nº 4 e
// nº 7/2026 (datas da obrigatoriedade); NT 2025.002-RTC v1.61, regra UB12-10 (rejeição 1115: homologação desde 01/07/2026 para CRT 3,
// produção em implantação futura).

const (
	viradaNormal  = "Virada de 2027: esta loja é do regime normal e não está em «Emitir» no IBS e CBS, então a NF-e e a NFC-e saem sem eles. O destaque é obrigatório por lei desde 2026 e, "
	viradaNormalM = "A SEFAZ recusa essa nota em homologação (rejeição 1115); em produção ainda não há data para recusar, mas a obrigação vale. "
	viradaMudar   = "quem administra os impostos deve alterar para «Emitir» em Fiscal › Impostos e certificado › Configurações e conferir as regras de tributação."

	avisoViradaNormal       = viradaNormal + "de 1º/01/2027 em diante, a CBS (10,4%) e o IBS (0,1%) passam a ser cobrados. " + viradaNormalM + "Prazo: até 31/12/2026, " + viradaMudar
	avisoViradaNormalDepois = viradaNormal + "desde 1º/01/2027, a CBS (10,4%) e o IBS (0,1%) são cobrados. " + viradaNormalM + "Altere a configuração agora: " + viradaMudar

	viradaSimplesMudar       = "quem administra os impostos deve alterar para «Emitir» em IBS e CBS e informar as alíquotas do PGDAS e a atividade em Fiscal › Impostos e certificado › Configurações."
	avisoViradaSimples       = "Virada de 2027: no Simples Nacional o IBS e a CBS passam a ser obrigatórios na NF-e e na NFC-e em 1º/03/2027. Antes disso, " + viradaSimplesMudar
	avisoViradaSimplesDepois = "Virada de 2027: no Simples Nacional o IBS e a CBS são obrigatórios na NF-e e na NFC-e desde 1º/03/2027. Altere a configuração agora: " + viradaSimplesMudar

	avisoViradaPGDAS   = "Virada de 2027: a partir de 1º/01/2027 a nota desta loja inclui o IBS e a CBS do Simples. Informe as alíquotas efetivas do PGDAS (IBS e CBS) em Fiscal › Impostos e certificado › Configurações: sem elas a nota não pode ser emitida."
	avisoViradaRegular = "Virada de 2027: esta loja é do Simples e recolhe o IBS e a CBS pelo regime regular. O Nitrous ainda não preenche o IBS e a CBS na nota dessa loja: a NF-e e a NFC-e saem sem eles, mesmo em «Emitir»."

	viradaSublimite            = "Virada de 2027: no Simples com excesso de sublimite (CRT 2), a partir de 2027 o IBS é pago fora do Simples e a nota o inclui, junto com a CBS do Simples; "
	viradaSublimiteMudar       = "quem administra os impostos deve alterar para «Emitir» em IBS e CBS e informar a alíquota de CBS do PGDAS e a atividade em Fiscal › Impostos e certificado › Configurações."
	avisoViradaSublimite       = viradaSublimite + "a obrigação começa em 1º/03/2027. Antes disso, " + viradaSublimiteMudar
	avisoViradaSublimiteDepois = viradaSublimite + "é obrigatório desde 1º/03/2027. Altere a configuração agora: " + viradaSublimiteMudar
	avisoViradaSublimCBS       = "Virada de 2027: informe a alíquota efetiva da CBS do PGDAS em Fiscal › Impostos e certificado › Configurações: sem ela a nota desta loja (excesso de sublimite) não pode ser emitida a partir de 1º/01/2027."
)

// obrigacaoSimples é quando o IBS e a CBS passam a ser obrigatórios na nota do Simples (Ato Conjunto RFB/CGIBS nº 4, alterado pelo nº 7).
var obrigacaoSimples = time.Date(2027, 3, 1, 0, 0, 0, 0, brt)

// avisosVirada é o que a loja ainda precisa fazer para 2027; vazio quando está pronta. O texto de quem ainda não mudou segue a data.
func avisosVirada(c FiscalConfig, hoje time.Time) []string {
	emitir := c.IBSCBSModo == modoEmitir
	simples := c.CRT == 1 || c.CRT == 4
	switch {
	case c.CRT == 3 && !emitir:
		if hoje.In(brt).Year() >= 2027 {
			return []string{avisoViradaNormalDepois}
		}
		return []string{avisoViradaNormal}
	case (simples || c.CRT == 2) && c.IBSCBSRegime != nil && *c.IBSCBSRegime == 1:
		return []string{avisoViradaRegular}
	case c.CRT == 2 && !emitir:
		if !hoje.Before(obrigacaoSimples) {
			return []string{avisoViradaSublimiteDepois}
		}
		return []string{avisoViradaSublimite}
	case c.CRT == 2 && c.IBSCBSSNPCBS == "":
		return []string{avisoViradaSublimCBS}
	case simples && !emitir:
		if !hoje.Before(obrigacaoSimples) {
			return []string{avisoViradaSimplesDepois}
		}
		return []string{avisoViradaSimples}
	case c.CRT == 1 && (c.IBSCBSSNPIBS == "" || c.IBSCBSSNPCBS == ""):
		return []string{avisoViradaPGDAS}
	}
	return nil
}

// problemasVirada é o mesmo aviso no «Conferir antes de emitir»; na homologação do regime normal cita a rejeição que a SEFAZ devolve.
func problemasVirada(c FiscalConfig, ambiente int, hoje time.Time) []ProblemaConferencia {
	var out []ProblemaConferencia
	for _, m := range avisosVirada(c, hoje) {
		p := ProblemaConferencia{Regra: "virada_2027", Gravidade: gravAviso, Campo: "itens", Mensagem: m,
			Correcao: "Ajuste em Fiscal › Impostos e certificado › Configurações e salve a nota novamente.",
			Fonte:    "LC 214/2025; Atos Conjuntos RFB/CGIBS nº 4 e nº 7/2026; NT 2025.002-RTC v1.61 (UB12-10)"}
		if (m == avisoViradaNormal || m == avisoViradaNormalDepois) && ambiente == 2 {
			p.CStat = 1115
		}
		out = append(out, p)
	}
	return out
}

const avisoComplementarDe2026 = "Nota complementar de operação até 31/12/2026: para ela a lei mantém PIS e Cofins e não cobra CBS (LC 214, art. 408, §1º). O Nitrous calcula pelas regras da data de hoje: confira os impostos antes de emitir."

// complementarDe2026 diz se a nota de 2027 complementa uma nota de 2026 ou de antes (o ano está nas posições 3 e 4 da chave).
func complementarDe2026(n NotaFiscal) bool {
	if n.Finalidade != 2 || n.Emissao.In(brt).Year() < 2027 {
		return false
	}
	for _, chave := range n.NFeReferenciadas {
		if len(chave) == 44 && chave[2:4] < "27" {
			return true
		}
	}
	return false
}
