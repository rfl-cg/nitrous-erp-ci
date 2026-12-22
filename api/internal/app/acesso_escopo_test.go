package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
)

// PERM-05: escopo de registro (docs/modulos/permissoes-v2.md §9). Quem tem o escopo «proprio» (ou «equipe») num domínio não vê nada de
// outra pessoa por nenhum canal: lista, id (404), busca, relatório, painel, MCP e campo. Sem regra, ou fora do modo «ativo», nada muda.

// escopoCenario: dois vendedores (A e B) com dados da própria carteira, criados pelo administrador (que não é dono de nada).
type escopoCenario struct {
	h      *harness
	tenant uuid.UUID
	admin  *client
	a, b   *client
	// ids de usuário e de funcionário
	uA, uB, fA, fB uuid.UUID
	// ids dos registros de cada um
	cliA, cliB, orcA, orcB, vdA, vdB, devA, devB, lancA, lancB string
}

const marcaEscopoA, marcaEscopoB = "ZZEscopo Alfa", "ZZEscopo Beta"

func novoEscopoCenario(t *testing.T, nome string) escopoCenario {
	t.Helper()
	return novoEscopoCenarioCom(t, nome, gruposAmplos)
}

func novoEscopoCenarioCom(t *testing.T, nome string, permissoes []string) escopoCenario {
	t.Helper()
	h := setup(t)
	ctx := context.Background()
	x := escopoCenario{h: h}
	var email string
	x.admin, email = h.empresa(nome)
	x.tenant = tenantDe(t, h, email)
	x.a, _ = usuarioNoGrupo(t, h, x.admin, "Esc A", permissoes)
	x.b, _ = usuarioNoGrupo(t, h, x.admin, "Esc B", permissoes)
	for _, p := range []struct {
		nome string
		u, f *uuid.UUID
	}{{"Usuário Esc A", &x.uA, &x.fA}, {"Usuário Esc B", &x.uB, &x.fB}} {
		if err := h.db.Sys.QueryRow(ctx, `SELECT u.id, f.id FROM users u JOIN funcionarios f ON f.user_id = u.id WHERE u.nome = $1 AND u.tenant_id = $2`, p.nome, x.tenant).Scan(p.u, p.f); err != nil {
			t.Fatal(err)
		}
	}

	v := montarVendas(t, x.admin)
	forma := formasPorTipo(t, x.admin)
	dados := func(marca string, func_ uuid.UUID) (cli, orc, venda, dev, lanc string) {
		cli = novoCliente(t, x.admin, marca, map[string]any{"vendedor_id": func_.String()})
		itens := []map[string]any{{"item_id": v.arroz, "quantidade": "2", "valor_unit": "10"}}
		r := x.admin.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": cli, "vendedor_id": func_.String(), "data": "2026-11-09", "itens": itens})
		expect(t, r, 201)
		orc = r.M()["id"].(string)
		r = x.admin.do("POST", "/v1/vendas", map[string]any{"cliente_id": cli, "vendedor_id": func_.String(), "data": "2026-11-09", "itens": itens,
			"parcelas": []map[string]any{{"vencimento": "2099-01-10", "valor": "20", "forma_id": forma["boleto"]}}})
		expect(t, r, 201)
		venda = r.M()["id"].(string)
		r = x.admin.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": venda, "tipo": "devolucao", "destino": "estorno", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}})
		expect(t, r, 201)
		dev = r.M()["id"].(string)
		if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM lancamentos WHERE origem = 'venda' AND origem_id = $1 AND tipo = 'receber' ORDER BY numero LIMIT 1`, venda).Scan(&lanc); err != nil {
			t.Fatal(err)
		}
		return
	}
	x.cliA, x.orcA, x.vdA, x.devA, x.lancA = dados(marcaEscopoA, x.fA)
	x.cliB, x.orcB, x.vdB, x.devB, x.lancB = dados(marcaEscopoB, x.fB)
	return x
}

// dominiosDoCenario: os domínios que o cenário liga (Comissões entrou no lote 40: eram 5, agora 6).
var dominiosDoCenario = []acesso.Dominio{acesso.DomClientes, acesso.DomOrcamentos, acesso.DomVendas, acesso.DomDevolucoes, acesso.DomReceber, acesso.DomComissoes}

// ligar põe o módulo em modo (ativo ou sombra) e dá o nível aos domínios do cenário, ao usuário.
func (x escopoCenario) ligar(t *testing.T, modo string, usuario uuid.UUID, nivel string) {
	t.Helper()
	ctx := context.Background()
	for _, d := range dominiosDoCenario {
		if _, err := x.h.db.Sys.Exec(ctx, `INSERT INTO escopos_registro (tenant_id, sujeito_tipo, sujeito_id, dominio, operacao, nivel, papel_regra)
			VALUES ($1, 'usuario', $2, $3, '*', $4, 'concede') ON CONFLICT (tenant_id, sujeito_tipo, sujeito_id, dominio, operacao, papel_regra) DO UPDATE SET nivel = EXCLUDED.nivel`,
			x.tenant, usuario, string(d), nivel); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := x.h.db.Sys.Exec(ctx, `UPDATE acesso_config SET modo = $2::jsonb WHERE tenant_id = $1`, x.tenant,
		fmt.Sprintf(`{"clientes":%q,"vendas":%q,"financeiro":%q}`, modo, modo, modo)); err != nil {
		t.Fatal(err)
	}
}

// idsDe junta os ids do cenário de um vendedor (o que não pode aparecer no corpo de quem não é dono).
func (x escopoCenario) idsDe(quem string) []string {
	if quem == "A" {
		return []string{x.cliA, x.orcA, x.vdA, x.devA, x.lancA}
	}
	return []string{x.cliB, x.orcB, x.vdB, x.devB, x.lancB}
}

func semVazamento(t *testing.T, ctx string, corpo []byte, proibidos []string, marca string) {
	t.Helper()
	s := string(corpo)
	if strings.Contains(s, marca) {
		t.Errorf("%s: o corpo traz %q de outra pessoa: %.300s", ctx, marca, s)
	}
	for _, id := range proibidos {
		if strings.Contains(s, id) {
			t.Errorf("%s: o corpo traz o id %s de outra pessoa: %.300s", ctx, id, s)
		}
	}
}

// rotasDoEscopo: prefixos de rota dos domínios cobertos e qual registro de B fica no lugar do primeiro {id}.
func (x escopoCenario) alvoDaRota(p string) (id string, ok bool) {
	switch {
	case strings.HasPrefix(p, "/clientes/{"):
		return x.cliB, true
	case strings.HasPrefix(p, "/orcamentos/{"):
		return x.orcB, true
	case strings.HasPrefix(p, "/vendas/{"):
		return x.vdB, true
	case strings.HasPrefix(p, "/devolucoes/{"):
		return x.devB, true
	case strings.HasPrefix(p, "/financeiro/contas-a-receber/{"):
		return x.lancB, true
	}
	return "", false
}

// escopoRotasSemProva: rotas GET sob os prefixos que respondem 2xx por não serem do registro (catálogos, configuração, id de outra
// coisa). A lista só encolhe; rota nova que devolve dado de pessoa e não passa pelo escopo reprova.
var escopoRotasSemProva = map[string]bool{}

// A pessoa com escopo «proprio» não vê nada de outra por nenhuma rota GET dos domínios (lista, id, busca, relatórios, painel), nem
// pelo MCP; o administrador (sem regra) e o dono continuam vendo o que viam.
func TestAcessoVarreduraEscopo(t *testing.T) {
	x := novoEscopoCenario(t, "Escopo Varredura")
	h := x.h

	// Compatibilidade: sem regra ativa, A enxerga os dados de B exatamente como hoje (regra 11).
	r := x.a.do("GET", "/v1/clientes/"+x.cliB, nil)
	expect(t, r, 200)
	expect(t, x.a.do("GET", "/v1/vendas/"+x.vdB, nil), 200)

	x.ligar(t, "ativo", x.uA, "proprio")

	// Por id: o de B responde 404 (não confirma que existe); o próprio, 200.
	for _, c := range []struct{ rotulo, caminho, meu, dele string }{
		{"cliente", "/v1/clientes/", x.cliA, x.cliB},
		{"orçamento", "/v1/orcamentos/", x.orcA, x.orcB},
		{"venda", "/v1/vendas/", x.vdA, x.vdB},
		{"devolução", "/v1/devolucoes/", x.devA, x.devB},
		{"conta a receber", "/v1/financeiro/contas-a-receber/", x.lancA, x.lancB},
	} {
		expect(t, x.a.do("GET", c.caminho+c.meu, nil), 200)
		expect(t, x.a.do("GET", c.caminho+c.dele, nil), 404)
	}
	// escrever na de B também é 404 (editar e excluir)
	expect(t, x.a.do("DELETE", "/v1/clientes/"+x.cliB, nil), 404)
	// a venda não tem DELETE por id: a exclusão é em lote (POST /vendas/excluir). O filtro de escopo tira a venda de B do lote
	// (404, ou 200 com 0 afetadas) e ela segue existindo.
	if r := x.a.do("POST", "/v1/vendas/excluir", map[string]any{"ids": []string{x.vdB}}); r.Status != 404 && r.Status != 200 {
		t.Errorf("excluir a venda de B por A em lote: esperado 404 ou 200 sem afetadas, veio %d: %.200s", r.Status, r.Body)
	}
	expect(t, x.admin.do("GET", "/v1/vendas/"+x.vdB, nil), 200)

	// Listas e busca: só a carteira de A.
	for _, caminho := range []string{
		"/v1/clientes", "/v1/clientes?q=ZZEscopo", "/v1/orcamentos", "/v1/vendas", "/v1/devolucoes", "/v1/financeiro/contas-a-receber",
		"/v1/financeiro/contas-a-receber?q=ZZEscopo", "/v1/campo/clientes", "/v1/clientes/exportar-emails",
	} {
		r := x.a.do("GET", caminho, nil)
		expect(t, r, 200)
		semVazamento(t, caminho, r.Body, x.idsDe("B"), marcaEscopoB)
	}
	r = x.a.do("GET", "/v1/clientes?q=ZZEscopo", nil)
	if !strings.Contains(string(r.Body), x.cliA) {
		t.Errorf("a lista do próprio vendedor perdeu o cliente dele: %s", r.Body)
	}

	// Varredura: toda rota GET dos domínios, com o registro de B no lugar do id, não pode devolver 2xx; as sem id não podem trazer B.
	doc := h.app.API.OpenAPI()
	prefixos := []string{"/clientes", "/orcamentos", "/vendas", "/devolucoes", "/financeiro/contas-a-receber", "/campo/clientes", "/relatorios", "/painel", "/rotas"}
	visitadas := 0
	for _, rt := range rotasComSeguranca(doc) {
		if rt.metodo != "GET" || escopoRotasSemProva[rt.id] {
			continue
		}
		dentro := false
		for _, p := range prefixos {
			if strings.HasPrefix(rt.caminho, p) {
				dentro = true
			}
		}
		if !dentro {
			continue
		}
		req := requisicaoDaRota(h, doc, rt.metodo, rt.caminho, rt.op, x.a.token)
		alvo, comId := x.alvoDaRota(rt.caminho)
		if comId {
			primeiro := true
			caminho := reParamVarredura.ReplaceAllStringFunc(rt.caminho, func(string) string {
				if primeiro {
					primeiro = false
					return alvo
				}
				return uuid.NewString()
			})
			req.URL.Path = "/v1" + caminho
		}
		res := x.a.send(req)
		visitadas++
		if res.Status >= 500 {
			t.Errorf("%s %s (%s): %d %.200s", rt.metodo, rt.caminho, rt.id, res.Status, res.Body)
			continue
		}
		if comId && res.Status >= 200 && res.Status < 300 {
			t.Errorf("%s %s (%s) devolveu %d para o registro de outra pessoa: %.300s", rt.metodo, rt.caminho, rt.id, res.Status, res.Body)
		}
		semVazamento(t, rt.metodo+" "+rt.caminho+" ("+rt.id+")", res.Body, x.idsDe("B"), marcaEscopoB)
	}
	if visitadas < 10 {
		t.Fatalf("a varredura visitou só %d rotas: os prefixos não casaram com o OpenAPI", visitadas)
	}
	t.Logf("%d rotas GET visitadas", visitadas)

	// Relatórios (vendas, orçamentos, devoluções, aging, clientes) e painel pelo caminho real.
	for _, caminho := range []string{"/v1/relatorios", "/v1/painel"} {
		r := x.a.do("GET", caminho, nil)
		semVazamento(t, caminho, r.Body, x.idsDe("B"), marcaEscopoB)
	}

	// MCP: a chave de A (mesmo escopo da pessoa) também não vê B.
	s := h.sessaoMCPNome(t, x.a, "Agente Escopo A", "mcp:read", "mcp:write")
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"listar_contas_a_receber", map[string]any{}},
		{"listar_devolucoes", map[string]any{}},
	} {
		saida, err := chamarMCP(s, c.tool, c.args)
		if err != nil {
			t.Fatalf("%s: %v", c.tool, err)
		}
		semVazamento(t, "mcp "+c.tool, []byte(fmt.Sprint(normalizaJSON(saida))), x.idsDe("B"), marcaEscopoB)
	}
	if _, err := chamarMCP(s, "eventos_pedido", map[string]any{"etapa": "venda", "id": x.vdB}); err == nil {
		t.Error("mcp eventos_pedido: a chave de A leu o histórico da venda de B")
	}
	if _, err := chamarMCP(s, "linha_do_tempo_cliente", map[string]any{"cliente_id": x.cliB}); err == nil {
		t.Error("mcp linha_do_tempo_cliente: a chave de A leu a linha do tempo do cliente de B")
	}

	// O administrador (sem regra) e B (sem regra) seguem vendo tudo: o escopo é por pessoa.
	for _, c := range []*client{x.admin, x.b} {
		expect(t, c.do("GET", "/v1/clientes/"+x.cliA, nil), 200)
		expect(t, c.do("GET", "/v1/vendas/"+x.vdA, nil), 200)
	}
	if sessao := h.sessaoMCPNome(t, x.admin, "Agente Admin Escopo", "mcp:read"); sessao != nil {
		if _, err := chamarMCP(sessao, "linha_do_tempo_cliente", map[string]any{"cliente_id": x.cliB}); err != nil {
			t.Errorf("mcp linha_do_tempo_cliente do administrador: %v", err)
		}
	}
}

// «equipe» = a própria + a de quem a pessoa supervisiona; loja e empresa não filtram; nível «nada» esconde tudo.
func TestAcessoEscopoEquipeENiveis(t *testing.T) {
	x := novoEscopoCenario(t, "Escopo Equipe")
	sup, _ := usuarioNoGrupo(t, x.h, x.admin, "Esc Sup", gruposAmplos)
	var uSup uuid.UUID
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT id FROM users WHERE nome = 'Usuário Esc Sup' AND tenant_id = $1`, x.tenant).Scan(&uSup); err != nil {
		t.Fatal(err)
	}
	eq := criarEquipe(t, x.admin, map[string]any{"nome": "Escopo Norte"})
	expect(t, x.admin.do("POST", "/v1/equipes/"+eq+"/integrantes", map[string]any{"usuario_id": uSup.String(), "papel": "supervisor"}), 200)
	expect(t, x.admin.do("POST", "/v1/equipes/"+eq+"/integrantes", map[string]any{"usuario_id": x.uA.String(), "papel": "membro"}), 200)

	x.ligar(t, "ativo", uSup, "equipe")
	// o supervisor vê a carteira de A (subordinado), não a de B
	for _, c := range []struct{ caminho, a, b string }{
		{"/v1/clientes/", x.cliA, x.cliB}, {"/v1/orcamentos/", x.orcA, x.orcB}, {"/v1/vendas/", x.vdA, x.vdB},
		{"/v1/devolucoes/", x.devA, x.devB}, {"/v1/financeiro/contas-a-receber/", x.lancA, x.lancB},
	} {
		expect(t, sup.do("GET", c.caminho+c.a, nil), 200)
		expect(t, sup.do("GET", c.caminho+c.b, nil), 404)
	}
	r := sup.do("GET", "/v1/vendas", nil)
	expect(t, r, 200)
	semVazamento(t, "lista do supervisor", r.Body, x.idsDe("B"), marcaEscopoB)
	if !strings.Contains(string(r.Body), x.vdA) {
		t.Errorf("o supervisor não vê a venda do subordinado: %s", r.Body)
	}

	// A, só «proprio», não vê a do supervisor nem a de B; com nível «loja» volta a ver tudo (nível neutro); com «nada», nada.
	x.ligar(t, "ativo", x.uA, "proprio")
	expect(t, x.a.do("GET", "/v1/vendas/"+x.vdB, nil), 404)
	x.ligar(t, "ativo", x.uA, "loja")
	expect(t, x.a.do("GET", "/v1/vendas/"+x.vdB, nil), 200)
	x.ligar(t, "ativo", x.uA, "nada")
	expect(t, x.a.do("GET", "/v1/vendas/"+x.vdA, nil), 404)
	r = x.a.do("GET", "/v1/vendas", nil)
	expect(t, r, 200)
	semVazamento(t, "lista com nível nada", r.Body, append(x.idsDe("A"), x.idsDe("B")...), "ZZEscopo")
}

