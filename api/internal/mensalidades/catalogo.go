package mensalidades

// O que o motor lê do catálogo, do contrato, das liberações, dos cupons e dos termos (papel sys).

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/br"
)

// empresaRegistro é o que o motor sabe da empresa.
type empresaRegistro struct {
	ID                    uuid.UUID
	Nome, Situacao, Plano string
	TesteAte              *time.Time
}

func lerEmpresa(ctx context.Context, tx pgx.Tx, id uuid.UUID) (empresaRegistro, error) {
	e := empresaRegistro{ID: id}
	err := tx.QueryRow(ctx, `SELECT nome, situacao, plano, teste_ate FROM app_console_tenants() WHERE id = $1`, id).
		Scan(&e.Nome, &e.Situacao, &e.Plano, &e.TesteAte)
	return e, err
}

// isenta: R3 (sem limites, usuário que administra o produto, ou liberação manual de todos os serviços).
func (s *Service) isenta(ctx context.Context, tx pgx.Tx, id uuid.UUID) (bool, error) {
	var r bool
	if err := tx.QueryRow(ctx, `SELECT app_console_tenant_isento($1, $2)`, id, append([]string{}, s.cfg.AdminEmails...)).Scan(&r); err != nil || r {
		return r, err
	}
	err := tx.QueryRow(ctx, `WITH l AS (SELECT servico FROM plataforma_liberacoes
			WHERE empresa_id = $1 AND origem = 'manual' AND revogado_em IS NULL AND (ate IS NULL OR ate > $2))
		SELECT EXISTS (SELECT 1 FROM l WHERE servico = '*')
			OR (EXISTS (SELECT 1 FROM plataforma_servicos WHERE ativo)
				AND NOT EXISTS (SELECT 1 FROM plataforma_servicos s WHERE s.ativo AND NOT EXISTS (SELECT 1 FROM l WHERE l.servico = s.codigo)))`,
		id, s.Now()).Scan(&r)
	return r, err
}

// planoPreco é o plano como ele vale para a empresa: contrato congelado no plano atual, catálogo nos demais (R6).
type planoPreco struct {
	Codigo, Nome           string
	Mensal, Anual          decimal.NullDecimal
	MaxUsuarios, MaxLojas  *int
	TodosServicos          bool
	Modulos                []string
	Ativo, VisivelCadastro bool
}

func (p planoPreco) preco(ciclo string) (decimal.Decimal, bool) {
	v := p.Mensal
	if ciclo == CicloAnual {
		v = p.Anual
	}
	return v.Decimal, v.Valid && v.Decimal.IsPositive()
}

func (p planoPreco) cobre(servico string) bool {
	return p.TodosServicos || slices.Contains(p.Modulos, servico)
}

// planosDe lista os planos oferecidos à empresa: os ativos e visíveis no cadastro, mais o atual dela.
func planosDe(ctx context.Context, tx pgx.Tx, e empresaRegistro) ([]planoPreco, error) {
	rows, err := tx.Query(ctx, `SELECT p.codigo, p.nome,
			CASE WHEN c.empresa_id IS NULL THEN p.preco_mensal ELSE c.preco_mensal END,
			CASE WHEN c.empresa_id IS NULL THEN p.preco_anual ELSE c.preco_anual END,
			CASE WHEN c.empresa_id IS NULL THEN p.max_usuarios ELSE c.max_usuarios END,
			CASE WHEN c.empresa_id IS NULL THEN p.max_lojas ELSE c.max_lojas END,
			coalesce(CASE WHEN c.empresa_id IS NULL THEN p.todos_servicos ELSE c.todos_servicos END, true),
			coalesce(CASE WHEN c.empresa_id IS NULL THEN p.modulos ELSE c.modulos END, '{}'), p.ativo, p.visivel_cadastro
		FROM plataforma_planos p
		LEFT JOIN plataforma_contratos c ON c.empresa_id = $1 AND c.plano = p.codigo AND p.codigo = $2
		WHERE (p.ativo AND p.visivel_cadastro) OR p.codigo = $2 ORDER BY p.ordem, p.codigo`, e.ID, e.Plano)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[planoPreco])
}

func acharPlano(l []planoPreco, codigo string) (planoPreco, bool) {
	i := slices.IndexFunc(l, func(p planoPreco) bool { return p.Codigo == codigo })
	if i < 0 {
		return planoPreco{}, false
	}
	return l[i], true
}

// adicionaisLiberados são os serviços liberados como adicional, com preço e fora do plano, no valor do ciclo (anual = 12 mensais, R6).
func (s *Service) adicionaisLiberados(ctx context.Context, tx pgx.Tx, empresa uuid.UUID, p planoPreco, ciclo string) ([]adicional, error) {
	rows, err := tx.Query(ctx, `SELECT s.codigo, s.nome, s.preco_mensal FROM plataforma_liberacoes l JOIN plataforma_servicos s ON s.codigo = l.servico
		WHERE l.empresa_id = $1 AND l.origem = 'adicional' AND l.revogado_em IS NULL AND (l.ate IS NULL OR l.ate > $2) AND s.preco_mensal > 0
		ORDER BY s.ordem, s.codigo`, empresa, s.Now())
	if err != nil {
		return nil, err
	}
	todos, err := pgx.CollectRows(rows, pgx.RowToStructByPos[adicional])
	if err != nil {
		return nil, err
	}
	out := []adicional{}
	for _, a := range todos {
		if p.cobre(a.Servico) {
			continue
		}
		a.Valor = a.Valor.Mul(decimal.NewFromInt(int64(mesesDoCiclo(ciclo))))
		out = append(out, a)
	}
	return out, nil
}

