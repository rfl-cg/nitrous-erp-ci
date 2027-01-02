package plataforma

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/num"
)

// ---------- Avisos da plataforma (CD-14): a faixa no ERP ----------
// plataforma_avisos é tabela da plataforma (sem tenant_id; só o nitrous_sys a acessa). A empresa lê os avisos que lhe cabem pela função
// app_avisos_plataforma(), que usa a empresa da própria sessão.

// ----- lado da empresa -----

type AvisoERP struct {
	ID        uuid.UUID `json:"id"`
	Titulo    string    `json:"titulo"`
	Texto     string    `json:"texto"`
	Nivel     string    `json:"nivel" enum:"info,atencao,manutencao"`
	TerminaEm time.Time `json:"termina_em"`
}

// AvisosDaEmpresa devolve os avisos em vigor para a empresa da sessão (no máximo 5).
func (s *Service) AvisosDaEmpresa(ctx context.Context) ([]AvisoERP, error) {
	if p, ok := authctx.From(ctx); !ok || p.TenantID == uuid.Nil {
		return nil, apperr.Forbidden("Sem empresa na sessão.")
	}
	out := []AvisoERP{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, titulo, texto, nivel, termina_em FROM app_avisos_plataforma()`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a AvisoERP
			if err := rows.Scan(&a.ID, &a.Titulo, &a.Texto, &a.Nivel, &a.TerminaEm); err != nil {
				return err
			}
			out = append(out, a)
		}
		return rows.Err()
	})
	return out, err
}

// ----- lado do console -----

type AvisoConsole struct {
	ID        uuid.UUID   `json:"id"`
	Titulo    string      `json:"titulo"`
	Texto     string      `json:"texto"`
	Nivel     string      `json:"nivel" enum:"info,atencao,manutencao"`
	InicioEm  time.Time   `json:"inicio_em"`
	TerminaEm time.Time   `json:"termina_em"`
	Alvo      string      `json:"alvo" enum:"todas,algumas"`
	Empresas  []uuid.UUID `json:"empresas"`
	Estado    string      `json:"estado" enum:"agendado,no_ar,encerrado"`
	CriadoPor string      `json:"criado_por"`
	CriadoEm  time.Time   `json:"criado_em"`
}

type AvisoEntrada struct {
	Titulo    string      `json:"titulo" minLength:"3" maxLength:"120"`
	Texto     string      `json:"texto" minLength:"3" maxLength:"600"`
	Nivel     string      `json:"nivel" enum:"info,atencao,manutencao"`
	InicioEm  *time.Time  `json:"inicio_em,omitempty" doc:"Vazio: agora"`
	TerminaEm time.Time   `json:"termina_em"`
	Alvo      string      `json:"alvo" enum:"todas,algumas"`
	Empresas  []uuid.UUID `json:"empresas,omitempty" maxItems:"200" doc:"Obrigatório quando o alvo é «algumas»"`
	Motivo    string      `json:"motivo" minLength:"10" maxLength:"300"`
}

func estadoAviso(agora, ini, fim time.Time, encerrado bool) string {
	switch {
	case encerrado || !agora.Before(fim):
		return "encerrado"
	case agora.Before(ini):
		return "agendado"
	}
	return "no_ar"
}

func (s *Service) ListarAvisos(ctx context.Context) ([]AvisoConsole, error) {
	if _, err := s.Dono(ctx); err != nil {
		return nil, err
	}
	out := []AvisoConsole{}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, titulo, texto, nivel, inicia_em, termina_em, alvo, empresas, criado_por, criado_em, encerrado_em IS NOT NULL
			FROM plataforma_avisos ORDER BY criado_em DESC LIMIT 50`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a AvisoConsole
			var enc bool
			if err := rows.Scan(&a.ID, &a.Titulo, &a.Texto, &a.Nivel, &a.InicioEm, &a.TerminaEm, &a.Alvo, &a.Empresas, &a.CriadoPor, &a.CriadoEm, &enc); err != nil {
				return err
			}
			if a.Empresas == nil {
				a.Empresas = []uuid.UUID{}
			}
			a.Estado = estadoAviso(s.Now(), a.InicioEm, a.TerminaEm, enc)
			out = append(out, a)
		}
		return rows.Err()
	})
	return out, err
}

func (s *Service) CriarAviso(ctx context.Context, in AvisoEntrada) (AvisoConsole, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return AvisoConsole{}, err
	}
	a, in, err := s.prepararAviso(d, in)
	if err != nil {
		return AvisoConsole{}, err
	}
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error { return s.inserirAviso(ctx, tx, d, a, in.Motivo) }); err != nil {
		return AvisoConsole{}, err
	}
	a.Estado = estadoAviso(s.Now(), a.InicioEm, a.TerminaEm, false)
	return a, nil
}

