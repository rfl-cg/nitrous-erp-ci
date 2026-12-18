package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/db"
)

// PERM-04: equipes em árvore (docs/modulos/permissoes-v2.md §5.3).

func criarEquipe(t *testing.T, c *client, corpo map[string]any) string {
	t.Helper()
	r := c.do("POST", "/v1/equipes", corpo)
	expect(t, r, 201)
	return r.M()["id"].(string)
}

// usuarioDeEquipe cria um usuário (grupo próprio, sem permissões de equipe) e devolve o id dele em users.
func usuarioDeEquipe(t *testing.T, h *harness, admin *client, tenant uuid.UUID, nome string, perms []string) (*client, uuid.UUID) {
	t.Helper()
	c, _ := usuarioNoGrupo(t, h, admin, nome, perms)
	var id uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM users WHERE nome = $1 AND tenant_id = $2`, "Usuário "+nome, tenant).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return c, id
}

func fecho(t *testing.T, h *harness, anc, desc string) (profundidade int, existe bool) {
	t.Helper()
	err := h.db.Sys.QueryRow(context.Background(), `SELECT profundidade FROM equipes_fecho WHERE ancestral_id = $1 AND descendente_id = $2`, anc, desc).Scan(&profundidade)
	if err == pgx.ErrNoRows {
		return 0, false
	}
	if err != nil {
		t.Fatal(err)
	}
	return profundidade, true
}

func versaoDe(r resp) string { return r.M()["atualizado_em"].(string) }

// A árvore mantém o fecho sozinha (inclusive ao mover uma subárvore) e recusa o ciclo, pela API e pelo gatilho do banco.
func TestEquipesArvoreFechoECiclo(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	admin, email := h.empresa("Equipes Arvore")
	tenant := tenantDe(t, h, email)

	norte := criarEquipe(t, admin, map[string]any{"nome": "Norte"})
	rota := criarEquipe(t, admin, map[string]any{"nome": "Rota 1", "pai_id": norte})
	loja := criarEquipe(t, admin, map[string]any{"nome": "Balcão", "pai_id": rota})
	sul := criarEquipe(t, admin, map[string]any{"nome": "Sul"})

	for _, c := range []struct {
		anc, desc string
		prof      int
	}{{norte, norte, 0}, {norte, rota, 1}, {norte, loja, 2}, {rota, loja, 1}, {rota, rota, 0}} {
		if p, ok := fecho(t, h, c.anc, c.desc); !ok || p != c.prof {
			t.Fatalf("fecho %s→%s: existe=%v profundidade=%d (esperava %d)", c.anc, c.desc, ok, p, c.prof)
		}
	}
	if _, ok := fecho(t, h, sul, loja); ok {
		t.Fatal("Sul não pode ser ancestral do Balcão")
	}

	// nome repetido (sem olhar maiúsculas) é erro de campo
	r := admin.do("POST", "/v1/equipes", map[string]any{"nome": " norte "})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "nome") {
		t.Fatalf("o erro deveria apontar o campo nome: %s", r.Body)
	}

	// ciclos: a equipe dentro dela mesma, ou dentro de uma descendente
	expect(t, admin.do("POST", "/v1/equipes/"+norte+"/mover", map[string]any{"pai_id": norte}), 422)
	r = admin.do("POST", "/v1/equipes/"+norte+"/mover", map[string]any{"pai_id": loja})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "pai_id") {
		t.Fatalf("o erro deveria apontar o campo pai_id: %s", r.Body)
	}
	r = admin.do("GET", "/v1/equipes/"+norte, nil)
	expect(t, r, 200)
	expect(t, admin.do("PUT", "/v1/equipes/"+norte, map[string]any{"nome": "Norte", "pai_id": rota, "versao": versaoDe(r)}), 422)
	// o gatilho do banco é a segunda barreira: mesmo gravando direto, o ciclo não passa (e a árvore fica como estava)
	_, err := h.db.Sys.Exec(ctx, `UPDATE equipes SET pai_id = $2 WHERE id = $1`, norte, loja)
	if !db.Violou(err, db.PGEquipeCiclo) {
		t.Fatalf("o gatilho deveria recusar o ciclo (NE001): %v", err)
	}
	_, err = h.db.Sys.Exec(ctx, `UPDATE equipes SET pai_id = id WHERE id = $1`, sul)
	if err == nil {
		t.Fatal("equipe filha dela mesma deveria ser recusada")
	}
	if p, ok := fecho(t, h, norte, loja); !ok || p != 2 {
		t.Fatalf("o fecho mudou depois de um ciclo recusado: %v %d", ok, p)
	}

	// mover a subárvore: Rota 1 (com o Balcão) vai para dentro do Sul; sai do Norte
	r = admin.do("GET", "/v1/equipes/"+rota, nil)
	versao := versaoDe(r)
	r = admin.do("POST", "/v1/equipes/"+rota+"/mover", map[string]any{"pai_id": sul, "versao": versao})
	expect(t, r, 200)
	// a mesma versão agora está velha
	expect(t, admin.do("POST", "/v1/equipes/"+rota+"/mover", map[string]any{"pai_id": norte, "versao": versao}), 409)
	for _, c := range []struct {
		anc, desc string
		existe    bool
		prof      int
	}{{sul, rota, true, 1}, {sul, loja, true, 2}, {rota, loja, true, 1}, {norte, rota, false, 0}, {norte, loja, false, 0}, {norte, norte, true, 0}} {
		p, ok := fecho(t, h, c.anc, c.desc)
		if ok != c.existe || (ok && p != c.prof) {
			t.Fatalf("depois de mover, fecho %s→%s: existe=%v profundidade=%d (esperava existe=%v prof=%d)", c.anc, c.desc, ok, p, c.existe, c.prof)
		}
	}
	// e o Norte, agora sem filhas, pode ir para dentro da Rota 1 (antes era ciclo? não: era ancestral; agora é irmã livre)
	expect(t, admin.do("POST", "/v1/equipes/"+norte+"/mover", map[string]any{"pai_id": loja}), 200)
	if p, ok := fecho(t, h, sul, norte); !ok || p != 3 {
		t.Fatalf("Sul→Norte deveria ter profundidade 3: %v %d", ok, p)
	}
	// e levar a subárvore ao primeiro nível de novo
	expect(t, admin.do("POST", "/v1/equipes/"+rota+"/mover", map[string]any{}), 200)
	if _, ok := fecho(t, h, sul, norte); ok {
		t.Fatal("depois de ir para o primeiro nível, Sul não é mais ancestral do Norte")
	}
	if p, ok := fecho(t, h, rota, norte); !ok || p != 2 {
		t.Fatalf("Rota 1→Norte deveria ter profundidade 2: %v %d", ok, p)
	}

	// lista plana: profundidade e pai
	var lista []map[string]any
	admin.do("GET", "/v1/equipes", nil).JSON(&lista)
	if len(lista) != 4 {
		t.Fatalf("lista: %d equipes", len(lista))
	}
	for _, e := range lista {
		if e["id"] == norte && (e["pai_id"] != loja || e["profundidade"].(float64) != 2) {
			t.Fatalf("Norte: %v", e)
		}
	}

	// excluir: com subequipes recusa; a folha sai com o fecho
	expect(t, admin.do("DELETE", "/v1/equipes/"+rota, nil), 409)
	expect(t, admin.do("DELETE", "/v1/equipes/"+norte, nil), 204)
	if n := contar(t, h, `SELECT count(*) FROM equipes_fecho WHERE tenant_id = $1 AND (ancestral_id = $2 OR descendente_id = $2)`, tenant, norte); n != 0 {
		t.Fatalf("o fecho da equipe excluída deveria sumir: %d", n)
	}
}

// Mexer na árvore ou nos integrantes sobe a versão da política da empresa (o cache do motor de acesso refaz a política crua).
func TestEquipesSobemAVersaoDaPolitica(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	admin, email := h.empresa("Equipes Versao")
	tenant := tenantDe(t, h, email)
	pv := func() (v int64) {
		h.db.Sys.QueryRow(ctx, `SELECT politica_versao FROM tenant_config WHERE tenant_id = $1`, tenant).Scan(&v)
		return
	}
	v0 := pv()
	a := criarEquipe(t, admin, map[string]any{"nome": "Versao A"})
	b := criarEquipe(t, admin, map[string]any{"nome": "Versao B"})
	if pv() <= v0 {
		t.Fatal("criar equipe deveria subir a versão da política")
	}
	v1 := pv()
	r := admin.do("GET", "/v1/equipes/"+a, nil)
	expect(t, admin.do("PUT", "/v1/equipes/"+a, map[string]any{"nome": "Versao A renomeada", "versao": versaoDe(r)}), 200)
	if pv() != v1 {
		t.Fatal("só renomear a equipe não muda quem ela alcança: a versão não sobe")
	}
	expect(t, admin.do("POST", "/v1/equipes/"+a+"/mover", map[string]any{"pai_id": b}), 200)
	if pv() <= v1 {
		t.Fatal("mover a equipe deveria subir a versão da política")
	}
	v2 := pv()
	_, uid := usuarioDeEquipe(t, h, admin, tenant, "Eq Versao Pessoa", []string{"agenda.ver"})
	expect(t, admin.do("POST", "/v1/equipes/"+a+"/integrantes", map[string]any{"usuario_id": uid.String(), "papel": "membro"}), 200)
	if pv() <= v2 {
		t.Fatal("pôr gente na equipe deveria subir a versão da política")
	}
}

// Subordinados transitivos: o supervisor alcança os integrantes da equipe dele e de toda subequipe, em qualquer nível, e só isso.
func TestEquipesSubordinadosTransitivos(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	admin, email := h.empresa("Equipes Subordinados")
	tenant := tenantDe(t, h, email)

	_, maria := usuarioDeEquipe(t, h, admin, tenant, "Eq Maria", []string{"agenda.ver"})
	_, joao := usuarioDeEquipe(t, h, admin, tenant, "Eq Joao", []string{"agenda.ver"})
	_, ana := usuarioDeEquipe(t, h, admin, tenant, "Eq Ana", []string{"agenda.ver"})
	_, bia := usuarioDeEquipe(t, h, admin, tenant, "Eq Bia", []string{"agenda.ver"})
	_, caio := usuarioDeEquipe(t, h, admin, tenant, "Eq Caio", []string{"agenda.ver"})
	_, pedro := usuarioDeEquipe(t, h, admin, tenant, "Eq Pedro", []string{"agenda.ver"})
	_, lia := usuarioDeEquipe(t, h, admin, tenant, "Eq Lia", []string{"agenda.ver"})
	_, duda := usuarioDeEquipe(t, h, admin, tenant, "Eq Duda", []string{"agenda.ver"})

	norte := criarEquipe(t, admin, map[string]any{"nome": "Norte"})
	rota := criarEquipe(t, admin, map[string]any{"nome": "Rota 1", "pai_id": norte})
	balcao := criarEquipe(t, admin, map[string]any{"nome": "Balcão", "pai_id": rota})
	sul := criarEquipe(t, admin, map[string]any{"nome": "Sul"})
	extinta := criarEquipe(t, admin, map[string]any{"nome": "Extinta", "pai_id": norte})

	pôr := func(equipe string, u uuid.UUID, papel string, extra map[string]any) {
		t.Helper()
		corpo := map[string]any{"usuario_id": u.String(), "papel": papel}
		for k, v := range extra {
			corpo[k] = v
		}
		expect(t, admin.do("POST", "/v1/equipes/"+equipe+"/integrantes", corpo), 200)
	}
	pôr(norte, maria, "supervisor", nil)
	pôr(norte, maria, "membro", nil) // quem supervisiona e também é membro não é subordinado de si mesma
	pôr(norte, bia, "membro", nil)
	pôr(rota, joao, "membro", nil)
	pôr(balcao, ana, "membro", nil)
	pôr(balcao, lia, "supervisor", nil) // supervisor de baixo é subordinado de quem está em cima
	pôr(sul, pedro, "supervisor", nil)
	pôr(sul, caio, "membro", nil)
	// vigência: um fim já passado e um começo no futuro não valem hoje
	ontem := time.Now().AddDate(0, 0, -2).Format("2006-01-02")
	amanha := time.Now().AddDate(0, 0, 2).Format("2006-01-02")
	pôr(balcao, duda, "membro", map[string]any{"ate": ontem})
	pôr(rota, caio, "membro", map[string]any{"desde": amanha})
	// equipe inativa não conta, nem a gente dela
	pôr(extinta, duda, "membro", nil)
	expect(t, admin.do("PUT", "/v1/equipes/"+extinta, map[string]any{"nome": "Extinta", "pai_id": norte, "ativa": false}), 200)

	txEmpresa(t, h, tenant, false, func(ctx context.Context, tx pgx.Tx) error {
		sub, err := h.app.Equipes.SubordinadosDe(ctx, tx, maria)
		if err != nil {
			return err
		}
		quer := []uuid.UUID{bia, joao, ana, lia}
		slices.SortFunc(quer, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
		if !slices.Equal(sub, quer) {
			t.Fatalf("subordinados da Maria: %v (esperava Bia, João, Ana e Lia: %v)", sub, quer)
		}
		geridas, err := h.app.Equipes.GeridasDe(ctx, tx, maria)
		if err != nil {
			return err
		}
		if len(geridas) != 3 || !slices.Contains(geridas, uuid.MustParse(norte)) || !slices.Contains(geridas, uuid.MustParse(rota)) || !slices.Contains(geridas, uuid.MustParse(balcao)) {
			t.Fatalf("equipes geridas pela Maria: %v", geridas)
		}
		// quem só é membro não gerencia ninguém, e a equipe do lado não vaza
		for _, u := range []uuid.UUID{joao, bia, caio, duda} {
			g, err := h.app.Equipes.GeridasDe(ctx, tx, u)
			if err != nil {
				return err
			}
			if len(g) != 0 {
				t.Fatalf("membro não gerencia equipe: %v", g)
			}
		}
		sub, err = h.app.Equipes.SubordinadosDe(ctx, tx, pedro)
		if err != nil {
			return err
		}
		if !slices.Equal(sub, []uuid.UUID{caio}) {
			t.Fatalf("subordinados do Pedro: %v (esperava só o Caio)", sub)
		}
		sub, err = h.app.Equipes.SubordinadosDe(ctx, tx, lia)
		if err != nil {
			return err
		}
		if !slices.Equal(sub, []uuid.UUID{ana}) {
			t.Fatalf("subordinados da Lia: %v (esperava só a Ana)", sub)
		}
		return nil
	})

	// pela API: a lista filtrada por «gerida_por» é o mesmo conjunto
	var lista []map[string]any
	admin.do("GET", "/v1/equipes?gerida_por="+maria.String(), nil).JSON(&lista)
	if len(lista) != 3 {
		t.Fatalf("gerida_por: %d equipes (esperava 3)", len(lista))
	}
	expect(t, admin.do("GET", "/v1/equipes?gerida_por=nao-e-uuid", nil), 422)

	// tirar o supervisor da equipe de cima tira o alcance
	expect(t, admin.do("DELETE", "/v1/equipes/"+norte+"/integrantes/"+maria.String()+"/supervisor", nil), 200)
	txEmpresa(t, h, tenant, false, func(ctx context.Context, tx pgx.Tx) error {
		sub, err := h.app.Equipes.SubordinadosDe(ctx, tx, maria)
		if err != nil || len(sub) != 0 {
			t.Fatalf("sem a supervisão, a Maria não alcança ninguém: %v %v", sub, err)
		}
		return nil
	})
	_ = ctx
}

// Permissões: ver e gerir são separadas, e o agente só lê.
func TestEquipesPermissoesEMCP(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	admin, emailAdmin := h.empresa("Equipes Permissoes")
	tenant := tenantDe(t, h, emailAdmin)
	ver, _ := usuarioDeEquipe(t, h, admin, tenant, "Eq So Ver", []string{"config.equipes.ver"})
	nada, _ := usuarioDeEquipe(t, h, admin, tenant, "Eq Nada", []string{"agenda.ver"})
	id := criarEquipe(t, admin, map[string]any{"nome": "Visivel"})

	expect(t, ver.do("GET", "/v1/equipes", nil), 200)
	expect(t, ver.do("GET", "/v1/equipes/"+id, nil), 200)
	expect(t, ver.do("GET", "/v1/equipes/usuarios", nil), 200)
	expect(t, ver.do("POST", "/v1/equipes", map[string]any{"nome": "Nao pode"}), 403)
	expect(t, ver.do("POST", "/v1/equipes/"+id+"/mover", map[string]any{}), 403)
	expect(t, ver.do("DELETE", "/v1/equipes/"+id, nil), 403)
	expect(t, nada.do("GET", "/v1/equipes", nil), 403)
	expect(t, nada.do("GET", "/v1/equipes/"+id, nil), 403)

	chave, _ := h.chaveMCP(t, admin, "Agente equipes", "mcp:read", "mcp:write")
	s, err := mcpSession(t, h, chave) // mcp-sessao:ok a chave também serve às rotas /v1 mais abaixo
	if err != nil {
		t.Fatalf("sessão: %v", err)
	}
	defer s.Close()
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "listar_equipes", Arguments: map[string]any{}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), "Visivel") {
		t.Fatalf("o agente deveria listar as equipes: %v %v", err, res)
	}
	res, err = s.CallTool(ctx, &mcp.CallToolParams{Name: "obter_equipe", Arguments: map[string]any{"id": id}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), "Visivel") {
		t.Fatalf("o agente deveria ler a equipe: %v %v", err, res)
	}
	tools, _ := s.ListTools(ctx, nil)
	for _, tl := range tools.Tools {
		if strings.Contains(tl.Name, "equipe") && tl.Name != "listar_equipes" && tl.Name != "obter_equipe" {
			t.Fatalf("o MCP só lê equipes; achei %s", tl.Name)
		}
	}
	// a chave de API nem entra nas rotas /v1
	porChave := &client{h: h, token: chave}
	if r := porChave.do("POST", "/v1/equipes", map[string]any{"nome": "Pela chave"}); r.Status != 401 && r.Status != 403 {
		t.Fatalf("a chave não pode criar equipe: %d %s", r.Status, r.Body)
	}
}

// Isolamento entre empresas: as três tabelas (equipes, equipe_membros e equipes_fecho) têm RLS e FK composta.
func TestIsolamentoEquipes(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a, emailA := h.empresa("Equipes Isolamento A")
	b, emailB := h.empresa("Equipes Isolamento B")
	tenantA, tenantB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)

	_, uA := usuarioDeEquipe(t, h, a, tenantA, "Eq Iso A", []string{"agenda.ver"})
	eqA := criarEquipe(t, a, map[string]any{"nome": "Da A"})
	filhaA := criarEquipe(t, a, map[string]any{"nome": "Filha da A", "pai_id": eqA})
	expect(t, a.do("POST", "/v1/equipes/"+eqA+"/integrantes", map[string]any{"usuario_id": uA.String(), "papel": "supervisor"}), 200)
	var lojaA string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM lojas WHERE tenant_id = $1 LIMIT 1`, tenantA).Scan(&lojaA)
	eqB := criarEquipe(t, b, map[string]any{"nome": "Da B"})

	// a B não vê, não lê, não muda e não apaga a equipe da A
	var lista []map[string]any
	b.do("GET", "/v1/equipes", nil).JSON(&lista)
	if len(lista) != 1 || lista[0]["id"] != eqB {
		t.Fatalf("B viu equipes da A: %v", lista)
	}
	expect(t, b.do("GET", "/v1/equipes/"+eqA, nil), 404)
	expect(t, b.do("POST", "/v1/equipes/"+eqA+"/mover", map[string]any{}), 404)
	expect(t, b.do("DELETE", "/v1/equipes/"+eqA, nil), 404)
	expect(t, b.do("POST", "/v1/equipes/"+eqA+"/integrantes", map[string]any{"usuario_id": uA.String(), "papel": "membro"}), 404)
	// ids da A em campos da B são recusados pelo confere (422), sem vazar que existem
	expect(t, b.do("POST", "/v1/equipes", map[string]any{"nome": "Filha pirata", "pai_id": eqA}), 422)
	expect(t, b.do("POST", "/v1/equipes", map[string]any{"nome": "Loja pirata", "loja_id": lojaA}), 422)
	expect(t, b.do("POST", "/v1/equipes/"+eqB+"/mover", map[string]any{"pai_id": filhaA}), 422)
	expect(t, b.do("POST", "/v1/equipes/"+eqB+"/integrantes", map[string]any{"usuario_id": uA.String(), "papel": "membro"}), 422)
	var usuarios []map[string]any
	b.do("GET", "/v1/equipes/usuarios", nil).JSON(&usuarios)
	for _, u := range usuarios {
		if u["id"] == uA.String() {
			t.Fatal("a lista de usuários da B trouxe gente da A")
		}
	}

	// RLS: a empresa B, no banco, não enxerga nem altera as linhas da A
	for _, tabela := range []string{"equipes", "equipe_membros", "equipes_fecho"} {
		txEmpresa(t, h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
			var outras int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela+` WHERE tenant_id <> app_tenant()`).Scan(&outras); err != nil {
				return err
			}
			if outras != 0 {
				t.Fatalf("a empresa B enxerga %d linha(s) de %s da A", outras, tabela)
			}
			return nil
		})
	}
	txEmpresa(t, h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
		if tag, err := tx.Exec(ctx, `UPDATE equipes SET nome = 'invadida' WHERE tenant_id = $1`, tenantA); err != nil || tag.RowsAffected() != 0 {
			t.Fatalf("B alterou equipe da A: %v %v", tag, err)
		}
		if tag, err := tx.Exec(ctx, `DELETE FROM equipe_membros WHERE tenant_id = $1`, tenantA); err != nil || tag.RowsAffected() != 0 {
			t.Fatalf("B apagou integrante da A: %v %v", tag, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO equipes (id, tenant_id, nome) VALUES (gen_random_uuid(), $1, 'Escrita na A')`, tenantA); err == nil {
			t.Fatal("B gravou equipe com tenant da A")
		}
		return nil
	})
	// FK composta: nem direto no banco uma equipe da B aponta para pai, loja ou usuário da A
	for _, c := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO equipes (id, tenant_id, nome, pai_id) VALUES (gen_random_uuid(), $1, 'Pai da A', $2)`, []any{tenantB, eqA}},
		{`INSERT INTO equipes (id, tenant_id, nome, loja_id) VALUES (gen_random_uuid(), $1, 'Loja da A', $2)`, []any{tenantB, lojaA}},
		{`INSERT INTO equipe_membros (tenant_id, equipe_id, usuario_id, papel) VALUES ($1, $2, $3, 'membro')`, []any{tenantB, eqA, uA}},
	} {
		_, err := h.db.Sys.Exec(ctx, c.sql, c.args...)
		if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
			t.Fatalf("a FK composta deveria barrar referência de outra empresa: %v (%s)", err, c.sql)
		}
	}
}
