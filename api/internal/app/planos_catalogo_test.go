package app_test

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/iam"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/migrations"
)

// SAAS-01A: catálogo de planos (preço, limites, serviços), ciclo de vida, contrato congelado e a passagem das empresas existentes.

// planoLido é o que app_plano_empresa() devolve para uma empresa, direto do banco.
func planoLido(t *testing.T, banco *sql.DB, id uuid.UUID) string {
	t.Helper()
	ctx := context.Background()
	tx, err := banco.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('app.tenant_id', $1, true)`, id.String()); err != nil {
		t.Fatal(err)
	}
	var s string
	if err := tx.QueryRowContext(ctx, `SELECT concat_ws('|', p.situacao, p.plano, p.plano_nome, coalesce(p.teste_ate::text, '-'), coalesce(p.max_usuarios::text, '-'),
		coalesce(p.max_lojas::text, '-'), p.modulos::text, p.cobranca_status, t.sem_limites::text) FROM app_plano_empresa() p, tenants t WHERE t.id = app_tenant()`).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestCatalogoMigracaoMantemAsEmpresas(t *testing.T) {
	ctx := context.Background()
	banco, provedor := bancoNaVersao(t, "saas01a", 2609)
	isenta, normal, emTeste := uuid.New(), uuid.New(), uuid.New()
	executar := func(q string, args ...any) {
		t.Helper()
		if _, err := banco.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	executar(`INSERT INTO plataforma_planos (codigo, nome, max_lojas, modulos) VALUES ('sob_medida', 'Sob medida', 2, '{vendas,estoque}')`)
	executar(`INSERT INTO tenants (id, nome, situacao, plano, sem_limites) VALUES ($1, 'Isenta', 'ativa', 'essencial', true)`, isenta)
	executar(`INSERT INTO tenants (id, nome, situacao, plano) VALUES ($1, 'Normal', 'ativa', 'pro')`, normal)
	executar(`INSERT INTO tenants (id, nome, situacao, plano, teste_ate) VALUES ($1, 'Em teste', 'teste', 'sob_medida', now() + interval '10 days')`, emTeste)
	executar(`INSERT INTO plataforma_config (chave, valor) VALUES ('custos', '{"fixos":[],"usd_brl":5,"gb_brl":0,"mensagem_brl":0,"planos_brl":{"essencial":99.9,"pro":150,"plus":0,"sumido":7}}')
		ON CONFLICT (chave) DO UPDATE SET valor = EXCLUDED.valor`)
	antes := map[uuid.UUID]string{}
	for _, id := range []uuid.UUID{isenta, normal, emTeste} {
		antes[id] = planoLido(t, banco, id)
	}

	if _, err := provedor.Up(ctx); err != nil {
		t.Fatal(err)
	}

	for id, a := range antes {
		if d := planoLido(t, banco, id); d != a {
			t.Fatalf("a migration mudou o plano da empresa:\n antes  %s\n depois %s", a, d)
		}
	}
	var precos, servicos string
	if err := banco.QueryRowContext(ctx, `SELECT string_agg(codigo || '=' || coalesce(preco_mensal::text, '-') || ':' || todos_servicos::text, ' ' ORDER BY codigo) FROM plataforma_planos`).Scan(&precos); err != nil {
		t.Fatal(err)
	}
	if precos != "essencial=99.9:true plus=-:true pro=150:true sob_medida=-:false" {
		t.Fatalf("preços e serviços migrados: %s", precos)
	}
	if err := banco.QueryRowContext(ctx, `SELECT count(*)::text || ':' || count(preco_mensal)::text || ':' || (SELECT count(*) FROM plataforma_contratos)::text FROM plataforma_servicos`).Scan(&servicos); err != nil {
		t.Fatal(err)
	}
	if servicos != "8:0:0" {
		t.Fatalf("serviços sem preço e nenhum contrato: %s", servicos)
	}
}

func TestCatalogoMigracaoComCustosMalFormados(t *testing.T) {
	ctx := context.Background()
	for _, valor := range []string{`isto não é json`, `{"planos_brl":[1,2]}`, `{"planos_brl":{"essencial":"cem","pro":-1,"plus":1e30}}`, `[]`} {
		banco, provedor := bancoNaVersao(t, "saas01b", 2609)
		if _, err := banco.ExecContext(ctx, `INSERT INTO plataforma_config (chave, valor) VALUES ('custos', $1) ON CONFLICT (chave) DO UPDATE SET valor = EXCLUDED.valor`, valor); err != nil {
			t.Fatal(err)
		}
		if _, err := provedor.Up(ctx); err != nil {
			t.Fatalf("%s: %v", valor, err)
		}
		var n int
		if err := banco.QueryRowContext(ctx, `SELECT count(preco_mensal)::int FROM plataforma_planos`).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s: %d preços %v", valor, n, err)
		}
	}
}

// limpaCatalogo devolve planos, serviços e contratos ao estado de fábrica (o banco de teste é compartilhado).
func limpaCatalogo(t *testing.T, h *harness) {
	t.Helper()
	restaurar := func() {
		for _, q := range []string{
			`DELETE FROM plataforma_contratos`,
			`UPDATE tenants SET plano = 'essencial' WHERE plano NOT IN ('essencial', 'pro', 'plus')`,
			`DELETE FROM plataforma_planos WHERE codigo NOT IN ('essencial', 'pro', 'plus')`,
			`UPDATE plataforma_planos SET nome = initcap(codigo), ativo = true, preco_mensal = NULL, preco_anual = NULL, todos_servicos = true, modulos = '{}', destaque = false, visivel_cadastro = true,
				ordem = CASE codigo WHEN 'essencial' THEN 1 WHEN 'pro' THEN 2 ELSE 3 END,
				descricao = CASE codigo WHEN 'essencial' THEN 'Para quem está começando: uma loja e uma equipe pequena.' WHEN 'pro' THEN 'Mais lojas e mais gente na equipe.' ELSE 'Sem limite de lojas e usuários.' END,
				max_usuarios = CASE codigo WHEN 'essencial' THEN 3 WHEN 'pro' THEN 10 END, max_lojas = CASE codigo WHEN 'essencial' THEN 1 WHEN 'pro' THEN 3 END,
				max_notas_mes = NULL, max_mensagens_mes = NULL, max_ia_brl_mes = NULL, max_armazenamento_bytes = NULL`,
			`DELETE FROM plataforma_servicos WHERE codigo LIKE 'teste_%'`,
			`UPDATE plataforma_servicos SET ativo = true, preco_mensal = NULL`,
		} {
			execSys(t, h, q)
		}
	}
	restaurar()
	t.Cleanup(restaurar)
}

// donoDoCatalogo é o dono com o segredo do autenticador e o relógio do iam, para gerar códigos novos (cada um vale uma vez).
func donoDoCatalogo(t *testing.T, h *harness) (*client, func() string) {
	t.Helper()
	avancar := relogioDe(h)
	dono := cadastroComEmail(t, h, "Empresa do Dono", emailDono)
	segredo, _ := ligarDuasEtapas(t, h, dono)
	return dono, func() string {
		avancar(1)
		return codigoAgora(t, h, segredo)
	}
}

type catalogoLido struct {
	Itens []struct {
		Codigo        string   `json:"codigo"`
		Nome          string   `json:"nome"`
		PrecoMensal   *string  `json:"preco_mensal"`
		MaxUsuarios   *int     `json:"max_usuarios"`
		MaxNotasMes   *int     `json:"max_notas_mes"`
		Modulos       []string `json:"modulos"`
		TodosServicos bool     `json:"todos_servicos"`
		Ativo         bool     `json:"ativo"`
		Empresas      int      `json:"empresas"`
		Contratos     int      `json:"contratos_antigos"`
	} `json:"itens"`
}

func planoCorpo(nome, motivo string, usuarios int, preco string, extra map[string]any) map[string]any {
	comercial := map[string]any{"preco_mensal": preco, "destaque": false, "visivel_cadastro": true, "todos_servicos": true}
	for k, v := range extra {
		comercial[k] = v
	}
	m := map[string]any{"nome": nome, "max_usuarios": usuarios, "max_lojas": 5, "ativo": true, "motivo": motivo, "comercial": comercial}
	if todos, ok := extra["modulos"]; ok {
		delete(comercial, "modulos")
		m["modulos"], comercial["todos_servicos"] = todos, false
	}
	return m
}

func TestCatalogoCicloDoPlanoETransferencia(t *testing.T) {
	h := setupConsole(t)
	limpaCatalogo(t, h)
	dono, codigo := donoDoCatalogo(t, h)
	motivo := "ajuste do catálogo para o teste"
	m := map[string]any{"motivo": motivo}
	put := func(cod string, corpo map[string]any) resp {
		return dono.do("PUT", "/v1/plataforma/planos/"+cod, corpo)
	}

	expect(t, put("rede", planoCorpo("Rede", motivo, 20, "199,90", nil)), 200)
	expect(t, put("rede2", planoCorpo("REDE", motivo, 20, "1", nil)), 422) // nome repetido
	expect(t, put("rede", planoCorpo("Rede", motivo, 20, "-1", nil)), 422)
	expect(t, put("rede", planoCorpo("Rede", motivo, 20, "1,999", nil)), 422)
	// SPED depende do Fiscal
	r := put("rede", planoCorpo("Rede", motivo, 20, "199,90", map[string]any{"modulos": []string{"contabilidade_sped"}}))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "Fiscal") {
		t.Fatalf("dependência não explicada: %s", r.Body)
	}
	expect(t, put("rede", planoCorpo("Rede", motivo, 20, "199,90", map[string]any{"modulos": []string{"inexistente"}})), 422)
	expect(t, put("rede", planoCorpo("Rede", motivo, 20, "199,90", map[string]any{"modulos": []string{"fiscal", "contabilidade_sped"}, "max_notas_mes": 500})), 200)

	// duplicar: mesmos limites e serviços, sem empresas
	expect(t, dono.do("POST", "/v1/plataforma/planos/rede/duplicar", map[string]any{"codigo": "rede", "nome": "Outra", "motivo": motivo}), 422)
	expect(t, dono.do("POST", "/v1/plataforma/planos/rede/duplicar", map[string]any{"codigo": "rede_b", "nome": "rede", "motivo": motivo}), 422)
	var cat catalogoLido
	r = dono.do("POST", "/v1/plataforma/planos/rede/duplicar", map[string]any{"codigo": "rede_b", "nome": "Rede B", "motivo": motivo})
	expect(t, r, 200)
	r.JSON(&cat)
	for _, p := range cat.Itens {
		if p.Codigo == "rede_b" && (p.PrecoMensal == nil || *p.PrecoMensal != "199.90" || p.MaxNotasMes == nil || *p.MaxNotasMes != 500 || p.TodosServicos ||
			!slices.Equal(p.Modulos, []string{"fiscal", "contabilidade_sped"}) || p.Empresas != 0) {
			t.Fatalf("cópia: %+v", p)
		}
	}

	// arquivar e reativar; o plano dos cadastros novos não sai
	expect(t, dono.do("POST", "/v1/plataforma/planos/rede_b/arquivar", m), 200)
	expect(t, dono.do("POST", "/v1/plataforma/planos/rede_b/arquivar", m), 409)
	expect(t, dono.do("POST", "/v1/plataforma/planos/rede_b/reativar", m), 200)
	expect(t, dono.do("POST", "/v1/plataforma/planos/essencial/arquivar", m), 409)
	expect(t, dono.do("POST", "/v1/plataforma/planos/essencial/excluir", map[string]any{"codigo": "000000", "motivo": motivo}), 409)

	// excluir sem empresas
	expect(t, dono.do("POST", "/v1/plataforma/planos/rede_b/excluir", map[string]any{"codigo": codigo(), "motivo": motivo}), 200)

	// excluir com empresas: destino obrigatório, redução confirmada, código certo e de uso único
	c, _ := h.empresa("Empresa Na Rede")
	h.empresa("Empresa Isenta Na Rede")
	tid, tidIsenta := tenantPorNome(t, h, "Empresa Na Rede"), tenantPorNome(t, h, "Empresa Isenta Na Rede")
	seTenant(t, h, tid, `UPDATE tenants SET plano = 'rede', situacao = 'ativa' WHERE id = $1`)
	seTenant(t, h, tidIsenta, `UPDATE tenants SET plano = 'rede', sem_limites = true WHERE id = $1`)
	var testeAte string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT teste_ate::text FROM tenants WHERE id = $1`, tidIsenta).Scan(&testeAte); err != nil {
		t.Fatal(err)
	}

	var previa previaLida
	r = dono.do("POST", "/v1/plataforma/planos/rede/previa", map[string]any{"acao": "excluir", "destino": "essencial"})
	expect(t, r, 200)
	r.JSON(&previa)
	if previa.Total != 2 || previa.ComReducao != 2 || !previa.ExigeConfirmacao || previa.Versao == "" {
		t.Fatalf("prévia: %s", r.Body)
	}
	for _, e := range previa.Empresas {
		if e.Isenta && len(e.PerdeLimites) != 0 || !e.Isenta && !slices.Contains(e.PerdeLimites, "usuarios") {
			t.Fatalf("prévia por empresa: %s", r.Body)
		}
	}

	excluir := func(extra map[string]any) resp {
		corpo := map[string]any{"codigo": "000000", "motivo": motivo}
		for k, v := range extra {
			corpo[k] = v
		}
		return dono.do("POST", "/v1/plataforma/planos/rede/excluir", corpo)
	}
	expect(t, excluir(nil), 422)                                                                                      // sem destino
	expect(t, excluir(map[string]any{"destino": "rede"}), 422)                                                        // o próprio
	expect(t, excluir(map[string]any{"destino": "essencial"}), 422)                                                   // reduz limites
	expect(t, excluir(map[string]any{"destino": "essencial", "aceitar_reducao": true, "versao": previa.Versao}), 422) // código errado
	bom := codigo()
	// a confirmação vale para o que a prévia mostrou
	expect(t, excluir(map[string]any{"destino": "essencial", "aceitar_reducao": true, "codigo": bom}), 409)
	expect(t, excluir(map[string]any{"destino": "essencial", "aceitar_reducao": true, "versao": "outra", "codigo": bom}), 409)
	expect(t, excluir(map[string]any{"destino": "essencial", "aceitar_reducao": true, "versao": previa.Versao, "codigo": bom}), 200)

	var plano, situacao, depois string
	var sem bool
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT plano, situacao, teste_ate::text, sem_limites FROM tenants WHERE id = $1`, tidIsenta).Scan(&plano, &situacao, &depois, &sem); err != nil {
		t.Fatal(err)
	}
	if plano != "essencial" || situacao != "teste" || depois != testeAte || !sem {
		t.Fatalf("a transferência muda só o plano: %s %s %s %v", plano, situacao, depois, sem)
	}
	var e struct {
		Plano       string `json:"plano"`
		MaxUsuarios *int   `json:"max_usuarios"`
	}
	c.do("GET", "/v1/conta/plano", nil).JSON(&e)
	if e.Plano != "essencial" || e.MaxUsuarios == nil || *e.MaxUsuarios != 3 {
		t.Fatalf("empresa transferida: %+v", e)
	}
	// o código já usado não exclui de novo
	expect(t, put("outro", planoCorpo("Outro", motivo, 2, "5", nil)), 200)
	r = dono.do("POST", "/v1/plataforma/planos/outro/excluir", map[string]any{"codigo": bom, "motivo": motivo})
	expect(t, r, 422)

	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM plataforma_auditoria WHERE (acao = 'plano.excluir' AND alvo_nome = 'rede') OR (acao = 'empresa.mudar_plano' AND empresa_id IN ($1, $2))`, tid, tidIsenta).Scan(&n); err != nil || n != 3 {
		t.Fatalf("auditoria da exclusão: %d %v", n, err)
	}
}

