package app_test

import (
	"context"
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// motor-63: a busca geral (GET /v1/busca-global e a ferramenta busca_geral).

type respBuscaGeral struct {
	Q      string `json:"q"`
	Grupos []struct {
		Tipo  string           `json:"tipo"`
		Itens []map[string]any `json:"itens"`
	} `json:"grupos"`
	Incompletos []string `json:"incompletos"`
}

func (r respBuscaGeral) tipos() []string {
	out := []string{}
	for _, g := range r.Grupos {
		out = append(out, g.Tipo)
	}
	return out
}

func (r respBuscaGeral) grupo(tipo string) []map[string]any {
	for _, g := range r.Grupos {
		if g.Tipo == tipo {
			return g.Itens
		}
	}
	return nil
}

func buscaGeral(t *testing.T, c *client, q string) respBuscaGeral {
	t.Helper()
	r := c.do("GET", "/v1/busca-global?q="+url.QueryEscape(q), nil)
	expect(t, r, 200)
	var out respBuscaGeral
	r.JSON(&out)
	if len(out.Incompletos) != 0 {
		t.Fatalf("q=%q: grupos sem resposta: %v", q, out.Incompletos)
	}
	return out
}

type cenarioBuscaGeral struct {
	x                             cenarioVenda
	venda, orcamento, compra      string
	receber, pagar, funcionario   string
	numeroVenda, numeroLancamento int64
	fin                           finBase
}

// montarBuscaGeral cria um registro «Serra» em cada tipo que se cria sem emissão fiscal.
func montarBuscaGeral(t *testing.T, c *client) cenarioBuscaGeral {
	t.Helper()
	var s cenarioBuscaGeral
	s.x = montarVendas(t, c) // cliente «Mercado Serra»
	b := s.x.b
	criar := func(rota string, corpo map[string]any) map[string]any {
		t.Helper()
		r := c.do("POST", rota, corpo)
		expect(t, r, 201)
		return r.M()
	}
	forn := fornecedor(t, c, "12345678000195", "Serraria Fornecedora")
	criar("/v1/produtos", produto(b, "Serra Tico-Tico", nil))
	criar("/v1/servicos", map[string]any{"nome": "Serralheria sob medida", "custo": "10", "valor_venda": "90,00", "lojas": []map[string]any{{"loja_id": b.loja}}})
	s.funcionario = criar("/v1/funcionarios", map[string]any{"nome": "Serralino Souza", "lojas": []string{b.loja}, "acesso": map[string]any{"permitir": false}})["id"].(string)
	itens := []map[string]any{{"item_id": s.x.arroz, "quantidade": "1"}}
	v := criar("/v1/vendas", map[string]any{"cliente_id": s.x.cliente, "data": "2026-11-08", "itens": itens})
	s.venda = v["id"].(string)
	s.numeroVenda = int64(v["numero_venda"].(float64))
	s.orcamento = criar("/v1/orcamentos", map[string]any{"cliente_id": s.x.cliente, "data": "2026-11-08", "itens": itens})["id"].(string)
	var sits []map[string]any
	c.do("GET", "/v1/situacoes-compra", nil).JSON(&sits)
	s.compra = criar("/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-12", "situacao_id": sits[0]["id"].(string),
		"itens": []map[string]any{{"item_id": s.x.arroz, "quantidade": "3", "custo_unit": "10,00"}}})["id"].(string)
	fin := montarFin(t, c)
	s.fin = fin
	rec := criar("/v1/financeiro/contas-a-receber", fin.receber(map[string]any{"descricao": "Frete da serra", "pessoa_id": s.x.cliente}))
	s.receber = rec["id"].(string)
	s.numeroLancamento = int64(rec["numero"].(float64))
	s.pagar = criar("/v1/financeiro/contas-a-pagar", fin.pagar(map[string]any{"descricao": "Afiação da serra", "pessoa_id": forn}))["id"].(string)
	return s
}

func temID(itens []map[string]any, id string) bool {
	return slices.ContainsFunc(itens, func(m map[string]any) bool { return m["id"] == id })
}