// prepararAviso confere a entrada e monta o aviso (também usado pela manutenção programada, CD-31).
func (s *Service) prepararAviso(d Dono, in AvisoEntrada) (AvisoConsole, AvisoEntrada, error) {
	in.Titulo, in.Texto = trim(in.Titulo), trim(in.Texto)
	erros := apperr.Fields{}
	if n := len([]rune(in.Titulo)); n < 3 || n > 120 {
		erros["titulo"] = "De 3 a 120 caracteres."
	}
	if n := len([]rune(in.Texto)); n < 3 || n > 600 {
		erros["texto"] = "De 3 a 600 caracteres."
	}
	in.Motivo = exigirMotivo(erros, in.Motivo)
	if !slices.Contains([]string{"info", "atencao", "manutencao"}, in.Nivel) {
		erros["nivel"] = "Nível inválido."
	}
	ini := s.Now()
	if in.InicioEm != nil && in.InicioEm.After(ini) {
		ini = *in.InicioEm
	}
	if !in.TerminaEm.After(ini) || in.TerminaEm.After(ini.AddDate(0, 0, 60)) {
		erros["termina_em"] = "O fim deve ser posterior ao início e ocorrer em até 60 dias."
	}
	empresas := num.Unicos(in.Empresas)
	switch in.Alvo {
	case "todas":
		empresas = nil
	case "algumas":
		if len(empresas) == 0 {
			erros["empresas"] = "Escolha pelo menos uma empresa."
		}
	default:
		erros["alvo"] = "Alvo inválido."
	}
	if len(erros) > 0 {
		return AvisoConsole{}, in, apperr.Invalid(erros)
	}
	a := AvisoConsole{ID: uuid.Must(uuid.NewV7()), Titulo: in.Titulo, Texto: in.Texto, Nivel: in.Nivel, InicioEm: ini, TerminaEm: in.TerminaEm, Alvo: in.Alvo, Empresas: empresas, CriadoPor: d.Email, CriadoEm: s.Now()}
	if a.Empresas == nil {
		a.Empresas = []uuid.UUID{}
	}
	return a, in, nil
}

// inserirAviso grava o aviso e a auditoria na transação do chamador.
func (s *Service) inserirAviso(ctx context.Context, tx pgx.Tx, d Dono, a AvisoConsole, motivo string) error {
	if a.Alvo == "algumas" {
		info, err := s.infoEmpresas(ctx, tx)
		if err != nil {
			return err
		}
		for _, id := range a.Empresas {
			if _, ok := info[id]; !ok {
				return apperr.Invalid(map[string]string{"empresas": "Há empresa que não existe."})
			}
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO plataforma_avisos (id, titulo, texto, nivel, inicia_em, termina_em, alvo, empresas, criado_por, criado_em)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, a.ID, a.Titulo, a.Texto, a.Nivel, a.InicioEm, a.TerminaEm, a.Alvo, a.Empresas, a.CriadoPor, a.CriadoEm); err != nil {
		return err
	}
	return s.auditarTx(ctx, tx, d, Acao{Nome: "aviso.criar", AlvoTipo: "aviso", AlvoNome: a.Titulo, Motivo: motivo, Dados: map[string]any{"nivel": a.Nivel, "alvo": a.Alvo, "empresas": len(a.Empresas), "termina_em": a.TerminaEm}})
}

// atualizarAvisoDe troca o texto da faixa que ainda está no ar.
func atualizarAvisoDe(ctx context.Context, tx pgx.Tx, id *uuid.UUID, texto string) error {
	if id == nil {
		return nil
	}
	_, err := tx.Exec(ctx, `UPDATE plataforma_avisos SET texto = $2 WHERE id = $1 AND encerrado_em IS NULL`, *id, texto)
	return err
}

// encerrarAvisoDe retira do ar a faixa ligada a um incidente que acabou ou foi excluído; sem faixa, não faz nada.
func encerrarAvisoDe(ctx context.Context, tx pgx.Tx, id *uuid.UUID) error {
	if id == nil {
		return nil
	}
	_, err := tx.Exec(ctx, `UPDATE plataforma_avisos SET encerrado_em = now() WHERE id = $1 AND encerrado_em IS NULL`, *id)
	return err
}

type EncerrarAvisoEntrada struct {
	Motivo string `json:"motivo" minLength:"10" maxLength:"300"`
}

func (s *Service) EncerrarAviso(ctx context.Context, id uuid.UUID, in EncerrarAvisoEntrada) error {
	d, err := s.Dono(ctx)
	if err != nil {
		return err
	}
	motivo, err := motivoObrigatorio(in.Motivo)
	if err != nil {
		return err
	}
	return s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var titulo string
		err := tx.QueryRow(ctx, `UPDATE plataforma_avisos SET encerrado_em = now() WHERE id = $1 AND encerrado_em IS NULL RETURNING titulo`, id).Scan(&titulo)
		if err == pgx.ErrNoRows {
			return naoEncontrado()
		}
		if err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "aviso.encerrar", AlvoTipo: "aviso", AlvoNome: titulo, Motivo: motivo})
	})
}
