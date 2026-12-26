package app_test

import (
	"strings"
	"testing"
)

// PERM-29 (docs/modulos/permissoes-v2.md §22): simulador, «explicar», capacidades, comparar e impacto. A prova é a ação config.equipes.ver
// (rota GET /v1/equipes), com o módulo «config» em modo ativo; o simulador e a API real precisam dizer o mesmo (P8).

func simular29(x p22, corpo map[string]any) resp {
	return x.admin.do("POST", "/v1/acesso/simular", corpo)
}

func TestAcessoPERM29SimulaSemEfeitoEIgualAPublicacao(t *testing.T) {
	x := novoP22(t, "Perm29 Simulador")
	x.modo(t, `{"config":"ativo"}`)
	vend, vid := x.pessoa(t, "Vend29", []string{acao22})
	_, nid := x.pessoa(t, "Nada29", []string{})
	g := grupoDe24(t, x, vid)

	antes := func() [5]int {
		var n [5]int
		for i, tab := range []string{"grupos_acesso", "usuario_grupos", "usuario_ajustes", "politica_versoes", "politica_rascunhos"} {
			n[i] = contar(t, x.h, `SELECT count(*) FROM `+tab+` WHERE tenant_id = $1`, x.tenant)
		}
		return n
	}()

	// quem tem a ação, quem não tem, e a pessoa hipotética com o grupo
	r := simular29(x, map[string]any{"sujeito": map[string]any{"usuario_id": vid}, "acao": acao22, "contexto": map[string]any{}})
	expect(t, r, 200)
	if r.M()["permitido"] != true || r.M()["pessoa"] != "Usuário Vend29" || r.M()["texto"] == "" {
		t.Fatalf("Vend deveria poder: %s", r.Body)
	}
	r = simular29(x, map[string]any{"sujeito": map[string]any{"usuario_id": nid}, "acao": acao22, "contexto": map[string]any{}})
	expect(t, r, 200)
	if r.M()["permitido"] != false {
		t.Fatalf("Nada não deveria poder: %s", r.Body)
	}
	r = simular29(x, map[string]any{"sujeito": map[string]any{"grupos": []string{g}}, "acao": acao22, "contexto": map[string]any{}})
	expect(t, r, 200)
	if r.M()["permitido"] != true {
		t.Fatalf("a pessoa hipotética com o grupo deveria poder: %s", r.Body)
	}
	// ação que não existe
	expect(t, simular29(x, map[string]any{"sujeito": map[string]any{"usuario_id": vid}, "acao": "naoexiste.coisa.ver", "contexto": map[string]any{}}), 422)

	// P8: o rascunho que tira a ação. O simulador (com rascunho), o impacto e, depois de publicar, a API real dizem a mesma coisa
	expect(t, x.admin.do("PUT", "/v1/acesso/politica/rascunho", rascunho24(g, "Vend29 sem equipes", []string{})), 200)
	expect(t, vend.do("GET", "/v1/equipes", nil), 200)
	r = simular29(x, map[string]any{"sujeito": map[string]any{"usuario_id": vid, "rascunho_politica": true}, "acao": acao22, "contexto": map[string]any{}})
	expect(t, r, 200)
	if r.M()["permitido"] != false {
		t.Fatalf("com o rascunho, Vend perderia a ação: %s", r.Body)
	}
	r = x.admin.do("POST", "/v1/acesso/impacto", map[string]any{})
	expect(t, r, 200)
	var imp struct {
		Pessoas []struct {
			ID    string   `json:"id"`
			Perde []string `json:"perde"`
		} `json:"pessoas"`
	}
	r.JSON(&imp)
	if len(imp.Pessoas) != 1 || imp.Pessoas[0].ID != vid || len(imp.Pessoas[0].Perde) != 1 || imp.Pessoas[0].Perde[0] != acao22 {
		t.Fatalf("o impacto deveria dizer o mesmo: %s", r.Body)
	}
	// comparar a pessoa como está com ela sob o rascunho: perde a ação; e duas pessoas
	r = x.admin.do("POST", "/v1/acesso/comparar", map[string]any{"a": map[string]any{"usuario_id": vid}, "b": map[string]any{"usuario_id": vid, "rascunho_politica": true}})
	expect(t, r, 200)
	if l, _ := r.M()["perde"].([]any); len(l) != 1 || l[0] != acao22 || r.M()["iguais"] != false {
		t.Fatalf("o comparar deveria mostrar a perda: %s", r.Body)
	}
	r = x.admin.do("POST", "/v1/acesso/comparar", map[string]any{"a": map[string]any{"usuario_id": nid}, "b": map[string]any{"usuario_id": vid}})
	expect(t, r, 200)
	if l, _ := r.M()["ganha"].([]any); len(l) != 1 || l[0] != acao22 {
		t.Fatalf("Vend ganha a ação em relação a Nada: %s", r.Body)
	}
	// nada gravado até aqui: nem grupos, nem ajustes, nem versões (o rascunho já existia)
	depois := [5]int{}
	for i, tab := range []string{"grupos_acesso", "usuario_grupos", "usuario_ajustes", "politica_versoes", "politica_rascunhos"} {
		depois[i] = contar(t, x.h, `SELECT count(*) FROM `+tab+` WHERE tenant_id = $1`, x.tenant)
	}
	antes[4]++ // o rascunho do teste
	if antes != depois {
		t.Fatalf("a simulação gravou: antes %v, depois %v", antes, depois)
	}
	if n := contar(t, x.h, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND entidade = 'politica' AND acao = 'simulacao'`, x.tenant); n < 4 {
		t.Fatalf("cada simulação deveria deixar o evento «simulacao» (achei %d)", n)
	}

	// publica e confere que a API real fez o que o simulador disse
	rid := x.admin.do("GET", "/v1/acesso/politica/rascunho", nil).M()["id"].(string)
	expect(t, x.admin.do("POST", "/v1/acesso/politica/rascunhos/"+rid+"/publicar", map[string]any{"motivo": "Tirar equipes do vendedor"}), 200)
	expect(t, vend.do("GET", "/v1/equipes", nil), 403)
	r = simular29(x, map[string]any{"sujeito": map[string]any{"usuario_id": vid}, "acao": acao22, "contexto": map[string]any{}})
	expect(t, r, 200)
	if r.M()["permitido"] != false {
		t.Fatalf("depois de publicar o simulador acompanha a API: %s", r.Body)
	}
}

func TestAcessoPERM29EuExplicarCapacidadesEMCP(t *testing.T) {
	x := novoP22(t, "Perm29 Eu")
	x.modo(t, `{"config":"ativo"}`)
	vend, vid := x.pessoa(t, "Vend29b", []string{acao22})
	nada, _ := x.pessoa(t, "Nada29b", []string{})

	// «o que eu posso» e «por que fui barrado»
	r := vend.do("GET", "/v1/eu/acesso", nil)
	expect(t, r, 200)
	achou := false
	if l, _ := r.M()["acoes"].([]any); l != nil {
		for _, a := range l {
			if a.(map[string]any)["chave"] == acao22 {
				achou = true
			}
		}
	}
	if !achou || r.M()["limites"] == nil {
		t.Fatalf("/eu/acesso deveria listar %s e os limites: %s", acao22, r.Body)
	}
	r = vend.do("GET", "/v1/eu/acesso/explicar?acao="+acao22, nil)
	expect(t, r, 200)
	if r.M()["permitido"] != true {
		t.Fatalf("Vend pode: %s", r.Body)
	}
	r = nada.do("GET", "/v1/eu/acesso/explicar?acao="+acao22, nil)
	expect(t, r, 200)
	if r.M()["permitido"] != false || r.M()["dica"] == nil {
		t.Fatalf("Nada deveria ser barrado, com dica: %s", r.Body)
	}
	// quem pergunta sobre si é tratado por «você», não por «a pessoa»
	if b := string(r.Body); !strings.Contains(b, "nenhum dos seus grupos concede") || strings.Contains(b, "da pessoa") {
		t.Fatalf("a explicação própria fala com quem pergunta: %s", b)
	}
	expect(t, nada.do("GET", "/v1/eu/acesso/explicar?acao=naoexiste.coisa.ver", nil), 422)

	// só quem administra grupos simula, compara e vê a matriz de outra pessoa
	sujeito := map[string]any{"usuario_id": vid}
	for rota, corpo := range map[string]map[string]any{
		"/v1/acesso/simular":  {"sujeito": sujeito, "acao": acao22, "contexto": map[string]any{}},
		"/v1/acesso/comparar": {"a": sujeito, "b": sujeito},
		"/v1/acesso/impacto":  {},
	} {
		expect(t, vend.do("POST", rota, corpo), 403)
	}
	expect(t, vend.do("GET", "/v1/acesso/pessoas/"+vid+"/capacidades", nil), 403)
	r = x.admin.do("GET", "/v1/acesso/pessoas/"+vid+"/capacidades", nil)
	expect(t, r, 200)
	ef := x.admin.do("GET", "/v1/acesso/pessoas/"+vid+"/efetivo", nil)
	if string(r.Body) != string(ef.Body) {
		t.Fatalf("capacidades e efetivo são a mesma conta")
	}

	// compat: o módulo ainda não é «ativo», vale o grupo principal; um grupo adicional só aparece em «novo»
	x.modo(t, `{}`)
	extra := x.grupo(t, "Extra29", "complemento", []string{"config.grupos"}, nil)
	r = simular29(x, map[string]any{"sujeito": map[string]any{"usuario_id": vid, "grupos": []string{extra}}, "acao": "config.grupos", "contexto": map[string]any{}})
	expect(t, r, 200)
	if r.M()["modo"] != "compat" || r.M()["novo"] != true || r.M()["em_vigor"] != false {
		t.Fatalf("em compat o grupo adicional não vale ainda: %s", r.Body)
	}

	// MCP: a mesma resposta do HTTP
	s := x.h.sessaoMCP(t, x.admin)
	got, err := chamarMCP(s, "explicar_meu_acesso", map[string]any{"acao": acao22})
	if err != nil {
		t.Fatal(err)
	}
	m, _ := got.(map[string]any)
	if e, _ := m["explicacao"].(map[string]any); e == nil || e["acao"] != acao22 {
		t.Fatalf("explicar_meu_acesso sem explicação: %v", got)
	}
	got, err = chamarMCP(s, "simular_acesso", map[string]any{"usuario_id": vid, "acao": acao22})
	if err != nil {
		t.Fatal(err)
	}
	if m, _ := got.(map[string]any); m["acao"] != acao22 || m["pessoa"] != "Usuário Vend29b" {
		t.Fatalf("simular_acesso: %v", got)
	}
	// o agente de quem não administra grupos não simula
	chave, _ := x.pessoa(t, "Chave29", []string{"config.chaves_api", acao22})
	if _, err := chamarMCP(x.h.sessaoMCP(t, chave), "simular_acesso", map[string]any{"usuario_id": vid, "acao": acao22}); err == nil {
		t.Fatal("simular_acesso sem config.grupos deveria ser recusado")
	}
}
