package flex

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

const (
	PermVer   = "vendas.flex.ver"
	PermGerir = "vendas.flex.gerir"
	permPropr = "vendas.orcamentos.ver|vendas.vendas.ver|" + PermVer + "|" + PermGerir
)

type Service struct{ db *db.DB }

func NewService(d *db.DB) *Service { return &Service{db: d} }

// FlexSaldo é o saldo do mês corrente de um vendedor.
type FlexSaldo struct {
	FuncionarioID uuid.UUID `json:"funcionario_id"`
	Nome          string    `json:"nome"`
	Periodo       string    `json:"periodo" doc:"Mês do saldo (AAAA-MM, horário de Brasília)"`
	Saldo         string    `json:"saldo" doc:"Saldo em R$"`
	Ativo         bool      `json:"ativo" doc:"O flex está ativado na empresa"`
}

// FlexMovimento é uma linha do extrato.
type FlexMovimento struct {
	ID        uuid.UUID  `json:"id"`
	Periodo   string     `json:"periodo"`
	Tipo      string     `json:"tipo" enum:"verba_faturamento,credito_acima_tabela,consumo_desconto,ajuste_gestor"`
	Valor     string     `json:"valor" doc:"R$; negativo consome saldo"`
	PedidoID  *uuid.UUID `json:"pedido_id"`
	Descricao string     `json:"descricao" doc:"Pedido ou motivo do ajuste"`
	Por       string     `json:"por"`
	CriadoEm  time.Time  `json:"criado_em"`
}

// FlexExtrato é a página do extrato de um vendedor num mês.
type FlexExtrato struct {
	Resumo  FlexResumo      `json:"resumo"`
	Items   []FlexMovimento `json:"items"`
	Total   int             `json:"total"`
	Page    int             `json:"page"`
	PerPage int             `json:"per_page"`
}

// FlexResumo é o resumo do mês do extrato.
type FlexResumo struct {
	FuncionarioID uuid.UUID `json:"funcionario_id"`
	Nome          string    `json:"nome"`
	Periodo       string    `json:"periodo"`
	SaldoMes      string    `json:"saldo" doc:"Saldo do mês, em R$"`
	Entradas      string    `json:"entradas" doc:"Soma dos créditos do mês, em R$"`
	Saidas        string    `json:"saidas" doc:"Soma dos consumos e ajustes negativos do mês, em R$"`
}

type FlexExtratoFiltro struct {
	FuncionarioID string `query:"funcionario_id" format:"uuid" doc:"Vazio: o seu saldo. Ver o de outro usuário exige vendas.flex.ver"`
	Periodo       string `query:"periodo" pattern:"^(\\d{4}-(0[1-9]|1[0-2]))?$" doc:"AAAA-MM; vazio: o mês corrente"`
	Page          int    `query:"page" default:"1" minimum:"1"`
	PerPage       int    `query:"per_page" default:"50" minimum:"1" maximum:"200"`
}

type FlexAjusteInput struct {
	FuncionarioID uuid.UUID `json:"funcionario_id"`
	Valor         string    `json:"valor" doc:"R$ a somar ao saldo do mês (negativo subtrai), até 2 casas"`
	Motivo        string    `json:"motivo" minLength:"3" maxLength:"300"`
}

var rePeriodo = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)

func (s *Service) Config(ctx context.Context) (FlexConfig, error) {
	if err := perms.Require(ctx, permPropr); err != nil {
		return FlexConfig{}, err
	}
	var c FlexConfig
	err := s.db.Tx(ctx, func(tx pgx.Tx) (err error) { c, err = LerConfig(ctx, tx); return })
	return c, err
}

