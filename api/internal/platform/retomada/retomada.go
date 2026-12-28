// Package retomada é a regra única do «orçamento para retomar» (ORC-02): o orçamento aberto que passou de N dias sem movimento
// ou que vence em poucos dias. Quem precisa dela (a Agenda do vendedor, o aviso do sino na rotina diária de eventos e a consulta do
// MCP) monta a consulta com os mesmos pedaços de SQL daqui, para os três nunca discordarem. Nada é enviado ao cliente (regra 9).
//
// A configuração fica no JSON de vendas_config (vendas.ConfigVendas): retomar_ativo (padrão desligado), retomar_dias_sem_resposta (7)
// e retomar_antecedencia_dias (2).
package retomada

import (
	"strconv"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/authctx"
)

// Padrões da configuração.
const (
	DiasPadrao         = 7
	AntecedenciaPadrao = 2
	// JanelaAviso é por quantos dias, depois do dia em que o orçamento ficou parado, o sino ainda avisa (a marca de idempotência vale até lá).
	JanelaAviso = 30
)

// Motivos de um orçamento entrar na lista.
const (
	SemResposta = "sem_resposta"
	Vencendo    = "vencendo"
)

// Juncoes são os JOINs sobre «pedidos p» para o «hoje» dado (uma expressão SQL de data, como «$3::date» ou «@dia::date»): a
// configuração da empresa (só entram empresas com a rotina ligada), a situação do orçamento e o vendedor. Expõem rc.dias, rc.antec,
// rs (situação), rf (funcionário) e rg.parado, rg.vence, rg.motivo.
func Juncoes(hoje string) string {
	return `
	JOIN LATERAL (SELECT coalesce(nullif(v.config->>'retomar_dias_sem_resposta', '')::int, ` + strconv.Itoa(DiasPadrao) + `) AS dias,
			coalesce(nullif(v.config->>'retomar_antecedencia_dias', '')::int, ` + strconv.Itoa(AntecedenciaPadrao) + `) AS antec
		FROM vendas_config v WHERE v.tenant_id = p.tenant_id AND coalesce((v.config->>'retomar_ativo')::boolean, false)) rc ON true
	LEFT JOIN situacoes_pedido rs ON rs.id = p.situacao_orcamento_id
	LEFT JOIN funcionarios rf ON rf.id = p.vendedor_id
	CROSS JOIN LATERAL (SELECT (p.updated_at AT TIME ZONE 'America/Sao_Paulo')::date + rc.dias AS parado,
			p.validade_ate - rc.antec AS vence) rg0
	CROSS JOIN LATERAL (SELECT rg0.parado AS parado, rg0.vence AS vence,
			CASE WHEN ` + hoje + ` >= rg0.parado THEN '` + SemResposta + `'
			     WHEN rg0.vence IS NOT NULL AND ` + hoje + ` >= rg0.vence AND ` + hoje + ` <= p.validade_ate THEN '` + Vencendo + `' END AS motivo) rg`
}

// Onde é a condição: orçamento aberto (não perdido, não excluído, com situação que ainda permite edição e não cancela: Cancelado e
// Aprovado saem) e com motivo para retomar. O orçamento que virou venda deixa de ser etapa «orcamento» e some sozinho. A situação
// «Cancelado» de fábrica permite edição: o que a tira da lista é a marca cancela (migration 1120).
const Onde = `p.etapa = 'orcamento' AND p.deleted_at IS NULL AND p.motivo_perda_id IS NULL
	AND (rs.id IS NULL OR (rs.permite_edicao AND NOT rs.cancela)) AND rg.motivo IS NOT NULL`

// Vendedor é o usuário a quem o orçamento pertence: o do vendedor escolhido ou, sem vendedor, o de quem o criou.
const Vendedor = `coalesce(rf.user_id, p.created_by)`

// Dono é a pessoa dona da lista: o usuário, ou o criador da chave de API (a mesma regra da Agenda). Nil se não houver.
func Dono(p authctx.Principal) uuid.UUID {
	if p.LojasDe != uuid.Nil {
		return p.LojasDe
	}
	return p.UserID
}

// Donos são os vendedores cujos orçamentos entram: só a própria pessoa e, no escopo «Equipe», as escolhidas (vazio: todos).
func Donos(dono uuid.UUID, equipe bool, escolhidas []uuid.UUID) []uuid.UUID {
	if equipe {
		return escolhidas
	}
	return []uuid.UUID{dono}
}

// DoVendedor é a condição de dono; ph é o parâmetro com os usuários (ex.: «$3»).
func DoVendedor(ph string) string { return Vendedor + " = ANY(" + ph + ")" }

// UltimoDiaAviso é o último dia em que o sino ainda avisa deste orçamento (a marca de idempotência vale até lá).
func UltimoDiaAviso() string {
	return `CASE rg.motivo WHEN '` + Vencendo + `' THEN p.validade_ate ELSE rg.parado + ` + strconv.Itoa(JanelaAviso) + ` END`
}
