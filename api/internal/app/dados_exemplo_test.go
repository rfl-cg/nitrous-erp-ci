package app_test

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/dadosexemplo"
	"nitrous/api/internal/platform/br"
)

// DEMO-01: dados de exemplo em um clique. Carregar cria pelos services dos módulos (estoque, numeração, financeiro); remover apaga só
// o que tem a marca e ninguém mexeu; o que foi alterado fica; produto já usado em venda real é só inativado; uma empresa nunca
// enxerga nem apaga o exemplo de outra.

type contagemExemploT struct {
	Clientes, Fornecedores, Produtos, Vendas, Lancamentos int
}

type statusExemploT struct {
	Carregado bool             `json:"carregado"`
	Completo  bool             `json:"completo"`
	Registros contagemExemploT `json:"registros"`
	Catalogo  contagemExemploT `json:"catalogo"`
	EmTeste   bool             `json:"em_teste"`
}

type cargaExemploT struct {
	Criados contagemExemploT `json:"criados"`
	Ja      int              `json:"ja_existiam"`
	Status  statusExemploT   `json:"status"`
}

type remocaoExemploT struct {
	Removidos  contagemExemploT `json:"removidos"`
	Inativados contagemExemploT `json:"inativados"`
	Mantidos   contagemExemploT `json:"mantidos"`
	Impedidos  []string         `json:"impedidos"`
	Status     statusExemploT   `json:"status"`
}

func (c contagemExemploT) total() int {
	return c.Clientes + c.Fornecedores + c.Produtos + c.Vendas + c.Lancamentos
}

var completoExemplo = contagemExemploT{Clientes: 10, Fornecedores: 2, Produtos: 20, Vendas: 14, Lancamentos: 6}

func carregarExemplo(t *testing.T, c *client) cargaExemploT {
	t.Helper()
	r := c.do("POST", "/v1/dados-exemplo/carregar", nil)
	expect(t, r, 200)
	var out cargaExemploT
	r.JSON(&out)
	return out
}

func removerExemplo(t *testing.T, c *client) remocaoExemploT {
	t.Helper()
	r := c.do("POST", "/v1/dados-exemplo/remover", nil)
	expect(t, r, 200)
	var out remocaoExemploT
	r.JSON(&out)
	return out
}

// vivos conta, direto no banco (como superusuário), o que a empresa tem sem exclusão.
func vivosExemplo(t *testing.T, h *harness, tenant string) (clientes, fornecedores, produtos, vendas, manuais, deVenda, marcas int) {
	t.Helper()
	q := func(sql string) int { return contar(t, h, sql, tenant) }
	clientes = q(`SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND papel = 'cliente' AND deleted_at IS NULL`)
	fornecedores = q(`SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND papel = 'fornecedor' AND deleted_at IS NULL`)
	produtos = q(`SELECT count(*) FROM itens WHERE tenant_id = $1 AND tipo = 'produto' AND deleted_at IS NULL`)
	vendas = q(`SELECT count(*) FROM pedidos WHERE tenant_id = $1 AND etapa = 'venda' AND deleted_at IS NULL`)
	manuais = q(`SELECT count(*) FROM lancamentos WHERE tenant_id = $1 AND origem = 'manual' AND deleted_at IS NULL`)
	deVenda = q(`SELECT count(*) FROM lancamentos WHERE tenant_id = $1 AND origem = 'venda' AND deleted_at IS NULL`)
	marcas = q(`SELECT count(*) FROM dados_exemplo WHERE tenant_id = $1`)
	return
}

func idDaMarca(t *testing.T, h *harness, tenant, chave string) string {
	t.Helper()
	var id string
	if err := h.db.Sys.QueryRow(context.Background(),
		`SELECT coalesce(pessoa_id, item_id, pedido_id, lancamento_id)::text FROM dados_exemplo WHERE tenant_id = $1 AND chave = $2`, tenant, chave).Scan(&id); err != nil {
		t.Fatalf("marca %s: %v", chave, err)
	}
	return id
}

