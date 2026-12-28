package plataforma

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/texto"
)

// EMP-04: catálogo de planos da plataforma (limites de usuários e lojas) e dias do teste de uma empresa nova.
// O que a empresa enxerga do próprio plano está em internal/planos.

// PlanoCatalogo é uma linha do catálogo. Limite vazio = sem limite; módulos vazios = todos.
type PlanoCatalogo struct {
	Codigo      string    `json:"codigo"`
	Nome        string    `json:"nome"`
	Descricao   string    `json:"descricao"`
	MaxUsuarios *int      `json:"max_usuarios,omitempty"`
	MaxLojas    *int      `json:"max_lojas,omitempty"`
	Modulos     []string  `json:"modulos"`
	Ordem       int       `json:"ordem"`
	Ativo       bool      `json:"ativo"`
	Empresas    int       `json:"empresas" doc:"Empresas que usam atualmente este plano"`
	Atualizado  time.Time `json:"atualizado_em"`
}

type CatalogoPlanos struct {
	Itens     []PlanoCatalogo `json:"itens"`
	TesteDias int             `json:"teste_dias" doc:"Dias de teste de uma empresa nova"`
}

type PlanoEntrada struct {
	Nome        string   `json:"nome" minLength:"2" maxLength:"60"`
	Descricao   string   `json:"descricao,omitempty" required:"false" maxLength:"300"`
	MaxUsuarios *int     `json:"max_usuarios,omitempty" required:"false" minimum:"1" doc:"Vazio: sem limite"`
	MaxLojas    *int     `json:"max_lojas,omitempty" required:"false" minimum:"1" doc:"Vazio: sem limite"`
	Modulos     []string `json:"modulos,omitempty" required:"false" maxItems:"500" doc:"Vazio: todos os módulos"`
	Ordem       int      `json:"ordem,omitempty" required:"false"`
	Ativo       bool     `json:"ativo"`
	Motivo      string   `json:"motivo" minLength:"10" maxLength:"300" doc:"Obrigatório (mínimo 10 caracteres): vai para o registro de auditoria do console"`
}

type TesteDiasEntrada struct {
	Dias   int    `json:"dias" minimum:"1" maximum:"90"`
	Motivo string `json:"motivo" minLength:"10" maxLength:"300" doc:"Obrigatório (mínimo 10 caracteres): vai para o registro de auditoria do console"`
}

var reCodigoPlano = regexp.MustCompile(`^[a-z][a-z0-9_]{1,31}$`)

