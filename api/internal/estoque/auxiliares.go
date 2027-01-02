package estoque

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/modelosemail"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// centros de custo também são opções auxiliares do Financeiro (a tela mudou de lugar; a API é a mesma)
func acaoCentro(id uuid.UUID) string {
	if id == uuid.Nil {
		return "estoque.auxiliares.criar|financeiro.auxiliares.criar"
	}
	return "estoque.auxiliares.editar|financeiro.auxiliares.editar"
}

// podeVerAux: quem lança compras precisa enxergar situações e centros de custo.
func podeVerAux(ctx context.Context) error {
	if perms.Has(ctx, "estoque.compras.ver") || perms.Has(ctx, "estoque.cotacoes.ver") || perms.Has(ctx, "financeiro.auxiliares.ver") || perms.Has(ctx, "financeiro.pagar.ver") || perms.Has(ctx, "financeiro.receber.ver") {
		return nil
	}
	return perms.Require(ctx, "estoque.auxiliares.ver")
}

// ---------- Situações de compras ----------

type SituacaoCompra struct {
	ID               uuid.UUID   `json:"id"`
	Nome             string      `json:"nome"`
	Cor              string      `json:"cor" enum:"cinza,azul,verde,amarelo,laranja,vermelho,roxo"`
	Padrao           bool        `json:"padrao" doc:"Sugerida em toda compra nova"`
	ExibirListagem   bool        `json:"exibir_listagem" doc:"Se falso, as compras nesta situação não aparecem na lista"`
	Lancamento       string      `json:"lancamento" enum:"nao,estoque_financeiro,estoque,financeiro"`
	PermiteEdicao    bool        `json:"permite_edicao" doc:"Se falso, a compra fica bloqueada nesta situação"`
	GruposBloqueados []uuid.UUID `json:"grupos_bloqueados" doc:"Grupos de usuários que não podem alterar a situação de uma compra que esteja nela"`
	Ordem            int         `json:"ordem"`
	EmUso            int         `json:"em_uso" readOnly:"true"`
	AtualizadoEm     time.Time   `json:"atualizado_em" readOnly:"true"`
}

type SituacaoCompraInput struct {
	edicao.Precondicao
	Nome             string      `json:"nome" minLength:"1" maxLength:"40"`
	Cor              string      `json:"cor" enum:"cinza,azul,verde,amarelo,laranja,vermelho,roxo"`
	Padrao           bool        `json:"padrao,omitempty" required:"false"`
	ExibirListagem   *bool       `json:"exibir_listagem,omitempty" required:"false"`
	Lancamento       string      `json:"lancamento" enum:"nao,estoque_financeiro,estoque,financeiro"`
	PermiteEdicao    *bool       `json:"permite_edicao,omitempty" required:"false"`
	GruposBloqueados []uuid.UUID `json:"grupos_bloqueados,omitempty" maxItems:"500" required:"false"`
}

func lancaEstoque(l string) bool    { return l == "estoque_financeiro" || l == "estoque" }
func lancaFinanceiro(l string) bool { return l == "estoque_financeiro" || l == "financeiro" }

const situacaoCols = `s.id, s.nome, s.cor, s.padrao, s.exibir_listagem, s.lancamento, s.permite_edicao, s.grupos_bloqueados, s.ordem,
	(SELECT count(*) FROM compras c WHERE c.situacao_id = s.id AND c.deleted_at IS NULL), s.updated_at`