func TestBuscaGeralGrupos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Busca Geral")
	s := montarBuscaGeral(t, c)

	r := buscaGeral(t, c, "serra")
	for tipo, id := range map[string]string{"clientes": s.x.cliente, "vendas": s.venda, "orcamentos": s.orcamento, "compras": s.compra,
		"contas_receber": s.receber, "contas_pagar": s.pagar, "funcionarios": s.funcionario} {
		if !temID(r.grupo(tipo), id) {
			t.Errorf("q=serra: falta %s em %s: %v", id, tipo, r.grupo(tipo))
		}
	}
	quer := []string{"clientes", "fornecedores", "produtos", "servicos", "vendas", "orcamentos", "compras", "contas_receber", "contas_pagar", "funcionarios"}
	if !slices.Equal(r.tipos(), quer) { // sem notas na empresa: os grupos vazios não vêm
		t.Errorf("grupos, na ordem: %v", r.tipos())
	}

	// no máximo cinco por grupo, o mais parecido primeiro
	for i := range 7 {
		expect(t, c.do("POST", "/v1/produtos", produto(s.x.b, fmt.Sprintf("Lâmina para serra %d", i), nil)), 201)
	}
	r = buscaGeral(t, c, "serra")
	if p := r.grupo("produtos"); len(p) != 5 || p[0]["titulo"] != "Serra Tico-Tico" {
		t.Errorf("produtos: %v", p)
	}

	// número exato vem primeiro
	if v := buscaGeral(t, c, fmt.Sprint(s.numeroVenda)).grupo("vendas"); len(v) == 0 || v[0]["id"] != s.venda {
		t.Errorf("venda pelo número %d: %v", s.numeroVenda, v)
	}
	if v := buscaGeral(t, c, fmt.Sprintf("#%d", s.numeroLancamento)).grupo("contas_receber"); len(v) == 0 || v[0]["id"] != s.receber {
		t.Errorf("conta pelo número %d: %v", s.numeroLancamento, v)
	}
	// sem acento e pelo som, como nas listas
	if !temID(buscaGeral(t, c, "afiacao").grupo("contas_pagar"), s.pagar) {
		t.Error("sem acento")
	}
	if !temID(buscaGeral(t, c, "serralheria").grupo("servicos"), buscaGet(t, c, "/v1/servicos", "serralheria")[0]["id"].(string)) {
		t.Error("serviço pelo nome")
	}

	// entrada vazia, de uma letra, gigante e com curinga
	for _, q := range []string{"", "   "} {
		if r := buscaGeral(t, c, q); len(r.Grupos) != 0 {
			t.Errorf("q=%q: %v", q, r.tipos())
		}
	}
	buscaGeral(t, c, "s")
	for _, q := range []string{"%", "_", "'; DROP TABLE itens; --", strings.Repeat("s", 200), `\`, "999999999999999999"} {
		if r := buscaGeral(t, c, q); len(r.Grupos) != 0 {
			t.Errorf("q=%q não pode trazer a base: %v", q, r.tipos())
		}
	}
	expect(t, c.do("GET", "/v1/busca-global?q="+strings.Repeat("s", 201), nil), 422)
	if !temID(buscaGeral(t, c, "serra").grupo("vendas"), s.venda) {
		t.Error("a base continua lá")
	}
}

// sugestoes-63: a linha de produto da busca tem foto; quem não tem foto não traz o campo.
func TestBuscaGeralTrazAFotoDoProduto(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Busca Foto")
	b := montarVendas(t, c).b
	criar := func(nome string) string {
		t.Helper()
		r := c.do("POST", "/v1/produtos", produto(b, nome, nil))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	com, sem := criar("Plaina Com Foto"), criar("Plaina Sem Foto")
	r := c.upload("/v1/produtos/"+com+"/fotos", "plaina.png", fotoPNG(t, 320, 240))
	expect(t, r, 201)
	foto := r.M()["id"]
	achados := map[any]map[string]any{}
	for _, a := range buscaGeral(t, c, "plaina").grupo("produtos") {
		achados[a["id"]] = a
	}
	if achados[com]["foto_id"] != foto {
		t.Errorf("com foto: %v, quer %v", achados[com], foto)
	}
	if _, tem := achados[sem]["foto_id"]; tem {
		t.Errorf("sem foto: %v", achados[sem])
	}
}

func TestBuscaGeralPermissoesLojaEIsolamento(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("Busca Perm")
	s := montarBuscaGeral(t, admin)

	// cada permissão abre o seu grupo, e só ele; grupo proibido nem aparece
	for permissao, grupo := range map[string]string{"cadastros.clientes.ver": "clientes", "itens.produtos.ver": "produtos", "vendas.orcamentos.ver": "orcamentos",
		"financeiro.pagar.ver": "contas_pagar", "cadastros.funcionarios.ver": "funcionarios"} {
		c, _ := usuarioNoGrupo(t, h, admin, "So "+grupo, []string{permissao})
		if got := buscaGeral(t, c, "serra").tipos(); !slices.Equal(got, []string{grupo}) {
			t.Errorf("%s: %v", permissao, got)
		}
	}
	nada, _ := usuarioNoGrupo(t, h, admin, "Sem Busca", []string{"config.chaves_api"})
	expect(t, nada.do("GET", "/v1/busca-global?q=serra", nil), 403)
	expect(t, nada.do("GET", "/v1/busca-global?q=", nil), 403)
	expect(t, h.anon().do("GET", "/v1/busca-global?q=serra", nil), 401)

	// documentos de outra loja não entram
	r := admin.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Busca"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)
	fin := s.fin
	longe := novoLanc(t, admin, "receber", fin.receber(map[string]any{"descricao": "Zelosia da filial"}))
	perto := novoLanc(t, admin, "receber", fin.receber(map[string]any{"descricao": "Zelosia da matriz"}))
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE lancamentos SET loja_id = $2 WHERE id = $1`, longe, filial); err != nil {
		t.Fatal(err)
	}
	caixa, _ := usuarioNoGrupo(t, h, admin, "Caixa Busca", []string{"financeiro.receber.ver"})
	got := buscaGeral(t, caixa, "zelosia").grupo("contas_receber")
	if !temID(got, perto) || temID(got, longe) {
		t.Errorf("loja: %v", got)
	}

	// outra empresa não vê nada
	outra, _ := h.empresa("Busca Perm Outra")
	for _, q := range []string{"serra", "zelosia", fmt.Sprint(s.numeroVenda)} {
		for _, g := range buscaGeral(t, outra, q).Grupos { // a única coisa dela é o próprio administrador, que também tem o código 1
			for _, achado := range g.Itens {
				if g.Tipo != "funcionarios" || achado["titulo"] != "Admin Busca Perm Outra" {
					t.Errorf("isolamento q=%q: %s %v", q, g.Tipo, achado)
				}
			}
		}
	}
}

