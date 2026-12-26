package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// LX-01 (com D-10 e OE-25): metas de venda por loja, mês e vendedor, e o widget «Metas» do painel.

type metaLinhaT struct {
	ID        string `json:"id"`
	Tipo      string `json:"tipo"`
	Rotulo    string `json:"rotulo"`
	Meta      string `json:"meta"`
	Realizado string `json:"realizado"`
	Pct       string `json:"pct"`
	Situacao  string `json:"situacao"`
	Comissao  string `json:"comissao"`
}

func linhasMetas(t *testing.T, r painelRes) []metaLinhaT {
	t.Helper()
	if r.Status != "ok" {
		t.Fatalf("widget metas: %s %s", r.Status, r.Mensagem)
	}
	b, _ := json.Marshal(r.Dados["linhas"])
	var l []metaLinhaT
	if err := json.Unmarshal(b, &l); err != nil {
		t.Fatal(err)
	}
	return l
}

func criarMeta(t *testing.T, c *client, mes, loja, vendedor, valor string) string {
	t.Helper()
	corpo := map[string]any{"mes": mes, "loja_id": loja, "valor": valor}
	if vendedor != "" {
		corpo["vendedor_id"] = vendedor
	}
	r := c.do("POST", "/v1/metas-venda", corpo)
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func TestMetasValidacaoEDuplicidade(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Metas Validacao")
	a := x.admin
	criarMeta(t, a, "2026-11", x.lojaA, "", "50000")
	// mesma loja e mês sem vendedor: duplicada
	r := a.do("POST", "/v1/metas-venda", map[string]any{"mes": "2026-11", "loja_id": x.lojaA, "valor": "1000"})
	expect(t, r, 422)
	for nome, corpo := range map[string]map[string]any{
		"valor zero":           {"mes": "2026-12", "loja_id": x.lojaA, "valor": "0"},
		"valor negativo":       {"mes": "2026-12", "loja_id": x.lojaA, "valor": "-5"},
		"centavos":             {"mes": "2026-12", "loja_id": x.lojaA, "valor": "10,005"},
		"mes ruim":             {"mes": "2026-13", "loja_id": x.lojaA, "valor": "10"},
		"loja inexistente":     {"mes": "2026-12", "loja_id": "00000000-0000-0000-0000-000000000001", "valor": "10"},
		"vendedor inexistente": {"mes": "2026-12", "loja_id": x.lojaA, "vendedor_id": "00000000-0000-0000-0000-000000000001", "valor": "10"},
	} {
		if r := a.do("POST", "/v1/metas-venda", corpo); r.Status != 422 && r.Status != 403 {
			t.Errorf("%s: esperava 422/403, veio %d %s", nome, r.Status, r.Body)
		}
	}
}

func TestMetasPermissoesEEscopoDeLojas(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Metas Escopo")
	soVer := usuarioComLojas(t, h, x.admin, "Metas So Ver", []string{"vendas.metas.ver", "vendas.comissoes.todos"}, []string{x.lojaA})
	semNada := usuarioComLojas(t, h, x.admin, "Metas Sem Nada", []string{"vendas.vendas.ver"}, []string{x.lojaA})
	editorA := usuarioComLojas(t, h, x.admin, "Metas Editor A", []string{"vendas.metas.ver", "vendas.metas.editar"}, []string{x.lojaA})

	idA := criarMeta(t, x.admin, "2026-11", x.lojaA, "", "50000,00")
	idB := criarMeta(t, x.admin, "2026-11", x.lojaB, "", "30000")

	// ver sem editar
	var lista []map[string]any
	r := soVer.do("GET", "/v1/metas-venda?mes=2026-11", nil)
	expect(t, r, 200)
	r.JSON(&lista)
	if len(lista) != 1 || lista[0]["id"] != idA || lista[0]["valor"] != "50000.00" || lista[0]["mes"] != "2026-11" {
		t.Fatalf("só ver, loja A: %s", r.Body)
	}
	expect(t, soVer.do("POST", "/v1/metas-venda", map[string]any{"mes": "2026-12", "loja_id": x.lojaA, "valor": "10"}), 403)
	expect(t, soVer.do("PUT", "/v1/metas-venda/"+idA, map[string]any{"mes": "2026-11", "loja_id": x.lojaA, "valor": "10"}), 403)
	expect(t, soVer.do("DELETE", "/v1/metas-venda/"+idA, nil), 403)
	expect(t, semNada.do("GET", "/v1/metas-venda", nil), 403)

	// editor da loja A: não mexe na loja B nem pede a lista dela
	expect(t, editorA.do("POST", "/v1/metas-venda", map[string]any{"mes": "2026-12", "loja_id": x.lojaB, "valor": "10"}), 403)
	expect(t, editorA.do("GET", "/v1/metas-venda?mes=2026-11&loja_id="+x.lojaB, nil), 403)
	expect(t, editorA.do("DELETE", "/v1/metas-venda/"+idB, nil), 403)
	expect(t, editorA.do("PUT", "/v1/metas-venda/"+idB, map[string]any{"mes": "2026-11", "loja_id": x.lojaA, "valor": "10"}), 403)
	// nem leva uma meta da A para a B
	expect(t, editorA.do("PUT", "/v1/metas-venda/"+idA, map[string]any{"mes": "2026-11", "loja_id": x.lojaB, "valor": "10"}), 403)

	// edita e copia
	r = editorA.do("PUT", "/v1/metas-venda/"+idA, map[string]any{"mes": "2026-11", "loja_id": x.lojaA, "valor": "60.000,50"})
	expect(t, r, 200)
	if r.M()["valor"] != "60000.50" {
		t.Fatalf("valor editado: %s", r.Body)
	}
	r = editorA.do("POST", "/v1/metas-venda/copiar", map[string]any{"de": "2026-11", "para": "2026-12"})
	expect(t, r, 200)
	if r.M()["copiadas"] != float64(1) { // só a da loja A, que o editor enxerga
		t.Fatalf("copiadas pelo editor da A: %s", r.Body)
	}
	r = x.admin.do("POST", "/v1/metas-venda/copiar", map[string]any{"de": "2026-11", "para": "2026-12"})
	expect(t, r, 200)
	if r.M()["copiadas"] != float64(1) { // a da B; a da A já existia
		t.Fatalf("copiadas pelo admin: %s", r.Body)
	}
	expect(t, x.admin.do("POST", "/v1/metas-venda/copiar", map[string]any{"de": "2026-11", "para": "2026-11"}), 422)
	r = x.admin.do("GET", "/v1/metas-venda?mes=2026-12", nil)
	r.JSON(&lista)
	if len(lista) != 2 {
		t.Fatalf("dezembro: %s", r.Body)
	}

	// excluir e 404
	expect(t, editorA.do("DELETE", "/v1/metas-venda/"+idA, nil), 204)
	expect(t, editorA.do("DELETE", "/v1/metas-venda/"+idA, nil), 404)
}

func TestMetasProgressoNoPainel(t *testing.T) {
	h := setup(t)
	x := montarPainel(t, h, "Metas Painel")
	a := x.admin
	ctx := context.Background()

	// dois vendedores: o de montarPainel (sem permissão de metas) e um novo, com permissão de ver as metas
	meu := usuarioComLojas(t, h, a, "Metas Vendedor", []string{"vendas.metas.ver", "vendas.vendas.ver", "vendas.comissoes.ver"}, []string{x.lojaA, x.lojaB})
	var meuFunc string
	if err := h.db.Sys.QueryRow(ctx, `SELECT id::text FROM funcionarios WHERE nome = 'Usuário Metas Vendedor'`).Scan(&meuFunc); err != nil {
		t.Fatal(err)
	}
	// a venda da loja A passa a ser do novo vendedor, com 10% de comissão
	if _, err := h.db.Sys.Exec(ctx, `UPDATE pedidos SET vendedor_id = $2 WHERE loja_id = $1 AND numero_venda = 901`, x.lojaA, meuFunc); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE funcionarios SET comissao_pct = 10, comissao_liberacao = 'integral' WHERE id = $1`, meuFunc); err != nil {
		t.Fatal(err)
	}

	criarMeta(t, a, "2026-11", x.lojaA, "", "40000")
	criarMeta(t, a, "2026-11", x.lojaB, "", "100000")
	criarMeta(t, a, "2026-11", x.lojaA, meuFunc, "10000")
	criarMeta(t, a, "2026-11", x.lojaA, x.funcID, "5000") // o outro vendedor, sem vendas no mês agora
	// meta de outro mês não aparece
	criarMeta(t, a, "2026-10", x.lojaA, "", "1")

	corpo := func(extra map[string]any) map[string]any {
		c := map[string]any{"de": "2026-11-01", "ate": "2026-11-30", "widgets": []any{widget("m", "metas")}}
		for k, v := range extra {
			c[k] = v
		}
		return c
	}

	// administrador: empresa, 2 lojas, 2 vendedores
	l := linhasMetas(t, painelDados(t, a, corpo(nil))["m"])
	if len(l) != 5 {
		t.Fatalf("linhas do admin: %+v", l)
	}
	por := map[string]metaLinhaT{}
	porID := map[string]metaLinhaT{}
	for _, x := range l {
		por[x.Tipo+"|"+x.Rotulo] = x
		porID[x.ID] = x
	}
	emp := por["empresa|Empresa"]
	if emp.Meta != "140000.00" || emp.Realizado != "41896.44" || emp.Pct != "29.9" {
		t.Errorf("empresa: %+v", emp)
	}
	if lj := porID[x.lojaA]; lj.Tipo != "loja" || lj.Meta != "40000.00" || lj.Realizado != "20948.22" || lj.Pct != "52.4" {
		t.Errorf("loja A: %+v", lj)
	}
	if lj := porID[x.lojaB]; lj.Tipo != "loja" || lj.Meta != "100000.00" || lj.Realizado != "20948.22" || lj.Pct != "20.9" || lj.Situacao == "atingida" {
		t.Errorf("loja B: %+v", lj)
	}
	vm := por["vendedor|Usuário Metas Vendedor"]
	if vm.Meta != "10000.00" || vm.Realizado != "20948.22" || vm.Situacao != "atingida" || vm.Comissao == "" || vm.Comissao == "0.00" {
		t.Errorf("vendedor com meta batida: %+v", vm)
	}
	vo := por["vendedor|Usuário Painel Vendedor"]
	if vo.Realizado != "0.00" || vo.Situacao == "atingida" {
		t.Errorf("outro vendedor: %+v", vo)
	}
	// a comissão do widget é a do relatório V-06
	var rel struct {
		Vendedores []struct {
			VendedorID string `json:"vendedor_id"`
			Comissao   string `json:"comissao"`
		} `json:"vendedores"`
	}
	r := a.do("GET", "/v1/vendas/comissoes?de=2026-11-01&ate=2026-11-30&loja_id=todas", nil)
	expect(t, r, 200)
	r.JSON(&rel)
	achou := false
	for _, v := range rel.Vendedores {
		if v.VendedorID == meuFunc {
			achou = true
			if v.Comissao != vm.Comissao {
				t.Errorf("comissão do widget %s difere do relatório %s", vm.Comissao, v.Comissao)
			}
		}
	}
	if !achou {
		t.Fatalf("relatório de comissões sem o vendedor: %s", r.Body)
	}

	// filtro de loja do painel
	l = linhasMetas(t, painelDados(t, a, corpo(map[string]any{"lojas": []string{x.lojaB}}))["m"])
	if len(l) != 1 || l[0].Tipo != "loja" || l[0].Realizado != "20948.22" {
		t.Errorf("só a loja B: %+v", l)
	}

	// o vendedor com «ver metas» só enxerga a própria linha (sem empresa, lojas nem o colega) e a própria comissão
	l = linhasMetas(t, painelDados(t, meu, corpo(nil))["m"])
	if len(l) != 1 || l[0].Tipo != "vendedor" || l[0].Rotulo != "Usuário Metas Vendedor" || l[0].Meta != "10000.00" || l[0].Comissao != vm.Comissao {
		t.Errorf("escopo do vendedor: %+v", l)
	}
	if got := painelDados(t, meu, corpo(nil))["m"]; got.Escopo != "proprio" {
		t.Errorf("escopo: %q", got.Escopo)
	}

	// sem a permissão: proibido, e o widget aparece bloqueado no catálogo
	if got := painelDados(t, x.vendedor, corpo(nil))["m"]; got.Status != "proibido" {
		t.Errorf("sem vendas.metas.ver: %+v", got)
	}
	var cat struct {
		Widgets []struct {
			Tipo              string `json:"tipo"`
			Liberado          bool   `json:"liberado"`
			PermissaoFaltante string `json:"permissao_faltante"`
		} `json:"widgets"`
	}
	x.vendedor.do("GET", "/v1/painel/catalogo", nil).JSON(&cat)
	vi := false
	for _, w := range cat.Widgets {
		if w.Tipo == "metas" {
			vi = true
			if w.Liberado || w.PermissaoFaltante != "vendas.metas.ver" {
				t.Errorf("catálogo sem permissão: %+v", w)
			}
		}
	}
	if !vi {
		t.Error("catálogo sem o widget metas")
	}

	// mês sem meta: vazio, sem erro
	l = linhasMetas(t, painelDados(t, a, corpo(map[string]any{"de": "2026-09-01", "ate": "2026-09-30"}))["m"])
	if len(l) != 0 {
		t.Errorf("mês sem meta: %+v", l)
	}

	// modelos prontos de gerente e vendedor trazem o widget (quando a pessoa pode vê-lo)
	var mod struct {
		Modelos []struct {
			ID    string `json:"id"`
			Itens []struct {
				Tipo string `json:"tipo"`
			} `json:"itens"`
		} `json:"modelos"`
	}
	meu.do("GET", "/v1/painel/modelos", nil).JSON(&mod)
	for _, m := range mod.Modelos {
		tem := false
		for _, it := range m.Itens {
			tem = tem || it.Tipo == "metas"
		}
		if (m.ID == "vendedor" || m.ID == "gerente") && !tem {
			t.Errorf("modelo %s sem metas", m.ID)
		}
	}
}

func TestMetasMCPIgualAoWidget(t *testing.T) {
	h := setup(t)
	x := montarPainel(t, h, "Metas MCP")
	criarMeta(t, x.admin, "2026-11", x.lojaA, "", "40000")
	// a chave mcp:read vale pelo funcionário de quem a criou (SEG-20) e não vê os outros vendedores (SEG-17): só a meta do
	// próprio funcionário do admin, com os mesmos números que o widget mostra para essa linha
	criarMeta(t, x.admin, "2026-11", x.lojaA, funcionarioProprio(t, x.admin), "10000")
	s := h.sessaoMCP(t, x.admin)
	ctx := context.Background()
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "consultar_metas", Arguments: map[string]any{"mes": "2026-11"}})
	if err != nil || res.IsError {
		t.Fatalf("consultar_metas: %v %s", err, textoMCP(res))
	}
	var out struct {
		Mes    string       `json:"mes"`
		Linhas []metaLinhaT `json:"linhas"`
	}
	if err := json.Unmarshal([]byte(textoMCP(res)), &out); err != nil {
		t.Fatal(err)
	}
	http := linhasMetas(t, painelDados(t, x.admin, map[string]any{"de": "2026-11-01", "ate": "2026-11-30", "widgets": []any{widget("m", "metas")}})["m"])
	var daLoja, doAdmin *metaLinhaT
	for i := range http {
		switch http[i].Tipo { // o id da linha do widget não é o id da meta
		case "vendedor":
			doAdmin = &http[i]
		case "loja":
			daLoja = &http[i]
		}
	}
	if len(http) != 2 || daLoja == nil || doAdmin == nil || daLoja.Realizado != "20948.22" {
		t.Fatalf("o widget (admin vê todos) deveria ter a meta da loja e a do admin: %+v", http)
	}
	if out.Mes != "2026-11" || len(out.Linhas) != 1 || out.Linhas[0] != *doAdmin {
		t.Errorf("MCP %+v difere da linha do HTTP %+v", out, *doAdmin)
	}
	// mês inválido: erro de ferramenta
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "consultar_metas", Arguments: map[string]any{"mes": "novembro"}})
	if !res.IsError {
		t.Errorf("mês inválido devia falhar: %s", textoMCP(res))
	}
}

func TestIsolamentoMetas(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Metas Iso A")
	bc, _ := h.empresa("Metas Iso B")
	var meA map[string]any
	a.do("GET", "/v1/auth/me", nil).JSON(&meA)
	lojaA := meA["loja_atual"].(map[string]any)["id"].(string)
	id := criarMeta(t, a, "2026-11", lojaA, "", "1000")

	var lista []map[string]any
	bc.do("GET", "/v1/metas-venda?mes=2026-11", nil).JSON(&lista)
	if len(lista) != 0 {
		t.Fatal("B viu metas da A")
	}
	expect(t, bc.do("DELETE", "/v1/metas-venda/"+id, nil), 404)
	expect(t, bc.do("PUT", "/v1/metas-venda/"+id, map[string]any{"mes": "2026-11", "loja_id": lojaA, "valor": "5"}), 422) // a loja da A nem existe para a B
	// B não cria meta com a loja da A
	if r := bc.do("POST", "/v1/metas-venda", map[string]any{"mes": "2026-11", "loja_id": lojaA, "valor": "5"}); r.Status != 403 && r.Status != 422 {
		t.Errorf("loja alheia: %d %s", r.Status, r.Body)
	}

	// a FK composta barra a loja de outra empresa e o RLS esconde as linhas
	ctx := context.Background()
	var tenantB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Metas Iso B'`).Scan(&tenantB)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO metas_venda (id, tenant_id, loja_id, mes, valor) VALUES (gen_random_uuid(), $1, $2, '2026-11-01', 1)`, tenantB, lojaA)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM metas_venda`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("RLS falhou em metas_venda: %d linhas sem tenant", n)
	}
}