func TestCatalogoSomenteNovosContratos(t *testing.T) {
	h := setupConsole(t)
	limpaCatalogo(t, h)
	dono := donoComDuasEtapas(t, h)
	motivo := "mudança de preço e de limite"
	expect(t, dono.do("PUT", "/v1/plataforma/planos/rede", planoCorpo("Rede", motivo, 20, "100", nil)), 200)
	antiga, _ := h.empresa("Empresa Antiga Contrato")
	tAntiga := tenantPorNome(t, h, "Empresa Antiga Contrato")
	seTenant(t, h, tAntiga, `UPDATE tenants SET plano = 'rede', situacao = 'ativa' WHERE id = $1`)

	corpo := planoCorpo("Rede", motivo, 5, "300", map[string]any{"modulos": []string{"fiscal"}})
	corpo["aplicar"] = "novos"
	expect(t, dono.do("PUT", "/v1/plataforma/planos/rede", corpo), 200)
	nova, _ := h.empresa("Empresa Nova Contrato")
	tNova := tenantPorNome(t, h, "Empresa Nova Contrato")
	seTenant(t, h, tNova, `UPDATE tenants SET plano = 'rede', situacao = 'ativa' WHERE id = $1`)

	var e struct {
		MaxUsuarios *int     `json:"max_usuarios"`
		Modulos     []string `json:"modulos"`
	}
	ler := func(c *client) (int, []string) {
		t.Helper()
		e.MaxUsuarios, e.Modulos = nil, nil
		c.do("GET", "/v1/conta/plano", nil).JSON(&e)
		if e.MaxUsuarios == nil {
			t.Fatal("sem limite de usuários")
		}
		return *e.MaxUsuarios, e.Modulos
	}
	if n, m := ler(antiga); n != 20 || len(m) != 0 {
		t.Fatalf("a antiga mantém: %d %v", n, m)
	}
	if n, m := ler(nova); n != 5 || !slices.Equal(m, []string{"fiscal"}) {
		t.Fatalf("a nova recebe o atual: %d %v", n, m)
	}
	// a receita da empresa antiga segue o preço que ela mantém
	var custos struct {
		Empresas []struct {
			Empresa    string  `json:"empresa"`
			ReceitaBRL float64 `json:"receita_brl"`
		} `json:"empresas"`
	}
	r := dono.do("GET", "/v1/plataforma/custos", nil)
	expect(t, r, 200)
	r.JSON(&custos)
	achadas := 0
	for _, x := range custos.Empresas {
		quer := map[string]float64{"Empresa Antiga Contrato": 100, "Empresa Nova Contrato": 300}[x.Empresa]
		if quer != 0 {
			achadas++
			if x.ReceitaBRL != quer {
				t.Fatalf("receita de %s: %v", x.Empresa, x.ReceitaBRL)
			}
		}
	}
	if achadas != 2 {
		t.Fatalf("custos: %s", r.Body)
	}

	// salvar sem dizer a quem aplicar não desfaz o que a antiga mantém
	legado := map[string]any{"nome": "Rede renomeada", "max_usuarios": 5, "max_lojas": 5, "modulos": []string{"fiscal"}, "ativo": true, "motivo": motivo}
	expect(t, dono.do("PUT", "/v1/plataforma/planos/rede", legado), 200)
	if n, _ := ler(antiga); n != 20 {
		t.Fatalf("condições anteriores perdidas: %d", n)
	}
	var cat catalogoLido
	dono.do("GET", "/v1/plataforma/planos", nil).JSON(&cat)
	for _, p := range cat.Itens {
		if p.Codigo == "rede" && (p.Contratos != 1 || p.Empresas != 2 || p.PrecoMensal == nil || *p.PrecoMensal != "300.00" || p.TodosServicos) {
			t.Fatalf("o salvar antigo mantém preço e serviços: %+v", p)
		}
	}
	// «todos» sem mudança de preço, limite ou serviço não apaga o que a antiga mantém
	mesmo := planoCorpo("Rede de lojas", motivo, 5, "300", map[string]any{"modulos": []string{"fiscal"}})
	mesmo["aplicar"] = "todos"
	expect(t, dono.do("PUT", "/v1/plataforma/planos/rede", mesmo), 200)
	if n, _ := ler(antiga); n != 20 {
		t.Fatalf("«todos» sem mudança apagou condições: %d", n)
	}
	// «todos» que piora a condição mantida pede a confirmação sobre a prévia
	corpo = planoCorpo("Rede", motivo, 6, "300", map[string]any{"modulos": []string{"fiscal"}})
	corpo["aplicar"] = "todos"
	r = dono.do("PUT", "/v1/plataforma/planos/rede", corpo)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "1 empresa") {
		t.Fatalf("quantas empresas: %s", r.Body)
	}
	corpo["aceitar_reducao"] = true
	expect(t, dono.do("PUT", "/v1/plataforma/planos/rede", corpo), 409) // sem a prévia
	r = dono.do("POST", "/v1/plataforma/planos/rede/previa", map[string]any{"acao": "salvar", "max_usuarios": 6, "max_lojas": 5, "modulos": corpo["modulos"], "comercial": corpo["comercial"]})
	expect(t, r, 200)
	var previa previaLida
	r.JSON(&previa)
	if previa.Total != 2 || previa.ComReducao != 1 || !previa.ExigeConfirmacao {
		t.Fatalf("prévia da gravação: %s", r.Body)
	}
	for _, x := range previa.Empresas {
		if x.Nome == "Empresa Antiga Contrato" && (!x.Congelada || !x.PrecoAfetado || !slices.Contains(x.PerdeLimites, "usuarios") || len(x.PerdeServicos) == 0) {
			t.Fatalf("o que a antiga perde: %s", r.Body)
		}
	}
	corpo["versao"] = previa.Versao
	expect(t, dono.do("PUT", "/v1/plataforma/planos/rede", corpo), 200)
	if n, _ := ler(antiga); n != 6 {
		t.Fatalf("«todos» não alcançou: %d", n)
	}
	delete(corpo, "versao")
	// mudar o plano da empresa esquece as condições anteriores
	corpo = planoCorpo("Rede", motivo, 7, "300", nil)
	corpo["aplicar"] = "novos"
	expect(t, dono.do("PUT", "/v1/plataforma/planos/rede", corpo), 200)
	expect(t, dono.do("POST", "/v1/plataforma/empresas/"+tAntiga.String()+"/acoes", map[string]any{"acao": "mudar_plano", "plano": "pro", "motivo": motivo}), 200)
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM plataforma_contratos WHERE empresa_id = $1`, tAntiga).Scan(&n); err != nil || n != 0 {
		t.Fatalf("contrato da empresa que mudou de plano: %d %v", n, err)
	}
}

func TestCatalogoServicosESoDoDono(t *testing.T) {
	h := setupConsole(t)
	limpaCatalogo(t, h)
	dono := donoComDuasEtapas(t, h)
	comum, _ := h.empresa("Empresa Sem Console Catalogo")
	motivo := "serviços do catálogo no teste"
	servico := func(nome string, depende ...string) map[string]any {
		return map[string]any{"nome": nome, "ativo": true, "preco_mensal": "29,90", "depende": append([]string{}, depende...), "motivo": motivo}
	}
	for _, x := range []struct {
		metodo, rota string
		corpo        map[string]any
	}{
		{"GET", "/v1/plataforma/servicos", nil},
		{"PUT", "/v1/plataforma/servicos/teste_a", servico("Teste A")},
		{"POST", "/v1/plataforma/planos/pro/previa", map[string]any{"acao": "salvar"}},
		{"POST", "/v1/plataforma/planos/pro/duplicar", map[string]any{"codigo": "copia", "nome": "Cópia", "motivo": motivo}},
		{"POST", "/v1/plataforma/planos/pro/arquivar", map[string]any{"motivo": motivo}},
		{"POST", "/v1/plataforma/planos/pro/reativar", map[string]any{"motivo": motivo}},
		{"POST", "/v1/plataforma/planos/pro/excluir", map[string]any{"codigo": "000000", "motivo": motivo}},
	} {
		expect(t, comum.do(x.metodo, x.rota, x.corpo), 404)
	}

	expect(t, dono.do("PUT", "/v1/plataforma/servicos/teste_a", servico("Teste A")), 200)
	expect(t, dono.do("PUT", "/v1/plataforma/servicos/teste_b", servico("Teste B", "teste_a")), 200)
	expect(t, dono.do("PUT", "/v1/plataforma/servicos/teste_a", servico("Teste A", "teste_b")), 422) // ciclo
	expect(t, dono.do("PUT", "/v1/plataforma/servicos/teste_b", servico("teste a", "teste_a")), 422) // nome repetido
	expect(t, dono.do("PUT", "/v1/plataforma/servicos/teste_b", servico("Teste B", "nao_existe")), 422)
	arquivar := servico("Teste A")
	arquivar["ativo"] = false
	expect(t, dono.do("PUT", "/v1/plataforma/servicos/teste_a", arquivar), 409) // teste_b depende dele
	// um plano com lista própria não pode ficar sem a dependência nova
	expect(t, dono.do("PUT", "/v1/plataforma/planos/rede", planoCorpo("Rede", motivo, 5, "1", map[string]any{"modulos": []string{"marketing"}})), 200)
	expect(t, dono.do("PUT", "/v1/plataforma/servicos/marketing", servico("Marketing", "whatsapp")), 409)

	var cat struct {
		Itens []struct {
			Codigo      string   `json:"codigo"`
			PrecoMensal *string  `json:"preco_mensal"`
			Planos      []string `json:"planos"`
		} `json:"itens"`
	}
	r := dono.do("GET", "/v1/plataforma/servicos", nil)
	expect(t, r, 200)
	r.JSON(&cat)
	for _, s := range cat.Itens {
		if s.Codigo == "marketing" && !slices.Contains(s.Planos, "rede") || s.Codigo == "fiscal" && slices.Contains(s.Planos, "rede") ||
			s.Codigo == "teste_a" && (s.PrecoMensal == nil || *s.PrecoMensal != "29.90") {
			t.Fatalf("serviços: %s", r.Body)
		}
	}
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM plataforma_auditoria WHERE acao = 'servico.salvar'`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("auditoria dos serviços: %d %v", n, err)
	}
}

