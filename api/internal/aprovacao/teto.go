package aprovacao

// tetos-57 (L8): os tetos acumulados (pagamentos no dia e compras no mês, PERM-12) também se liberam pela alçada. O pedido nasce quando o
// documento passaria do teto de quem pede (ou do comprador) e guarda qual teto e em que dia ou mês vale. A gravação trava a aprovação
// antes de escrever (ComTeto), com o documento ainda como quem aprovou viu, e a regra do teto a gasta se precisar (TetoAprovado): uma
// aprovação, uma operação, no período dela, até o valor visto. O teto máximo continua sem liberação, e quem aprovou não usa a própria
// aprovação.

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/acesso/consumo"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// tetoPedido é o teto que um pedido de aprovação libera; chave vazia = nenhum.
type tetoPedido struct {
	chave string
	// comprador, no teto de compras, é o dono da compra: ele também não aprova o próprio excesso.
	comprador *uuid.UUID
}

func tetoLigado(ctx context.Context, chave string) bool {
	return acesso.ModoDaChave(authctx.Atual(ctx).AcessoModos, chave) == acesso.ModoAtivo
}

// tetoDoPedido diz se o documento, gravado como está por «quem», passaria de um teto acumulado. desembolso é o que sairia num pagamento
// quando passa do saldo (juros, multa, tarifa); zero = o saldo.
func tetoDoPedido(ctx context.Context, tx pgx.Tx, tipo Tipo, loja, id, quem uuid.UUID, desembolso decimal.Decimal) (tetoPedido, error) {
	var chave string
	var falta decimal.Decimal
	var comprador *uuid.UUID
	var err error
	switch {
	case tipo == Compra && tetoLigado(ctx, consumo.ComprasMes):
		chave = consumo.ComprasMes
		// só a compra que ainda não conta no teto: a que já lança ou já recebeu não cresce sem mudar de conteúdo
		err = tx.QueryRow(ctx, `SELECT c.total, coalesce(c.comprador_id, k.created_by, c.created_by) FROM compras c
			JOIN situacoes_compra s ON s.id = c.situacao_id LEFT JOIN api_keys k ON k.id = c.created_by
			WHERE c.id = $1 AND c.deleted_at IS NULL AND s.lancamento = 'nao'
				AND NOT EXISTS (SELECT 1 FROM compra_recebimentos r WHERE r.compra_id = c.id AND r.estornado_em IS NULL)`, id).Scan(&falta, &comprador)
	case tipo == Pagamento && tetoLigado(ctx, consumo.PagamentosDia):
		chave = consumo.PagamentosDia
		// o que ainda falta sair: o saldo da conta a pagar, o da compra que ainda não lançou o financeiro ou o do crédito do cliente
		err = tx.QueryRow(ctx, `SELECT saldo FROM (
				SELECT l.valor + l.juros - l.desconto - coalesce((SELECT sum(b.valor) FROM lancamento_baixas b WHERE b.lancamento_id = l.id AND b.estornada_em IS NULL), 0) AS saldo
					FROM lancamentos l WHERE l.id = $1 AND l.tipo = 'pagar' AND l.transferencia_id IS NULL AND l.deleted_at IS NULL AND l.cancelado_em IS NULL
				UNION ALL SELECT c.total FROM compras c JOIN situacoes_compra s ON s.id = c.situacao_id
					WHERE c.id = $1 AND c.deleted_at IS NULL AND s.lancamento IN ('nao', 'estoque')
				UNION ALL SELECT c.valor - coalesce((SELECT sum(b.valor) FROM lancamento_baixas b WHERE b.credito_id = c.id AND b.estornada_em IS NULL), 0)
						- coalesce((SELECT sum(d.valor) FROM credito_devolucoes d WHERE d.credito_id = c.id AND d.desfeita_em IS NULL), 0)
					FROM creditos_cliente c WHERE c.id = $1 AND c.cancelado_em IS NULL) x`, id).Scan(&falta)
		if err == nil && falta.IsPositive() && desembolso.GreaterThan(falta) {
			falta = desembolso
		}
	default:
		return tetoPedido{}, nil
	}
	if err == pgx.ErrNoRows {
		return tetoPedido{}, nil
	}
	if err != nil {
		return tetoPedido{}, err
	}
	pessoas := []uuid.UUID{quem}
	if comprador != nil && *comprador != quem {
		pessoas = append(pessoas, *comprador)
	}
	for _, u := range pessoas {
		passa, err := consumo.Faltaria(ctx, tx, u, loja, chave, falta)
		if err != nil {
			return tetoPedido{}, err
		}
		if passa {
			return tetoPedido{chave: chave, comprador: comprador}, nil
		}
	}
	return tetoPedido{}, nil
}