// Modo «sombra» só compara: a resposta segue a de hoje (A ainda vê B), e a divergência é contada. Modo desligado nunca consulta a regra.
func TestAcessoEscopoSombraNaoMuda(t *testing.T) {
	x := novoEscopoCenario(t, "Escopo Sombra")
	antes := int64(0)
	for _, v := range acesso.DivergenciasSombraTotal() {
		antes += v
	}
	x.ligar(t, "sombra", x.uA, "proprio")
	expect(t, x.a.do("GET", "/v1/clientes/"+x.cliB, nil), 200)
	expect(t, x.a.do("GET", "/v1/vendas/"+x.vdB, nil), 200)
	depois := int64(0)
	for _, v := range acesso.DivergenciasSombraTotal() {
		depois += v
	}
	if depois <= antes {
		t.Errorf("a sombra deveria contar a divergência do escopo (antes %d, depois %d)", antes, depois)
	}
	// modo desligado: a regra existe e é ignorada
	if _, err := x.h.db.Sys.Exec(context.Background(), `UPDATE acesso_config SET modo = '{}'::jsonb WHERE tenant_id = $1`, x.tenant); err != nil {
		t.Fatal(err)
	}
	expect(t, x.a.do("GET", "/v1/clientes/"+x.cliB, nil), 200)
}