// Excluir um plano e atribuí-lo ao mesmo tempo: nunca sobra empresa sem plano nem erro interno.
func TestCatalogoExcluirEAtribuirAoMesmoTempo(t *testing.T) {
	h := setupConsole(t)
	limpaCatalogo(t, h)
	dono, codigo := donoDoCatalogo(t, h)
	motivo := "exclusão concorrente no teste"
	h.empresa("Empresa Concorrente")
	tid := tenantPorNome(t, h, "Empresa Concorrente")
	expect(t, dono.do("PUT", "/v1/plataforma/planos/rede", planoCorpo("Rede", motivo, 5, "", nil)), 200) // sem preço: a exclusão não pede confirmação
	cod := codigo()
	var wg sync.WaitGroup
	var excluiu, atribuiu resp
	wg.Add(2)
	go func() {
		defer wg.Done()
		excluiu = dono.do("POST", "/v1/plataforma/planos/rede/excluir", map[string]any{"codigo": cod, "destino": "plus", "aceitar_reducao": true, "motivo": motivo})
	}()
	go func() {
		defer wg.Done()
		atribuiu = dono.do("POST", "/v1/plataforma/empresas/"+tid.String()+"/acoes", map[string]any{"acao": "mudar_plano", "plano": "rede", "motivo": motivo})
	}()
	wg.Wait()
	if excluiu.Status >= 500 || atribuiu.Status >= 500 {
		t.Fatalf("erro interno: %d %s / %d %s", excluiu.Status, excluiu.Body, atribuiu.Status, atribuiu.Body)
	}
	var orfas int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM tenants t LEFT JOIN plataforma_planos p ON p.codigo = t.plano WHERE p.codigo IS NULL`).Scan(&orfas); err != nil || orfas != 0 {
		t.Fatalf("empresas sem plano: %d %v", orfas, err)
	}
}

type previaLida struct {
	Total            int    `json:"total"`
	ComReducao       int    `json:"com_reducao"`
	ExigeConfirmacao bool   `json:"exige_confirmacao"`
	Versao           string `json:"versao"`
	Empresas         []struct {
		Nome          string   `json:"nome"`
		Isenta        bool     `json:"isenta"`
		Congelada     bool     `json:"congelada"`
		PrecoAfetado  bool     `json:"preco_afetado"`
		PerdeLimites  []string `json:"perde_limites"`
		PerdeServicos []string `json:"perde_servicos"`
	} `json:"empresas"`
}

// empresaNoPlano cria uma empresa ativa (com os limites valendo) no plano.
func empresaNoPlano(t *testing.T, h *harness, nome, plano string) (*client, uuid.UUID) {
	t.Helper()
	c, _ := h.empresa(nome)
	id := tenantPorNome(t, h, nome)
	execSys(t, h, `UPDATE tenants SET plano = $2, situacao = 'ativa' WHERE id = $1`, id, plano)
	return c, id
}

func condicoesDe(t *testing.T, c *client) (usuarios int, modulos string) {
	t.Helper()
	var e struct {
		MaxUsuarios *int     `json:"max_usuarios"`
		Modulos     []string `json:"modulos"`
	}
	r := c.do("GET", "/v1/conta/plano", nil)
	expect(t, r, 200)
	r.JSON(&e)
	if e.MaxUsuarios != nil {
		usuarios = *e.MaxUsuarios
	}
	return usuarios, strings.Join(e.Modulos, ",")
}

// Sem «aplicar» (a tela atual), reduzir limite ou serviço e aumentar preço não alcança quem já contratou; o restante alcança.
func TestCatalogoSemAplicarNaoPioraQuemContratou(t *testing.T) {
	h := setupConsole(t)
	limpaCatalogo(t, h)
	dono := donoComDuasEtapas(t, h)
	motivo := "condições do plano no teste"
	tela := func(nome string, usuarios int, modulos ...string) map[string]any {
		return map[string]any{"nome": nome, "max_usuarios": usuarios, "max_lojas": 5, "modulos": append([]string{}, modulos...), "ativo": true, "motivo": motivo}
	}
	salvar := func(codigo string, corpo map[string]any) {
		t.Helper()
		expect(t, dono.do("PUT", "/v1/plataforma/planos/"+codigo, corpo), 200)
	}
	contratos := func(id uuid.UUID) (n int) {
		t.Helper()
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM plataforma_contratos WHERE empresa_id = $1`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return
	}

	// aumento de limite alcança
	salvar("rede", tela("Rede", 10))
	sobe, idSobe := empresaNoPlano(t, h, "Empresa Aumento Plano", "rede")
	salvar("rede", tela("Rede", 30))
	if n, _ := condicoesDe(t, sobe); n != 30 || contratos(idSobe) != 0 {
		t.Fatalf("aumento deveria alcançar: %d", n)
	}
	// redução de limite não alcança; a empresa nova recebe
	salvar("rede", tela("Rede", 4))
	if n, _ := condicoesDe(t, sobe); n != 30 || contratos(idSobe) != 1 {
		t.Fatalf("redução alcançou quem já contratou: %d", n)
	}
	nova, _ := empresaNoPlano(t, h, "Empresa Depois Da Reducao", "rede")
	if n, _ := condicoesDe(t, nova); n != 4 {
		t.Fatalf("empresa nova: %d", n)
	}
	// menos serviços também não alcança
	salvar("rede", tela("Rede", 4, "fiscal", "marketing"))
	if _, m := condicoesDe(t, nova); m != "" || contratos(idSobe) != 1 {
		t.Fatalf("serviços retirados de quem já contratou: %q", m)
	}
	// aumento de preço: congela; redução de preço alcança
	salvar("caro", planoCorpo("Caro", motivo, 9, "100", nil))
	_, idPreco := empresaNoPlano(t, h, "Empresa Preco Plano", "caro")
	salvar("caro", planoCorpo("Caro", motivo, 9, "90", nil))
	if contratos(idPreco) != 0 {
		t.Fatal("redução de preço não congela")
	}
	salvar("caro", planoCorpo("Caro", motivo, 9, "120", nil))
	var preco string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT preco_mensal::text FROM plataforma_contratos WHERE empresa_id = $1`, idPreco).Scan(&preco); err != nil || preco != "90.00" {
		t.Fatalf("preço mantido: %s %v", preco, err)
	}
}

func TestCatalogoPrecoPelosCustosEEspelho(t *testing.T) {
	h := setupConsole(t)
	limpaCatalogo(t, h)
	dono := donoComDuasEtapas(t, h)
	motivo := "mensalidade informada em custos"
	custos := func(preco float64) {
		t.Helper()
		expect(t, dono.do("PUT", "/v1/plataforma/custos", map[string]any{"motivo": motivo, "config": map[string]any{"fixos": []any{}, "usd_brl": 5, "gb_brl": 0, "mensagem_brl": 0,
			"planos_brl": map[string]any{"pro": preco}}}), 200)
	}
	espelho := func() (v string) {
		t.Helper()
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT (valor::jsonb -> 'planos_brl' ->> 'pro') FROM plataforma_config WHERE chave = 'custos'`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return
	}
	custos(100)
	_, id := empresaNoPlano(t, h, "Empresa Custos Contrato", "pro")
	custos(150)
	var antigo string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT preco_mensal::text FROM plataforma_contratos WHERE empresa_id = $1`, id).Scan(&antigo); err != nil || antigo != "100" && antigo != "100.00" {
		t.Fatalf("quem já contratou mantém o preço: %s %v", antigo, err)
	}
	if v := espelho(); v != "150" {
		t.Fatalf("espelho depois de custos: %s", v)
	}
	// o preço gravado pelo catálogo também vai para o espelho que a versão anterior lê
	expect(t, dono.do("PUT", "/v1/plataforma/planos/pro", planoCorpo("Pro", motivo, 10, "130", nil)), 200)
	if v := espelho(); v != "130" {
		t.Fatalf("espelho depois do catálogo: %s", v)
	}
}

// Os totais de «Custos» são os mesmos antes e depois da passagem do preço para o catálogo: a instrução da própria migration é aplicada
// sobre a configuração antiga e o resultado é lido pela rota.
func TestCatalogoCustosIguaisDepoisDaPassagem(t *testing.T) {
	h := setupConsole(t)
	limpaCatalogo(t, h)
	dono := donoComDuasEtapas(t, h)
	arq, err := migrations.FS.ReadFile("2610_catalogo_planos.sql")
	if err != nil {
		t.Fatal(err)
	}
	var passagem string
	for _, b := range strings.Split(string(arq), "-- +goose StatementBegin") {
		if bloco, _, _ := strings.Cut(b, "-- +goose StatementEnd"); strings.Contains(bloco, "planos_brl") {
			passagem = bloco
		}
	}
	execSys(t, h, `INSERT INTO plataforma_config (chave, valor) VALUES ('custos', '{"fixos":[{"chave":"vps","nome":"VPS","brl":200}],"usd_brl":5,"gb_brl":0,"mensagem_brl":0,"planos_brl":{"essencial":99.9,"pro":150,"plus":0}}')
		ON CONFLICT (chave) DO UPDATE SET valor = EXCLUDED.valor`)
	execSys(t, h, passagem)
	empresaNoPlano(t, h, "Empresa Total Essencial", "essencial")
	empresaNoPlano(t, h, "Empresa Total Pro", "pro")
	var c struct {
		ReceitaBRL float64 `json:"receita_brl"`
		FixosBRL   float64 `json:"fixos_brl"`
		Config     struct {
			Planos map[string]float64 `json:"planos_brl"`
		} `json:"config"`
	}
	r := dono.do("GET", "/v1/plataforma/custos", nil)
	expect(t, r, 200)
	r.JSON(&c)
	// pela regra anterior: só empresas ativas pagam, pelo valor do plano no JSON (a do dono está em teste)
	if c.FixosBRL != 200 || c.ReceitaBRL < 249.89 || c.ReceitaBRL > 249.91 || c.Config.Planos["essencial"] != 99.9 || c.Config.Planos["pro"] != 150 || c.Config.Planos["plus"] != 0 {
		t.Fatalf("totais: %s", r.Body)
	}
}

// Preço antigo com mais de 2 casas: aparece com 2, e gravar o que aparece não muda nem congela nada.
func TestCatalogoPrecoComMaisCasas(t *testing.T) {
	h := setupConsole(t)
	limpaCatalogo(t, h)
	dono := donoComDuasEtapas(t, h)
	motivo := "preço antigo com três casas"
	execSys(t, h, `UPDATE plataforma_planos SET preco_mensal = 99.999 WHERE codigo = 'pro'`)
	_, id := empresaNoPlano(t, h, "Empresa Tres Casas", "pro")
	var cat catalogoLido
	r := dono.do("GET", "/v1/plataforma/planos", nil)
	r.JSON(&cat)
	for _, p := range cat.Itens {
		if p.Codigo == "pro" && (p.PrecoMensal == nil || *p.PrecoMensal != "100.00") {
			t.Fatalf("preço na lista: %s", r.Body)
		}
	}
	expect(t, dono.do("PUT", "/v1/plataforma/planos/pro", planoCorpo("Pro", motivo, 10, "100.00", nil)), 200)
	expect(t, dono.do("PUT", "/v1/plataforma/planos/pro", planoCorpo("Pro", motivo, 10, "99,999", nil)), 200)
	var preco string
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT preco_mensal::text, (SELECT count(*) FROM plataforma_contratos WHERE empresa_id = $1) FROM plataforma_planos WHERE codigo = 'pro'`, id).Scan(&preco, &n); err != nil || preco != "99.999" || n != 0 {
		t.Fatalf("preço gravado: %s contratos %d %v", preco, n, err)
	}
}

