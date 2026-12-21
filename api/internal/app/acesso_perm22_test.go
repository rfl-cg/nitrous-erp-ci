package app_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/acesso"
)

// PERM-22 (docs/modulos/permissoes-v2.md §5.2, §5.4, §24 e §29.2): vários grupos por pessoa (papel, complemento, restrição), negações,
// ajustes individuais tri-estado e a visão efetiva. Tudo só vale nos módulos em modo «ativo»; em compat e em sombra o grupo principal
// segue sendo o único que decide (regra 11). A ação de prova é config.equipes.ver: o mesmo teste passa pela rota HTTP e pela ferramenta MCP.

const acao22 = "config.equipes.ver"

type p22 struct {
	h      *harness
	admin  *client
	tenant uuid.UUID
}

func novoP22(t *testing.T, nome string) p22 {
	t.Helper()
	h := setup(t)
	admin, email := h.empresa(nome)
	return p22{h: h, admin: admin, tenant: tenantDe(t, h, email)}
}

func (x p22) modo(t *testing.T, json string) {
	t.Helper()
	if _, err := x.h.db.Sys.Exec(context.Background(), `UPDATE acesso_config SET modo = $2::jsonb WHERE tenant_id = $1`, x.tenant, json); err != nil {
		t.Fatal(err)
	}
}

func (x p22) grupo(t *testing.T, nome, tipo string, permissoes, negadas []string) string {
	t.Helper()
	if permissoes == nil {
		permissoes = []string{}
	}
	corpo := map[string]any{"nome": nome, "permissoes": permissoes, "tipo": tipo}
	if negadas != nil {
		corpo["negadas"] = negadas
	}
	r := x.admin.do("POST", "/v1/grupos-acesso", corpo)
	expect(t, r, 201)
	return r.M()["id"].(string)
}

