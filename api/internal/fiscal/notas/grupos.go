package notas

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/busca"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// ---------- Grupos de tributação ----------

type GrupoTributacaoInput struct {
	edicao.Precondicao
	Nome   string            `json:"nome" minLength:"1" maxLength:"120" doc:"Como o grupo aparece nos cadastros de produto e de natureza"`
	Regras []RegraTributacao `json:"regras" minItems:"1" maxItems:"30" doc:"Regra para qualquer estado por regime de ICMS (ufs vazio) e regras por estado de destino"`
}

type GrupoTributacao struct {
	AtualizadoEm       time.Time         `json:"atualizado_em"`
	SomenteHomologacao bool              `json:"somente_homologacao"`
	ID                 uuid.UUID         `json:"id"`
	Nome               string            `json:"nome"`
	Regras             []RegraTributacao `json:"regras"`
	EmNaturezas        int               `json:"em_naturezas" doc:"Naturezas de operação que usam o grupo"`
	EmItens            int               `json:"em_itens" doc:"Produtos que apontam para o grupo pelo nome"`
	EmRegrasNCM        int               `json:"em_regras_ncm" doc:"Regras por NCM que apontam para o grupo pelo nome"`
	CriadoEm           time.Time         `json:"criado_em"`
}

// regraUsaGrupoSQL é verdadeira quando alguma regra fiscal da coluna `col` aponta para o grupo de tributação `nome` (expressão SQL),
// ignorando maiúsculas e espaços nas pontas, como o motor e o editor.
func regraUsaGrupoSQL(col, nome string) string {
	return `EXISTS(SELECT 1 FROM jsonb_array_elements(` + col + `) r WHERE lower(btrim(r->>'grupo_tributacao')) = lower(btrim(` + nome + `)))`
}

var grupoCols = `g.id, g.somente_homologacao, g.nome, g.regras,
	(SELECT count(*) FROM fiscal_naturezas n WHERE n.grupo_id = g.id)::int,
	(SELECT count(*) FROM itens i WHERE i.deleted_at IS NULL AND i.regras_fiscais <> '[]'::jsonb AND ` + regraUsaGrupoSQL("i.regras_fiscais", "g.nome") + `)::int,
	(SELECT count(*) FROM fiscal_regras_ncm r WHERE ` + regraUsaGrupoSQL("r.regras", "g.nome") + `)::int,
	g.created_at, g.updated_at`

// regrasNCMQueUsam conta as «Regras por NCM» que apontam para o grupo de tributação pelo nome.
func regrasNCMQueUsam(ctx context.Context, tx pgx.Tx, nome string) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM fiscal_regras_ncm r WHERE `+regraUsaGrupoSQL("r.regras", "$1"), nome).Scan(&n)
	return n, err
}

// gruposDeProdutosQueUsam conta os grupos de produtos com regra fiscal apontando para o grupo de tributação pelo nome: essas regras
// valem na nota para os produtos sem regra própria, então renomear ou excluir o grupo quebraria o vínculo.
func gruposDeProdutosQueUsam(ctx context.Context, tx pgx.Tx, nome string) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM grupos_produtos p WHERE `+regraUsaGrupoSQL("p.regras_fiscais", "$1"), nome).Scan(&n)
	return n, err
}

func lerGrupo(r pgx.Row) (GrupoTributacao, error) {
	var g GrupoTributacao
	var raw []byte
	if err := r.Scan(&g.ID, &g.SomenteHomologacao, &g.Nome, &raw, &g.EmNaturezas, &g.EmItens, &g.EmRegrasNCM, &g.CriadoEm, &g.AtualizadoEm); err != nil {
		return g, err
	}
	if err := json.Unmarshal(raw, &g.Regras); err != nil {
		return g, err
	}
	if g.Regras == nil {
		g.Regras = []RegraTributacao{}
	}
	return g, nil
}

func podeVerAux(ctx context.Context) error {
	return perms.Require(ctx, "fiscal.auxiliares.ver|fiscal.notas.ver|fiscal.notas.criar|fiscal.notas.editar")
}

func (s *Service) paginar(ctx context.Context, lp httpapi.ListParams) db.Janela {
	return s.db.Janela(ctx, lp.Page, lp.PerPage, 500)
}

