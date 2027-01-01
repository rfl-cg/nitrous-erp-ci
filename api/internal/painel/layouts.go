package painel

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/perms"
)

const (
	maxLayouts     = 20
	maxItens       = 40
	maxBytesLayout = 16 * 1024
	versaoEsquema  = 1
)

type PainelItem struct {
	UID     string            `json:"uid" minLength:"1" maxLength:"40" doc:"Identificador do widget dentro do layout (a web escolhe)"`
	Tipo    string            `json:"tipo" doc:"Tipo do catálogo (GET /painel/catalogo)"`
	Tamanho string            `json:"tamanho" enum:"S,M,L"`
	Opcoes  map[string]string `json:"opcoes" doc:"Opções do widget; as aceitas estão no catálogo"`
}

type PainelLayout struct {
	ID        uuid.UUID    `json:"id"`
	Nome      string       `json:"nome"`
	Padrao    bool         `json:"padrao" doc:"Layout de entrada da pessoa"`
	Itens     []PainelItem `json:"itens"`
	CreatedAt time.Time    `json:"created_at"`
	UpdatedAt time.Time    `json:"updated_at"`
}

type PainelLayoutEntrada struct {
	Nome   string       `json:"nome" minLength:"1" maxLength:"40"`
	Itens  []PainelItem `json:"itens" maxItems:"40"`
	Padrao bool         `json:"padrao,omitempty" required:"false" doc:"Apenas na criação: já é criado como padrão"`
}

type PainelLayoutLista struct {
	Items []PainelLayout `json:"items"`
}

type conteudo struct {
	Versao int          `json:"versao"`
	Itens  []PainelItem `json:"itens"`
}

// usuario devolve o usuário logado. Chave de API e OAuth não têm layout (é preferência de tela).
func usuario(ctx context.Context) (authctx.Principal, error) {
	p, err := perms.Principal(ctx)
	if err != nil {
		return p, err
	}
	if p.UserID == uuid.Nil {
		return p, apperr.Forbidden("Layouts do painel são de usuários logados.")
	}
	return p, nil
}

func validarLayout(nome string, itens []PainelItem) (string, error) {
	f := apperr.Fields{}
	nome = strings.TrimSpace(nome)
	if n := utf8.RuneCountInString(nome); n < 1 || n > 40 {
		f.Add("nome", "Informe um nome de até 40 caracteres.")
	}
	if len(itens) > maxItens {
		f.Add("itens", fmt.Sprintf("O layout aceita até %d widgets.", maxItens))
	}
	vistos := map[string]bool{}
	for i, it := range itens {
		campo := fmt.Sprintf("itens[%d]", i)
		if it.UID == "" || utf8.RuneCountInString(it.UID) > 40 {
			f.Add(campo+".uid", "Informe um identificador de até 40 caracteres.")
		} else if vistos[it.UID] {
			f.Add(campo+".uid", "Identificador repetido.")
		}
		vistos[it.UID] = true
		d, ok := porTipo[it.Tipo]
		if !ok {
			f.Add(campo+".tipo", "Tipo de widget desconhecido.")
			continue
		}
		permitido := false
		for _, t := range d.Tamanhos {
			permitido = permitido || t == it.Tamanho
		}
		if !permitido {
			f.Add(campo+".tamanho", "Tamanho não permitido para este widget.")
		}
		d.validarOpcoes(campo+".opcoes", it.Opcoes, f)
	}
	if err := f.Err(); err != nil {
		return nome, err
	}
	return nome, nil
}

func normalizar(itens []PainelItem) []PainelItem {
	if itens == nil {
		return []PainelItem{}
	}
	for i := range itens {
		if itens[i].Opcoes == nil {
			itens[i].Opcoes = map[string]string{}
		}
	}
	return itens
}

func serializar(itens []PainelItem) ([]byte, error) {
	b, err := json.Marshal(conteudo{Versao: versaoEsquema, Itens: normalizar(itens)})
	if err != nil {
		return nil, err
	}
	if len(b) > maxBytesLayout {
		return nil, apperr.Invalid(map[string]string{"itens": "O layout excede 16 KB."})
	}
	return b, nil
}

func lerLayout(r pgx.CollectableRow) (PainelLayout, error) {
	var l PainelLayout
	var raw []byte
	if err := r.Scan(&l.ID, &l.Nome, &raw, &l.Padrao, &l.CreatedAt, &l.UpdatedAt); err != nil {
		return l, err
	}
	var c conteudo
	if err := json.Unmarshal(raw, &c); err != nil {
		return l, err
	}
	l.Itens = normalizar(c.Itens)
	return l, nil
}

const colunasLayout = `id, nome, itens, padrao, created_at, updated_at`

func (s *Service) ListarLayouts(ctx context.Context) (PainelLayoutLista, error) {
	p, err := usuario(ctx)
	if err != nil {
		return PainelLayoutLista{}, err
	}
	out := PainelLayoutLista{Items: []PainelLayout{}}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+colunasLayout+` FROM painel_layouts WHERE user_id = $1 ORDER BY padrao DESC, lower(nome), id`, p.UserID)
		if err != nil {
			return err
		}
		out.Items, err = pgx.CollectRows(rows, lerLayout)
		if out.Items == nil {
			out.Items = []PainelLayout{}
		}
		return err
	})
	return out, err
}