// planoExiste diz se o código é do catálogo; com soAtivo, só vale plano ativo (usado ao mudar o plano e ao criar empresa).
func planoExiste(ctx context.Context, tx pgx.Tx, codigo string, soAtivo bool) (bool, error) {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM plataforma_planos WHERE codigo = $1 AND (ativo OR NOT $2))`, codigo, soAtivo).Scan(&ok)
	return ok, err
}

// codigosPlanos devolve os códigos do catálogo na ordem dele (usado pela margem por plano, CD-11).
func codigosPlanos(ctx context.Context, tx pgx.Tx) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT codigo FROM plataforma_planos ORDER BY ordem, codigo`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (s *Service) Planos(ctx context.Context) (CatalogoPlanos, error) {
	if _, err := s.Dono(ctx); err != nil {
		return CatalogoPlanos{}, err
	}
	out := CatalogoPlanos{Itens: []PlanoCatalogo{}}
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT p.codigo, p.nome, p.descricao, p.max_usuarios, p.max_lojas, p.modulos, p.ordem, p.ativo, p.atualizado_em,
			(SELECT count(*)::int FROM app_console_tenants() t WHERE t.plano = p.codigo)
			FROM plataforma_planos p ORDER BY p.ordem, p.codigo`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p PlanoCatalogo
			if err := rows.Scan(&p.Codigo, &p.Nome, &p.Descricao, &p.MaxUsuarios, &p.MaxLojas, &p.Modulos, &p.Ordem, &p.Ativo, &p.Atualizado, &p.Empresas); err != nil {
				return err
			}
			if p.Modulos == nil {
				p.Modulos = []string{}
			}
			out.Itens = append(out.Itens, p)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		out.TesteDias, err = testeDias(ctx, tx)
		return err
	})
	return out, err
}

func testeDias(ctx context.Context, tx pgx.Tx) (int, error) {
	var d int
	err := tx.QueryRow(ctx, `SELECT app_teste_dias()`).Scan(&d)
	return d, err
}

// SalvarPlano cria ou altera um plano do catálogo (com motivo, na auditoria). Plano em uso por empresa não pode ser desativado.
func (s *Service) SalvarPlano(ctx context.Context, codigo string, in PlanoEntrada) (CatalogoPlanos, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return CatalogoPlanos{}, err
	}
	if !reCodigoPlano.MatchString(codigo) {
		return CatalogoPlanos{}, apperr.Invalid(map[string]string{"codigo": "Use letras minúsculas, números e «_» (2 a 32 caracteres)."})
	}
	in.Nome = strings.TrimSpace(in.Nome)
	if len([]rune(in.Nome)) < 2 {
		return CatalogoPlanos{}, apperr.Invalid(map[string]string{"nome": "Informe o nome do plano."})
	}
	if in.Motivo, err = motivoObrigatorio(in.Motivo); err != nil {
		return CatalogoPlanos{}, err
	}
	if f := (apperr.Fields{}); !texto.CabeLista(f, "modulos", len(in.Modulos), texto.MaxOpcoes, "A lista de módulos") {
		return CatalogoPlanos{}, apperr.Invalid(f)
	}
	if in.Modulos == nil {
		in.Modulos = []string{}
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var antes PlanoCatalogo
		e := tx.QueryRow(ctx, `SELECT nome, descricao, max_usuarios, max_lojas, modulos, ordem, ativo FROM plataforma_planos WHERE codigo = $1 FOR UPDATE`, codigo).
			Scan(&antes.Nome, &antes.Descricao, &antes.MaxUsuarios, &antes.MaxLojas, &antes.Modulos, &antes.Ordem, &antes.Ativo)
		existia := e == nil
		if e != nil && !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		if existia && antes.Ativo && !in.Ativo {
			var n int
			if e := tx.QueryRow(ctx, `SELECT count(*)::int FROM app_console_tenants() WHERE plano = $1`, codigo).Scan(&n); e != nil {
				return e
			}
			if n > 0 {
				return apperr.Conflict("Há empresas neste plano: altere o plano delas antes de desativá-lo.")
			}
		}
		if _, e := tx.Exec(ctx, `INSERT INTO plataforma_planos (codigo, nome, descricao, max_usuarios, max_lojas, modulos, ordem, ativo)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
			ON CONFLICT (codigo) DO UPDATE SET nome = EXCLUDED.nome, descricao = EXCLUDED.descricao, max_usuarios = EXCLUDED.max_usuarios,
			  max_lojas = EXCLUDED.max_lojas, modulos = EXCLUDED.modulos, ordem = EXCLUDED.ordem, ativo = EXCLUDED.ativo, atualizado_em = now()`,
			codigo, in.Nome, strings.TrimSpace(in.Descricao), in.MaxUsuarios, in.MaxLojas, in.Modulos, in.Ordem, in.Ativo); e != nil {
			return e
		}
		dados := map[string]any{"depois": map[string]any{"nome": in.Nome, "max_usuarios": in.MaxUsuarios, "max_lojas": in.MaxLojas, "ativo": in.Ativo}}
		if existia {
			dados["antes"] = map[string]any{"nome": antes.Nome, "max_usuarios": antes.MaxUsuarios, "max_lojas": antes.MaxLojas, "ativo": antes.Ativo}
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "plano.salvar", AlvoTipo: "plano", AlvoNome: codigo, Motivo: in.Motivo, Dados: dados})
	})
	if err != nil {
		return CatalogoPlanos{}, err
	}
	return s.Planos(ctx)
}

// SalvarTesteDias muda quantos dias de teste uma empresa NOVA recebe (as que já existem não mudam).
func (s *Service) SalvarTesteDias(ctx context.Context, in TesteDiasEntrada) (CatalogoPlanos, error) {
	d, err := s.Dono(ctx)
	if err != nil {
		return CatalogoPlanos{}, err
	}
	if in.Dias < 1 || in.Dias > 90 {
		return CatalogoPlanos{}, apperr.Invalid(map[string]string{"dias": "Informe de 1 a 90 dias."})
	}
	if in.Motivo, err = motivoObrigatorio(in.Motivo); err != nil {
		return CatalogoPlanos{}, err
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		antes, err := testeDias(ctx, tx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO plataforma_config (chave, valor) VALUES ('teste_dias', $1) ON CONFLICT (chave) DO UPDATE SET valor = EXCLUDED.valor, atualizado_em = now()`, strconv.Itoa(in.Dias)); err != nil {
			return err
		}
		return s.auditarTx(ctx, tx, d, Acao{Nome: "config.teste_dias", AlvoTipo: "config", AlvoNome: "teste_dias", Motivo: in.Motivo, Dados: map[string]any{"antes": antes, "depois": in.Dias}})
	})
	if err != nil {
		return CatalogoPlanos{}, err
	}
	return s.Planos(ctx)
}
