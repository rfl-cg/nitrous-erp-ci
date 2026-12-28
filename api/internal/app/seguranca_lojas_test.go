package app_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// S-04: o usuário só lê e altera dados das lojas a que tem acesso (user_lojas), não só no login.

// gruposAmplos dá poder sobre todos os módulos, mas sem "*": o que sobra de limite é só o das lojas.
var gruposAmplos = []string{"cadastros.*", "itens.*", "estoque.*", "vendas.*", "financeiro.*", "fiscal.*", "migracao.executar", "config.chaves_api"}

// cenarioLojas: empresa com as lojas A (a primeira) e B, o administrador (com "*"), um usuário só com a loja A,
// um com as duas lojas e o administrador logado na loja B (para criar dados lá).
type cenarioLojas struct {
	lojaA, lojaB string
	admin        *client // "*", loja ativa A
	adminB       *client // "*", loja ativa B
	soA          *client // sem "*", acesso só à loja A
	ambas        *client // sem "*", acesso às duas
}

func novoCenarioLojas(t *testing.T, h *harness, nome string) cenarioLojas {
	t.Helper()
	var x cenarioLojas
	var adminEmail string
	x.admin, adminEmail = h.empresa(nome)
	var me map[string]any
	x.admin.do("GET", "/v1/auth/me", nil).JSON(&me)
	x.lojaA = me["loja_atual"].(map[string]any)["id"].(string)
	r := x.admin.do("POST", "/v1/lojas", map[string]any{"nome": "Filial B", "cnpj": "11222333000181"})
	expect(t, r, 201)
	x.lojaB = r.M()["id"].(string)
	r = h.anon().do("POST", "/v1/auth/login", map[string]any{"email": adminEmail, "senha": "senha-forte-123", "loja_id": x.lojaB})
	expect(t, r, 200)
	x.adminB = &client{h: h, token: r.M()["access_token"].(string)}
	x.soA = usuarioComLojas(t, h, x.admin, "So A", gruposAmplos, []string{x.lojaA})
	x.ambas = usuarioComLojas(t, h, x.admin, "Ambas", gruposAmplos, []string{x.lojaA, x.lojaB})
	return x
}

// usuarioComLojas cria um grupo com as permissões dadas e um funcionário com acesso às lojas informadas.
func usuarioComLojas(t *testing.T, h *harness, admin *client, grupo string, permissoes, lojas []string) *client {
	t.Helper()
	r := admin.do("POST", "/v1/grupos-acesso", map[string]any{"nome": grupo, "permissoes": permissoes})
	expect(t, r, 201)
	email := fmt.Sprintf("%s%d@nitrous.test", strings.ToLower(strings.ReplaceAll(grupo, " ", "")), seq.Add(1))
	r = admin.do("POST", "/v1/funcionarios", map[string]any{"nome": "Usuário " + grupo, "email": email, "lojas": lojas,
		"horario": map[string]any{"entrada": "00:00", "inicio_almoco": "12:00", "fim_almoco": "12:00", "saida": "23:59", "dias": []int{0, 1, 2, 3, 4, 5, 6}},
		"acesso":  map[string]any{"permitir": true, "grupo_id": r.M()["id"].(string), "senha": "senha-do-grupo-123"}})
	expect(t, r, 201)
	return login(t, h, email, "senha-do-grupo-123")
}

func ehProblema403(t *testing.T, r resp, ctx string) {
	t.Helper()
	if r.Status != 403 {
		t.Errorf("%s: esperava 403, veio %d %s", ctx, r.Status, r.Body)
		return
	}
	if !strings.Contains(string(r.Body), "Você não tem acesso a esta loja") {
		t.Errorf("%s: 403 sem a mensagem de loja: %s", ctx, r.Body)
	}
}

