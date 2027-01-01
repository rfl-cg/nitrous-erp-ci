package notas

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/perms"
)

// NotaDaSituacao é chamada por Vendas quando uma venda entra numa situação com a automação "Nota de produtos":
// gera a NF-e da venda e, se emitir, envia à SEFAZ. Nunca desfaz a venda: o que não deu certo volta em texto (aviso)
// e a nota fica «Rejeitada» (editável) com o motivo, para o usuário corrigir em Fiscal.
func (s *Service) NotaDaSituacao(ctx context.Context, pedidoID uuid.UUID, emitir bool) string {
	if err := perms.Require(ctx, "fiscal.notas.criar"); err != nil {
		if e, ok := apperr.As(err); ok && e.Code == perms.CodigoServicoNaoContratado { // SAAS-03: o motivo verdadeiro, não «sem permissão»
			return "A venda foi mantida e a NF-e não foi gerada. " + e.Msg
		}
		return "Você não tem permissão para gerar notas fiscais: a venda foi mantida e a NF-e não foi gerada."
	}
	if emitir {
		if err := perms.Require(ctx, "fiscal.notas.emitir"); err != nil {
			emitir = false
		}
	}
	nota, err := s.GerarDeVenda(ctx, NFe, pedidoID)
	if err != nil {
		if e, ok := apperr.As(err); ok && e.Kind == apperr.KindConflict {
			// Já existe NF-e desta venda: se ainda não foi emitida, emite a existente.
			var id uuid.UUID
			var status string
			var numero int64
			qerr := s.db.Tx(ctx, func(tx pgx.Tx) error {
				return tx.QueryRow(ctx, `SELECT id, status, numero FROM notas_fiscais WHERE pedido_id = $1 AND modelo = 55 AND deleted_at IS NULL AND status IN ('rascunho','rejeitada') AND contingencia_substituta_id IS NULL LIMIT 1`, pedidoID).Scan(&id, &status, &numero)
			})
			if qerr != nil || !emitir {
				return ""
			}
			return s.emitirDaVenda(ctx, id, numero)
		}
		return "A venda foi mantida, mas a NF-e não foi gerada: " + mensagemDe(err)
	}
	if !emitir {
		return ""
	}
	return s.emitirDaVenda(ctx, nota.ID, nota.Numero)
}

func mensagemDe(err error) string {
	if e, ok := apperr.As(err); ok {
		if len(e.Fields) > 0 {
			return e.Error()
		}
		return e.Msg
	}
	return "falha inesperada."
}

func (s *Service) emitirDaVenda(ctx context.Context, id uuid.UUID, numero int64) string {
	n, err := s.Emitir(ctx, NFe, id)
	if err != nil {
		msg := mensagemDe(err)
		// Falha antes do envio: a nota fica rejeitada, com o motivo, para o usuário corrigir (como uma rejeição da SEFAZ).
		s.rejeitarPorFalha(ctx, id, msg, "situacao_da_venda")
		return fmt.Sprintf("A venda foi mantida, mas a NF-e nº %d não foi emitida: %s Corrija a nota em Fiscal › NF-e e emita novamente.", numero, msg)
	}
	if n.Status == "rejeitada" || n.Status == "denegada" {
		return fmt.Sprintf("A venda foi mantida, mas a NF-e nº %d foi %s pela SEFAZ: %s", n.Numero, map[string]string{"rejeitada": "rejeitada", "denegada": "denegada"}[n.Status], n.Motivo)
	}
	return ""
}

// rejeitarPorFalha deixa a nota rascunho como «Rejeitada» com o motivo quando a emissão falhou antes do envio à SEFAZ.
// Não mexe em nota com envio incerto: essa é consultada na próxima tentativa.
func (s *Service) rejeitarPorFalha(ctx context.Context, id uuid.UUID, msg, origem string) {
	bg := context.WithoutCancel(ctx) // a gravação sobrevive ao cliente que desconectou: tudo dentro da transação usa o bg
	_ = s.db.TxRegistrando(bg, "fiscal.nota.rejeitar_por_falha", func(tx pgx.Tx) error {
		tag, e := tx.Exec(bg, `UPDATE notas_fiscais SET status = 'rejeitada', motivo = $2, updated_at = now() WHERE id = $1 AND status = 'rascunho' AND emissao_incerta = false`, id, limpa(msg, 500))
		if e != nil || tag.RowsAffected() == 0 {
			return e
		}
		return audit.Log(bg, tx, "nota_fiscal", id, "rejeitada", map[string]any{"origem": origem, "motivo": msg})
	})
}
