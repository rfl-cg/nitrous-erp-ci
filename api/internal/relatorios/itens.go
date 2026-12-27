package relatorios

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/itens"
	"nitrous/api/internal/platform/db"
)

func itensCadastro(servico bool) *Def {
	id, titulo := "produtos", "Produtos"
	if servico {
		id, titulo = "servicos", "Serviços"
	}
	d := &Def{Perms: []string{"relatorios.cadastros.ver", "itens." + id + ".ver"}, AceitaLoja: true, Dinamicas: precosCadastroColunas, Extras: []string{"produto"}}
	d.ColunaProduto, d.ChaveProduto = "nome", "id"
	if servico {
		d.Extras = []string{"servico"}
	}
	d.Info = RelatorioInfo{ID: id, Grupo: GrupoCadastros, Titulo: titulo, Descricao: "Cadastro, estoque e preços nas lojas permitidas.", OrdemPadrao: "nome", AbreGerado: true, Filtros: filtrosEstoque(false)}
	d.Info.Filtros = append(d.Info.Filtros, RelatorioFiltro{ID: "marca", Rotulo: "Marca", Tipo: TipoTexto}, RelatorioFiltro{ID: "modelo", Rotulo: "Modelo", Tipo: TipoTexto})
	d.Info.Colunas = colunasDe([]colunaDef{{"codigo", "Cód. interno", TipoTexto, "codigo", true, false}, {"nome", "Nome", TipoTexto, "nome", true, false}, {"custo", "Valor de custo", TipoDinheiro, "custo", true, true}, {"ncm", "NCM", TipoTexto, "ncm", true, false}, {"cest", "CEST", TipoTexto, "cest", true, false}, {"cfops", "CFOPs", TipoTexto, "", true, false}, {"grupo", "Grupo", TipoTexto, "grupo", true, false}, {"estoque", "Estoque", TipoNumero, "estoque", true, false}, {"barras", "Cód. barra", TipoTexto, "barras", false, false}, {"unidade", "Saída und", TipoTexto, "unidade", false, false}, {"fornecedor", "Fornecedor", TipoTexto, "fornecedor", false, false}, {"marca", "Marca", TipoTexto, "marca", false, false}, {"modelo", "Modelo", TipoTexto, "modelo", false, false}})
	d.Run = func(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
		from, args, err := itensBase(ctx, tx, c)
		if err != nil {
			return Saida{}, err
		}
		if servico {
			args[0] = string(itens.Servico)
		}
		for _, k := range []string{"marca", "modelo"} {
			if v := c.F[k]; v != "" {
				ca := db.NovasCondicoes().ComArgs(args...)
				from += fmt.Sprintf(" AND i.campos_extras->>'%s' ILIKE %s", k, ca.Param(db.Contem(v)))
				args = ca.Args
			}
		}
		cb := db.NovasCondicoes().ComArgs(args...)
		c.filtrarExtra(cb, "i")
		for _, cond := range cb.Onde {
			from += " AND " + cond
		}
		args = cb.Args
		var precos strings.Builder
		tabelas, err := tabelasPreco(ctx, tx)
		if err != nil {
			return Saida{}, err
		}
		for _, t := range tabelas {
			fmt.Fprintf(&precos, `,(SELECT app_casas(valor,2) FROM item_precos WHERE item_id=i.id AND tabela_id='%s') "%s"`, t.id, colunaPreco(t.id))
		}
		base := `WITH r AS (SELECT i.id,i.codigo,i.nome,i.custo+i.despesas_acessorias+i.outras_despesas custo,i.ncm,i.cest,
 (SELECT string_agg(DISTINCT nullif(concat_ws(', ',nullif(x->>'cfop_interno',''),nullif(x->>'cfop_interestadual','')),''), ', ') FROM jsonb_array_elements(` + itens.RegrasFiscaisEfetivasSQL("i") + `) x) || ` + itens.RegrasFiscaisOrigemSQL("i") + ` cfops,
 (SELECT nome FROM grupos_produtos WHERE id=i.grupo_id) grupo,app_casas(e.atual,3) estoque,i.codigo_barras barras,
 (SELECT sigla FROM unidades WHERE id=i.unidade_id) unidade,
 (SELECT string_agg(p.nome, ', ' ORDER BY p.nome) FROM item_fornecedores f JOIN pessoas p ON p.id=f.fornecedor_id WHERE f.item_id=i.id) fornecedor,
 i.campos_extras->>'marca' marca,i.campos_extras->>'modelo' modelo` + precos.String() + c.colunasExtras("i") + from + `) `
		return cadastroLinhas(ctx, tx, c, base, args)
	}
	return d
}

// precosCadastroColunas usa as mesmas tabelas do estoque, opcionais no cadastro.
func precosCadastroColunas(ctx context.Context, tx pgx.Tx) ([]RelatorioColuna, error) {
	cols, err := tabelasPrecoColunas(ctx, tx)
	for i := range cols {
		cols[i].Padrao = false
	}
	return cols, err
}
