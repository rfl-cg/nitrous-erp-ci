package rotas

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// CRM-G04: os modelos de cadência (a lista de passos). As inscrições e a rotina estão em cadencia_inscricoes.go e cadencia_rotina.go.

var (
	tiposPasso  = []string{PassoLigar, PassoMensagem, PassoVisita, PassoTarefa}
	alvosCadenc = []string{"todos", "cliente", "prospeccao", "oportunidade"}
)

// validar confere o modelo e devolve os valores já aparados.
func (in CadenciaInput) validar(f apperr.Fields) (nome, alvo string, ativa bool, passos []PassoCadenciaInput) {
	nome = strings.TrimSpace(in.Nome)
	if nome == "" {
		f.Add("nome", "Informe o nome da cadência.")
	}
	alvo = in.Alvo
	if alvo == "" {
		alvo = "todos"
	}
	if !slices.Contains(alvosCadenc, alvo) {
		f.Add("alvo", "Escolha a quem a cadência se aplica.")
	}
	ativa = in.Ativa == nil || *in.Ativa
	if len(in.Passos) == 0 {
		f.Add("passos", "Inclua pelo menos uma etapa.")
	}
	if len(in.Passos) > 30 {
		f.Add("passos", "No máximo 30 etapas.")
		return
	}
	ultimo := 0
	for i, p := range in.Passos {
		campo := func(c string) string { return fmt.Sprintf("passos[%d].%s", i, c) }
		p.Titulo, p.Texto = strings.TrimSpace(p.Titulo), strings.TrimSpace(p.Texto)
		switch {
		case !slices.Contains(tiposPasso, p.Tipo):
			f.Add(campo("tipo"), "Escolha o tipo da etapa.")
		case p.Titulo == "":
			f.Add(campo("titulo"), "Informe o título da etapa.")
		case len([]rune(p.Titulo)) > 120:
			f.Add(campo("titulo"), "O título pode ter até 120 caracteres.")
		case len([]rune(p.Texto)) > 1500:
			f.Add(campo("texto"), "O texto pode ter até 1500 caracteres.")
		case p.Tipo == PassoMensagem && p.Texto == "":
			f.Add(campo("texto"), "Informe a mensagem que o vendedor confirmará.")
		}
		if p.DiasDepois < 0 || p.DiasDepois > 365 {
			f.Add(campo("dias_depois"), "Use de 0 a 365 dias.")
		} else if p.DiasDepois < ultimo {
			f.Add(campo("dias_depois"), "Os dias de uma etapa não podem ser inferiores aos da etapa anterior.")
		}
		ultimo = max(ultimo, p.DiasDepois)
		passos = append(passos, p)
	}
	return
}

const cadenciaCols = `c.id, c.nome, c.descricao, c.alvo, c.ativa, c.created_at,
	(SELECT count(*) FROM crm_cadencia_inscricoes i WHERE i.cadencia_id = c.id AND i.situacao = 'ativa')::int`

func lerCadencia(r pgx.Row) (Cadencia, error) {
	var c Cadencia
	err := r.Scan(&c.ID, &c.Nome, &c.Descricao, &c.Alvo, &c.Ativa, &c.CriadaEm, &c.InscricoesAtivas)
	c.Passos = []PassoCadencia{}
	return c, err
}

// passosDe acrescenta os passos (na ordem) a cada cadência da lista.
func passosDe(ctx context.Context, tx pgx.Tx, cs []Cadencia) error {
	if len(cs) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(cs))
	pos := map[uuid.UUID]int{}
	for i, c := range cs {
		ids[i], pos[c.ID] = c.ID, i
	}
	rows, err := tx.Query(ctx, `SELECT cadencia_id, ordem, dias_depois, tipo, titulo, texto FROM crm_cadencia_passos WHERE cadencia_id = ANY($1) ORDER BY cadencia_id, ordem`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var p PassoCadencia
		if err := rows.Scan(&id, &p.Ordem, &p.DiasDepois, &p.Tipo, &p.Titulo, &p.Texto); err != nil {
			return err
		}
		cs[pos[id]].Passos = append(cs[pos[id]].Passos, p)
	}
	return rows.Err()
}

func cadenciaPorID(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Cadencia, error) {
	c, err := lerCadencia(tx.QueryRow(ctx, `SELECT `+cadenciaCols+` FROM crm_cadencias c WHERE c.id = $1`, id))
	if err == pgx.ErrNoRows {
		return c, apperr.NotFound("Cadência")
	}
	if err != nil {
		return c, err
	}
	cs := []Cadencia{c}
	if err := passosDe(ctx, tx, cs); err != nil {
		return c, err
	}
	return cs[0], nil
}

// gravarPassos troca a lista de passos da cadência (a ordem é a da lista).
func gravarPassos(ctx context.Context, tx pgx.Tx, id uuid.UUID, passos []PassoCadenciaInput) error {
	if _, err := tx.Exec(ctx, `DELETE FROM crm_cadencia_passos WHERE cadencia_id = $1`, id); err != nil {
		return err
	}
	for i, p := range passos {
		if _, err := tx.Exec(ctx, `INSERT INTO crm_cadencia_passos (cadencia_id, ordem, dias_depois, tipo, titulo, texto) VALUES ($1, $2, $3, $4, $5, $6)`,
			id, i+1, p.DiasDepois, p.Tipo, p.Titulo, p.Texto); err != nil {
			return err
		}
	}
	return nil
}

