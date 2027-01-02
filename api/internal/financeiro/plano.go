package financeiro

import (
	"context"
	"fmt"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/implantacao"
	"nitrous/api/internal/platform/texto"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/perms"
)

// ---------- Plano de contas ----------

type FinPlanoConta struct {
	ID             uuid.UUID  `json:"id"`
	ParentID       *uuid.UUID `json:"parent_id"`
	Codigo         string     `json:"codigo" doc:"Classificação hierárquica: 1, 1.1, 1.1.3…"`
	Nome           string     `json:"nome"`
	Nivel          int        `json:"nivel" enum:"1,2,3" doc:"1 = ramo (pagamentos ou recebimentos), 2 = conta mãe, 3 = conta (recebe lançamentos)"`
	Movimentacao   string     `json:"movimentacao" enum:"pagamento,recebimento"`
	CategoriaDREID *uuid.UUID `json:"categoria_dre_id"`
	CategoriaDRE   string     `json:"categoria_dre" doc:"Vazio: não é exibido na DRE"`
	Ativo          bool       `json:"ativo"`
	Sistema        bool       `json:"sistema" doc:"Conta de fábrica: não pode ser excluída"`
	EmUso          int        `json:"em_uso" readOnly:"true" doc:"Lançamentos, rateios, contas fixas e parcelas de venda que usam a conta"`
	AtualizadoEm   time.Time  `json:"atualizado_em"`
}

type FinPlanoContaInput struct {
	edicao.Precondicao
	ContaMaeID *uuid.UUID `json:"conta_mae_id,omitempty" required:"false" doc:"Apenas na criação: conta superior (nível 2) da nova conta"`
	Nome       string     `json:"nome" minLength:"1" maxLength:"80"`
	Ativo      *bool      `json:"ativo,omitempty" required:"false"`
}

const planoCols = `p.id, p.parent_id, p.codigo, p.nome, p.nivel::int, p.movimentacao, p.categoria_dre_id, coalesce(c.nome,''), p.ativo, p.sistema,
	((SELECT count(*) FROM lancamentos l WHERE l.plano_conta_id = p.id AND l.deleted_at IS NULL)
	+ (SELECT count(*) FROM lancamento_rateios r WHERE r.plano_conta_id = p.id)
	+ (SELECT count(*) FROM contas_fixas f WHERE f.plano_conta_id = p.id AND f.deleted_at IS NULL)
	+ (SELECT count(*) FROM tabela_rateio_itens t WHERE t.plano_conta_id = p.id)
	+ (SELECT count(*) FROM conta_fixa_rateios x WHERE x.plano_conta_id = p.id AND ` + rateioFixaValeSQL + `)
	+ (SELECT count(*) FROM pedido_parcelas pp WHERE pp.plano_conta_id = p.id))::int, p.updated_at`

const planoFrom = ` FROM plano_contas p LEFT JOIN categorias_dre c ON c.id = p.categoria_dre_id`

const ordemCodigo = ` ORDER BY string_to_array(p.codigo, '.')::int[]`

func (s *Service) ListarPlanoContas(ctx context.Context, movimentacao string) ([]FinPlanoConta, error) {
	if err := podeVerAux(ctx); err != nil {
		return nil, err
	}
	var out []FinPlanoConta
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+planoCols+planoFrom+` WHERE ($1 = '' OR p.movimentacao = $1)`+ordemCodigo, movimentacao)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[FinPlanoConta])
		return err
	})
	if out == nil {
		out = []FinPlanoConta{}
	}
	return out, err
}

func obterPlano(ctx context.Context, tx pgx.Tx, id uuid.UUID) (FinPlanoConta, error) {
	rows, err := tx.Query(ctx, `SELECT `+planoCols+planoFrom+` WHERE p.id = $1`, id)
	if err != nil {
		return FinPlanoConta{}, err
	}
	p, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[FinPlanoConta])
	if err == pgx.ErrNoRows {
		return p, apperr.NotFound("Conta do plano de contas")
	}
	return p, err
}