// marcarTeto grava no pedido recém-criado o teto que ele libera e o prende ao documento e ao período: vence no fim do dia ou do mês.
func marcarTeto(ctx context.Context, tx pgx.Tx, id uuid.UUID, t tetoPedido) error {
	periodo, falta := consumo.PeriodoAtual(t.chave)
	_, err := tx.Exec(ctx, `UPDATE aprovacoes SET teto_chave = $2, teto_periodo = $3::text::date, teto_fim = now() + make_interval(secs => $4),
			expira_em = least(coalesce(expira_em, 'infinity'), now() + make_interval(secs => $4)),
			fluxo = coalesce(fluxo, '{}'::jsonb), hash_alvo = coalesce(hash_alvo, app_hash_aprovacao_v2(tipo, alvo_id)),
			beneficiario_id = coalesce($5, beneficiario_id) WHERE id = $1`, id, t.chave, periodo, falta.Truncate(time.Second).Seconds(), t.comprador)
	return err
}

// aprovadoParaTeto diz se já há aprovação de teto, ainda sem uso e no período de agora, para o documento nesse valor.
func aprovadoParaTeto(ctx context.Context, tx pgx.Tx, tipo Tipo, alvo uuid.UUID, chave string, valor decimal.Decimal) (ok bool, err error) {
	periodo, _ := consumo.PeriodoAtual(chave)
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM aprovacoes WHERE tipo = $1 AND alvo_id = $2 AND estado = 'aprovada' AND teto_chave = $3
			AND teto_periodo = $4::text::date AND teto_usada_em IS NULL AND consumida_em IS NULL AND expira_em > now() AND app_hash_confere(hash_alvo, tipo, alvo_id)
			AND valor >= $5::numeric)`, string(tipo), alvo, chave, periodo, valor.String()).Scan(&ok)
	return ok, err
}

type reservaTeto struct {
	id    uuid.UUID
	chave string
}

type chaveReservas struct{}

// ComTeto trava as aprovações de teto do documento que ainda valem para o conteúdo dele de agora. Chame depois de travar o documento
// e antes de gravar: é o que a gravação liberada por TetoAprovado pode gastar.
func ComTeto(ctx context.Context, tx pgx.Tx, alvo uuid.UUID) (context.Context, error) {
	if !tetoLigado(ctx, consumo.PagamentosDia) && !tetoLigado(ctx, consumo.ComprasMes) {
		return ctx, nil
	}
	rows, err := tx.Query(ctx, `SELECT id, teto_chave FROM aprovacoes WHERE alvo_id = $1 AND teto_chave IS NOT NULL AND teto_usada_em IS NULL
		AND estado = 'aprovada' AND consumida_em IS NULL AND expira_em > now() AND app_hash_confere(hash_alvo, tipo, alvo_id) ORDER BY id FOR UPDATE`, alvo)
	if err != nil {
		return ctx, err
	}
	novas, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (reservaTeto, error) {
		var x reservaTeto
		return x, r.Scan(&x.id, &x.chave)
	})
	if err != nil || len(novas) == 0 {
		return ctx, err
	}
	antes, _ := ctx.Value(chaveReservas{}).([]reservaTeto)
	return context.WithValue(ctx, chaveReservas{}, append(slices.Clone(antes), novas...)), nil
}

// TetoAprovado é o consumo.Documento.Aprovada: gasta a aprovação travada por ComTeto que cobre o teto, o período e o valor do documento
// como ficou gravado. «quem» é quem consome o teto: quem aprovou não usa a própria aprovação. A alçada, se gastou a mesma aprovação
// nesta mesma transação, não impede.
func TetoAprovado(ctx context.Context, tx pgx.Tx, chave, periodo string, quem uuid.UUID, valor decimal.Decimal) (string, bool, error) {
	reservas, _ := ctx.Value(chaveReservas{}).([]reservaTeto)
	for _, r := range reservas {
		if r.chave != chave {
			continue
		}
		var por string
		err := tx.QueryRow(ctx, `UPDATE aprovacoes a SET teto_usada_em = now(), consumida_em = coalesce(a.consumida_em, now()), estado = 'consumida'
			WHERE a.id = $1 AND a.teto_usada_em IS NULL AND a.teto_periodo = $2::text::date AND a.valor >= $3::numeric
				AND (a.consumida_em IS NULL OR a.consumida_em = now()) AND a.decisor_id IS DISTINCT FROM $4
				AND NOT EXISTS (SELECT 1 FROM aprovacao_votos v WHERE v.aprovacao_id = a.id AND v.usuario_id = $4 AND v.aprovado)
			RETURNING coalesce(a.decisor_nome, '')`, r.id, periodo, valor.String(), quem).Scan(&por)
		if err == pgx.ErrNoRows {
			continue
		}
		if err != nil {
			return "", false, err
		}
		return por, true, nil
	}
	return "", false, nil
}

// FaltaNoTeto anota no pedido de código do gerente, vindo de um teto, o documento em que dá para pedir a aprovação remota.
func FaltaNoTeto(err error, alvo uuid.UUID, tipo Tipo) error {
	e, ok := apperr.As(err)
	if !ok || e.Code != apperr.CodigoGerenteExigido {
		return err
	}
	const dica = " Ou peça a aprovação de quem tem alçada, no documento salvo."
	if !strings.HasSuffix(e.Fields["codigo_gerente"], dica) { // o pagamento no ato da compra passa aqui pela conta e pela compra
		e.Fields["codigo_gerente"] += dica
	}
	return ComDocumento(err, alvo, tipo)
}
