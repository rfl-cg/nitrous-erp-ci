package db_test

import (
	"context"
	"fmt"
	_ "nitrous/api/internal/equipes"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	// os módulos registram as entidades próprias (db.RegistrarEntidade) ao carregar
	_ "nitrous/api/internal/cadastros"
	_ "nitrous/api/internal/concorrentes"
	_ "nitrous/api/internal/contabilidade"
	_ "nitrous/api/internal/estoque"
	_ "nitrous/api/internal/financeiro"
	_ "nitrous/api/internal/fiscal/notas"
	_ "nitrous/api/internal/fiscal/notasservico"
	_ "nitrous/api/internal/itens"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/db/dbtest"
	_ "nitrous/api/internal/rotas"
	_ "nitrous/api/internal/vendas"
	"nitrous/api/migrations"
)

// consultasDeAntes são as consultas das 8 cópias de `confere` (e de promoções) antes do DUP-67, copiadas como estavam.
// O catálogo precisa montar exatamente a mesma (só o espaço de `id=ANY($1)` de campanhas_roi foi normalizado).
var consultasDeAntes = map[db.Entidade]string{
	db.Servicos:                     "SELECT count(DISTINCT id) FROM itens WHERE id = ANY($1) AND tipo='servico' AND deleted_at IS NULL",
	db.ProdutosComVariacoes:         "SELECT count(DISTINCT id) FROM itens WHERE id = ANY($1) AND tipo='produto' AND deleted_at IS NULL",
	db.TagsItens:                    "SELECT count(DISTINCT id) FROM item_tags WHERE id = ANY($1)",
	db.SituacoesPedido:              "SELECT count(DISTINCT id) FROM situacoes_pedido WHERE id = ANY($1)",
	db.UsuariosComInativos:          "SELECT count(DISTINCT id) FROM users WHERE id = ANY($1)",
	db.PessoasComExcluidas:          "SELECT count(DISTINCT id) FROM pessoas WHERE id = ANY($1)",
	"equipes":                       `SELECT count(DISTINCT id) FROM equipes WHERE id = ANY($1)`,
	"campos_oportunidade":           `SELECT count(DISTINCT id) FROM campos_extras WHERE id = ANY($1) AND entidade = 'oportunidade'`,
	db.Lojas:                        `SELECT count(DISTINCT id) FROM lojas WHERE id = ANY($1)`,
	db.Clientes:                     `SELECT count(DISTINCT id) FROM pessoas WHERE id = ANY($1) AND papel = 'cliente' AND deleted_at IS NULL`,
	db.Fornecedores:                 `SELECT count(DISTINCT id) FROM pessoas WHERE id = ANY($1) AND papel = 'fornecedor' AND deleted_at IS NULL`,
	db.Transportadoras:              `SELECT count(DISTINCT id) FROM pessoas WHERE id = ANY($1) AND papel = 'transportadora' AND deleted_at IS NULL`,
	db.Pessoas:                      `SELECT count(DISTINCT id) FROM pessoas WHERE id = ANY($1) AND deleted_at IS NULL`,
	db.Funcionarios:                 `SELECT count(DISTINCT id) FROM funcionarios WHERE id = ANY($1) AND deleted_at IS NULL`,
	db.Usuarios:                     `SELECT count(DISTINCT id) FROM users WHERE id = ANY($1) AND ativo`,
	db.Itens:                        `SELECT count(DISTINCT id) FROM itens WHERE id = ANY($1) AND deleted_at IS NULL AND NOT possui_variacoes`,
	db.ItensProduto:                 `SELECT count(DISTINCT id) FROM itens WHERE id = ANY($1) AND deleted_at IS NULL AND tipo = 'produto' AND NOT possui_variacoes`,
	db.Unidades:                     `SELECT count(DISTINCT id) FROM unidades WHERE id = ANY($1)`,
	db.GruposProdutos:               `SELECT count(DISTINCT id) FROM grupos_produtos WHERE id = ANY($1)`,
	db.TabelasPreco:                 `SELECT count(DISTINCT id) FROM tabelas_preco WHERE id = ANY($1)`,
	db.CentrosCusto:                 `SELECT count(DISTINCT id) FROM centros_custo WHERE id = ANY($1)`,
	db.FormasPagamento:              `SELECT count(DISTINCT id) FROM formas_pagamento WHERE id = ANY($1)`,
	db.ContasBancarias:              `SELECT count(DISTINCT id) FROM contas_bancarias WHERE id = ANY($1)`,
	db.PlanoContas:                  `SELECT count(DISTINCT id) FROM plano_contas WHERE id = ANY($1)`,
	db.GruposAcesso:                 `SELECT count(DISTINCT id) FROM grupos_acesso WHERE id = ANY($1)`,
	db.Pedidos:                      `SELECT count(DISTINCT id) FROM pedidos WHERE id = ANY($1) AND deleted_at IS NULL`,
	"estoque.situacoes_compra":      `SELECT count(DISTINCT id) FROM situacoes_compra WHERE id = ANY($1)`,
	"estoque.motivos_perda_estoque": `SELECT count(DISTINCT id) FROM motivos_perda_estoque WHERE id = ANY($1)`,
	"financeiro.pessoas":            `SELECT count(DISTINCT id) FROM pessoas WHERE id = ANY($1) AND papel IN ('cliente','fornecedor','transportadora') AND deleted_at IS NULL`,
	"financeiro.planos":             `SELECT count(DISTINCT id) FROM plano_contas WHERE id = ANY($1) AND nivel = 3 AND ativo`,
	"financeiro.contas_mae":         `SELECT count(DISTINCT id) FROM plano_contas WHERE id = ANY($1) AND nivel = 2`,
	"financeiro.situacoes":          `SELECT count(DISTINCT id) FROM situacoes_financeiro WHERE id = ANY($1)`,
	"financeiro.categorias":         `SELECT count(DISTINCT id) FROM categorias_dre WHERE id = ANY($1)`,
	"vendas.canais":                 `SELECT count(DISTINCT id) FROM canais_venda WHERE id = ANY($1)`,
	"vendas.campanhas_roi":          `SELECT count(DISTINCT id) FROM roi_campanhas WHERE id = ANY($1) AND ativo`,
	"vendas.motivos_perda":          `SELECT count(DISTINCT id) FROM motivos_perda WHERE id = ANY($1)`,
	"itens.itens_com_pai":           `SELECT count(DISTINCT id) FROM itens WHERE id = ANY($1) AND deleted_at IS NULL`,
	"notas.grupos":                  `SELECT count(DISTINCT id) FROM fiscal_grupos WHERE id = ANY($1)`,
	"notas.notas_fiscais":           `SELECT count(DISTINCT id) FROM notas_fiscais WHERE id = ANY($1) AND deleted_at IS NULL`,
	"notas.naturezas":               `SELECT count(DISTINCT id) FROM fiscal_naturezas WHERE id = ANY($1)`,
	"notasservico.atividades":       `SELECT count(DISTINCT id) FROM nfse_atividades WHERE id = ANY($1)`,
	"concorrentes.empresas":         `SELECT count(DISTINCT id) FROM monitor_empresas WHERE id = ANY($1)`,
}