// Isolamento entre empresas: escopos_registro tem RLS e a empresa B não lê nem altera as regras da A.
func TestIsolamentoEscopoRegistro(t *testing.T) {
	x := novoEscopoCenario(t, "Escopo Iso A")
	ctx := context.Background()
	_, emailB := x.h.empresa("Escopo Iso B")
	tenantB := tenantDe(t, x.h, emailB)
	x.ligar(t, "ativo", x.uA, "proprio")

	txEmpresa(t, x.h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
		var outras int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM escopos_registro WHERE tenant_id <> app_tenant()`).Scan(&outras); err != nil {
			return err
		}
		if outras != 0 {
			t.Fatalf("a empresa B enxerga %d regra(s) de escopo da A", outras)
		}
		if tag, err := tx.Exec(ctx, `UPDATE escopos_registro SET nivel = 'empresa' WHERE tenant_id = $1`, x.tenant); err != nil || tag.RowsAffected() != 0 {
			t.Fatalf("B alterou regra da A: %v %v", tag, err)
		}
		if tag, err := tx.Exec(ctx, `DELETE FROM escopos_registro WHERE tenant_id = $1`, x.tenant); err != nil || tag.RowsAffected() != 0 {
			t.Fatalf("B apagou regra da A: %v %v", tag, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO escopos_registro (tenant_id, sujeito_tipo, sujeito_id, dominio, nivel) VALUES ($1, 'empresa', $1, 'vendas', 'nada')`, x.tenant); err == nil {
			t.Fatal("B gravou regra com o tenant da A")
		}
		return nil
	})
	// a regra da A segue valendo para a A
	var n int
	if err := x.h.db.Sys.QueryRow(ctx, `SELECT count(*) FROM escopos_registro WHERE tenant_id = $1`, x.tenant).Scan(&n); err != nil || n != len(dominiosDoCenario) {
		t.Fatalf("as %d regras da A deveriam estar intactas: %d %v", len(dominiosDoCenario), n, err)
	}
}