func (s *Service) DefinirConfig(ctx context.Context, in FlexConfig) (FlexConfig, error) {
	if err := perms.RequireHumano(ctx, PermGerir, "Somente um usuário conectado pode alterar o saldo flex."); err != nil {
		return FlexConfig{}, err
	}
	f := apperr.Fields{}
	teto := num.Moeda(f, "ajuste_max", in.AjusteMax)
	if in.AjusteMax == "" {
		teto = decimal.NewFromInt(10000)
	}
	if !teto.IsPositive() || teto.GreaterThan(decimal.NewFromInt(10000000)) {
		f.Add("ajuste_max", "Informe um teto maior que zero, até R$ 10.000.000,00.")
	}
	pct := num.Dec(f, "verba_pct", in.VerbaPct)
	if pct.IsNegative() || pct.GreaterThan(decimal.NewFromInt(100)) || pct.Exponent() < -2 {
		f.Add("verba_pct", "Informe de 0 a 100, com até 2 casas.")
	}
	if err := f.Err(); err != nil {
		return FlexConfig{}, err
	}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		antes, err := LerConfig(ctx, tx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO flex_config (tenant_id, ativo, verba_pct, credita_acima_tabela, ajuste_max) VALUES (app_tenant(), $1, $2, $3, $4)
			ON CONFLICT (tenant_id) DO UPDATE SET ativo = $1, verba_pct = $2, credita_acima_tabela = $3, ajuste_max = $4, updated_at = now()`, in.Ativo, pct, in.CreditaAcimaTabela, teto); err != nil {
			return err
		}
		in.VerbaPct, in.AjusteMax = num.S2(pct), num.S2(teto)
		return audit.Log(ctx, tx, "flex", uuid.Nil, "config_alterada", map[string]any{"de": antes, "para": in})
	})
	return in, err
}

// dono resolve de quem é o saldo pedido: o próprio (padrão) ou, com vendas.flex.ver, o de outra pessoa. Para chave de API (MCP), o
// «próprio» é o de quem criou a chave (DonoID), a mesma pessoa de quem o pedido gasta o saldo (vendas/flex.go).
func (s *Service) dono(ctx context.Context, tx pgx.Tx, pedido string) (uuid.UUID, error) {
	if pedido != "" {
		id, err := uuid.Parse(pedido)
		if err != nil {
			return uuid.Nil, apperr.Invalid(map[string]string{"funcionario_id": "Identificador inválido."})
		}
		if id != uuid.Nil {
			proprio, _, err := acesso.FuncionarioDoPrincipal(ctx, tx) // uuid.Nil: sem funcionário ligado
			if err != nil {
				return uuid.Nil, err
			}
			if id != proprio {
				if err := perms.Require(ctx, PermVer+"|"+PermGerir); err != nil {
					return uuid.Nil, err
				}
			}
			return id, nil
		}
	}
	id, _, err := acesso.FuncionarioDoPrincipal(ctx, tx) // uuid.Nil: sem funcionário, então não há flex para ele
	if err != nil {
		return uuid.Nil, err
	}
	if id == uuid.Nil {
		return uuid.Nil, apperr.NotFound("Cadastro de funcionário do seu usuário")
	}
	return id, nil
}

func nomeDe(ctx context.Context, tx pgx.Tx, id uuid.UUID) (string, error) {
	var n string
	err := tx.QueryRow(ctx, `SELECT nome FROM funcionarios WHERE id = $1 AND deleted_at IS NULL`, id).Scan(&n)
	if err == pgx.ErrNoRows {
		return "", apperr.NotFound("Funcionário")
	}
	return n, err
}

func periodoTexto(ctx context.Context, tx pgx.Tx, periodo string) (data, texto string, err error) {
	if periodo == "" {
		err = tx.QueryRow(ctx, `SELECT `+PeriodoSQL+`::text`).Scan(&data)
	} else if !rePeriodo.MatchString(periodo) {
		return "", "", apperr.Invalid(map[string]string{"periodo": "Use o formato AAAA-MM."})
	} else {
		data = periodo + "-01"
	}
	return data, data[:7], err
}

// MeuSaldo é o saldo do mês corrente da pessoa logada (ou da que se pede, com vendas.flex.ver).
func (s *Service) Saldo(ctx context.Context, funcionario string) (FlexSaldo, error) {
	if err := perms.Require(ctx, permPropr); err != nil {
		return FlexSaldo{}, err
	}
	var out FlexSaldo
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		id, err := s.dono(ctx, tx, funcionario)
		if err != nil {
			return err
		}
		cfg, err := LerConfig(ctx, tx)
		if err != nil {
			return err
		}
		out, err = saldoDe(ctx, tx, id)
		out.Ativo = cfg.Ativo
		return err
	})
	return out, err
}

func saldoDe(ctx context.Context, tx pgx.Tx, id uuid.UUID) (FlexSaldo, error) {
	out := FlexSaldo{FuncionarioID: id}
	var v decimal.Decimal
	if err := tx.QueryRow(ctx, `SELECT f.nome, flex_periodo()::text,
		coalesce((SELECT sum(m.valor) FROM flex_movimentos m WHERE m.funcionario_id = f.id AND m.periodo = flex_periodo()), 0)
		FROM funcionarios f WHERE f.id = $1 AND f.deleted_at IS NULL`, id).Scan(&out.Nome, &out.Periodo, &v); err != nil {
		if err == pgx.ErrNoRows {
			return out, apperr.NotFound("Funcionário")
		}
		return out, err
	}
	out.Periodo, out.Saldo = out.Periodo[:7], num.S2(v)
	return out, nil
}

// Saldos lista o saldo do mês de todos os funcionários ativos (gestor).
func (s *Service) Saldos(ctx context.Context) ([]FlexSaldo, error) {
	if err := perms.Require(ctx, PermVer+"|"+PermGerir); err != nil {
		return nil, err
	}
	out := []FlexSaldo{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		cfg, err := LerConfig(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT f.id, f.nome, flex_periodo()::text, coalesce(sum(m.valor), 0)
			FROM funcionarios f LEFT JOIN flex_movimentos m ON m.funcionario_id = f.id AND m.periodo = flex_periodo()
			WHERE f.deleted_at IS NULL AND f.ativo GROUP BY f.id, f.nome ORDER BY f.nome`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var x FlexSaldo
			var v decimal.Decimal
			if err := rows.Scan(&x.FuncionarioID, &x.Nome, &x.Periodo, &v); err != nil {
				return err
			}
			x.Periodo, x.Saldo, x.Ativo = x.Periodo[:7], num.S2(v), cfg.Ativo
			out = append(out, x)
		}
		return rows.Err()
	})
	return out, err
}

