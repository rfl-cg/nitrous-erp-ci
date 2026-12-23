package app_test

import (
	"encoding/json"
	"strings"
	"testing"
)

// PERM-23 (docs/modulos/permissoes-v2.md §17): modelos de grupo, exportar e importar. Quem importa não concede mais do que tem, chave
// desconhecida é listada e nada entra pela metade.

func exportarGrupos(t *testing.T, c *client, ids ...string) map[string]any {
	t.Helper()
	rota := "/v1/acesso/modelos/exportar"
	for i, id := range ids {
		sep := "&"
		if i == 0 {
			sep = "?"
		}
		rota += sep + "grupo_id=" + id
	}
	r := c.do("GET", rota, nil)
	expect(t, r, 200)
	return r.M()
}

func TestAcessoPERM23ModelosEIdaEVolta(t *testing.T) {
	x := novoP22(t, "Perm23 Modelos")
	// o catálogo traz os modelos e nenhum grupo da empresa veio deles ainda
	var ms []struct {
		Chave      string   `json:"chave"`
		Permissoes []string `json:"permissoes"`
		Instancias []any    `json:"instancias"`
	}
	r := x.admin.do("GET", "/v1/acesso/modelos", nil)
	expect(t, r, 200)
	r.JSON(&ms)
	if len(ms) < 10 || len(ms[0].Instancias) != 0 {
		t.Fatalf("catálogo inesperado: %s", r.Body)
	}
	// toda chave dos modelos existe no catálogo de permissões (curinga cobre alguma ação)
	var cat []struct {
		Itens []struct{ Chave string } `json:"itens"`
	}
	x.admin.do("GET", "/v1/permissoes", nil).JSON(&cat)
	existe := func(k string) bool {
		pref, curinga := strings.CutSuffix(k, "*")
		for _, m := range cat {
			for _, i := range m.Itens {
				if i.Chave == k || (curinga && strings.HasPrefix(i.Chave, pref)) {
					return true
				}
			}
		}
		return k == "*"
	}
	for _, m := range ms {
		for _, k := range m.Permissoes {
			if !existe(k) {
				t.Errorf("modelo %s com chave que não existe no catálogo: %s", m.Chave, k)
			}
		}
	}

	// instanciar copia o modelo e grava a origem; a empresa passa a ter o grupo
	r = x.admin.do("POST", "/v1/acesso/modelos/vendedor_interno/instanciar", map[string]any{"nome": "Balcão da loja"})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	r = x.admin.do("GET", "/v1/acesso/modelos", nil)
	r.JSON(&ms)
	achou := false
	for _, m := range ms {
		if m.Chave == "vendedor_interno" && len(m.Instancias) == 1 {
			achou = true
		}
	}
	if !achou {
		t.Fatalf("o grupo instanciado deveria aparecer no modelo: %s", r.Body)
	}
	expect(t, x.admin.do("POST", "/v1/acesso/modelos/vendedor_interno/instanciar", map[string]any{"nome": "Balcão da loja"}), 409)
	expect(t, x.admin.do("POST", "/v1/acesso/modelos/nao_existe/instanciar", map[string]any{}), 404)
	// já está na versão atual: não há o que atualizar
	expect(t, x.admin.do("POST", "/v1/acesso/modelos/grupos/"+id+"/atualizar", map[string]any{"aceitar": []string{}}), 409)

	// ida e volta: exportar, apagar a origem de nome e importar em outra empresa dá o mesmo conteúdo
	doc := exportarGrupos(t, x.admin, id)
	if doc["formato"] != "nitrous.politica/v1" || len(doc["grupos"].([]any)) != 1 {
		t.Fatalf("exportação inesperada: %v", doc)
	}
	if strings.Contains(jsonTexto(doc), "usuario") {
		t.Fatalf("a exportação não pode levar dados de pessoas: %v", doc)
	}
	y := novoP22(t, "Perm23 Destino")
	r = y.admin.do("POST", "/v1/acesso/modelos/importar", map[string]any{"documento": doc, "previa": true})
	expect(t, r, 200)
	if n := contar(t, y.h, `SELECT count(*) FROM grupos_acesso WHERE tenant_id = $1 AND nome = 'Balcão da loja'`, y.tenant); n != 0 {
		t.Fatal("a prévia não pode gravar")
	}
	expect(t, y.admin.do("POST", "/v1/acesso/modelos/importar", map[string]any{"documento": doc, "previa": false}), 200)
	volta := exportarGrupos(t, y.admin)
	a, b := doc["grupos"].([]any)[0].(map[string]any), volta["grupos"].([]any)[0].(map[string]any)
	if jsonTexto(a["permissoes"]) != jsonTexto(b["permissoes"]) || a["tipo"] != b["tipo"] || a["nome"] != b["nome"] {
		t.Fatalf("a ida e volta mudou o grupo:\n%v\n%v", a, b)
	}
	// importar de novo atualiza em vez de duplicar
	expect(t, y.admin.do("POST", "/v1/acesso/modelos/importar", map[string]any{"documento": doc, "previa": false}), 200)
	if n := contar(t, y.h, `SELECT count(*) FROM grupos_acesso WHERE tenant_id = $1 AND nome = 'Balcão da loja'`, y.tenant); n != 1 {
		t.Fatalf("importar duas vezes duplicou o grupo: %d", n)
	}
}

