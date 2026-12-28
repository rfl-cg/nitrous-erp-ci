package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/acesso"
)

// PERM-06: o escopo de registro nos nove domínios restantes (docs/modulos/permissoes-v2.md §9.1): agenda, entregas, visitas, prospecção,
// carteira do CRM, compras, cotações, comissões e metas. Quem tem «proprio» num domínio não vê o registro de outra pessoa por lista nem por id.

var permsRestantes = append(append([]string{}, gruposAmplos...),
	"agenda.ver", "agenda.editar", "agenda.equipe.ver", "rotas.ver", "rotas.editar", "rotas.visitar", "prospeccao.ver", "prospeccao.editar")

type restantesCenario struct {
	h              *harness
	tenant         uuid.UUID
	admin          *client
	a, b           *client
	uA, uB, fA, fB uuid.UUID
	loja           string
	// ids dos registros de cada um (a = de A, b = de B)
	cotA, cotB, compA, compB, agA, agB, metaA, metaB     string
	entA, entB, rotaA, rotaB, prospA, prospB, cliA, cliB string
}

func novoRestantesCenario(t *testing.T, nome string) restantesCenario {
	t.Helper()
	h := setup(t)
	ctx := context.Background()
	x := restantesCenario{h: h}
	var email string
	x.admin, email = h.empresa(nome)
	x.tenant = tenantDe(t, h, email)
	x.a, x.loja = usuarioNoGrupo(t, h, x.admin, "Rst A", permsRestantes)
	x.b, _ = usuarioNoGrupo(t, h, x.admin, "Rst B", permsRestantes)
	for _, p := range []struct {
		nome string
		u, f *uuid.UUID
	}{{"Usuário Rst A", &x.uA, &x.fA}, {"Usuário Rst B", &x.uB, &x.fB}} {
		if err := h.db.Sys.QueryRow(ctx, `SELECT u.id, f.id FROM users u JOIN funcionarios f ON f.user_id = u.id WHERE u.nome = $1 AND u.tenant_id = $2`, p.nome, x.tenant).Scan(p.u, p.f); err != nil {
			t.Fatal(err)
		}
	}

	b := carregarBase(t, x.admin)
	// cotações e compras: criadas pelo próprio usuário (o dono é quem criou). O fornecedor e o produto da compra são da empresa: o
	// administrador os cria uma vez (CNPJ fora da lista que novaCotacao gira; o cadastro barra CNPJ repetido).
	fornCompra := fornecedor(t, x.admin, "12345678000195", "Rst Fornecedor")
	r := x.admin.do("POST", "/v1/produtos", produto(b, "Arroz Rst compra", nil))
	expect(t, r, 201)
	prodCompra := r.M()["id"].(string)
	var sits []map[string]any
	x.admin.do("GET", "/v1/situacoes-compra", nil).JSON(&sits)
	for _, p := range []struct {
		c         *client
		cot, comp *string
		marca     string
	}{{x.a, &x.cotA, &x.compA, "rsta"}, {x.b, &x.cotB, &x.compB, "rstb"}} {
		*p.cot = novaCotacao(t, p.c, b, p.marca+"@nitrous.test")
		r := p.c.do("POST", "/v1/compras-produtos", map[string]any{"fornecedor_id": fornCompra, "data_emissao": "2026-11-12", "situacao_id": sits[0]["id"].(string),
			"itens": []map[string]any{{"item_id": prodCompra, "quantidade": "3", "custo_unit": "10,00"}}})
		expect(t, r, 201)
		*p.comp = r.M()["id"].(string)
	}
	// agenda: cada um cria o próprio compromisso
	for _, p := range []struct {
		c  *client
		id *string
		t  string
	}{{x.a, &x.agA, "ZZRst compromisso A"}, {x.b, &x.agB, "ZZRst compromisso B"}} {
		r := p.c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": p.t, "inicio": horaAg(1, 10, 0)})
		expect(t, r, 201)
		*p.id = r.M()["id"].(string)
	}
	// metas: uma por vendedor
	x.metaA = criarMeta(t, x.admin, "2026-11", x.loja, x.fA.String(), "1000")
	x.metaB = criarMeta(t, x.admin, "2026-11", x.loja, x.fB.String(), "2000")
	// clientes da carteira (vendedor do cadastro)
	x.cliA = novoCliente(t, x.admin, "ZZRst Cliente A", map[string]any{"vendedor_id": x.fA.String()})
	x.cliB = novoCliente(t, x.admin, "ZZRst Cliente B", map[string]any{"vendedor_id": x.fB.String()})

	// entregas, rotas de visita e prospecções: SQL direto (o dono é o funcionário do registro)
	sys := h.db.Sys
	ent := func(f uuid.UUID, n int) (id string) {
		if err := sys.QueryRow(ctx, `INSERT INTO entregas (tenant_id, loja_id, numero, entregador_id) VALUES ($1, $2, $3, $4) RETURNING id`, x.tenant, x.loja, n, f).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return
	}
	x.entA, x.entB = ent(x.fA, 9001), ent(x.fB, 9002)
	rota := func(f uuid.UUID, dia string) (id string) {
		if err := sys.QueryRow(ctx, `INSERT INTO rotas_visita (tenant_id, loja_id, vendedor_id, data, nome) VALUES ($1, $2, $3, $4::date, 'ZZRst rota') RETURNING id`, x.tenant, x.loja, f, dia).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return
	}
	x.rotaA, x.rotaB = rota(x.fA, "2026-11-10"), rota(x.fB, "2026-11-10")
	prosp := func(f uuid.UUID, u uuid.UUID, nome string) (id string) {
		id = uuid.NewString()
		if _, err := sys.Exec(ctx, `INSERT INTO prospeccoes (id, tenant_id, loja_id, criado_por, nome, porte, lat, lng, foto, vendedor_id) VALUES ($1, $2, $3, $4, $5, 'P', -23.5, -46.6, '\x010203', $6)`,
			id, x.tenant, x.loja, u, nome, f); err != nil {
			t.Fatal(err)
		}
		return
	}
	x.prospA, x.prospB = prosp(x.fA, x.uA, "ZZRst Prospecto A"), prosp(x.fB, x.uB, "ZZRst Prospecto B")
	return x
}

