package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/notificacoes"
)

// EST-08: lista de espera do produto. A detecção roda no motor de tempo (eventos.RodarEspera), com o pool nitrous_sys de verdade;
// os dados são preparados e conferidos pelo superusuário.

type cenarioEspera struct {
	h        *harness
	x        cenarioLojas
	b        base
	tenant   uuid.UUID
	admin    uuid.UUID
	soA      uuid.UUID
	cliente  string
	clienteB string
}

func novoCenarioEspera(t *testing.T, h *harness, nome string) cenarioEspera {
	t.Helper()
	e := cenarioEspera{h: h, x: novoCenarioLojas(t, h, nome)}
	e.b = carregarBase(t, e.x.admin)
	ctx := context.Background()
	if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM tenants WHERE nome = $1`, nome).Scan(&e.tenant); err != nil {
		t.Fatal(err)
	}
	if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM users WHERE tenant_id = $1 AND nome = 'Admin ' || $2`, e.tenant, nome).Scan(&e.admin); err != nil {
		t.Fatal(err)
	}
	if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM users WHERE tenant_id = $1 AND nome = 'Usuário So A'`, e.tenant).Scan(&e.soA); err != nil {
		t.Fatal(err)
	}
	r := e.x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Maria da Espera"})
	expect(t, r, 201)
	e.cliente = r.M()["id"].(string)
	r = e.x.admin.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "João da Espera"})
	expect(t, r, 201)
	e.clienteB = r.M()["id"].(string)
	return e
}

// produtoSemSaldo cria um produto com saldo zero na loja A.
func (e cenarioEspera) produtoSemSaldo(t *testing.T, nome string) string {
	t.Helper()
	r := e.x.admin.do("POST", "/v1/produtos", produto(e.b, nome, map[string]any{"lojas": []map[string]any{{"loja_id": e.b.loja, "minimo": "0", "maximo": "100", "atual": "0"}}}))
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func (e cenarioEspera) saldoPara(t *testing.T, item string, qtd string) {
	t.Helper()
	if _, err := e.h.db.Sys.Exec(context.Background(), `UPDATE item_lojas SET atual = $3::numeric WHERE item_id = $1 AND loja_id = $2`, item, e.b.loja, qtd); err != nil {
		t.Fatal(err)
	}
}

func (e cenarioEspera) rodar(t *testing.T) {
	t.Helper()
	if _, err := e.h.app.Estoque.RodarEspera(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (e cenarioEspera) anotar(t *testing.T, c *client, cliente, item, qtd string, extra map[string]any) string {
	t.Helper()
	corpo := map[string]any{"cliente_id": cliente, "item_id": item, "quantidade": qtd}
	for k, v := range extra {
		corpo[k] = v
	}
	r := c.do("POST", "/v1/lista-espera", corpo)
	expect(t, r, 201)
	if r.M()["status"] != "aberta" {
		t.Fatalf("a anotação nasce aberta: %s", r.Body)
	}
	return r.M()["id"].(string)
}

func (e cenarioEspera) status(t *testing.T, id string) string {
	t.Helper()
	var s string
	if err := e.h.db.Sys.QueryRow(context.Background(), `SELECT status FROM lista_espera_itens WHERE id = $1`, id).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func (e cenarioEspera) tarefas(t *testing.T, dono uuid.UUID) int {
	return contar(t, e.h, `SELECT count(*) FROM agenda_itens WHERE tenant_id = $1 AND dono_id = $2 AND tipo = 'tarefa' AND titulo LIKE 'Ligar para%está disponível'`, e.tenant, dono)
}

func (e cenarioEspera) sinos(t *testing.T, dono uuid.UUID) int {
	return contar(t, e.h, `SELECT count(*) FROM notificacoes WHERE tenant_id = $1 AND user_id = $2 AND aviso = $3`, e.tenant, dono, notificacoes.ListaEspera)
}

func TestListaEsperaAvisaUmaVez(t *testing.T) {
	h := setup(t)
	e := novoCenarioEspera(t, h, "Espera Avisa")
	p := e.produtoSemSaldo(t, "Furadeira de Impacto")
	id := e.anotar(t, e.x.admin, e.cliente, p, "5", map[string]any{"observacao": "Prefere a azul"})

	// sem saldo, e com saldo menor que a quantidade, não avisa
	e.rodar(t)
	e.saldoPara(t, p, "3")
	e.rodar(t)
	if s := e.status(t, id); s != "aberta" || e.tarefas(t, e.admin) != 0 || e.sinos(t, e.admin) != 0 {
		t.Fatalf("saldo menor que a quantidade não avisa: %s", s)
	}

	// o saldo cobre: avisada, uma tarefa na Agenda do vendedor e um aviso no sino
	e.saldoPara(t, p, "5")
	e.rodar(t)
	if s := e.status(t, id); s != "avisada" {
		t.Fatalf("status: %s", s)
	}
	if n := e.tarefas(t, e.admin); n != 1 {
		t.Fatalf("tarefas: %d", n)
	}
	if n := e.sinos(t, e.admin); n != 1 {
		t.Fatalf("avisos no sino: %d", n)
	}
	var titulo, descricao string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT titulo, descricao FROM agenda_itens WHERE tenant_id = $1 AND tipo = 'tarefa' AND titulo LIKE 'Ligar para%está disponível'`, e.tenant).Scan(&titulo, &descricao); err != nil {
		t.Fatal(err)
	}
	if titulo != "Ligar para Maria da Espera: o produto Furadeira de Impacto está disponível" || !strings.Contains(descricao, "Prefere a azul") {
		t.Fatalf("tarefa: %q / %q", titulo, descricao)
	}
	// a tarefa aparece na Agenda e o aviso, no sino
	achou := false
	for _, it := range agendaDe(t, e.x.admin, "de="+diaRelogio(0)+"&ate="+diaRelogio(1)).Itens {
		achou = achou || it.Tipo == "tarefa" && strings.HasPrefix(it.Titulo, "Ligar para Maria da Espera")
	}
	if !achou {
		t.Fatal("a tarefa não apareceu na Agenda")
	}
	var sino struct{ Items []map[string]any }
	e.x.admin.do("GET", "/v1/notificacoes", nil).JSON(&sino)
	achou = false
	for _, n := range sino.Items {
		achou = achou || n["aviso"] == notificacoes.ListaEspera
	}
	if !achou {
		t.Fatalf("o aviso não apareceu no sino: %+v", sino.Items)
	}

	// rodar de novo não duplica, nem depois de o saldo mudar
	e.rodar(t)
	e.saldoPara(t, p, "9")
	e.rodar(t)
	if e.tarefas(t, e.admin) != 1 || e.sinos(t, e.admin) != 1 {
		t.Fatal("avisou mais de uma vez")
	}

	// «Já avisei» só depois de avisada; depois some das ações
	r := e.x.admin.do("POST", "/v1/lista-espera/"+id+"/avisei", nil)
	expect(t, r, 200)
	if r.M()["status"] != "atendida" {
		t.Fatalf("avisei: %s", r.Body)
	}
	expect(t, e.x.admin.do("POST", "/v1/lista-espera/"+id+"/avisei", nil), 409)
	expect(t, e.x.admin.do("POST", "/v1/lista-espera/"+id+"/cancelar", nil), 409)
}

