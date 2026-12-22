package financeiro

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/perms"
)

// MP-04: saída para o dinheiro recebido por link que não vai virar baixa (devolvido por fora, conta já cancelada, baixado de outro
// jeito). Só registra o que a pessoa informou: não movimenta dinheiro nem baixa conta.

type MPResolverInput struct {
	Motivo string `json:"motivo" minLength:"1" maxLength:"300" doc:"O que foi feito com o dinheiro (ex.: devolvido em dinheiro ao cliente)"`
}

// MPLinkPendente é um link com dinheiro recebido e sem baixa, com a conta a que pertence.
type MPLinkPendente struct {
	MPLink
	ContaNumero    int64  `json:"conta_numero"`
	ContaDescricao string `json:"conta_descricao"`
	ContaExcluida  bool   `json:"conta_excluida"`
	ContaCancelada bool   `json:"conta_cancelada"`
}

// ResolverPagamentoLinkMP marca como resolvido o dinheiro sem baixa de um link. Exige financeiro.baixar e uma pessoa.
func (s *Service) ResolverPagamentoLinkMP(ctx context.Context, id uuid.UUID, in MPResolverInput) (MPLink, error) {
	if err := exigir(ctx, Receber, "baixar"); err != nil {
		return MPLink{}, err
	}
	if err := soPessoa(ctx, "Só uma pessoa, na tela, marca um pagamento como resolvido."); err != nil {
		return MPLink{}, err
	}
	motivo := strings.TrimSpace(in.Motivo)
	if motivo == "" {
		return MPLink{}, apperr.Invalid(map[string]string{"motivo": "Informe o que foi feito com o dinheiro."})
	}
	var out MPLink
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var loja, lanc uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT loja_id, lancamento_id FROM mp_cobrancas WHERE id = $1 AND situacao <> 'criando' FOR UPDATE`, id).Scan(&loja, &lanc); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound("Link de pagamento")
			}
			return err
		}
		if err := perms.RequireLoja(ctx, tx, loja); err != nil {
			return err
		}
		var quem *uuid.UUID
		if a := authctx.Atual(ctx).AtorID(); a != uuid.Nil {
			quem = &a
		}
		rows, err := tx.Query(ctx, `UPDATE mp_pagamentos p SET resolvido_em = now(), resolvido_por = $2, resolvido_motivo = $3, updated_at = now()
			FROM mp_cobrancas c WHERE c.id = p.cobranca_id AND c.id = $1 AND `+mpDinheiroSemBaixa+` RETURNING p.pagamento_id`, id, quem, motivo)
		if err != nil {
			return err
		}
		pags, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		if len(pags) == 0 {
			return apperr.Conflict("Este link não tem pagamento esperando baixa.")
		}
		if err := audit.Log(ctx, tx, "lancamento", lanc, "mp_pagamento_resolvido", map[string]any{"cobranca_id": id, "pagamentos": pags, "motivo": motivo}); err != nil {
			return err
		}
		out, err = s.obterMPLink(ctx, tx, id)
		return err
	})
	return out, err
}

// PendenciasLinkMP lista os links com dinheiro recebido e sem baixa, inclusive de contas canceladas ou excluídas, das lojas de quem
// pede. Exige financeiro.receber.ver.
func (s *Service) PendenciasLinkMP(ctx context.Context) ([]MPLinkPendente, error) {
	if err := perms.Require(ctx, permLanc(Receber, "ver")); err != nil {
		return nil, err
	}
	out := []MPLinkPendente{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, todas, err := perms.Lojas(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT c.id, l.numero, l.descricao, l.deleted_at IS NOT NULL, l.cancelado_em IS NOT NULL
			FROM mp_cobrancas c JOIN LATERAL (SELECT numero, descricao, deleted_at, cancelado_em FROM lancamentos WHERE id = c.lancamento_id) l ON true
			WHERE EXISTS (SELECT 1 FROM mp_pagamentos p WHERE p.cobranca_id = c.id AND `+mpDinheiroSemBaixa+`) AND ($1 OR c.loja_id = ANY($2))
			ORDER BY c.created_at DESC LIMIT 100`, todas, lojas)
		if err != nil {
			return err
		}
		var p MPLinkPendente
		var id uuid.UUID
		var ids []uuid.UUID
		if _, err := pgx.ForEachRow(rows, []any{&id, &p.ContaNumero, &p.ContaDescricao, &p.ContaExcluida, &p.ContaCancelada}, func() error {
			ids, out = append(ids, id), append(out, p)
			return nil
		}); err != nil {
			return err
		}
		for i, id := range ids {
			if out[i].MPLink, err = s.obterMPLink(ctx, tx, id); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}
