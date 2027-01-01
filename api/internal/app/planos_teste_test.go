package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// EMP-04: planos (limites de usuários e lojas), período de teste (aviso no sino e na tela), teste vencido só para leitura e o console
// do dono mudando o plano e estendendo o teste, tudo auditado. O fim do teste nunca apaga dado.

// avancarRelogio adianta o relógio da plataforma (e, junto, o da guarda de leitura e o da página do plano).
func avancarRelogio(h *harness, d time.Duration) {
	h.app.Plataforma.Now = func() time.Time { return time.Now().Add(d) }
}

func seTenant(t *testing.T, h *harness, id uuid.UUID, sql string, args ...any) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), sql, append([]any{id}, args...)...); err != nil {
		t.Fatal(err)
	}
}

func TestPlanoLimitesDeUsuariosELojas(t *testing.T) {
	h := setupConsole(t)
	c, _ := h.empresa("Empresa Plano Limite")
	tid := tenantPorNome(t, h, "Empresa Plano Limite")
	var lojas []map[string]any
	c.do("GET", "/v1/lojas", nil).JSON(&lojas)
	loja := lojas[0]["id"].(string)
	g := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Grupo Limite", "permissoes": []string{"cadastros.clientes.ver"}})
	expect(t, g, 201)
	novoUser := func(n int) resp {
		return c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Func", "email": "plano" + string(rune('a'+n)) + "@nitrous.test", "lojas": []string{loja},
			"acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-forte-123"}})
	}

	// no teste não há limite: mais de uma loja e mais de 3 usuários passam
	rf := c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial 2"})
	expect(t, rf, 201)
	filial2 := rf.M()["id"].(string)
	for i := 0; i < 3; i++ {
		expect(t, novoUser(i), 201)
	}
	var e struct {
		Situacao    string `json:"situacao"`
		Plano       string `json:"plano"`
		MaxUsuarios *int   `json:"max_usuarios"`
		MaxLojas    *int   `json:"max_lojas"`
		Usuarios    int    `json:"usuarios"`
		Lojas       int    `json:"lojas"`
	}
	expect(t, c.do("GET", "/v1/conta/plano", nil), 200)
	c.do("GET", "/v1/conta/plano", nil).JSON(&e)
	if e.Situacao != "teste" || e.Plano != "essencial" || e.MaxUsuarios == nil || *e.MaxUsuarios != 3 || e.MaxLojas == nil || *e.MaxLojas != 1 || e.Usuarios != 4 || e.Lojas != 2 {
		t.Fatalf("plano na tela: %+v", e)
	}

	// empresa ativa no plano Essencial (3 usuários, 1 loja): já passou do limite, então nada novo entra
	seTenant(t, h, tid, `UPDATE tenants SET situacao = 'ativa' WHERE id = $1`)
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial 3"})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "plano-limite") || !strings.Contains(string(r.Body), "Essencial") {
		t.Fatalf("recusa da loja: %s", r.Body)
	}
	r = novoUser(9)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "plano-limite") {
		t.Fatalf("recusa do usuário: %s", r.Body)
	}
	// o limite não apaga nada: tudo o que existia continua lá
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM users WHERE tenant_id = $1`, tid).Scan(&n); err != nil || n != 4 {
		t.Fatalf("usuários: %d %v", n, err)
	}
	// reativar também respeita o limite: inativa a Filial 2 (sobra 1 loja ativa, o limite) e tenta reativá-la
	expect(t, c.do("PUT", "/v1/lojas/"+filial2, map[string]any{"nome": "Filial 2", "ativo": false}), 200)
	r = c.do("PUT", "/v1/lojas/"+filial2, map[string]any{"nome": "Filial 2", "ativo": true})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "plano-limite") {
		t.Fatalf("reativar loja: %s", r.Body)
	}
	// plano Plus: sem limite
	seTenant(t, h, tid, `UPDATE tenants SET plano = 'plus' WHERE id = $1`)
	expect(t, c.do("PUT", "/v1/lojas/"+filial2, map[string]any{"nome": "Filial 2", "ativo": true}), 200)
	expect(t, c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial 3"}), 201)
	expect(t, novoUser(9), 201)
}

func TestPlanoTesteVencidoSoLeitura(t *testing.T) {
	h := setupConsole(t)
	c, _ := h.empresa("Empresa Teste Vencido")
	tid := tenantPorNome(t, h, "Empresa Teste Vencido")
	expect(t, c.do("POST", "/v1/lojas", map[string]any{"nome": "Antes do fim"}), 201)
	agente := h.sessaoMCP(t, c) // a chave é criada antes do fim do teste (criar chave é uma gravação)

	var e struct {
		DiasRestantes  *int `json:"dias_restantes"`
		AvisarTeste    bool `json:"avisar_teste"`
		TesteVencido   bool `json:"teste_vencido"`
		SomenteLeitura bool `json:"somente_leitura"`
	}
	c.do("GET", "/v1/conta/plano", nil).JSON(&e)
	if e.DiasRestantes == nil || *e.DiasRestantes < 13 || e.AvisarTeste || e.TesteVencido {
		t.Fatalf("teste recém-criado (14 dias): %+v", e)
	}
	// a 3 dias do fim: a tela avisa, mas ainda grava
	seTenant(t, h, tid, `UPDATE tenants SET teste_ate = now() + interval '3 days' WHERE id = $1`)
	e = struct {
		DiasRestantes  *int `json:"dias_restantes"`
		AvisarTeste    bool `json:"avisar_teste"`
		TesteVencido   bool `json:"teste_vencido"`
		SomenteLeitura bool `json:"somente_leitura"`
	}{}
	c.do("GET", "/v1/conta/plano", nil).JSON(&e)
	if e.DiasRestantes == nil || *e.DiasRestantes < 2 || *e.DiasRestantes > 3 || !e.AvisarTeste || e.SomenteLeitura {
		t.Fatalf("a 3 dias do fim: %+v", e)
	}
	expect(t, c.do("POST", "/v1/lojas", map[string]any{"nome": "Ainda grava"}), 201)

	// teste vencido: só leitura. Lê tudo, grava nada, o sino e a saída continuam
	seTenant(t, h, tid, `UPDATE tenants SET teste_ate = now() - interval '1 day' WHERE id = $1`)
	avancarRelogio(h, time.Minute) // fora do cache de 20 s da guarda
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Depois do fim"})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "plano-somente-leitura") || !strings.Contains(string(r.Body), "terminou") {
		t.Fatalf("recusa de gravação: %s", r.Body)
	}
	expect(t, c.do("GET", "/v1/lojas", nil), 200)
	expect(t, c.do("GET", "/v1/auth/me", nil), 200)
	expect(t, c.do("POST", "/v1/notificacoes/lidas", map[string]any{}), 200)
	// segurança da conta, revogar acessos, trocar de empresa e exportar continuam (httpapi.SemGuardaPlano): pode faltar dado no pedido,
	// mas quem recusa não é o plano
	for _, p := range []string{"/v1/auth/minha-senha", "/v1/auth/2fa/iniciar", "/v1/auth/trocar-empresa", "/v1/reajustes-preco/previa/exportar", "/v1/relatorios-personalizados/exportar",
		"/v1/auth/email/reenviar", "/v1/auth/email/confirmar", "/v1/contabilidade/vinculo/revogar", "/v1/fiscal/pacote-contador"} {
		if r := c.do("POST", p, map[string]any{}); strings.Contains(string(r.Body), "plano-somente-leitura") {
			t.Fatalf("teste vencido não pode barrar %s: %s", p, r.Body)
		}
	}
	for _, p := range []string{"/v1/chaves-api/", "/v1/oauth/conexoes/"} {
		if r := c.do("DELETE", p+uuid.NewString(), nil); strings.Contains(string(r.Body), "plano-somente-leitura") {
			t.Fatalf("teste vencido não pode barrar a revogação em %s: %s", p, r.Body)
		}
	}
	// o agente lê o mesmo plano pelo MCP (mesmo service)
	res, err := agente.CallTool(context.Background(), &mcp.CallToolParams{Name: "ver_plano_da_empresa", Arguments: map[string]any{}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), `"teste_vencido":true`) {
		t.Fatalf("ver_plano_da_empresa: %v %v", err, res)
	}
	c.do("GET", "/v1/conta/plano", nil).JSON(&e)
	if !e.TesteVencido || !e.SomenteLeitura || e.DiasRestantes == nil || *e.DiasRestantes >= 0 {
		t.Fatalf("teste vencido: %+v", e)
	}
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM lojas WHERE tenant_id = $1`, tid).Scan(&n); err != nil || n != 3 {
		t.Fatalf("nada pode ser apagado: %d lojas (%v)", n, err)
	}

	// o dono estende o teste pelo console: a empresa volta a gravar na hora
	dono := donoComDuasEtapas(t, h)
	r = dono.do("POST", "/v1/plataforma/empresas/"+tid.String()+"/acoes", map[string]any{"acao": "estender_teste", "dias": 10, "motivo": "pediu mais dez dias para decidir o plano"})
	expect(t, r, 200)
	expect(t, c.do("POST", "/v1/lojas", map[string]any{"nome": "Depois de estender"}), 201)
}

