package relatorios

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/endereco"
	"nitrous/api/internal/platform/perms"
)

func aniversariantes() *Def {
	d := &Def{Perms: []string{"relatorios.cadastros.ver", "cadastros.clientes.ver", "cadastros.funcionarios.ver"}, AceitaLoja: true, Run: rodarAniversariantes}
	d.Info = RelatorioInfo{ID: "aniversariantes", Grupo: GrupoCadastros, Titulo: "Aniversariantes", Descricao: "Pessoas físicas e funcionários por mês de nascimento.", OrdemPadrao: "nascimento"}
	meses := []RelatorioOpcao{}
	for i, n := range []string{"Janeiro", "Fevereiro", "Março", "Abril", "Maio", "Junho", "Julho", "Agosto", "Setembro", "Outubro", "Novembro", "Dezembro"} {
		meses = append(meses, RelatorioOpcao{Valor: fmt.Sprint(i + 1), Rotulo: n})
	}
	d.Info.Filtros = []RelatorioFiltro{{ID: "mes", Rotulo: "Mês", Tipo: TipoEscolha, Opcoes: meses}, {ID: "tipo", Rotulo: "Tipo", Tipo: TipoEscolha, Opcoes: []RelatorioOpcao{{"cliente", "Clientes"}, {"fornecedor", "Fornecedores"}, {"funcionario", "Funcionários"}}}, {ID: "cidade", Rotulo: "Cidade", Tipo: TipoTexto}, {ID: "uf", Rotulo: "Estado", Tipo: TipoTexto}, {ID: "situacao", Rotulo: "Situação", Tipo: TipoEscolha, Opcoes: situacoesCadastro}}
	for _, id := range strings.Fields("tipo nome cpf nascimento telefone celular email situacao cep endereco bairro cidade uf observacoes cadastrado_em") {
		for _, col := range clientes().Info.Colunas {
			if col.ID != id {
				continue
			}
			col.Ordem = col.ID
			switch id {
			case "nascimento":
				col.Ordem = "(dia,nome)"
			case "cadastrado_em":
				col.Ordem = "cadastro_ord"
			}
			col.Padrao = contemCadastro("tipo nome cpf nascimento telefone celular email", id)
			d.Info.Colunas = append(d.Info.Colunas, col)
		}
	}

	return d
}
func rodarAniversariantes(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	if c.F["mes"] == "" {
		return Saida{}, apperr.Invalid(map[string]string{"mes": "Selecione o mês."})
	}
	if c.F["tipo"] == "fornecedor" {
		if err := perms.Require(ctx, "cadastros.fornecedores.ver"); err != nil {
			return Saida{}, err
		}
	}
	b := &db.Condicoes{}
	b.Add("extract(month FROM nascimento_data)=?::int", c.F["mes"])
	for _, k := range []string{"cidade", "uf"} {
		if v := c.F[k]; v != "" {
			b.Add(k+" ILIKE ?", db.EscaparLike(v))
		}
	}
	if v := c.F["tipo"]; v != "" {
		b.Add("papel=?", v)
	} else {
		b.Raw("papel IN ('cliente','funcionario')")
	}
	if c.F["situacao"] == "ativo" {
		b.Raw("ativo")
	}
	if c.F["situacao"] == "inativo" {
		b.Raw("NOT ativo")
	}
	lojas := ""
	if c.LojasFiltrar {
		lojas = " AND EXISTS(SELECT 1 FROM funcionario_lojas fl WHERE fl.funcionario_id=f.id AND fl.loja_id=ANY(" + b.Param(c.Lojas) + "::uuid[]))"
	}
	// PERM-05: os clientes do relatório são os da carteira da pessoa (fornecedor e funcionário não têm escopo por vendedor).
	escopoCli := ""
	if pred, err := acesso.Escopo(ctx, tx, acesso.DomClientes, acesso.OpVer); err != nil {
		return Saida{}, err
	} else if sql := pred.SQL("p", b.Param); sql != "" {
		escopoCli = " AND (p.papel <> 'cliente' OR " + sql + ")"
	}
	base := `WITH pessoas_aniversario AS (
 SELECT p.id,p.papel,p.nome,p.documento cpf,p.data_nascimento nascimento_data,p.telefone,p.celular,p.email,p.ativo,e.cep,concat_ws(', ',e.logradouro,e.numero) endereco,e.bairro,e.cidade,e.uf,p.observacoes,p.created_at
 FROM pessoas p ` + endereco.Lateral("e", "p.id", endereco.CEP, endereco.Logradouro, endereco.Numero, endereco.Bairro, endereco.Cidade, endereco.UF) + ` WHERE p.deleted_at IS NULL AND p.tipo_pessoa='PF' AND p.papel IN ('cliente','fornecedor')` + escopoCli + `
 UNION ALL SELECT f.id,'funcionario',f.nome,f.cpf,f.data_nascimento,f.telefone,f.celular1,f.email,f.ativo,f.cep,concat_ws(', ',f.logradouro,f.numero),f.bairro,f.cidade,f.uf,f.observacoes,f.created_at FROM funcionarios f WHERE f.deleted_at IS NULL` + lojas + `),
 r AS(SELECT id,CASE papel WHEN 'cliente' THEN 'Cliente' WHEN 'fornecedor' THEN 'Fornecedor' ELSE 'Funcionário' END tipo,nome,cpf,to_char(nascimento_data,'DD/MM/YYYY') nascimento,extract(day FROM nascimento_data) dia,telefone,celular,email,CASE WHEN ativo THEN 'Ativo' ELSE 'Inativo' END situacao,cep,endereco,bairro,cidade,uf,observacoes,to_char(created_at AT TIME ZONE 'America/Sao_Paulo','DD/MM/YYYY') cadastrado_em,created_at cadastro_ord FROM pessoas_aniversario WHERE ` + strings.Join(b.Onde, " AND ") + `) `
	return cadastroLinhas(ctx, tx, c, base, b.Args)
}