func TestAcessoPERM23ImportacaoRecusas(t *testing.T) {
	x := novoP22(t, "Perm23 Recusas")
	base := func(grupos ...map[string]any) map[string]any {
		if grupos == nil {
			grupos = []map[string]any{}
		}
		return map[string]any{"previa": false, "documento": map[string]any{"formato": "nitrous.politica/v1", "grupos": grupos}}
	}
	g := func(nome string, perms ...string) map[string]any {
		if perms == nil {
			perms = []string{}
		}
		return map[string]any{"nome": nome, "tipo": "papel", "permissoes": perms, "negadas": []string{}, "exige_duas_etapas": false}
	}
	// formato desconhecido
	r := x.admin.do("POST", "/v1/acesso/modelos/importar", map[string]any{"previa": false, "documento": map[string]any{"formato": "outro/v9", "grupos": []any{}}})
	expect(t, r, 422)
	// chaves desconhecidas são listadas todas, e nada é gravado (nem o grupo bom do mesmo arquivo)
	r = x.admin.do("POST", "/v1/acesso/modelos/importar", base(g("Bom23", acao22), g("Ruim23", "naoexiste.coisa.ver", "outra.inventada")))
	expect(t, r, 422)
	for _, k := range []string{"naoexiste.coisa.ver", "outra.inventada"} {
		if !strings.Contains(string(r.Body), k) {
			t.Errorf("a recusa deveria listar %s: %s", k, r.Body)
		}
	}
	if n := contar(t, x.h, `SELECT count(*) FROM grupos_acesso WHERE tenant_id = $1 AND nome IN ('Bom23', 'Ruim23')`, x.tenant); n != 0 {
		t.Fatalf("a importação recusada gravou %d grupo(s)", n)
	}
	// quem só administra grupos não importa o que não tem, e os grupos que já existiam ficam como estavam
	adm, _ := x.pessoa(t, "Adm23", []string{"config.grupos"})
	antes := exportarGrupos(t, x.admin)
	r = adm.do("POST", "/v1/acesso/modelos/importar", base(g("Ok23"), g("Acima23", "financeiro.pagar.ver")))
	expect(t, r, 403)
	if n := contar(t, x.h, `SELECT count(*) FROM grupos_acesso WHERE tenant_id = $1 AND nome IN ('Ok23', 'Acima23')`, x.tenant); n != 0 {
		t.Fatalf("a recusa por excesso gravou %d grupo(s)", n)
	}
	if depois := exportarGrupos(t, x.admin); jsonTexto(antes) != jsonTexto(depois) {
		t.Fatal("os grupos existentes mudaram")
	}
	// o grupo de sistema nunca é sobrescrito por importação
	r = x.admin.do("POST", "/v1/acesso/modelos/importar", base(g("Administração", acao22)))
	expect(t, r, 409)
	// sem config.grupos
	sem, _ := x.pessoa(t, "Sem23", []string{acao22})
	expect(t, sem.do("GET", "/v1/acesso/modelos", nil), 403)
	expect(t, sem.do("POST", "/v1/acesso/modelos/importar", base()), 403)
}

func TestIsolamentoAcessoPERM23(t *testing.T) {
	x := novoP22(t, "PERM23 Iso A")
	adminY, _ := x.h.empresa("PERM23 Iso B")
	y := p22{h: x.h, admin: adminY}
	r := x.admin.do("POST", "/v1/acesso/modelos/comprador/instanciar", map[string]any{"nome": "Comprador Iso"})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	// a empresa B não enxerga o grupo da A: nem na exportação, nem na atualização
	expect(t, y.admin.do("GET", "/v1/acesso/modelos/exportar?grupo_id="+id, nil), 404)
	expect(t, y.admin.do("POST", "/v1/acesso/modelos/grupos/"+id+"/atualizar", map[string]any{"aceitar": []string{}}), 404)
	var ms []struct {
		Instancias []any `json:"instancias"`
	}
	y.admin.do("GET", "/v1/acesso/modelos", nil).JSON(&ms)
	for _, m := range ms {
		if len(m.Instancias) != 0 {
			t.Fatalf("a B enxerga instâncias da A: %v", m)
		}
	}
}

func jsonTexto(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
