package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/xuri/excelize/v2"

	"nitrous/api/internal/relatorios"
)

// R-01: base de Relatórios (catálogo por permissão, filtros, paginação, exportação, lojas, MCP) e o relatório de Clientes.

func clientePF(cpf, nome, cidade string) map[string]any {
	return map[string]any{
		"tipo_pessoa": "PF", "nome": nome, "documento": cpf, "celular": "(75) 99104-9960", "data_nascimento": "1990-05-17",
		"email":     strings.ToLower(strings.ReplaceAll(nome, " ", "")) + "@nitrous.test",
		"enderecos": []map[string]any{{"cep": "44001000", "logradouro": "Rua A", "numero": "10", "bairro": "Centro", "cidade": cidade, "uf": "BA"}},
	}
}

type relResp struct {
	Pagamentos []map[string]any `json:"pagamentos"`
	Cartoes    []map[string]any `json:"cartoes"`
	Impostos   []map[string]any `json:"impostos"`
	Blocos     []struct {
		Titulo  string `json:"titulo"`
		Colunas []struct {
			ID string `json:"id"`
		} `json:"colunas"`
		Linhas [][]string `json:"linhas"`
	} `json:"blocos"`
	Total   int `json:"total"`
	Page    int `json:"page"`
	PerPage int `json:"per_page"`
}

func (r relResp) linhas() [][]string {
	if len(r.Blocos) == 0 {
		return nil
	}
	return r.Blocos[0].Linhas
}

func (r relResp) coluna(i int) []string {
	var out []string
	for _, l := range r.linhas() {
		out = append(out, l[i])
	}
	return out
}

func gerarRel(t *testing.T, c *client, path string) relResp {
	t.Helper()
	r := c.do("GET", path, nil)
	expect(t, r, 200)
	var out relResp
	r.JSON(&out)
	return out
}

func idsCatalogo(t *testing.T, c *client) []string {
	t.Helper()
	r := c.do("GET", "/v1/relatorios", nil)
	expect(t, r, 200)
	var cat []map[string]any
	r.JSON(&cat)
	out := []string{}
	for _, x := range cat {
		out = append(out, x["id"].(string))
	}
	return out
}

func TestRelatoriosCatalogoPorPermissao(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("Rel Catalogo")
	expect(t, h.anon().do("GET", "/v1/relatorios", nil), 401)
	if ids := idsCatalogo(t, admin); len(ids) != 63 || ids[0] != "clientes" { // R-01 a R-12 (32), os logs da R-13, as perdas de estoque (OE-09), a Sobra por pedido (LX-02), a integridade do estoque, NF-e e NFC-e da R-11 Clientes inativos (N-03), a Carteira em risco (LX-04) e os dois relatórios de custo (custo-que-subiu e custo-defasado, LX-14) e o Aging a receber e a pagar (LX-14b), Idade do estoque e Estoque parado (EST-07), Crédito dos clientes (CRED-03) e Orçado x realizado (FIN-08) e, do lote 38, o RFM e o Quem deve comprar (LX-03), as 3 análises de despesas (LX-14e), o Comparar lojas (LX-14g), o Giro do estoque (LX-14c), os 4 relatórios do CRM (funil, ganhos e perdas, pipeline e previsão), a Satisfação e as Projeções (LX-14f), e as Visitas sem venda e a Produtividade de campo (CRM-G09)
		t.Fatalf("catálogo do administrador: %v", ids)
	}
	casos := []struct {
		grupo string
		perms []string
		quer  bool
		ids   []string
	}{
		{"So Clientes", []string{"cadastros.clientes.ver"}, false, nil},
		{"So Relatorio", []string{"relatorios.cadastros.ver"}, false, nil}, // sem o dado de origem
		{"Os Dois", []string{"relatorios.cadastros.ver", "cadastros.clientes.ver"}, true, []string{"clientes"}},
		{"Curinga", []string{"relatorios.*", "cadastros.*"}, true, []string{"clientes", "fornecedores", "transportadoras", "funcionarios", "aniversariantes", "logs", "custo-que-subiu", "custo-defasado"}}, // os dois de custo (LX-14) pedem só relatorios.estoque.ver e relatorios.custos.ver, que o curinga relatorios.* cobre (relatorios_custos_compras_test.go prova isso)
	}
	for _, tc := range casos {
		u := usuarioComLojas(t, h, admin, tc.grupo, tc.perms, []string{lojaAtual(admin)})
		ids := idsCatalogo(t, u)
		if strings.Join(ids, ",") != strings.Join(tc.ids, ",") {
			t.Errorf("%s: catálogo %v", tc.grupo, ids)
		}
		r := u.do("GET", "/v1/relatorios/clientes", nil)
		if tc.quer {
			expect(t, r, 200)
		} else {
			expect(t, r, 403)
			expect(t, u.do("GET", "/v1/relatorios/clientes/exportar", nil), 403)
		}
	}
	expect(t, admin.do("GET", "/v1/relatorios/nao-existe", nil), 404)
	expect(t, admin.do("GET", "/v1/relatorios/nao-existe/exportar", nil), 404)
}