func TestPlanoAvisoDeFimDoTesteNoSino(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	c, _ := h.empresa("Empresa Aviso Teste")
	tid := tenantPorNome(t, h, "Empresa Aviso Teste")
	preparaTempo(t, h)
	hoje := time.Now()
	titulos := func() []string {
		t.Helper()
		rows, err := h.db.Sys.Query(ctx, `SELECT titulo FROM notificacoes WHERE tenant_id = $1 AND aviso = 'teste_terminando' ORDER BY ocorrida_em, titulo`, tid)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			out = append(out, s)
		}
		return out
	}

	// a 10 dias do fim: ainda não avisa
	seTenant(t, h, tid, `UPDATE tenants SET teste_ate = now() + interval '10 days' WHERE id = $1`)
	if r := rodaTempo(t, h, hoje); r.Teste != 0 {
		t.Fatalf("a 10 dias não avisa: %+v", r)
	}
	// a 7 dias: um aviso; repetir a rodada no mesmo dia não duplica
	seTenant(t, h, tid, `UPDATE tenants SET teste_ate = now() + interval '7 days' WHERE id = $1`)
	novaRodada(t, h)
	if r := rodaTempo(t, h, hoje); r.Teste != 1 {
		t.Fatalf("a 7 dias: %+v", r)
	}
	novaRodada(t, h)
	if r := rodaTempo(t, h, hoje); r.Teste != 0 {
		t.Fatalf("sem repetir: %+v", r)
	}
	entregaTudo(t, h)
	got := titulos()
	if len(got) != 1 || !strings.Contains(got[0], "7 dias") {
		t.Fatalf("sino a 7 dias: %v", got)
	}
	// no sino de quem administra, pela API
	var lista struct {
		Items []struct{ Aviso, Titulo, Link string }
	}
	c.do("GET", "/v1/notificacoes", nil).JSON(&lista)
	if len(lista.Items) != 1 || lista.Items[0].Aviso != "teste_terminando" || lista.Items[0].Link != "/plano" {
		t.Fatalf("lista do sino: %+v", lista)
	}
	// no último dia e no fim: mais um aviso cada (limiares 1 e 0)
	seTenant(t, h, tid, `UPDATE tenants SET teste_ate = now() + interval '1 day' WHERE id = $1`)
	novaRodada(t, h)
	if r := rodaTempo(t, h, hoje); r.Teste != 1 {
		t.Fatalf("a 1 dia: %+v", r)
	}
	seTenant(t, h, tid, `UPDATE tenants SET teste_ate = now() - interval '2 hours' WHERE id = $1`)
	novaRodada(t, h)
	if r := rodaTempo(t, h, hoje); r.Teste != 1 {
		t.Fatalf("no fim: %+v", r)
	}
	entregaTudo(t, h)
	if got := titulos(); len(got) != 3 || !strings.Contains(strings.Join(got, "|"), "terminou") {
		t.Fatalf("avisos finais: %v", got)
	}
	// empresa que já virou cliente (ativa) não recebe aviso de teste
	seTenant(t, h, tid, `UPDATE tenants SET situacao = 'ativa', teste_ate = now() + interval '1 day' WHERE id = $1`)
	novaRodada(t, h)
	if r := rodaTempo(t, h, hoje); r.Teste != 0 {
		t.Fatalf("ativa não avisa: %+v", r)
	}
}