func TestCatalogoServicoArquivado(t *testing.T) {
	h := setupConsole(t)
	limpaCatalogo(t, h)
	dono := donoComDuasEtapas(t, h)
	motivo := "serviço arquivado no teste"
	servico := func(nome string, ativo bool, depende ...string) map[string]any {
		return map[string]any{"nome": nome, "ativo": ativo, "depende": append([]string{}, depende...), "motivo": motivo}
	}
	expect(t, dono.do("PUT", "/v1/plataforma/servicos/teste_velho", servico("Teste Velho", false)), 200)
	expect(t, dono.do("PUT", "/v1/plataforma/servicos/teste_novo", servico("Teste Novo", true, "teste_velho")), 422)
	// quem tinha «todos» perde também o arquivado ao passar para uma lista
	empresaNoPlano(t, h, "Empresa Servico Arquivado", "pro")
	r := dono.do("POST", "/v1/plataforma/planos/pro/previa", map[string]any{"acao": "salvar", "max_usuarios": 10, "max_lojas": 3, "modulos": []string{"fiscal"}})
	expect(t, r, 200)
	var previa previaLida
	r.JSON(&previa)
	if previa.Total != 1 || previa.ComReducao != 1 || !slices.Contains(previa.Empresas[0].PerdeServicos, "teste_velho") || slices.Contains(previa.Empresas[0].PerdeServicos, "fiscal") {
		t.Fatalf("prévia: %s", r.Body)
	}
}