// Quem vê metas mas não vê as comissões de todos só recebe as metas do próprio funcionário (lista, widget e mensagem).
func TestMetasListaSoDoProprioSemComissoesTodos(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Metas Proprio")
	ctx := context.Background()
	vend := usuarioComLojas(t, h, x.admin, "Metas Proprio Vend", []string{"vendas.metas.ver"}, []string{x.lojaA})
	gerente := usuarioComLojas(t, h, x.admin, "Metas Proprio Ger", []string{"vendas.metas.ver", "vendas.comissoes.todos"}, []string{x.lojaA})
	var meu, colega string
	if err := h.db.Sys.QueryRow(ctx, `SELECT id::text FROM funcionarios WHERE nome = 'Usuário Metas Proprio Vend'`).Scan(&meu); err != nil {
		t.Fatal(err)
	}
	if err := h.db.Sys.QueryRow(ctx, `SELECT id::text FROM funcionarios WHERE nome = 'Usuário Metas Proprio Ger'`).Scan(&colega); err != nil {
		t.Fatal(err)
	}
	criarMeta(t, x.admin, "2026-11", x.lojaA, "", "50000")
	idMeu := criarMeta(t, x.admin, "2026-11", x.lojaA, meu, "7000")
	criarMeta(t, x.admin, "2026-11", x.lojaA, colega, "9000")

	var lista []map[string]any
	r := vend.do("GET", "/v1/metas-venda?mes=2026-11", nil)
	expect(t, r, 200)
	r.JSON(&lista)
	if len(lista) != 1 || lista[0]["id"] != idMeu {
		t.Fatalf("o vendedor só vê a própria meta: %s", r.Body)
	}
	r = gerente.do("GET", "/v1/metas-venda?mes=2026-11", nil)
	r.JSON(&lista)
	if len(lista) != 3 {
		t.Fatalf("quem vê as comissões de todos vê tudo: %s", r.Body)
	}

	// sem funcionário ligado: lista vazia no HTTP e mensagem clara no widget
	if _, err := h.db.Sys.Exec(ctx, `UPDATE funcionarios SET user_id = NULL WHERE id = $1`, meu); err != nil {
		t.Fatal(err)
	}
	r = vend.do("GET", "/v1/metas-venda?mes=2026-11", nil)
	expect(t, r, 200)
	r.JSON(&lista)
	if len(lista) != 0 {
		t.Fatalf("sem funcionário ligado: %s", r.Body)
	}
	got := painelDados(t, vend, map[string]any{"de": "2026-11-01", "ate": "2026-11-30", "widgets": []any{widget("m", "metas")}})["m"]
	if got.Status != "ok" || !strings.Contains(got.Mensagem, "Ver comissões de todos") {
		t.Errorf("mensagem do widget sem vínculo: %+v", got)
	}
}

