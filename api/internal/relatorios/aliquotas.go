package relatorios

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/edicao"
	"nitrous/api/internal/platform/num"
	"nitrous/api/internal/platform/perms"
)

// Alíquotas da loja (LX-02): aproximação do imposto da venda até o fiscal estar em produção. Até 6 linhas por loja,
// cada uma de 0 a 60%, somando menos de 90%.
const maxAliquotas = 6

type AliquotaLoja struct {
	Nome       string `json:"nome" minLength:"1" maxLength:"40" doc:"Ex.: ICMS, PIS/COFINS, DAS"`
	Percentual string `json:"percentual" doc:"0 a 60, duas casas"`
	Base       string `json:"base,omitempty" required:"false" enum:"preco,agregado" doc:"preco = incide sobre o preço de venda (padrão); agregado = apenas sobre preço menos custo (desconta o crédito das compras)"`
}

type AliquotasLoja struct {
	AtualizadoEm time.Time      `json:"atualizado_em"`
	LojaID       uuid.UUID      `json:"loja_id"`
	Itens        []AliquotaLoja `json:"itens"`
	Total        string         `json:"total" doc:"Soma dos percentuais"`
}

type AliquotasLojaEntrada struct {
	edicao.Precondicao
	Itens []AliquotaLoja `json:"itens" maxItems:"6"`
}

func lerAliquotas(ctx context.Context, tx pgx.Tx, loja uuid.UUID) ([]AliquotaLoja, error) {
	rows, err := tx.Query(ctx, `SELECT nome, percentual::text, base FROM loja_aliquotas WHERE loja_id=$1 ORDER BY ordem`, loja)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AliquotaLoja{}
	for rows.Next() {
		var a AliquotaLoja
		if err := rows.Scan(&a.Nome, &a.Percentual, &a.Base); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func totalAliquotas(itens []AliquotaLoja) decimal.Decimal {
	t := decimal.Zero
	for _, a := range itens {
		p := num.DecOuZero(a.Percentual)
		t = t.Add(p)
	}
	return t
}

func lojaVisivel(ctx context.Context, tx pgx.Tx, loja uuid.UUID) error {
	ok, err := db.ExistemTodos(ctx, tx, db.Lojas, []uuid.UUID{loja})
	if err != nil {
		return err
	}
	if !ok {
		return apperr.NotFound("Loja")
	}
	return perms.RequireLoja(ctx, tx, loja)
}

// Aliquotas devolve as alíquotas da loja (quem vê custos ou administra lojas).
func (s *Service) Aliquotas(ctx context.Context, loja uuid.UUID) (AliquotasLoja, error) {
	out := AliquotasLoja{LojaID: loja}
	if err := perms.Require(ctx, "config.lojas|"+PermCustos); err != nil {
		return out, err
	}
	err := s.db.LeituraConsistente(ctx, func(tx pgx.Tx) (err error) {
		if err = lojaVisivel(ctx, tx, loja); err != nil {
			return
		}
		if err = tx.QueryRow(ctx, `SELECT updated_at FROM lojas WHERE id=$1`, loja).Scan(&out.AtualizadoEm); err != nil {
			return
		}
		out.Itens, err = lerAliquotas(ctx, tx, loja)
		return
	})
	out.Total = totalAliquotas(out.Itens).StringFixed(2)
	return out, err
}

// validarAliquotas confere a lista de percentuais (da loja, de um perfil ou de uma simulação) e a devolve normalizada.
func validarAliquotas(itens []AliquotaLoja) ([]AliquotaLoja, decimal.Decimal, error) {
	f := apperr.Fields{}
	if len(itens) > maxAliquotas {
		f.Add("itens", fmt.Sprintf("No máximo %d alíquotas por loja.", maxAliquotas))
	}
	novos := make([]AliquotaLoja, 0, len(itens))
	soma := decimal.Zero
	for i, a := range itens {
		campo := fmt.Sprintf("itens.%d", i)
		nome := strings.TrimSpace(a.Nome)
		if nome == "" || len([]rune(nome)) > 40 {
			f.Add(campo+".nome", "Informe o nome (até 40 caracteres).")
		}
		p := num.Dec(f, campo+".percentual", a.Percentual)
		if p.IsNegative() || p.GreaterThan(decimal.NewFromInt(60)) || p.Exponent() < -2 {
			f.Add(campo+".percentual", "Use um percentual de 0 a 60, com até duas casas.")
		}
		base := a.Base
		if base == "" {
			base = "preco"
		}
		if base != "preco" && base != "agregado" {
			f.Add(campo+".base", "Use preco ou agregado.")
		}
		soma = soma.Add(p)
		novos = append(novos, AliquotaLoja{Nome: nome, Percentual: p.StringFixed(2), Base: base})
	}
	if soma.GreaterThanOrEqual(decimal.NewFromInt(90)) {
		f.Add("itens", "A soma das alíquotas deve ser inferior a 90%.")
	}
	return novos, soma, f.Err()
}

// SalvarAliquotas troca a lista da loja e grava no histórico da loja o antes e o depois.
func (s *Service) SalvarAliquotas(ctx context.Context, loja uuid.UUID, in AliquotasLojaEntrada) (AliquotasLoja, error) {
	if err := perms.Require(ctx, "config.lojas"); err != nil {
		return AliquotasLoja{}, err
	}
	novos, soma, err := validarAliquotas(in.Itens)
	if err != nil {
		return AliquotasLoja{}, err
	}
	var atualizado time.Time
	err = s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := lojaVisivel(ctx, tx, loja); err != nil {
			return err
		}
		if err := edicao.ConferirLoja(ctx, tx, loja, in.Versao); err != nil {
			return err
		}
		antes, err := lerAliquotas(ctx, tx, loja)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM loja_aliquotas WHERE loja_id=$1`, loja); err != nil {
			return err
		}
		for i, a := range novos {
			if _, err := tx.Exec(ctx, `INSERT INTO loja_aliquotas (tenant_id, loja_id, ordem, nome, percentual, base) VALUES (app_tenant(), $1, $2, $3, $4, $5)`,
				loja, i+1, a.Nome, a.Percentual, a.Base); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(ctx, `UPDATE lojas SET updated_at=updated_at WHERE id=$1 RETURNING updated_at`, loja).Scan(&atualizado); err != nil {
			return err
		}
		return audit.Log(ctx, tx, "loja", loja, "aliquotas_alteradas", map[string]any{"antes": antes, "depois": novos})
	})
	if err != nil {
		return AliquotasLoja{}, err
	}
	return AliquotasLoja{LojaID: loja, AtualizadoEm: atualizado, Itens: novos, Total: soma.StringFixed(2)}, nil
}