// A criação pelo console confere o plano na própria transação: um plano arquivado no meio do caminho é recusado, sem erro interno.
func TestCatalogoEmpresaNovaEmPlanoArquivado(t *testing.T) {
	h := setupConsole(t)
	limpaCatalogo(t, h)
	execSys(t, h, `UPDATE plataforma_planos SET ativo = false WHERE codigo = 'plus'`)
	for _, plano := range []string{"plus", "nao_existe"} {
		_, err := h.app.IAM.CriarEmpresaConvidada(context.Background(), iam.ConviteEmpresa{Empresa: "Empresa Plano Arquivado", RazaoSocial: "Empresa Plano Arquivado",
			CNPJ: "11222333000181", AdminNome: "Admin", AdminEmail: "arquivado@nitrous.test", Plano: plano})
		var e *apperr.Error
		if !errors.As(err, &e) || e.Kind != apperr.KindInvalid {
			t.Fatalf("%s: %v", plano, err)
		}
	}
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM tenants WHERE nome = 'Empresa Plano Arquivado'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("empresa criada: %d %v", n, err)
	}
}

// precoMantido devolve o preço que a empresa mantém; nil quando não há condições mantidas.
func precoMantido(t *testing.T, h *harness, id uuid.UUID) (mensal, anual string, mantem bool) {
	t.Helper()
	err := h.db.Sys.QueryRow(context.Background(), `SELECT coalesce(round(preco_mensal, 2)::text, ''), coalesce(round(preco_anual, 2)::text, '') FROM plataforma_contratos WHERE empresa_id = $1`, id).Scan(&mensal, &anual)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", false
	}
	if err != nil {
		t.Fatal(err)
	}
	return mensal, anual, true
}