// Devoluções e trocas concluídas no mês abatem o «realizado» da meta, como abatem a base da comissão.
func TestMetasRealizadoAbateDevolucoes(t *testing.T) {
	h := setup(t)
	x := montarPainel(t, h, "Metas Devolucao")
	ctx := context.Background()
	criarMeta(t, x.admin, "2026-11", x.lojaA, "", "40000")
	criarMeta(t, x.admin, "2026-11", x.lojaA, x.funcID, "10000")
	var pedido string
	if err := h.db.Sys.QueryRow(ctx, `SELECT id::text FROM pedidos WHERE loja_id = $1 AND numero_venda = 901`, x.lojaA).Scan(&pedido); err != nil {
		t.Fatal(err)
	}
	devolver := func(codigo int, valor, quando string) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO devolucoes(id,tenant_id,loja_id,codigo,pedido_id,tipo,destino,situacao,valor,created_at)
			SELECT gen_random_uuid(),tenant_id,loja_id,$2,id,'devolucao','estorno','concluida',$3::numeric,$4::timestamptz FROM pedidos WHERE id = $1`, pedido, codigo, valor, quando); err != nil {
			t.Fatal(err)
		}
	}
	corpo := map[string]any{"de": "2026-11-01", "ate": "2026-11-30", "widgets": []any{widget("m", "metas")}}
	realizados := func() (loja, vendedor string) {
		for _, l := range linhasMetas(t, painelDados(t, x.admin, corpo)["m"]) {
			switch l.Tipo {
			case "loja":
				loja = l.Realizado
			case "vendedor":
				vendedor = l.Realizado
			}
		}
		return
	}
	if l, v := realizados(); l != "20948.22" || v != "20948.22" {
		t.Fatalf("sem devolução: loja %s vendedor %s", l, v)
	}
	devolver(1, "5000.00", "2026-11-10T12:00:00Z")
	if l, v := realizados(); l != "15948.22" || v != "15948.22" {
		t.Fatalf("devolução parcial: loja %s vendedor %s", l, v)
	}
	devolver(2, "15948.22", "2026-11-12T12:00:00Z") // devolução total (soma = valor da venda)
	if l, v := realizados(); l != "0.00" || v != "0.00" {
		t.Fatalf("devolução total: loja %s vendedor %s", l, v)
	}
	// devolução de outro mês não mexe em novembro
	devolver(3, "100.00", "2026-12-02T12:00:00Z")
	if l, _ := realizados(); l != "0.00" {
		t.Fatalf("devolução de dezembro: loja %s", l)
	}
}
