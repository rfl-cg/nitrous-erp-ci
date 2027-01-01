package relatorios

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
)

// cadastroPessoa compartilha a consulta e restringe o catálogo às colunas da referência.
func cadastroPessoa(id, titulo, papel string) *Def {
	d := clientes()
	d.Info.ID, d.Info.Titulo = id, titulo
	d.Info.Descricao = "Cadastro com contato, documentos, situação e período de inclusão."
	d.Perms = []string{"relatorios.cadastros.ver", "cadastros." + id + ".ver"}
	d.Extras = []string{papel}
	filtros := "tipo nome telefone email situacao de ate"
	colunas := "tipo nome_razao documento telefone_celular email nome razao_social cnpj cpf telefone celular situacao cadastrado_em"
	if papel == "fornecedor" {
		filtros += " cidade uf bairro"
		colunas += " ie im rg nascimento cep bairro endereco complemento cidade uf"
	}
	fs := []RelatorioFiltro{}
	for _, f := range d.Info.Filtros {
		if contemCadastro(filtros, f.ID) {
			fs = append(fs, f)
		}
	}
	d.Info.Filtros = fs
	cs := []RelatorioColuna{}
	for _, c := range d.Info.Colunas {
		if contemCadastro(colunas, c.ID) {
			c.Padrao = contemCadastro("tipo nome_razao documento telefone_celular email", c.ID)
			cs = append(cs, c)
		}
	}
	d.Info.Colunas = cs
	d.Run = func(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
		s, err := rodarPessoas(ctx, tx, c, papel)
		for _, l := range s.Linhas {
			if l["tipo"] == "PF" {
				l["tipo"] = "Pessoa física"
			} else {
				l["tipo"] = "Pessoa jurídica"
			}
		}
		return s, err
	}
	return d
}
func contemCadastro(lista, id string) bool {
	for _, s := range strings.Fields(lista) {
		if s == id {
			return true
		}
	}
	return false
}

func funcionariosRelatorio() *Def {
	d := &Def{Perms: []string{"relatorios.cadastros.ver", "cadastros.funcionarios.ver"}, AceitaLoja: true, Run: rodarFuncionarios, Extras: []string{"funcionario"}}
	d.Info = RelatorioInfo{ID: "funcionarios", Grupo: GrupoCadastros, Titulo: "Funcionários", Descricao: "Contato, comissão e período de cadastro dos funcionários nas lojas permitidas.", OrdemPadrao: "nome", AbreGerado: true}
	for _, id := range strings.Fields("nome telefone email cidade uf bairro de ate") {
		tipo := TipoTexto
		if id == "de" || id == "ate" {
			tipo = TipoData
		}
		f := RelatorioFiltro{ID: id, Rotulo: map[string]string{"nome": "Nome", "telefone": "Telefone/Celular", "email": "E-mail", "cidade": "Cidade", "uf": "Estado", "bairro": "Bairro", "de": "Cadastrado de", "ate": "Cadastrado até", "situacao": "Situação"}[id], Tipo: tipo}
		if id == "situacao" {
			f.Tipo = TipoEscolha
			f.Opcoes = situacoesCadastro
		}
		d.Info.Filtros = append(d.Info.Filtros, f)
	}
	for _, id := range strings.Fields("nome email telefone_celular cpf nascimento comissao telefone celular celular2 rg sexo situacao endereco cep complemento cidade uf bairro cadastrado_em") {
		titulo := map[string]string{"nome": "Nome", "email": "E-mail", "telefone_celular": "Telefone/Celular", "cpf": "CPF", "nascimento": "Nascimento", "comissao": "Comissão", "telefone": "Telefone", "celular": "Celular", "celular2": "Celular 2", "rg": "RG", "sexo": "Sexo", "situacao": "Situação", "endereco": "Endereço", "cep": "CEP", "complemento": "Complemento", "cidade": "Cidade", "uf": "Estado", "bairro": "Bairro", "cadastrado_em": "Cadastrado em"}[id]
		tipo := TipoTexto
		if id == "nascimento" || id == "cadastrado_em" {
			tipo = TipoData
		}
		if id == "comissao" {
			tipo = TipoNumero
		}
		// Datas ordenam pelo valor real, não pelo texto DD/MM/AAAA.
		ordem := map[string]string{"nascimento": "nascimento_ord", "cadastrado_em": "cadastrado_ord"}[id]
		if ordem == "" {
			ordem = id
		}
		d.Info.Colunas = append(d.Info.Colunas, RelatorioColuna{ID: id, Titulo: titulo, Tipo: tipo, Padrao: contemCadastro("nome email telefone_celular cpf nascimento comissao", id), Ordem: ordem})
	}
	return d
}