func TestRelatorioClientes(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Rel Clientes")
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	vend := me["funcionario_id"].(string)

	pf := clientePF("52998224725", "Ana Souza", "Feira de Santana")
	pf["vendedor_id"] = vend
	expect(t, c.do("POST", "/v1/clientes", pf), 201)
	expect(t, c.do("POST", "/v1/clientes", clientePF("11144477735", "Bruno Lima", "Salvador")), 201)
	r := c.do("POST", "/v1/clientes", clientePJ("42407426000104", "Casa Azul"))
	expect(t, r, 201)
	inativo := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/clientes", clientePJ("11222333000181", "Dona Rosa")), 201)
	expect(t, c.do("POST", "/v1/clientes/acoes-em-massa", map[string]any{"ids": []string{inativo}, "acao": "inativar"}), 200)
	expect(t, c.do("POST", "/v1/fornecedores", clientePJ("33000167000101", "Fornecedor Que Nao Entra")), 201)

	// catálogo: filtros e colunas da referência, loja não se aplica
	var cat []relatorios.RelatorioInfo
	rc := c.do("GET", "/v1/relatorios", nil)
	rc.JSON(&cat)
	if strings.Contains(string(rc.Body), "null") {
		t.Errorf("o catálogo tem lista null: %s", rc.Body)
	}
	info := cat[0]
	filtros := map[string]bool{}
	for _, f := range info.Filtros {
		filtros[f.ID] = true
	}
	for _, f := range []string{"tipo", "nome", "telefone", "email", "cidade", "uf", "bairro", "situacao", "vendedor_id", "de", "ate"} {
		if !filtros[f] {
			t.Errorf("falta o filtro %s", f)
		}
	}
	if filtros["loja_id"] {
		t.Error("clientes não são de uma loja: o filtro de loja não se aplica")
	}
	colunas := map[string]bool{}
	for _, col := range info.Colunas {
		colunas[col.ID] = true
	}
	for _, id := range []string{"tipo", "nome_razao", "documento", "telefone_celular", "email", "nome", "razao_social", "cnpj", "cpf", "telefone", "celular", "cep", "endereco", "bairro", "complemento", "cidade", "uf", "vendedor", "ie", "im", "rg", "nascimento", "situacao", "fax", "observacoes", "cadastrado_em"} {
		if !colunas[id] {
			t.Errorf("falta a coluna %s", id)
		}
	}

	// padrão: só clientes, em ordem alfabética (fornecedor fora)
	ger := gerarRel(t, c, "/v1/relatorios/clientes")
	if ger.Total != 4 || len(ger.linhas()) != 4 {
		t.Fatalf("total %d linhas %d", ger.Total, len(ger.linhas()))
	}
	ids := []string{}
	for _, col := range ger.Blocos[0].Colunas {
		ids = append(ids, col.ID)
	}
	if strings.Join(ids, ",") != "tipo,nome_razao,documento,telefone_celular,email,nome,razao_social,cnpj,telefone,celular,cep,endereco,bairro,complemento,cidade,vendedor" {
		t.Errorf("colunas padrão: %v", ids)
	}
	if n := ger.coluna(1); strings.Join(n, "|") != "Ana Souza|Bruno Lima|Casa Azul LTDA|Dona Rosa LTDA" {
		t.Errorf("ordem: %v", n)
	}
	if d := ger.coluna(2)[0]; d != "529.982.247-25" {
		t.Errorf("documento: %q", d)
	}
	if v := ger.coluna(15)[0]; v == "" {
		t.Errorf("vendedor da Ana vazio")
	}

	// filtros
	conta := func(q string) int { return gerarRel(t, c, "/v1/relatorios/clientes?"+q).Total }
	for q, want := range map[string]int{
		"tipo=PF": 2, "tipo=PJ": 2, "nome=souza": 1, "nome=azul": 1, "telefone=99104": 2, "telefone=3221": 2, "email=anasouza": 1,
		"cidade=feira": 3, "uf=BA": 4, "uf=sp": 0, "bairro=centro": 4, "situacao=ativo": 3, "situacao=inativo": 1,
		"situacao_financeira=novo": 4, "situacao_financeira=atrasado": 0, "vendedor_id=" + vend: 1,
		"de=2000-01-01": 4, "ate=2000-01-01": 0, "nome=%25": 0, "nome=_": 0,
	} {
		if got := conta(q); got != want {
			t.Errorf("filtro %s: %d, queria %d", q, got, want)
		}
	}

	// colunas escolhidas e opcionais
	g := gerarRel(t, c, "/v1/relatorios/clientes?colunas=nome,cpf,cnpj,nascimento,situacao,cep,endereco,cadastrado_em,telefone_celular&sort=nome")
	if strings.Join(g.coluna(0), "|") != "Ana Souza|Bruno Lima|Casa Azul|Dona Rosa" {
		t.Errorf("nome: %v", g.coluna(0))
	}
	if g.coluna(1)[0] != "529.982.247-25" || g.coluna(1)[2] != "" || g.coluna(2)[2] != "42.407.426/0001-04" {
		t.Errorf("cpf/cnpj: %v %v", g.coluna(1), g.coluna(2))
	}
	if g.coluna(3)[0] != "17/05/1990" || g.coluna(4)[2] != "Inativo" || g.coluna(5)[0] != "44001-000" || g.coluna(6)[0] != "Rua A, 10" {
		t.Errorf("opcionais: %v %v %v %v", g.coluna(3), g.coluna(4), g.coluna(5), g.coluna(6))
	}
	if d := g.coluna(7)[0]; len(d) != 10 || d[2] != '/' {
		t.Errorf("cadastrado em: %q", d)
	}
	if tc := g.coluna(8); tc[0] != "(75) 99104-9960" || tc[2] != "(75) 3221-6181 / (75) 99999-0000" && tc[2] != "(75) 3221-6181" {
		t.Errorf("telefone/celular: %v", tc)
	}
	sf := gerarRel(t, c, "/v1/relatorios/clientes?colunas=nome,situacao_financeira")
	if sf.coluna(1)[0] != "Novo" {
		t.Errorf("situação financeira: %v", sf.coluna(1))
	}

	// ordenação e paginação (padrão das listas)
	g = gerarRel(t, c, "/v1/relatorios/clientes?colunas=nome&sort=nome&order=desc&per_page=3&page=1")
	if g.Total != 4 || g.Page != 1 || g.PerPage != 3 || strings.Join(g.coluna(0), "|") != "Dona Rosa|Casa Azul|Bruno Lima" {
		t.Errorf("pág 1 desc: %+v %v", g, g.coluna(0))
	}
	g = gerarRel(t, c, "/v1/relatorios/clientes?colunas=nome&sort=nome&order=desc&per_page=3&page=2")
	if strings.Join(g.coluna(0), "|") != "Ana Souza" {
		t.Errorf("pág 2: %v", g.coluna(0))
	}
	if g := gerarRel(t, c, "/v1/relatorios/clientes?cidade=nao-tem"); g.Total != 0 || len(g.linhas()) != 0 || g.Blocos[0].Linhas == nil {
		t.Errorf("sem resultado deve dar lista vazia: %+v", g)
	}

	// 422: filtro não aceito, valor inválido, coluna e ordenação desconhecidas
	for _, q := range []string{"loja_id=" + vend, "ativo=true", "tipo=XX", "de=01/01/2026", "de=2026-02-01&ate=2026-01-01", "vendedor_id=abc",
		"colunas=nome,nao_existe", "sort=nao_existe", "sort=telefone_celular", "per_page=501"} {
		r := c.do("GET", "/v1/relatorios/clientes?"+q, nil)
		if r.Status != 422 {
			t.Errorf("%s: esperava 422, veio %d %s", q, r.Status, r.Body)
		}
	}
	expect(t, c.do("GET", "/v1/relatorios/clientes/exportar?ativo=true", nil), 422)
	expect(t, c.do("GET", "/v1/relatorios/clientes/exportar?formato=pdf", nil), 422)
}

