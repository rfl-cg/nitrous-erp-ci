package relatorios

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/endereco"
	"nitrous/api/internal/platform/perms"
)

// Relatório de clientes (prints 495–498): uma linha por cliente, colunas à escolha, ordem alfabética.
// A pessoa é da empresa, não da loja: o filtro de loja não se aplica (decisão do plano, §1.1).

var situacoesCadastro = []RelatorioOpcao{{"ativo", "Ativos"}, {"inativo", "Inativos"}}
var situacoesFinanceiras = []RelatorioOpcao{{"novo", "Novo"}, {"em_dia", "Em dia"}, {"a_vencer", "A vencer"}, {"atrasado", "Atrasado"}}

func clientes() *Def {
	return &Def{
		Perms: []string{"relatorios.cadastros.ver", "cadastros.clientes.ver"},
		Info: RelatorioInfo{
			ID: "clientes", Grupo: GrupoCadastros, Titulo: "Clientes",
			Descricao:   "Filtro por tipo, situação, nome, telefone, e-mail, cidade, vendedor e período de cadastro.",
			OrdemPadrao: "nome_razao", AbreGerado: true,
			Filtros: []RelatorioFiltro{
				{ID: "tipo", Rotulo: "Tipo", Tipo: TipoEscolha, Opcoes: []RelatorioOpcao{{"PF", "Pessoa física"}, {"PJ", "Pessoa jurídica"}}},
				{ID: "nome", Rotulo: "Nome", Tipo: TipoTexto},
				{ID: "telefone", Rotulo: "Telefone/Celular", Tipo: TipoTexto},
				{ID: "email", Rotulo: "E-mail", Tipo: TipoTexto},
				{ID: "cidade", Rotulo: "Cidade", Tipo: TipoTexto},
				{ID: "uf", Rotulo: "Estado", Tipo: TipoTexto},
				{ID: "bairro", Rotulo: "Bairro", Tipo: TipoTexto},
				{ID: "situacao", Rotulo: "Situação", Tipo: TipoEscolha, Opcoes: situacoesCadastro},
				{ID: "situacao_financeira", Rotulo: "Situação financeira", Tipo: TipoEscolha, Opcoes: situacoesFinanceiras},
				{ID: "vendedor_id", Rotulo: "Vendedor/Responsável", Tipo: TipoPessoa},
				{ID: "de", Rotulo: "Cadastrado de", Tipo: TipoData},
				{ID: "ate", Rotulo: "Cadastrado até", Tipo: TipoData},
			},
			Colunas: []RelatorioColuna{
				{ID: "tipo", Titulo: "Tipo", Tipo: TipoTexto, Padrao: true, Ordem: "p.tipo_pessoa"},
				{ID: "nome_razao", Titulo: "Nome/Razão social", Tipo: TipoTexto, Padrao: true, Ordem: "coalesce(nullif(p.razao_social,''), p.nome)"},
				{ID: "documento", Titulo: "Documento", Tipo: TipoTexto, Padrao: true, Ordem: "p.documento"},
				{ID: "telefone_celular", Titulo: "Telefone/Celular", Tipo: TipoTexto, Padrao: true},
				{ID: "email", Titulo: "E-mail", Tipo: TipoTexto, Padrao: true, Ordem: "p.email"},
				{ID: "nome", Titulo: "Nome/Nome fantasia", Tipo: TipoTexto, Padrao: true, Ordem: "p.nome"},
				{ID: "razao_social", Titulo: "Razão social/Nome social", Tipo: TipoTexto, Padrao: true, Ordem: "p.razao_social"},
				{ID: "cnpj", Titulo: "CNPJ", Tipo: TipoTexto, Padrao: true},
				{ID: "cpf", Titulo: "CPF", Tipo: TipoTexto},
				{ID: "telefone", Titulo: "Telefone", Tipo: TipoTexto, Padrao: true},
				{ID: "celular", Titulo: "Celular", Tipo: TipoTexto, Padrao: true},
				{ID: "fax", Titulo: "FAX", Tipo: TipoTexto},
				{ID: "cep", Titulo: "CEP", Tipo: TipoTexto, Padrao: true},
				{ID: "endereco", Titulo: "Endereço", Tipo: TipoTexto, Padrao: true},
				{ID: "bairro", Titulo: "Bairro", Tipo: TipoTexto, Padrao: true, Ordem: "e.bairro"},
				{ID: "complemento", Titulo: "Complemento", Tipo: TipoTexto, Padrao: true},
				{ID: "cidade", Titulo: "Cidade", Tipo: TipoTexto, Padrao: true, Ordem: "e.cidade"},
				{ID: "uf", Titulo: "Estado", Tipo: TipoTexto, Ordem: "e.uf"},
				{ID: "vendedor", Titulo: "Vendedor/Responsável", Tipo: TipoTexto, Padrao: true, Ordem: "v.nome"},
				{ID: "ie", Titulo: "I.E.", Tipo: TipoTexto},
				{ID: "im", Titulo: "I.M.", Tipo: TipoTexto},
				{ID: "rg", Titulo: "RG", Tipo: TipoTexto},
				{ID: "nascimento", Titulo: "Nascimento", Tipo: TipoData, Ordem: "p.data_nascimento"},
				{ID: "situacao", Titulo: "Situação", Tipo: TipoTexto, Ordem: "p.ativo"},
				{ID: "situacao_financeira", Titulo: "Situação financeira", Tipo: TipoTexto},
				{ID: "observacoes", Titulo: "Observações", Tipo: TipoTexto},
				{ID: "cadastrado_em", Titulo: "Cadastrado em", Tipo: TipoData, Ordem: "p.created_at"},
			},
		},
		Run: rodarClientes,
	}
}