func rodarFuncionarios(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	b := &db.Condicoes{}
	b.Raw("f.deleted_at IS NULL")
	if c.LojasFiltrar {
		b.Add("EXISTS(SELECT 1 FROM funcionario_lojas fl WHERE fl.funcionario_id=f.id AND fl.loja_id=ANY(?::uuid[]))", c.Lojas)
	}
	for _, id := range []string{"nome", "email", "cidade", "bairro"} {
		if v := c.F[id]; v != "" {
			b.Add("f."+id+" ILIKE ?", db.Contem(v))
		}
	}
	if v := c.F["uf"]; v != "" {
		b.Add("f.uf=?", strings.ToUpper(v))
	}
	if v := br.Digits(c.F["telefone"]); b.Digitado(c.F["telefone"], v) {
		b.Add(`(regexp_replace(coalesce(f.telefone,''),'\D','','g') LIKE ? OR regexp_replace(coalesce(f.celular1,''),'\D','','g') LIKE ? OR regexp_replace(coalesce(f.celular2,''),'\D','','g') LIKE ?)`, db.Contem(v))
	}
	if c.F["situacao"] == "ativo" {
		b.Raw("f.ativo")
	}
	if c.F["situacao"] == "inativo" {
		b.Raw("NOT f.ativo")
	}
	b.AddPeriodoDia("f.created_at", c.F["de"], c.F["ate"])
	c.filtrarExtra(b, "f")
	base := `WITH r AS (SELECT f.id,f.nome,coalesce(f.email,'') email,concat_ws(' / ',nullif(f.telefone,''),nullif(f.celular1,'')) telefone_celular,
 coalesce(f.cpf,'') cpf,to_char(f.data_nascimento,'DD/MM/YYYY') nascimento,coalesce(f.comissao_pct,0) comissao,
 f.telefone,f.celular1 celular,f.celular2,f.rg,f.sexo,CASE WHEN f.ativo THEN 'Ativo' ELSE 'Inativo' END situacao,
 concat_ws(', ',f.logradouro,f.numero) endereco,f.cep,f.complemento,f.cidade,f.uf,f.bairro,to_char(f.created_at AT TIME ZONE 'America/Sao_Paulo','DD/MM/YYYY') cadastrado_em,f.data_nascimento nascimento_ord,f.created_at cadastrado_ord` + c.colunasExtras("f") + `
 FROM funcionarios f WHERE ` + strings.Join(b.Onde, " AND ") + `) `
	return cadastroLinhas(ctx, tx, c, base, b.Args)
}

// cadastroLinhas aplica paginação e teto da exportação às consultas de cadastros.
func cadastroLinhas(ctx context.Context, tx pgx.Tx, c Consulta, base string, args []any) (Saida, error) {
	var s Saida
	if err := tx.QueryRow(ctx, base+"SELECT count(*) FROM r", args...).Scan(&s.Total); err != nil {
		return s, err
	}
	if c.Exportar && s.Total > c.Limite {
		return s, nil
	}
	var err error
	// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC e janela por inteiros
	s.Linhas, err = jsonLinhas(ctx, tx, base+fmt.Sprintf("SELECT row_to_json(r) FROM r ORDER BY %s %s NULLS LAST,id%s", c.OrdemSQL, c.Direcao(), c.SQLJanela()), args)
	for _, l := range s.Linhas {
		if v, ok := l["cpf"]; ok {
			l["cpf"] = br.FormatDoc(v)
		}
		if v, ok := l["cep"]; ok {
			l["cep"] = formatarCEP(v)
		}
	}
	return s, err
}
