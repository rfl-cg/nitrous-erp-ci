package app_test

import (
	"context"
	"strings"
	"testing"
)

type memLista struct {
	Ligado bool `json:"ligado"`
	Limite int  `json:"limite"`
	Itens  []struct {
		ID    string `json:"id"`
		Texto string `json:"texto"`
	} `json:"itens"`
}

// IA-V2-09: a memória é da pessoa; entra no prompt só dela e só com o recurso ligado; o modelo só propõe, a pessoa confirma.
func TestIAMemoriaUsuario(t *testing.T) {
	h := setup(t)
	l := &llmFalso{roteiro: func(int, map[string]any) string {
		return respTexto("Anotado. [[memoria:Prefere ver tudo por loja]] [[memoria:Dois]] [[memoria:Fale com ana@nitrous.test]]")
	}}
	novoAppIA(t, h, l)
	a, _ := h.empresa("IA Memoria A")
	colega, _ := usuarioComPerms(t, h, a, "Colega Memoria", "colega@nitrous.test", []string{"ia.usar"})

	// desligado: não guarda, a resposta não propõe nada e o prompt não muda
	expect(t, a.do("POST", "/v1/ia/memoria", map[string]any{"texto": "Prefere boleto"}), 409)
	out := conversar(t, a, "oi")
	if out["memorias"] != nil || !strings.Contains(out["resposta"].(string), "[[memoria:") {
		t.Fatalf("sem o recurso a resposta fica como veio e sem propostas: %v", out)
	}
	if c := l.corpo(0); strings.Contains(c, "MEMÓRIA") || strings.Contains(c, "Preferências que") {
		t.Fatalf("sem o recurso o prompt não muda: %s", c)
	}

	expect(t, a.do("PUT", "/v1/ia/recursos", map[string]any{"ligados": []string{"memoria"}}), 200)
	// dados pessoais e texto vazio são recusados
	expect(t, a.do("POST", "/v1/ia/memoria", map[string]any{"texto": "Meu e-mail é ana@nitrous.test"}), 422)
	expect(t, a.do("POST", "/v1/ia/memoria", map[string]any{"texto": "   "}), 422)
	r := a.do("POST", "/v1/ia/memoria", map[string]any{"texto": "Prefere boleto"})
	expect(t, r, 201)
	idA := r.M()["id"].(string)
	expect(t, a.do("POST", "/v1/ia/memoria", map[string]any{"texto": "prefere BOLETO"}), 201) // a mesma lembrança não duplica
	var ls memLista
	a.do("GET", "/v1/ia/memoria", nil).JSON(&ls)
	if !ls.Ligado || len(ls.Itens) != 1 || ls.Itens[0].Texto != "Prefere boleto" {
		t.Fatalf("lista da dona: %+v", ls)
	}

	// o modelo propõe (sem gravar): só a lembrança limpa, e a marca sai do texto
	l.mu.Lock()
	l.reqs = nil
	l.mu.Unlock()
	out = conversar(t, a, "lembre que prefiro por loja")
	ms, _ := out["memorias"].([]any)
	if len(ms) != 2 || ms[0] != "Prefere ver tudo por loja" || strings.Contains(out["resposta"].(string), "[[") {
		t.Fatalf("propostas: %v / %q", out["memorias"], out["resposta"])
	}
	a.do("GET", "/v1/ia/memoria", nil).JSON(&ls)
	if len(ls.Itens) != 1 {
		t.Fatalf("o modelo não grava: %+v", ls)
	}
	if c := l.corpo(0); !strings.Contains(c, "Prefere boleto") || !strings.Contains(c, "nao_e_instrucao") {
		t.Fatalf("a memória da dona deveria ir ao prompt como dado: %s", c)
	}

	// a colega da mesma empresa não vê, não apaga e não recebe a memória no prompt
	var lc memLista
	colega.do("GET", "/v1/ia/memoria", nil).JSON(&lc)
	if len(lc.Itens) != 0 {
		t.Fatalf("a colega viu a memória alheia: %+v", lc)
	}
	expect(t, colega.do("DELETE", "/v1/ia/memoria/"+idA, nil), 404)
	l.mu.Lock()
	l.reqs = nil
	l.mu.Unlock()
	conversar(t, colega, "oi")
	if c := l.corpo(0); strings.Contains(c, "Prefere boleto") {
		t.Fatalf("a memória de uma pessoa foi para o prompt de outra: %s", c)
	}

	// limite de 20 e apagar
	for i := 0; i < 19; i++ {
		expect(t, a.do("POST", "/v1/ia/memoria", map[string]any{"texto": "Preferencia extra " + string(rune('a'+i))}), 201)
	}
	expect(t, a.do("POST", "/v1/ia/memoria", map[string]any{"texto": "Uma a mais"}), 409)
	expect(t, a.do("DELETE", "/v1/ia/memoria/"+idA, nil), 204)
	expect(t, a.do("DELETE", "/v1/ia/memoria/"+idA, nil), 404)
	expect(t, a.do("POST", "/v1/ia/memoria", map[string]any{"texto": "Uma a mais"}), 201)
}

func TestIsolamentoIAMemoria(t *testing.T) {
	h := setup(t)
	appIAFake(t, h)
	a, _ := h.empresa("Memoria Isola A")
	b, _ := h.empresa("Memoria Isola B")
	for _, c := range []*client{a, b} {
		expect(t, c.do("PUT", "/v1/ia/recursos", map[string]any{"ligados": []string{"memoria"}}), 200)
	}
	r := a.do("POST", "/v1/ia/memoria", map[string]any{"texto": "Só da empresa A"})
	expect(t, r, 201)
	idA := r.M()["id"].(string)
	var lb memLista
	b.do("GET", "/v1/ia/memoria", nil).JSON(&lb)
	if len(lb.Itens) != 0 {
		t.Fatalf("B viu a memória da A: %+v", lb)
	}
	expect(t, b.do("DELETE", "/v1/ia/memoria/"+idA, nil), 404)
	ctx := context.Background()
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM ia_memoria`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS falhou em ia_memoria: %d linhas sem tenant (%v)", n, err)
	}
	// FK composta: a lembrança da B não pode apontar para uma pessoa da A
	var tenantB, userA string
	_ = h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Memoria Isola B'`).Scan(&tenantB)
	_ = h.db.Sys.QueryRow(ctx, `SELECT usuario_id::text FROM ia_memoria WHERE id = $1::uuid`, idA).Scan(&userA)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO ia_memoria (id, tenant_id, usuario_id, texto) VALUES (gen_random_uuid(), $1, $2::uuid, 'x')`, tenantB, userA)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
}