// Extrato é o extrato do mês de um vendedor: cada movimento com quem lançou, mais o resumo do mês.
func (s *Service) Extrato(ctx context.Context, f FlexExtratoFiltro) (FlexExtrato, error) {
	if err := perms.Require(ctx, permPropr); err != nil {
		return FlexExtrato{}, err
	}
	j := db.NovaJanela(f.Page, f.PerPage, 50, 200) // padrão fixo de 50 (o extrato nunca usou o da empresa)
	f.Page, f.PerPage = j.Page, j.Per
	out := FlexExtrato{Items: []FlexMovimento{}, Page: f.Page, PerPage: f.PerPage}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		id, err := s.dono(ctx, tx, f.FuncionarioID)
		if err != nil {
			return err
		}
		data, texto, err := periodoTexto(ctx, tx, f.Periodo)
		if err != nil {
			return err
		}
		nome, err := nomeDe(ctx, tx, id)
		if err != nil {
			return err
		}
		var saldo, ent, sai decimal.Decimal
		if err := tx.QueryRow(ctx, `SELECT coalesce(sum(valor), 0), coalesce(sum(valor) FILTER (WHERE valor > 0), 0), coalesce(sum(valor) FILTER (WHERE valor < 0), 0), count(*)
			FROM flex_movimentos WHERE funcionario_id = $1 AND periodo = $2::date AND tipo <> 'autorizacao_gerente'`, id, data).Scan(&saldo, &ent, &sai, &out.Total); err != nil {
			return err
		}
		out.Resumo = FlexResumo{FuncionarioID: id, Nome: nome, Periodo: texto, SaldoMes: num.S2(saldo), Entradas: num.S2(ent), Saidas: num.S2(sai)}
		limite, args := j.SQLParam(3)
		rows, err := tx.Query(ctx, `SELECT m.id, m.periodo::text, m.tipo, m.valor, m.pedido_id, coalesce(m.motivo, ''), m.ator_nome, m.criado_em
			FROM flex_movimentos m WHERE m.funcionario_id = $1 AND m.periodo = $2::date AND m.tipo <> 'autorizacao_gerente' ORDER BY m.criado_em DESC, m.id DESC`+limite,
			append([]any{id, data}, args...)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var m FlexMovimento
			var v decimal.Decimal
			if err := rows.Scan(&m.ID, &m.Periodo, &m.Tipo, &v, &m.PedidoID, &m.Descricao, &m.Por, &m.CriadoEm); err != nil {
				return err
			}
			m.Periodo, m.Valor = m.Periodo[:7], num.S2(v)
			out.Items = append(out.Items, m)
		}
		return rows.Err()
	})
	return out, err
}

