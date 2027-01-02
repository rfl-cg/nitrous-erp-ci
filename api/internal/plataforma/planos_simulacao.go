package plataforma

// SAAS-08: «Simular alteração de preço». Só leitura: nada é gravado. Quem já assina mantém o preço contratado; o efeito é o de aplicar o
// preço novo a essas assinaturas e o de quem ainda vai contratar o plano. Valores de tabela, mensalizados, sem cupons nem descontos.

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/httpapi"
)

// SimulacaoPrecoEntrada é o preço novo a simular; vazio mantém o atual.
type SimulacaoPrecoEntrada struct {
	Plano       string `json:"plano" minLength:"1" maxLength:"32"`
	PrecoMensal string `json:"preco_mensal,omitempty" required:"false" maxLength:"20"`
	PrecoAnual  string `json:"preco_anual,omitempty" required:"false" maxLength:"20"`
}

// SimulacaoPreco é a estimativa do efeito de um preço novo.
type SimulacaoPreco struct {
	Plano     string `json:"plano"`
	PlanoNome string `json:"plano_nome"`
	// quem já assina
	Assinaturas   int    `json:"assinaturas" doc:"Assinaturas ativas do plano; mantêm o preço contratado"`
	ReceitaAtual  string `json:"receita_atual,omitempty" doc:"Mensal, pelo preço contratado, sem descontos"`
	ReceitaSeNovo string `json:"receita_com_preco_novo,omitempty" doc:"Mensal, se o preço novo fosse aplicado a elas"`
	// quem ainda não assina
	SemAssinatura  int    `json:"sem_assinatura" doc:"Empresas no plano sem assinatura: pagam o preço vigente ao contratar"`
	PotencialAtual string `json:"potencial_atual,omitempty" doc:"Mensal, com o preço mensal atual"`
	PotencialNovo  string `json:"potencial_novo,omitempty"`
}

func precoSimulado(campo, texto string, atual decimal.NullDecimal, f apperr.Fields) decimal.NullDecimal {
	if trim(texto) == "" {
		return atual
	}
	v, err := decimal.NewFromString(trim(texto))
	if err != nil || !v.IsPositive() || !v.Equal(v.Round(2)) || v.GreaterThan(decimal.NewFromInt(1_000_000)) {
		f.Add(campo, "Informe um valor maior que zero, com até duas casas.")
		return atual
	}
	return decimal.NewNullDecimal(v)
}

// SimularPreco estima o efeito de um preço novo.
func (s *Service) SimularPreco(ctx context.Context, in SimulacaoPrecoEntrada) (SimulacaoPreco, error) {
	o := SimulacaoPreco{Plano: in.Plano}
	d, err := s.Dono(ctx)
	if err != nil {
		return o, err
	}
	if trim(in.PrecoMensal) == "" && trim(in.PrecoAnual) == "" {
		return o, apperr.Invalid(map[string]string{"preco_mensal": "Informe o preço mensal ou o anual."})
	}
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		var mensal, anual decimal.NullDecimal
		e := tx.QueryRow(ctx, `SELECT nome, preco_mensal, preco_anual FROM plataforma_planos WHERE codigo = $1`, in.Plano).Scan(&o.PlanoNome, &mensal, &anual)
		if errors.Is(e, pgx.ErrNoRows) {
			return apperr.Invalid(map[string]string{"plano": "Escolha um plano do catálogo."})
		} else if e != nil {
			return e
		}
		f := apperr.Fields{}
		novoMensal := precoSimulado("preco_mensal", in.PrecoMensal, mensal, f)
		novoAnual := precoSimulado("preco_anual", in.PrecoAnual, anual, f)
		if err := f.Err(); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT ciclo, valor FROM plataforma_assinaturas a
				LEFT JOIN app_console_tenants_cobranca() c ON c.id = a.empresa_id
			WHERE a.plano = $1 AND a.estado = 'ativa' AND coalesce(c.cobranca_status, '') <> 'nenhuma'`, in.Plano)
		if err != nil {
			return err
		}
		atual, novo := decimal.Zero, decimal.Zero
		var ciclo string
		var valor decimal.Decimal
		if _, err := pgx.ForEachRow(rows, []any{&ciclo, &valor}, func() error {
			o.Assinaturas++
			atual = atual.Add(mensalizadoReceita(valor, ciclo))
			n, informado := novoMensal, in.PrecoMensal
			if ciclo == "anual" {
				n, informado = novoAnual, in.PrecoAnual
			}
			// ciclo sem preço novo informado: a assinatura fica pelo que contratou
			if n.Valid && trim(informado) != "" {
				novo = novo.Add(mensalizadoReceita(n.Decimal, ciclo))
			} else {
				novo = novo.Add(mensalizadoReceita(valor, ciclo))
			}
			return nil
		}); err != nil {
			return err
		}
		if o.Assinaturas > 0 {
			o.ReceitaAtual, o.ReceitaSeNovo = dinheiroTexto(atual), dinheiroTexto(novo)
		}
		if err := tx.QueryRow(ctx, `SELECT count(*)::int FROM app_console_tenants() t
			WHERE t.plano = $1 AND t.situacao IN ('teste', 'ativa') AND t.id NOT IN (SELECT id FROM app_console_tenants_isentas())
				AND NOT EXISTS (SELECT 1 FROM plataforma_assinaturas a WHERE a.empresa_id = t.id AND a.estado <> 'cancelada')`, in.Plano).Scan(&o.SemAssinatura); err != nil {
			return err
		}
		if o.SemAssinatura > 0 && mensal.Valid {
			n := decimal.NewFromInt(int64(o.SemAssinatura))
			o.PotencialAtual = dinheiroTexto(mensal.Decimal.Mul(n))
		}
		if o.SemAssinatura > 0 && novoMensal.Valid {
			o.PotencialNovo = dinheiroTexto(novoMensal.Decimal.Mul(decimal.NewFromInt(int64(o.SemAssinatura))))
		}
		return nil
	})
	if err == nil {
		s.auditarLeitura(ctx, d, "simulacao-preco")
	}
	return o, err
}

// registrarSimulacao é chamado por registrarPlanos.
func (s *Service) registrarSimulacao(api huma.API) {
	huma.Register(api, opDono("plataforma-plano-simular", http.MethodPost, "/planos/simular", "SAAS-08: simular alteração de preço (só leitura)"),
		func(ctx context.Context, in *struct{ Body SimulacaoPrecoEntrada }) (*struct{ Body SimulacaoPreco }, error) {
			r, err := s.SimularPreco(ctx, in.Body)
			return &struct{ Body SimulacaoPreco }{r}, httpapi.Err(ctx, err)
		})
}