func TestRelatorioClientesExportar(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Rel Exportar")
	formula := clientePF("52998224725", "=HYPERLINK(\"http://x\";\"a\")", "Salvador")
	formula["email"] = "formula@nitrous.test"
	expect(t, c.do("POST", "/v1/clientes", formula), 201)
	expect(t, c.do("POST", "/v1/clientes", clientePF("11144477735", "Bruno Lima", "Salvador")), 201)
	expect(t, c.do("POST", "/v1/clientes", clientePF("12345678909", "Carla Dias", "Salvador")), 201)

	r := c.do("GET", "/v1/relatorios/clientes/exportar?formato=csv&colunas=nome,documento,cidade&sort=nome", nil)
	expect(t, r, 200)
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/csv") {
		t.Errorf("content-type %q", ct)
	}
	if cd := r.Header.Get("Content-Disposition"); !strings.Contains(cd, "relatorio-clientes-") || !strings.Contains(cd, ".csv") {
		t.Errorf("content-disposition %q", cd)
	}
	csv := string(r.Body)
	if !strings.HasPrefix(csv, "\xEF\xBB\xBFNome/Nome fantasia;Documento;Cidade\n") {
		t.Errorf("cabeçalho do csv: %q", csv)
	}
	if !strings.Contains(csv, "\n\"'=HYPERLINK(") || strings.Contains(csv, "\n=HYPERLINK") || strings.Contains(csv, "\n\"=HYPERLINK") {
		t.Errorf("o csv deixou a fórmula passar: %q", csv)
	}
	if !strings.Contains(csv, "Bruno Lima;111.444.777-35;Salvador\n") {
		t.Errorf("linha do csv: %q", csv)
	}

	r = c.do("GET", "/v1/relatorios/clientes/exportar?colunas=nome,cidade&sort=nome", nil)
	expect(t, r, 200)
	x, err := excelize.OpenReader(bytes.NewReader(r.Body))
	if err != nil {
		t.Fatalf("o xlsx não abre: %v", err)
	}
	defer x.Close()
	rows, _ := x.GetRows(x.GetSheetName(0))
	if len(rows) != 4 || rows[0][0] != "Nome/Nome fantasia" || rows[2][0] != "Bruno Lima" || rows[2][1] != "Salvador" {
		t.Errorf("xlsx: %v", rows)
	}
	if f, _ := x.GetCellFormula(x.GetSheetName(0), "A2"); f != "" {
		t.Errorf("a célula virou fórmula: %q", f)
	}

	// teto de linhas: acima dele, 422 pedindo filtro (não corta em silêncio)
	h.app.Relatorios.Teto = 2
	defer func() { h.app.Relatorios.Teto = relatorios.TetoPadrao }()
	r = c.do("GET", "/v1/relatorios/clientes/exportar?formato=csv", nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "máximo para exportar é 2") {
		t.Errorf("mensagem do teto: %s", r.Body)
	}
	expect(t, c.do("GET", "/v1/relatorios/clientes/exportar?formato=csv&nome=bruno", nil), 200)
	// a tela (JSON) não tem teto, só a página
	if g := gerarRel(t, c, "/v1/relatorios/clientes"); g.Total != 3 {
		t.Errorf("total: %d", g.Total)
	}
}