func TestDadosExemploCarregaSemDuplicarERemove(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Exemplo Carga")
	tenant := tenantDe(t, h, email).String()

	var st statusExemploT
	r := c.do("GET", "/v1/dados-exemplo", nil)
	expect(t, r, 200)
	r.JSON(&st)
	if st.Carregado || st.Registros.total() != 0 || st.Catalogo != completoExemplo {
		t.Fatalf("status inicial: %+v", st)
	}

	carga := carregarExemplo(t, c)
	if carga.Criados != completoExemplo || carga.Ja != 0 || !carga.Status.Completo || !carga.Status.Carregado {
		t.Fatalf("carga: %+v", carga)
	}
	cli, forn, prod, vend, manuais, deVenda, marcas := vivosExemplo(t, h, tenant)
	if cli != 10 || forn != 2 || prod != 20 || vend != 14 || manuais != 6 || marcas != 52 {
		t.Fatalf("depois da carga: clientes %d fornecedores %d produtos %d vendas %d contas avulsas %d marcas %d", cli, forn, prod, vend, manuais, marcas)
	}
	if deVenda < 14 { // cada venda lança a conta a receber pelo service de vendas
		t.Fatalf("as vendas deveriam lançar o financeiro: %d lançamentos de venda", deVenda)
	}
	// o estoque saiu pelo movimento: arroz (produto-01) começou em 120 e as vendas baixaram
	arroz := idDaMarca(t, h, tenant, "produto-01")
	var saldo string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT coalesce(sum(atual), 0)::text FROM item_lojas WHERE tenant_id = $1 AND item_id = $2`, tenant, arroz).Scan(&saldo); err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(saldo, "120") {
		t.Fatalf("as vendas de exemplo deveriam ter baixado o estoque: saldo %s", saldo)
	}
	// nada de dado real: todo e-mail de exemplo é do domínio de teste
	if n := contar(t, h, `SELECT count(*) FROM pessoas WHERE tenant_id = $1 AND email <> '' AND email NOT LIKE '%@nitrous.test' AND email NOT LIKE '%.nitrous.test'`, tenant); n != 0 {
		t.Fatalf("%d cadastros de exemplo com e-mail fora de @nitrous.test", n)
	}
	// nada sai para fora: a carga não publica evento do sistema (webhooks, sino e consumidores não ficam sabendo)
	if n := contar(t, h, `SELECT count(*) FROM eventos WHERE tenant_id = $1 AND tipo IN ('venda.criada', 'cliente.criado', 'fornecedor.criado', 'produto.criado', 'lancamento.criado')`, tenant); n != 0 {
		t.Fatalf("a carga publicou %d evento(s) do sistema", n)
	}
	// o checklist de implantação não conta o exemplo como «primeiros» produtos, clientes e venda
	imp := feitosImpl(implantacao(t, c))
	if imp["produtos"] || imp["clientes"] || imp["venda"] {
		t.Fatalf("o exemplo não deveria fechar os primeiros passos da implantação: %v", imp)
	}

	// carregar de novo não duplica
	de_novo := carregarExemplo(t, c)
	if de_novo.Criados.total() != 0 || de_novo.Ja != 52 {
		t.Fatalf("segunda carga: %+v", de_novo)
	}
	if cli2, forn2, prod2, vend2, manuais2, deVenda2, marcas2 := vivosExemplo(t, h, tenant); cli2 != cli || forn2 != forn || prod2 != prod || vend2 != vend || manuais2 != manuais || deVenda2 != deVenda || marcas2 != marcas {
		t.Fatalf("a segunda carga duplicou: %d %d %d %d %d %d %d", cli2, forn2, prod2, vend2, manuais2, deVenda2, marcas2)
	}

	// remover apaga tudo (nada foi alterado) e o estoque volta pelo mesmo caminho do estorno de venda
	rem := removerExemplo(t, c)
	if rem.Removidos != completoExemplo || rem.Inativados.total() != 0 || rem.Mantidos.total() != 0 || len(rem.Impedidos) != 0 || rem.Status.Carregado {
		t.Fatalf("remoção: %+v", rem)
	}
	if cli, forn, prod, vend, manuais, deVenda, marcas = vivosExemplo(t, h, tenant); cli+forn+prod+vend+manuais+deVenda+marcas != 0 {
		t.Fatalf("sobrou exemplo: %d %d %d %d %d %d %d", cli, forn, prod, vend, manuais, deVenda, marcas)
	}
	if n := contar(t, h, `SELECT count(*) FROM eventos WHERE tenant_id = $1 AND tipo IN ('venda.excluida', 'cliente.excluido', 'fornecedor.excluido', 'produto.excluido', 'lancamento.excluido')`, tenant); n != 0 {
		t.Fatalf("a remoção publicou %d evento(s) do sistema", n)
	}
	// e dá para carregar outra vez depois de remover
	if depois := carregarExemplo(t, c); depois.Criados != completoExemplo {
		t.Fatalf("carga depois de remover: %+v", depois)
	}
}

func TestDadosExemploRegistroEditadoFicaEProdutoVendidoSoInativa(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Exemplo Edicao")
	tenant := tenantDe(t, h, email).String()
	carregarExemplo(t, c)

	// 1) a pessoa mexe num cliente de exemplo: ele deixa de ser exemplo e fica
	editado := idDaMarca(t, h, tenant, "cliente-02")
	expect(t, c.do("POST", "/v1/clientes/acoes-em-massa", map[string]any{"ids": []string{editado}, "acao": "inativar"}), 200)

	// 2) a pessoa vende um produto de exemplo para um cliente dela: o produto já foi usado em algo real
	vendido := idDaMarca(t, h, tenant, "produto-05")
	r := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente Real", "email": "real@nitrous.test"})
	expect(t, r, 201)
	real := r.M()["id"].(string)
	r = c.do("POST", "/v1/vendas", map[string]any{"cliente_id": real, "data": br.Hoje(), "itens": []map[string]any{{"item_id": vendido, "quantidade": "2"}}})
	expect(t, r, 201)
	vendaReal := r.M()["id"].(string)

	rem := removerExemplo(t, c)
	if rem.Mantidos.Clientes != 1 || rem.Mantidos.total() != 1 {
		t.Fatalf("o cliente editado deveria ficar: %+v", rem)
	}
	if rem.Inativados.Produtos != 1 || rem.Inativados.total() != 1 || rem.Removidos.Produtos != 19 || rem.Removidos.Clientes != 9 || rem.Removidos.Vendas != 14 || rem.Removidos.Lancamentos != 6 || rem.Removidos.Fornecedores != 2 {
		t.Fatalf("remoção: %+v", rem)
	}
	if len(rem.Impedidos) != 0 || rem.Status.Carregado {
		t.Fatalf("impedidos ou marcas que sobraram: %+v", rem)
	}
	// o cliente editado segue vivo (inativo); nada dele foi apagado
	var ativo bool
	var apagado bool
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT ativo, deleted_at IS NOT NULL FROM pessoas WHERE id = $1`, editado).Scan(&ativo, &apagado); err != nil || ativo || apagado {
		t.Fatalf("cliente editado: ativo=%v apagado=%v err=%v", ativo, apagado, err)
	}
	// o produto vendido de verdade só foi inativado
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT ativo, deleted_at IS NOT NULL FROM itens WHERE id = $1`, vendido).Scan(&ativo, &apagado); err != nil || ativo || apagado {
		t.Fatalf("produto vendido: ativo=%v apagado=%v err=%v", ativo, apagado, err)
	}
	// a venda e o cliente reais não foram tocados
	if n := contar(t, h, `SELECT count(*) FROM pedidos WHERE id = $1 AND deleted_at IS NULL`, vendaReal); n != 1 {
		t.Fatal("a venda real foi apagada")
	}
	if n := contar(t, h, `SELECT count(*) FROM pessoas WHERE id = $1 AND deleted_at IS NULL AND ativo`, real); n != 1 {
		t.Fatal("o cliente real foi mexido")
	}
	if cli, forn, prod, vend, manuais, _, marcas := vivosExemplo(t, h, tenant); cli != 2 || forn != 0 || prod != 1 || vend != 1 || manuais != 0 || marcas != 0 {
		t.Fatalf("o que sobrou: clientes %d (editado + real) fornecedores %d produtos %d (o vendido) vendas %d (a real) contas %d marcas %d", cli, forn, prod, vend, manuais, marcas)
	}
}

func TestDadosExemploVendaEditadaFica(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Exemplo Venda Editada")
	tenant := tenantDe(t, h, email).String()
	carregarExemplo(t, c)
	// a pessoa altera uma venda de exemplo (aqui, uma observação interna): a venda passa a ser dela e os itens e o cliente dela contam como usados
	venda := idDaMarca(t, h, tenant, "venda-03")
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pedidos SET observacoes_internas = 'conferida pela equipe', updated_at = now() WHERE id = $1`, venda); err != nil {
		t.Fatal(err)
	}
	rem := removerExemplo(t, c)
	if rem.Mantidos.Vendas != 1 || rem.Removidos.Vendas != 13 {
		t.Fatalf("a venda editada deveria ficar: %+v", rem)
	}
	if n := contar(t, h, `SELECT count(*) FROM pedidos WHERE id = $1 AND deleted_at IS NULL`, venda); n != 1 {
		t.Fatal("a venda editada foi apagada")
	}
	// o cliente e os produtos dessa venda ficam, só inativos, porque a venda que sobrou os usa
	if rem.Inativados.Clientes != 1 || rem.Inativados.Produtos < 1 {
		t.Fatalf("cliente e produtos da venda editada deveriam só inativar: %+v", rem)
	}
}

