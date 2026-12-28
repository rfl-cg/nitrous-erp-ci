package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func corpoVisao(nome string, compartilhada bool) map[string]any {
	return map[string]any{"tela": "clientes", "nome": nome, "compartilhada": compartilhada, "config": map[string]any{
		"filtros": map[string]string{"cidade": "Curitiba"}, "colunas": []string{"codigo", "cidade"}, "ordem": map[string]any{"campo": "nome", "sentido": "desc"}}}
}

// UX-04: visões salvas das listas (validação, pessoais, compartilhadas, só a dona altera, padrão, permissões).
func TestVisoesLista(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Visoes Lista")
	adm, outro := x.admin, x.soA

	// validação
	expect(t, adm.do("POST", "/v1/eu/visoes", map[string]any{"tela": "inexistente", "nome": "X", "config": map[string]any{}}), 422)
	expect(t, adm.do("POST", "/v1/eu/visoes", corpoVisao("  ", false)), 422)
	expect(t, adm.do("POST", "/v1/eu/visoes", corpoVisao(strings.Repeat("a", 61), false)), 422)
	mau := corpoVisao("Ruim", false)
	mau["config"].(map[string]any)["ordem"] = map[string]any{"campo": "nome", "sentido": "lado"}
	expect(t, adm.do("POST", "/v1/eu/visoes", mau), 422)
	mau = corpoVisao("Ruim", false)
	mau["config"].(map[string]any)["colunas"] = []string{"com espaço"}
	expect(t, adm.do("POST", "/v1/eu/visoes", mau), 422)
	mau = corpoVisao("Ruim", false)
	mau["config"].(map[string]any)["filtros"] = map[string]string{"Cidade-X": "a"}
	expect(t, adm.do("POST", "/v1/eu/visoes", mau), 422)

	// pessoal: só a dona vê
	r := adm.do("POST", "/v1/eu/visoes", corpoVisao("Curitiba", false))
	expect(t, r, 201)
	pessoal := r.M()["id"].(string)
	expect(t, adm.do("POST", "/v1/eu/visoes", corpoVisao("curitiba", false)), 409) // nome repetido (sem diferenciar caixa)
	var lista []map[string]any
	r = outro.do("GET", "/v1/eu/visoes?tela=clientes", nil)
	expect(t, r, 200)
	r.JSON(&lista)
	if len(lista) != 0 {
		t.Fatalf("a visão pessoal vazou: %v", lista)
	}
	expect(t, outro.do("PUT", "/v1/eu/visoes/"+pessoal, corpoVisao("Roubada", false)), 404)
	expect(t, outro.do("DELETE", "/v1/eu/visoes/"+pessoal, nil), 404)

	// compartilhar exige a permissão visoes.compartilhar
	expect(t, outro.do("POST", "/v1/eu/visoes", corpoVisao("Da equipe", true)), 403)
	expect(t, outro.do("POST", "/v1/eu/visoes", corpoVisao("Minha", false)), 201)
	r = adm.do("POST", "/v1/eu/visoes", corpoVisao("Da equipe", true))
	expect(t, r, 201)
	comp := r.M()["id"].(string)

	// a equipe vê a compartilhada (só leitura) e as próprias
	r = outro.do("GET", "/v1/eu/visoes?tela=clientes", nil)
	expect(t, r, 200)
	r.JSON(&lista)
	if len(lista) != 2 {
		t.Fatalf("esperava a própria + a compartilhada, veio %v", lista)
	}
	var vistaComp map[string]any
	for _, v := range lista {
		if v["id"] == comp {
			vistaComp = v
		}
	}
	if vistaComp == nil || vistaComp["minha"] != false || vistaComp["compartilhada"] != true {
		t.Fatalf("compartilhada mal marcada: %v", vistaComp)
	}
	expect(t, outro.do("PUT", "/v1/eu/visoes/"+comp, corpoVisao("Mexida", true)), 403)
	expect(t, outro.do("DELETE", "/v1/eu/visoes/"+comp, nil), 403)

	// a dona troca e deixa de compartilhar; some para a equipe
	c := corpoVisao("Da equipe 2", false)
	expect(t, adm.do("PUT", "/v1/eu/visoes/"+comp, c), 200)
	r = outro.do("GET", "/v1/eu/visoes?tela=clientes", nil)
	r.JSON(&lista)
	if len(lista) != 1 {
		t.Fatalf("a visão descompartilhada continuou visível: %v", lista)
	}

	// outra lista não mistura
	r = adm.do("GET", "/v1/eu/visoes?tela=produtos", nil)
	expect(t, r, 200)
	r.JSON(&lista)
	if len(lista) != 0 {
		t.Fatalf("visão de clientes apareceu em produtos: %v", lista)
	}

	// quem não vê a lista não vê nem salva visão dela
	sem := usuarioComLojas(t, h, adm, "Sem Clientes", []string{"vendas.vendas.ver"}, []string{x.lojaA})
	expect(t, sem.do("GET", "/v1/eu/visoes?tela=clientes", nil), 403)
	expect(t, sem.do("POST", "/v1/eu/visoes", corpoVisao("X", false)), 403)

	// visão padrão (preferência)
	expect(t, adm.do("PUT", "/v1/eu/preferencias/visoes_padrao", map[string]any{"telas": map[string]string{"clientes": pessoal}}), 200)
	expect(t, adm.do("PUT", "/v1/eu/preferencias/visoes_padrao", map[string]any{"telas": map[string]string{"nada": pessoal}}), 422)
	expect(t, adm.do("PUT", "/v1/eu/preferencias/visoes_padrao", map[string]any{"telas": map[string]string{"clientes": "abc"}}), 422)
	r = adm.do("GET", "/v1/eu/preferencias", nil)
	var p struct {
		VisoesPadrao struct {
			Telas map[string]string `json:"telas"`
		} `json:"visoes_padrao"`
	}
	r.JSON(&p)
	if p.VisoesPadrao.Telas["clientes"] != pessoal {
		t.Fatalf("padrão não gravado: %+v", p)
	}

	// apagar
	expect(t, adm.do("DELETE", "/v1/eu/visoes/"+pessoal, nil), 204)
	r = adm.do("GET", "/v1/eu/preferencias", nil)
	p.VisoesPadrao.Telas = nil
	r.JSON(&p)
	if _, ok := p.VisoesPadrao.Telas["clientes"]; ok {
		t.Fatalf("a visão apagada continuou como padrão: %+v", p)
	}
	expect(t, adm.do("DELETE", "/v1/eu/visoes/"+pessoal, nil), 404)
}