// ligar põe todos os módulos em modo e dá o nível aos nove domínios, ao usuário.
func (x restantesCenario) ligar(t *testing.T, modo string, usuario uuid.UUID, nivel string) {
	t.Helper()
	ctx := context.Background()
	for _, d := range acesso.DominiosComEscopo() {
		if _, err := x.h.db.Sys.Exec(ctx, `INSERT INTO escopos_registro (tenant_id, sujeito_tipo, sujeito_id, dominio, operacao, nivel, papel_regra)
			VALUES ($1, 'usuario', $2, $3, '*', $4, 'concede') ON CONFLICT (tenant_id, sujeito_tipo, sujeito_id, dominio, operacao, papel_regra) DO UPDATE SET nivel = EXCLUDED.nivel`,
			x.tenant, usuario, string(d), nivel); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := x.h.db.Sys.Exec(ctx, `UPDATE acesso_config SET modo = $2::jsonb WHERE tenant_id = $1`, x.tenant, fmt.Sprintf(`{"*":%q}`, modo)); err != nil {
		t.Fatal(err)
	}
}

func (x restantesCenario) idsDeB() []string {
	return []string{x.cotB, x.compB, x.agB, x.metaB, x.entB, x.rotaB, x.prospB, x.cliB}
}

// Fora do modo «ativo» nada muda: A enxerga o que o legado deixa (lista de compras, cotações, entregas e metas é da empresa).
func TestAcessoEscopoRestantesCompatNaoMuda(t *testing.T) {
	x := novoRestantesCenario(t, "Rst Compat")
	x.ligar(t, "compat", x.uA, "proprio")
	for _, p := range []struct{ rota, id string }{
		{"/v1/cotacoes/", x.cotB}, {"/v1/compras-produtos/", x.compB}, {"/v1/entregas/", x.entB}, {"/v1/rotas-visita/", x.rotaB},
	} {
		if r := x.a.do("GET", p.rota+p.id, nil); r.Status != 200 {
			t.Errorf("compat: GET %s%s por A deveria seguir o legado (200), veio %d: %.200s", p.rota, p.id, r.Status, r.Body)
		}
	}
	r := x.a.do("GET", "/v1/metas-venda?mes=2026-11", nil)
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), x.metaB) {
		t.Errorf("compat: a lista de metas de A deveria seguir inteira (legado)")
	}
}