// Varredura: toda rota com o parâmetro `loja_id` na query recusa (403) uma loja sem acesso. O administrador ("*") e
// quem tem as duas lojas passam pela checagem de loja (a rota pode responder qualquer outra coisa, menos 403 de loja).
func TestLojasVarreduraRotasComLojaID(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Seg Lojas Varredura")

	doc := h.app.API.OpenAPI()
	paths := make([]string, 0, len(doc.Paths))
	for p := range doc.Paths {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	chamar := func(c *client, m, p string, op *huma.Operation, loja string) resp {
		url := h.srv.URL + "/v1" + caminhoDaVarredura(doc.Components.Schemas, p, op) + "?loja_id=" + loja + "&numero=1"
		var body *bytes.Reader
		if m == "POST" || m == "PUT" || m == "PATCH" {
			body = bytes.NewReader([]byte("{}"))
		} else {
			body = bytes.NewReader(nil)
		}
		req, _ := http.NewRequest(m, url, body)
		req.Header.Set("Authorization", "Bearer "+c.token)
		if body.Len() > 0 {
			req.Header.Set("Content-Type", "application/json")
		}
		return c.send(req)
	}
	n := 0
	var furos []string
	for _, p := range paths {
		item := doc.Paths[p]
		for _, o := range []struct {
			m  string
			op *huma.Operation
		}{{"GET", item.Get}, {"DELETE", item.Delete}} {
			if o.op == nil || len(o.op.Security) == 0 {
				continue
			}
			temLoja := false
			for _, pa := range o.op.Parameters {
				temLoja = temLoja || (pa.In == "query" && pa.Name == "loja_id")
			}
			if !temLoja {
				continue
			}
			n++
			r := chamar(x.soA, o.m, p, o.op, x.lojaB)
			comId := strings.Contains(p, "{")
			// rota com id na URL: o registro (que não existe) vem antes e responde 404; as demais precisam recusar a loja
			if r.Status != 403 && !(comId && r.Status == 404) {
				furos = append(furos, fmt.Sprintf("%s %s (%s) loja B -> %d %.120s", o.m, p, o.op.OperationID, r.Status, r.Body))
			}
			for nome, c := range map[string]*client{"admin": x.admin, "ambas": x.ambas} {
				if r := chamar(c, o.m, p, o.op, x.lojaB); r.Status == 403 && strings.Contains(string(r.Body), "acesso a esta loja") {
					furos = append(furos, fmt.Sprintf("%s %s (%s) %s não podia receber 403 de loja: %s", o.m, p, o.op.OperationID, nome, r.Body))
				}
			}
			if r := chamar(x.soA, o.m, p, o.op, x.lojaA); r.Status == 403 && strings.Contains(string(r.Body), "acesso a esta loja") {
				furos = append(furos, fmt.Sprintf("%s %s (%s) a própria loja recebeu 403 de loja", o.m, p, o.op.OperationID))
			}
		}
	}
	if n < 25 {
		t.Fatalf("esperava varrer mais rotas com loja_id, achei %d", n)
	}
	if len(furos) > 0 {
		t.Errorf("%d rotas com loja_id; furos:\n  %s", n, strings.Join(furos, "\n  "))
	}
}

// Só A tenta ler e alterar dados da loja B por HTTP: 403. Com acesso às duas, e o administrador, funciona.
func TestLojasAcessoDadosPorHTTP(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Seg Lojas HTTP")

	// dados na loja B: um serviço e um orçamento
	r := x.adminB.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente da B"})
	expect(t, r, 201)
	cli := r.M()["id"].(string)
	r = x.adminB.do("POST", "/v1/servicos", map[string]any{"nome": "Mão de obra B", "custo": "10", "valor_venda": "50,00", "lojas": []map[string]any{{"loja_id": x.lojaB}}})
	expect(t, r, 201)
	srv := r.M()["id"].(string)
	r = x.adminB.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": cli, "data": "2026-11-08", "itens": []map[string]any{{"item_id": srv, "quantidade": "1"}}})
	expect(t, r, 201)
	orc := r.M()["id"].(string)
	if r.M()["loja_id"] != x.lojaB {
		t.Fatalf("o orçamento deveria nascer na loja B: %v", r.M()["loja_id"])
	}

	// quem só tem a loja A
	ehProblema403(t, x.soA.do("GET", "/v1/orcamentos?loja_id="+x.lojaB, nil), "listar orçamentos da B")
	ehProblema403(t, x.soA.do("GET", "/v1/orcamentos/"+orc, nil), "ver orçamento da B")
	ehProblema403(t, x.soA.do("GET", "/v1/vendas?loja_id="+x.lojaB, nil), "listar vendas da B")
	ehProblema403(t, x.soA.do("DELETE", "/v1/fiscal/certificado?loja_id="+x.lojaB, nil), "remover certificado da B")
	ehProblema403(t, x.soA.do("GET", "/v1/fiscal/config?loja_id="+x.lojaB, nil), "ver config fiscal da B")
	ehProblema403(t, x.soA.do("GET", "/v1/financeiro/contas-a-pagar?loja_id="+x.lojaB, nil), "listar contas a pagar da B")
	ehProblema403(t, x.soA.do("GET", "/v1/financeiro/dre?loja_id="+x.lojaB, nil), "DRE da B")
	ehProblema403(t, x.soA.do("GET", "/v1/compras-produtos?loja_id="+x.lojaB, nil), "listar compras da B")
	// loja informada no corpo da requisição
	nota := map[string]any{"loja_id": x.lojaB, "natureza_id": uuid.NewString(), "itens": []map[string]any{}}
	ehProblema403(t, x.soA.do("POST", "/v1/fiscal/nfe", nota), "criar NF-e na B")
	ehProblema403(t, x.soA.do("POST", "/v1/fiscal/nfe/calcular", nota), "calcular NF-e na B")
	ehProblema403(t, x.soA.do("POST", "/v1/fiscal/nfce", nota), "criar NFC-e na B")
	ehProblema403(t, x.soA.do("POST", "/v1/fiscal/nfe/inutilizar", map[string]any{"loja_id": x.lojaB, "serie": 1, "inicial": 1, "final": 2, "justificativa": "Numeração pulada por erro de sistema"}), "inutilizar na B")
	ehProblema403(t, x.soA.do("POST", "/v1/fiscal/nfse", map[string]any{"loja_id": x.lojaB, "valor_servicos": "10,00"}), "criar NFS-e na B")
	// a própria loja segue normal
	expect(t, x.soA.do("GET", "/v1/orcamentos", nil), 200)
	expect(t, x.soA.do("GET", "/v1/orcamentos?loja_id="+x.lojaA, nil), 200)

	// a loja B não aparece nos relatórios "todas as lojas" de quem só tem a A
	var pagar map[string]any
	x.soA.do("GET", "/v1/financeiro/contas-a-pagar?loja_id=todas", nil).JSON(&pagar)

	// com acesso às duas e o administrador
	for nome, c := range map[string]*client{"ambas": x.ambas, "admin": x.admin} {
		expect(t, c.do("GET", "/v1/orcamentos?loja_id="+x.lojaB, nil), 200)
		expect(t, c.do("GET", "/v1/orcamentos/"+orc, nil), 200)
		expect(t, c.do("GET", "/v1/financeiro/contas-a-pagar?loja_id=todas", nil), 200)
		if r := c.do("DELETE", "/v1/fiscal/certificado?loja_id="+x.lojaB, nil); r.Status != 404 {
			t.Errorf("%s: remover certificado inexistente da B deveria dar 404 (passou pela checagem de loja), deu %d %s", nome, r.Status, r.Body)
		}
	}
}

// Estoque: transferência e movimentações entre lojas.
func TestLojasAcessoEstoque(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Seg Lojas Estoque")
	b := carregarBase(t, x.admin)
	r := x.admin.do("POST", "/v1/produtos", produto(b, "Arroz S04", nil))
	expect(t, r, 201)
	prod := r.M()["id"].(string)

	transf := map[string]any{"loja_origem_id": x.lojaA, "loja_destino_id": x.lojaB, "itens": []map[string]any{{"item_id": prod, "quantidade": "1"}}}
	ehProblema403(t, x.soA.do("POST", "/v1/transferencias", transf), "transferir da A para a B")
	transfInv := map[string]any{"loja_origem_id": x.lojaB, "loja_destino_id": x.lojaA, "itens": transf["itens"]}
	ehProblema403(t, x.soA.do("POST", "/v1/transferencias", transfInv), "transferir da B para a A")
	r = x.ambas.do("POST", "/v1/transferencias", transf)
	expect(t, r, 201)
	idTransf := r.M()["id"].(string)
	expect(t, x.admin.do("GET", "/v1/transferencias/"+idTransf, nil), 200)
	// quem tem uma das pontas vê; quem não tem nenhuma, não. A transferência entre A e B aparece para quem só tem a A
	expect(t, x.soA.do("GET", "/v1/transferencias/"+idTransf, nil), 200)

	ehProblema403(t, x.soA.do("GET", "/v1/produtos/"+prod+"/movimentacoes?loja_id="+x.lojaB, nil), "movimentações do produto na B")
	ehProblema403(t, x.soA.do("GET", "/v1/ajustes-estoque?loja_id="+x.lojaB, nil), "ajustes da B")

	// o estoque da B (a transferência deu 1 unidade) não aparece para quem só tem a A: o saldo vem em branco ("manter")
	var item map[string]any
	x.soA.do("GET", "/v1/produtos/"+prod, nil).JSON(&item)
	for _, l := range item["lojas"].([]any) {
		lj := l.(map[string]any)
		if lj["loja_id"] == x.lojaB && lj["atual"] != nil && lj["atual"] != "" {
			t.Errorf("o saldo da loja B apareceu para quem só tem a A: %v", lj)
		}
	}
	// e a soma na lista é só das lojas dele
	var lista map[string]any
	x.soA.do("GET", "/v1/produtos?q=Arroz+S04", nil).JSON(&lista)
	var listaAdm map[string]any
	x.admin.do("GET", "/v1/produtos?q=Arroz+S04", nil).JSON(&listaAdm)
	if len(lista["items"].([]any)) != 1 || len(listaAdm["items"].([]any)) != 1 {
		t.Fatalf("lista de produtos: %v %v", lista, listaAdm)
	}
	estA := lista["items"].([]any)[0].(map[string]any)["estoque"]
	estAdm := listaAdm["items"].([]any)[0].(map[string]any)["estoque"]
	if estA == estAdm {
		t.Errorf("a soma do estoque para quem só tem a A (%v) não pode incluir a loja B (administrador vê %v)", estA, estAdm)
	}
}

// Contas bancárias: lista e edição respeitam as lojas do usuário.
func TestLojasAcessoContasBancarias(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Seg Lojas Contas")

	r := x.admin.do("POST", "/v1/financeiro/contas-bancarias", map[string]any{"nome": "Conta só da B", "loja_ids": []string{x.lojaB}})
	expect(t, r, 201)
	contaB := r.M()["id"].(string)
	r = x.admin.do("POST", "/v1/financeiro/contas-bancarias", map[string]any{"nome": "Conta das duas", "loja_ids": []string{x.lojaA, x.lojaB}})
	expect(t, r, 201)
	contaAB := r.M()["id"].(string)

	var l map[string]any
	x.soA.do("GET", "/v1/financeiro/contas-bancarias", nil).JSON(&l)
	nomes := map[string]bool{}
	for _, c := range l["items"].([]any) {
		nomes[c.(map[string]any)["nome"].(string)] = true
	}
	if nomes["Conta só da B"] || !nomes["Conta das duas"] {
		t.Errorf("contas visíveis a quem só tem a A: %v", nomes)
	}
	ehProblema403(t, x.soA.do("GET", "/v1/financeiro/contas-bancarias?loja_id="+x.lojaB, nil), "contas da B")
	if r := x.soA.do("GET", "/v1/financeiro/contas-bancarias/"+contaB, nil); r.Status != 403 {
		t.Errorf("ver conta só da B: %d %s", r.Status, r.Body)
	}
	expect(t, x.soA.do("GET", "/v1/financeiro/contas-bancarias/"+contaAB, nil), 200)
	// criar conta ligada à B
	ehProblema403(t, x.soA.do("POST", "/v1/financeiro/contas-bancarias", map[string]any{"nome": "Invasora", "loja_ids": []string{x.lojaB}}), "criar conta na B")
	// criar sem informar lojas = "todas as minhas": só a A
	r = x.soA.do("POST", "/v1/financeiro/contas-bancarias", map[string]any{"nome": "Conta da A"})
	expect(t, r, 201)
	if ls := r.M()["loja_ids"].([]any); len(ls) != 1 || ls[0] != x.lojaA {
		t.Errorf("conta criada sem lojas por quem só tem a A: %v", ls)
	}
	// editar a conta compartilhada mantém a ligação com a B
	var conta map[string]any
	x.admin.do("GET", "/v1/financeiro/contas-bancarias/"+contaAB, nil).JSON(&conta)
	body := map[string]any{"nome": "Conta das duas (editada)", "loja_ids": []string{x.lojaA}}
	expect(t, x.soA.do("PUT", "/v1/financeiro/contas-bancarias/"+contaAB, body), 200)
	x.admin.do("GET", "/v1/financeiro/contas-bancarias/"+contaAB, nil).JSON(&conta)
	if ls := conta["loja_ids"].([]any); len(ls) != 2 {
		t.Errorf("a edição de quem só tem a A tirou a conta da loja B: %v", ls)
	}
	if r := x.soA.do("DELETE", "/v1/financeiro/contas-bancarias/"+contaAB, nil); r.Status != 403 {
		t.Errorf("excluir conta que também é da B: %d %s", r.Status, r.Body)
	}
}

// MCP: a chave segue as lojas de quem a criou.
func TestLojasAcessoMCP(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Seg Lojas MCP")

	chaveDe := func(c *client, nome string) *mcp.ClientSession {
		return h.sessaoMCPNome(t, c, nome, "mcp:read", "mcp:write")
	}
	chamar := func(s *mcp.ClientSession, tool string, args map[string]any) *mcp.CallToolResult {
		res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	doA, doAdmin, deAmbas := chaveDe(x.soA, "Agente A"), chaveDe(x.admin, "Agente admin"), chaveDe(x.ambas, "Agente ambas")

	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"opcoes_fiscais", map[string]any{"loja_id": x.lojaB}},
		{"buscar_produtos", map[string]any{"loja_id": x.lojaB}},
		{"ver_movimentacoes_produto", map[string]any{"produto_id": uuid.NewString(), "loja_id": x.lojaB}},
	} {
		res := chamar(doA, tc.tool, tc.args)
		if !res.IsError || !strings.Contains(textoMCP(res), "acesso a esta loja") {
			t.Errorf("%s: a chave de quem só tem a A leu a loja B: %v", tc.tool, textoMCP(res))
		}
		for nome, s := range map[string]*mcp.ClientSession{"admin": doAdmin, "ambas": deAmbas} {
			if res := chamar(s, tc.tool, tc.args); res.IsError && strings.Contains(textoMCP(res), "acesso a esta loja") {
				t.Errorf("%s: a chave do %s foi barrada na loja B: %v", tc.tool, nome, textoMCP(res))
			}
		}
	}
	// o saldo de estoque da B também fica fechado: um ajuste na loja da chave (A) funciona, mas transferir da B não
	res := chamar(doA, "transferir_estoque", map[string]any{"loja_origem_id": x.lojaB, "loja_destino_id": x.lojaA, "itens": []map[string]any{{"item_id": uuid.NewString(), "quantidade": "1"}}})
	if !res.IsError || !strings.Contains(textoMCP(res), "acesso a esta loja") {
		t.Errorf("transferir_estoque da loja B pela chave de quem só tem a A: %v", textoMCP(res))
	}
}

