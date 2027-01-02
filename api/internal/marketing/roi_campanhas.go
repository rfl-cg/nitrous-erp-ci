package marketing

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/httpapi"
	"nitrous/api/internal/platform/idempotencia"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/ordem"
	"nitrous/api/internal/platform/perms"
)

const (
	VerCampanhasROI    = "marketing.campanhas.ver|marketing.campanhas.editar"
	EditarCampanhasROI = "marketing.campanhas.editar"
)

type CampanhaROIResumo struct {
	ID     uuid.UUID `json:"id"`
	Nome   string    `json:"nome"`
	Canal  string    `json:"canal"`
	Inicio string    `json:"inicio"`
	Fim    string    `json:"fim"`
	Ativo  bool      `json:"ativo"`
}

type CustoCampanhaROI struct {
	Data         string     `json:"data" format:"date" jsonschema:"data do custo (AAAA-MM-DD)"`
	Descricao    string     `json:"descricao" maxLength:"200" jsonschema:"descrição do custo (até 200 caracteres)"`
	Valor        string     `json:"valor,omitempty" jsonschema:"valor do custo em reais, como texto (ex.: 150.00); vazio quando o custo vem de um lançamento"`
	LancamentoID *uuid.UUID `json:"lancamento_id,omitempty" jsonschema:"id (uuid) do lançamento financeiro que é o custo; vazio: custo avulso"`
	Inacessivel  bool       `json:"inacessivel,omitempty" readOnly:"true" jsonschema:"só leitura: true quando o usuário não vê o lançamento vinculado (não enviar)"`
}

type CampanhaROIInput struct {
	Nome            string             `json:"nome" maxLength:"100" jsonschema:"nome da campanha de marketing (até 100 caracteres)"`
	Canal           string             `json:"canal" maxLength:"80" jsonschema:"canal da campanha, texto livre (ex.: Instagram, Google, panfleto; até 80 caracteres)"`
	Inicio          string             `json:"inicio" format:"date" jsonschema:"primeiro dia da campanha (AAAA-MM-DD)"`
	Fim             string             `json:"fim" format:"date" jsonschema:"último dia da campanha (AAAA-MM-DD)"`
	Ativo           bool               `json:"ativo" jsonschema:"true: a campanha aparece para escolher nos pedidos"`
	Observacoes     string             `json:"observacoes,omitempty" maxLength:"4000" jsonschema:"observações livres (até 4000 caracteres)"`
	EmailCampanhaID *uuid.UUID         `json:"email_campanha_id,omitempty" jsonschema:"id (uuid) da promoção por e-mail vinculada a esta campanha (listar_promocoes_email); vazio: nenhuma"`
	Custos          []CustoCampanhaROI `json:"custos" minItems:"1" maxItems:"200" jsonschema:"custos da campanha (de 1 a 200)"`
	Versao          int                `json:"versao,omitempty" jsonschema:"versão lida em ver_campanha_marketing; reenviada na edição para não sobrescrever alteração de outro usuário"`
}

type CampanhaROIDetalhe struct {
	ID uuid.UUID `json:"id"`
	CampanhaROIInput
}

type FiltroCampanhasROI struct {
	httpapi.ListParams
	Ativo string `query:"ativo" enum:"sim,nao,"`
}

func (s *Service) CampanhasROI(ctx context.Context, f FiltroCampanhasROI, seletor bool) (out httpapi.Page[CampanhaROIResumo], err error) {
	perm := VerCampanhasROI
	if seletor {
		perm = "vendas.vendas.criar|vendas.vendas.editar|vendas.orcamentos.criar|vendas.orcamentos.editar"
		f.Ativo = "sim"
	}
	if err = perms.Require(ctx, perm); err != nil {
		return
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		out, err = listarCampanhasROI(ctx, tx, f)
		return err
	})
	return
}

func (s *Service) CampanhaROI(ctx context.Context, id uuid.UUID) (out CampanhaROIDetalhe, err error) {
	if err = perms.Require(ctx, VerCampanhasROI); err != nil {
		return
	}
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		out, err = lerCampanhaROI(ctx, tx, id)
		return err
	})
	return
}