func (s *Service) ListarGrupos(ctx context.Context, lp httpapi.ListParams) (httpapi.Page[GrupoTributacao], error) {
	out := httpapi.Page[GrupoTributacao]{Items: []GrupoTributacao{}}
	if err := podeVerAux(ctx); err != nil {
		return out, err
	}
	j := s.paginar(ctx, lp)
	out.Page, out.PerPage = j.Page, j.Per
	ord := "g.nome " + db.DirecaoDe(lp.Order)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		col, termos := busca.SemAcento("g.nome"), busca.Termos(lp.Q)
		fuzzy, err := busca.Sonda(ctx, tx, "fiscal_grupos", busca.SemAcento("nome"), termos)
		if err != nil {
			return err
		}
		cond, args := busca.Todas(col, termos, fuzzy, false, nil)
		if cond == "" {
			cond = "true"
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM fiscal_grupos g WHERE NOT g.somente_homologacao AND `+cond, args...).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := j.SQLParam(len(args) + 1)
		args = append(args, argsJ...)
		rows, err := tx.Query(ctx, `SELECT `+grupoCols+` FROM fiscal_grupos g WHERE NOT g.somente_homologacao AND `+cond+` ORDER BY `+ord+limite, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			g, err := lerGrupo(rows)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, g)
		}
		return rows.Err()
	})
	return out, err
}

func obterGrupo(ctx context.Context, tx pgx.Tx, id uuid.UUID) (GrupoTributacao, error) {
	g, err := lerGrupo(tx.QueryRow(ctx, `SELECT `+grupoCols+` FROM fiscal_grupos g WHERE g.id = $1`, id))
	if err == pgx.ErrNoRows {
		return g, apperr.NotFound("Grupo de tributação")
	}
	return g, err
}

func (s *Service) ObterGrupo(ctx context.Context, id uuid.UUID) (GrupoTributacao, error) {
	if err := podeVerAux(ctx); err != nil {
		return GrupoTributacao{}, err
	}
	var g GrupoTributacao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		g, err = obterGrupo(ctx, tx, id)
		return err
	})
	return g, err
}

func (s *Service) SalvarGrupo(ctx context.Context, id uuid.UUID, in GrupoTributacaoInput) (GrupoTributacao, error) {
	acao := "fiscal.auxiliares.criar"
	if id != uuid.Nil {
		acao = "fiscal.auxiliares.editar"
	}
	if err := perms.Require(ctx, acao); err != nil {
		return GrupoTributacao{}, err
	}
	in.Nome = strings.TrimSpace(in.Nome)
	f := apperr.Fields{}
	if in.Nome == "" {
		f.Add("nome", "Informe o nome do grupo.")
	}
	geraisPorRegime := map[int]bool{}
	for i := range in.Regras {
		ValidarRegra(f, fmt.Sprintf("regras[%d]", i), &in.Regras[i])
		digitos := len(in.Regras[i].ICMS.Situacao)
		if len(in.Regras[i].UFs) == 0 {
			if geraisPorRegime[digitos] {
				f.Add("regras", "Cadastre apenas uma regra para qualquer estado por regime de ICMS.")
			}
			geraisPorRegime[digitos] = true
		} else if _, usado := geraisPorRegime[digitos]; !usado {
			geraisPorRegime[digitos] = false
		}
	}
	if !geraisPorRegime[2] && !geraisPorRegime[3] {
		f.Add("regras", "Cadastre uma regra para qualquer estado (sem estados marcados); as demais valem para estados específicos.")
	}
	if geral, usado := geraisPorRegime[2]; usado && !geral {
		f.Add("regras", "Cadastre uma regra CST para qualquer estado (sem estados marcados).")
	}
	if geral, usado := geraisPorRegime[3]; usado && !geral {
		f.Add("regras", "Cadastre uma regra CSOSN para qualquer estado (sem estados marcados).")
	}
	if err := f.Err(); err != nil {
		return GrupoTributacao{}, err
	}
	raw, _ := json.Marshal(in.Regras)
	var out GrupoTributacao
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		acaoLog := "atualizado"
		if id == uuid.Nil {
			id, acaoLog = uuid.Must(uuid.NewV7()), "criado"
			if _, err := tx.Exec(ctx, `INSERT INTO fiscal_grupos (id, tenant_id, nome, regras, created_by, somente_homologacao) VALUES ($1, app_tenant(), $2, $3, $4, $5)`,
				id, in.Nome, raw, authctx.Atual(ctx).AtorID(), ctx.Value(contextoHomologacao{}) == true); err != nil {
				return db.ConflitoEmCampo(err, "nome", "Já existe um grupo com este nome.")
			}
		} else {
			if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Grupo de tributação", `SELECT updated_at FROM fiscal_grupos WHERE id = $1 FOR UPDATE`, id); err != nil {
				return err
			}
			antes, err := obterGrupo(ctx, tx, id)
			if err != nil {
				return err
			}
			if antes.SomenteHomologacao {
				return apperr.Conflict("Cadastro reservado ao roteiro de homologação.")
			}
			mudouNome := !strings.EqualFold(antes.Nome, in.Nome) // só a caixa não quebra o vínculo
			if mudouNome && antes.EmItens > 0 {
				return apperr.Invalid(map[string]string{"nome": "Este grupo é usado por " + texto.Plural(antes.EmItens, "produto", "produtos") + " pelo nome; renomear quebraria o vínculo."})
			}
			if mudouNome {
				usos, err := gruposDeProdutosQueUsam(ctx, tx, antes.Nome)
				if err != nil {
					return err
				}
				if usos > 0 {
					return apperr.Invalid(map[string]string{"nome": "Este grupo é usado nas regras fiscais de " + texto.Plural(usos, "grupo de produtos", "grupos de produtos") + " pelo nome; renomear quebraria o vínculo."})
				}
				if usos, err = regrasNCMQueUsam(ctx, tx, antes.Nome); err != nil {
					return err
				}
				if usos > 0 {
					return apperr.Invalid(map[string]string{"nome": "Este grupo é usado em " + texto.Plural(usos, "regra por NCM", "regras por NCM") + " pelo nome; renomear quebraria o vínculo."})
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE fiscal_grupos SET nome = $2, regras = $3, updated_at = now() WHERE id = $1`, id, in.Nome, raw); err != nil {
				return db.ConflitoEmCampo(err, "nome", "Já existe um grupo com este nome.")
			}
		}
		if err := audit.Log(ctx, tx, "fiscal_grupo", id, acaoLog, map[string]any{"nome": in.Nome}); err != nil {
			return err
		}
		var err error
		out, err = obterGrupo(ctx, tx, id)
		return err
	})
	return out, err
}

