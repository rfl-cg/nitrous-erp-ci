package financeiro

import (
	"context"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/integracoes"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
)

// Cobranças da maquininha que perderam o caminho normal: conexão que caiu, ordem que sumiu, conta que não existe mais.

const (
	msgConexaoCaiu  = "A conexão com o Mercado Pago foi interrompida antes do resultado. " + msgSemConfirmacao
	msgOrdemSumida  = "O Mercado Pago não encontra mais esta cobrança. " + msgSemConfirmacao
	msgSemLiberacao = "A conexão com o Mercado Pago foi interrompida antes da liberação do dinheiro:  confira no Mercado Pago e registre a baixa manualmente."
)

func conexaoMorta(estado string) bool { return estado == "reconectar" || estado == "desconectada" }

// soltarPoint leva para conferência (descartável por uma pessoa) o que só a conexão resolveria. id nil = todas dela.
func soltarPoint(ctx context.Context, tx pgx.Tx, conexao uuid.UUID, id *uuid.UUID) error {
	if _, err := tx.Exec(ctx, `UPDATE mp_point_cobrancas SET situacao = 'conferencia', motivo_revisao = $3, mensagem = $4, updated_at = now()
		WHERE conexao_id = $1 AND ($2::uuid IS NULL OR id = $2) AND (situacao = 'aberta' OR situacao = 'criando' AND (envio_ate IS NULL OR envio_ate < now()))`,
		conexao, id, revSemConfirmacao, msgConexaoCaiu); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE mp_point_cobrancas SET situacao = 'conferencia', motivo_revisao = $3, mensagem = $4, updated_at = now()
		WHERE conexao_id = $1 AND ($2::uuid IS NULL OR id = $2) AND situacao = 'paga' AND liberado_em IS NULL`, conexao, id, revLiberacao, msgSemLiberacao)
	return err
}

// cobrancasSemResultado recusa enquanto houver cobrança sem resultado na maquininha desta conexão; saida diz o que fazer.
func cobrancasSemResultado(ctx context.Context, tx pgx.Tx, conexao uuid.UUID, saida string) error {
	rows, err := tx.Query(ctx, `SELECT l.numero, p.valor FROM mp_point_cobrancas p JOIN lancamentos l ON l.id = p.lancamento_id
		WHERE p.conexao_id = $1 AND p.situacao IN ('criando', 'aberta') ORDER BY p.created_at LIMIT 20`, conexao)
	if err != nil {
		return err
	}
	var numero int64
	var valor decimal.Decimal
	var lista []string
	if _, err := pgx.ForEachRow(rows, []any{&numero, &valor}, func() error {
		lista = append(lista, "conta nº "+strconv.FormatInt(numero, 10)+" ("+br.Reais(valor)+")")
		return nil
	}); err != nil {
		return err
	}
	if len(lista) > 0 {
		return apperr.Conflict("Há cobrança sem resultado na maquininha: " + strings.Join(lista, ", ") + ". " + saida)
	}
	return nil
}

// desconectarPoint é a conferência antes de desconectar: com a conexão boa, cobrança sem resultado impede; caída, vai para conferência.
func desconectarPoint(ctx context.Context, tx pgx.Tx, conexao uuid.UUID, estado string) error {
	if !conexaoMorta(estado) {
		if err := cobrancasSemResultado(ctx, tx, conexao, "Conclua ou cancele antes de desconectar."); err != nil {
			return err
		}
	}
	return soltarPoint(ctx, tx, conexao, nil)
}

// trocarChavesSemContaPoint vale quando não se sabe se as chaves novas são da mesma conta: cobrança sem resultado impede a troca em
// qualquer estado. Só confere (o que já foi pago e espera liberação continua como está).
func trocarChavesSemContaPoint(ctx context.Context, tx pgx.Tx, conexao uuid.UUID) error {
	return cobrancasSemResultado(ctx, tx, conexao, "Conclua ou cancele antes de trocar as credenciais; com a conexão interrompida, «Desconectar» envia a cobrança para conferência.")
}

// ordemSumida trata o 404 de uma ordem conhecida: aberta há mais que o prazo vai para conferência; antes disso, tenta de novo.
func (s *Service) ordemSumida(ctx context.Context, con integracoes.ConexaoInfo, ordem string) (string, error) {
	out := "nao_encontrado"
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE mp_point_cobrancas SET situacao = 'conferencia', motivo_revisao = $3, mensagem = $4, updated_at = now()
			WHERE order_id = $1 AND conexao_id = $2 AND situacao = 'aberta' AND created_at < now() - make_interval(secs => $5)`,
			ordem, con.ID, revSemConfirmacao, msgOrdemSumida, mpPointOrfa.Seconds()); err != nil {
			return err
		}
		var revisao bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM mp_point_cobrancas WHERE order_id = $1 AND conexao_id = $2 AND situacao = 'conferencia')`, ordem, con.ID).Scan(&revisao); err != nil {
			return err
		}
		if revisao {
			out = "conferencia"
		}
		return nil
	})
	return out, err
}

// MPPointPendente é uma cobrança que ainda depende de alguém (ou do Mercado Pago), com a conta a que pertence.
type MPPointPendente struct {
	MPPointCobranca
	ContaNumero    int64  `json:"conta_numero"`
	ContaDescricao string `json:"conta_descricao"`
	ContaExcluida  bool   `json:"conta_excluida" doc:"A conta a receber foi excluída: o dinheiro precisa ser devolvido ou lançado"`
	// paga na maquininha, mas a conta recebeu baixa por outro caminho (boleto, Pix, à mão)
	ContaBaixadaPorFora bool `json:"conta_baixada_por_fora" doc:"Paga na maquininha e a conta já tem outra baixa: o dinheiro pode ter entrado duas vezes"`
}

// pointBaixadaPorFora: cobrança paga cuja conta tem uma baixa que não veio do repasse dela.
const pointBaixadaPorFora = `(situacao = 'paga'
	AND EXISTS (SELECT 1 FROM lancamento_baixas b WHERE b.lancamento_id = mp_point_cobrancas.lancamento_id AND b.estornada_em IS NULL AND NOT b.automatica)
	AND NOT EXISTS (SELECT 1 FROM cartao_parcelas cp WHERE cp.transacao_id = mp_point_cobrancas.transacao_id AND cp.baixa_id IS NOT NULL))`

// PendenciasPointMP lista as cobranças sem desfecho e as pagas de conta excluída, das lojas de quem pede. Exige financeiro.receber.ver.
func (s *Service) PendenciasPointMP(ctx context.Context) ([]MPPointPendente, error) {
	if err := perms.Require(ctx, permLanc(Receber, "ver")); err != nil {
		return nil, err
	}
	out := []MPPointPendente{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, todas, err := perms.Lojas(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+mpPointCols+`, l.numero, l.descricao, l.deleted_at IS NOT NULL, `+pointBaixadaPorFora+`
			FROM mp_point_cobrancas JOIN LATERAL (SELECT numero, descricao, deleted_at FROM lancamentos WHERE id = lancamento_id) l ON true
			WHERE (situacao IN ('criando', 'aberta', 'conferencia') OR situacao = 'paga' AND l.deleted_at IS NOT NULL OR `+pointBaixadaPorFora+`)
				AND ($1 OR loja_id = ANY($2))
			ORDER BY created_at DESC LIMIT 100`, todas, lojas)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, lerMPPointPendente)
		return err
	})
	return out, err
}