func (s *Service) ListarSituacoes(ctx context.Context) ([]SituacaoCompra, error) {
	if err := podeVerAux(ctx); err != nil {
		return nil, err
	}
	var out []SituacaoCompra
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT `+situacaoCols+` FROM situacoes_compra s ORDER BY s.ordem, s.nome`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[SituacaoCompra])
		return err
	})
	if out == nil {
		out = []SituacaoCompra{}
	}
	return out, err
}

func obterSituacao(ctx context.Context, tx pgx.Tx, id uuid.UUID) (SituacaoCompra, error) {
	rows, err := tx.Query(ctx, `SELECT `+situacaoCols+` FROM situacoes_compra s WHERE s.id = $1`, id)
	if err != nil {
		return SituacaoCompra{}, err
	}
	sc, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[SituacaoCompra])
	if err == pgx.ErrNoRows {
		return sc, apperr.NotFound("Situação")
	}
	return sc, err
}

func (s *Service) SalvarSituacao(ctx context.Context, id uuid.UUID, in SituacaoCompraInput) (SituacaoCompra, error) {
	if err := perms.Require(ctx, perms.CriarOuEditar("estoque.auxiliares", id)); err != nil {
		return SituacaoCompra{}, err
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "grupos_bloqueados", len(in.GruposBloqueados), texto.MaxOpcoes, "A lista de grupos") {
		return SituacaoCompra{}, f.Err()
	}
	in.Nome = strings.TrimSpace(in.Nome)
	if in.Nome == "" {
		return SituacaoCompra{}, apperr.Invalid(map[string]string{"nome": "Informe o nome."})
	}
	exibir, edita := true, true
	if in.ExibirListagem != nil {
		exibir = *in.ExibirListagem
	}
	if in.PermiteEdicao != nil {
		edita = *in.PermiteEdicao
	}
	if in.GruposBloqueados == nil {
		in.GruposBloqueados = []uuid.UUID{}
	}
	var out SituacaoCompra
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := edicao.TravarColecao(ctx, tx, "situacoes_compra"); err != nil {
			return err
		}
		if len(in.GruposBloqueados) > 0 {
			// id repetido também reprova (compara com a lista inteira, como antes do DUP-67)
			n, err := db.ContarIds(ctx, tx, db.GruposAcesso, in.GruposBloqueados)
			if err != nil {
				return err
			}
			if n != len(in.GruposBloqueados) {
				return apperr.Invalid(map[string]string{"grupos_bloqueados": "Algum grupo não existe."})
			}
		}
		if id != uuid.Nil {
			if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Situação", `SELECT updated_at FROM situacoes_compra WHERE id = $1 FOR UPDATE`, id); err != nil {
				return err
			}
			antes, err := obterSituacao(ctx, tx, id)
			if err != nil {
				return err
			}
			if antes.Padrao && !in.Padrao {
				return apperr.Invalid(map[string]string{"padrao": "Escolha outra situação como padrão antes de desmarcar esta."})
			}
		}
		if in.Padrao {
			if _, err := tx.Exec(ctx, `UPDATE situacoes_compra SET padrao = false WHERE padrao AND id <> $1`, id); err != nil {
				return err
			}
		}
		acao := "atualizado"
		if id == uuid.Nil {
			id, acao = uuid.Must(uuid.NewV7()), "criado"
			if _, err := tx.Exec(ctx, `INSERT INTO situacoes_compra (id, tenant_id, nome, cor, padrao, exibir_listagem, lancamento, permite_edicao, grupos_bloqueados, ordem, created_by)
				VALUES ($1, app_tenant(), $2, $3, $4, $5, $6, $7, $8, (SELECT coalesce(max(ordem),0)+1 FROM situacoes_compra), $9)`,
				id, in.Nome, in.Cor, in.Padrao, exibir, in.Lancamento, edita, in.GruposBloqueados, authctx.Atual(ctx).AtorID()); err != nil {
				return db.ConflitoEmCampo(err, "nome", "Já existe uma situação com este nome.")
			}
		} else {
			tag, err := tx.Exec(ctx, `UPDATE situacoes_compra SET nome=$2, cor=$3, padrao=$4, exibir_listagem=$5, lancamento=$6, permite_edicao=$7, grupos_bloqueados=$8 WHERE id=$1`,
				id, in.Nome, in.Cor, in.Padrao, exibir, in.Lancamento, edita, in.GruposBloqueados)
			if err != nil {
				return db.ConflitoEmCampo(err, "nome", "Já existe uma situação com este nome.")
			}
			if tag.RowsAffected() == 0 {
				return apperr.NotFound("Situação")
			}
		}
		var err error
		if out, err = obterSituacao(ctx, tx, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "situacao_compra", id, acao, map[string]any{"nome": in.Nome, "lancamento": in.Lancamento})
	})
	return out, err
}

func (s *Service) ExcluirSituacao(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "estoque.auxiliares.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := edicao.TravarColecao(ctx, tx, "situacoes_compra"); err != nil {
			return err
		}
		sc, err := obterSituacao(ctx, tx, id)
		if err != nil {
			return err
		}
		if sc.Padrao {
			return apperr.Conflict("A situação padrão não pode ser excluída. Escolha outra como padrão antes.")
		}
		var usado bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM compras WHERE situacao_id = $1)`, id).Scan(&usado); err != nil {
			return err
		}
		if usado {
			return apperr.Conflict("Há compras nesta situação. Altere a situação delas antes de excluir.")
		}
		if _, err := tx.Exec(ctx, `DELETE FROM situacoes_compra WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "situacao_compra", id, "excluido", map[string]any{"nome": sc.Nome})
	})
}

// OrdenarSituacoes grava a ordem arrastada na lista.
func (s *Service) OrdenarSituacoes(ctx context.Context, ids []uuid.UUID, pre edicao.PrecondicaoColecao) ([]SituacaoCompra, error) {
	if err := perms.Require(ctx, "estoque.auxiliares.editar"); err != nil {
		return nil, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		retrato, err := audit.Retratar(ctx, tx, `SELECT id, row_number() OVER (ORDER BY ordem, id) AS posicao FROM situacoes_compra`)
		if err != nil {
			return err
		}
		if err := edicao.Reordenar(ctx, tx, edicao.Ordenacao{Tabela: "situacoes_compra", Passo: 1}, ids, pre); err != nil {
			return err
		}
		if retrato.Mudou(ctx, &err) {
			return audit.Log(ctx, tx, "situacao_compra", authctx.Atual(ctx).TenantID, "reordenadas", map[string]any{"quantidade": len(ids)})
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.ListarSituacoes(ctx)
}

// ---------- Centros de custo ----------

type CentroCusto struct {
	ID           uuid.UUID `json:"id"`
	Nome         string    `json:"nome"`
	Ativo        bool      `json:"ativo"`
	AtualizadoEm time.Time `json:"atualizado_em"`
}

type CentroCustoInput struct {
	edicao.Precondicao
	Nome  string `json:"nome" minLength:"1" maxLength:"60"`
	Ativo *bool  `json:"ativo,omitempty" required:"false"`
}

func (s *Service) ListarCentrosCusto(ctx context.Context) ([]CentroCusto, error) {
	if err := podeVerAux(ctx); err != nil {
		return nil, err
	}
	var out []CentroCusto
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, nome, ativo, updated_at FROM centros_custo ORDER BY nome`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[CentroCusto])
		return err
	})
	if out == nil {
		out = []CentroCusto{}
	}
	return out, err
}