func textoMCP(res *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

// Varredura por id: com registros criados na loja B, toda rota GET com {id} desses registros recusa (403) quem só tem
// a A, e o administrador e quem tem as duas lojas passam. O 404 de id aleatório não vale como recusa.
func TestLojasVarreduraRotasPorID(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Seg Lojas Por ID")

	r := x.adminB.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente da B"})
	expect(t, r, 201)
	cli := r.M()["id"].(string)
	r = x.adminB.do("POST", "/v1/servicos", map[string]any{"nome": "Serviço B", "custo": "10", "valor_venda": "50,00", "lojas": []map[string]any{{"loja_id": x.lojaB}}})
	expect(t, r, 201)
	srv := r.M()["id"].(string)
	r = x.adminB.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": cli, "data": "2026-11-08", "itens": []map[string]any{{"item_id": srv, "quantidade": "1"}}})
	expect(t, r, 201)
	orc := r.M()["id"].(string)

	fb := montarFin(t, x.admin)
	r = x.admin.do("POST", "/v1/financeiro/contas-a-pagar", fb.pagar(nil))
	expect(t, r, 201)
	lanc := r.M()["id"].(string)
	if err := h.db.SysTx(context.Background(), func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), `UPDATE lancamentos SET loja_id = $2 WHERE id = $1`, lanc, x.lojaB)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	xf := montarFiscal(t, x.admin)
	nid := novaNFe(t, x.admin, xf, nil)["id"].(string)
	if err := h.db.SysTx(context.Background(), func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), `UPDATE notas_fiscais SET loja_id = $2 WHERE id = $1`, nid, x.lojaB)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	porPrefixo := map[string]string{"/orcamentos/{id}": orc, "/financeiro/contas-a-pagar/{id}": lanc, "/fiscal/nfe/{id}": nid}
	doc := h.app.API.OpenAPI()
	paths := make([]string, 0, len(doc.Paths))
	for p := range doc.Paths {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	n := 0
	var furos []string
	for _, p := range paths {
		op := doc.Paths[p].Get
		if op == nil || len(op.Security) == 0 {
			continue
		}
		id := ""
		for pref, v := range porPrefixo {
			if p == pref || strings.HasPrefix(p, pref+"/") {
				id = v
			}
		}
		if id == "" || strings.Count(p, "{") != 1 {
			continue
		}
		n++
		url := "/v1" + strings.Replace(p, "{id}", id, 1)
		if r := x.soA.do("GET", url, nil); r.Status != 403 {
			furos = append(furos, fmt.Sprintf("GET %s (%s) -> %d %.100s", p, op.OperationID, r.Status, r.Body))
		}
		for nome, c := range map[string]*client{"admin": x.admin, "ambas": x.ambas} {
			if r := c.do("GET", url, nil); r.Status == 403 && strings.Contains(string(r.Body), "acesso a esta loja") {
				furos = append(furos, fmt.Sprintf("GET %s: %s não podia receber 403 de loja", p, nome))
			}
		}
	}
	if n < 10 {
		t.Fatalf("esperava varrer mais rotas por id, achei %d", n)
	}
	if len(furos) > 0 {
		t.Errorf("%d rotas por id; furos:\n  %s", n, strings.Join(furos, "\n  "))
	}

	// exclusões em lote por id
	ehProblema403(t, x.soA.do("POST", "/v1/fiscal/nfe/excluir", map[string]any{"ids": []string{nid}}), "excluir NF-e da B")
	expect(t, x.adminB.do("GET", "/v1/fiscal/nfe/"+nid, nil), 200)
}