// Em modo «ativo» com «proprio»: o registro de B some da lista e dá 404 por id (403 em comissões), nos nove domínios.
func TestAcessoVarreduraEscopoRestantes(t *testing.T) {
	x := novoRestantesCenario(t, "Rst Ativo")
	x.ligar(t, "ativo", x.uA, "proprio")

	// por id: 404
	for _, p := range []struct{ nome, rota string }{
		{"cotação", "/v1/cotacoes/" + x.cotB}, {"compra", "/v1/compras-produtos/" + x.compB}, {"agenda", "/v1/agenda/itens/" + x.agB},
		{"entrega", "/v1/entregas/" + x.entB}, {"rota de visita", "/v1/rotas-visita/" + x.rotaB},
		{"prospecção", "/v1/campo/prospeccoes/" + x.prospB}, {"cliente do campo", "/v1/crm-campo/clientes/" + x.cliB + "/360"},
	} {
		if r := x.a.do("GET", p.rota, nil); r.Status != 404 {
			t.Errorf("%s de B por A: esperado 404, veio %d: %.200s", p.nome, r.Status, r.Body)
		}
	}
	// o próprio registro segue
	for _, p := range []struct{ nome, rota string }{
		{"cotação", "/v1/cotacoes/" + x.cotA}, {"compra", "/v1/compras-produtos/" + x.compA}, {"agenda", "/v1/agenda/itens/" + x.agA},
		{"entrega", "/v1/entregas/" + x.entA}, {"rota de visita", "/v1/rotas-visita/" + x.rotaA},
	} {
		if r := x.a.do("GET", p.rota, nil); r.Status != 200 {
			t.Errorf("%s de A por A: esperado 200, veio %d: %.200s", p.nome, r.Status, r.Body)
		}
	}
	// listas: nenhum id de B, nenhuma marca de B
	for _, rota := range []string{
		"/v1/cotacoes", "/v1/compras-produtos", "/v1/entregas", "/v1/entregas/acompanhamento", "/v1/metas-venda?mes=2026-11",
		"/v1/rotas-visita?de=2026-11-01&ate=2026-11-30", "/v1/campo/prospeccoes",
	} {
		r := x.a.do("GET", rota, nil)
		if r.Status != 200 {
			t.Errorf("GET %s por A: %d: %.200s", rota, r.Status, r.Body)
			continue
		}
		semVazamento(t, "GET "+rota, r.Body, x.idsDeB(), "ZZRst Prospecto B")
	}
	// comissões de outro vendedor: 403
	if r := x.a.do("GET", "/v1/vendas/comissoes?vendedor_id="+x.fB.String(), nil); r.Status != 403 {
		t.Errorf("comissões de B por A: esperado 403, veio %d: %.200s", r.Status, r.Body)
	}
	// o administrador (sem regra) continua vendo tudo: 200 de verdade, não «200 ou 404»
	for _, p := range []string{"/v1/cotacoes/" + x.cotB, "/v1/compras-produtos/" + x.compB, "/v1/entregas/" + x.entB, "/v1/rotas-visita/" + x.rotaB,
		"/v1/agenda/itens/" + x.agB, "/v1/campo/prospeccoes/" + x.prospB,
		"/v1/vendas/comissoes?vendedor_id=" + x.fB.String(), "/v1/metas-venda?mes=2026-11"} {
		if r := x.admin.do("GET", p, nil); r.Status != 200 {
			t.Errorf("admin GET %s: esperado 200, veio %d: %.200s", p, r.Status, r.Body)
		}
	}
	// escrita: A não exclui a compra nem a cotação de B (a exclusão em lote não alcança o que a pessoa não vê); as duas seguem de pé
	expect(t, x.a.do("POST", "/v1/compras-produtos/excluir", map[string]any{"ids": []string{x.compB}}), 404)
	expect(t, x.a.do("POST", "/v1/cotacoes/excluir", map[string]any{"ids": []string{x.cotB}}), 200) // 200 com 0 afetadas: o filtro de escopo tira a cotação do lote
	for _, p := range []string{"/v1/compras-produtos/" + x.compB, "/v1/cotacoes/" + x.cotB} {
		if r := x.admin.do("GET", p, nil); r.Status != 200 {
			t.Errorf("admin GET %s depois da exclusão de A: esperado 200 (o registro de B segue), veio %d", p, r.Status)
		}
	}
}