// Regressão: a exportação da lista de clientes (cadastros) é a mesma de antes da extração para platform/planilha.
func TestExportacaoDeClientesNaoMudou(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Rel Regressao")
	nome := "=cmd Ltda"
	expect(t, c.do("POST", "/v1/clientes", clientePF("52998224725", nome, "Salvador")), 201)
	r := c.do("GET", "/v1/clientes/exportar?formato=csv", nil)
	expect(t, r, 200)
	linhas := strings.Split(string(r.Body), "\n")
	if linhas[0] != "\xEF\xBB\xBFCódigo;Tipo;Nome / fantasia;Razão social;CPF/CNPJ;E-mail;Telefone;Celular;Cidade;UF;Vendedor;Ativo;Cadastrado em" {
		t.Errorf("cabeçalho: %q", linhas[0])
	}
	if !strings.HasPrefix(linhas[1], "1;PF;'=cmd Ltda;;529.982.247-25;") || !strings.Contains(linhas[1], ";Salvador;BA;;Sim;") {
		t.Errorf("linha: %q", linhas[1])
	}
	r = c.do("GET", "/v1/produtos/exportar?formato=csv", nil)
	expect(t, r, 200)
	if !strings.HasPrefix(string(r.Body), "\xEF\xBB\xBF") {
		t.Errorf("csv de produtos sem BOM: %q", r.Body)
	}
}