func rodarClientes(ctx context.Context, tx pgx.Tx, c Consulta) (Saida, error) {
	return rodarPessoas(ctx, tx, c, "cliente")
}

func rodarPessoas(ctx context.Context, tx pgx.Tx, c Consulta, papel string) (Saida, error) {
	b := &db.Condicoes{}
	lojas, restrito, err := perms.Restrito(ctx, tx)
	if err != nil {
		return Saida{}, err
	}
	situacaoSQL := cadastros.SituacaoFinanceiraSQL
	precisaSituacao := c.F["situacao_financeira"] != ""
	for _, col := range c.Colunas {
		precisaSituacao = precisaSituacao || col.ID == "situacao_financeira"
	}
	if restrito && precisaSituacao {
		// Mantém o parâmetro tipado também no count, quando só a coluna o usa.
		pl := b.Param(lojas)
		b.Raw(pl + "::uuid[] IS NOT NULL")
		situacaoSQL = cadastros.SituacaoFinanceiraComLojasSQL("l.loja_id = ANY(" + pl + ")")
	}
	b.Add("p.papel = ?", papel)
	b.Raw("p.deleted_at IS NULL")
	if v := c.F["tipo"]; v != "" {
		b.Add("p.tipo_pessoa = ?", v)
	}
	if v := c.F["nome"]; v != "" {
		b.Add("(p.nome ILIKE ? OR p.razao_social ILIKE ?)", db.Contem(v))
	}
	if d := br.Digits(c.F["telefone"]); d != "" {
		b.Add(`(regexp_replace(coalesce(p.telefone,''),'\D','','g') LIKE ? OR regexp_replace(coalesce(p.celular,''),'\D','','g') LIKE ?)`, db.Contem(d))
	}
	if v := c.F["email"]; v != "" {
		b.Add("p.email ILIKE ?", db.Contem(v))
	}
	if v := c.F["cidade"]; v != "" {
		b.Add("e.cidade ILIKE ?", db.EscaparLike(v)+"%")
	}
	if v := c.F["uf"]; v != "" {
		b.Add("e.uf = ?", strings.ToUpper(v))
	}
	if v := c.F["bairro"]; v != "" {
		b.Add("e.bairro ILIKE ?", db.Contem(v))
	}
	switch c.F["situacao"] {
	case "ativo":
		b.Raw("p.ativo")
	case "inativo":
		b.Raw("NOT p.ativo")
	}
	if v := c.F["situacao_financeira"]; v != "" {
		b.Add(situacaoSQL+" = ?", v)
	}
	if v := c.F["vendedor_id"]; v != "" {
		id, err := idFiltro("vendedor_id", v)
		if err != nil {
			return Saida{}, err
		}
		if err := confere(ctx, tx, id, "vendedor_id"); err != nil {
			return Saida{}, err
		}
		b.Add("p.vendedor_id = ?", id)
	}
	b.AddPeriodoDia("p.created_at", c.F["de"], c.F["ate"])
	if err := aplicarEscopo(ctx, tx, b, acesso.DomClientes, "p"); err != nil { // PERM-05: o relatório herda o escopo da carteira
		return Saida{}, err
	}
	from := ` FROM pessoas p
		` + endereco.Lateral("e", "p.id", endereco.CEP, endereco.Logradouro, endereco.Numero, endereco.Complemento, endereco.Bairro, endereco.Cidade, endereco.UF) + `
		LEFT JOIN funcionarios v ON v.id = p.vendedor_id
		WHERE ` + strings.Join(b.Onde, " AND ")

	var s Saida
	if err := tx.QueryRow(ctx, "SELECT count(*)"+from, b.Args...).Scan(&s.Total); err != nil {
		return s, err
	}
	if c.Exportar && s.Total > c.Limite {
		return s, nil // acima do teto a exportação é recusada: nem busca as linhas
	}
	// A situação financeira só é calculada quando a coluna foi escolhida.
	sitFin := "''"
	for _, col := range c.Colunas {
		if col.ID == "situacao_financeira" {
			sitFin = situacaoSQL
		}
	}
	dir := c.Direcao()
	q := `SELECT p.tipo_pessoa, p.nome, coalesce(p.razao_social,''), coalesce(p.documento,''), coalesce(p.telefone,''), coalesce(p.celular,''), coalesce(p.fax,''), coalesce(p.email,''),
			coalesce(e.cep,''), coalesce(e.logradouro,''), coalesce(e.numero,''), coalesce(e.complemento,''), coalesce(e.bairro,''), coalesce(e.cidade,''), coalesce(e.uf,''),
			coalesce(v.nome,''), coalesce(p.ie,''), coalesce(p.im,''), coalesce(p.rg,''), coalesce(to_char(p.data_nascimento, 'DD/MM/YYYY'),''), p.ativo, ` + sitFin + `,
			coalesce(p.observacoes,''), to_char(p.created_at AT TIME ZONE 'America/Sao_Paulo', 'DD/MM/YYYY')` + from +
		fmt.Sprintf(" ORDER BY %s %s NULLS LAST, p.codigo%s", c.OrdemSQL, dir, c.SQLJanela())
	// x:ok sql: c.OrdemSQL é a coluna declarada no Def do relatório (relatorios.ordemSQL recusa outra), direção só ASC/DESC e janela por inteiros
	rows, err := tx.Query(ctx, q, b.Args...)
	if err != nil {
		return s, err
	}
	defer rows.Close()
	rotuloFin := map[string]string{"novo": "Novo", "em_dia": "Em dia", "a_vencer": "A vencer", "atrasado": "Atrasado"}
	s.Linhas = []map[string]string{}
	for rows.Next() {
		var tipo, nome, razao, doc, tel, cel, fax, email, cep, logr, num, compl, bairro, cidade, uf, vend, ie, im, rg, nasc, sitFinal, obs, criado string
		var ativo bool
		if err := rows.Scan(&tipo, &nome, &razao, &doc, &tel, &cel, &fax, &email, &cep, &logr, &num, &compl, &bairro, &cidade, &uf, &vend, &ie, &im, &rg, &nasc, &ativo, &sitFinal, &obs, &criado); err != nil {
			return s, err
		}
		docFmt := br.FormatDoc(doc)
		l := map[string]string{
			"tipo": tipo, "nome_razao": nome, "documento": docFmt, "telefone_celular": telefoneCelular(tel, cel), "email": email,
			"nome": nome, "razao_social": razao, "telefone": tel, "celular": cel, "fax": fax, "cep": formatarCEP(cep),
			"endereco": ruaENumero(logr, num), "bairro": bairro, "complemento": compl, "cidade": cidade, "uf": uf, "vendedor": vend,
			"ie": ie, "im": im, "rg": rg, "nascimento": nasc, "situacao": map[bool]string{true: "Ativo", false: "Inativo"}[ativo],
			"situacao_financeira": rotuloFin[sitFinal], "observacoes": obs, "cadastrado_em": criado,
		}
		if razao != "" {
			l["nome_razao"] = razao
		}
		if tipo == "PJ" {
			l["cnpj"] = docFmt
		} else if tipo == "PF" {
			l["cpf"] = docFmt
		}
		s.Linhas = append(s.Linhas, l)
	}
	return s, rows.Err()
}