// campo-54: a 1910 pôs colunas em `pedidos`. O exemplo carregado antes dela tem a impressão da linha sem essas colunas, e não pode
// passar a parecer alterado (ficaria para sempre, sem a marca de exemplo).
func TestDadosExemploCarregadoAntesDe1910SaiInteiro(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Exemplo Antigo")
	tenant := tenantDe(t, h, email).String()
	carregarExemplo(t, c)
	tag, err := h.db.Sys.Exec(context.Background(), `UPDATE dados_exemplo d SET impressao = md5((to_jsonb(x) - 'offline_id' - 'offline_conteudo')::text)
		FROM pedidos x WHERE x.id = d.pedido_id AND d.tenant_id = $1`, tenant)
	if err != nil || tag.RowsAffected() == 0 {
		t.Fatalf("impressão antiga: %v (%d)", err, tag.RowsAffected())
	}
	rem := removerExemplo(t, c)
	if rem.Removidos != completoExemplo || rem.Mantidos.total() != 0 || rem.Inativados.total() != 0 {
		t.Fatalf("remoção: %+v", rem)
	}
}

// O link público de um pedido carregado antes do LINK-01 é cifrado no primeiro uso, e a coluna token muda sozinha: abrir ou gerar o
// link de uma venda de exemplo não a torna «alterada».
func TestDadosExemploAbrirLinkNaoSeguraARemocao(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Exemplo Link")
	tenant := tenantDe(t, h, email).String()
	carregarExemplo(t, c)
	venda := idDaMarca(t, h, tenant, "venda-03")
	// como a carga antiga deixava: o token em texto na linha, e a impressão tirada com ele (a recarga só preenche a que falta)
	for _, sql := range []string{
		`UPDATE pedidos SET token = 'tokenantigodoexemplo000000000000000000001' WHERE id = $1`,
		`UPDATE dados_exemplo SET impressao = '' WHERE pedido_id = $1`,
	} {
		if _, err := h.db.Sys.Exec(context.Background(), sql, venda); err != nil {
			t.Fatal(err)
		}
	}
	carregarExemplo(t, c)

	expect(t, c.do("GET", "/v1/vendas/"+venda+"/link", nil), 200)
	if n := contar(t, h, `SELECT count(*) FROM pedidos WHERE tenant_id = $1 AND token LIKE 'tokenantigo%'`, tenant); n != 0 {
		t.Fatal("o primeiro uso deveria ter cifrado o token")
	}
	expect(t, c.do("POST", "/v1/vendas/"+venda+"/link", nil), 200)

	rem := removerExemplo(t, c)
	if rem.Removidos != completoExemplo || rem.Mantidos.total() != 0 || rem.Inativados.total() != 0 {
		t.Fatalf("remoção depois de abrir o link: %+v", rem)
	}
}

