package financeiro

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/perms"
)

// MP-04: saída para o dinheiro recebido por link que não vai virar baixa (devolvido por fora, conta já cancelada, baixado de outro
// jeito). Só registra o que a pessoa informou: não movimenta dinheiro nem baixa conta.

type MPResolverInput struct {
	Motivo     string   `json:"motivo" minLength:"1" maxLength:"300" doc:"O que foi feito com o dinheiro (ex.: devolvido em dinheiro ao cliente)"`
	Pagamentos []string `json:"pagamentos" nullable:"false" minItems:"1" maxItems:"100" doc:"Os pagamentos que a pessoa viu (recebidos[].pagamento_id). Se entrou ou saiu algum, 409 e nada é marcado"`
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
		// a trava da cobrança (acima) é a mesma do aviso: nada entra entre esta leitura e a marcação
		rows, err := tx.Query(ctx, `SELECT p.pagamento_id FROM mp_pagamentos p JOIN mp_cobrancas c ON c.id = p.cobranca_id WHERE c.id = $1 AND `+mpDinheiroSemBaixa+` ORDER BY p.pagamento_id COLLATE "C"`, id)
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
		vistos := slices.Clone(in.Pagamentos)
		slices.Sort(vistos)
		if !slices.Equal(slices.Compact(vistos), pags) {
			return apperr.Conflict("Os pagamentos deste link mudaram desde que a tela abriu. Confira os valores recebidos e marque de novo.")
		}
		if _, err := tx.Exec(ctx, `UPDATE mp_pagamentos SET resolvido_em = now(), resolvido_por = $3, resolvido_motivo = $4, updated_at = now()
			WHERE cobranca_id = $1 AND pagamento_id = ANY($2)`, id, pags, quem, motivo); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "lancamento", lanc, "mp_pagamento_resolvido", map[string]any{"cobranca_id": id, "pagamentos": pags, "motivo": motivo}); err != nil {
			return err
		}
		out, err = s.obterMPLink(ctx, tx, id)
		return err
	})
	return out, err
}

// PendenciasLinkMP lista, por página, os links com dinheiro recebido e sem baixa, inclusive de contas canceladas ou excluídas, das
// lojas de quem pede. Exige financeiro.receber.ver.
func (s *Service) PendenciasLinkMP(ctx context.Context, pagina, porPagina int) (httpapi.Page[MPLinkPendente], error) {
	out := httpapi.Page[MPLinkPendente]{Items: []MPLinkPendente{}, Page: max(pagina, 1), PerPage: porPagina}
	if out.PerPage <= 0 {
		out.PerPage = 30
	}
	out.PerPage = min(out.PerPage, 500)
	if err := perms.Require(ctx, permLanc(Receber, "ver")); err != nil {
		return out, err
	}
	const de = ` FROM mp_cobrancas c JOIN LATERAL (SELECT numero, descricao, deleted_at, cancelado_em FROM lancamentos WHERE id = c.lancamento_id) l ON true
		WHERE EXISTS (SELECT 1 FROM mp_pagamentos p WHERE p.cobranca_id = c.id AND ` + mpDinheiroSemBaixa + `) AND ($1 OR c.loja_id = ANY($2))`
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lojas, todas, err := perms.Lojas(ctx, tx)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*)`+de, todas, lojas).Scan(&out.Total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT c.id, l.numero, l.descricao, l.deleted_at IS NOT NULL, l.cancelado_em IS NOT NULL`+de+`
			ORDER BY c.created_at DESC, c.id LIMIT $3 OFFSET $4`, todas, lojas, out.PerPage, (out.Page-1)*out.PerPage)
		if err != nil {
			return err
		}
		var p MPLinkPendente
		var id uuid.UUID
		var ids []uuid.UUID
		if _, err := pgx.ForEachRow(rows, []any{&id, &p.ContaNumero, &p.ContaDescricao, &p.ContaExcluida, &p.ContaCancelada}, func() error {
			ids, out.Items = append(ids, id), append(out.Items, p)
			return nil
		}); err != nil {
			return err
		}
		for i, id := range ids {
			if out.Items[i].MPLink, err = s.obterMPLink(ctx, tx, id); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}