func (s *Service) SalvarCampanhaROI(ctx context.Context, id uuid.UUID, in CampanhaROIInput) (out CampanhaROIDetalhe, err error) {
	if err = perms.Require(ctx, EditarCampanhasROI); err != nil {
		return
	}
	f := apperr.Fields{}
	in.Nome, in.Canal = strings.TrimSpace(in.Nome), strings.TrimSpace(in.Canal)
	if in.Nome == "" || utf8.RuneCountInString(in.Nome) > 100 {
		f.Add("nome", "Informe um nome de até 100 caracteres.")
	}
	if in.Canal == "" || utf8.RuneCountInString(in.Canal) > 80 {
		f.Add("canal", "Informe um canal de até 80 caracteres.")
	}
	if utf8.RuneCountInString(in.Observacoes) > 4000 {
		f.Add("observacoes", "Use até 4.000 caracteres.")
	}
	inicio := num.Data(f, "inicio", in.Inicio, true)
	fim := num.Data(f, "fim", in.Fim, true)
	if inicio != nil && fim != nil && fim.Before(*inicio) {
		f.Add("fim", "O fim da campanha deve ser igual ou posterior ao início.")
	}
	if len(in.Custos) < 1 || len(in.Custos) > 200 {
		f.Add("custos", "Informe de 1 a 200 custos.")
	}
	datas := make([]time.Time, len(in.Custos))
	vinculados := map[uuid.UUID]bool{}
	for i, custo := range in.Custos {
		if data := num.Data(f, "custos", custo.Data, true); data != nil {
			datas[i] = *data
		}
		custo.Descricao = strings.TrimSpace(custo.Descricao)
		if custo.Descricao == "" || utf8.RuneCountInString(custo.Descricao) > 200 {
			f.Add("custos", "Informe uma descrição de até 200 caracteres em cada custo.")
		}
		if custo.LancamentoID != nil {
			if vinculados[*custo.LancamentoID] {
				f.Add("custos", "Use cada lançamento financeiro uma única vez.")
			}
			vinculados[*custo.LancamentoID] = true
		} else {
			valor := num.Moeda(f, "custos", custo.Valor)
			if !valor.IsPositive() {
				f.Add("custos", "Informe um valor positivo válido em cada custo manual.")
			}
			custo.Valor = valor.StringFixed(2)
		}
		in.Custos[i] = custo
	}
	if len(f) > 0 {
		return out, apperr.Invalid(f)
	}
	// GRAVA-77: a chave só chega no cadastro (a rota de edição não a aceita)
	err = idempotencia.Tx(ctx, s.db, &out, func(tx pgx.Tx) error {
		var err error
		if in.EmailCampanhaID != nil {
			if err := perms.Require(ctx, "marketing.promocoes.ver|marketing.promocoes.editar"); err != nil {
				return err
			}
			if err := confereROI(ctx, tx, "email_campanha_id", "SELECT loja_id FROM mk_campanhas WHERE id=$1", *in.EmailCampanhaID); err != nil {
				return err
			}
		}
		for _, lancamento := range ordem.UUIDs(vinculados) { // ordem fixa: o erro é sempre o do menor lançamento (ROB-80)
			if err := perms.Require(ctx, "financeiro.pagar.ver"); err != nil {
				return err
			}
			if err := confereROI(ctx, tx, "custos", "SELECT loja_id FROM lancamentos WHERE id=$1 AND tipo='pagar' AND deleted_at IS NULL AND cancelado_em IS NULL", lancamento); err != nil {
				return err
			}
		}
		// o retrato deixa de fora a versão e o id dos custos, que mudam a cada salvamento mesmo sem alteração
		var retrato *audit.Estado
		if id != uuid.Nil {
			var err error
			if retrato, err = audit.Retratar(ctx, tx, `SELECT nome, canal, inicio, fim, ativo, observacoes, email_campanha_id,
				(SELECT jsonb_agg(to_jsonb(c) - ARRAY['id', 'tenant_id'] ORDER BY c.data, c.descricao, c.valor, c.lancamento_id)
				   FROM roi_campanha_custos c WHERE c.campanha_id = roi_campanhas.id) AS custos
				FROM roi_campanhas WHERE id = $1`, id); err != nil {
				return err
			}
		}
		salvo, err := gravarCampanhaROI(ctx, tx, id, in, *inicio, *fim, datas)
		if err != nil { // dentro da transação: depois dela a violação já virou o conflito genérico
			return db.UnicaEmConflito(err, "A promoção por e-mail ou o lançamento financeiro já está vinculado a uma campanha.")
		}
		if out, err = lerCampanhaROI(ctx, tx, salvo); err != nil {
			return err
		}
		acao := "alterada"
		if id == uuid.Nil {
			acao = "criada"
		}
		if !retrato.Mudou(ctx, &err) {
			return err
		}
		// sem nome, canal, observações nem descrição dos custos
		return audit.Log(ctx, tx, "campanha", salvo, acao, map[string]any{"custos": len(in.Custos)})
	})
	return
}

func confereROI(ctx context.Context, tx pgx.Tx, campo, consulta string, id uuid.UUID) error {
	var loja *uuid.UUID
	err := tx.QueryRow(ctx, consulta, id).Scan(&loja)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.Invalid(map[string]string{campo: "O registro selecionado não está disponível."})
	}
	if err != nil || loja == nil {
		return err
	}
	return perms.RequireLoja(ctx, tx, *loja)
}