func TestListaEsperaCanceladaNaoAvisa(t *testing.T) {
	h := setup(t)
	e := novoCenarioEspera(t, h, "Espera Cancela")
	p := e.produtoSemSaldo(t, "Serra Circular")
	id := e.anotar(t, e.x.admin, e.cliente, p, "2", nil)
	// o mesmo cliente não entra duas vezes aberto
	rdup := e.x.admin.do("POST", "/v1/lista-espera", map[string]any{"cliente_id": e.cliente, "item_id": p, "quantidade": "1"})
	expect(t, rdup, 409)
	if !strings.Contains(string(rdup.Body), "Este cliente já está na lista de espera deste produto nesta loja.") {
		t.Fatalf("mensagem do conflito mudou: %s", rdup.Body)
	}
	expect(t, e.x.admin.do("POST", "/v1/lista-espera/"+id+"/avisei", nil), 409) // ainda não chegou
	r := e.x.admin.do("POST", "/v1/lista-espera/"+id+"/cancelar", nil)
	expect(t, r, 200)
	if r.M()["status"] != "cancelada" {
		t.Fatalf("cancelar: %s", r.Body)
	}
	e.saldoPara(t, p, "10")
	e.rodar(t)
	if s := e.status(t, id); s != "cancelada" || e.tarefas(t, e.admin) != 0 || e.sinos(t, e.admin) != 0 {
		t.Fatalf("cancelada não avisa: %s", s)
	}
	// depois de cancelada o cliente pode voltar à lista
	e.anotar(t, e.x.admin, e.cliente, p, "1", nil)
}

