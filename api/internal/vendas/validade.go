package vendas

import (
	"context"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/perms"
)

// OE-04: validade do orçamento em data (a validade em texto livre continua) e motivo de perda.
// O orçamento vencido ganha selo e filtro, mas a situação não muda sozinha.

// MotivoPerda é um motivo da lista da empresa para orçamento perdido ou cancelado.
type MotivoPerda struct {
	ID           uuid.UUID `json:"id"`
	Nome         string    `json:"nome"`
	EmUso        int       `json:"em_uso" doc:"Orçamentos que usam este motivo"`
	AtualizadoEm time.Time `json:"atualizado_em"`
}

type MotivoPerdaInput struct {
	edicao.Precondicao
	Nome string `json:"nome" minLength:"1" maxLength:"60"`
}

type MotivoPerdaDocInput struct {
	edicao.Precondicao
	MotivoID *uuid.UUID `json:"motivo_id,omitempty" required:"false" doc:"Vazio remove o motivo"`
}

// validadeDoPedido preenche a validade em data, o selo de vencido e o motivo de perda do pedido.
func validadeDoPedido(ctx context.Context, tx pgx.Tx, p *Pedido) error {
	var ate *time.Time
	var motivo *uuid.UUID
	var nome *string
	err := tx.QueryRow(ctx, `SELECT p.validade_ate, p.motivo_perda_id, m.nome FROM pedidos p LEFT JOIN motivos_perda m ON m.id = p.motivo_perda_id WHERE p.id = $1`, p.ID).Scan(&ate, &motivo, &nome)
	if err != nil {
		return err
	}
	p.MotivoPerdaID = motivo
	if nome != nil {
		p.MotivoPerda = *nome
	}
	if ate == nil {
		p.ValidadeAte, p.VenceEmDias, p.Vencido = "", nil, false
		return nil
	}
	p.ValidadeAte = ate.Format("2006-01-02")
	if p.NumeroVenda != nil { // já virou venda: a validade do orçamento não vale mais
		return nil
	}
	hoje := br.HojeData()
	dias := int(ate.Sub(hoje).Hours() / 24)
	p.VenceEmDias = &dias
	p.Vencido = dias < 0
	return nil
}

// resolverValidade devolve a validade em data a gravar: a informada; ou, num orçamento novo sem nenhuma validade
// (nem texto), a data do orçamento mais os dias da configuração (0 = não preenche).
func resolverValidade(f apperr.Fields, in PedidoInput, antes *Pedido, dataDoc *time.Time, dias int) *time.Time {
	if in.ValidadeAte == nil && antes != nil { // omitido na edição: mantém a validade que o orçamento já tinha
		if d, ok := br.DataISO(antes.ValidadeAte); ok {
			return &d
		}
		return nil
	}
	if in.ValidadeAte != nil && strings.TrimSpace(*in.ValidadeAte) != "" {
		d, ok := br.ParseData(f, "validade_ate", strings.TrimSpace(*in.ValidadeAte))
		if !ok {
			return nil
		}
		if dataDoc != nil && d.Before(*dataDoc) {
			f.Add("validade_ate", "A validade não pode ser anterior à data do orçamento.")
			return nil
		}
		return &d
	}
	if antes == nil && strings.TrimSpace(in.Validade) == "" && dias > 0 && dataDoc != nil {
		d := dataDoc.AddDate(0, 0, dias)
		return &d
	}
	return nil
}

// ---------- Motivos de perda ----------

