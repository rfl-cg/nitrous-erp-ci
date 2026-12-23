package notas

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/perms"
	"nitrous/api/internal/platform/texto"
)

// ---------- Regras por NCM (nota-55): o terceiro nível da regra fiscal, depois do produto e do grupo dele ----------

// RegraNCMInput são as regras fiscais de todos os produtos de um NCM que não têm regra própria nem do grupo.
type RegraNCMInput struct {
	edicao.Precondicao
	NCM    string              `json:"ncm" doc:"NCM de 8 números (aceita pontos)"`
	Regras []itens.RegraFiscal `json:"regras" minItems:"1" maxItems:"30" doc:"Mesmo formato das regras fiscais do produto: grupo de tributação, CFOPs e natureza"`
}

type RegraNCM struct {
	ID           uuid.UUID           `json:"id"`
	NCM          string              `json:"ncm"`
	Regras       []itens.RegraFiscal `json:"regras"`
	Produtos     int                 `json:"produtos" doc:"Produtos cadastrados com este NCM (a regra só vale para os sem regra própria nem do grupo)"`
	Avisos       []string            `json:"avisos,omitempty" doc:"Só ao salvar: grupos de tributação citados e não cadastrados"`
	CriadoEm     time.Time           `json:"criado_em"`
	AtualizadoEm time.Time           `json:"atualizado_em"`
}

const regraNCMCols = `r.id, r.ncm, r.regras, (SELECT count(*) FROM itens i WHERE i.ncm = r.ncm AND i.deleted_at IS NULL)::int, r.created_at, r.updated_at`

func lerRegraNCM(row pgx.Row) (RegraNCM, error) {
	var r RegraNCM
	var raw []byte
	if err := row.Scan(&r.ID, &r.NCM, &raw, &r.Produtos, &r.CriadoEm, &r.AtualizadoEm); err != nil {
		return r, err
	}
	err := db.DecodificarJSON(raw, &r.Regras, "fiscal_regras_ncm.regras")
	if r.Regras == nil {
		r.Regras = []itens.RegraFiscal{}
	}
	return r, err
}

func obterRegraNCM(ctx context.Context, tx pgx.Tx, id uuid.UUID) (RegraNCM, error) {
	r, err := lerRegraNCM(tx.QueryRow(ctx, `SELECT `+regraNCMCols+` FROM fiscal_regras_ncm r WHERE r.id = $1`, id))
	if err == pgx.ErrNoRows {
		return r, apperr.NotFound("Regra por NCM")
	}
	return r, err
}

func (s *Service) ListarRegrasNCM(ctx context.Context, lp httpapi.ListParams) (httpapi.Page[RegraNCM], error) {
	out := httpapi.Page[RegraNCM]{Items: []RegraNCM{}}
	if err := podeVerAux(ctx); err != nil {
		return out, err
	}
	j := s.paginar(ctx, lp)
	out.Page, out.PerPage = j.Page, j.Per
	ord := "r.ncm " + db.DirecaoDe(lp.Order)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		termo := strings.TrimSpace(lp.Q)
		if d := br.Digits(termo); d != "" && strings.Trim(termo, "0123456789. ") == "" {
			termo = d // «2202.10.00» acha o NCM guardado só com números
		}
		q := db.Contem(termo)
		const filtro = ` WHERE (r.ncm ILIKE $1 OR r.regras::text ILIKE $1)`
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM fiscal_regras_ncm r`+filtro, q).Scan(&out.Total); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+regraNCMCols+` FROM fiscal_regras_ncm r`+filtro+` ORDER BY `+ord+j.SQL(), q)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			r, err := lerRegraNCM(rows)
			if err != nil {
				return err
			}
			out.Items = append(out.Items, r)
		}
		return rows.Err()
	})
	return out, err
}

func (s *Service) ObterRegraNCM(ctx context.Context, id uuid.UUID) (RegraNCM, error) {
	if err := podeVerAux(ctx); err != nil {
		return RegraNCM{}, err
	}
	var r RegraNCM
	err := s.db.Tx(ctx, func(tx pgx.Tx) (e error) {
		r, e = obterRegraNCM(ctx, tx, id)
		return e
	})
	return r, err
}

func (s *Service) SalvarRegraNCM(ctx context.Context, id uuid.UUID, in RegraNCMInput) (RegraNCM, error) {
	if err := perms.Require(ctx, perms.CriarOuEditar("fiscal.auxiliares", id)); err != nil {
		return RegraNCM{}, err
	}
	f := apperr.Fields{}
	if !texto.CabeLista(f, "regras", len(in.Regras), texto.MaxLinhasFilho, "A lista de regras") {
		return RegraNCM{}, f.Err()
	}
	ncm := strings.ReplaceAll(strings.TrimSpace(in.NCM), ".", "")
	if !br.DigitosExatos(ncm, 8) {
		f.Add("ncm", "Informe o NCM com 8 números.")
	}
	if len(in.Regras) == 0 {
		f.Add("regras", "Adicione ao menos uma regra.")
	}
	for i, r := range in.Regras {
		if strings.TrimSpace(r.GrupoTributacao) == "" {
			f.Add(fmt.Sprintf("regras[%d].grupo_tributacao", i), "Informe o grupo de tributação.")
		}
	}
	if err := f.Err(); err != nil {
		return RegraNCM{}, err
	}
	raw, _ := json.Marshal(in.Regras)
	var out RegraNCM
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		acaoLog := "atualizado"
		var antes []itens.RegraFiscal
		if id != uuid.Nil {
			if err := edicao.ConferirLinha(ctx, tx, in.Versao, "Regra por NCM", `SELECT updated_at FROM fiscal_regras_ncm WHERE id = $1 FOR UPDATE`, id); err != nil {
				return err
			}
			atual, err := obterRegraNCM(ctx, tx, id)
			if err != nil {
				return err
			}
			antes = atual.Regras
		}
		avisos, err := itens.AvisosDeGrupoDesconhecido(ctx, tx, in.Regras, antes)
		if err != nil {
			return err
		}
		const repetido = "Já existe uma regra para este NCM: edite-a para acrescentar outra natureza."
		if id == uuid.Nil {
			id, acaoLog = uuid.Must(uuid.NewV7()), "criado"
			if _, err := tx.Exec(ctx, `INSERT INTO fiscal_regras_ncm (id, tenant_id, ncm, regras, created_by) VALUES ($1, app_tenant(), $2, $3, $4)`,
				id, ncm, raw, authctx.Atual(ctx).AtorID()); err != nil {
				return db.ConflitoEmCampo(err, "ncm", repetido)
			}
		} else if _, err := tx.Exec(ctx, `UPDATE fiscal_regras_ncm SET ncm = $2, regras = $3 WHERE id = $1`, id, ncm, raw); err != nil {
			return db.ConflitoEmCampo(err, "ncm", repetido)
		}
		if err := audit.Log(ctx, tx, "fiscal_regra_ncm", id, acaoLog, map[string]any{"ncm": ncm}); err != nil {
			return err
		}
		if out, err = obterRegraNCM(ctx, tx, id); err != nil {
			return err
		}
		out.Avisos = avisos
		return nil
	})
	return out, err
}

func (s *Service) ExcluirRegraNCM(ctx context.Context, id uuid.UUID) error {
	if err := perms.Require(ctx, "fiscal.auxiliares.excluir"); err != nil {
		return err
	}
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		r, err := obterRegraNCM(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM fiscal_regras_ncm WHERE id = $1`, id); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "fiscal_regra_ncm", id, "excluido", map[string]any{"ncm": r.NCM})
	})
}