// pessoa cria um funcionário num grupo papel novo (com as permissões dadas) e devolve o cliente logado e o id do usuário.
func (x p22) pessoa(t *testing.T, nome string, permissoes []string) (*client, string) {
	t.Helper()
	c, _ := usuarioNoGrupo(t, x.h, x.admin, nome, permissoes)
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	id := me["user_id"].(string)
	if _, err := x.h.db.Sys.Exec(context.Background(), `UPDATE users SET email_confirmado = true WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	return c, id
}

func (x p22) atribuir(t *testing.T, por *client, usuario string, grupos ...string) resp {
	t.Helper()
	lista := make([]map[string]any, 0, len(grupos))
	for _, g := range grupos {
		lista = append(lista, map[string]any{"grupo_id": g})
	}
	return por.do("PUT", "/v1/acesso/pessoas/"+usuario+"/grupos", map[string]any{"grupos": lista})
}

// ajustar grava um ajuste só (ou nenhum, com efeito vazio = herda).
func (x p22) ajustar(t *testing.T, por *client, usuario, acao, efeito string) resp {
	t.Helper()
	lista := []map[string]any{}
	if efeito != "" {
		lista = append(lista, map[string]any{"acao": acao, "efeito": efeito, "motivo": "teste do PERM-22"})
	}
	return por.do("PUT", "/v1/acesso/pessoas/"+usuario+"/ajustes", map[string]any{"ajustes": lista})
}

func status(c *client, rota string) int { return c.do("GET", rota, nil).Status }

func efetivo22(t *testing.T, c *client, usuario, acao string) map[string]any {
	t.Helper()
	var e struct {
		Linhas []map[string]any `json:"linhas"`
	}
	r := c.do("GET", "/v1/acesso/pessoas/"+usuario+"/efetivo", nil)
	expect(t, r, 200)
	r.JSON(&e)
	for _, l := range e.Linhas {
		if l["chave"] == acao {
			return l
		}
	}
	t.Fatalf("a visão efetiva não trouxe %s", acao)
	return nil
}

// Em compat e em sombra nada muda; em ativo valem complementos, restrições, negações de papel e ajustes, na ordem de força do §5.4.
func TestAcessoPERM22CamadasPorHTTPeMCP(t *testing.T) {
	x := novoP22(t, "Perm22 Camadas")
	u, uid := x.pessoa(t, "Vend22", []string{"config.chaves_api"})
	sessao := x.h.sessaoMCP(t, u)
	compl := x.grupo(t, "Comp Equipes", "complemento", []string{acao22}, nil)
	restr := x.grupo(t, "Sem Equipes", "restricao", nil, []string{acao22})
	nega := x.grupo(t, "Papel Nega Equipes", "papel", nil, []string{acao22})
	pode := func() (http, mcp bool) {
		_, recusou := chamarOuRecusa(sessao, "listar_equipes", map[string]any{})
		return status(u, "/v1/equipes") == 200, !recusou
	}
	esperar := func(quando string, http, mcp bool) {
		t.Helper()
		h, m := pode()
		if h != http || m != mcp {
			t.Fatalf("%s: HTTP=%v MCP=%v, esperava %v e %v", quando, h, m, http, mcp)
		}
	}

	// compat: o complemento é gravado mas não vale (a empresa nunca ligou nada)
	expect(t, x.atribuir(t, x.admin, uid, compl), 200)
	esperar("compat com complemento", false, false)
	// sombra: continua valendo o grupo principal
	x.modo(t, `{"config":"sombra"}`)
	esperar("sombra com complemento", false, false)

	// ativo: o complemento soma ao papel
	x.modo(t, `{"config":"ativo"}`)
	esperar("ativo com complemento", true, true)
	if l := efetivo22(t, x.admin, uid, acao22); l["novo"] != true || l["em_vigor"] != true || l["compat"] != false || l["codigo"] != acesso.MotivoConcedida {
		t.Fatalf("visão efetiva do complemento: %v", l)
	}
	// o /me da pessoa não esconde o que as camadas concedem
	var me map[string]any
	u.do("GET", "/v1/auth/me", nil).JSON(&me)
	if !strings.Contains(string(mustJSON(me["permissoes"])), acao22) {
		t.Fatalf("o /me deveria trazer a permissão do complemento: %v", me["permissoes"])
	}

	// P4: a restrição vence a concessão, e o ajuste «liga» não a desfaz
	expect(t, x.atribuir(t, x.admin, uid, compl, restr), 200)
	esperar("restrição", false, false)
	expect(t, x.ajustar(t, x.admin, uid, acao22, "liga"), 200)
	esperar("restrição + ajuste liga", false, false)
	if l := efetivo22(t, x.admin, uid, acao22); l["codigo"] != acesso.MotivoNegadaRestricao || l["em_vigor"] != false {
		t.Fatalf("a visão efetiva deveria citar a restrição: %v", l)
	}
	u.do("GET", "/v1/auth/me", nil).JSON(&me)
	if neg, _ := me["permissoes_negadas"].([]any); len(neg) != 1 || neg[0] != acao22 {
		t.Fatalf("o /me deveria listar a negação: %v", me["permissoes_negadas"])
	}

	// sem a restrição: complemento + ajuste liga valem
	expect(t, x.atribuir(t, x.admin, uid, compl), 200)
	esperar("sem restrição, com ajuste liga", true, true)

	// negação de um grupo papel vence a concessão do complemento; só o ajuste «liga» a desfaz
	expect(t, x.ajustar(t, x.admin, uid, acao22, ""), 200) // herda
	expect(t, x.atribuir(t, x.admin, uid, compl, nega), 200)
	esperar("papel que nega", false, false)
	expect(t, x.ajustar(t, x.admin, uid, acao22, "liga"), 200)
	esperar("papel que nega + ajuste liga", true, true)
	if l := efetivo22(t, x.admin, uid, acao22); l["codigo"] != acesso.MotivoAjusteLiga || l["ajuste"] != "liga" {
		t.Fatalf("a visão efetiva deveria citar o ajuste: %v", l)
	}

	// ajuste «desliga» nega por cima das concessões; «herda» (tirar o ajuste) devolve o que os grupos dão
	expect(t, x.atribuir(t, x.admin, uid, compl), 200)
	expect(t, x.ajustar(t, x.admin, uid, acao22, "desliga"), 200)
	esperar("ajuste desliga", false, false)
	expect(t, x.ajustar(t, x.admin, uid, acao22, ""), 200)
	esperar("herda", true, true)

	// voltar a compat desliga tudo na hora (o grupo principal não dá a ação)
	x.modo(t, `{}`)
	esperar("de volta ao compat", false, false)
}

// A ordem dos grupos adicionais não muda a visão efetiva (P2), pela API.
func TestAcessoPERM22OrdemDosGruposPelaAPI(t *testing.T) {
	x := novoP22(t, "Perm22 Ordem")
	x.modo(t, `{"config":"ativo"}`)
	_, a := x.pessoa(t, "Ordem A", []string{"config.chaves_api"})
	_, b := x.pessoa(t, "Ordem B", []string{"config.chaves_api"})
	g1 := x.grupo(t, "O1 Comp", "complemento", []string{acao22, "vendas.vendas.ver"}, nil)
	g2 := x.grupo(t, "O2 Restr", "restricao", nil, []string{"vendas.vendas.ver"})
	g3 := x.grupo(t, "O3 Nega", "papel", nil, []string{acao22})
	expect(t, x.atribuir(t, x.admin, a, g1, g2, g3), 200)
	expect(t, x.atribuir(t, x.admin, b, g3, g1, g2), 200)
	// compara o que não depende de qual é o grupo principal de cada pessoa: a decisão, o motivo e a origem quando é um dos três grupos
	ler := func(id string) string {
		var e struct {
			Linhas []struct {
				Chave   string `json:"chave"`
				Novo    bool   `json:"novo"`
				EmVigor bool   `json:"em_vigor"`
				Codigo  string `json:"codigo"`
				Origem  struct {
					Nome string `json:"nome"`
				} `json:"origem"`
			} `json:"linhas"`
		}
		r := x.admin.do("GET", "/v1/acesso/pessoas/"+id+"/efetivo", nil)
		expect(t, r, 200)
		r.JSON(&e)
		var b strings.Builder
		for _, l := range e.Linhas {
			origem := ""
			if strings.HasPrefix(l.Origem.Nome, "O1") || strings.HasPrefix(l.Origem.Nome, "O2") || strings.HasPrefix(l.Origem.Nome, "O3") {
				origem = l.Origem.Nome
			}
			b.WriteString(fmt.Sprintf("%s|%v|%v|%s|%s\n", l.Chave, l.Novo, l.EmVigor, l.Codigo, origem))
		}
		return b.String()
	}
	if ler(a) != ler(b) {
		t.Fatal("a ordem dos grupos adicionais mudou a visão efetiva")
	}
	if l := efetivo22(t, x.admin, a, "vendas.vendas.ver"); l["novo"] != false || l["codigo"] != acesso.MotivoNegadaRestricao {
		t.Fatalf("a restrição deveria vencer o complemento: %v", l)
	}
}

// O tri-estado persiste: liga, desliga e herda (sem linha) voltam como foram gravados, com quem gravou.
func TestAcessoPERM22AjustesPersistem(t *testing.T) {
	x := novoP22(t, "Perm22 Persistência")
	_, uid := x.pessoa(t, "Persiste", []string{"config.chaves_api"})
	r := x.admin.do("PUT", "/v1/acesso/pessoas/"+uid+"/ajustes", map[string]any{"ajustes": []map[string]any{
		{"acao": acao22, "efeito": "liga", "motivo": "Cobre a supervisora nas férias"},
		{"acao": "vendas.vendas.excluir", "efeito": "desliga", "motivo": "Sem exclusão no período de teste"},
	}})
	expect(t, r, 200)
	var p struct {
		Ajustes []map[string]any `json:"ajustes"`
	}
	x.admin.do("GET", "/v1/acesso/pessoas/"+uid, nil).JSON(&p)
	if len(p.Ajustes) != 2 || p.Ajustes[0]["acao"] != acao22 || p.Ajustes[0]["efeito"] != "liga" || p.Ajustes[1]["efeito"] != "desliga" || p.Ajustes[0]["por"] == "" || p.Ajustes[0]["motivo"] != "Cobre a supervisora nas férias" {
		t.Fatalf("ajustes gravados: %v", p.Ajustes)
	}
	// o resumo da lista conta os ajustes
	var lista []map[string]any
	x.admin.do("GET", "/v1/acesso/pessoas", nil).JSON(&lista)
	achou := false
	for _, l := range lista {
		if l["id"] == uid {
			achou = true
			if l["ajustes"] != float64(2) || l["grupos_adicionais"] != float64(0) {
				t.Fatalf("resumo: %v", l)
			}
		}
	}
	if !achou {
		t.Fatal("a pessoa não apareceu na lista")
	}
	// um ajuste sai (herda) e o outro continua
	expect(t, x.admin.do("PUT", "/v1/acesso/pessoas/"+uid+"/ajustes", map[string]any{"ajustes": []map[string]any{{"acao": "vendas.vendas.excluir", "efeito": "desliga", "motivo": "Sem exclusão no período de teste"}}}), 200)
	x.admin.do("GET", "/v1/acesso/pessoas/"+uid, nil).JSON(&p)
	if len(p.Ajustes) != 1 || p.Ajustes[0]["acao"] != "vendas.vendas.excluir" {
		t.Fatalf("depois de tirar um: %v", p.Ajustes)
	}
	// recusas de formato: sem motivo, efeito inválido, curinga, ação desconhecida, repetida
	for nome, aj := range map[string][]map[string]any{
		"sem motivo":   {{"acao": acao22, "efeito": "liga", "motivo": ""}},
		"herda":        {{"acao": acao22, "efeito": "herda", "motivo": "tentando gravar herda"}},
		"curinga":      {{"acao": "vendas.*", "efeito": "liga", "motivo": "curinga não vale"}},
		"desconhecida": {{"acao": "nao.existe.nada", "efeito": "liga", "motivo": "ação fora do catálogo"}},
		"repetida":     {{"acao": acao22, "efeito": "liga", "motivo": "primeira"}, {"acao": acao22, "efeito": "desliga", "motivo": "segunda"}},
	} {
		if r := x.admin.do("PUT", "/v1/acesso/pessoas/"+uid+"/ajustes", map[string]any{"ajustes": aj}); r.Status != 422 && r.Status != 400 {
			t.Fatalf("%s deveria ser recusado: %d %s", nome, r.Status, r.Body)
		}
	}
	// os grupos adicionais com vigência também persistem
	g := x.grupo(t, "Vigência P22", "complemento", []string{acao22}, nil)
	r = x.admin.do("PUT", "/v1/acesso/pessoas/"+uid+"/grupos", map[string]any{"grupos": []map[string]any{{"grupo_id": g, "valido_de": "2030-01-01T00:00:00Z", "valido_ate": "2030-02-01T00:00:00Z", "motivo": "Cobertura de férias"}}})
	expect(t, r, 200)
	var q struct {
		Grupos []map[string]any `json:"grupos"`
	}
	x.admin.do("GET", "/v1/acesso/pessoas/"+uid, nil).JSON(&q)
	if len(q.Grupos) != 1 || q.Grupos[0]["tipo"] != "complemento" || q.Grupos[0]["valido_ate"] == nil || q.Grupos[0]["motivo"] != "Cobertura de férias" {
		t.Fatalf("grupo adicional gravado: %v", q.Grupos)
	}
	// vigência invertida e grupo principal como adicional são recusados
	if r := x.admin.do("PUT", "/v1/acesso/pessoas/"+uid+"/grupos", map[string]any{"grupos": []map[string]any{{"grupo_id": g, "valido_de": "2030-02-01T00:00:00Z", "valido_ate": "2030-01-01T00:00:00Z"}}}); r.Status != 422 {
		t.Fatalf("vigência invertida deveria ser recusada: %d %s", r.Status, r.Body)
	}
	if r := x.atribuir(t, x.admin, uid, grupoID(t, x.admin, "Persiste")); r.Status != 422 {
		t.Fatalf("o grupo principal não entra como adicional: %d %s", r.Status, r.Body)
	}
	// grupo de restrição não tem permissões; grupo principal precisa ser papel
	if r := x.admin.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Restrição com permissão", "permissoes": []string{acao22}, "tipo": "restricao"}); r.Status != 422 {
		t.Fatalf("restrição com permissões deveria ser recusada: %d %s", r.Status, r.Body)
	}
	if r := x.admin.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Nega tudo", "permissoes": []string{}, "tipo": "restricao", "negadas": []string{"*"}}); r.Status != 422 {
		t.Fatalf("negar «*» deveria ser recusado (invariante 6): %d %s", r.Status, r.Body)
	}
	restr := x.grupo(t, "Restr principal", "restricao", nil, []string{acao22})
	var meAdmin map[string]any
	x.admin.do("GET", "/v1/auth/me", nil).JSON(&meAdmin)
	loja := meAdmin["loja_atual"].(map[string]any)["id"].(string)
	r = x.admin.do("POST", "/v1/funcionarios", map[string]any{"nome": "Principal restrição", "email": "principal-restricao@nitrous.test", "lojas": []string{loja},
		"horario": map[string]any{"entrada": "00:00", "inicio_almoco": "12:00", "fim_almoco": "12:00", "saida": "23:59", "dias": []int{0, 1, 2, 3, 4, 5, 6}},
		"acesso":  map[string]any{"permitir": true, "grupo_id": restr, "senha": "senha-do-grupo-123"}})
	if r.Status != 422 {
		t.Fatalf("grupo de restrição não pode ser o principal: %d %s", r.Status, r.Body)
	}
}

// Sem escalada (PodeConceder estendido, §29.2), sem mexer no próprio acesso (invariante 4) e sem tocar em quem tem mais poder.
func TestAcessoPERM22SemEscalada(t *testing.T) {
	x := novoP22(t, "Perm22 Escalada")
	gestor, gid := x.pessoa(t, "Gestor22", []string{"config.grupos", acao22})
	_, uid := x.pessoa(t, "Alvo22", []string{acao22})
	fin := x.grupo(t, "Pagar22", "complemento", []string{"financeiro.pagar.ver"}, nil)
	equipes := x.grupo(t, "Equipes22", "complemento", []string{acao22}, nil)
	restrFin := x.grupo(t, "Sem pagar22", "restricao", nil, []string{"financeiro.pagar.ver"})

	// dar o que o gestor não tem
	if r := x.atribuir(t, gestor, uid, fin); r.Status != 403 {
		t.Fatalf("o gestor não pode dar um complemento que ele não tem: %d %s", r.Status, r.Body)
	}
	if r := x.ajustar(t, gestor, uid, "financeiro.pagar.ver", "liga"); r.Status != 403 {
		t.Fatalf("o gestor não pode ligar o que ele não tem: %d %s", r.Status, r.Body)
	}
	// o que ele tem, pode dar; restringir é sempre permitido
	expect(t, x.atribuir(t, gestor, uid, equipes), 200)
	expect(t, x.ajustar(t, gestor, uid, "financeiro.pagar.ver", "desliga"), 200)
	expect(t, x.atribuir(t, gestor, uid, equipes, restrFin), 200)
	// tirar uma restrição que negava o que ele não tem é afrouxar: recusado
	if r := x.atribuir(t, gestor, uid, equipes); r.Status != 403 {
		t.Fatalf("tirar a restrição de algo que o gestor não tem deveria ser recusado: %d %s", r.Status, r.Body)
	}
	// tirar um «desliga» de uma ação que o gestor não tem também
	if r := x.ajustar(t, gestor, uid, "financeiro.pagar.ver", ""); r.Status != 403 {
		t.Fatalf("tirar o desliga de uma ação que o gestor não tem: %d %s", r.Status, r.Body)
	}
	// tirar negação de um grupo editado: o gestor não tem financeiro.pagar.ver
	if r := gestor.do("PUT", "/v1/grupos-acesso/"+restrFin, map[string]any{"nome": "Sem pagar22", "permissoes": []string{}, "negadas": []string{}}); r.Status != 403 {
		t.Fatalf("o gestor não pode afrouxar a negação do grupo: %d %s", r.Status, r.Body)
	}
	// invariante 4: ninguém mexe no próprio acesso
	r := x.atribuir(t, gestor, gid, equipes)
	if r.Status != 403 || !strings.Contains(string(r.Body), "acesso_proprio") {
		t.Fatalf("mexer no próprio acesso: %d %s", r.Status, r.Body)
	}
	if r := x.ajustar(t, gestor, gid, acao22, "desliga"); r.Status != 403 {
		t.Fatalf("ajustar a si mesmo: %d %s", r.Status, r.Body)
	}
	// quem tem mais poder (o administrador) não é alterado por quem tem menos
	var me map[string]any
	x.admin.do("GET", "/v1/auth/me", nil).JSON(&me)
	if r := x.atribuir(t, gestor, me["user_id"].(string), equipes); r.Status != 403 {
		t.Fatalf("o gestor não pode mexer no acesso do administrador: %d %s", r.Status, r.Body)
	}
	// sem config.grupos nada disso existe
	semPoder, _ := x.pessoa(t, "Sem poder22", []string{"config.chaves_api"})
	for _, rota := range []string{"/v1/acesso/pessoas", "/v1/acesso/pessoas/" + uid, "/v1/acesso/pessoas/" + uid + "/efetivo"} {
		if status(semPoder, rota) != 403 {
			t.Fatalf("%s deveria exigir config.grupos", rota)
		}
	}
	// com uma restrição sobre ele, o gestor não concede o curinga que cobre a ação que lhe foi negada (PodeConceder estendido)
	x.modo(t, `{"config":"ativo"}`)
	amplo, ampliD := x.pessoa(t, "Gestor amplo22", []string{"config.*"})
	semEquipes := x.grupo(t, "Sem equipes22", "restricao", nil, []string{acao22})
	expect(t, x.atribuir(t, x.admin, ampliD, semEquipes), 200)
	_, alvo2 := x.pessoa(t, "Alvo22 b", []string{"config.chaves_api"})
	curinga := x.grupo(t, "Curinga22", "complemento", []string{"config.*"}, nil)
	if r := x.atribuir(t, amplo, alvo2, equipes, curinga); r.Status != 403 {
		t.Fatalf("o curinga cobre a ação negada ao gestor: %d %s", r.Status, r.Body)
	}
	if r := x.atribuir(t, amplo, alvo2, x.grupo(t, "Chaves22", "complemento", []string{"config.chaves_api"}, nil)); r.Status != 200 {
		t.Fatalf("o que o gestor tem de fato ele concede: %d %s", r.Status, r.Body)
	}
	if r := x.atribuir(t, amplo, alvo2, equipes); r.Status != 403 {
		t.Fatalf("a ação negada ao gestor também não: %d %s", r.Status, r.Body)
	}
}

// Deixar de ser restrição afrouxa as negações (um «liga» individual passa a vencê-las): exige ter as ações negadas, como tirá-las (§29.2).
func TestAcessoPERM22TrocarTipoDaRestricaoAfrouxa(t *testing.T) {
	x := novoP22(t, "Perm22 Tipo")
	gestor, _ := x.pessoa(t, "Gestor tipo22", []string{"config.grupos", acao22})
	semPagar := x.grupo(t, "Sem pagar tipo22", "restricao", nil, []string{"financeiro.pagar.ver"})
	semEquipes := x.grupo(t, "Sem equipes tipo22", "restricao", nil, []string{acao22})
	troca := func(c *client, id, nome, tipo string) resp {
		return c.do("PUT", "/v1/grupos-acesso/"+id, map[string]any{"nome": nome, "permissoes": []string{}, "tipo": tipo})
	}
	// negações de uma ação que o gestor não tem: não troca o tipo; a restrição segue restrição
	for _, tipo := range []string{"complemento", "papel"} {
		if r := troca(gestor, semPagar, "Sem pagar tipo22", tipo); r.Status != 403 {
			t.Fatalf("o gestor não pode afrouxar uma restrição de algo que não tem (%s): %d %s", tipo, r.Status, r.Body)
		}
	}
	var g map[string]any
	x.admin.do("GET", "/v1/grupos-acesso/"+semPagar, nil).JSON(&g)
	if g["tipo"] != "restricao" {
		t.Fatalf("a recusa não pode mudar o tipo: %v", g["tipo"])
	}
	// manter o tipo (só renomear) continua permitido: não afrouxa
	expect(t, troca(gestor, semEquipes, "Sem equipes tipo22 b", "restricao"), 200)
	// quem tem as ações negadas troca o tipo; as negações ficam
	expect(t, troca(gestor, semEquipes, "Sem equipes tipo22 b", "complemento"), 200)
	// o administrador tem tudo
	expect(t, troca(x.admin, semPagar, "Sem pagar tipo22", "complemento"), 200)
}

// O motivo do ajuste conta caracteres, não bytes (o banco confere char_length): «áé» tem 4 bytes e 2 caracteres.
func TestAcessoPERM22MotivoContaCaracteres(t *testing.T) {
	x := novoP22(t, "Perm22 Motivo")
	_, uid := x.pessoa(t, "Motivo22", []string{acao22})
	for _, motivo := range []string{"áé", "  áé  ", "é"} {
		r := x.admin.do("PUT", "/v1/acesso/pessoas/"+uid+"/ajustes", map[string]any{"ajustes": []map[string]any{{"acao": acao22, "efeito": "desliga", "motivo": motivo}}})
		if r.Status != 422 {
			t.Fatalf("motivo %q com menos de 3 caracteres: %d %s", motivo, r.Status, r.Body)
		}
	}
	r := x.admin.do("PUT", "/v1/acesso/pessoas/"+uid+"/ajustes", map[string]any{"ajustes": []map[string]any{{"acao": " " + acao22 + " ", "efeito": "desliga", "motivo": "  áéí  "}}})
	expect(t, r, 200)
	var p struct {
		Ajustes []map[string]any `json:"ajustes"`
	}
	x.admin.do("GET", "/v1/acesso/pessoas/"+uid, nil).JSON(&p)
	if len(p.Ajustes) != 1 || p.Ajustes[0]["acao"] != acao22 || p.Ajustes[0]["motivo"] != "áéí" {
		t.Fatalf("o ajuste grava aparado: %v", p.Ajustes)
	}
}

// A empresa não fica sem quem administre os grupos (invariante 5): editar o grupo do único administrador que sobrou é 409 e nada muda.
func TestAcessoPERM22AntiTrancamento(t *testing.T) {
	x := novoP22(t, "Perm22 Tranca")
	gestor, _ := x.pessoa(t, "Gestores22", []string{"config.grupos", "config.equipes.ver"})
	x.modo(t, `{"config":"ativo"}`)
	grupo := grupoID(t, x.admin, "Gestores22")
	var me map[string]any
	x.admin.do("GET", "/v1/auth/me", nil).JSON(&me)
	adminID := me["user_id"].(string)
	corpo := map[string]any{"nome": "Gestores22", "permissoes": []string{"config.equipes.ver"}}

	// com o administrador ativo, o gestor pode se tirar do grupo que administra (sobra o administrador)
	// (aqui o grupo é só dele; o teste confere o caso sem administrador)
	if _, err := x.h.db.Sys.Exec(context.Background(), `UPDATE users SET ativo = false WHERE id = $1`, adminID); err != nil {
		t.Fatal(err)
	}
	r := gestor.do("PUT", "/v1/grupos-acesso/"+grupo, corpo)
	if r.Status != 409 || !strings.Contains(string(r.Body), "politica_tranca_empresa") {
		t.Fatalf("tirar config.grupos do último administrador deveria ser 409 politica_tranca_empresa: %d %s", r.Status, r.Body)
	}
	var g struct {
		Permissoes []string `json:"permissoes"`
	}
	gestor.do("GET", "/v1/grupos-acesso/"+grupo, nil).JSON(&g)
	if len(g.Permissoes) != 2 || !slices.Contains(g.Permissoes, "config.grupos") {
		t.Fatalf("a recusa deveria desfazer a mudança: %v", g.Permissoes)
	}
	// com o administrador de volta, a mesma edição passa
	if _, err := x.h.db.Sys.Exec(context.Background(), `UPDATE users SET ativo = true WHERE id = $1`, adminID); err != nil {
		t.Fatal(err)
	}
	expect(t, gestor.do("PUT", "/v1/grupos-acesso/"+grupo, corpo), 200)
}

// Modo sombra: a decisão é a do grupo principal; o que as camadas dariam vira divergência gravada, sem efeito.
func TestAcessoPERM22SombraSoGravaDivergencia(t *testing.T) {
	x := novoP22(t, "Perm22 Sombra")
	ctx := context.Background()
	t.Cleanup(func() { acesso.UsarBancoSombra(nil) })
	acesso.UsarBancoSombra(x.h.api)
	u, uid := x.pessoa(t, "Sombra22", []string{"config.chaves_api"})
	compl := x.grupo(t, "Comp Sombra22", "complemento", []string{acao22}, nil)
	expect(t, x.atribuir(t, x.admin, uid, compl), 200)
	x.modo(t, `{"config":"sombra"}`)
	if status(u, "/v1/equipes") != 403 {
		t.Fatal("em sombra vale o grupo principal: 403")
	}
	if n, err := acesso.DescarregarSombra(ctx); err != nil || n == 0 {
		t.Fatalf("a divergência deveria ter sido gravada: %d %v", n, err)
	}
	var motivo, compat, novo string
	if err := x.h.db.Sys.QueryRow(ctx, `SELECT motivo, efeito_compat, efeito_novo FROM acesso_divergencias WHERE tenant_id = $1 AND acao = $2 LIMIT 1`, x.tenant, acao22).Scan(&motivo, &compat, &novo); err != nil {
		t.Fatal(err)
	}
	if motivo != acesso.MotivoSombraMaisPermissiva || compat != "negar" || novo != "permitir" {
		t.Fatalf("divergência: %s %s %s", motivo, compat, novo)
	}
}

// Isolamento: usuario_grupos e usuario_ajustes têm RLS e FK composta; a outra empresa não vê, não grava e não referencia.
func TestIsolamentoAcessoPERM22(t *testing.T) {
	x := novoP22(t, "Perm22 Iso A")
	b, emailB := x.h.empresa("Perm22 Iso B")
	tenantB := tenantDe(t, x.h, emailB)
	ctx := context.Background()
	_, uA := x.pessoa(t, "Iso22", []string{"config.chaves_api"})
	gA := x.grupo(t, "Iso Comp22", "complemento", []string{acao22}, nil)
	expect(t, x.atribuir(t, x.admin, uA, gA), 200)
	expect(t, x.ajustar(t, x.admin, uA, acao22, "liga"), 200)

	// a API da B não enxerga nem altera a pessoa da A, e não referencia o grupo da A (sem vazar que existe)
	expect(t, b.do("GET", "/v1/acesso/pessoas/"+uA, nil), 404)
	expect(t, b.do("GET", "/v1/acesso/pessoas/"+uA+"/efetivo", nil), 404)
	expect(t, x.atribuir(t, b, uA, gA), 404)
	expect(t, x.ajustar(t, b, uA, acao22, "desliga"), 404)
	_, uB := p22{h: x.h, admin: b, tenant: tenantB}.pessoa(t, "Iso22 B", []string{"config.chaves_api"})
	if r := x.atribuir(t, b, uB, gA); r.Status != 422 {
		t.Fatalf("o grupo da outra empresa deveria ser recusado pelo confere: %d %s", r.Status, r.Body)
	}
	var lista []map[string]any
	b.do("GET", "/v1/acesso/pessoas", nil).JSON(&lista)
	for _, l := range lista {
		if l["id"] == uA {
			t.Fatal("a lista da B trouxe gente da A")
		}
	}
	// RLS no banco
	for _, tabela := range []string{"usuario_grupos", "usuario_ajustes"} {
		txEmpresa(t, x.h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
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
	txEmpresa(t, x.h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
		if tag, err := tx.Exec(ctx, `DELETE FROM usuario_ajustes WHERE tenant_id = $1`, x.tenant); err != nil || tag.RowsAffected() != 0 {
			t.Fatalf("B apagou ajuste da A: %v %v", tag, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO usuario_ajustes (tenant_id, usuario_id, acao, efeito, motivo, por_id) VALUES ($1, $2, 'a.b.c', 'liga', 'invasão', $2)`, x.tenant, uA); err == nil {
			t.Fatal("B gravou ajuste com o tenant da A")
		}
		return nil
	})
	// FK composta: nem direto no banco uma linha da B referencia usuário ou grupo da A
	for _, c := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO usuario_grupos (tenant_id, usuario_id, grupo_id) VALUES ($1, $2, $3)`, []any{tenantB, uA, x.grupo(t, "Iso Comp22 b", "complemento", []string{acao22}, nil)}}, // outro grupo da A: o par (pessoa, grupo) da A já existe e a chave primária reclamaria antes da FK
		{`INSERT INTO usuario_ajustes (tenant_id, usuario_id, acao, efeito, motivo, por_id) VALUES ($1, $2, 'a.b.c', 'liga', 'cruzado', $2)`, []any{tenantB, uA}},
	} {
		_, err := x.h.db.Sys.Exec(ctx, c.sql, c.args...)
		if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
			t.Fatalf("a FK composta deveria barrar referência de outra empresa: %v (%s)", err, c.sql)
		}
	}
}
