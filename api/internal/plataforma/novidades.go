package plataforma

import (
	"context"
	"errors"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// ---------- Novidades dentro do ERP (CD-37) ----------
// O dono escreve um rascunho, publica e pode retirar. Nada sai por e-mail. O texto é puro (as quebras de linha são preservadas na tela).
// plataforma_novidades é da plataforma; a empresa lê pela função app_novidades_plataforma() e marca a leitura em novidades_lidas (RLS).

// pessoaDaSessao exige uma pessoa de uma empresa (chave de API, integração e contador não têm leitura nem opinião).
func pessoaDaSessao(ctx context.Context) (authctx.Principal, error) {
	p, ok := authctx.From(ctx)
	if !ok || p.Tipo != "usuario" || p.TenantID == uuid.Nil || p.UserID == uuid.Nil {
		return p, apperr.Forbidden("Disponível apenas para usuários da empresa.")
	}
	return p, nil
}

// ----- lado da empresa -----

type NovidadeERP struct {
	ID          uuid.UUID `json:"id"`
	Titulo      string    `json:"titulo"`
	Texto       string    `json:"texto"`
	PublicadaEm time.Time `json:"publicada_em"`
	Lida        bool      `json:"lida"`
}

type NovidadesERP struct {
	Itens    []NovidadeERP `json:"itens"`
	NaoLidas int           `json:"nao_lidas"`
}

// NovidadesDaEmpresa devolve as novidades publicadas para a empresa (no máximo 20), com a marca de leitura da pessoa.
func (s *Service) NovidadesDaEmpresa(ctx context.Context) (NovidadesERP, error) {
	out := NovidadesERP{Itens: []NovidadeERP{}}
	p, err := pessoaDaSessao(ctx)
	if err != nil {
		return out, err
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT n.id, n.titulo, n.texto, n.publicada_em, l.novidade_id IS NOT NULL
			FROM app_novidades_plataforma() n LEFT JOIN novidades_lidas l ON l.novidade_id = n.id AND l.user_id = $1
			ORDER BY n.publicada_em DESC, n.id`, p.UserID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var n NovidadeERP
			if err := rows.Scan(&n.ID, &n.Titulo, &n.Texto, &n.PublicadaEm, &n.Lida); err != nil {
				return err
			}
			if !n.Lida {
				out.NaoLidas++
			}
			out.Itens = append(out.Itens, n)
		}
		return rows.Err()
	})
	return out, err
}

// MarcarNovidadeLida grava a leitura da pessoa; só vale para novidade publicada para a empresa dela.
func (s *Service) MarcarNovidadeLida(ctx context.Context, id uuid.UUID) error {
	p, err := pessoaDaSessao(ctx)
	if err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var visivel bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM app_novidades_plataforma() WHERE id = $1)`, id).Scan(&visivel); err != nil {
			return err
		}
		if !visivel {
			return apperr.NotFound("Novidade")
		}
		_, err := tx.Exec(ctx, `INSERT INTO novidades_lidas (tenant_id, novidade_id, user_id) VALUES (app_tenant(), $1, $2)
			ON CONFLICT DO NOTHING`, id, p.UserID)
		return err
	})
}

// ----- lado do console -----

type NovidadeConsole struct {
	ID          uuid.UUID   `json:"id"`
	Titulo      string      `json:"titulo"`
	Texto       string      `json:"texto"`
	Alvo        string      `json:"alvo" enum:"todas,algumas"`
	Empresas    []uuid.UUID `json:"empresas"`
	Estado      string      `json:"estado" enum:"rascunho,publicada,retirada"`
	PublicadaEm *time.Time  `json:"publicada_em,omitempty"`
	RetiradaEm  *time.Time  `json:"retirada_em,omitempty"`
	CriadoPor   string      `json:"criado_por"`
	CriadoEm    time.Time   `json:"criado_em"`
}

type NovidadeEntrada struct {
	Titulo   string      `json:"titulo" minLength:"3" maxLength:"120"`
	Texto    string      `json:"texto" minLength:"3" maxLength:"5000"`
	Alvo     string      `json:"alvo" enum:"todas,algumas"`
	Empresas []uuid.UUID `json:"empresas,omitempty" maxItems:"200" doc:"Obrigatório quando o alvo é «algumas»"`
}

type MotivoPublicacaoEntrada struct {
	Motivo string `json:"motivo" minLength:"10" maxLength:"300"`
}

const colunasNovidade = `id, titulo, texto, alvo, empresas, estado, publicada_em, retirada_em, criado_por, criado_em`

func lerNovidade(r pgx.Row) (NovidadeConsole, error) {
	var n NovidadeConsole
	err := r.Scan(&n.ID, &n.Titulo, &n.Texto, &n.Alvo, &n.Empresas, &n.Estado, &n.PublicadaEm, &n.RetiradaEm, &n.CriadoPor, &n.CriadoEm)
	if n.Empresas == nil {
		n.Empresas = []uuid.UUID{}
	}
	return n, err
}

func (s *Service) ListarNovidades(ctx context.Context) ([]NovidadeConsole, error) {
	if _, err := s.Dono(ctx); err != nil {
		return nil, err
	}
	out := []NovidadeConsole{}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+colunasNovidade+` FROM plataforma_novidades ORDER BY criado_em DESC LIMIT 100`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			n, err := lerNovidade(rows)
			if err != nil {
				return err
			}
			out = append(out, n)
		}
		return rows.Err()
	})
	return out, err
}