func (s *Service) SalvarPlanoConta(ctx context.Context, id uuid.UUID, in FinPlanoContaInput) (FinPlanoConta, error) {
	if err := perms.Require(ctx, perms.CriarOuEditar("financeiro.auxiliares", id)); err != nil {
		return FinPlanoConta{}, err
	}
	in.Nome = strings.TrimSpace(in.Nome)
	if in.Nome == "" {
		return FinPlanoConta{}, apperr.Invalid(map[string]string{"nome": "Informe o nome."})
	}
	ativo := in.Ativo == nil || *in.Ativo
	var out FinPlanoConta
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		acao := "atualizada"
		if id == uuid.Nil {
			if in.ContaMaeID == nil {
				return apperr.Invalid(map[string]string{"conta_mae_id": "Escolha a conta mãe."})
			}
			f := apperr.Fields{}
			if err := confere(ctx, tx, f, "conta_mae_id", "contas_mae", *in.ContaMaeID); err != nil {
				return err
			}
			if err := f.Err(); err != nil {
				return err
			}
			mae, err := obterPlano(ctx, tx, *in.ContaMaeID)
			if err != nil {
				return err
			}
			var ultimo int
			if err := tx.QueryRow(ctx, `SELECT coalesce(max((string_to_array(codigo, '.'))[3]::int), 0) FROM plano_contas WHERE parent_id = $1`, mae.ID).Scan(&ultimo); err != nil {
				return err
			}
			id, acao = uuid.Must(uuid.NewV7()), "criada"
			if _, err := tx.Exec(ctx, `INSERT INTO plano_contas (id, tenant_id, parent_id, codigo, nome, nivel, movimentacao, ativo)
				VALUES ($1, app_tenant(), $2, $3, $4, 3, $5, $6)`, id, mae.ID, mae.Codigo+"."+strconv.Itoa(ultimo+1), in.Nome, mae.Movimentacao, ativo); err != nil {
				return err
			}
		} else {
			if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Conta do plano de contas", `SELECT updated_at FROM plano_contas WHERE id = $1 FOR NO KEY UPDATE`, id); err != nil {
				return err
			}
			antes, err := obterPlano(ctx, tx, id)
			if err != nil {
				return err
			}
			if antes.Nivel < 3 && !ativo {
				return apperr.Invalid(map[string]string{"ativo": "Só as contas do último nível podem ser inativadas."})
			}
			if _, err := tx.Exec(ctx, `UPDATE plano_contas SET nome = $2, ativo = $3 WHERE id = $1`, id, in.Nome, ativo); err != nil {
				return err
			}
		}
		var err error
		if out, err = obterPlano(ctx, tx, id); err != nil {
			return err
		}
		if !out.Sistema { // conta de fábrica não prova revisão
			if _, err := implantacao.Marcar(ctx, tx, implantacao.PlanoContas); err != nil {
				return err
			}
		}
		return audit.Log(ctx, tx, "plano_conta", id, acao, map[string]any{"codigo": out.Codigo, "nome": out.Nome})
	})
	return out, err
}

