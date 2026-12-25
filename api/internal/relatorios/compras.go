package relatorios

import (
	"context"
	"fmt"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"nitrous/api/internal/estoque"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
	"slices"
	"strings"
)

func relatorioCompras() *Def {
	return &Def{Perms: []string{"relatorios.estoque.ver", "estoque.compras.ver"}, AceitaLoja: true, PeriodoMes: true, Run: rodarCompras, Info: RelatorioInfo{ID: "compras", Grupo: GrupoEstoque, Titulo: "Compras", Descricao: "Compras do período com fornecedor, situação e valores.", OrdemPadrao: "numero", OrdemDesc: true, AbreGerado: true,
		Filtros: filtrosDe([]filtroDef{{"de", "Período de", TipoData, nil}, {"ate", "Período até", TipoData, nil}, {"tipo", "Tipo", TipoEscolha, []RelatorioOpcao{{"produto", "Produtos"}, {"servico", "Serviços"}}}, {"fornecedor_id", "Fornecedor", TipoTexto, nil}, {"vendedor_id", "Funcionário", TipoPessoa, nil}, {"situacao_id", "Situação", TipoTexto, nil}, {"transportadora_id", "Transportadora", TipoTexto, nil}, {"centro_custo_id", "Centro de custo", TipoTexto, nil}}),
		Colunas: valoresDeCompra(colunasDe([]colunaDef{{"numero", "Código", TipoNumero, "numero", true, false}, {"fornecedor", "Fornecedor", TipoTexto, "fornecedor", true, false}, {"data", "Data de emissão", TipoData, "data", true, false}, {"situacao", "Situação", TipoSelo, "situacao", true, false}, {"valor", "Valor total", TipoDinheiro, "valor", true, false}, {"loja", "Loja", TipoTexto, "loja", false, false}, {"nfe", "NFe", TipoTexto, "nfe_n", false, false}, {"centro_custo", "Centro de custo", TipoTexto, "centro_custo", false, false}, {"frete", "Valor frete", TipoDinheiro, "frete", false, false}}), "valor", "frete")}}
}

// valoresDeCompra marca as colunas que mostram dinheiro de compra (custo-58).
func valoresDeCompra(cols []RelatorioColuna, ids ...string) []RelatorioColuna {
	for i := range cols {
		cols[i].ValorCompra = slices.Contains(ids, cols[i].ID)
	}
	return cols
}

func rodarCompras(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	var out Saida
	b, err := filtrosCompra(ctx, tx, c)
	if err != nil {
		return out, err
	}
	base := ` WITH v AS (SELECT c.id,c.numero,p.nome fornecedor,c.data_emissao::text data,s.nome situacao,c.total valor,l.nome loja,coalesce(c.nfe_numero,'') nfe,coalesce(nullif(regexp_replace(c.nfe_numero,'\D','','g'),'')::numeric,0) nfe_n,coalesce(cc.nome,'') centro_custo,c.frete FROM compras c JOIN pessoas p ON p.id=c.fornecedor_id JOIN situacoes_compra s ON s.id=c.situacao_id JOIN lojas l ON l.id=c.loja_id LEFT JOIN centros_custo cc ON cc.id=c.centro_custo_id WHERE ` + strings.Join(b.Onde, " AND ") + `) `
	var total, frete string
	if err := tx.QueryRow(ctx, base+`SELECT count(*)::int,coalesce(sum(valor),0)::text,coalesce(sum(frete),0)::text FROM v`, b.Args...).Scan(&out.Total, &total, &frete); err != nil {
		return out, err
	}
	if c.Exportar && out.Total > c.Limite {
		return out, nil
	}
	out.Cartoes = []RelatorioCartao{{Rotulo: "Compras", Valor: fmt.Sprint(out.Total), Tipo: "numero", Detalhe: "No período"}, {Rotulo: "Valor total", Valor: total, Tipo: "dinheiro", ValorCompra: true}, {Rotulo: "Fretes", Valor: frete, Tipo: "dinheiro", ValorCompra: true}}
	dir := c.Direcao()
	// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC e janela por inteiros
	out.Linhas, err = jsonLinhas(ctx, tx, base+fmt.Sprintf("SELECT row_to_json(v) FROM v ORDER BY %s %s,id%s", c.OrdemSQL, dir, c.SQLJanela()), b.Args)
	return out, err
}

func filtrosCompra(ctx context.Context, tx pgx.Tx, c Consulta) (*db.Condicoes, error) {
	b := &db.Condicoes{}
	b.Raw("c.deleted_at IS NULL")
	// YT-10: conferência cega: compras que ainda esperam mercadoria ficam fora para quem não é da gerência nem do Financeiro
	if cond := estoque.ExcluirComprasCegasSQL(ctx, "financeiro.pagar.ver", "financeiro.relatorios.ver", "relatorios.financeiro.ver"); cond != "" {
		b.Raw(cond)
	}
	if c.LojasFiltrar {
		b.Add("c.loja_id = ANY(?::uuid[])", c.Lojas)
	}
	for _, f := range []struct{ id, col string }{{"fornecedor_id", "c.fornecedor_id"}, {"situacao_id", "c.situacao_id"}, {"transportadora_id", "c.transportadora_id"}, {"centro_custo_id", "c.centro_custo_id"}} {
		if v := c.F[f.id]; v != "" {
			id, err := uuid.Parse(v)
			if err != nil {
				return nil, apperr.InvalidMsg("Identificador inválido.")
			}
			if f.id == "situacao_id" {
				var ok bool
				if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM situacoes_compra WHERE id=$1)", id).Scan(&ok); err != nil {
					return nil, err
				}
				if !ok {
					return nil, apperr.InvalidMsg("Situação não encontrada.")
				}
			} else if err = confere(ctx, tx, id, f.id); err != nil {
				return nil, err
			}
			b.Add(f.col+"=?", v)
		}
	}
	if v := c.F["vendedor_id"]; v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return nil, apperr.InvalidMsg("Identificador inválido.")
		}
		if err = confere(ctx, tx, id, "vendedor_id"); err != nil {
			return nil, err
		}
		b.Add("c.created_by IN (SELECT user_id FROM funcionarios WHERE id=?)", id)
	}
	for _, f := range []struct{ id, expr string }{{"de", "c.data_emissao>=?::date"}, {"ate", "c.data_emissao<=?::date"}, {"tipo", "c.tipo=?"}} {
		if v := c.F[f.id]; v != "" {
			b.Add(f.expr, v)
		}
	}
	return b, nil
}
