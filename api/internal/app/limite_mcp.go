package app

// limiteIPMCPPorMin é o teto por IP e por minuto do /mcp (SEG-14, auditoria L11). Fica bem acima do uso normal de um agente
// (cerca de 120 chamadas por minuto sem 429, medido em TestLimiteIPMCP) e abaixo de uma enxurrada de token inválido, que custa
// uma consulta ao banco por chamada.
const limiteIPMCPPorMin = 180

// tetosLimiteIP dá a um grupo de grupoLimitadoPorIP um teto diferente do padrão (NITROUS_LIMITE_IP_POR_MIN).
var tetosLimiteIP = map[string]int{"mcp": limiteIPMCPPorMin}

// Tetos dos grupos de /auth que um uso normal chama sem parar (SEG-41). São múltiplos do teto padrão, e não números fixos, para
// seguirem o NITROUS_LIMITE_IP_POR_MIN (o dev, a CI e o E2E sobem o padrão para 100000; um teto fixo derrubaria o E2E, que renova a
// sessão a cada carga de página do mesmo IP):
//   - auth-renovar (POST /auth/refresh): uma chamada por carga completa e por aba; uma empresa atrás de um NAT soma as abas de todos.
//     Padrão 30 → 300 por minuto. Um 429 aqui não derruba a sessão (a web trata como servidor indisponível e tenta de novo).
//   - auth-leve (logout, opções de entrada, planos do cadastro, canais de código): cada tela chama uma vez (a web guarda a resposta por 60 s). Padrão 30 → 120.
//   - webhooks-provedor (SEG-42: POST /publico/whatsapp/evolution, /publico/email/brevo-webhook, /publico/cobranca/asaas e, no MP-04, /publico/integracoes/mp-point): tráfego de máquina, em rajada, do
//     mesmo IP do provedor para todas as empresas. A Brevo em lote manda até 500 eventos por POST (maxEventosBrevo); um POST por
//     evento numa campanha grande chega a 20 por segundo. Padrão 30 → 1200 por minuto (20/s). Um 429 aqui perde `unsubscribed` e
//     `hard_bounce` (a supressão de e-mail) e mensagens do Assistente pelo WhatsApp. Não é exceção sem grupo: o segredo errado
//     continua barrado (401), mas um disparo de 401 de um IP só gastaria CPU à toa, então o teto fica, só que alto.
const (
	fatorTetoAuthRenovar      = 10
	fatorTetoAuthLeve         = 4
	fatorTetoWebhooksProvedor = 40
)

// tetosLimiteIPDe devolve os tetos por grupo para o teto padrão dado: o /mcp, os grupos de /auth e o dos webhooks de provedor acima.
func tetosLimiteIPDe(padrao int) map[string]int {
	m := make(map[string]int, len(tetosLimiteIP)+3)
	for g, v := range tetosLimiteIP {
		m[g] = v
	}
	m["auth-renovar"] = padrao * fatorTetoAuthRenovar
	m["auth-leve"] = padrao * fatorTetoAuthLeve
	m["webhooks-provedor"] = padrao * fatorTetoWebhooksProvedor
	return m
}