func TestListaEsperaValidaOQueAnota(t *testing.T) {
	h := setup(t)
	e := novoCenarioEspera(t, h, "Espera Valida")
	p := e.produtoSemSaldo(t, "Lixadeira")
	expect(t, e.x.admin.do("POST", "/v1/lista-espera", map[string]any{"cliente_id": e.cliente, "item_id": p, "quantidade": "0"}), 422)
	expect(t, e.x.admin.do("POST", "/v1/lista-espera", map[string]any{"cliente_id": e.cliente, "item_id": p, "quantidade": "abc"}), 422)
	expect(t, e.x.admin.do("POST", "/v1/lista-espera", map[string]any{"cliente_id": uuid.NewString(), "item_id": p, "quantidade": "1"}), 422)
	expect(t, e.x.admin.do("POST", "/v1/lista-espera", map[string]any{"cliente_id": e.cliente, "item_id": uuid.NewString(), "quantidade": "1"}), 422)
	expect(t, e.x.admin.do("POST", "/v1/lista-espera", map[string]any{"cliente_id": e.cliente, "item_id": p, "quantidade": "1", "vendedor_id": uuid.NewString()}), 422)
	// produto inativo não entra
	inativo := e.produtoSemSaldo(t, "Produto Inativo")
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE itens SET ativo = false WHERE id = $1`, inativo); err != nil {
		t.Fatal(err)
	}
	expect(t, e.x.admin.do("POST", "/v1/lista-espera", map[string]any{"cliente_id": e.cliente, "item_id": inativo, "quantidade": "1"}), 422)
	// serviço não entra
	r := e.x.admin.do("POST", "/v1/servicos", map[string]any{"nome": "Instalação", "custo": "10", "valor_venda": "50,00", "lojas": []map[string]any{{"loja_id": e.b.loja}}})
	expect(t, r, 201)
	expect(t, e.x.admin.do("POST", "/v1/lista-espera", map[string]any{"cliente_id": e.cliente, "item_id": r.M()["id"], "quantidade": "1"}), 422)
}

func TestListaEsperaVendedorSemAcessoALojaNaoRecebe(t *testing.T) {
	h := setup(t)
	e := novoCenarioEspera(t, h, "Espera Acesso")
	p := e.produtoSemSaldo(t, "Parafusadeira")
	// o vendedor só tem a loja B, mas a espera é da loja A (o administrador anota por ele)
	if _, err := h.db.Sys.Exec(context.Background(), `DELETE FROM user_lojas WHERE user_id = $1`, e.soA); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO user_lojas (tenant_id, user_id, loja_id) VALUES ($1, $2, $3)`, e.tenant, e.soA, e.x.lojaB); err != nil {
		t.Fatal(err)
	}
	id := e.anotar(t, e.x.admin, e.cliente, p, "1", map[string]any{"vendedor_id": e.soA.String()})
	e.saldoPara(t, p, "4")
	e.rodar(t)
	if s := e.status(t, id); s != "aberta" || e.tarefas(t, e.soA) != 0 || e.sinos(t, e.soA) != 0 {
		t.Fatalf("vendedor sem acesso à loja não recebe: %s", s)
	}
	// com o acesso devolvido, a espera ainda aberta é avisada
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO user_lojas (tenant_id, user_id, loja_id) VALUES ($1, $2, $3)`, e.tenant, e.soA, e.b.loja); err != nil {
		t.Fatal(err)
	}
	e.rodar(t)
	if s := e.status(t, id); s != "avisada" || e.tarefas(t, e.soA) != 1 || e.sinos(t, e.soA) != 1 {
		t.Fatalf("com acesso deveria avisar: %s", s)
	}
}

func TestListaEsperaListaEFiltros(t *testing.T) {
	h := setup(t)
	e := novoCenarioEspera(t, h, "Espera Lista")
	p1, p2 := e.produtoSemSaldo(t, "Item Um"), e.produtoSemSaldo(t, "Item Dois")
	e.anotar(t, e.x.admin, e.cliente, p1, "1", nil)
	e.anotar(t, e.x.admin, e.clienteB, p1, "2", nil)
	e.anotar(t, e.x.admin, e.cliente, p2, "3", nil)
	total := func(q string) int {
		var l struct{ Total int }
		r := e.x.admin.do("GET", "/v1/lista-espera?"+q, nil)
		expect(t, r, 200)
		r.JSON(&l)
		return l.Total
	}
	if n := total(""); n != 3 {
		t.Fatalf("total: %d", n)
	}
	if n := total("item_id=" + p1); n != 2 {
		t.Fatalf("por produto: %d", n)
	}
	if n := total("cliente_id=" + e.cliente); n != 2 {
		t.Fatalf("por cliente: %d", n)
	}
	if n := total("vendedor_id=" + e.admin.String()); n != 3 {
		t.Fatalf("por vendedor: %d", n)
	}
	if n := total("status=avisada"); n != 0 {
		t.Fatalf("por status: %d", n)
	}
	// quem só tem a loja A não consulta a loja B
	ehProblema403(t, e.x.soA.do("GET", "/v1/lista-espera?loja_id="+e.x.lojaB, nil), "lista da loja B")
	expect(t, e.x.soA.do("GET", "/v1/lista-espera", nil), 200)
}

func TestMCPListaEspera(t *testing.T) {
	h := setup(t)
	e := novoCenarioEspera(t, h, "Espera MCP")
	p := e.produtoSemSaldo(t, "Martelo")
	s := h.sessaoMCP(t, e.x.admin, "mcp:read", "mcp:write")
	ctx := context.Background()
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "anotar_lista_espera", Arguments: map[string]any{"cliente_id": e.cliente, "produto_id": p, "quantidade": "2"}})
	if res.IsError || !strings.Contains(textoMCP(res), `"status":"aberta"`) {
		t.Fatalf("anotar_lista_espera: %s", textoMCP(res))
	}
	// sem vendedor_id, quem recebe é o criador da chave (o id do usuário, não outro campo do principal)
	if !strings.Contains(textoMCP(res), `"vendedor_id":"`+e.admin.String()+`"`) {
		t.Fatalf("o vendedor padrão da chave deveria ser o criador: %s", textoMCP(res))
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "listar_lista_espera", Arguments: map[string]any{"produto_id": p}})
	if res.IsError || !strings.Contains(textoMCP(res), "Maria da Espera") {
		t.Fatalf("listar_lista_espera: %s", textoMCP(res))
	}
}

func TestIsolamentoListaEspera(t *testing.T) {
	h := setup(t)
	a := novoCenarioEspera(t, h, "Espera Iso A")
	b := novoCenarioEspera(t, h, "Espera Iso B")
	p := a.produtoSemSaldo(t, "Produto da A")
	id := a.anotar(t, a.x.admin, a.cliente, p, "1", nil)

	var lista struct{ Total int }
	b.x.admin.do("GET", "/v1/lista-espera", nil).JSON(&lista)
	if lista.Total != 0 {
		t.Fatal("B viu a lista da A")
	}
	expect(t, b.x.admin.do("POST", "/v1/lista-espera/"+id+"/cancelar", nil), 404)
	expect(t, b.x.admin.do("POST", "/v1/lista-espera/"+id+"/avisei", nil), 404)
	// B não anota com cliente, produto ou vendedor da A
	expect(t, b.x.admin.do("POST", "/v1/lista-espera", map[string]any{"cliente_id": a.cliente, "item_id": p, "quantidade": "1"}), 422)
	expect(t, b.x.admin.do("POST", "/v1/lista-espera", map[string]any{"cliente_id": b.cliente, "item_id": p, "quantidade": "1"}), 422)
	expect(t, b.x.admin.do("POST", "/v1/lista-espera", map[string]any{"cliente_id": b.cliente, "item_id": b.produtoSemSaldo(t, "Produto da B"), "quantidade": "1", "vendedor_id": a.admin.String()}), 422)
	// uma rodada avisa só a espera de quem tem o saldo, na empresa dela
	a.saldoPara(t, p, "9")
	b.rodar(t)
	if s := a.status(t, id); s != "avisada" {
		t.Fatalf("a rodada avisa a empresa que tem saldo: %s", s)
	}
	if b.tarefas(t, a.admin) != 0 || b.sinos(t, a.admin) != 0 || a.tarefas(t, b.admin) != 0 {
		t.Fatal("aviso vazou entre empresas")
	}

	ctx := context.Background()
	// o papel da aplicação, sem empresa, não enxerga nenhuma linha
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM lista_espera_itens`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("lista_espera_itens sem empresa: %d %v", n, err)
	}
	// a FK composta barra cliente, produto e loja de outra empresa
	for _, col := range []struct{ nome, valor string }{{"cliente_id", a.cliente}, {"item_id", p}} {
		cli, item := b.cliente, b.produtoSemSaldo(t, "Outro da B")
		if col.nome == "cliente_id" {
			cli = col.valor
		} else {
			item = col.valor
		}
		_, err := h.db.Sys.Exec(ctx, `INSERT INTO lista_espera_itens (id, tenant_id, cliente_id, item_id, loja_id, quantidade, vendedor_id)
			VALUES (gen_random_uuid(), $1, $2, $3, $4, 1, $5)`, b.tenant, cli, item, b.b.loja, b.admin)
		if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
			t.Fatalf("a FK composta (%s) deveria barrar: %v", col.nome, err)
		}
	}
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO lista_espera_itens (id, tenant_id, cliente_id, item_id, loja_id, quantidade, vendedor_id)
		VALUES (gen_random_uuid(), $1, $2, $3, $4, 1, $5)`, b.tenant, b.cliente, b.produtoSemSaldo(t, "Terceiro da B"), a.b.loja, b.admin)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("a FK composta (loja_id) deveria barrar: %v", err)
	}
}

// A tarefa na Agenda sai sempre; o aviso no sino só chega a quem o grupo de acesso deixa ver (permissão do tipo no catálogo).
func TestListaEsperaSinoSoParaQuemTemPermissao(t *testing.T) {
	h := setup(t)
	e := novoCenarioEspera(t, h, "Espera Permissao")
	usuarioComLojas(t, h, e.x.admin, "Sem Perm", []string{"agenda.ver", "agenda.editar"}, []string{e.x.lojaA})
	var semPerm uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM users WHERE tenant_id = $1 AND nome = 'Usuário Sem Perm'`, e.tenant).Scan(&semPerm); err != nil {
		t.Fatal(err)
	}
	p := e.produtoSemSaldo(t, "Plaina")
	id := e.anotar(t, e.x.admin, e.cliente, p, "1", map[string]any{"vendedor_id": semPerm.String()})
	e.saldoPara(t, p, "2")
	e.rodar(t)
	if s := e.status(t, id); s != "avisada" || e.tarefas(t, semPerm) != 1 {
		t.Fatalf("a tarefa deveria sair: %s", s)
	}
	if n := e.sinos(t, semPerm); n != 0 {
		t.Fatalf("sem a permissão do tipo não há aviso no sino: %d", n)
	}
}