func prepararNovidade(in NovidadeEntrada) (NovidadeEntrada, error) {
	in.Titulo, in.Texto = trim(in.Titulo), trim(in.Texto)
	erros := apperr.Fields{}
	if n := utf8.RuneCountInString(in.Titulo); n < 3 || n > 120 {
		erros["titulo"] = "De 3 a 120 caracteres."
	}
	if n := utf8.RuneCountInString(in.Texto); n < 3 || n > 5000 {
		erros["texto"] = "De 3 a 5.000 caracteres."
	}
	in.Empresas = validarAlvo(in.Alvo, in.Empresas, erros)
	return in, erros.Err()
}

// CriarNovidade grava o rascunho. Nada aparece no ERP antes de PublicarNovidade.
func (s *Service) CriarNovidade(ctx context.Context, in NovidadeEntrada) (NovidadeConsole, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return NovidadeConsole{}, err
	}
	in, err = prepararNovidade(in)
	if err != nil {
		return NovidadeConsole{}, err
	}
	var out NovidadeConsole
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := s.conferirAlvo(ctx, tx, in.Alvo, in.Empresas); err != nil {
			return err
		}
		out, err = lerNovidade(tx.QueryRow(ctx, `INSERT INTO plataforma_novidades (id, titulo, texto, alvo, empresas, criado_por, criado_em, atualizado_em)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$7) RETURNING `+colunasNovidade, uuid.Must(uuid.NewV7()), in.Titulo, in.Texto, in.Alvo, in.Empresas, d.Email, s.Now()))
		if err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "novidade.criar", AlvoTipo: "novidade", AlvoNome: out.Titulo})
	})
	return out, err
}

// AtualizarNovidade altera o rascunho. Novidade publicada ou retirada não muda: retire e escreva outra.
func (s *Service) AtualizarNovidade(ctx context.Context, id uuid.UUID, in NovidadeEntrada) (NovidadeConsole, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return NovidadeConsole{}, err
	}
	in, err = prepararNovidade(in)
	if err != nil {
		return NovidadeConsole{}, err
	}
	var out NovidadeConsole
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := s.conferirAlvo(ctx, tx, in.Alvo, in.Empresas); err != nil {
			return err
		}
		out, err = lerNovidade(tx.QueryRow(ctx, `UPDATE plataforma_novidades SET titulo = $2, texto = $3, alvo = $4, empresas = $5, atualizado_em = $6
			WHERE id = $1 AND estado = 'rascunho' RETURNING `+colunasNovidade, id, in.Titulo, in.Texto, in.Alvo, in.Empresas, s.Now()))
		if errors.Is(err, pgx.ErrNoRows) {
			return estadoDaNovidade(ctx, tx, id, "Apenas um rascunho pode ser alterado.")
		}
		if err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "novidade.editar", AlvoTipo: "novidade", AlvoNome: out.Titulo})
	})
	return out, err
}

// estadoDaNovidade explica por que a mudança não achou linha: não existe (404) ou está em outra situação (409).
func estadoDaNovidade(ctx context.Context, tx pgx.Tx, id uuid.UUID, msg string) error {
	var existe bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM plataforma_novidades WHERE id = $1)`, id).Scan(&existe); err != nil {
		return err
	}
	if !existe {
		return naoEncontrado()
	}
	return apperr.Conflict(msg)
}

func (s *Service) PublicarNovidade(ctx context.Context, id uuid.UUID, in MotivoPublicacaoEntrada) (NovidadeConsole, error) {
	return s.mudarNovidade(ctx, id, in.Motivo, "publicar", `UPDATE plataforma_novidades SET estado = 'publicada', publicada_em = $2, atualizado_em = $2
		WHERE id = $1 AND estado = 'rascunho' RETURNING `+colunasNovidade, "Apenas um rascunho pode ser publicado.")
}

func (s *Service) RetirarNovidade(ctx context.Context, id uuid.UUID, in MotivoPublicacaoEntrada) (NovidadeConsole, error) {
	return s.mudarNovidade(ctx, id, in.Motivo, "retirar", `UPDATE plataforma_novidades SET estado = 'retirada', retirada_em = $2, atualizado_em = $2
		WHERE id = $1 AND estado = 'publicada' RETURNING `+colunasNovidade, "Apenas uma novidade publicada pode ser retirada.")
}

func (s *Service) mudarNovidade(ctx context.Context, id uuid.UUID, motivo, acao, sql, conflito string) (NovidadeConsole, error) {
	var out NovidadeConsole
	d, err := s.Dono(ctx)
	if err != nil {
		return out, err
	}
	motivo, err = motivoObrigatorio(motivo)
	if err != nil {
		return out, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		out, err = lerNovidade(tx.QueryRow(ctx, sql, id, s.Now()))
		if errors.Is(err, pgx.ErrNoRows) {
			return estadoDaNovidade(ctx, tx, id, conflito)
		}
		if err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "novidade." + acao, AlvoTipo: "novidade", AlvoNome: out.Titulo, Motivo: motivo, Dados: map[string]any{"alvo": out.Alvo, "empresas": len(out.Empresas)}})
	})
	return out, err
}