func TestBuscaGeralCamposEscondidos(t *testing.T) {
	s := montar17(t, "Busca Campos")
	x := s.x
	forn := fornecedor(t, x.admin, "12345678000195", "Protegido Fornecedor")
	var sits []map[string]any
	x.admin.do("GET", "/v1/situacoes-compra", nil).JSON(&sits)
	expect(t, x.admin.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": forn, "data_emissao": "2026-11-12", "situacao_id": sits[0]["id"].(string),
		"itens": []map[string]any{{"item_id": s.item, "quantidade": "1", "custo_unit": custo17}}}), 201)
	c, _ := x.pessoa(t, "Balcão", []string{"cadastros.clientes.ver", "cadastros.fornecedores.ver", "estoque.compras.ver", "itens.produtos.ver"})

	ver := func(q string) string {
		t.Helper()
		r := c.do("GET", "/v1/busca-global?q="+q, nil)
		expect(t, r, 200)
		return string(r.Body)
	}
	if body := ver("protegido"); !strings.Contains(body, cpf17) || !strings.Contains(body, "7319.43") {
		t.Fatalf("sem restrição, vê o documento e o total: %s", body)
	}
	expect(t, campos17(x.admin, "empresa", "", map[string]string{"pessoal": "mascarar", "custo": "ocultar"}), 200)
	x.modo(t, tudoAtivo17)
	body := ver("protegido")
	for _, marca := range marcas17 {
		if strings.Contains(body, marca) {
			t.Fatalf("vazou %q: %s", marca, body)
		}
	}
	if !strings.Contains(body, "•••.982.247-••") {
		t.Fatalf("o documento vem mascarado: %s", body)
	}
	if body := ver("52998224725"); strings.Contains(body, s.cliente) {
		t.Fatalf("não se acha pelo documento protegido: %s", body)
	}
}