func (s *Service) obter(ctx context.Context, tx pgx.Tx, id, user uuid.UUID) (PainelLayout, error) {
	rows, err := tx.Query(ctx, `SELECT `+colunasLayout+` FROM painel_layouts WHERE id = $1 AND user_id = $2`, id, user)
	if err != nil {
		return PainelLayout{}, err
	}
	l, err := pgx.CollectOneRow(rows, lerLayout)
	if err == pgx.ErrNoRows {
		return l, apperr.NotFound("Layout")
	}
	return l, err
}

func (s *Service) CriarLayout(ctx context.Context, in PainelLayoutEntrada) (PainelLayout, error) {
	p, err := usuario(ctx)
	if err != nil {
		return PainelLayout{}, err
	}
	nome, err := validarLayout(in.Nome, in.Itens)
	if err != nil {
		return PainelLayout{}, err
	}
	raw, err := serializar(in.Itens)
	if err != nil {
		return PainelLayout{}, err
	}
	var out PainelLayout
	err = s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		defer func() {
			if err == nil {
				err = audit.Log(ctx, tx, "painel_layout", out.ID, "criado", nil)
			}
		}()
		var n int
		if err := travar(ctx, tx, p.UserID); err != nil { // dois cadastros simultâneos não passam do limite
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM painel_layouts WHERE user_id = $1`, p.UserID).Scan(&n); err != nil {
			return err
		}
		if n >= maxLayouts {
			return apperr.Conflict(fmt.Sprintf("Você já tem %d layouts. Exclua um para salvar outro.", maxLayouts))
		}
		id := uuid.New()
		if in.Padrao {
			if _, err := tx.Exec(ctx, `UPDATE painel_layouts SET padrao = false WHERE user_id = $1 AND padrao`, p.UserID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO painel_layouts (id, tenant_id, user_id, nome, itens, padrao) VALUES ($1, $2, $3, $4, $5, $6)`,
			id, p.TenantID, p.UserID, nome, raw, in.Padrao); err != nil {
			return duplicado(err)
		}
		out, err = s.obter(ctx, tx, id, p.UserID)
		return err
	})
	return out, err
}

func duplicado(err error) error {
	err = db.UnicaEmConflito(err, "Outro layout acabou de ser definido como padrão. Tente novamente.", "painel_layouts_padrao_uq")
	return db.UnicaEmConflito(err, "Você já tem um layout com esse nome.")
}

// travar serializa as escritas de layout de um usuário (limite de layouts e padrão único).
func travar(ctx context.Context, tx pgx.Tx, user uuid.UUID) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "painel_layouts:"+user.String())
	return err
}

func (s *Service) AtualizarLayout(ctx context.Context, id uuid.UUID, in PainelLayoutEntrada) (PainelLayout, error) {
	p, err := usuario(ctx)
	if err != nil {
		return PainelLayout{}, err
	}
	nome, err := validarLayout(in.Nome, in.Itens)
	if err != nil {
		return PainelLayout{}, err
	}
	raw, err := serializar(in.Itens)
	if err != nil {
		return PainelLayout{}, err
	}
	var out PainelLayout
	err = s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		retrato, err := audit.Retratar(ctx, tx, `SELECT * FROM painel_layouts WHERE id = $1`, id)
		if err != nil {
			return err
		}
		defer func() {
			if err == nil && retrato.Mudou(ctx, &err) {
				err = audit.Log(ctx, tx, "painel_layout", id, "atualizado", nil)
			}
		}()
		if err := travar(ctx, tx, p.UserID); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE painel_layouts SET nome = $3, itens = $4, updated_at = now() WHERE id = $1 AND user_id = $2`, id, p.UserID, nome, raw)
		if err != nil {
			return duplicado(err)
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound("Layout")
		}
		out, err = s.obter(ctx, tx, id, p.UserID)
		return err
	})
	return out, err
}

func (s *Service) ExcluirLayout(ctx context.Context, id uuid.UUID) error {
	p, err := usuario(ctx)
	if err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		defer func() {
			if err == nil {
				err = audit.Log(ctx, tx, "painel_layout", id, "excluido", nil)
			}
		}()
		tag, err := tx.Exec(ctx, `DELETE FROM painel_layouts WHERE id = $1 AND user_id = $2`, id, p.UserID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound("Layout")
		}
		return nil
	})
}

// DefinirPadrao marca o layout como o de entrada (no máximo um por usuário); desmarcar volta ao modelo do perfil.
func (s *Service) DefinirPadrao(ctx context.Context, id uuid.UUID, padrao bool) (PainelLayout, error) {
	p, err := usuario(ctx)
	if err != nil {
		return PainelLayout{}, err
	}
	var out PainelLayout
	err = s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		if err := travar(ctx, tx, p.UserID); err != nil {
			return err
		}
		retrato, err := audit.Retratar(ctx, tx, `SELECT id, padrao FROM painel_layouts WHERE user_id = $1`, p.UserID)
		if err != nil {
			return err
		}
		defer func() {
			if err == nil && retrato.Mudou(ctx, &err) {
				if padrao {
					err = audit.Log(ctx, tx, "painel_layout", id, "padrao_definido", nil)
				} else {
					err = audit.Log(ctx, tx, "painel_layout", id, "padrao_removido", nil)
				}
			}
		}()
		if _, err := s.obter(ctx, tx, id, p.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE painel_layouts SET padrao = false WHERE user_id = $1 AND padrao AND id <> $2`, p.UserID, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE painel_layouts SET padrao = $3 WHERE id = $1 AND user_id = $2`, id, p.UserID, padrao); err != nil {
			return err
		}
		out, err = s.obter(ctx, tx, id, p.UserID)
		return err
	})
	return out, err
}
