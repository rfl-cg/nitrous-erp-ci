package notasservico

import (
	"context"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// AtividadeServicoInput é o que o formulário da nota preenche ao escolher a atividade.
type AtividadeServicoInput struct {
	edicao.Precondicao
	Nome             string `json:"nome" minLength:"1" maxLength:"120" doc:"Nome da atividade, como aparece na busca"`
	CodigoTributacao string `json:"codigo_tributacao" doc:"Código de tributação nacional (cTribNac): 6 números, ex.: 010101"`
	CodigoMunicipal  string `json:"codigo_municipal,omitempty" required:"false" doc:"Código de tributação do município (cTribMun): 3 números"`
	NBS              string `json:"nbs,omitempty" required:"false" doc:"Código NBS: 9 números"`
	CNAE             string `json:"cnae,omitempty" required:"false" doc:"CNAE: 7 números"`
	Descricao        string `json:"descricao,omitempty" required:"false" maxLength:"500" doc:"Descrição da atividade"`
	AliquotaISS      string `json:"aliquota_iss,omitempty" required:"false" doc:"Percentual de ISS, até duas casas"`
	Ativa            *bool  `json:"ativa,omitempty" required:"false" doc:"Padrão: ativa"`
	IBSCBSIndOp      string `json:"ibscbs_ind_op,omitempty" required:"false" doc:"cIndOp padrão do IBS/CBS (6 números), junto com ibscbs_class_trib; apenas quando o NBS tem mais de uma combinação (veja listar-opcoes-ibscbs-nfse)"`
	IBSCBSClassTrib  string `json:"ibscbs_class_trib,omitempty" required:"false" doc:"cClassTrib padrão do IBS/CBS (6 números); precisa formar com o cIndOp uma combinação válida do NBS"`
}

type AtividadeServico struct {
	AtualizadoEm     time.Time `json:"atualizado_em"`
	ID               uuid.UUID `json:"id"`
	Nome             string    `json:"nome"`
	CodigoTributacao string    `json:"codigo_tributacao"`
	CodigoMunicipal  string    `json:"codigo_municipal"`
	NBS              string    `json:"nbs"`
	CNAE             string    `json:"cnae"`
	Descricao        string    `json:"descricao"`
	AliquotaISS      string    `json:"aliquota_iss"`
	Ativa            bool      `json:"ativa"`
	IBSCBSIndOp      string    `json:"ibscbs_ind_op" doc:"cIndOp padrão do IBS/CBS; vazio: a combinação única do NBS"`
	IBSCBSClassTrib  string    `json:"ibscbs_class_trib" doc:"cClassTrib padrão do IBS/CBS"`
}

func podeVerAtividades(ctx context.Context) error {
	return perms.Require(ctx, "fiscal.auxiliares.ver|fiscal.nfse.ver|fiscal.nfse.criar|fiscal.nfse.editar")
}

const atividadeCols = `id, nome, codigo_tributacao, codigo_municipal, nbs, cnae, descricao, aliquota_iss, ativa, ibscbs_ind_op, ibscbs_class_trib, updated_at`

func lerAtividade(row pgx.Row) (AtividadeServico, error) {
	var a AtividadeServico
	var al decimal.Decimal
	err := row.Scan(&a.ID, &a.Nome, &a.CodigoTributacao, &a.CodigoMunicipal, &a.NBS, &a.CNAE, &a.Descricao, &al, &a.Ativa, &a.IBSCBSIndOp, &a.IBSCBSClassTrib, &a.AtualizadoEm)
	a.AliquotaISS = al.StringFixed(2)
	return a, err
}

func (s *Service) ListarAtividades(ctx context.Context, lp httpapi.ListParams) (httpapi.Page[AtividadeServico], error) {
	if err := podeVerAtividades(ctx); err != nil {
		return httpapi.Page[AtividadeServico]{}, err
	}
	j := s.db.Janela(ctx, lp.Page, lp.PerPage, 500)
	out := httpapi.Page[AtividadeServico]{Items: []AtividadeServico{}, Page: j.Page, PerPage: j.Per}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		where, args := "true", []any{}
		if q := strings.TrimSpace(lp.Q); q != "" {
			args = append(args, db.Contem(strings.ToLower(q)))
			where = `(lower(nome) LIKE $1 OR codigo_tributacao LIKE $1 OR cnae LIKE $1 OR lower(descricao) LIKE $1)`
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM nfse_atividades WHERE `+where, args...).Scan(&out.Total); err != nil {
			return err
		}
		limite, argsJ := j.SQLParam(len(args) + 1)
		args = append(args, argsJ...)
		rows, err := tx.Query(ctx, `SELECT `+atividadeCols+` FROM nfse_atividades WHERE `+where+` ORDER BY ativa DESC, lower(nome)`+limite, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			a, err := lerAtividade(rows)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, a)
		}
		return rows.Err()
	})
	return out, err
}

func (s *Service) ObterAtividade(ctx context.Context, id uuid.UUID) (AtividadeServico, error) {
	if err := podeVerAtividades(ctx); err != nil {
		return AtividadeServico{}, err
	}
	var a AtividadeServico
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		a, err = lerAtividade(tx.QueryRow(ctx, `SELECT `+atividadeCols+` FROM nfse_atividades WHERE id = $1`, id))
		if err == pgx.ErrNoRows {
			return apperr.NotFound("Atividade de serviço")
		}
		return err
	})
	return a, err
}

// SalvarAtividade cria (id nulo) ou altera uma atividade. Criar aceita «criar» ou «editar» dos auxiliares fiscais; alterar só «editar» (MCP-65).
func (s *Service) SalvarAtividade(ctx context.Context, id uuid.UUID, in AtividadeServicoInput) (AtividadeServico, error) {
	permissao := "fiscal.auxiliares.editar"
	if id == uuid.Nil {
		permissao = "fiscal.auxiliares.criar|fiscal.auxiliares.editar"
	}
	if err := perms.Require(ctx, permissao); err != nil {
		return AtividadeServico{}, err
	}
	f := apperr.Fields{}
	in.Nome = strings.TrimSpace(in.Nome)
	in.CodigoTributacao, in.CodigoMunicipal, in.NBS, in.CNAE = br.Digits(in.CodigoTributacao), br.Digits(in.CodigoMunicipal), br.Digits(in.NBS), br.Digits(in.CNAE)
	if in.Nome == "" {
		f.Add("nome", "Informe o nome da atividade.")
	}
	if !br.DigitosExatos(in.CodigoTributacao, 6) {
		f.Add("codigo_tributacao", "O código de tributação nacional tem 6 números (ex.: 010101).")
	}
	if in.CodigoMunicipal != "" && !br.DigitosExatos(in.CodigoMunicipal, 3) {
		f.Add("codigo_municipal", "O código de tributação do município tem 3 números.")
	}
	if in.NBS != "" && !br.DigitosExatos(in.NBS, 9) {
		f.Add("nbs", "O código NBS tem 9 números.")
	}
	if in.CNAE != "" && len(in.CNAE) != 7 {
		f.Add("cnae", "O CNAE tem 7 números.")
	}
	aliq := num.DecCampo(f, "aliquota_iss", in.AliquotaISS, false)
	if aliq.IsNegative() || aliq.GreaterThan(decimal.NewFromInt(99)) || !aliq.Equal(aliq.Round(2)) {
		f.Add("aliquota_iss", "Informe a alíquota entre 0 e 99, com até duas casas.")
	}
	indOp, classTrib, err := s.escolhaIBSCBS(ctx, f, in.NBS, br.Hoje(), in.IBSCBSIndOp, in.IBSCBSClassTrib)
	if err != nil {
		return AtividadeServico{}, err
	}
	if err := f.Err(); err != nil {
		return AtividadeServico{}, err
	}
	ativa := in.Ativa == nil || *in.Ativa
	var out AtividadeServico
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		acao := "atividade_criada"
		if id == uuid.Nil {
			id = uuid.Must(uuid.NewV7())
			if _, err := tx.Exec(ctx, `INSERT INTO nfse_atividades (id, tenant_id, nome, codigo_tributacao, codigo_municipal, nbs, cnae, descricao, aliquota_iss, ativa, created_by, ibscbs_ind_op, ibscbs_class_trib)
				VALUES ($1, app_tenant(), $2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`, id, in.Nome, in.CodigoTributacao, in.CodigoMunicipal, in.NBS, in.CNAE, strings.TrimSpace(in.Descricao), aliq, ativa, authctx.Atual(ctx).AtorID(), indOp, classTrib); err != nil {
				return db.ConflitoEmCampo(err, "nome", "Já existe uma atividade com este nome.")
			}
		} else {
			if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Atividade de serviço", `SELECT updated_at FROM nfse_atividades WHERE id=$1 FOR UPDATE`, id); err != nil {
				return err
			}
			acao = "atividade_editada"
			tag, err := tx.Exec(ctx, `UPDATE nfse_atividades SET nome=$2, codigo_tributacao=$3, codigo_municipal=$4, nbs=$5, cnae=$6, descricao=$7, aliquota_iss=$8, ativa=$9, ibscbs_ind_op=$10, ibscbs_class_trib=$11, updated_at=now() WHERE id = $1`,
				id, in.Nome, in.CodigoTributacao, in.CodigoMunicipal, in.NBS, in.CNAE, strings.TrimSpace(in.Descricao), aliq, ativa, indOp, classTrib)
			if err != nil {
				return db.ConflitoEmCampo(err, "nome", "Já existe uma atividade com este nome.")
			}
			if tag.RowsAffected() == 0 {
				return apperr.NotFound("Atividade de serviço")
			}
		}
		if err := audit.Log(ctx, tx, "nfse_atividade", id, acao, map[string]any{"nome": in.Nome}); err != nil {
			return err
		}
		var err error
		out, err = lerAtividade(tx.QueryRow(ctx, `SELECT `+atividadeCols+` FROM nfse_atividades WHERE id = $1`, id))
		return err
	})
	return out, err
}

func (s *Service) ExcluirAtividade(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(perms.SemPlano(ctx), "fiscal.auxiliares.editar"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		var emUso int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM notas_servico WHERE atividade_id = $1 AND deleted_at IS NULL`, id).Scan(&emUso); err != nil {
			return err
		}
		if emUso > 0 {
			return apperr.Conflict("Esta atividade está em notas de serviço. Desative-a em vez de excluí-la.")
		}
		tag, err := tx.Exec(ctx, `DELETE FROM nfse_atividades WHERE id = $1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound("Atividade de serviço")
		}
		return audit.Log(ctx, tx, "nfse_atividade", id, "atividade_excluida", nil)
	})
}
