package financeiro

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
)

// Contas lançadas por uma importação podem ser retiradas em bloco (desfazer a importação do GestãoClick) somente enquanto estão
// exatamente como entraram. «Como entraram» é: nenhuma linha alterada (updated_at igual ao created_at), nada ligado a elas (toda
// chave estrangeira para lancamentos, lida do catálogo do banco para que uma tabela nova também conte), sem anexo nem anotação e
// em período aberto. A exclusão é a mesma do Excluir.

// motivosDeVinculo dá o texto de cada tabela que aponta para o lançamento; as demais caem no texto geral.
var motivosDeVinculo = map[string]string{
	"lancamento_baixas":    "Tem baixa (ou baixa estornada).",
	"boletos":              "Tem boleto.",
	"boleto_envios":        "Tem boleto enviado.",
	"nota_envios":          "Já foi enviada ao cliente.",
	"cheques":              "Está ligada a um cheque.",
	"notas_servico":        "Está ligada a uma nota fiscal de serviço.",
	"adiantamentos":        "Está ligada a um adiantamento.",
	"comissao_fechamentos": "Está ligada a um fechamento de comissão.",
	"cartao_transacoes":    "Está ligada a uma transação de cartão.",
}

const motivoVinculado = "Está ligada a outro registro (cobrança, conciliação ou documento)."

// vinculosDe lista as colunas que apontam para lancamentos (menos o rateio, que nasce junto com o lançamento).
func vinculosDe(ctx context.Context, tx pgx.Tx) ([][2]string, error) {
	rows, err := tx.Query(ctx, `SELECT c.conrelid::regclass::text, a.attname FROM pg_constraint c
		JOIN LATERAL unnest(c.conkey) k(n) ON true JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = k.n
		WHERE c.contype = 'f' AND c.confrelid = 'lancamentos'::regclass AND a.attname <> 'tenant_id' AND c.conrelid <> 'lancamento_rateios'::regclass
		GROUP BY 1, 2 ORDER BY 1, 2`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) ([2]string, error) {
		var v [2]string
		err := r.Scan(&v[0], &v[1])
		return v, err
	})
}

// ImpedimentosDeDesfazerTx diz, para cada conta importada, por que ela não pode ser retirada (fora do mapa = pode). Só lê.
func (s *Service) ImpedimentosDeDesfazerTx(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	vinculos, err := vinculosDe(ctx, tx)
	if err != nil {
		return nil, err
	}
	var casos strings.Builder
	c := db.NovasCondicoes().ComArgs(ids)
	for _, v := range vinculos {
		motivo, ok := motivosDeVinculo[v[0]]
		if !ok {
			motivo = motivoVinculado
		}
		// os nomes vêm do catálogo do banco, já citados por regclass e por Sanitize
		casos.WriteString(` WHEN EXISTS (SELECT 1 FROM ` + v[0] + ` r WHERE r.` + pgx.Identifier{v[1]}.Sanitize() + ` = l.id) THEN ` + c.Param(motivo) + `::text`)
	}
	// x:ok sql: as tabelas e colunas vêm do catálogo do banco (pg_constraint), nunca do pedido; os textos vão em $n
	rows, err := tx.Query(ctx, `SELECT l.id, coalesce(CASE
			WHEN l.deleted_at IS NOT NULL THEN 'Excluída no Nitrous depois da importação: não é importada novamente.'
			WHEN l.cancelado_em IS NOT NULL THEN 'Cancelada no Nitrous.'`+casos.String()+`
			WHEN EXISTS (SELECT 1 FROM anexos a WHERE a.entidade = 'lancamento' AND a.entidade_id = l.id) THEN 'Tem anexo.'
			WHEN EXISTS (SELECT 1 FROM anotacoes n WHERE n.entidade = 'lancamento' AND n.entidade_id = l.id) THEN 'Tem anotação.'
			WHEN EXISTS (SELECT 1 FROM agenda_itens g WHERE g.origem_tipo = 'lancamento' AND g.origem_id = l.id AND g.deleted_at IS NULL) THEN 'Tem compromisso ou tarefa na agenda.'
			WHEN EXISTS (SELECT 1 FROM aprovacoes p WHERE p.tipo = 'pagamento' AND p.alvo_id = l.id) THEN 'Tem pedido de aprovação de pagamento.'
			WHEN l.updated_at <> l.created_at THEN 'Alterada no Nitrous depois da importação.'
			WHEN l.competencia <= (SELECT bloqueado_ate FROM periodo_bloqueios WHERE area = 'financeiro') THEN 'Competência em período financeiro fechado.'
		END, '') FROM lancamentos l WHERE l.id = ANY($1)`, c.Args...)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]string{}
	var id uuid.UUID
	var motivo string
	_, err = pgx.ForEachRow(rows, []any{&id, &motivo}, func() error {
		if motivo != "" {
			out[id] = motivo
		}
		return nil
	})
	return out, err
}

// TravarImportadasTx trava as contas antes da última conferência: baixa, cheque, boleto, anexo, anotação, agenda e aprovação
// gravados ao mesmo tempo esperam o fim da transação, e os que já estavam em andamento são vistos pela conferência seguinte.
func (s *Service) TravarImportadasTx(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT 1 FROM lancamentos WHERE id = ANY($1) ORDER BY id FOR UPDATE`, ids)
	return err
}

// ForaDoAcessoTx são as contas que a pessoa não pode ver (o escopo de registros do contas a receber).
func (s *Service) ForaDoAcessoTx(ctx context.Context, tx pgx.Tx, tipo string, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	out := map[uuid.UUID]bool{}
	d := acesso.DominioDoLancamento(tipo)
	if d == "" || len(ids) == 0 {
		return out, nil
	}
	visiveis, err := acesso.FiltrarRegistros(ctx, tx, d, acesso.OpVer, ids)
	if err != nil {
		return nil, err
	}
	ve := make(map[uuid.UUID]bool, len(visiveis))
	for _, id := range visiveis {
		ve[id] = true
	}
	for _, id := range ids {
		if !ve[id] {
			out[id] = true
		}
	}
	return out, nil
}

// ExcluirImportadoTx retira uma conta importada, com a permissão e as recusas do Excluir, na transação de quem chama.
func (s *Service) ExcluirImportadoTx(ctx context.Context, tx pgx.Tx, tipo string, id uuid.UUID) error {
	if err := exigir(ctx, tipo, "excluir"); err != nil {
		return err
	}
	if err := perms.Require(ctx, permLanc(tipo, "criar")); err != nil {
		return err
	}
	return excluirTx(ctx, tx, tipo, id)
}
