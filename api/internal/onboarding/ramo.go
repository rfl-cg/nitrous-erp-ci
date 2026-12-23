package onboarding

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
)

// ONB-02: o que as telas 6 a 9 tiram dos ramos e dos dados (docs/modulos/onboarding.md §6). O ramo só ordena e sugere.

// SugestoesRamo é o que as telas 7 (recebimento) e 9 (equipe) pré-marcam e sugerem para os ramos da empresa.
type SugestoesRamo struct {
	Formas       []string `json:"formas" doc:"Modalidades de forma de pagamento sugeridas para os ramos escolhidos (união; vazio sem ramo)"`
	Grupos       []string `json:"grupos" doc:"Chaves dos modelos de grupo sugeridos (GET /acesso/modelos), na ordem dos ramos"`
	FormasPadrao bool     `json:"formas_padrao" doc:"true: as formas de pagamento estão como nasceram com a empresa (nada editado, criado nem usado); só então as sugeridas vêm marcadas. false: a tela mostra o que está ativo e não troca nada sozinha"`
}

var sugestoesPorRamo = map[string]struct{ formas, grupos []string }{
	"varejo":    {[]string{"dinheiro", "pix", "cartao_credito", "cartao_debito"}, []string{"vendedor_interno", "financeiro", "estoquista", "gerente_loja"}},
	"atacado":   {[]string{"pix", "boleto", "transferencia"}, []string{"vendedor_interno", "fiscal", "estoquista", "supervisor_vendas"}},
	"externas":  {[]string{"pix", "boleto", "dinheiro"}, []string{"vendedor_externo", "supervisor_vendas", "estoquista", "financeiro"}},
	"ecommerce": {[]string{"pix", "cartao_credito"}, []string{"vendedor_interno", "estoquista", "financeiro"}},
	"servicos":  {[]string{"pix", "boleto", "cartao_credito"}, []string{"vendedor_interno", "financeiro", "gerente_loja"}},
}

// Sugestoes une o que cada ramo pede, sem repetir e na ordem canônica dos ramos.
func Sugestoes(segmentos []string) SugestoesRamo {
	out := SugestoesRamo{Formas: []string{}, Grupos: []string{}}
	for _, sg := range Segmentos {
		if !slices.Contains(segmentos, sg) {
			continue
		}
		for _, f := range sugestoesPorRamo[sg].formas {
			if !slices.Contains(out.Formas, f) {
				out.Formas = append(out.Formas, f)
			}
		}
		for _, g := range sugestoesPorRamo[sg].grupos {
			if !slices.Contains(out.Grupos, g) {
				out.Grupos = append(out.Grupos, g)
			}
		}
	}
	return out
}

// permPasso é a permissão do próprio service de cada passo, além de config.empresa: sem ela o passo aparece como
// «Pedir a quem administra» e não conta no progresso.
var permPasso = map[string]string{
	"receber": "financeiro.auxiliares.editar",
	"notas":   "fiscal.certificado.editar",
	"equipe":  "cadastros.funcionarios.criar",
}

func podePasso(p authctx.Principal, d def) bool {
	if d.pessoa {
		return true
	}
	if !p.Can(permEmpresa) {
		return false
	}
	perm, pede := permPasso[d.id]
	return !pede || p.Can(perm)
}

// dadosDoDiaADia calcula o «feito» das telas 6 a 9 pelo que já existe e diz se as formas de pagamento seguem as de fábrica.
func dadosDoDiaADia(ctx context.Context, tx pgx.Tx) (feitos map[string]bool, formasPadrao bool, err error) {
	var trouxe, conta, certificado, equipe bool
	err = tx.QueryRow(ctx, `SELECT
		EXISTS (SELECT 1 FROM importacoes WHERE status = 'concluida') OR EXISTS (SELECT 1 FROM migracoes WHERE status = 'concluida')
			OR EXISTS (SELECT 1 FROM migracao_gc_execucoes WHERE status = 'concluida'),
		EXISTS (SELECT 1 FROM contas_bancarias WHERE banco <> ''),
		EXISTS (SELECT 1 FROM fiscal_certificados),
		(SELECT count(*) FROM users WHERE ativo) > 1,
		NOT EXISTS (SELECT 1 FROM formas_pagamento WHERE updated_at <> created_at)
			AND (SELECT count(DISTINCT created_at) FROM formas_pagamento) <= 1
			-- «usou uma forma» não conta o apagado nem os dados de exemplo (DEMO-01): quem só experimentou segue no padrão
			AND NOT EXISTS (SELECT 1 FROM pedido_parcelas pp JOIN pedidos p ON p.id = pp.pedido_id
				WHERE pp.forma_id IS NOT NULL AND p.deleted_at IS NULL AND NOT EXISTS (SELECT 1 FROM dados_exemplo d WHERE d.pedido_id = p.id))
			AND NOT EXISTS (SELECT 1 FROM lancamentos l WHERE l.deleted_at IS NULL
				AND NOT EXISTS (SELECT 1 FROM dados_exemplo d WHERE d.lancamento_id = l.id OR (l.origem = 'venda' AND d.pedido_id = l.origem_id)))`).Scan(&trouxe, &conta, &certificado, &equipe, &formasPadrao)
	return map[string]bool{"dados": trouxe, "receber": conta, "notas": certificado, "equipe": equipe}, formasPadrao, err
}