// contagensDeAntes (DUP-67b) são as conferências `count(*) … id = ANY` que viraram o catálogo, copiadas como estavam. Com
// count(*) trocado por count(DISTINCT id) (o mesmo número: id é a chave, cada linha aparece uma vez) e as trocas de cada caso,
// a consulta precisa ser a do catálogo. Se repetidos passam ou não, é o chamador que decide (ExistemTodos × ContarIds).
var contagensDeAntes = []struct {
	onde   string
	e      db.Entidade
	antes  string
	trocas []string // pares velho, novo
}{
	{"contabilidade/contrib.go", db.PlanoContas, `SELECT count(*) FROM plano_contas WHERE id = ANY($1)`, nil},
	{"contabilidade/vinculo.go", db.Lojas, `SELECT count(*) FROM lojas WHERE id = ANY($1)`, nil},
	// os textos eram o uuid.Parse(...).String() de cada loja: comparar id::text com eles é comparar o uuid
	{"estoque/estoque.go", db.Lojas, `SELECT count(*) FROM lojas WHERE id::text = ANY($1)`, []string{"id::text", "id"}},
	{"painel/service.go", db.Lojas, `SELECT count(*) FROM lojas WHERE id = ANY($1)`, nil},
	// só a ordem do AND muda
	{"relatorios/agendados/service.go", db.Usuarios, `SELECT count(*) FROM users WHERE ativo AND id = ANY($1)`, []string{"ativo AND id = ANY($1)", "id = ANY($1) AND ativo"}},
	{"itens/tags.go", "itens.produtos_raiz", `SELECT count(*) FROM itens WHERE id = ANY($1) AND tipo='produto' AND pai_id IS NULL AND deleted_at IS NULL`, nil},
	// $2 era string(tipo), e o ajuste em massa só chega aqui com tipo = produto (os outros voltam antes); a ordem do AND muda
	{"itens/lista.go", "itens.produtos_raiz", `SELECT count(*) FROM itens WHERE id = ANY($1) AND pai_id IS NULL AND tipo = $2 AND deleted_at IS NULL`, []string{"pai_id IS NULL AND tipo = $2", "tipo='produto' AND pai_id IS NULL"}},
}