// Cada pessoa tem no máximo 50 visões por lista (o conteúdo de cada uma já é limitado pela validação).
func TestVisoesListaLimitePorPessoa(t *testing.T) {
	h := setup(t)
	adm, _ := h.empresa("Visoes Limite")
	for i := 0; i < 50; i++ {
		expect(t, adm.do("POST", "/v1/eu/visoes", corpoVisao(fmt.Sprintf("Visão %d", i), false)), 201)
	}
	expect(t, adm.do("POST", "/v1/eu/visoes", corpoVisao("Visão 51", false)), 422)
}

func TestIsolamentoVisoesLista(t *testing.T) {
	h := setup(t)
	a, emailA := h.empresa("Visoes Iso A")
	b, emailB := h.empresa("Visoes Iso B")
	expect(t, a.do("POST", "/v1/eu/visoes", corpoVisao("Da A", true)), 201)
	var lista []map[string]any
	r := b.do("GET", "/v1/eu/visoes?tela=clientes", nil)
	expect(t, r, 200)
	r.JSON(&lista)
	if len(lista) != 0 {
		t.Fatalf("a empresa B vê a visão da A: %v", lista)
	}
	tA, tB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	txEmpresa(t, h, tB, false, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM visoes_lista`).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			return fmt.Errorf("RLS: a empresa B enxerga %d linha(s) da A", n)
		}
		return nil
	})
	var userA string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM users WHERE tenant_id=$1 LIMIT 1`, tA).Scan(&userA); err != nil {
		t.Fatal(err)
	}
	txEmpresa(t, h, tB, false, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO visoes_lista (id, tenant_id, user_id, tela, nome, config) VALUES (gen_random_uuid(), $1, $2, 'clientes', 'x', '{}')`, tA, userA); err == nil {
			return fmt.Errorf("a empresa B gravou com o tenant da A")
		}
		return nil
	})
}