func (s *Service) ListarMotivosPerda(ctx context.Context) ([]MotivoPerda, error) {
	if err := podeVerAux(ctx); err != nil {
		return nil, err
	}
	out := []MotivoPerda{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT m.id, m.nome, (SELECT count(*) FROM pedidos p WHERE p.motivo_perda_id = m.id AND p.deleted_at IS NULL)::int, m.updated_at FROM motivos_perda m ORDER BY m.ordem, m.nome`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[MotivoPerda])
		return err
	})
	if out == nil {
		out = []MotivoPerda{}
	}
	return out, err
}

func (s *Service) SalvarMotivoPerda(ctx context.Context, id uuid.UUID, in MotivoPerdaInput) (MotivoPerda, error) {
	if err := perms.Require(ctx, perms.CriarOuEditar("vendas.auxiliares", id)); err != nil {
		return MotivoPerda{}, err
	}
	out := MotivoPerda{Nome: strings.TrimSpace(in.Nome)}
	if out.Nome == "" {
		return out, apperr.Invalid(map[string]string{"nome": "Informe o motivo."})
	}
	acaoSalvar := "atualizado"
	if id == uuid.Nil {
		acaoSalvar = "criado"
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		var retrato *audit.Estado
		if id != uuid.Nil {
			if retrato, err = audit.Retratar(ctx, tx, `SELECT * FROM motivos_perda WHERE id = $1`, id); err != nil {
				return err
			}
		}
		defer func() {
			if err == nil && retrato.Mudou(ctx, &err) {
				err = audit.Log(ctx, tx, "motivo_perda", id, acaoSalvar, map[string]any{"nome": out.Nome})
			}
		}()
		if id != uuid.Nil {
			if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Motivo", `SELECT updated_at FROM motivos_perda WHERE id = $1 FOR UPDATE`, id); err != nil {
				return err
			}
		}
		if id == uuid.Nil {
			id = uuid.Must(uuid.NewV7())
			err := tx.QueryRow(ctx, `INSERT INTO motivos_perda (id, tenant_id, nome, ordem) VALUES ($1, app_tenant(), $2, (SELECT coalesce(max(ordem), 0) + 1 FROM motivos_perda)) RETURNING updated_at`, id, out.Nome).Scan(&out.AtualizadoEm)
			out.ID = id
			return db.ConflitoEmCampo(err, "nome", "Já existe um motivo com este nome.")
		}
		err = tx.QueryRow(ctx, `UPDATE motivos_perda SET nome = $2 WHERE id = $1 RETURNING updated_at`, id, out.Nome).Scan(&out.AtualizadoEm)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Motivo")
		}
		if err != nil {
			return db.ConflitoEmCampo(err, "nome", "Já existe um motivo com este nome.")
		}
		out.ID = id
		return nil
	})
	return out, err
}

func (s *Service) ExcluirMotivoPerda(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "vendas.auxiliares.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		defer func() {
			if err == nil {
				err = audit.Log(ctx, tx, "motivo_perda", id, "excluido", nil)
			}
		}()
		var usado bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM pedidos WHERE motivo_perda_id = $1)`, id).Scan(&usado); err != nil {
			return err
		}
		if usado {
			return apperr.Conflict("Há orçamentos com este motivo; ele não pode ser excluído.")
		}
		tag, err := tx.Exec(ctx, `DELETE FROM motivos_perda WHERE id = $1`, id)
		if err == nil && tag.RowsAffected() == 0 {
			return apperr.NotFound("Motivo")
		}
		return err
	})
}

// RegistrarMotivoPerda grava (ou remove, com motivo vazio) o motivo de perda de um orçamento. A situação não muda aqui:
// a tela pergunta o motivo quando o orçamento vai para uma situação de perda ou cancelamento.
func (s *Service) RegistrarMotivoPerda(ctx context.Context, id uuid.UUID, motivo *uuid.UUID, versao *time.Time) (Pedido, error) {
	if err := perms.Require(ctx, perm(Orcamento, "editar")); err != nil {
		return Pedido{}, err
	}
	var out Pedido
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		p, err := obterPedido(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if p.NumeroOrcamento == nil {
			return apperr.NotFound("Orçamento")
		}
		if p.Etapa == Venda {
			return apperr.Conflict("Este orçamento já foi convertido em venda; o motivo de perda não se aplica.")
		}
		if err := edicao.Conferir(versao, p.AtualizadoEm); err != nil {
			return err
		}
		f := apperr.Fields{}
		if motivo != nil {
			if err := confere(ctx, tx, f, "motivo_id", "motivos_perda", *motivo); err != nil {
				return err
			}
			if err := f.Err(); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE pedidos SET motivo_perda_id = $2, updated_at = now() WHERE id = $1`, id, motivo); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "pedido", id, "motivo_perda", map[string]any{"motivo_id": motivo}); err != nil {
			return err
		}
		// CRM-G11: orçamento perdido devolve o saldo flex que o desconto consumiu; reabrir cobra de novo
		if err := flexAoPerder(ctx, tx, id, p.Numero(), motivo != nil); err != nil {
			return err
		}
		if out, err = obterPedido(ctx, tx, id, false); err != nil {
			return err
		}
		out.AvisoReserva, err = reservarPedido(ctx, tx, out, "motivo_perda") // OE-32: perdido libera; sem motivo volta a reservar
		return err
	})
	s.preencherLink(ctx, &out)
	paraSaida(ctx, &out)
	return out, err
}