func TestRelatoriosIsolamentoEntreEmpresas(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Rel Iso A")
	b, _ := h.empresa("Rel Iso B")
	expect(t, a.do("POST", "/v1/clientes", clientePF("52998224725", "Cliente da A", "Salvador")), 201)
	expect(t, b.do("POST", "/v1/clientes", clientePF("11144477735", "Cliente da B", "Salvador")), 201)
	ga := gerarRel(t, a, "/v1/relatorios/clientes?colunas=nome")
	gb := gerarRel(t, b, "/v1/relatorios/clientes?colunas=nome")
	if ga.Total != 1 || ga.coluna(0)[0] != "Cliente da A" || gb.Total != 1 || gb.coluna(0)[0] != "Cliente da B" {
		t.Errorf("A: %v B: %v", ga.coluna(0), gb.coluna(0))
	}
	if csv := string(b.do("GET", "/v1/relatorios/clientes/exportar?formato=csv", nil).Body); strings.Contains(csv, "Cliente da A") {
		t.Errorf("a exportação da B trouxe cliente da A: %q", csv)
	}
	// Vendedor de outra empresa ou inexistente deve dar 422 em JSON e CSV.
	var me map[string]any
	a.do("GET", "/v1/auth/me", nil).JSON(&me)
	for _, id := range []string{me["funcionario_id"].(string), "00000000-0000-4000-8000-000000000001"} {
		for _, sufixo := range []string{"?vendedor_id=", "/exportar?formato=csv&vendedor_id="} {
			expect(t, b.do("GET", "/v1/relatorios/clientes"+sufixo+id, nil), 422)
		}
	}
}