// telefoneCelular mostra o telefone e, se faltar, o celular; com os dois, "a / b" (print 505).
func telefoneCelular(tel, cel string) string {
	switch {
	case tel != "" && cel != "":
		return tel + " / " + cel
	case tel != "":
		return tel
	default:
		return cel
	}
}

// ruaENumero junta logradouro e número («Rua A, 10»); o nome livra `endereco` para o pacote platform/endereco (DUP-178).
func ruaENumero(logradouro, numero string) string {
	if logradouro == "" {
		return ""
	}
	if numero == "" {
		return logradouro
	}
	return logradouro + ", " + numero
}

func formatarCEP(cep string) string {
	d := br.Digits(cep)
	if len(d) != 8 {
		return cep
	}
	return d[:5] + "-" + d[5:]
}

// idFiltro lê o id de um filtro: texto que não é id é 422 no campo (ROB-74), nunca pânico nem o id zero.
// validarFiltros já recusa isso na borda; aqui o service deixa de depender dela.
func idFiltro(campo, v string) (uuid.UUID, error) {
	id, err := uuid.Parse(v)
	if err != nil {
		return uuid.Nil, apperr.Invalid(map[string]string{campo: "Id inválido."})
	}
	return id, nil
}

// confereTexto é o idFiltro seguido do confere, para o filtro que chega como texto.
func confereTexto(ctx context.Context, tx pgx.Tx, v, campo string) error {
	id, err := idFiltro(campo, v)
	if err != nil {
		return err
	}
	return confere(ctx, tx, id, campo)
}