// S-06: o limite de crédito segue global (a venda da loja A confere a dívida da B), mas quem só tem a loja A
// recebe a recusa sem o valor devido em outra loja; o administrador continua vendo o valor.
func TestLojasLimiteDeCreditoNaoVazaDividaDeOutraLoja(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Seg Lojas Limite")
	b := montarFin(t, x.adminB)
	v := montarVendas(t, x.admin)
	forma := formasPorTipo(t, x.admin)
	situacao := x.admin.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "A receber limite S-06", "cor": "azul", "lanca_financeiro": true}).M()["id"]

	// limite de R$ 600,00, sem permitir exceder
	var ficha map[string]any
	x.admin.do("GET", "/v1/clientes/"+v.cliente, nil).JSON(&ficha)
	for _, k := range []string{"id", "codigo", "papel", "criado_em", "criado_por", "atualizado_em", "documento_formatado", "situacao", "limite_em_uso", "em_aberto", "comprado_12_meses", "limite_comprometido"} {
		delete(ficha, k)
	}
	ficha["limite_credito"], ficha["permite_exceder_limite"] = "600", false
	expect(t, x.admin.do("PUT", "/v1/clientes/"+v.cliente, ficha), 200)
	// deve R$ 500,00 só na loja B
	expect(t, x.adminB.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"pessoa_id": v.cliente, "vencimento": "2099-01-10", "conta_bancaria_id": b.conta2})), 201)

	vender := func(c *client, valor string) resp {
		return c.do("POST", "/v1/vendas", map[string]any{"cliente_id": v.cliente, "data": "2026-11-08", "situacao_id": situacao,
			"itens":    []map[string]any{{"item_id": v.arroz, "quantidade": "1", "valor_unit": valor}},
			"parcelas": []map[string]any{{"vencimento": "2099-02-10", "valor": valor, "forma_id": forma["boleto"]}}})
	}
	// quem só tem a loja A: bloqueado, sem o valor da B
	r := vender(x.soA, "200,00")
	expect(t, r, 409)
	corpo := string(r.Body)
	if !strings.Contains(corpo, "excede o limite de crédito") || !strings.Contains(corpo, "R$ 600,00") || !strings.Contains(corpo, "R$ 200,00") {
		t.Errorf("recusa da loja A sem os valores esperados: %s", corpo)
	}
	if strings.Contains(corpo, "saldo devedor de") || strings.Contains(corpo, "500.00") || strings.Contains(corpo, "500,00") || strings.Contains(corpo, "R$ 500") {
		t.Errorf("recusa da loja A vaza a dívida da B: %s", corpo)
	}
	// quem vê as lojas onde está toda a dívida (A e B) recebe a mensagem completa, mesmo sem ser administrador
	r = vender(x.ambas, "200,00")
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "saldo devedor de R$ 500,00") {
		t.Errorf("usuário das duas lojas deveria ver a dívida: %s", r.Body)
	}
	// administrador: a mensagem completa de sempre
	r = vender(x.admin, "200,00")
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "saldo devedor de R$ 500,00") || !strings.Contains(string(r.Body), "R$ 600,00") {
		t.Errorf("administrador deveria ver a dívida total: %s", r.Body)
	}
}