// Canais laterais do registro (anexos, garantia): quem tem escopo «proprio» não lê nem lista o anexo do cliente, da venda ou da conta a
// receber de outra pessoa, e a consulta de garantia não traz a venda dela.
func TestAcessoEscopoAnexosEGarantia(t *testing.T) {
	x := novoEscopoCenario(t, "Escopo Anexos")
	x.ligar(t, "ativo", x.uA, "proprio")

	for _, c := range []struct{ entidade, meu, dele string }{
		{"cliente", x.cliA, x.cliB},
		{"pedido", x.vdA, x.vdB},
		{"pedido", x.orcA, x.orcB},
		{"lancamento", x.lancA, x.lancB},
	} {
		expect(t, x.a.do("GET", "/v1/anexos?entidade="+c.entidade+"&entidade_id="+c.meu, nil), 200)
		expect(t, x.a.do("GET", "/v1/anexos?entidade="+c.entidade+"&entidade_id="+c.dele, nil), 404)
		// quem não tem regra (o administrador) continua vendo
		expect(t, x.admin.do("GET", "/v1/anexos?entidade="+c.entidade+"&entidade_id="+c.dele, nil), 200)
	}

	r := x.a.do("GET", "/v1/garantias?q=ZZEscopo", nil)
	if r.Status == 200 {
		semVazamento(t, "/v1/garantias", r.Body, x.idsDe("B"), marcaEscopoB)
	}
}
