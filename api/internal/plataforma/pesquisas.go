package plataforma

import (
	"context"
	"errors"
	"math"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
)

// ---------- Pesquisa de satisfação dentro do ERP (CD-37) ----------
// No máximo uma pesquisa ativa, uma resposta por pessoa e um pedido a cada 90 dias (regras na função app_pesquisa_plataforma()).
// Não é o módulo satisfacao (a pesquisa das lojas com os clientes delas). O comentário é texto de terceiro: só aparece no console do
// dono e nunca segue para IA, GitHub ou orquestrador.

// ----- lado da empresa -----

type PesquisaERP struct {
	ID       uuid.UUID `json:"id"`
	Pergunta string    `json:"pergunta"`
}

type PesquisaDaPessoaERP struct {
	Pesquisa *PesquisaERP `json:"pesquisa,omitempty" doc:"Ausente: não há pesquisa a mostrar"`
}

type PesquisaRespostaEntrada struct {
	Acao       string `json:"acao" enum:"exibida,responder,dispensar" doc:"«exibida» quando o cartão aparece; «dispensar» é o «Agora não»"`
	Nota       *int   `json:"nota,omitempty" minimum:"0" maximum:"10"`
	Comentario string `json:"comentario,omitempty" maxLength:"1000"`
}

func (s *Service) PesquisaDaPessoa(ctx context.Context) (PesquisaDaPessoaERP, error) {
	var out PesquisaDaPessoaERP
	if _, err := pessoaDaSessao(ctx); err != nil {
		return out, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var p PesquisaERP
		err := tx.QueryRow(ctx, `SELECT id, pergunta FROM app_pesquisa_plataforma()`).Scan(&p.ID, &p.Pergunta)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err == nil {
			out.Pesquisa = &p
		}
		return err
	})
	return out, err
}