func TestCatalogoMontaAsConsultasDeAntes(t *testing.T) {
	esperadas := map[db.Entidade]string{}
	for e, q := range consultasDeAntes {
		esperadas[e] = q
	}
	for _, c := range contagensDeAntes {
		q := strings.Replace(c.antes, "SELECT count(*) FROM", "SELECT count(DISTINCT id) FROM", 1)
		q = strings.NewReplacer(c.trocas...).Replace(q)
		if outra, ok := esperadas[c.e]; ok && outra != q {
			t.Errorf("%s (%s):\n  antes    %s\n  catálogo %s", c.onde, c.e, q, outra)
		}
		esperadas[c.e] = q
	}
	registradas := db.EntidadesRegistradas()
	for _, e := range registradas {
		q, _ := db.ConsultaDe(e)
		if antes, ok := esperadas[e]; !ok {
			t.Errorf("%s: entidade nova sem a consulta esperada neste teste (e sem caso em TestConferirIdsPorEntidade)", e)
		} else if q != antes {
			t.Errorf("%s:\n  catálogo %s\n  antes    %s", e, q, antes)
		}
	}
	if len(registradas) != len(esperadas) {
		t.Errorf("catálogo com %d entidades, esperadas %d", len(registradas), len(esperadas))
	}
}

// valoresValidos são as colunas que o registro precisa ter para passar no filtro da entidade; foraDoFiltro, o que o tira dele
// (excluído, inativo, papel ou nível errado). Entidade sem filtro não tem caso «fora».
var (
	valoresValidos = map[db.Entidade]map[string]string{
		db.PessoasComExcluidas:  {"papel": "'cliente'", "deleted_at": "now()"},
		db.UsuariosComInativos:  {"ativo": "false"},
		db.SituacoesPedido:      {"etapa": "'venda'"},
		db.Servicos:             {"tipo": "'servico'"},
		db.ProdutosComVariacoes: {"possui_variacoes": "true"},
		"campos_oportunidade":   {"entidade": "'oportunidade'", "tipo": "'texto'"},
		db.Clientes:             {"papel": "'cliente'"},
		db.Fornecedores:         {"papel": "'fornecedor'"},
		db.Transportadoras:      {"papel": "'transportadora'"},
		db.Pessoas:              {"papel": "'cliente'"},
		db.Usuarios:             {"ativo": "true"},
		db.Itens:                {"possui_variacoes": "false"},
		db.ItensProduto:         {"tipo": "'produto'", "possui_variacoes": "false"},
		"financeiro.pessoas":    {"papel": "'fornecedor'"},
		"financeiro.planos":     {"nivel": "3", "ativo": "true"},
		"financeiro.contas_mae": {"nivel": "2"},
		"vendas.campanhas_roi":  {"ativo": "true"},
		"itens.produtos_raiz":   {"tipo": "'produto'", "possui_variacoes": "true"}, // o pai de variações também vale
	}
	foraDoFiltro = map[db.Entidade][]map[string]string{
		db.Servicos:             {{"tipo": "'produto'"}, {"deleted_at": "now()"}},
		db.ProdutosComVariacoes: {{"tipo": "'servico'", "possui_variacoes": "false"}, {"deleted_at": "now()"}},
		db.Clientes:             {{"deleted_at": "now()"}, {"papel": "'fornecedor'"}},
		db.Fornecedores:         {{"deleted_at": "now()"}, {"papel": "'cliente'"}},
		db.Transportadoras:      {{"deleted_at": "now()"}, {"papel": "'cliente'"}},
		db.Pessoas:              {{"deleted_at": "now()"}},
		db.Funcionarios:         {{"deleted_at": "now()"}},
		db.Usuarios:             {{"ativo": "false"}},
		db.Itens:                {{"deleted_at": "now()"}, {"possui_variacoes": "true"}},
		db.ItensProduto:         {{"deleted_at": "now()"}, {"tipo": "'servico'"}, {"possui_variacoes": "true"}},
		"campos_oportunidade":   {{"entidade": "'cliente'"}},
		db.Pedidos:              {{"deleted_at": "now()"}},
		"financeiro.pessoas":    {{"deleted_at": "now()"}},
		"financeiro.planos":     {{"ativo": "false"}, {"nivel": "2"}},
		"financeiro.contas_mae": {{"nivel": "3"}},
		"vendas.campanhas_roi":  {{"ativo": "false"}},
		"itens.itens_com_pai":   {{"deleted_at": "now()"}},
		"notas.notas_fiscais":   {{"deleted_at": "now()"}},
		"itens.produtos_raiz":   {{"deleted_at": "now()"}, {"tipo": "'servico'"}, {"pai_id": "gen_random_uuid()"}},
	}
)