// Ajustar é o ajuste do gestor: soma (ou subtrai) do saldo do mês corrente, com motivo, no livro e na auditoria.
func (s *Service) Ajustar(ctx context.Context, in FlexAjusteInput) (FlexSaldo, error) {
	if err := perms.RequireHumano(ctx, PermGerir, "Somente um usuário conectado pode ajustar o saldo flex."); err != nil {
		return FlexSaldo{}, err
	}
	f := apperr.Fields{}
	valor := num.Moeda(f, "valor", in.Valor)
	if valor.IsZero() && f["valor"] == "" {
		f.Add("valor", "Informe um valor diferente de zero.")
	}
	motivo := strings.TrimSpace(in.Motivo)
	if len([]rune(motivo)) < 3 {
		f.Add("motivo", "Explique o motivo do ajuste.")
	}
	if err := f.Err(); err != nil {
		return FlexSaldo{}, err
	}
	p := authctx.Atual(ctx)
	var out FlexSaldo
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		nome, err := nomeDe(ctx, tx, in.FuncionarioID)
		if err != nil {
			return err
		}
		cfg, err := LerConfig(ctx, tx)
		if err != nil {
			return err
		}
		if !cfg.Ativo {
			return apperr.Conflict("O saldo flex está desativado: ative-o antes de ajustar saldos.")
		}
		var ativo bool
		if err := tx.QueryRow(ctx, `SELECT ativo FROM funcionarios WHERE id = $1`, in.FuncionarioID).Scan(&ativo); err != nil {
			return err
		}
		if !ativo {
			return apperr.Conflict("Este funcionário está inativo: não é possível ajustar o saldo.")
		}
		if proprio, _, err := acesso.FuncionarioDoPrincipal(ctx, tx); err != nil {
			return err
		} else if proprio == in.FuncionarioID {
			return apperr.Forbidden("Você não pode ajustar o próprio saldo flex: solicite a outro gestor.")
		}
		if teto := decimal.RequireFromString(cfg.AjusteMax); valor.Abs().GreaterThan(teto) {
			return apperr.Invalid(map[string]string{"valor": "O ajuste excede o teto de " + br.Reais(teto) + " por lançamento (configurável)."})
		}
		if err := Travar(ctx, tx, in.FuncionarioID); err != nil {
			return err
		}
		antes, err := Saldo(ctx, tx, in.FuncionarioID)
		if err != nil {
			return err
		}
		var id uuid.UUID
		if err := tx.QueryRow(ctx, `INSERT INTO flex_movimentos (tenant_id, funcionario_id, tipo, valor, motivo, ator_id, ator_nome)
			VALUES (app_tenant(), $1, 'ajuste_gestor', $2::numeric, $3, $4, $5) RETURNING id`, in.FuncionarioID, valor.String(), motivo, p.AtorID(), p.Nome).Scan(&id); err != nil {
			return err
		}
		if err := audit.Log(ctx, tx, "flex", in.FuncionarioID, "ajustado", map[string]any{"funcionario": nome, "valor": num.S2(valor), "motivo": motivo,
			"saldo": map[string]string{"de": num.S2(antes), "para": num.S2(antes.Add(valor))}}); err != nil {
			return err
		}
		if out, err = saldoDe(ctx, tx, in.FuncionarioID); err != nil {
			return err
		}
		out.Ativo = cfg.Ativo
		return nil
	})
	if err != nil {
		return FlexSaldo{}, err
	}
	return out, nil
}
