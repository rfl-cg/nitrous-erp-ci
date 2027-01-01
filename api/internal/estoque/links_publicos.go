package estoque

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/linkpublico"
	"nitrous/api/internal/platform/perms"
)

// PermLinkCotacao é quem gera e cancela o link de um fornecedor: quem envia a cotação.
const PermLinkCotacao = "estoque.cotacoes.editar"

// AlvoLink é o LINK-01 do link de resposta de um fornecedor na cotação: vê quem vê a cotação; gera e cancela quem a envia (editar),
// na loja e no escopo de registro da pessoa.
func (s *Service) AlvoLink() linkpublico.Alvo {
	return linkpublico.Alvo{Nome: "cotacao_fornecedor", Caminho: "/cotacoes/{id}/fornecedores/{fornecedor_id}", Rotulo: "cotação do fornecedor",
		Tipo: linkpublico.Cotacao,
		Conferir: func(ctx context.Context, tx pgx.Tx, id, fornecedor uuid.UUID, escrita bool) (linkpublico.Conferido, error) {
			exige := "estoque.cotacoes.ver"
			if escrita {
				exige = PermLinkCotacao
			}
			if err := perms.Require(ctx, exige); err != nil {
				return linkpublico.Conferido{}, err
			}
			if _, err := s.obterCotacao(ctx, tx, id); err != nil {
				return linkpublico.Conferido{}, err
			}
			if escrita {
				if err := acesso.ExigirRegistro(ctx, tx, acesso.DomCotacoes, acesso.OpEditar, id, ""); err != nil {
					return linkpublico.Conferido{}, err
				}
			}
			var linha uuid.UUID
			err := tx.QueryRow(ctx, `SELECT id FROM cotacao_fornecedores WHERE cotacao_id = $1 AND fornecedor_id = $2`, id, fornecedor).Scan(&linha)
			if errors.Is(err, pgx.ErrNoRows) {
				return linkpublico.Conferido{}, apperr.NotFound("Fornecedor da cotação")
			}
			if err != nil {
				return linkpublico.Conferido{}, err
			}
			endereco := s.link
			if acesso.CustoOculto(ctx) { // custo-58: a página do link mostra os preços que o fornecedor respondeu
				endereco = nil
			}
			return linkpublico.Conferido{ID: linha, Entidade: "cotacao", EntidadeID: id, URL: endereco}, nil
		}}
}
