package app_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
)

// PERM-08 (docs/modulos/permissoes-v2.md §5.4, §10 e §25.2): limites de valor por empresa, loja, grupo e pessoa, com a direção de cada chave,
// o espelho (escrita dupla por uma versão) do desconto máximo do funcionário e da alçada, e o efetivo com a origem. Em compat o sistema lê só
// as colunas de hoje (regra 11); em sombra só compara; em ativo vale a hierarquia.

const chaveDesc8 = "vendas.desconto_pedido_pct"

func limites8(c *client, tipo string, id string, linhas ...map[string]any) resp {
	corpo := map[string]any{"sujeito_tipo": tipo, "limites": linhas}
	if id != "" {
		corpo["sujeito_id"] = id
	}
	if linhas == nil {
		corpo["limites"] = []map[string]any{}
	}
	return c.do("PUT", "/v1/acesso/limites", corpo)
}

func linha8(chave, papel string, livre, teto string) map[string]any {
	m := map[string]any{"chave": chave, "papel_regra": papel}
	if livre != "" {
		m["livre_ate"] = livre
	}
	if teto != "" {
		m["teto"] = teto
	}
	return m
}

func contar8(t *testing.T, h *harness, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func efetivo8(t *testing.T, c *client, rota, chave string) map[string]any {
	t.Helper()
	r := c.do("GET", rota, nil)
	expect(t, r, 200)
	var e struct {
		Linhas []map[string]any `json:"linhas"`
	}
	r.JSON(&e)
	for _, l := range e.Linhas {
		if l["chave"] == chave {
			return l
		}
	}
	t.Fatalf("o efetivo não trouxe %s", chave)
	return nil
}

// Desconto no pedido: compat == hoje (inclusive com limites novos configurados), sombra só compara, ativo aplica a hierarquia.
func TestAcessoPERM08DescontoPorModo(t *testing.T) {
	h := setup(t)
	const empresa = "Perm08 Desconto"
	k := montarCampo(t, h, empresa)
	c := k.dono
	ctx := context.Background()
	var tenant uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM tenants WHERE nome = $1`, empresa).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	var grupos []map[string]any
	c.do("GET", "/v1/grupos-acesso", nil).JSON(&grupos)
	vend := ""
	for _, g := range grupos {
		if g["nome"] == "Vendedor" {
			vend = g["id"].(string)
		}
	}
	r := c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Vera Vendedora", "email": "vera@perm08.nitrous.test", "lojas": []string{k.loja},
		"desconto_max_pct": "10", "codigo_gerente": "5151", "acesso": map[string]any{"permitir": true, "grupo_id": vend, "senha": "vendedor-123"}})
	expect(t, r, 201)
	vera := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Marta Gerente", "email": "marta@perm08.nitrous.test", "lojas": []string{k.loja}, "codigo_gerente": "7070", "acesso": map[string]any{"permitir": false}}), 201)
	vc := login(t, h, "vera@perm08.nitrous.test", "vendedor-123")
	var veraUser string
	if err := h.db.Sys.QueryRow(ctx, `SELECT user_id::text FROM funcionarios WHERE id = $1`, vera).Scan(&veraUser); err != nil {
		t.Fatal(err)
	}

	// o espelho do desconto máximo nasce na criação do funcionário e acompanha a coluna (escrita dupla)
	espelho := func() int {
		return contar8(t, h, `SELECT count(*) FROM limites WHERE tenant_id = $1 AND sujeito_tipo = 'usuario' AND sujeito_id = $2 AND chave = $3 AND papel_regra = 'valor' AND origem = 'legado' AND livre_ate = $4`, tenant, veraUser, chaveDesc8, 10)
	}
	if espelho() != 1 {
		t.Fatal("o desconto máximo de 10% deveria ter um espelho em limites")
	}
	setar := func(v string) {
		if _, err := h.db.Sys.Exec(ctx, `UPDATE funcionarios SET desconto_max_pct = $2::numeric WHERE id = $1`, vera, v); err != nil {
			t.Fatal(err)
		}
	}
	setar("100")
	if n := contar8(t, h, `SELECT count(*) FROM limites WHERE tenant_id = $1 AND sujeito_id = $2 AND chave = $3`, tenant, veraUser, chaveDesc8); n != 0 {
		t.Fatalf("100%% é sem limite: o espelho some, vieram %d", n)
	}
	setar("10")
	if espelho() != 1 {
		t.Fatal("voltar a 10% recria o espelho")
	}
	// preenchimento idempotente: rodar de novo a mesma função não duplica nem muda nada
	for i := 0; i < 2; i++ {
		if _, err := h.db.Sys.Exec(ctx, `SELECT app_limite_espelhar_desconto($1, $2)`, tenant, veraUser); err != nil {
			t.Fatal(err)
		}
	}
	if espelho() != 1 || contar8(t, h, `SELECT count(*) FROM limites WHERE tenant_id = $1 AND chave = $2`, tenant, chaveDesc8) != 1 {
		t.Fatal("o preenchimento repetido deveria deixar uma linha só")
	}

	// limites novos configurados (nada disto vale em compat)
	expect(t, limites8(c, "empresa", "", linha8(chaveDesc8, "teto", "", "15")), 200)
	expect(t, limites8(c, "grupo", vend, linha8(chaveDesc8, "valor", "8", "12")), 200)

	corpo := func(desc, codigo string) map[string]any {
		m := map[string]any{"cliente_id": k.x.cliente, "data": "2026-11-08", "condicao": "avista",
			"itens": []map[string]any{{"item_id": k.x.arroz, "quantidade": "2", "desconto": desc, "desconto_tipo": "percentual"}}}
		if codigo != "" {
			m["codigo_gerente"] = codigo
		}
		return m
	}
	modo := func(json string) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, `UPDATE acesso_config SET modo = $2::jsonb WHERE tenant_id = $1`, tenant, json); err != nil {
			t.Fatal(err)
		}
	}
	comoHoje := func(quando string) {
		t.Helper()
		expect(t, vc.do("POST", "/v1/orcamentos", corpo("5", "")), 201)
		expect(t, vc.do("POST", "/v1/orcamentos", corpo("20", "")), 422)
		r := vc.do("POST", "/v1/orcamentos", corpo("20", "5151")) // o código do próprio vendedor não vale
		expect(t, r, 422)
		r = vc.do("POST", "/v1/orcamentos", corpo("20", ""))
		if !strings.Contains(string(r.Body), "acima do seu limite (10.00%)") {
			t.Fatalf("%s: a mensagem de hoje mudou: %s", quando, r.Body)
		}
		expect(t, vc.do("POST", "/v1/orcamentos", corpo("20", "7070")), 201)
	}
	// compat (padrão): idêntico a hoje, mesmo com teto da empresa e limite de grupo configurados
	comoHoje("compat")

	// sombra: aplica a regra de hoje e conta a divergência (o teto de 15% é mais restritivo que o código de gerente sem teto)
	antes := acesso.DivergenciasSombraTotal()[[2]string{"vendas", acesso.MotivoSombraMaisRestrita}]
	modo(`{"vendas":"sombra"}`)
	comoHoje("sombra")
	if depois := acesso.DivergenciasSombraTotal()[[2]string{"vendas", acesso.MotivoSombraMaisRestrita}]; depois <= antes {
		t.Fatalf("a sombra deveria registrar a divergência (teto de 15%%): %d → %d", antes, depois)
	}

	// ativo: a pessoa (10%, espelho do cadastro) substitui o grupo (8%); o teto da empresa corta em 15%, e acima dele nem o código vale
	modo(`{"vendas":"ativo"}`)
	expect(t, vc.do("POST", "/v1/orcamentos", corpo("5", "")), 201)
	expect(t, vc.do("POST", "/v1/orcamentos", corpo("9", "")), 201) // acima do grupo (8%), dentro da pessoa (10%)
	expect(t, vc.do("POST", "/v1/orcamentos", corpo("12", "")), 422)
	expect(t, vc.do("POST", "/v1/orcamentos", corpo("12", "7070")), 201)
	r = vc.do("POST", "/v1/orcamentos", corpo("20", "7070"))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "o código de gerente não autoriza este valor") {
		t.Fatalf("acima do teto, a mensagem deveria dizer que o código não libera: %s", r.Body)
	}

	// o efetivo mostra o número e a origem; o MCP do dono da empresa traz a mesma visão por «meus_limites»
	e := efetivo8(t, c, "/v1/acesso/pessoas/"+veraUser+"/limites", chaveDesc8)
	if e["livre"] != "10" || e["teto"] != "15" || e["em_vigor"] != true || e["hoje_livre"] != "10" {
		t.Fatalf("efetivo da Vera: %v", e)
	}
	if fl := e["fonte_livre"].(map[string]any); fl["tipo"] != "usuario" || fl["legado"] != true {
		t.Fatalf("a origem do livre deveria ser a pessoa (espelho do cadastro): %v", fl)
	}
	if cp := e["cortado_por"].(map[string]any); cp["tipo"] != "empresa" || cp["papel"] != "teto" {
		t.Fatalf("o teto da empresa deveria ter cortado: %v", cp)
	}
	proprio := efetivo8(t, vc, "/v1/eu/limites", chaveDesc8)
	if proprio["livre"] != "10" || proprio["teto"] != "15" {
		t.Fatalf("meus limites da Vera: %v", proprio)
	}
	got, err := chamarMCP(h.sessaoMCP(t, c), "meus_limites", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if want := jsonHTTP(t, c, "/v1/eu/limites"); !jsonIgual8(got, want) {
		t.Fatalf("meus_limites difere do HTTP:\nmcp:  %v\nhttp: %v", got, want)
	}

	// de volta ao compat: tudo como hoje
	modo(`{}`)
	comoHoje("compat de novo")
}

func jsonIgual8(a, b any) bool {
	return reflect.DeepEqual(normalizaJSON(a), normalizaJSON(b))
}

// Alçada: sem nada de novo configurado o ativo responde igual ao compat (a regra espelhada); com teto novo, só o ativo corta.
func TestAcessoPERM08AlcadaEquivalenteEEspelho(t *testing.T) {
	x := novoP22(t, "Perm08 Alcada")
	a := montarAlcada(t, x.admin)
	ctx := context.Background()
	var loja string
	{
		var lojas []map[string]any
		x.admin.do("GET", "/v1/lojas", nil).JSON(&lojas)
		loja = lojas[0]["id"].(string)
	}
	compra := x.admin.do("POST", "/v1/compras-produtos", a.compra(a.emAberto, "15"))
	expect(t, compra, 201)
	idCompra := compra.M()["id"].(string)
	situacao := func() (limite string, exigida bool) {
		t.Helper()
		r := x.admin.do("GET", "/v1/aprovacoes/situacao?tipo=compra&alvo_id="+idCompra, nil)
		expect(t, r, 200)
		return r.M()["limite"].(string), r.M()["exigida"].(bool)
	}
	espelho := func(sujeito string) int {
		return contar8(t, x.h, `SELECT count(*) FROM limites WHERE tenant_id = $1 AND sujeito_tipo = $2 AND chave = 'compras.valor' AND papel_regra = 'padrao' AND origem = 'legado'`, x.tenant, sujeito)
	}
	passos := []struct {
		nome   string
		antes  func()
		limite string
		exige  bool
	}{
		{"empresa 100", func() { definirAlcada(t, x.admin, "compra", "100,00", true, nil) }, "100.00", true},
		{"loja 50 vale mais que a empresa", func() { definirAlcada(t, x.admin, "compra", "50,00", true, loja) }, "50.00", true},
		{"loja 500 (mais folgada) também vale mais", func() { definirAlcada(t, x.admin, "compra", "500,00", true, loja) }, "500.00", false},
		{"loja desligada vale mais que a empresa ligada: sem regra", func() { definirAlcada(t, x.admin, "compra", "500,00", false, loja) }, "", false},
	}
	for _, p := range passos {
		p.antes()
		x.modo(t, `{}`)
		l1, e1 := situacao()
		x.modo(t, `{"compras":"ativo"}`)
		l2, e2 := situacao()
		x.modo(t, `{}`)
		if l1 != p.limite || e1 != p.exige || l2 != l1 || e2 != e1 {
			t.Fatalf("%s: compat %q/%v, ativo %q/%v, esperava %q/%v nos dois", p.nome, l1, e1, l2, e2, p.limite, p.exige)
		}
	}
	if espelho("empresa") != 1 || espelho("loja") != 1 {
		t.Fatal("a empresa e a loja deveriam ter uma linha espelhada cada")
	}
	// remover a regra da loja tira o espelho dela, e a da empresa volta a valer
	var regras []map[string]any
	x.admin.do("GET", "/v1/config/alcada", nil).JSON(&regras)
	for _, rg := range regras {
		if rg["loja_id"] != nil {
			expect(t, x.admin.do("DELETE", "/v1/config/alcada/"+rg["id"].(string), nil), 204)
		}
	}
	if espelho("loja") != 0 || espelho("empresa") != 1 {
		t.Fatal("remover a regra da loja deveria tirar só o espelho dela")
	}

	// teto novo (só vale em ativo): a empresa limita as compras a R$ 30; a regra de hoje (R$ 100) segue sendo a que vale em compat
	definirAlcada(t, x.admin, "compra", "100,00", true, nil)
	expect(t, limites8(x.admin, "empresa", "", linha8("compras.valor", "teto", "30", "")), 200)
	// a linha espelhada não se grava pelo editor (vem da Alçada)
	r := limites8(x.admin, "empresa", "", linha8("compras.valor", "padrao", "10", ""))
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "limite_legado") {
		t.Fatalf("esperava o código limite_legado: %s", r.Body)
	}
	if l, e := situacao(); l != "100.00" || !e {
		t.Fatalf("compat: %q/%v", l, e)
	}
	x.modo(t, `{"compras":"ativo"}`)
	if l, e := situacao(); l != "30.00" || !e {
		t.Fatalf("ativo com teto de R$ 30: %q/%v", l, e)
	}
	x.modo(t, `{}`)
	// o preenchimento da alçada é idempotente
	for i := 0; i < 2; i++ {
		if _, err := x.h.db.Sys.Exec(ctx, `SELECT app_limite_espelhar_alcada(tenant_id, tipo, loja_id, limite, limite_desconto, ativo) FROM alcada_regras`); err != nil {
			t.Fatal(err)
		}
	}
	if espelho("empresa") != 1 {
		t.Fatal("repetir o preenchimento não deve duplicar")
	}
}

// Validação e poder: faixas invertidas, percentual, chaves sem editor, papel que não serve ao sujeito, o espelho do cadastro e o próprio acesso.
func TestAcessoPERM08ValidacaoEPoder(t *testing.T) {
	x := novoP22(t, "Perm08 Validacao")
	grupo := x.grupo(t, "Papel Limites", "papel", []string{"vendas.vendas.ver"}, nil)
	restr := x.grupo(t, "Restricao Limites", "restricao", nil, []string{"vendas.vendas.excluir"})
	_, uid := x.pessoa(t, "Limitada", []string{"config.chaves_api"})

	invalidos := []struct {
		nome string
		r    resp
	}{
		{"teto abaixo do livre", limites8(x.admin, "grupo", grupo, linha8(chaveDesc8, "valor", "20", "10"))},
		{"percentual acima de 100", limites8(x.admin, "grupo", grupo, linha8(chaveDesc8, "valor", "101", ""))},
		{"negativo", limites8(x.admin, "grupo", grupo, linha8(chaveDesc8, "valor", "", "-1"))},
		{"sem valor nenhum", limites8(x.admin, "grupo", grupo, linha8(chaveDesc8, "valor", "", ""))},
		{"chave desconhecida", limites8(x.admin, "grupo", grupo, linha8("vendas.nao_existe", "valor", "1", ""))},
		// limites-56: todas as chaves do catálogo já são conferidas (não sobra «ainda não vale»); o gasto de IA não tem faixa de aprovação
		{"gasto de IA com faixa de aprovação", limites8(x.admin, "grupo", grupo, linha8("ia.gasto_dia", "valor", "1000000", "2000000"))},
		{"gasto de IA em fração de micro-dólar", limites8(x.admin, "grupo", grupo, linha8("ia.gasto_mes", "valor", "1.5", ""))},
		{"padrão num grupo", limites8(x.admin, "grupo", grupo, linha8(chaveDesc8, "padrao", "5", ""))},
		{"valor na empresa", limites8(x.admin, "empresa", "", linha8(chaveDesc8, "valor", "5", ""))},
		{"valor num grupo de restrição", limites8(x.admin, "grupo", restr, linha8(chaveDesc8, "valor", "5", ""))},
		{"teto num grupo papel", limites8(x.admin, "grupo", grupo, linha8(chaveDesc8, "teto", "", "5"))},
		{"duplicada", limites8(x.admin, "grupo", grupo, linha8(chaveDesc8, "valor", "5", ""), linha8(chaveDesc8, "valor", "6", ""))},
		{"grupo que não existe", limites8(x.admin, "grupo", uuid.NewString(), linha8(chaveDesc8, "valor", "5", ""))},
		{"loja sem id", limites8(x.admin, "loja", "", linha8(chaveDesc8, "teto", "", "5"))},
	}
	for _, c := range invalidos {
		if c.r.Status != 422 {
			t.Errorf("%s: esperava 422, veio %d: %s", c.nome, c.r.Status, c.r.Body)
		}
	}
	// válidos: grupo de restrição só com teto; o mesmo salvo duas vezes dá o mesmo resultado (idempotente)
	for i := 0; i < 2; i++ {
		expect(t, limites8(x.admin, "grupo", restr, linha8(chaveDesc8, "teto", "", "6")), 200)
	}
	if n := contar8(t, x.h, `SELECT count(*) FROM limites WHERE tenant_id = $1 AND sujeito_id = $2`, x.tenant, restr); n != 1 {
		t.Fatalf("salvar duas vezes deveria deixar uma linha: %d", n)
	}
	var lista struct {
		Limites []map[string]any `json:"limites"`
	}
	r := x.admin.do("GET", "/v1/acesso/limites?sujeito_tipo=grupo&sujeito_id="+restr, nil)
	expect(t, r, 200)
	r.JSON(&lista)
	if len(lista.Limites) != 1 || lista.Limites[0]["teto"] != "6" || lista.Limites[0]["legado"] != false {
		t.Fatalf("lista do grupo: %s", r.Body)
	}
	// lista vazia tira os limites manuais do sujeito
	expect(t, limites8(x.admin, "grupo", restr), 200)
	if n := contar8(t, x.h, `SELECT count(*) FROM limites WHERE tenant_id = $1 AND sujeito_id = $2`, x.tenant, restr); n != 0 {
		t.Fatalf("lista vazia deveria apagar: %d", n)
	}

	// o ajuste da pessoa: o desconto máximo vem do cadastro do funcionário (409), mas a pessoa pode ter outras chaves
	expect(t, limites8(x.admin, "usuario", uid, linha8(chaveDesc8, "valor", "7", "")), 409)
	// ninguém altera os próprios limites
	var eu map[string]any
	x.admin.do("GET", "/v1/auth/me", nil).JSON(&eu)
	r = limites8(x.admin, "usuario", eu["user_id"].(string), linha8("vendas.alcada_valor", "valor", "100", ""))
	expect(t, r, 403)
	if !strings.Contains(string(r.Body), "acesso_proprio") {
		t.Fatalf("esperava acesso_proprio: %s", r.Body)
	}
	// quem não tem config.grupos não vê nem altera
	sem, _ := x.pessoa(t, "SemAdmin", []string{"vendas.vendas.ver"})
	expect(t, sem.do("GET", "/v1/acesso/limites/catalogo", nil), 403)
	expect(t, sem.do("GET", "/v1/acesso/limites?sujeito_tipo=empresa", nil), 403)
	expect(t, limites8(sem, "empresa", "", linha8(chaveDesc8, "teto", "", "5")), 403)
	// mas qualquer pessoa vê os próprios limites
	expect(t, sem.do("GET", "/v1/eu/limites", nil), 200)

	// o catálogo traz as chaves com a direção e quais o editor grava
	var cat []map[string]any
	r = x.admin.do("GET", "/v1/acesso/limites/catalogo", nil)
	expect(t, r, 200)
	r.JSON(&cat)
	achou := map[string]map[string]any{}
	for _, c := range cat {
		achou[c["chave"].(string)] = c
	}
	if achou["vendas.entrada_min_pct"]["direcao"] != "min" || achou[chaveDesc8]["editavel"] != true || achou["vendas.parcelas_max"]["editavel"] != true || achou["ia.proposta_valor_max"]["editavel"] != true || achou["compras.mensal_valor"]["editavel"] != true || achou["compras.valor"]["exclusivo"] != true {
		t.Fatalf("catálogo: %v", achou)
	}
}

// A situação da alçada mostra a régua de quem pediu a aprovação, não a de quem olha (em sombra vale a regra de hoje para todos).
func TestAcessoPERM08SituacaoDaAlcadaUsaQuemPediu(t *testing.T) {
	x := novoP22(t, "Perm08 Pedinte")
	a := montarAlcada(t, x.admin)
	compra := x.admin.do("POST", "/v1/compras-produtos", a.compra(a.emAberto, "15")) // total R$ 150
	expect(t, compra, 201)
	idCompra := compra.M()["id"].(string)
	definirAlcada(t, x.admin, "compra", "1000,00", true, nil)
	ped, pedUid := x.pessoa(t, "Pedinte Alcada", []string{"alcada.solicitar"})
	expect(t, limites8(x.admin, "usuario", pedUid, linha8("compras.valor", "valor", "100", "")), 200)
	situacao := func(c *client) (string, bool) {
		t.Helper()
		r := c.do("GET", "/v1/aprovacoes/situacao?tipo=compra&alvo_id="+idCompra, nil)
		expect(t, r, 200)
		return r.M()["limite"].(string), r.M()["exigida"].(bool)
	}
	x.modo(t, `{"compras":"ativo"}`)
	solicitar(t, ped, "compra", idCompra) // para o pedinte (limite de R$ 100) a compra de R$ 150 precisa de aprovação
	for nome, c := range map[string]*client{"o administrador": x.admin, "o pedinte": ped} {
		if l, e := situacao(c); l != "100.00" || !e {
			t.Fatalf("ativo, visto por %s: esperava a régua de quem pediu (100.00/true), veio %q/%v", nome, l, e)
		}
	}
	x.modo(t, `{"compras":"sombra"}`)
	for nome, c := range map[string]*client{"o administrador": x.admin, "o pedinte": ped} {
		if l, e := situacao(c); l != "1000.00" || e {
			t.Fatalf("sombra, visto por %s: vale a regra de hoje (1000.00/false), veio %q/%v", nome, l, e)
		}
	}
}

// Anti-escalada (invariante 4 do §5.6, ameaça A1): quem edita não dá a ninguém um limite maior que o seu, nem eleva o próprio limite por um
// grupo de que faz parte ou pela empresa que vale para si. O administrador («*») fica de fora, como na concessão de permissões.
func TestAcessoPERM08AntiEscalada(t *testing.T) {
	x := novoP22(t, "Perm08 Anti")
	const alc = "vendas.alcada_valor"
	ed, edUid := x.pessoa(t, "Editor Limites", []string{"config.grupos"})
	_, alvoUid := x.pessoa(t, "Alvo Limites", []string{"config.grupos"})
	g := x.grupo(t, "Grupo Alvo Limites", "papel", []string{"vendas.vendas.ver"}, nil)
	// o limite do editor: livre até 1000 (o administrador dá; ele mesmo não poderia)
	expect(t, limites8(x.admin, "usuario", edUid, linha8(alc, "valor", "1000", "")), 200)

	recusa := func(r resp, codigo string) {
		t.Helper()
		expect(t, r, 403)
		if !strings.Contains(string(r.Body), codigo) {
			t.Fatalf("esperava %s: %s", codigo, r.Body)
		}
	}
	// acima do que o editor tem: recusado em qualquer sujeito (grupo e pessoa), no livre ou só no teto
	recusa(limites8(ed, "grupo", g, linha8(alc, "valor", "5000", "")), "limite_acima_do_seu")
	recusa(limites8(ed, "grupo", g, linha8(alc, "valor", "", "5000")), "limite_acima_do_seu")
	recusa(limites8(ed, "usuario", alvoUid, linha8(alc, "valor", "5000", "")), "limite_acima_do_seu")
	if n := contar8(t, x.h, `SELECT count(*) FROM limites WHERE tenant_id = $1 AND sujeito_id IN ($2, $3)`, x.tenant, g, alvoUid); n != 0 {
		t.Fatalf("o recusado não pode gravar nada: %d", n)
	}
	// até o que o editor tem (igual ou menor, com teto folgado) passa
	expect(t, limites8(ed, "grupo", g, linha8(alc, "valor", "1000", "")), 200)
	expect(t, limites8(ed, "grupo", g, linha8(alc, "valor", "500", "5000")), 200)
	expect(t, limites8(ed, "usuario", alvoUid, linha8(alc, "valor", "800", "")), 200)
	if n := contar8(t, x.h, `SELECT count(*) FROM limites WHERE tenant_id = $1 AND sujeito_id IN ($2, $3) AND origem = 'manual'`, x.tenant, g, alvoUid); n != 2 {
		t.Fatalf("o permitido deveria gravar: %d", n)
	}
	// cortar é sempre permitido (o teto da empresa baixa o limite do próprio editor), mas tirá-lo de volta o elevaria: 403 acesso_proprio
	expect(t, limites8(ed, "empresa", "", linha8(alc, "teto", "", "100")), 200)
	recusa(limites8(ed, "empresa", ""), "acesso_proprio")
	if n := contar8(t, x.h, `SELECT count(*) FROM limites WHERE tenant_id = $1 AND sujeito_tipo = 'empresa' AND chave = $2`, x.tenant, alc); n != 1 {
		t.Fatalf("a recusa desfaz tudo (o teto fica): %d", n)
	}
	// o administrador não passa por essa conferência
	expect(t, limites8(x.admin, "grupo", g, linha8(alc, "valor", "99999", "")), 200)
	expect(t, limites8(x.admin, "empresa", ""), 200)

	// um grupo de restrição de que o editor faz parte: tirar o teto dele eleva o limite do próprio editor
	ed2, ed2Uid := x.pessoa(t, "Editor Dois Limites", []string{"config.grupos"})
	restr := x.grupo(t, "Restricao Anti Limites", "restricao", nil, []string{"vendas.vendas.excluir"})
	expect(t, limites8(x.admin, "grupo", restr, linha8(alc, "teto", "", "200")), 200)
	expect(t, x.atribuir(t, x.admin, ed2Uid, restr), 200)
	recusa(limites8(ed2, "grupo", restr), "acesso_proprio")
	expect(t, limites8(ed2, "grupo", restr, linha8(alc, "teto", "", "100")), 200) // baixar o corte do próprio grupo é cortar: passa
	if n := contar8(t, x.h, `SELECT count(*) FROM limites WHERE tenant_id = $1 AND sujeito_id = $2 AND teto = 100`, x.tenant, restr); n != 1 {
		t.Fatalf("o corte menor deveria gravar: %d", n)
	}
}

// Isolamento: limites tem RLS e FK composta; a outra empresa não vê, não grava e não referencia.
func TestIsolamentoLimitesPERM08(t *testing.T) {
	x := novoP22(t, "Perm08 Iso A")
	b, emailB := x.h.empresa("Perm08 Iso B")
	tenantB := tenantDe(t, x.h, emailB)
	ctx := context.Background()
	gA := x.grupo(t, "Iso Limites A", "papel", []string{"vendas.vendas.ver"}, nil)
	expect(t, limites8(x.admin, "grupo", gA, linha8(chaveDesc8, "valor", "5", "9")), 200)
	expect(t, limites8(x.admin, "empresa", "", linha8(chaveDesc8, "teto", "", "20")), 200)

	// a API da B não enxerga nem referencia o grupo da A
	if r := b.do("GET", "/v1/acesso/limites?sujeito_tipo=grupo&sujeito_id="+gA, nil); r.Status != 422 && r.Status != 404 {
		t.Fatalf("a B não deveria listar limites do grupo da A: %d %s", r.Status, r.Body)
	}
	if r := limites8(b, "grupo", gA, linha8(chaveDesc8, "valor", "5", "")); r.Status != 422 && r.Status != 404 {
		t.Fatalf("a B não deveria gravar no grupo da A: %d %s", r.Status, r.Body)
	}
	var listaB struct {
		Limites []map[string]any `json:"limites"`
	}
	rb := b.do("GET", "/v1/acesso/limites?sujeito_tipo=empresa", nil)
	expect(t, rb, 200)
	rb.JSON(&listaB)
	if len(listaB.Limites) != 0 {
		t.Fatalf("a empresa B não tem limite configurado: %s", rb.Body)
	}
	// RLS no banco
	txEmpresa(t, x.h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
		var outras int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM limites WHERE tenant_id <> app_tenant()`).Scan(&outras); err != nil {
			return err
		}
		if outras != 0 {
			t.Fatalf("a empresa B enxerga %d linha(s) de limites da A", outras)
		}
		if tag, err := tx.Exec(ctx, `DELETE FROM limites WHERE tenant_id = $1`, x.tenant); err != nil || tag.RowsAffected() != 0 {
			t.Fatalf("B apagou limite da A: %v %v", tag, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO limites (tenant_id, sujeito_tipo, sujeito_id, chave, papel_regra, livre_ate) VALUES ($1, 'empresa', $1, 'vendas.x_invasao', 'padrao', 1)`, x.tenant); err == nil {
			t.Fatal("B gravou limite com o tenant da A")
		}
		return nil
	})
	// FK composta: nem direto no banco uma linha da B referencia um usuário da A em por_id
	var uA string
	if err := x.h.db.Sys.QueryRow(ctx, `SELECT id::text FROM users WHERE tenant_id = $1 LIMIT 1`, x.tenant).Scan(&uA); err != nil {
		t.Fatal(err)
	}
	_, err := x.h.db.Sys.Exec(ctx, `INSERT INTO limites (tenant_id, sujeito_tipo, sujeito_id, chave, papel_regra, livre_ate, por_id) VALUES ($1, 'empresa', $1, 'vendas.alcada_valor', 'teto', 1, $2)`, tenantB, uA)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("a FK composta deveria barrar referência de outra empresa: %v", err)
	}
}
