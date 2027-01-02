package plataforma

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/texto"
)

// CD-44: cadastro da equipe do console, feito só pelo dono. Incluir não envia mensagem nenhuma: a pessoa já é usuário do ERP da empresa
// do dono, e o e-mail dela precisa ser liberado à mão no Cloudflare Access.

// nomeDoPapel é o papel por extenso, para os avisos por e-mail.
func nomeDoPapel(papel string) string {
	switch papel {
	case PapelSuporte:
		return "suporte"
	case PapelFinanceiro:
		return "financeiro"
	case PapelLeitura:
		return "somente leitura"
	}
	return "dono"
}

// ConsoleEquipe é a tela «Equipe do console».
type ConsoleEquipe struct {
	Liberada bool            `json:"liberada" doc:"NITROUS_CONSOLE_EQUIPE ligada no servidor; desligada, só o dono entra"`
	Pessoas  []ConsolePessoa `json:"pessoas"`
}

type ConsolePessoa struct {
	ID            uuid.UUID  `json:"id"`
	Nome          string     `json:"nome"`
	Email         string     `json:"email"`
	Papel         string     `json:"papel" enum:"suporte,financeiro,leitura"`
	ContaValida   bool       `json:"conta_valida" doc:"Conta ativa e na empresa de uma conta dona; sem isso o acesso é recusado"`
	DuasEtapas    bool       `json:"duas_etapas" doc:"Verificação em duas etapas ativada; sem ela o console recusa a entrada"`
	IncluidaEm    time.Time  `json:"incluida_em"`
	UltimaEntrada *time.Time `json:"ultima_entrada,omitempty"`
}

type ConsoleEquipeInclusao struct {
	Email  string `json:"email" maxLength:"254"`
	Papel  string `json:"papel" enum:"suporte,financeiro,leitura"`
	Motivo string `json:"motivo" maxLength:"300"`
}

type ConsoleEquipeTroca struct {
	Papel  string `json:"papel" enum:"suporte,financeiro,leitura"`
	Motivo string `json:"motivo" maxLength:"300"`
}

type ConsoleEquipeRetirada struct {
	Motivo string `json:"motivo" maxLength:"300"`
}

const msgContaForaDaEmpresa = "Nenhum usuário ativo com este e-mail na sua empresa. Cadastre o usuário no ERP e tente novamente."

func (s *Service) lerEquipe(ctx context.Context, tx pgx.Tx) (ConsoleEquipe, error) {
	out := ConsoleEquipe{Liberada: s.cfg.Equipe, Pessoas: []ConsolePessoa{}}
	rows, err := tx.Query(ctx, `SELECT e.id, u.nome, u.email, e.papel,
			u.ativo AND EXISTS (SELECT 1 FROM users d WHERE d.tenant_id = u.tenant_id AND d.ativo AND lower(d.email) = ANY($1)),
			EXISTS (SELECT 1 FROM usuario_2fa f WHERE f.user_id = u.id AND f.ativada_em IS NOT NULL),
			e.incluido_em, (SELECT max(x.entrou_em) FROM plataforma_sessoes x WHERE x.user_id = u.id)
		FROM plataforma_equipe e JOIN users u ON u.id = e.user_id
		WHERE e.removido_em IS NULL ORDER BY u.nome, e.id`, s.donos)
	if err != nil {
		return out, err
	}
	pessoas, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (p ConsolePessoa, err error) {
		err = r.Scan(&p.ID, &p.Nome, &p.Email, &p.Papel, &p.ContaValida, &p.DuasEtapas, &p.IncluidaEm, &p.UltimaEntrada)
		return
	})
	if len(pessoas) > 0 {
		out.Pessoas = pessoas
	}
	return out, err
}

func (s *Service) Equipe(ctx context.Context) (ConsoleEquipe, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return ConsoleEquipe{}, err
	}
	var out ConsoleEquipe
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) (e error) { out, e = s.lerEquipe(ctx, tx); return }); err != nil {
		return ConsoleEquipe{}, err
	}
	s.auditarLeitura(ctx, d, "equipe")
	return out, nil
}

func conferirPapel(f apperr.Fields, papel string) {
	if !slices.Contains(todaAEquipe, papel) {
		f.Add("papel", "Escolha o papel: suporte, financeiro ou somente leitura.")
	}
}

// gravarNaEquipe é o caminho comum das três ações: só o dono, grava, audita na mesma transação e devolve a lista.
func (s *Service) gravarNaEquipe(ctx context.Context, motivo string, validar func(apperr.Fields), gravar func(pgx.Tx, Dono) (Acao, error)) (ConsoleEquipe, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return ConsoleEquipe{}, err
	}
	f := apperr.Fields{}
	motivo = exigirMotivo(f, motivo)
	if validar != nil {
		validar(f)
	}
	if err := f.Err(); err != nil {
		return ConsoleEquipe{}, err
	}
	var out ConsoleEquipe
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		a, err := gravar(tx, d)
		if err != nil {
			return err
		}
		a.Motivo, a.AlvoTipo = motivo, "usuario"
		if err := s.auditarTx(ctx, tx, d, a); err != nil {
			return err
		}
		out, err = s.lerEquipe(ctx, tx)
		return err
	})
	return out, err
}