// relatório de teste com loja, custo e cartões, para exercitar o que o Clientes não usa
func relatorioDeTeste() *relatorios.Def {
	return &relatorios.Def{
		Perms: []string{"relatorios.vendas.ver"}, AceitaLoja: true,
		Info: relatorios.RelatorioInfo{ID: "teste-loja", Grupo: relatorios.GrupoVendas, Titulo: "Teste", OrdemPadrao: "n",
			Colunas: []relatorios.RelatorioColuna{
				{ID: "n", Titulo: "Nº", Tipo: relatorios.TipoNumero, Padrao: true, Ordem: "n"},
				{ID: "lojas", Titulo: "Lojas", Tipo: relatorios.TipoTexto, Padrao: true},
				{ID: "custo", Titulo: "Custo", Tipo: relatorios.TipoDinheiro, Padrao: true, Custo: true},
			}},
		Run: func(ctx context.Context, tx pgx.Tx, c relatorios.Consulta) (relatorios.Saida, error) {
			lojas := fmt.Sprint(len(c.Lojas))
			if !c.LojasFiltrar {
				lojas = "todas"
			}
			return relatorios.Saida{
				Total:   1,
				Cartoes: []relatorios.RelatorioCartao{{Rotulo: "Valor", Valor: "10.00"}, {Rotulo: "Custos", Valor: "4.00", Custo: true}},
				Linhas:  []map[string]string{{"n": "1", "lojas": lojas, "custo": "4.00"}},
			}, nil
		},
	}
}

func TestRelatoriosLojasECustos(t *testing.T) {
	h := setup(t)
	h.app.Relatorios.Registrar(relatorioDeTeste())
	x := novoCenarioLojas(t, h, "Rel Lojas")
	base := []string{"relatorios.vendas.ver"}
	semCusto := usuarioComLojas(t, h, x.admin, "Rel Sem Custo", base, []string{x.lojaA})
	comCusto := usuarioComLojas(t, h, x.admin, "Rel Com Custo", append([]string{"relatorios.custos.ver"}, base...), []string{x.lojaA})
	ambas := usuarioComLojas(t, h, x.admin, "Rel Ambas", base, []string{x.lojaA, x.lojaB})

	// loja sem acesso = 403; a própria, a ativa ou "todas" (só as dele) passam
	ehProblema403(t, semCusto.do("GET", "/v1/relatorios/teste-loja?loja_id="+x.lojaB, nil), "relatório na loja B")
	ehProblema403(t, semCusto.do("GET", "/v1/relatorios/teste-loja/exportar?loja_id="+x.lojaB, nil), "exportação da loja B")
	expect(t, semCusto.do("GET", "/v1/relatorios/teste-loja?loja_id="+x.lojaA, nil), 200)
	expect(t, semCusto.do("GET", "/v1/relatorios/teste-loja", nil), 200)
	expect(t, ambas.do("GET", "/v1/relatorios/teste-loja?loja_id="+x.lojaB, nil), 200)
	expect(t, x.admin.do("GET", "/v1/relatorios/teste-loja?loja_id="+x.lojaB, nil), 200)
	if g := gerarRel(t, semCusto, "/v1/relatorios/teste-loja?loja_id=todas"); g.linhas()[0][1] != "1" {
		t.Errorf("\"todas\" para quem só tem uma loja: %v", g.linhas())
	}
	if g := gerarRel(t, x.admin, "/v1/relatorios/teste-loja?loja_id=todas"); g.linhas()[0][1] != "todas" {
		t.Errorf("\"todas\" para o administrador: %v", g.linhas())
	}
	expect(t, semCusto.do("GET", "/v1/relatorios/teste-loja?loja_id=xyz", nil), 422)

	// custo, lucro e margem só com relatorios.custos.ver: a API omite colunas e cartões
	g := gerarRel(t, semCusto, "/v1/relatorios/teste-loja")
	if len(g.Blocos[0].Colunas) != 2 || len(g.linhas()[0]) != 2 || len(g.Cartoes) != 1 {
		t.Errorf("sem permissão de custo: colunas %v cartões %v", g.Blocos[0].Colunas, g.Cartoes)
	}
	if strings.Contains(string(semCusto.do("GET", "/v1/relatorios/teste-loja", nil).Body), "4.00") {
		t.Error("o custo vazou para quem não tem relatorios.custos.ver")
	}
	expect(t, semCusto.do("GET", "/v1/relatorios/teste-loja?colunas=n,custo", nil), 422)
	expect(t, semCusto.do("GET", "/v1/relatorios/teste-loja?sort=custo", nil), 422)
	if csv := string(semCusto.do("GET", "/v1/relatorios/teste-loja/exportar?formato=csv", nil).Body); strings.Contains(csv, "Custo") || strings.Contains(csv, "4.00") {
		t.Errorf("o csv trouxe o custo: %q", csv)
	}
	var cat []relatorios.RelatorioInfo
	semCusto.do("GET", "/v1/relatorios", nil).JSON(&cat)
	if len(cat) != 1 || len(cat[0].Colunas) != 2 {
		t.Errorf("catálogo sem custo: %+v", cat)
	}
	g = gerarRel(t, comCusto, "/v1/relatorios/teste-loja")
	if len(g.Blocos[0].Colunas) != 3 || g.linhas()[0][2] != "4.00" || len(g.Cartoes) != 2 {
		t.Errorf("com permissão de custo: %v %v", g.linhas(), g.Cartoes)
	}
	if csv := string(comCusto.do("GET", "/v1/relatorios/teste-loja/exportar?formato=csv", nil).Body); !strings.Contains(csv, "Custo") || !strings.Contains(csv, "4.00") {
		t.Errorf("o csv de quem vê custo: %q", csv)
	}
	// o administrador ("*") vê tudo; o MCP segue a mesma regra
	g = gerarRel(t, x.admin, "/v1/relatorios/teste-loja")
	if len(g.Blocos[0].Colunas) != 3 {
		t.Errorf("administrador: %v", g.Blocos[0].Colunas)
	}
}

