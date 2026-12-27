package relatorios

import (
	"context"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/perms"
)

// RodarEmTx roda um relatório dentro de uma transação já aberta (sob RLS), com as lojas já resolvidas pelo chamador.
// Serve ao painel: os widgets usam a mesma consulta do relatório, então os números são os mesmos. Confere a permissão
// do relatório e aplica a política de custo do painel aos cartões e às linhas.
func (s *Service) RodarEmTx(ctx context.Context, tx pgx.Tx, id string, filtros map[string]string, lojas []uuid.UUID, filtrar bool, sort string, desc bool, limite int) (Saida, error) {
	d, err := s.achar(id)
	if err != nil {
		return Saida{}, err
	}
	if err := exigir(ctx, d); err != nil {
		return Saida{}, err
	}
	ver := perms.PodeVerCustos(ctx)
	f, err := validarFiltros(d, filtros)
	if err != nil {
		return Saida{}, err
	}
	campos := authctx.Atual(ctx).Campos // PERM-17
	ordem, err := ordemSQL(d, sort, ver, campos)
	if err != nil {
		return Saida{}, err
	}
	cols, err := resolverColunas(d, nil, ver, campos)
	if err != nil {
		return Saida{}, err
	}
	out, err := d.Run(ctx, tx, Consulta{F: f, Colunas: cols, OrdemSQL: ordem, Desc: desc, Limite: limite, VerCustos: ver, Lojas: lojas, LojasFiltrar: filtrar})
	if err != nil {
		return out, err
	}
	protegerLinhas(campos, out.Linhas)
	semValorDeCompra(campos, d.Info.Colunas, &out)
	if !ver {
		cartoes := make([]RelatorioCartao, 0, len(out.Cartoes))
		for _, ct := range out.Cartoes {
			if !ct.Custo {
				cartoes = append(cartoes, ct)
			}
		}
		out.Cartoes = cartoes
		for _, l := range out.Linhas {
			for _, c := range d.Info.Colunas {
				if c.Custo {
					delete(l, c.ID)
				}
			}
		}
	}
	return out, nil
}

// CondicoesVendas devolve o WHERE das vendas do relatório de vendas (alias p = pedidos, s = situacoes_pedido, ligado por
// p.situacao_venda_id) para o período, o vendedor e as lojas informados, e os argumentos posicionais.
func CondicoesVendas(ctx context.Context, tx pgx.Tx, filtros map[string]string, lojas []uuid.UUID, filtrar bool) (string, []any, error) {
	b := &db.Condicoes{}
	if err := filtrosVenda(ctx, tx, Consulta{F: filtros, Lojas: lojas, LojasFiltrar: filtrar}, b); err != nil {
		return "", nil, err
	}
	return strings.Join(b.Onde, " AND "), b.Args, nil
}

// PermissaoVendas confere as permissões do relatório de vendas (as mesmas que RodarEmTx exige) e diz se a pessoa vê custos.
// O painel lê os totais de vendas do resumo por dia (D-10) e usa isto para manter o mesmo controle de acesso.
func (s *Service) PermissaoVendas(ctx context.Context) (verCustos bool, err error) {
	d, err := s.achar("vendas")
	if err != nil {
		return false, err
	}
	if err := exigir(ctx, d); err != nil {
		return false, err
	}
	return perms.PodeVerCustos(ctx), nil
}