func TestBuscaGeralMCP(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("Busca MCP")
	s := montarBuscaGeral(t, admin)

	sessao := h.sessaoMCP(t, admin)
	got, err := chamarMCP(sessao, "busca_geral", map[string]any{"busca": "serra"})
	if err != nil {
		t.Fatal(err)
	}
	quer := jsonHTTP(t, admin, "/v1/busca-global?q=serra")
	// chave de API não tem cadastros.funcionarios.ver (escopo mcp:read): o grupo some no MCP; o resto é igual ao HTTP
	grupos := quer.(map[string]any)["grupos"].([]any)
	semFuncionarios := slices.DeleteFunc(slices.Clone(grupos), func(g any) bool { return g.(map[string]any)["tipo"] == "funcionarios" })
	if len(semFuncionarios) != len(grupos)-1 {
		t.Fatalf("a pessoa vê funcionários na tela: %v", grupos)
	}
	quer.(map[string]any)["grupos"] = semFuncionarios
	if !reflect.DeepEqual(normalizaJSON(got), quer) {
		t.Fatalf("MCP e HTTP diferem:\n%v\n%v", got, quer)
	}
	if !temID(buscaGeral(t, admin, "serra").grupo("vendas"), s.venda) {
		t.Fatal("cenário")
	}

	c, _ := usuarioNoGrupo(t, h, admin, "Agente Clientes", []string{"cadastros.clientes.ver", "config.chaves_api"})
	got, err = chamarMCP(h.sessaoMCP(t, c), "busca_geral", map[string]any{"busca": "serra"})
	if err != nil {
		t.Fatal(err)
	}
	grupos = got.(map[string]any)["grupos"].([]any)
	if len(grupos) != 1 || grupos[0].(map[string]any)["tipo"] != "clientes" {
		t.Fatalf("o agente só vê o que a pessoa vê: %v", grupos)
	}
}

// O perfil de IA vale grupo a grupo: o módulo que ele não libera não volta, mesmo com a pessoa vendo na tela.
func TestBuscaGeralMCPPerfilDeIA(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("Busca Perfil IA")
	montarBuscaGeral(t, admin)
	const perfil = "/v1/acesso/ia?sujeito_tipo=empresa"
	publicarPerfilIAP37(t, admin, perfil, map[string]any{"herda": false, "modulos": []string{"cadastros", "vendas"}})
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE acesso_config SET modo = '{"ia":"ativo"}'::jsonb WHERE tenant_id = (SELECT id FROM tenants WHERE nome = 'Busca Perfil IA')`); err != nil {
		t.Fatal(err)
	}
	got, err := chamarMCP(h.sessaoMCP(t, admin), "busca_geral", map[string]any{"busca": "serra"})
	if err != nil {
		t.Fatal(err)
	}
	var tipos []string
	for _, g := range got.(map[string]any)["grupos"].([]any) {
		tipos = append(tipos, g.(map[string]any)["tipo"].(string))
	}
	// produtos, serviços, compras e financeiro ficam de fora; funcionários a chave de API não vê
	if quer := []string{"clientes", "fornecedores", "vendas", "orcamentos"}; !slices.Equal(tipos, quer) {
		t.Fatalf("grupos com o perfil de IA: %v, quero %v", tipos, quer)
	}
	// a ferramenta é do módulo cadastros: sem ele no perfil, ela não roda
	publicarPerfilIAP37(t, admin, perfil, map[string]any{"herda": false, "modulos": []string{"vendas"}})
	if got, err = chamarMCP(h.sessaoMCP(t, admin), "busca_geral", map[string]any{"busca": "serra"}); err == nil {
		t.Fatalf("sem o módulo da ferramenta no perfil: %v", got)
	}
}

// Cadastro inativo vem marcado; o anonimizado a pedido do titular não volta, nem deixa o nome no índice do som.
func TestBuscaGeralInativoEAnonimizado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Busca Inativo")
	criar := func(cpf, nome string) (string, int) {
		t.Helper()
		r := c.do("POST", "/v1/clientes", clientePF(cpf, nome, "Feira de Santana"))
		expect(t, r, 201)
		m := r.M()
		return m["id"].(string), int(m["codigo"].(float64))
	}
	inativo, _ := criar("52998224725", "Felipe Parado")
	sai, codigo := criar("11144477735", "Felipe Sumido")
	h.sysExec(t, `UPDATE pessoas SET ativo = false WHERE id = $1`, inativo)

	achados := buscaGeral(t, c, "felipe").grupo("clientes")
	if len(achados) != 2 {
		t.Fatalf("os dois clientes: %v", achados)
	}
	for _, a := range achados {
		if marcado := a["inativo"] == true; marcado != (a["id"] == inativo) {
			t.Fatalf("marca de inativo: %v", a)
		}
	}

	expect(t, c.do("POST", "/v1/clientes/"+sai+"/privacidade/anonimizar", map[string]any{"confirmacao": "ANONIMIZAR " + itoa(codigo), "solicitante": "no balcão"}), 200)
	for _, q := range []string{"anonimizado", "sumido", itoa(codigo)} {
		if temID(buscaGeral(t, c, q).grupo("clientes"), sai) {
			t.Fatalf("q=%q trouxe o anonimizado", q)
		}
	}
	var som string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT som FROM pessoas_som WHERE pessoa_id = $1`, sai).Scan(&som); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(som, "sumido") || strings.Contains(som, "felipe") {
		t.Fatalf("o nome ficou no índice do som: %q", som)
	}
}