// basePorTabela são os valores que as restrições CHECK da tabela exigem (o resto das colunas obrigatórias vem de valorQualquer).
var basePorTabela = map[string]map[string]string{
	"pessoas":          {"tipo_pessoa": "'PJ'"},
	"itens":            {"tipo": "'produto'"},
	"situacoes_compra": {"lancamento": "'nao'"},
	"categorias_dre":   {"tipo": "'despesa'"},
	"plano_contas":     {"movimentacao": "'pagamento'", "nivel": "3"},
	"notas_fiscais":    {"modelo": "55"},
	"pedidos":          {"etapa": "'orcamento'", "numero_orcamento": "(1 + floor(random() * 1000000000))::int"},
}

var reTabela = regexp.MustCompile(`FROM ([a-z_0-9]+) WHERE`)

// TestConferirIdsPorEntidade prova, para cada entidade do catálogo, com a RLS do papel da aplicação: o id da empresa passa (também
// repetido), o de outra empresa reprova, o excluído (ou fora do filtro) reprova e o inexistente reprova, com a mensagem dada.
func TestConferirIdsPorEntidade(t *testing.T) {
	ctx := context.Background()
	urls := dbtest.Ambiente()
	admin, appURL := urls.Admin, urls.App
	dbtest.Travar(t, admin)
	if err := db.Migrate(ctx, admin, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	d, err := db.Open(ctx, appURL, admin) // Sys = superusuário, só para preparar os dados
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)

	empresa, outra := uuid.New(), uuid.New()
	preparar(t, d, func(tx pgx.Tx) {
		inserir(t, tx, "tenants", uuid.Nil, empresa, nil)
		inserir(t, tx, "tenants", uuid.Nil, outra, nil)
	})
	ctxEmpresa := authctx.With(ctx, authctx.Principal{TenantID: empresa, UserID: uuid.New()})
	const msg = "mensagem do módulo"

	for _, e := range db.EntidadesRegistradas() {
		t.Run(string(e), func(t *testing.T) {
			q, _ := db.ConsultaDe(e)
			m := reTabela.FindStringSubmatch(q)
			if m == nil {
				t.Fatalf("tabela não encontrada em %s", q)
			}
			tabela := m[1]
			var meu, deOutra uuid.UUID
			var fora []uuid.UUID
			preparar(t, d, func(tx pgx.Tx) {
				meu = inserir(t, tx, tabela, empresa, uuid.New(), valoresValidos[e])
				deOutra = inserir(t, tx, tabela, outra, uuid.New(), valoresValidos[e])
				for _, extra := range foraDoFiltro[e] {
					v := map[string]string{}
					for k, x := range valoresValidos[e] {
						v[k] = x
					}
					for k, x := range extra {
						v[k] = x
					}
					fora = append(fora, inserir(t, tx, tabela, empresa, uuid.New(), v))
				}
			})
			casos := []struct {
				nome   string
				ids    []uuid.UUID
				passar bool
			}{
				{"da empresa", []uuid.UUID{meu}, true},
				{"repetido", []uuid.UUID{meu, meu, meu}, true},
				{"lista vazia", nil, true},
				{"de outra empresa (RLS)", []uuid.UUID{meu, deOutra}, false},
				{"inexistente", []uuid.UUID{meu, uuid.New()}, false},
			}
			for i, id := range fora {
				casos = append(casos, struct {
					nome   string
					ids    []uuid.UUID
					passar bool
				}{fmt.Sprintf("fora do filtro %v", foraDoFiltro[e][i]), []uuid.UUID{meu, id}, false})
			}
			for _, c := range casos {
				f := apperr.Fields{}
				err := d.Tx(ctxEmpresa, func(tx pgx.Tx) error {
					return db.ConferirIds(ctxEmpresa, tx, f, "campo", e, msg, c.ids...)
				})
				if err != nil {
					t.Fatalf("%s: %v", c.nome, err)
				}
				if c.passar && len(f) != 0 {
					t.Errorf("%s: reprovou %v", c.nome, f)
				}
				if !c.passar && f["campo"] != msg {
					t.Errorf("%s: campos %v, quer a mensagem %q", c.nome, f, msg)
				}
			}
		})
	}
}