func (s *Service) ExcluirPlanoConta(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "financeiro.auxiliares.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := LimparRateiosFixosVencidos(ctx, tx, id); err != nil { // recusada a exclusão, a transação desfaz a limpeza
			return err
		}
		p, err := obterPlano(ctx, tx, id)
		if err != nil {
			return err
		}
		if p.Sistema {
			return apperr.Conflict("Esta conta faz parte do plano padrão e não pode ser excluída. Caso não a utilize, inative-a.")
		}
		if p.Nivel < 3 {
			return apperr.Conflict("Só as contas do último nível podem ser excluídas.")
		}
		if p.EmUso > 0 {
			return apperr.Conflict("Esta conta está em uso (lançamentos, rateios, contas fixas ou parcelas de venda). Inative-a em vez de excluir.")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM plano_contas WHERE id = $1`, id); err != nil {
			return err
		}
		if _, err := implantacao.Marcar(ctx, tx, implantacao.PlanoContas); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "plano_conta", id, "excluida", map[string]any{"codigo": p.Codigo, "nome": p.Nome})
	})
}

// ---------- Categorias da DRE ----------

type FinCategoriaConta struct {
	ID     uuid.UUID `json:"id"`
	Codigo string    `json:"codigo"`
	Nome   string    `json:"nome"`
}

type FinCategoriaDRE struct {
	ID           uuid.UUID           `json:"id"`
	ParentID     *uuid.UUID          `json:"parent_id" doc:"Grupo (linha principal) a que pertence; vazio: linha principal"`
	GrupoNome    string              `json:"grupo_nome"`
	Nome         string              `json:"nome"`
	Tipo         string              `json:"tipo" enum:"receita,despesa,totalizador" doc:"Receita soma, despesa subtrai, totalizador acumula as linhas acima"`
	Padrao       string              `json:"padrao" doc:"Categoria usada pelo sistema para lançar automaticamente (não pode ser excluída)"`
	Ativo        bool                `json:"ativo"`
	Ordem        int                 `json:"ordem"`
	Contas       []FinCategoriaConta `json:"contas" doc:"Contas do plano de contas somadas nesta linha"`
	QtdFilhas    int                 `json:"qtd_filhas" readOnly:"true"`
	AtualizadoEm time.Time           `json:"atualizado_em"`
}

type FinCategoriaDREInput struct {
	edicao.Precondicao
	ParentID *uuid.UUID  `json:"parent_id,omitempty" required:"false"`
	Nome     string      `json:"nome" minLength:"1" maxLength:"80"`
	Tipo     string      `json:"tipo" enum:"receita,despesa,totalizador"`
	Ativo    *bool       `json:"ativo,omitempty" required:"false"`
	ContaIDs []uuid.UUID `json:"conta_ids,omitempty" maxItems:"1000" required:"false" doc:"Contas do plano de contas desta linha. Cada conta pertence a uma única categoria."`
}

const categoriaSel = `SELECT c.id, c.parent_id, coalesce(g.nome,''), c.nome, c.tipo, coalesce(c.padrao,''), c.ativo, c.ordem,
	(SELECT count(*) FROM categorias_dre x WHERE x.parent_id = c.id)::int, c.updated_at
	FROM categorias_dre c LEFT JOIN categorias_dre g ON g.id = c.parent_id`

func escanearCategorias(ctx context.Context, tx pgx.Tx, where string, args ...any) ([]FinCategoriaDRE, error) {
	// x:ok sql: where é literal passado pelos chamadores do pacote (vazio ou «WHERE c.id = $1»)
	rows, err := tx.Query(ctx, categoriaSel+where+` ORDER BY coalesce(g.ordem, c.ordem), (c.parent_id IS NOT NULL), c.ordem, c.nome`, args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (FinCategoriaDRE, error) {
		var c FinCategoriaDRE
		err := r.Scan(&c.ID, &c.ParentID, &c.GrupoNome, &c.Nome, &c.Tipo, &c.Padrao, &c.Ativo, &c.Ordem, &c.QtdFilhas, &c.AtualizadoEm)
		c.Contas = []FinCategoriaConta{}
		return c, err
	})
	if err != nil {
		return nil, err
	}
	idx := map[uuid.UUID]*FinCategoriaDRE{}
	for i := range out {
		idx[out[i].ID] = &out[i]
	}
	cr, err := tx.Query(ctx, `SELECT categoria_dre_id, id, codigo, nome FROM plano_contas WHERE categoria_dre_id IS NOT NULL ORDER BY string_to_array(codigo, '.')::int[]`)
	if err != nil {
		return nil, err
	}
	defer cr.Close()
	for cr.Next() {
		var cid uuid.UUID
		var c FinCategoriaConta
		if err := cr.Scan(&cid, &c.ID, &c.Codigo, &c.Nome); err != nil {
			return nil, err
		}
		if x := idx[cid]; x != nil {
			x.Contas = append(x.Contas, c)
		}
	}
	return out, cr.Err()
}

func (s *Service) ListarCategoriasDRE(ctx context.Context) ([]FinCategoriaDRE, error) {
	if err := podeVerAux(ctx); err != nil {
		return nil, err
	}
	var out []FinCategoriaDRE
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out, err = escanearCategorias(ctx, tx, ``)
		return err
	})
	if out == nil {
		out = []FinCategoriaDRE{}
	}
	return out, err
}

func obterCategoria(ctx context.Context, tx pgx.Tx, id uuid.UUID) (FinCategoriaDRE, error) {
	l, err := escanearCategorias(ctx, tx, ` WHERE c.id = $1`, id)
	if err != nil {
		return FinCategoriaDRE{}, err
	}
	if len(l) == 0 {
		return FinCategoriaDRE{}, apperr.NotFound("Categoria da DRE")
	}
	return l[0], nil
}

func (s *Service) SalvarCategoriaDRE(ctx context.Context, id uuid.UUID, in FinCategoriaDREInput) (FinCategoriaDRE, error) {
	if err := perms.Require(ctx, perms.CriarOuEditar("financeiro.auxiliares", id)); err != nil {
		return FinCategoriaDRE{}, err
	}
	in.Nome = strings.TrimSpace(in.Nome)
	f := apperr.Fields{}
	if !texto.CabeLista(f, "conta_ids", len(in.ContaIDs), texto.MaxIDsLote, "A lista de contas") {
		return FinCategoriaDRE{}, f.Err()
	}
	if in.Nome == "" {
		f.Add("nome", "Informe o nome.")
	}
	ativo := in.Ativo == nil || *in.Ativo
	var out FinCategoriaDRE
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := edicao.TravarColecao(ctx, tx, "categorias_dre"); err != nil {
			return err
		}
		var antes FinCategoriaDRE
		if id != uuid.Nil {
			if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Categoria da DRE", `SELECT updated_at FROM categorias_dre WHERE id = $1 FOR UPDATE`, id); err != nil {
				return err
			}
			var err error
			if antes, err = obterCategoria(ctx, tx, id); err != nil {
				return err
			}
			if antes.Padrao != "" && antes.Tipo != in.Tipo {
				f.Add("tipo", "Esta categoria é usada pelo sistema; o tipo não pode ser alterado.")
			}
			if antes.QtdFilhas > 0 && in.ParentID != nil {
				f.Add("parent_id", "Este grupo contém linhas; não pode ser movido para outro grupo.")
			}
			if in.ParentID != nil && *in.ParentID == id {
				f.Add("parent_id", "Um grupo não pode ser subgrupo de si mesmo.")
			}
		}
		if in.ParentID != nil {
			var pai *uuid.UUID
			var tipoPai string
			if err := tx.QueryRow(ctx, `SELECT parent_id, tipo FROM categorias_dre WHERE id = $1`, *in.ParentID).Scan(&pai, &tipoPai); err != nil {
				f.Add("parent_id", "Grupo não encontrado.")
			} else if pai != nil {
				f.Add("parent_id", "Escolha um grupo principal (as linhas só têm um nível de grupo).")
			}
			if in.Tipo == "totalizador" {
				f.Add("tipo", "Uma linha dentro de um grupo é receita ou despesa; o totalizador é sempre uma linha principal.")
			}
		}
		if len(in.ContaIDs) > 0 {
			if in.Tipo == "totalizador" {
				f.Add("conta_ids", "O totalizador acumula as linhas acima; ele não recebe contas.")
			} else {
				if err := confere(ctx, tx, f, "conta_ids", "planos", in.ContaIDs...); err != nil {
					return err
				}
				var erradas int
				mov := map[string]string{"receita": "recebimento", "despesa": "pagamento"}[in.Tipo]
				// x:ok confere: conta as contas de movimentação errada (a da empresa já passou por confere acima)
				if err := tx.QueryRow(ctx, `SELECT count(*) FROM plano_contas WHERE id = ANY($1) AND movimentacao <> $2`, in.ContaIDs, mov).Scan(&erradas); err != nil {
					return err
				}
				if erradas > 0 {
					f.Add("conta_ids", "Receita recebe contas de recebimento; despesa, contas de pagamento.")
				}
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		acao := "atualizada"
		if id == uuid.Nil {
			var ordem int
			var err error
			if in.ParentID != nil {
				err = tx.QueryRow(ctx, `SELECT greatest(coalesce((SELECT max(ordem) FROM categorias_dre WHERE parent_id = $1), 0), (SELECT ordem FROM categorias_dre WHERE id = $1)) + 1`, *in.ParentID).Scan(&ordem)
			} else {
				err = tx.QueryRow(ctx, `SELECT coalesce(max(ordem), 0) + 100 FROM categorias_dre`).Scan(&ordem)
			}
			if err != nil {
				return err
			}
			id, acao = uuid.Must(uuid.NewV7()), "criada"
			if _, err := tx.Exec(ctx, `INSERT INTO categorias_dre (id, tenant_id, parent_id, nome, tipo, ativo, ordem) VALUES ($1, app_tenant(), $2, $3, $4, $5, $6)`,
				id, in.ParentID, in.Nome, in.Tipo, ativo, ordem); err != nil {
				return db.ConflitoEmCampo(err, "nome", "Já existe uma categoria com este nome neste grupo.", "periodo_fechado")
			}
		} else if _, err := tx.Exec(ctx, `UPDATE categorias_dre SET parent_id = $2, nome = $3, tipo = $4, ativo = $5, updated_at = clock_timestamp() WHERE id = $1`, id, in.ParentID, in.Nome, in.Tipo, ativo); err != nil {
			return db.ConflitoEmCampo(err, "nome", "Já existe uma categoria com este nome neste grupo.", "periodo_fechado")
		}
		if in.ContaIDs == nil {
			in.ContaIDs = []uuid.UUID{}
		}
		// A remoção de uma conta também invalida o editor da categoria de origem.
		if _, err := tx.Exec(ctx, `UPDATE categorias_dre SET updated_at = clock_timestamp()
			WHERE id IN (SELECT categoria_dre_id FROM plano_contas WHERE id = ANY($2) AND categoria_dre_id <> $1)`, id, in.ContaIDs); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE plano_contas SET categoria_dre_id = NULL WHERE categoria_dre_id = $1 AND NOT (id = ANY($2))`, id, in.ContaIDs); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE plano_contas SET categoria_dre_id = $1 WHERE id = ANY($2)`, id, in.ContaIDs); err != nil {
			return err
		}
		var err error
		if out, err = obterCategoria(ctx, tx, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "categoria_dre", id, acao, map[string]any{"nome": out.Nome, "contas": len(out.Contas)})
	})
	return out, err
}

func (s *Service) ExcluirCategoriaDRE(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "financeiro.auxiliares.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := edicao.TravarColecao(ctx, tx, "categorias_dre"); err != nil {
			return err
		}
		c, err := obterCategoria(ctx, tx, id)
		if err != nil {
			return err
		}
		switch {
		case c.Padrao != "":
			return apperr.Conflict("Esta categoria é usada pelo sistema em lançamentos automáticos e não pode ser excluída.")
		case c.QtdFilhas > 0:
			return apperr.Conflict("Este grupo contém linhas. Exclua-as ou mova-as antes.")
		case len(c.Contas) > 0:
			return apperr.Conflict(fmt.Sprintf("Há %s do plano de contas nesta categoria. %s antes.", texto.Plural(len(c.Contas), "conta", "contas"), texto.Forma(len(c.Contas), "Desvincule-a", "Desvincule-as")))
		}
		if _, err := tx.Exec(ctx, `DELETE FROM categorias_dre WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "categoria_dre", id, "excluida", map[string]any{"nome": c.Nome})
	})
}

// OrdenarCategoriasDRE grava a ordem da lista inteira (grupos e linhas) como chegou.
func (s *Service) OrdenarCategoriasDRE(ctx context.Context, ids []uuid.UUID, pre edicao.PrecondicaoColecao) ([]FinCategoriaDRE, error) {
	if err := perms.Require(ctx, "financeiro.auxiliares.editar"); err != nil {
		return nil, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		retrato, err := audit.Retratar(ctx, tx, `SELECT id, row_number() OVER (ORDER BY ordem, id) AS posicao FROM categorias_dre`)
		if err != nil {
			return err
		}
		if err := edicao.Reordenar(ctx, tx, edicao.Ordenacao{Tabela: "categorias_dre", Passo: 10}, ids, pre); err != nil {
			return err
		}
		if retrato.Mudou(ctx, &err) {
			return audit.Log(ctx, tx, "categoria_dre", authctx.Atual(ctx).TenantID, "reordenadas", map[string]any{"quantidade": len(ids)})
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.ListarCategoriasDRE(ctx)
}