// consultasFiltro é a lista fixa de SQL de existência de cada filtro de registro (só leitura).
var consultasFiltro = map[string]string{
	"usuario_id":              "SELECT 1 FROM users WHERE id=$1",
	"vendedor_id":             "SELECT 1 FROM funcionarios WHERE id=$1 AND deleted_at IS NULL",
	"cliente_id":              "SELECT 1 FROM pessoas WHERE id=$1 AND papel='cliente' AND deleted_at IS NULL",
	"transportadora_id":       "SELECT 1 FROM pessoas WHERE id=$1 AND papel='transportadora' AND deleted_at IS NULL",
	"situacao_id":             "SELECT 1 FROM situacoes_pedido WHERE id=$1",
	"canal_id":                "SELECT 1 FROM canais_venda WHERE id=$1",
	"motivo_perda_id":         "SELECT 1 FROM motivos_perda WHERE id=$1",
	"motivo_perda_estoque_id": "SELECT 1 FROM motivos_perda_estoque WHERE id=$1",
	"centro_custo_id":         "SELECT 1 FROM centros_custo WHERE id=$1",
	"forma_id":                "SELECT 1 FROM formas_pagamento WHERE id=$1",
	"grupo_id":                "SELECT 1 FROM grupos_produtos WHERE id=$1",
	"plano_conta_id":          "SELECT 1 FROM plano_contas WHERE id=$1",
	"conta_bancaria_id":       "SELECT 1 FROM contas_bancarias WHERE id=$1",
	"tag_id":                  "SELECT 1 FROM item_tags WHERE id=$1",
	"fornecedor_id":           "SELECT 1 FROM pessoas WHERE id=$1 AND papel='fornecedor' AND deleted_at IS NULL",
	"item_id":                 "SELECT 1 FROM itens WHERE id=$1 AND tipo='produto' AND deleted_at IS NULL",
	"servico_id":              "SELECT 1 FROM itens WHERE id=$1 AND tipo='servico' AND deleted_at IS NULL",
}

// confere valida os ids de filtros sob RLS. O SQL vem de uma lista fixa; o chamador diz qual filtro está conferindo.
func confere(ctx context.Context, tx pgx.Tx, id uuid.UUID, campo string) error {
	consulta, ok := consultasFiltro[campo]
	if !ok {
		return apperr.InvalidMsg("Filtro de registro desconhecido.")
	}
	var existe bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS("+consulta+")", id).Scan(&existe); err != nil {
		return err
	}
	if !existe {
		return apperr.Invalid(map[string]string{campo: "Algum registro selecionado não existe ou foi excluído."})
	}
	return nil
}
