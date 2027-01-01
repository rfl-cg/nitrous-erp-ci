package painel

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/perms"
)

type PainelModelo struct {
	ID        string       `json:"id" enum:"dono,gerente,vendedor,financeiro,inicio_atual"`
	Nome      string       `json:"nome"`
	Descricao string       `json:"descricao"`
	Itens     []PainelItem `json:"itens" doc:"Já sem os widgets que a pessoa não pode ver"`
	Ocultos   int          `json:"ocultos" doc:"Quantidade de widgets removidos do modelo por falta de permissão"`
}

type PainelModelos struct {
	Modelos []PainelModelo `json:"modelos"`
}

type PainelInicial struct {
	Origem   string       `json:"origem" enum:"layout,modelo"`
	LayoutID *uuid.UUID   `json:"layout_id,omitempty"`
	ModeloID string       `json:"modelo_id,omitempty"`
	Nome     string       `json:"nome"`
	Itens    []PainelItem `json:"itens"`
	Ocultos  int          `json:"ocultos" doc:"Apenas nos modelos: widgets removidos por falta de permissão"`
}

func it(uid, tipo, tam string, op ...string) PainelItem {
	o := map[string]string{}
	for i := 0; i+1 < len(op); i += 2 {
		o[op[i]] = op[i+1]
	}
	return PainelItem{UID: uid, Tipo: tipo, Tamanho: tam, Opcoes: o}
}

type modeloDef struct {
	id, nome, descricao string
	itens               []PainelItem
}

var modelosDef = []modeloDef{
	{"dono", "Dono (visão geral)", "Vendas e financeiro no mesmo painel.", []PainelItem{
		it("a1", "kpi_faturamento", "S"), it("a2", "kpi_vendas", "S"), it("a3", "kpi_ticket", "S"), it("a4", "kpi_lucro", "S"),
		it("a5", "kpi_receber", "S"), it("a6", "kpi_pagar", "S"), it("a7", "kpi_saldo_contas", "S"), it("a8", "kpi_atraso", "S"),
		it("n2", "kpi_capital_giro", "M"), it("n3", "kpi_inativos", "S"),
		it("b1", "vendas_tempo", "L"), it("b2", "faturamento_loja", "M"), it("b3", "produtos_top", "M"),
		it("c1", "fluxo_projetado", "L"), it("c2", "contas_vencer", "M"), it("c3", "estoque_alerta", "M"), it("c4", "funil", "M"), it("c5", "metas", "M")}},
	{"gerente", "Gerente (operação)", "Vendas, equipe e estoque.", []PainelItem{
		it("a1", "kpi_faturamento", "S"), it("a2", "kpi_vendas", "S"), it("a3", "kpi_ticket", "S"), it("a4", "kpi_receber", "S"),
		it("b1", "vendas_tempo", "L"), it("b2", "faturamento_loja", "M"), it("b3", "vendedores_comissao", "M"),
		it("c1", "produtos_top", "M"), it("c2", "funil", "M"), it("c3", "estoque_alerta", "M"), it("c4", "clientes_top", "M"), it("c5", "metas", "L")}},
	{"vendedor", "Vendedor (meu dia)", "Suas vendas, sua comissão e atalhos.", []PainelItem{
		it("a1", "kpi_faturamento", "S"), it("a2", "kpi_vendas", "S"), it("a3", "kpi_comissao", "S"), it("a4", "atalhos", "S"),
		it("b1", "metas", "M"), it("b2", "vendas_tempo", "L"), it("c1", "funil", "M"), it("c2", "produtos_top", "M"), it("c3", "estoque_alerta", "M"), it("c4", "aniversariantes", "M")}},
	{"financeiro", "Financeiro (caixa)", "Caixa, vencimentos, boletos e notas.", []PainelItem{
		it("a1", "kpi_receber", "S"), it("a2", "kpi_pagar", "S"), it("a3", "kpi_saldo_contas", "S"), it("a4", "kpi_atraso", "S"),
		it("b1", "fluxo_projetado", "L"), it("c1", "contas_vencer", "M", "lado", "receber"), it("c2", "contas_vencer", "M", "lado", "pagar"),
		it("d1", "saldo_conta", "M"), it("d2", "boletos", "M"), it("d3", "notas_situacao", "M"), it("d4", "formas_pagamento", "M")}},
	{"inicio_atual", "Início atual", "O Início de hoje: contadores de cadastros e «Novo cliente».", []PainelItem{
		it("a1", "cadastros", "M"), it("a2", "atalhos", "S")}},
}

// Modelos devolve os modelos por perfil, sem os widgets que a pessoa não pode ver.
func (s *Service) Modelos(ctx context.Context) (PainelModelos, error) {
	if _, err := perms.Principal(ctx); err != nil {
		return PainelModelos{}, err
	}
	out := PainelModelos{Modelos: []PainelModelo{}}
	for _, m := range modelosDef {
		out.Modelos = append(out.Modelos, modeloPara(ctx, m))
	}
	return out, nil
}

func modeloPara(ctx context.Context, m modeloDef) PainelModelo {
	r := PainelModelo{ID: m.id, Nome: m.nome, Descricao: m.descricao, Itens: []PainelItem{}}
	for _, i := range m.itens {
		if porTipo[i.Tipo].faltante(ctx) != "" {
			r.Ocultos++
			continue
		}
		cp := i
		cp.Opcoes = map[string]string{}
		for k, v := range i.Opcoes {
			cp.Opcoes[k] = v
		}
		r.Itens = append(r.Itens, cp)
	}
	return r
}

// modeloDoPerfil escolhe o modelo pelas permissões (sem campo novo no grupo de acesso).
func modeloDoPerfil(ctx context.Context) string {
	switch {
	case perms.Has(ctx, "*"):
		return "dono"
	case (perms.Has(ctx, "financeiro.receber.ver") || perms.Has(ctx, "financeiro.pagar.ver")) && !perms.Has(ctx, permVendas):
		return "financeiro"
	case perms.Has(ctx, "vendas.vendas.ver") && !perms.Has(ctx, permTodasVendas):
		return "vendedor"
	}
	return "gerente"
}

// Inicial devolve o que o painel abre: o layout padrão da pessoa ou o modelo do perfil.
func (s *Service) Inicial(ctx context.Context) (PainelInicial, error) {
	p, err := perms.Principal(ctx)
	if err != nil {
		return PainelInicial{}, err
	}
	if p.UserID != uuid.Nil {
		var l PainelLayout
		achou := false
		err := s.db.Tx(ctx, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `SELECT `+colunasLayout+` FROM painel_layouts WHERE user_id = $1 AND padrao`, p.UserID)
			if err != nil {
				return err
			}
			l, err = pgx.CollectOneRow(rows, lerLayout)
			if err == pgx.ErrNoRows {
				return nil
			}
			achou = err == nil
			return err
		})
		if err != nil {
			return PainelInicial{}, err
		}
		if achou {
			id := l.ID
			return PainelInicial{Origem: "layout", LayoutID: &id, Nome: l.Nome, Itens: l.Itens}, nil
		}
	}
	id := modeloDoPerfil(ctx)
	for _, m := range modelosDef {
		if m.id == id {
			r := modeloPara(ctx, m)
			return PainelInicial{Origem: "modelo", ModeloID: id, Nome: r.Nome, Itens: r.Itens, Ocultos: r.Ocultos}, nil
		}
	}
	return PainelInicial{}, apperr.NotFound("Modelo")
}