func TestRelatoriosMCP(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Rel MCP")
	expect(t, c.do("POST", "/v1/clientes", clientePF("52998224725", "Ana Souza", "Salvador")), 201)
	expect(t, c.do("POST", "/v1/clientes", clientePF("11144477735", "Bruno Lima", "Feira de Santana")), 201)
	s := h.sessaoMCP(t, c)
	chamar := func(tool string, args map[string]any) *mcp.CallToolResult {
		res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	res := chamar("listar_relatorios", nil)
	if res.IsError || !strings.Contains(textoMCP(res), `"id":"clientes"`) {
		t.Fatalf("listar_relatorios: %v", textoMCP(res))
	}
	res = chamar("gerar_relatorio", map[string]any{"id": "clientes", "filtros": map[string]string{"cidade": "salvador"}, "colunas": []string{"nome", "cidade"}})
	if res.IsError {
		t.Fatalf("gerar_relatorio: %v", textoMCP(res))
	}
	var out relResp
	if err := json.Unmarshal([]byte(textoMCP(res)), &out); err != nil {
		t.Fatal(err)
	}
	if out.Total != 1 || out.linhas()[0][0] != "Ana Souza" {
		t.Errorf("gerar_relatorio: %v", textoMCP(res))
	}
	// mesmas regras do HTTP: filtro não aceito, relatório desconhecido e permissão
	if res := chamar("gerar_relatorio", map[string]any{"id": "clientes", "filtros": map[string]string{"loja_id": "x"}}); !res.IsError || !strings.Contains(textoMCP(res), "não aceita este filtro") {
		t.Errorf("filtro não aceito: %v", textoMCP(res))
	}
	if res := chamar("gerar_relatorio", map[string]any{"id": "nao-existe"}); !res.IsError {
		t.Errorf("relatório desconhecido: %v", textoMCP(res))
	}
	// chave de um usuário sem a permissão de relatórios
	u := usuarioComLojas(t, h, c, "Rel Sem Perm", []string{"cadastros.clientes.ver", "config.chaves_api"}, []string{lojaAtual(c)})
	s2 := h.sessaoMCP(t, u)
	res, _ = s2.CallTool(context.Background(), &mcp.CallToolParams{Name: "gerar_relatorio", Arguments: map[string]any{"id": "clientes"}})
	if !res.IsError || !strings.Contains(textoMCP(res), "permissão") {
		t.Errorf("sem permissão: %v", textoMCP(res))
	}
	res, _ = s2.CallTool(context.Background(), &mcp.CallToolParams{Name: "listar_relatorios"})
	if res.IsError || strings.Contains(textoMCP(res), `"id":"clientes"`) {
		t.Errorf("o catálogo MCP mostrou o que o usuário não pode ver: %v", textoMCP(res))
	}
}

// lojaAtual devolve o id da loja ativa do cliente (os usuários de teste precisam de ao menos uma loja).
func lojaAtual(c *client) string {
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	return me["loja_atual"].(map[string]any)["id"].(string)
}

// O texto digitado no filtro é literal: a barra invertida não vira escape do ILIKE ("Loja C:\Matriz" é achada por "C:\Mat").
func TestRelatorioClientesFiltroComBarraInvertida(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Rel Barra")
	barra := clientePF("52998224725", `Loja C:\Matriz`, "Salvador")
	barra["email"] = "matriz@nitrous.test"
	expect(t, c.do("POST", "/v1/clientes", barra), 201)
	expect(t, c.do("POST", "/v1/clientes", clientePF("11144477735", "Loja Centro", "Salvador")), 201)
	if g := gerarRel(t, c, `/v1/relatorios/clientes?colunas=nome&nome=C:%5CMat`); g.Total != 1 || g.coluna(0)[0] != `Loja C:\Matriz` {
		t.Errorf("filtro com barra invertida: %+v %v", g.Total, g.coluna(0))
	}
	if g := gerarRel(t, c, `/v1/relatorios/clientes?colunas=nome&nome=%5C`); g.Total != 1 {
		t.Errorf("só a barra: %d", g.Total)
	}
}

func TestRelatorioClientesS04SituacaoFinanceira(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Rel S04")
	ps := []string{"relatorios.cadastros.ver", "cadastros.clientes.ver"}
	a := usuarioComLojas(t, h, x.admin, "Rel Apenas A", ps, []string{x.lojaA})
	ambas := usuarioComLojas(t, h, x.admin, "Rel A e B", ps, []string{x.lojaA, x.lojaB})
	r := x.adminB.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente Rev"})
	expect(t, r, 201)
	cli := r.M()["id"].(string)
	fb := montarFin(t, x.adminB)
	r = x.adminB.do("POST", "/v1/financeiro/contas-bancarias", map[string]any{"nome": "Conta da dívida B", "loja_ids": []string{x.lojaB}})
	expect(t, r, 201)
	fb.conta = r.M()["id"].(string)
	expect(t, x.adminB.do("POST", "/v1/financeiro/contas-a-receber", fb.receber(map[string]any{"pessoa_id": cli, "vencimento": "2020-01-01"})), 201)
	for _, tc := range []struct {
		c    *client
		quer int
		sit  string
	}{{a, 0, "Novo"}, {ambas, 1, "Atrasado"}} {
		base := "/v1/relatorios/clientes"
		q := "colunas=nome,situacao_financeira"
		g := gerarRel(t, tc.c, base+"?"+q+"&situacao_financeira=atrasado")
		if g.Total != tc.quer {
			t.Fatalf("atrasados: %d, esperado %d", g.Total, tc.quer)
		}
		g = gerarRel(t, tc.c, base+"?"+q)
		if g.Total != 1 || g.linhas()[0][1] != tc.sit {
			t.Fatalf("situação: %v", g.linhas())
		}
		for _, filtro := range []string{"", "&situacao_financeira=atrasado"} {
			r := tc.c.do("GET", base+"/exportar?formato=csv&"+q+filtro, nil)
			expect(t, r, 200)
			csv := string(r.Body)
			if filtro == "" && !strings.Contains(csv, "Cliente Rev;"+tc.sit) {
				t.Fatalf("CSV: %s", csv)
			}
			if filtro != "" && strings.Contains(csv, "Cliente Rev") != (tc.quer == 1) {
				t.Fatalf("CSV filtrado: %s", csv)
			}
		}
	}
}