func (s *Service) SalvarCentroCusto(ctx context.Context, id uuid.UUID, in CentroCustoInput) (CentroCusto, error) {
	if err := perms.Require(ctx, acaoCentro(id)); err != nil {
		return CentroCusto{}, err
	}
	in.Nome = strings.TrimSpace(in.Nome)
	ativo := in.Ativo == nil || *in.Ativo
	out := CentroCusto{Nome: in.Nome, Ativo: ativo}
	acaoSalvar := "atualizado"
	if id == uuid.Nil {
		acaoSalvar = "criado"
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		var retrato *audit.Estado
		if id != uuid.Nil {
			if retrato, err = audit.Retratar(ctx, tx, `SELECT * FROM centros_custo WHERE id = $1`, id); err != nil {
				return err
			}
		}
		defer func() {
			if err == nil && retrato.Mudou(ctx, &err) {
				err = audit.Log(ctx, tx, "centro_custo", id, acaoSalvar, map[string]any{"nome": in.Nome, "ativo": ativo})
			}
		}()
		if id == uuid.Nil {
			id = uuid.Must(uuid.NewV7())
			err := tx.QueryRow(ctx, `INSERT INTO centros_custo (id, tenant_id, nome, ativo) VALUES ($1, app_tenant(), $2, $3) RETURNING updated_at`, id, in.Nome, ativo).Scan(&out.AtualizadoEm)
			out.ID = id
			return db.ConflitoEmCampo(err, "nome", "Já existe um centro de custo com este nome.")
		}
		if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Centro de custo", `SELECT updated_at FROM centros_custo WHERE id = $1 FOR UPDATE`, id); err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `UPDATE centros_custo SET nome = $2, ativo = $3 WHERE id = $1 RETURNING updated_at`, id, in.Nome, ativo).Scan(&out.AtualizadoEm)
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Centro de custo")
		}
		if err != nil {
			return db.ConflitoEmCampo(err, "nome", "Já existe um centro de custo com este nome.")
		}
		out.ID = id
		return nil
	})
	return out, err
}