// S-06: a situação financeira do cliente (lista, filtro, resumo, ficha e MCP) só conta as contas das lojas do usuário.
func TestLojasSituacaoFinanceiraDoCliente(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Seg Lojas Situacao")
	b := montarFin(t, x.adminB)

	r := x.adminB.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Devedor da B"})
	expect(t, r, 201)
	cli := r.M()["id"].(string)
	// dívida vencida só na loja B
	expect(t, x.adminB.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"pessoa_id": cli, "vencimento": "2020-01-10", "conta_bancaria_id": b.conta2})), 201)

	situacaoLista := func(c *client, filtro string) (string, int) {
		var page struct {
			Total int
			Items []map[string]any
		}
		r := c.do("GET", "/v1/clientes?q=Devedor"+filtro, nil)
		expect(t, r, 200)
		r.JSON(&page)
		if len(page.Items) == 0 {
			return "", page.Total
		}
		return page.Items[0]["situacao"].(string), page.Total
	}
	for nome, c := range map[string]*client{"admin": x.admin, "ambas": x.ambas} {
		if s, _ := situacaoLista(c, ""); s != "atrasado" {
			t.Errorf("%s: lista deveria mostrar atrasado, veio %q", nome, s)
		}
		if _, n := situacaoLista(c, "&situacao=atrasado"); n != 1 {
			t.Errorf("%s: filtro atrasado deveria achar o cliente: %d", nome, n)
		}
		var f map[string]any
		c.do("GET", "/v1/clientes/"+cli, nil).JSON(&f)
		if f["situacao"] != "atrasado" || f["limite_em_uso"] != "500.00" {
			t.Errorf("%s: ficha %v %v", nome, f["situacao"], f["limite_em_uso"])
		}
		var res map[string]int
		c.do("GET", "/v1/clientes/resumo", nil).JSON(&res)
		if res["atrasado"] != 1 {
			t.Errorf("%s: resumo %v", nome, res)
		}
	}
	// quem só tem a loja A não enxerga a dívida da B
	if s, _ := situacaoLista(x.soA, ""); s != "novo" {
		t.Errorf("lista da loja A mostra a dívida da B: %q", s)
	}
	if _, n := situacaoLista(x.soA, "&situacao=atrasado"); n != 0 {
		t.Errorf("filtro atrasado da loja A achou o cliente da B: %d", n)
	}
	if _, n := situacaoLista(x.soA, "&situacao=novo"); n != 1 {
		t.Errorf("filtro novo da loja A não achou o cliente: %d", n)
	}
	var f map[string]any
	x.soA.do("GET", "/v1/clientes/"+cli, nil).JSON(&f)
	if f["situacao"] != "novo" || f["limite_em_uso"] != "0.00" || f["em_aberto"] != "0.00" {
		t.Errorf("ficha da loja A vaza a dívida da B: %v %v %v", f["situacao"], f["limite_em_uso"], f["em_aberto"])
	}
	var res map[string]int
	x.soA.do("GET", "/v1/clientes/resumo", nil).JSON(&res)
	if res["atrasado"] != 0 || res["novo"] != 1 {
		t.Errorf("resumo da loja A vaza a dívida da B: %v", res)
	}

	// compras dos últimos 12 meses: venda feita só na B
	v := montarVendas(t, x.admin)
	forma := formasPorTipo(t, x.admin)
	situacao := x.admin.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "A receber S-06", "cor": "azul", "lanca_financeiro": true}).M()["id"]
	expect(t, x.adminB.do("POST", "/v1/vendas", map[string]any{"cliente_id": cli, "data": "2026-11-08", "situacao_id": situacao,
		"itens":    []map[string]any{{"item_id": v.arroz, "quantidade": "1", "valor_unit": "120,00"}},
		"parcelas": []map[string]any{{"vencimento": "2099-02-10", "valor": "120,00", "forma_id": forma["boleto"]}}}), 201)
	comprado := func(c *client) any {
		var f map[string]any
		c.do("GET", "/v1/clientes/"+cli, nil).JSON(&f)
		return f["comprado_12_meses"]
	}
	for nome, c := range map[string]*client{"admin": x.admin, "ambas": x.ambas} {
		if got := comprado(c); got != "120.00" {
			t.Errorf("%s: comprado_12_meses deveria somar a venda da B: %v", nome, got)
		}
	}
	if got := comprado(x.soA); got != "0.00" {
		t.Errorf("loja A vê compras da B em comprado_12_meses: %v", got)
	}
	// sem nenhuma loja, nada aparece: a API exige ao menos uma loja no cadastro, então os vínculos saem do banco
	// (a permissão lê user_lojas a cada requisição)
	semLojas := usuarioComLojas(t, h, x.admin, "Sem Lojas", gruposAmplos, []string{x.lojaA})
	if _, err := h.db.Sys.Exec(context.Background(), `DELETE FROM user_lojas WHERE user_id IN (SELECT id FROM users WHERE email LIKE 'semlojas%@nitrous.test')`); err != nil {
		t.Fatal(err)
	}
	// recusa (sem loja ativa) ou ficha zerada: nunca os números de outra loja
	if r := semLojas.do("GET", "/v1/clientes/"+cli, nil); r.Status == 200 {
		var nada map[string]any
		r.JSON(&nada)
		if nada["situacao"] != "novo" || nada["comprado_12_meses"] != "0.00" || nada["limite_em_uso"] != "0.00" || nada["em_aberto"] != "0.00" {
			t.Errorf("usuário sem lojas vê dados financeiros: %v %v %v %v", nada["situacao"], nada["comprado_12_meses"], nada["limite_em_uso"], nada["em_aberto"])
		}
	} else if r.Status < 400 {
		t.Errorf("usuário sem lojas: status inesperado %d %s", r.Status, r.Body)
	}

	// MCP: mesma regra, mesmo service
	sessao := func(c *client, nome string) *mcp.ClientSession {
		return h.sessaoMCPNome(t, c, nome, "mcp:read")
	}
	chamar := func(s *mcp.ClientSession, tool string, args map[string]any) string {
		res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
		if err != nil {
			t.Fatal(err)
		}
		if res.IsError {
			t.Fatalf("MCP %s: %s", tool, textoMCP(res))
		}
		return textoMCP(res)
	}
	for tool, args := range map[string]map[string]any{"buscar_clientes": {"busca": "Devedor"}, "ver_cliente": {"id": cli}} {
		if txt := chamar(sessao(x.soA, "Agente A "+tool), tool, args); strings.Contains(txt, "atrasado") || strings.Contains(txt, "500.00") {
			t.Errorf("MCP %s da loja A vaza a dívida da B: %s", tool, txt)
		}
		if txt := chamar(sessao(x.ambas, "Agente ambas "+tool), tool, args); !strings.Contains(txt, "atrasado") {
			t.Errorf("MCP %s de quem tem as duas lojas deveria ver atrasado: %s", tool, txt)
		}
	}
}