// CriarCadencia cria um modelo de cadência (só rotas.editar).
func (s *Service) CriarCadencia(ctx context.Context, in CadenciaInput) (Cadencia, error) {
	if err := perms.Require(ctx, PermEditar); err != nil {
		return Cadencia{}, err
	}
	f := apperr.Fields{}
	nome, alvo, ativa, passos := in.validar(f)
	if err := f.Err(); err != nil {
		return Cadencia{}, err
	}
	var out Cadencia
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var id uuid.UUID
		if err := tx.QueryRow(ctx, `INSERT INTO crm_cadencias (nome, descricao, alvo, ativa, created_by) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
			nome, strings.TrimSpace(in.Descricao), alvo, ativa, num.UUIDOuNil(authctx.Atual(ctx).AtorID())).Scan(&id); err != nil {
			return db.UnicaEmCampo(err, "nome", "Já existe uma cadência com este nome.", "crm_cadencias_nome_uq")
		}
		if err := gravarPassos(ctx, tx, id, passos); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "crm_cadencias", id, "criar", map[string]any{"nome": nome, "passos": len(passos)}); err != nil {
			return err
		}
		var err error
		out, err = cadenciaPorID(ctx, tx, id)
		return err
	})
	return out, err
}

// SalvarCadencia troca nome, alvo, situação e passos. As inscrições ativas seguem no passo em que estão (pela ordem); as que já passaram
// do último passo da lista nova ficam concluídas.
func (s *Service) SalvarCadencia(ctx context.Context, id uuid.UUID, in CadenciaInput) (Cadencia, error) {
	if err := perms.Require(ctx, PermEditar); err != nil {
		return Cadencia{}, err
	}
	f := apperr.Fields{}
	nome, alvo, ativa, passos := in.validar(f)
	if err := f.Err(); err != nil {
		return Cadencia{}, err
	}
	var out Cadencia
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := cadenciaPorID(ctx, tx, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE crm_cadencias SET nome = $2, descricao = $3, alvo = $4, ativa = $5, updated_at = now() WHERE id = $1`,
			id, nome, strings.TrimSpace(in.Descricao), alvo, ativa); err != nil {
			return db.UnicaEmCampo(err, "nome", "Já existe uma cadência com este nome.", "crm_cadencias_nome_uq")
		}
		if err := gravarPassos(ctx, tx, id, passos); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE crm_cadencia_inscricoes SET situacao = 'concluida', proximo_em = NULL, encerrada_em = now()
			WHERE cadencia_id = $1 AND situacao = 'ativa' AND passo_atual > $2`, id, len(passos)); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "crm_cadencias", id, "editar", map[string]any{"nome": nome, "ativa": ativa, "passos": len(passos)}); err != nil {
			return err
		}
		var err error
		out, err = cadenciaPorID(ctx, tx, id)
		return err
	})
	return out, err
}

// ApagarCadencia apaga um modelo que nunca teve inscrição; com inscrições (ativas ou não) a saída é desativar.
func (s *Service) ApagarCadencia(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(perms.SemPlano(ctx), PermEditar); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := cadenciaPorID(ctx, tx, id)
		if err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM crm_cadencia_inscricoes WHERE cadencia_id = $1`, id).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return apperr.Conflict("A cadência já tem inscrições. Desative-a para não receber novas inscrições.")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM crm_cadencias WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "crm_cadencias", id, "apagar", map[string]any{"nome": c.Nome})
	})
}

// ListarCadencias lista os modelos (paginado) com os passos e quantas inscrições ativas cada um tem.
func (s *Service) ListarCadencias(ctx context.Context, fl FiltroCadencias) (PaginaCadencias, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermVer+"|"+PermEditar); err != nil {
		return PaginaCadencias{}, err
	}
	campos := apperr.Fields{}
	db.OpcaoFiltro(campos, "ativa", fl.Ativa, "sim", "nao")
	if err := campos.Err(); err != nil {
		return PaginaCadencias{}, err
	}
	jan := db.NovaJanela(fl.Page, fl.PerPage, 50, 200)
	out := PaginaCadencias{Items: []Cadencia{}, Page: jan.Page, PerPage: jan.Per}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		limite, argsJ := jan.SQLParam(3)
		rows, err := tx.Query(ctx, `SELECT `+cadenciaCols+`, count(*) OVER () FROM crm_cadencias c
			WHERE ($1 = '' OR lower(c.nome) LIKE $1) AND (CASE $2 WHEN 'sim' THEN c.ativa WHEN 'nao' THEN NOT c.ativa ELSE true END)
			ORDER BY c.ativa DESC, lower(c.nome), c.id`+limite, append([]any{like(fl.Q), fl.Ativa}, argsJ...)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c Cadencia
			if err := rows.Scan(&c.ID, &c.Nome, &c.Descricao, &c.Alvo, &c.Ativa, &c.CriadaEm, &c.InscricoesAtivas, &out.Total); err != nil {
				return err
			}
			c.Passos = []PassoCadencia{}
			out.Items = append(out.Items, c)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		return passosDe(ctx, tx, out.Items)
	})
	return out, err
}

// VerCadencia devolve um modelo com os passos.
func (s *Service) VerCadencia(ctx context.Context, id uuid.UUID) (Cadencia, error) {
	if err := perms.Require(ctx, PermVisitar+"|"+PermVer+"|"+PermEditar); err != nil {
		return Cadencia{}, err
	}
	var out Cadencia
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		out, err = cadenciaPorID(ctx, tx, id)
		return err
	})
	return out, err
}