func (s *Service) IncluirNaEquipe(ctx context.Context, in ConsoleEquipeInclusao) (ConsoleEquipe, error) {
	email := texto.NormalizarEmail(in.Email)
	return s.gravarNaEquipe(ctx, in.Motivo, func(f apperr.Fields) {
		conferirPapel(f, in.Papel)
		switch {
		case email == "":
			f.Add("email", "Informe o e-mail da pessoa.")
		case s.ehDono(email):
			f.Add("email", "Esta conta já é dona do console.")
		}
	}, func(tx pgx.Tx, d Dono) (Acao, error) {
		var userID uuid.UUID
		err := tx.QueryRow(ctx, `SELECT u.id FROM users u WHERE lower(u.email) = $1 AND u.ativo
			AND EXISTS (SELECT 1 FROM users d WHERE d.tenant_id = u.tenant_id AND d.ativo AND lower(d.email) = ANY($2))`, email, s.donos).Scan(&userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return Acao{}, apperr.Invalid(map[string]string{"email": msgContaForaDaEmpresa})
		}
		if err != nil {
			return Acao{}, err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO plataforma_equipe (id, user_id, papel, incluido_por, incluido_em) VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (user_id) WHERE removido_em IS NULL DO NOTHING`, uuid.Must(uuid.NewV7()), userID, in.Papel, d.UserID, s.Now())
		if err != nil {
			return Acao{}, err
		}
		if tag.RowsAffected() == 0 {
			return Acao{}, apperr.Invalid(map[string]string{"email": "Esta pessoa já está na equipe."})
		}
		return Acao{Nome: "equipe_console.incluir", AlvoNome: email, Dados: map[string]any{"papel": in.Papel}}, nil
	})
}

func (s *Service) AlterarPapelNaEquipe(ctx context.Context, id uuid.UUID, in ConsoleEquipeTroca) (ConsoleEquipe, error) {
	return s.gravarNaEquipe(ctx, in.Motivo, func(f apperr.Fields) { conferirPapel(f, in.Papel) }, func(tx pgx.Tx, _ Dono) (Acao, error) {
		var email string
		err := tx.QueryRow(ctx, `UPDATE plataforma_equipe e SET papel = $2 FROM users u
			WHERE e.id = $1 AND e.removido_em IS NULL AND u.id = e.user_id RETURNING u.email`, id, in.Papel).Scan(&email)
		if errors.Is(err, pgx.ErrNoRows) {
			return Acao{}, apperr.NotFound("Pessoa da equipe")
		}
		return Acao{Nome: "equipe_console.papel", AlvoNome: email, Dados: map[string]any{"papel": in.Papel}}, err
	})
}

func (s *Service) RemoverDaEquipe(ctx context.Context, id uuid.UUID, in ConsoleEquipeRetirada) (ConsoleEquipe, error) {
	return s.gravarNaEquipe(ctx, in.Motivo, nil, func(tx pgx.Tx, d Dono) (Acao, error) {
		var email string
		err := tx.QueryRow(ctx, `UPDATE plataforma_equipe e SET removido_em = $2, removido_por = $3 FROM users u
			WHERE e.id = $1 AND e.removido_em IS NULL AND u.id = e.user_id RETURNING u.email`, id, s.Now(), d.UserID).Scan(&email)
		if errors.Is(err, pgx.ErrNoRows) {
			return Acao{}, apperr.NotFound("Pessoa da equipe")
		}
		return Acao{Nome: "equipe_console.remover", AlvoNome: email}, err
	})
}

func (s *Service) registrarEquipe(api huma.API) {
	type saida = struct{ Body ConsoleEquipe }
	huma.Register(api, opDono("plataforma-equipe", http.MethodGet, "/equipe", "CD-44: pessoas com acesso limitado ao console"),
		func(ctx context.Context, _ *httpapi.Empty) (*saida, error) {
			v, err := s.Equipe(ctx)
			return &saida{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-equipe-incluir", http.MethodPost, "/equipe", "CD-44: incluir na equipe um usuário do ERP da sua empresa (com motivo; nenhuma mensagem é enviada)", http.StatusCreated),
		func(ctx context.Context, in *struct{ Body ConsoleEquipeInclusao }) (*saida, error) {
			v, err := s.IncluirNaEquipe(ctx, in.Body)
			return &saida{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-equipe-papel", http.MethodPut, "/equipe/{id}", "CD-44: alterar o papel de uma pessoa da equipe (com motivo)"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body ConsoleEquipeTroca
		}) (*saida, error) {
			v, err := s.AlterarPapelNaEquipe(ctx, uuid.MustParse(in.ID), in.Body)
			return &saida{v}, httpapi.Err(ctx, err)
		})
	huma.Register(api, opDono("plataforma-equipe-remover", http.MethodPost, "/equipe/{id}/remover", "CD-44: retirar uma pessoa da equipe (com motivo; vale na requisição seguinte)"),
		func(ctx context.Context, in *struct {
			httpapi.IDPath
			Body ConsoleEquipeRetirada
		}) (*saida, error) {
			v, err := s.RemoverDaEquipe(ctx, uuid.MustParse(in.ID), in.Body)
			return &saida{v}, httpapi.Err(ctx, err)
		})
}