// A trava de escalada do alcance: quem edita o alcance de um grupo não dá um nível maior do que o seu, nem mexe em grupo cujas permissões
// não tem. O gestor aqui tem config.grupos e «só os meus» em comissões (sem vendas.comissoes.todos).
func TestAcessoEscopoRestantesSemEscalar(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("Rst Escalada")
	gestor, _ := usuarioNoGrupo(t, h, admin, "Rst Gestor", []string{"config.grupos", "vendas.comissoes.ver", "vendas.vendas.ver"})
	r := admin.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Rst Alvo", "permissoes": []string{"vendas.comissoes.ver"}})
	expect(t, r, 201)
	alvo := r.M()["id"].(string)
	rota := "/v1/grupos-acesso/" + alvo + "/escopos"
	corpo := func(nivel string) map[string]any {
		return map[string]any{"regras": []map[string]any{{"dominio": "comissoes", "operacao": "ver", "nivel": nivel}}}
	}
	// ampliar além do próprio alcance: 403
	if r := gestor.do("PUT", rota, corpo("loja")); r.Status != 403 {
		t.Errorf("gestor «proprio» dando «loja» a um grupo: esperado 403, veio %d: %.200s", r.Status, r.Body)
	}
	// o mesmo nível, ou mais estreito: vale
	expect(t, gestor.do("PUT", rota, corpo("proprio")), 200)
	expect(t, gestor.do("PUT", rota, corpo("nada")), 200)
	// o administrador pode dar «loja» (e o gestor segue sem poder tirar proveito disso)
	expect(t, admin.do("PUT", rota, corpo("loja")), 200)
	// quem não tem as permissões do grupo não mexe nele, nem para estreitar
	r = admin.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Rst Maior", "permissoes": []string{"vendas.comissoes.ver", "financeiro.pagar.ver"}})
	expect(t, r, 201)
	if r := gestor.do("PUT", "/v1/grupos-acesso/"+r.M()["id"].(string)+"/escopos", corpo("proprio")); r.Status != 403 {
		t.Errorf("gestor sem as permissões do grupo: esperado 403, veio %d: %.200s", r.Status, r.Body)
	}
}

// «equipe»: o líder enxerga os registros do integrante e continua sem ver os de fora da equipe.
func TestAcessoEscopoRestantesEquipe(t *testing.T) {
	x := novoRestantesCenario(t, "Rst Equipe")
	eq := criarEquipe(t, x.admin, map[string]any{"nome": "Equipe Rst"})
	expect(t, x.admin.do("POST", "/v1/equipes/"+eq+"/integrantes", map[string]any{"usuario_id": x.uA.String(), "papel": "supervisor"}), 200)
	expect(t, x.admin.do("POST", "/v1/equipes/"+eq+"/integrantes", map[string]any{"usuario_id": x.uB.String(), "papel": "membro"}), 200)
	x.ligar(t, "ativo", x.uA, "equipe")
	for _, p := range []string{"/v1/cotacoes/" + x.cotB, "/v1/compras-produtos/" + x.compB, "/v1/entregas/" + x.entB, "/v1/rotas-visita/" + x.rotaB} {
		if r := x.a.do("GET", p, nil); r.Status != 200 {
			t.Errorf("equipe: GET %s por A (líder): esperado 200, veio %d: %.200s", p, r.Status, r.Body)
		}
	}
	// o líder não ganha acesso ao registro de quem está fora da equipe: o admin cria um terceiro
	c, _ := usuarioNoGrupo(t, x.h, x.admin, "Rst C", permsRestantes)
	r := c.do("POST", "/v1/agenda/itens", map[string]any{"tipo": "compromisso", "titulo": "ZZRst compromisso C", "inicio": horaAg(1, 11, 0)})
	expect(t, r, 201)
	if g := x.a.do("GET", "/v1/agenda/itens/"+r.M()["id"].(string), nil); g.Status != 404 {
		t.Errorf("equipe: item de agenda de fora da equipe por A: esperado 404, veio %d", g.Status)
	}
}