// Retirar o preço, ou informá-lo pela primeira vez, não passa a cobrar quem já contratou: nem por «Custos», nem pelo plano.
func TestCatalogoRetirarEInformarPreco(t *testing.T) {
	h := setupConsole(t)
	limpaCatalogo(t, h)
	dono := donoComDuasEtapas(t, h)
	motivo := "preço retirado e informado"
	custos := func(preco float64) {
		t.Helper()
		expect(t, dono.do("PUT", "/v1/plataforma/custos", map[string]any{"motivo": motivo, "config": map[string]any{"fixos": []any{}, "usd_brl": 5, "gb_brl": 0, "mensagem_brl": 0,
			"planos_brl": map[string]any{"pro": preco}}}), 200)
	}
	salvar := func(codigo string, corpo map[string]any) {
		t.Helper()
		expect(t, dono.do("PUT", "/v1/plataforma/planos/"+codigo, corpo), 200)
	}
	confere := func(id uuid.UUID, mensal, anual string) {
		t.Helper()
		m, a, ok := precoMantido(t, h, id)
		if !ok || m != mensal || a != anual {
			t.Fatalf("condições mantidas: %v %q %q", ok, m, a)
		}
	}

	// «Custos»: 100, retirado, 200
	custos(100)
	_, pelosCustos := empresaNoPlano(t, h, "Empresa Retirada Custos", "pro")
	custos(0)
	custos(200)
	confere(pelosCustos, "100.00", "")

	// primeiro preço de um plano com empresas: elas mantêm «sem preço»
	salvar("novo", planoCorpo("Novo", motivo, 9, "", nil))
	_, semPreco := empresaNoPlano(t, h, "Empresa Sem Preco", "novo")
	salvar("novo", planoCorpo("Novo", motivo, 9, "80", nil))
	confere(semPreco, "", "")

	// preço ausente no corpo mantém o gravado
	salvar("rede", planoCorpo("Rede", motivo, 9, "100", map[string]any{"preco_anual": "1000"}))
	_, rede := empresaNoPlano(t, h, "Empresa Preco Rede", "rede")
	corpo := planoCorpo("Rede", motivo, 9, "100", nil)
	delete(corpo["comercial"].(map[string]any), "preco_mensal")
	salvar("rede", corpo)
	var mensal, anual string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT preco_mensal::text, preco_anual::text FROM plataforma_planos WHERE codigo = 'rede'`).Scan(&mensal, &anual); err != nil || mensal != "100.00" || anual != "1000.00" {
		t.Fatalf("preço perdido: %q %q %v", mensal, anual, err)
	}
	if _, _, ok := precoMantido(t, h, rede); ok {
		t.Fatal("sem mudança não congela")
	}
	// retirada explícita do anual, depois um valor maior
	salvar("rede", planoCorpo("Rede", motivo, 9, "100", map[string]any{"preco_anual": ""}))
	confere(rede, "100.00", "1000.00")
	salvar("rede", planoCorpo("Rede", motivo, 9, "100", map[string]any{"preco_anual": "3000"}))
	confere(rede, "100.00", "1000.00")

	// «todos» retirando o preço pede a confirmação
	salvar("varejo", planoCorpo("Varejo", motivo, 9, "100", nil))
	_, varejo := empresaNoPlano(t, h, "Empresa Preco Varejo", "varejo")
	todos := planoCorpo("Varejo", motivo, 9, "", nil)
	todos["aplicar"] = "todos"
	r := dono.do("PUT", "/v1/plataforma/planos/varejo", todos)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "aceitar_reducao") {
		t.Fatalf("confirmação: %s", r.Body)
	}
	delete(todos, "aplicar")
	salvar("varejo", todos)
	confere(varejo, "100.00", "")
}