func (s *Service) ExcluirGrupo(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "fiscal.auxiliares.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		g, err := obterGrupo(ctx, tx, id)
		if err != nil {
			return err
		}
		if g.EmNaturezas > 0 {
			return apperr.Conflict("Este grupo é usado por " + texto.Plural(g.EmNaturezas, "natureza de operação. Troque o grupo dela", "naturezas de operação. Troque o grupo delas") + " antes de excluir.")
		}
		if g.EmItens > 0 {
			return apperr.Conflict("Este grupo é usado por " + texto.Plural(g.EmItens, "produto. Troque o grupo dele", "produtos. Troque o grupo deles") + " antes de excluir.")
		}
		usos, err := gruposDeProdutosQueUsam(ctx, tx, g.Nome)
		if err != nil {
			return err
		}
		if usos > 0 {
			return apperr.Conflict("Este grupo é usado nas regras fiscais de " + texto.Plural(usos, "grupo de produtos. Troque a regra dele", "grupos de produtos. Troque a regra deles") + " antes de excluir.")
		}
		if usos, err = regrasNCMQueUsam(ctx, tx, g.Nome); err != nil {
			return err
		}
		if usos > 0 {
			return apperr.Conflict("Este grupo é usado em " + texto.Plural(usos, "regra por NCM. Troque-a", "regras por NCM. Troque-as") + " antes de excluir.")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM fiscal_grupos WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "fiscal_grupo", id, "excluido", map[string]any{"nome": g.Nome})
	})
}
