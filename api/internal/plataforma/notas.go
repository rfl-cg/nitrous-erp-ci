package plataforma

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
)

// ---------- Notas internas por empresa (CD-14) ----------
// Só o dono da plataforma lê e escreve (plataforma_notas não tem tenant_id nem acesso do nitrous_app). Toda escrita vai para a auditoria, com motivo.

type NotaEmpresa struct {
	ID        uuid.UUID `json:"id"`
	Texto     string    `json:"texto"`
	CriadoPor string    `json:"criado_por"`
	CriadoEm  time.Time `json:"criado_em"`
}

type NotaEntrada struct {
	Texto  string `json:"texto" minLength:"3" maxLength:"2000"`
	Motivo string `json:"motivo" minLength:"10" maxLength:"300"`
}

type ApagarNotaEntrada struct {
	Motivo string `json:"motivo" minLength:"10" maxLength:"300"`
}

func (s *Service) NotasDaEmpresa(ctx context.Context, empresa uuid.UUID) ([]NotaEmpresa, error) {
	if _, err := s.Dono(ctx); err != nil {
		return nil, err
	}
	out := []NotaEmpresa{}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		info, err := s.infoEmpresas(ctx, tx)
		if err != nil {
			return err
		}
		if _, ok := info[empresa]; !ok {
			return naoEncontrado()
		}
		rows, err := tx.Query(ctx, `SELECT id, texto, criado_por, criado_em FROM plataforma_notas WHERE empresa_id = $1 AND apagado_em IS NULL ORDER BY criado_em DESC LIMIT 100`, empresa)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var n NotaEmpresa
			if err := rows.Scan(&n.ID, &n.Texto, &n.CriadoPor, &n.CriadoEm); err != nil {
				return err
			}
			out = append(out, n)
		}
		return rows.Err()
	})
	return out, err
}

func (s *Service) CriarNota(ctx context.Context, empresa uuid.UUID, in NotaEntrada) (NotaEmpresa, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return NotaEmpresa{}, err
	}
	in.Texto = trim(in.Texto)
	erros := apperr.Fields{}
	if n := len([]rune(in.Texto)); n < 3 || n > 2000 {
		erros["texto"] = "De 3 a 2000 caracteres."
	}
	in.Motivo = exigirMotivo(erros, in.Motivo)
	if len(erros) > 0 {
		return NotaEmpresa{}, apperr.Invalid(erros)
	}
	n := NotaEmpresa{ID: uuid.Must(uuid.NewV7()), Texto: in.Texto, CriadoPor: d.Email, CriadoEm: s.Now()}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		info, err := s.infoEmpresas(ctx, tx)
		if err != nil {
			return err
		}
		e, ok := info[empresa]
		if !ok {
			return naoEncontrado()
		}
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_notas (id, empresa_id, texto, criado_por, criado_em) VALUES ($1,$2,$3,$4,$5)`, n.ID, empresa, n.Texto, n.CriadoPor, n.CriadoEm); err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "nota.criar", AlvoTipo: "empresa", EmpresaID: empresa, AlvoNome: e.Nome, Motivo: in.Motivo, Dados: map[string]any{"caracteres": len([]rune(n.Texto))}})
	})
	return n, err
}

func (s *Service) ApagarNota(ctx context.Context, empresa, id uuid.UUID, in ApagarNotaEntrada) error {
	d, err := s.Dono(ctx)
	if err != nil {
		return err
	}
	motivo, err := motivoObrigatorio(in.Motivo)
	if err != nil {
		return err
	}
	return s.db.SysTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE plataforma_notas SET apagado_em = now() WHERE id = $1 AND empresa_id = $2 AND apagado_em IS NULL`, id, empresa)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return naoEncontrado()
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "nota.apagar", AlvoTipo: "empresa", EmpresaID: empresa, Motivo: motivo})
	})
}