func (s *Service) ResponderPesquisa(ctx context.Context, id uuid.UUID, in PesquisaRespostaEntrada) error {
	if _, err := pessoaDaSessao(ctx); err != nil {
		return err
	}
	in.Comentario = trim(in.Comentario)
	erros := apperr.Fields{}
	if in.Acao == "responder" && (in.Nota == nil || *in.Nota < 0 || *in.Nota > 10) {
		erros["nota"] = "Selecione uma nota de 0 a 10."
	}
	if utf8.RuneCountInString(in.Comentario) > 1000 {
		erros["comentario"] = "No máximo 1.000 caracteres."
	}
	if err := erros.Err(); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT app_pesquisa_registrar($1, $2, $3, $4)`, id, in.Acao, in.Nota, in.Comentario).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return apperr.Conflict("Esta pesquisa não está mais disponível.")
		}
		return nil
	})
}

// ----- lado do console -----

type PesquisaConsole struct {
	ID          uuid.UUID   `json:"id"`
	Pergunta    string      `json:"pergunta"`
	Alvo        string      `json:"alvo" enum:"todas,algumas"`
	Empresas    []uuid.UUID `json:"empresas"`
	Ativa       bool        `json:"ativa"`
	CriadoPor   string      `json:"criado_por"`
	CriadoEm    time.Time   `json:"criado_em"`
	EncerradaEm *time.Time  `json:"encerrada_em,omitempty"`
	Respostas   int         `json:"respostas"`
	Dispensas   int         `json:"dispensas"`
	Media       *float64    `json:"media,omitempty" doc:"Média das notas, com uma casa; ausente sem respostas"`
}

type PesquisaEntrada struct {
	Pergunta string      `json:"pergunta" minLength:"3" maxLength:"200"`
	Alvo     string      `json:"alvo" enum:"todas,algumas"`
	Empresas []uuid.UUID `json:"empresas,omitempty" maxItems:"200" doc:"Obrigatório quando o alvo é «algumas»"`
	Motivo   string      `json:"motivo" minLength:"10" maxLength:"300"`
}

type PesquisaResposta struct {
	Empresa      string    `json:"empresa"`
	Nota         int       `json:"nota"`
	Comentario   string    `json:"comentario"`
	RespondidaEm time.Time `json:"respondida_em"`
}

type PesquisaRespostas struct {
	Pesquisa PesquisaConsole    `json:"pesquisa"`
	Itens    []PesquisaResposta `json:"itens" doc:"As 200 mais recentes"`
}

const consultaPesquisas = `SELECT p.id, p.pergunta, p.alvo, p.empresas, p.encerrada_em IS NULL, p.criado_por, p.criado_em, p.encerrada_em,
	count(r.respondida_em), count(r.dispensada_em), avg(r.nota)::float8
	FROM plataforma_pesquisas p LEFT JOIN plataforma_pesquisas_respostas r ON r.pesquisa_id = p.id`

func lerPesquisa(r pgx.Row) (PesquisaConsole, error) {
	var p PesquisaConsole
	err := r.Scan(&p.ID, &p.Pergunta, &p.Alvo, &p.Empresas, &p.Ativa, &p.CriadoPor, &p.CriadoEm, &p.EncerradaEm, &p.Respostas, &p.Dispensas, &p.Media)
	if p.Empresas == nil {
		p.Empresas = []uuid.UUID{}
	}
	if p.Media != nil {
		v := math.Round(*p.Media*10) / 10
		p.Media = &v
	}
	return p, err
}

func (s *Service) ListarPesquisas(ctx context.Context) ([]PesquisaConsole, error) {
	if _, err := s.Dono(ctx); err != nil {
		return nil, err
	}
	out := []PesquisaConsole{}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, consultaPesquisas+` GROUP BY p.id ORDER BY p.criado_em DESC LIMIT 50`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			p, err := lerPesquisa(rows)
			if err != nil {
				return err
			}
			out = append(out, p)
		}
		return rows.Err()
	})
	return out, err
}

// CriarPesquisa publica a pesquisa na hora; com outra ativa, recusa.
func (s *Service) CriarPesquisa(ctx context.Context, in PesquisaEntrada) (PesquisaConsole, error) {
	var out PesquisaConsole
	d, err := s.Dono(ctx)
	if err != nil {
		return out, err
	}
	in.Pergunta = trim(in.Pergunta)
	erros := apperr.Fields{}
	if n := utf8.RuneCountInString(in.Pergunta); n < 3 || n > 200 {
		erros["pergunta"] = "De 3 a 200 caracteres."
	}
	in.Motivo = exigirMotivo(erros, in.Motivo)
	in.Empresas = validarAlvo(in.Alvo, in.Empresas, erros)
	if err := erros.Err(); err != nil {
		return out, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		if err := s.conferirAlvo(ctx, tx, in.Alvo, in.Empresas); err != nil {
			return err
		}
		id := uuid.Must(uuid.NewV7())
		tag, err := tx.Exec(ctx, `INSERT INTO plataforma_pesquisas (id, pergunta, alvo, empresas, criado_por, criado_em) VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT DO NOTHING`, id, in.Pergunta, in.Alvo, in.Empresas, d.Email, s.Now())
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.Conflict("Já há uma pesquisa ativa. Encerre-a antes de publicar outra.")
		}
		if out, err = lerPesquisa(tx.QueryRow(ctx, consultaPesquisas+` WHERE p.id = $1 GROUP BY p.id`, id)); err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "pesquisa.publicar", AlvoTipo: "pesquisa", AlvoNome: out.Pergunta, Motivo: in.Motivo, Dados: map[string]any{"alvo": out.Alvo, "empresas": len(out.Empresas)}})
	})
	return out, err
}

func (s *Service) EncerrarPesquisa(ctx context.Context, id uuid.UUID, in MotivoPublicacaoEntrada) error {
	d, err := s.Dono(ctx)
	if err != nil {
		return err
	}
	motivo, err := motivoObrigatorio(in.Motivo)
	if err != nil {
		return err
	}
	return s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var pergunta string
		err := tx.QueryRow(ctx, `UPDATE plataforma_pesquisas SET encerrada_em = $2 WHERE id = $1 AND encerrada_em IS NULL RETURNING pergunta`, id, s.Now()).Scan(&pergunta)
		if errors.Is(err, pgx.ErrNoRows) {
			return naoEncontrado()
		}
		if err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "pesquisa.encerrar", AlvoTipo: "pesquisa", AlvoNome: pergunta, Motivo: motivo})
	})
}

// RespostasDaPesquisa devolve o resumo e as respostas, só com o nome da empresa (sem a pessoa).
func (s *Service) RespostasDaPesquisa(ctx context.Context, id uuid.UUID) (PesquisaRespostas, error) {
	out := PesquisaRespostas{Itens: []PesquisaResposta{}}
	d, err := s.Dono(ctx)
	if err != nil {
		return out, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		p, err := lerPesquisa(tx.QueryRow(ctx, consultaPesquisas+` WHERE p.id = $1 GROUP BY p.id`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return naoEncontrado()
		}
		if err != nil {
			return err
		}
		out.Pesquisa = p
		info, err := s.infoEmpresas(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT empresa_id, nota, comentario, respondida_em FROM plataforma_pesquisas_respostas
			WHERE pesquisa_id = $1 AND respondida_em IS NOT NULL ORDER BY respondida_em DESC LIMIT 200`, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var emp uuid.UUID
			var r PesquisaResposta
			if err := rows.Scan(&emp, &r.Nota, &r.Comentario, &r.RespondidaEm); err != nil {
				return err
			}
			r.Empresa = info[emp].Nome
			if r.Empresa == "" {
				r.Empresa = "Empresa excluída"
			}
			out.Itens = append(out.Itens, r)
		}
		return rows.Err()
	})
	if err == nil {
		s.auditarLeitura(ctx, d, "pesquisas")
	}
	return out, err
}
