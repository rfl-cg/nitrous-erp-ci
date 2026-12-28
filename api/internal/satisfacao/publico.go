package satisfacao

import (
	"context"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/limite"
	"nitrous/api/internal/platform/texto"
)

// PesquisaSatisfacaoPublica é o que o cliente vê pelo link: só o nome da loja e, se já respondeu, a nota dele. Nada de valores, itens ou
// custo da venda.
type PesquisaSatisfacaoPublica struct {
	Loja       string `json:"loja"`
	Respondida bool   `json:"respondida"`
	Nota       *int   `json:"nota,omitempty" doc:"A nota que o cliente deu, depois de responder"`
}

// RespostaSatisfacaoInput é o corpo da resposta pelo link.
type RespostaSatisfacaoInput struct {
	Nota       int    `json:"nota" minimum:"0" maximum:"10" doc:"0 (nada provável) a 10 (muito provável de recomendar)"`
	Comentario string `json:"comentario,omitempty" required:"false" maxLength:"1000" doc:"Opcional"`
}

// comoLink resolve o token do link e roda fn na empresa dele, com o principal «cliente (link)». Link inexistente, vencido ou de
// pesquisa ignorada dão o mesmo 404.
func (s *Service) comoLink(ctx context.Context, tok string, fn func(ctx context.Context, tx pgx.Tx, id uuid.UUID) error) error {
	var tenant, id uuid.UUID
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT tenant_id, id FROM app_link_pesquisa($1)`, hashToken(tok)).Scan(&tenant, &id)
	})
	if err != nil {
		return apperr.NotFound("Pesquisa")
	}
	ctx = authctx.With(ctx, authctx.Principal{TenantID: tenant, Nome: "Cliente (link)", Tipo: "cliente", Canal: "link"})
	return s.db.Tx(ctx, func(tx pgx.Tx) error { return fn(ctx, tx, id) })
}

func lerPublica(ctx context.Context, tx pgx.Tx, id uuid.UUID) (PesquisaSatisfacaoPublica, error) {
	var out PesquisaSatisfacaoPublica
	err := tx.QueryRow(ctx, `SELECT l.nome, p.estado = 'respondida', p.nota::int FROM pesquisas_satisfacao p JOIN lojas l ON l.id = p.loja_id WHERE p.id = $1`, id).
		Scan(&out.Loja, &out.Respondida, &out.Nota)
	return out, err
}

// PesquisaPorToken abre a pesquisa pelo link (sem login).
func (s *Service) PesquisaPorToken(ctx context.Context, tok string) (PesquisaSatisfacaoPublica, error) {
	var out PesquisaSatisfacaoPublica
	err := s.comoLink(ctx, tok, func(ctx context.Context, tx pgx.Tx, id uuid.UUID) (err error) {
		out, err = lerPublica(ctx, tx, id)
		return err
	})
	return out, err
}

func limparComentario(c string) string {
	c = strings.Map(func(r rune) rune {
		if (unicode.IsControl(r) && r != '\n') || unicode.Is(unicode.Cf, r) { // controle e formatação invisível (inversão de texto, largura zero)
			return -1
		}
		return r
	}, c)
	return strings.TrimSpace(c)
}

// Responder grava a resposta do cliente. Uma resposta por link: repetir a chamada (duplo clique, e-mail reaberto) devolve a
// resposta já gravada sem mudar nada. Nota de 0 a 6 publica «satisfacao.nota_baixa» (aviso no sino do gestor) na mesma transação.
func (s *Service) Responder(ctx context.Context, tok, remoto string, in RespostaSatisfacaoInput) (PesquisaSatisfacaoPublica, error) {
	if in.Nota < 0 || in.Nota > 10 {
		return PesquisaSatisfacaoPublica{}, apperr.Invalid(map[string]string{"nota": "Escolha uma nota de 0 a 10."})
	}
	if retry, ok := s.limite.Permitir("responder|" + limite.ChaveIP(remoto)); !ok {
		return PesquisaSatisfacaoPublica{}, apperr.TooManyRequests("Muitas tentativas. Tente novamente em instantes.", retry)
	}
	comentario := limparComentario(in.Comentario)
	var out PesquisaSatisfacaoPublica
	err := s.comoLink(ctx, tok, func(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
		var loja, pedido uuid.UUID
		var numero int64
		var vendedor *uuid.UUID
		err := tx.QueryRow(ctx, `UPDATE pesquisas_satisfacao SET estado = 'respondida', nota = $2, comentario = $3, respondida_em = now()
			WHERE id = $1 AND estado = 'enviada' RETURNING loja_id, pedido_id, vendedor_id`, id, in.Nota, comentario).Scan(&loja, &pedido, &vendedor)
		switch {
		case err == pgx.ErrNoRows: // já respondida: idempotente
		case err != nil:
			return err
		default:
			if err := audit.Log(ctx, tx, "pesquisa_satisfacao", id, "respondida", map[string]any{"nota": in.Nota}); err != nil {
				return err
			}
			if in.Nota <= NotaBaixaMax {
				if err := tx.QueryRow(ctx, `SELECT coalesce(numero_venda, 0) FROM pedidos WHERE id = $1`, pedido).Scan(&numero); err != nil {
					return err
				}
				carga := map[string]any{"id": id, "loja_id": loja, "pedido_id": pedido, "numero_venda": numero, "nota": in.Nota, "comentario": texto.Reticencias(comentario, 200)}
				if err := eventos.PublicarNaLoja(ctx, tx, eventos.SatisfacaoNotaBaixa, id, &loja, carga); err != nil {
					return err
				}
			}
		}
		out, err = lerPublica(ctx, tx, id)
		return err
	})
	return out, err
}