// restauraCatalogo devolve o catálogo e os dias de teste ao padrão de fábrica (o banco de teste é compartilhado entre testes e rodadas).
func restauraCatalogo(t *testing.T, h *harness) {
	t.Helper()
	exec := func() {
		for _, q := range []string{
			`UPDATE tenants SET plano = 'essencial' WHERE plano = 'rede'`,
			`DELETE FROM plataforma_planos WHERE codigo = 'rede'`,
			`UPDATE plataforma_config SET valor = '14' WHERE chave = 'teste_dias'`,
		} {
			if _, err := h.db.Sys.Exec(context.Background(), q); err != nil {
				t.Fatal(err)
			}
		}
	}
	exec()
	t.Cleanup(exec)
}

func TestPlanoConsoleCatalogoETesteDias(t *testing.T) {
	h := setupConsole(t)
	restauraCatalogo(t, h)
	dono := donoComDuasEtapas(t, h)
	c, _ := h.empresa("Empresa Catalogo")
	tid := tenantPorNome(t, h, "Empresa Catalogo")
	comum, _ := h.empresa("Empresa Comum Catalogo")
	expect(t, comum.do("GET", "/v1/plataforma/planos", nil), 404)

	var cat struct {
		TesteDias int `json:"teste_dias"`
		Itens     []struct {
			Codigo      string `json:"codigo"`
			MaxUsuarios *int   `json:"max_usuarios"`
			Empresas    int    `json:"empresas"`
		} `json:"itens"`
	}
	expect(t, dono.do("GET", "/v1/plataforma/planos", nil), 200)
	dono.do("GET", "/v1/plataforma/planos", nil).JSON(&cat)
	if cat.TesteDias != 14 || len(cat.Itens) < 3 || cat.Itens[0].Codigo != "essencial" || *cat.Itens[0].MaxUsuarios != 3 || cat.Itens[2].MaxUsuarios != nil {
		t.Fatalf("catálogo: %+v", cat)
	}

	// novo plano do catálogo, com motivo; sem motivo, recusa
	novo := map[string]any{"nome": "Rede", "max_usuarios": 50, "max_lojas": 10, "ativo": true, "ordem": 4}
	expect(t, dono.do("PUT", "/v1/plataforma/planos/rede", novo), 422)
	novo["motivo"] = "plano para redes com várias lojas"
	expect(t, dono.do("PUT", "/v1/plataforma/planos/rede", novo), 200)
	expect(t, dono.do("PUT", "/v1/plataforma/planos/Rede-Ruim", novo), 422)

	// mudar a empresa para o plano novo pelo console (auditado); plano que não existe: recusa
	acao := func(corpo map[string]any) resp {
		return dono.do("POST", "/v1/plataforma/empresas/"+tid.String()+"/acoes", corpo)
	}
	expect(t, acao(map[string]any{"acao": "mudar_plano", "plano": "inexistente", "motivo": "plano que não está no catálogo"}), 422)
	r := acao(map[string]any{"acao": "mudar_plano", "plano": "rede", "motivo": "contratou o plano Rede por telefone"})
	expect(t, r, 200)
	var e struct {
		MaxLojas  *int   `json:"max_lojas"`
		PlanoNome string `json:"plano_nome"`
	}
	c.do("GET", "/v1/conta/plano", nil).JSON(&e)
	if e.PlanoNome != "Rede" || e.MaxLojas == nil || *e.MaxLojas != 10 {
		t.Fatalf("plano da empresa: %+v", e)
	}
	// SAAS-01A: plano em uso é arquivado sem mexer em quem já o usa; arquivado, não é atribuído a outra empresa
	novo["ativo"] = false
	expect(t, dono.do("PUT", "/v1/plataforma/planos/rede", novo), 200)
	c.do("GET", "/v1/conta/plano", nil).JSON(&e)
	if e.PlanoNome != "Rede" || e.MaxLojas == nil || *e.MaxLojas != 10 {
		t.Fatalf("empresa do plano arquivado: %+v", e)
	}
	expect(t, dono.do("POST", "/v1/plataforma/empresas/"+tenantPorNome(t, h, "Empresa Comum Catalogo").String()+"/acoes",
		map[string]any{"acao": "mudar_plano", "plano": "rede", "motivo": "plano arquivado não é atribuído"}), 422)

	// dias de teste das empresas novas: configurável, e a empresa nova usa
	expect(t, dono.do("PUT", "/v1/plataforma/teste-dias", map[string]any{"dias": 30, "motivo": "campanha de lançamento do mês"}), 200)
	expect(t, dono.do("PUT", "/v1/plataforma/teste-dias", map[string]any{"dias": 0, "motivo": "valor fora do limite"}), 422)
	c2, _ := h.empresa("Empresa Teste Trinta")
	var e2 struct {
		DiasRestantes *int `json:"dias_restantes"`
	}
	c2.do("GET", "/v1/conta/plano", nil).JSON(&e2)
	if e2.DiasRestantes == nil || *e2.DiasRestantes < 29 || *e2.DiasRestantes > 30 {
		t.Fatalf("empresa nova com 30 dias: %+v", e2)
	}

	// auditoria: quem, o quê e por quê, de cada mudança
	rows, err := h.db.Sys.Query(context.Background(), `SELECT acao, ator_email, motivo FROM plataforma_auditoria WHERE acao IN ('plano.salvar','empresa.mudar_plano','config.teste_dias') ORDER BY ocorrido_em`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var acoes []string
	for rows.Next() {
		var a, em, m string
		if err := rows.Scan(&a, &em, &m); err != nil {
			t.Fatal(err)
		}
		if em != emailDono || len(m) < 10 {
			t.Fatalf("registro incompleto: %s %s %q", a, em, m)
		}
		acoes = append(acoes, a)
	}
	if strings.Join(acoes, ",") != "plano.salvar,empresa.mudar_plano,plano.salvar,config.teste_dias" { // o segundo «plano.salvar» é o arquivamento
		t.Fatalf("auditoria: %v", acoes)
	}
}

// O dono ativa a empresa que contratou o plano: sai do teste e os limites passam a valer (auditado).
func TestPlanoConsoleAtivarAplicaLimites(t *testing.T) {
	h := setupConsole(t)
	dono := donoComDuasEtapas(t, h)
	c, _ := h.empresa("Empresa Ativar Plano")
	tid := tenantPorNome(t, h, "Empresa Ativar Plano")
	expect(t, c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial no teste"}), 201) // no teste não há limite
	acao := func(corpo map[string]any) resp {
		return dono.do("POST", "/v1/plataforma/empresas/"+tid.String()+"/acoes", corpo)
	}
	expect(t, acao(map[string]any{"acao": "ativar", "motivo": "curto"}), 422)
	r := acao(map[string]any{"acao": "ativar", "motivo": "contratou o plano Essencial por telefone"})
	expect(t, r, 200)
	if r.M()["situacao"] != "ativa" {
		t.Fatalf("situação: %s", r.Body)
	}
	expect(t, acao(map[string]any{"acao": "ativar", "motivo": "ativar de novo não faz sentido"}), 409)
	r = c.do("POST", "/v1/lojas", map[string]any{"nome": "Depois de ativar"})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "plano-limite") {
		t.Fatalf("limite depois de ativar: %s", r.Body)
	}
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM plataforma_auditoria WHERE acao = 'empresa.ativar' AND empresa_id = $1 AND ator_email = $2`, tid, emailDono).Scan(&n); err != nil || n != 1 {
		t.Fatalf("auditoria da ativação: %d %v", n, err)
	}
}

// A empresa não muda o próprio plano, situação, fim do teste nem cobrança: o papel da aplicação não tem UPDATE nessas colunas.
func TestPlanoEmpresaNaoEscreveColunasComerciais(t *testing.T) {
	h := setupConsole(t)
	h.empresa("Empresa Coluna Comercial")

	ctx := context.Background()
	for _, col := range []string{"plano", "situacao", "teste_ate", "cobranca_status", "sem_limites"} {
		var ok bool
		if err := h.db.Sys.QueryRow(ctx, `SELECT has_column_privilege('nitrous_app', 'tenants', $1, 'UPDATE')`, col).Scan(&ok); err != nil || ok {
			t.Fatalf("nitrous_app não pode atualizar tenants.%s (%v)", col, err)
		}
	}
	var ok bool
	if err := h.db.Sys.QueryRow(ctx, `SELECT has_column_privilege('nitrous_app', 'tenants', 'nome', 'UPDATE')`).Scan(&ok); err != nil || !ok {
		t.Fatalf("nitrous_app perdeu o UPDATE de tenants.nome (%v)", err)
	}
	// as demais colunas seguem graváveis: quem criar coluna nova em tenants precisa do GRANT UPDATE (coluna) na própria migration
	var semGrant []string
	if err := h.db.Sys.QueryRow(ctx, `SELECT coalesce(array_agg(attname::text ORDER BY attname), '{}') FROM pg_attribute
		WHERE attrelid = 'tenants'::regclass AND attnum > 0 AND NOT attisdropped
		  AND attname NOT IN ('situacao', 'plano', 'teste_ate', 'cobranca_status', 'sem_limites')
		  AND NOT has_column_privilege('nitrous_app', 'tenants', attname, 'UPDATE')`).Scan(&semGrant); err != nil || len(semGrant) > 0 {
		t.Fatalf("colunas de tenants sem UPDATE para nitrous_app: %v (%v)", semGrant, err)
	}
}

// O membro que o aceite de um convite de grupo cria conta no limite de usuários do plano, nas duas empresas; recusado, não sobra
// membro ativo em nenhuma e o convite continua aberto.
func TestPlanoLimiteNoConviteDeGrupo(t *testing.T) {
	h := setup(t)
	_, emailA := h.empresa("Limite Grupo Alfa")
	_, emailC := h.empresa("Limite Grupo Charlie")
	a, _ := grupoEntrar(t, h, emailA)
	c, _ := grupoEntrar(t, h, emailC)
	tenA, tenC := tenantDe(t, h, emailA), tenantDe(t, h, emailC)
	r := a.do("POST", "/v1/grupo-economico/convites", map[string]any{"grupo_acesso_id": grupoGrupoAcesso(t, a, "Vendedor")})
	expect(t, r, 201)
	corpo := map[string]any{"codigo": r.M()["codigo"], "grupo_acesso_id": grupoGrupoAcesso(t, c, "Vendedor")}
	ativos := func(tid uuid.UUID) (n int) {
		t.Helper()
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM users WHERE tenant_id = $1 AND ativo`, tid).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return
	}
	// plano de um usuário só, criado para o teste: as duas empresas têm apenas o administrador
	exec := func(q string) {
		t.Helper()
		if _, err := h.db.Sys.Exec(context.Background(), q); err != nil {
			t.Fatal(err)
		}
	}
	limpar := func() {
		exec(`UPDATE tenants SET plano = 'essencial' WHERE plano = 'solo'`)
		exec(`DELETE FROM plataforma_planos WHERE codigo = 'solo'`)
	}
	limpar()
	t.Cleanup(limpar)
	exec(`INSERT INTO plataforma_planos (codigo, nome, max_usuarios, max_lojas) VALUES ('solo', 'Solo', 1, 1)`)
	for _, cheia := range []uuid.UUID{tenC, tenA} { // primeiro quem aceita, depois quem convidou (o membro já criado é desfeito)
		seTenant(t, h, cheia, `UPDATE tenants SET situacao = 'ativa', plano = 'solo' WHERE id = $1`)
		r = c.do("POST", "/v1/grupo-economico/convites/aceitar", corpo)
		expect(t, r, 409)
		if !strings.Contains(string(r.Body), "plano-limite") {
			t.Fatalf("recusa do convite: %s", r.Body)
		}
		if ativos(tenA) != 1 || ativos(tenC) != 1 {
			t.Fatalf("sobrou membro: A=%d C=%d", ativos(tenA), ativos(tenC))
		}
		seTenant(t, h, cheia, `UPDATE tenants SET situacao = 'teste', plano = 'essencial' WHERE id = $1`)
	}
	// com vaga, o mesmo convite é aceito
	expect(t, c.do("POST", "/v1/grupo-economico/convites/aceitar", corpo), 200)
	if ativos(tenA) != 2 || ativos(tenC) != 2 {
		t.Fatalf("membros: A=%d C=%d", ativos(tenA), ativos(tenC))
	}
}