type usoCupom struct {
	ID        uuid.UUID
	Beneficio []byte
	Inicio    time.Time
	Fim       *time.Time
}

type beneficio struct {
	Tipo       string  `json:"tipo"`
	Percentual *string `json:"percentual"`
	Valor      *string `json:"valor"`
	Meses      *int    `json:"meses"`
}

// vale: com prazo em meses, o último dia já é o começo do mês seguinte; com data final, o dia vale.
func (u usoCupom) vale(b beneficio, comp time.Time) bool {
	if comp.Before(u.Inicio) {
		return false
	}
	if u.Fim == nil {
		return true
	}
	if b.Meses != nil {
		return comp.Before(*u.Fim)
	}
	return !comp.After(*u.Fim)
}

func cuponsDe(ctx context.Context, tx pgx.Tx, empresa uuid.UUID) ([]usoCupom, error) {
	rows, err := tx.Query(ctx, `SELECT id, beneficio, inicio, fim FROM plataforma_cupom_usos WHERE empresa_id = $1 AND retirado_em IS NULL ORDER BY em, id`, empresa)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[usoCupom])
}

type preco struct {
	cheio, desconto, valor decimal.Decimal
	cupom                  *uuid.UUID
	liberada               bool // cupom de liberação vigente: a competência não gera fatura (R17)
}

// precificar calcula a competência: cupons (só no mensal e sobre o plano) e, depois, o desconto do dono sobre o que resta.
func precificar(ctx context.Context, tx pgx.Tx, a *assinatura, ciclo string, valor decimal.Decimal, ad []adicional, comp time.Time) (preco, error) {
	p := preco{cheio: total(valor, ad)}
	usos, err := cuponsDe(ctx, tx, a.Empresa)
	if err != nil {
		return p, err
	}
	restaPlano := valor
	cem := decimal.NewFromInt(100)
	for _, u := range usos {
		var b beneficio
		if err := json.Unmarshal(u.Beneficio, &b); err != nil {
			return p, err
		}
		if !u.vale(b, comp) {
			continue
		}
		if b.Tipo == "liberacao" {
			p.liberada = true
			continue
		}
		if ciclo != CicloMensal {
			continue
		}
		var d decimal.Decimal
		switch {
		case b.Tipo == "percentual" && b.Percentual != nil:
			pct, err := decimal.NewFromString(*b.Percentual)
			if err != nil {
				return p, err
			}
			d = valor.Mul(pct).Div(cem).Round(2)
		case b.Tipo == "valor" && b.Valor != nil:
			if d, err = decimal.NewFromString(*b.Valor); err != nil {
				return p, err
			}
		case b.Tipo == "meses_gratis":
			d = valor
		}
		d = decimal.Min(d, restaPlano)
		if d.IsPositive() {
			restaPlano = restaPlano.Sub(d)
			p.desconto = p.desconto.Add(d)
			id := u.ID
			p.cupom = &id
		}
	}
	if a.DescontoAte == nil || !comp.After(*a.DescontoAte) {
		resta := p.cheio.Sub(p.desconto)
		var d decimal.Decimal
		switch {
		case a.DescontoPct.Valid:
			d = resta.Mul(a.DescontoPct.Decimal).Div(cem).Round(2)
		case a.DescontoValor.Valid:
			d = a.DescontoValor.Decimal
		}
		p.desconto = p.desconto.Add(decimal.Max(decimal.Zero, decimal.Min(d, resta)))
	}
	p.valor = p.cheio.Sub(p.desconto)
	return p, nil
}

type termo struct {
	ID     uuid.UUID
	Versao int
}

// termosVigentes: a maior versão publicada e não retirada; nil = nada publicado (R5).
func (s *Service) termosVigentes(ctx context.Context, tx pgx.Tx) (*termo, error) {
	var t termo
	err := tx.QueryRow(ctx, `SELECT id, versao FROM plataforma_termos WHERE retirado_em IS NULL ORDER BY versao DESC LIMIT 1`).Scan(&t.ID, &t.Versao)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &t, err
}

const chaveRegua = "cobranca_regua"

func lerRegua(ctx context.Context, tx pgx.Tx) (ReguaCobranca, error) {
	r := ReguaPadrao()
	var v string
	err := tx.QueryRow(ctx, `SELECT valor FROM plataforma_config WHERE chave = $1`, chaveRegua).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	var lida ReguaCobranca
	if json.Unmarshal([]byte(v), &lida) != nil || lida.validar() != nil {
		return r, nil // valor ilegível: a régua padrão é a mais branda que o dono aprovou
	}
	return lida, nil
}

// hoje é o dia de Brasília.
func (s *Service) hoje() time.Time { return br.DiaEmBrasilia(s.Now()) }