// preparar roda fn como superusuário com as FKs e os gatilhos desligados (session_replication_role = replica): cada linha só
// precisa do que o filtro da entidade olha, sem montar a árvore de cadastros por trás.
func preparar(t *testing.T, d *db.DB, fn func(pgx.Tx)) {
	t.Helper()
	ctx := context.Background()
	err := pgx.BeginFunc(ctx, d.Sys, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL session_replication_role = replica"); err != nil {
			return err
		}
		fn(tx)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// inserir grava uma linha em tabela com id e tenant (uuid.Nil = a tabela não tem tenant_id), os valores dados e, nas demais
// colunas obrigatórias sem padrão, um valor qualquer do tipo (texto e número únicos, para não bater em índice único).
func inserir(t *testing.T, tx pgx.Tx, tabela string, tenant, id uuid.UUID, valores map[string]string) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	rows, err := tx.Query(ctx, `SELECT column_name, data_type, udt_name, coalesce(character_maximum_length, 0)
		FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = $1 AND is_nullable = 'NO' AND column_default IS NULL
		  AND is_generated = 'NEVER' AND is_identity = 'NO'`, tabela)
	if err != nil {
		t.Fatal(err)
	}
	cols := map[string]string{"id": "'" + id.String() + "'"}
	if tenant != uuid.Nil {
		cols["tenant_id"] = "'" + tenant.String() + "'"
	}
	for rows.Next() {
		var nome, tipo, udt string
		var tam int
		if err := rows.Scan(&nome, &tipo, &udt, &tam); err != nil {
			t.Fatal(err)
		}
		if _, dado := cols[nome]; dado {
			continue
		}
		cols[nome] = valorQualquer(t, tabela, nome, tipo, udt, tam)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for _, m := range []map[string]string{basePorTabela[tabela], valores} {
		for k, v := range m {
			cols[k] = v
		}
	}
	nomes := make([]string, 0, len(cols))
	for k := range cols {
		nomes = append(nomes, k)
	}
	sort.Strings(nomes)
	exprs := make([]string, len(nomes))
	for i, k := range nomes {
		exprs[i] = cols[k]
		nomes[i] = pgx.Identifier{k}.Sanitize()
	}
	sql := "INSERT INTO " + pgx.Identifier{tabela}.Sanitize() + " (" + strings.Join(nomes, ", ") + ") VALUES (" + strings.Join(exprs, ", ") + ")"
	if _, err := tx.Exec(ctx, sql); err != nil {
		t.Fatalf("%s: %v\n%s", tabela, err, sql)
	}
	return id
}

func valorQualquer(t *testing.T, tabela, coluna, tipo, udt string, tam int) string {
	t.Helper()
	texto := func() string {
		s := strings.ReplaceAll(uuid.NewString(), "-", "")
		if tam > 0 && tam < len(s) {
			s = s[:tam]
		}
		return "'" + s + "'"
	}
	switch tipo {
	case "uuid":
		return "gen_random_uuid()"
	case "text", "character varying", "character", "citext":
		return texto()
	case "smallint":
		return "(1 + floor(random() * 30000))::smallint"
	case "integer", "bigint":
		return "(1 + floor(random() * 1000000000))::int"
	case "numeric", "double precision", "real":
		return "1"
	case "boolean":
		return "false"
	case "date":
		return "current_date"
	case "timestamp with time zone", "timestamp without time zone":
		return "now()"
	case "time without time zone":
		return "'00:00'"
	case "interval":
		return "'0'"
	case "json", "jsonb":
		return "'{}'"
	case "bytea":
		return "''::bytea"
	case "ARRAY":
		return "'{}'"
	case "USER-DEFINED":
		return "(enum_range(NULL::" + pgx.Identifier{udt}.Sanitize() + "))[1]"
	}
	t.Fatalf("%s.%s: tipo %s sem valor de teste", tabela, coluna, tipo)
	return ""
}