// As colunas que entram na impressão dos dados de exemplo: uma coluna nova muda a impressão de tudo o que já foi carregado.
var colunasNaImpressao = map[string]string{
	"pessoas":     "",
	"itens":       "",
	"pedidos":     "",
	"lancamentos": "",
}

func TestGuardaDadosExemploColunasDaImpressao(t *testing.T) {
	h := setup(t)
	tiradas := regexp.MustCompile(`- '([a-z_]+)'`)
	expressoes := dadosexemplo.Impressoes()
	if len(expressoes) != len(colunasNaImpressao) {
		t.Fatalf("tabelas com impressão: %d, na guarda: %d", len(expressoes), len(colunasNaImpressao))
	}
	for tabela, expr := range expressoes {
		fora := []string{}
		for _, m := range tiradas.FindAllStringSubmatch(expr, -1) {
			fora = append(fora, m[1])
		}
		var colunas string
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT coalesce(string_agg(column_name, ' ' ORDER BY column_name COLLATE "C"), '')
			FROM information_schema.columns WHERE table_schema = 'public' AND table_name = $1 AND column_name <> ALL($2)`, tabela, fora).Scan(&colunas); err != nil {
			t.Fatal(err)
		}
		if colunas != colunasNaImpressao[tabela] {
			t.Errorf("%s: as colunas da impressão dos dados de exemplo mudaram. Decida se a coluna nova entra (atualize colunasNaImpressao) ou "+
				"fica de fora (o banco mexe nela sozinho, ou é nova num exemplo já carregado: tire na expressão de dadosexemplo).\nagora: %s", tabela, colunas)
		}
	}
}

func TestIsolamentoDadosExemplo(t *testing.T) {
	h := setup(t)
	a, emailA := h.empresa("Exemplo Iso A")
	b, emailB := h.empresa("Exemplo Iso B")
	tA, tB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	carregarExemplo(t, a)

	// a empresa B não enxerga a marca da A nem grava com o tenant da A (o WITH CHECK da policy recusa)
	txEmpresa(t, h, tB, false, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM dados_exemplo`).Scan(&n); err != nil || n != 0 {
			t.Fatalf("a empresa B enxerga %d marca(s) da A (err %v)", n, err)
		}
		return nil
	})
	txEmpresa(t, h, tB, false, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO dados_exemplo (tenant_id, chave, entidade, pessoa_id) VALUES ($1, 'x', 'cliente', gen_random_uuid())`, tA) // sem depender de a B ter cadastro: a policy recusa antes da FK
		if err == nil {
			t.Fatal("a empresa B gravou marca com o tenant da A")
		}
		return nil
	})
	var st statusExemploT
	r := b.do("GET", "/v1/dados-exemplo", nil)
	expect(t, r, 200)
	r.JSON(&st)
	if st.Carregado || st.Registros.total() != 0 {
		t.Fatalf("a B vê o exemplo da A: %+v", st)
	}
	// remover na B não toca na A
	if rem := removerExemplo(t, b); rem.Removidos.total() != 0 || rem.Inativados.total() != 0 || rem.Mantidos.total() != 0 {
		t.Fatalf("a B removeu algo: %+v", rem)
	}
	cli, forn, prod, vend, manuais, _, marcas := vivosExemplo(t, h, tA.String())
	if cli != 10 || forn != 2 || prod != 20 || vend != 14 || manuais != 6 || marcas != 52 {
		t.Fatalf("o exemplo da A mudou: %d %d %d %d %d %d", cli, forn, prod, vend, manuais, marcas)
	}
}

// O agente consulta o status e pede a carga (que espera uma pessoa aprovar); remover não existe como ferramenta.
func TestDadosExemploMCP(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Exemplo MCP")
	tenant := tenantDe(t, h, email).String()
	ag, _ := novoAgente(t, h, c, "Agente")

	res := ag.chama("status_dados_exemplo", map[string]any{})
	if res.IsError || !strings.Contains(textoMCP(res), `"carregado":false`) {
		t.Fatalf("status_dados_exemplo: %+v %s", res, textoMCP(res))
	}
	pedido := pendenteDe(t, ag.chama("carregar_dados_exemplo", map[string]any{}))
	if cli, forn, prod, vend, manuais, _, marcas := vivosExemplo(t, h, tenant); cli+forn+prod+vend+manuais+marcas != 0 {
		t.Fatal("a carga do agente chegou antes da aprovação")
	}
	aprovarPedidoMCP(t, c, pedido)
	if cli, forn, prod, vend, manuais, _, marcas := vivosExemplo(t, h, tenant); cli != 10 || forn != 2 || prod != 20 || vend != 14 || manuais != 6 || marcas != 52 {
		t.Fatalf("depois da aprovação: %d %d %d %d %d %d", cli, forn, prod, vend, manuais, marcas)
	}
	tools, err := ag.s.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range tools.Tools {
		if strings.Contains(tl.Name, "dados_exemplo") && tl.Name != "status_dados_exemplo" && tl.Name != "carregar_dados_exemplo" {
			t.Fatalf("remover dados de exemplo não é ferramenta do agente: %s", tl.Name)
		}
	}
}