func (s *Service) ExcluirCentroCusto(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "estoque.auxiliares.excluir|financeiro.auxiliares.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) (err error) {
		defer func() {
			if err == nil {
				err = audit.Log(ctx, tx, "centro_custo", id, "excluido", nil)
			}
		}()
		// rateio de conta fixa que já não vale não prende o centro; recusada a exclusão, a transação desfaz a limpeza
		if err := financeiro.LimparRateiosFixosVencidos(ctx, tx, id); err != nil {
			return err
		}
		var usado bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM compras WHERE centro_custo_id = $1) OR EXISTS(SELECT 1 FROM pedidos WHERE centro_custo_id = $1)
			OR EXISTS(SELECT 1 FROM lancamentos WHERE centro_custo_id = $1) OR EXISTS(SELECT 1 FROM lancamento_rateios WHERE centro_custo_id = $1)
			OR EXISTS(SELECT 1 FROM contas_fixas WHERE centro_custo_id = $1) OR EXISTS(SELECT 1 FROM tabela_rateio_itens WHERE centro_custo_id = $1)
			OR EXISTS(SELECT 1 FROM conta_fixa_rateios WHERE centro_custo_id = $1)`, id).Scan(&usado); err != nil {
			return err
		}
		if usado {
			return apperr.Conflict("Este centro de custo é usado em compras, vendas ou lançamentos. Inative em vez de excluir.")
		}
		tag, err := tx.Exec(ctx, `DELETE FROM centros_custo WHERE id = $1`, id)
		if err == nil && tag.RowsAffected() == 0 {
			return apperr.NotFound("Centro de custo")
		}
		return err
	})
}

// ---------- Modelos de e-mail ----------

type ModeloEmail struct {
	Modelo       string    `json:"modelo" enum:"cotacao,compra"`
	Assunto      string    `json:"assunto"`
	Corpo        string    `json:"corpo"`
	AtualizadoEm time.Time `json:"atualizado_em"`
}

type ModeloEmailInput struct {
	edicao.Precondicao
	Assunto string `json:"assunto" minLength:"1" maxLength:"200"`
	Corpo   string `json:"corpo" minLength:"1" maxLength:"10000" doc:"Variáveis: [codigo], [data], [valor_total], [fornecedor], [empresa], [link], [prazo]"`
}

// modelosEmail guarda os textos de e-mail de cotação e de compra; os nomes do Financeiro (boleto, pix…) não são daqui (DUP-156).
var modelosEmail = modelosemail.Repo{Permitidos: []string{"cotacao", "compra"}, Decrescente: true}

func (s *Service) ListarModelosEmail(ctx context.Context) ([]ModeloEmail, error) {
	if err := perms.Require(ctx, "estoque.auxiliares.ver"); err != nil {
		return nil, err
	}
	out := []ModeloEmail{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		lista, err := modelosEmail.Listar(ctx, tx)
		for _, m := range lista {
			out = append(out, ModeloEmail(m))
		}
		return err
	})
	return out, err
}

func (s *Service) SalvarModeloEmail(ctx context.Context, modelo string, in ModeloEmailInput) (ModeloEmail, error) {
	if err := perms.Require(ctx, "estoque.auxiliares.editar"); err != nil {
		return ModeloEmail{}, err
	}
	if err := modelosEmail.Conferir(modelo); err != nil {
		return ModeloEmail{}, err
	}
	out := ModeloEmail{Modelo: modelo, Assunto: strings.TrimSpace(in.Assunto), Corpo: in.Corpo}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		out.AtualizadoEm, err = modelosEmail.Salvar(ctx, tx, modelo, in.Versao, out.Assunto, out.Corpo)
		return err
	})
	return out, err
}

func modeloEmail(ctx context.Context, tx pgx.Tx, modelo string) (ModeloEmail, error) {
	m, achou, err := modelosEmail.Ler(ctx, tx, modelo)
	if err == nil && !achou {
		err = pgx.ErrNoRows
	}
	return ModeloEmail{Modelo: modelo, Assunto: m.Assunto, Corpo: m.Corpo}, err
}

func preencher(t string, vars map[string]string) string {
	return texto.PreencherTags(t, vars)
}
