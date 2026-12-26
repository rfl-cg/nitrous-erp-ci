package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/google/uuid"
)

// SELETOR-63: a `ordem` da loja é a cor da marca, de 1 a 8, pela ordem de criação entre todas as da empresa. Ela não muda conforme quem
// olha (acesso a uma loja só) nem quando uma loja anterior é inativada, e não é a posição crua (que contaria as lojas que a pessoa não vê).
func TestSeletor63OrdemDaLoja(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Seletor Ordem")
	outra, _ := h.empresa("Seletor Ordem Outra")
	criar := func(cl *client, nome string) string {
		t.Helper()
		r := cl.do("POST", "/v1/lojas", map[string]any{"nome": nome})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	// os nomes saem na ordem contrária da criação: a lista vem por nome, a cor não
	meio := criar(c, "Zeta Filial")
	ultima := criar(c, "Alfa Filial")
	criar(outra, "Filial de Fora")
	seguinte := func(o int) int { return o%8 + 1 }

	type loja struct {
		ID    string `json:"id"`
		Ordem int    `json:"ordem"`
	}
	porID := func(ls []loja) map[string]int {
		t.Helper()
		m := map[string]int{}
		for _, l := range ls {
			if l.Ordem < 1 || l.Ordem > 8 {
				t.Errorf("ordem fora de 1..8: %v", l)
			}
			m[l.ID] = l.Ordem
		}
		return m
	}
	daRota := func(cl *client, rota string) map[string]int {
		t.Helper()
		var ls []loja
		r := cl.do("GET", rota, nil)
		expect(t, r, 200)
		r.JSON(&ls)
		return porID(ls)
	}
	doMe := func(cl *client) (map[string]int, loja) {
		t.Helper()
		var me struct {
			Atual loja   `json:"loja_atual"`
			Lojas []loja `json:"lojas"`
		}
		r := cl.do("GET", "/v1/auth/me", nil)
		expect(t, r, 200)
		r.JSON(&me)
		return porID(me.Lojas), me.Atual
	}

	lojas, atual := doMe(c)
	primeira := atual.ID
	if atual.Ordem != lojas[primeira] || lojas[meio] != seguinte(lojas[primeira]) || lojas[ultima] != seguinte(lojas[meio]) {
		t.Fatalf("lojas criadas em sequência levam cores seguidas: atual=%d lojas=%v", atual.Ordem, lojas)
	}
	cor := lojas[ultima]
	restrito := usuarioComLojas(t, h, c, "So a ultima", []string{"config.chaves_api", "cadastros.clientes.ver"}, []string{ultima})
	soMe, soAtual := doMe(restrito)
	if len(soMe) != 1 || soMe[ultima] != cor || soAtual.Ordem != cor || daRota(restrito, "/v1/lojas")[ultima] != cor {
		t.Fatalf("quem vê só a última precisa vê-la na mesma cor (%d): me=%v atual=%d", cor, soMe, soAtual.Ordem)
	}

	expect(t, c.do("PUT", "/v1/lojas/"+meio, map[string]any{"nome": "Zeta Filial", "ativo": false}), 200)
	for quem, got := range map[string]map[string]int{"admin": daRota(c, "/v1/lojas"), "restrito": daRota(restrito, "/v1/lojas")} {
		if got[ultima] != cor {
			t.Errorf("%s: inativar a do meio mudou a cor da última: %v", quem, got)
		}
	}
	if got := daRota(c, "/v1/lojas"); got[primeira] != lojas[primeira] || len(got) != 2 {
		t.Errorf("depois de inativar: %v", got)
	}
	// a lista de gestão traz também a inativa, com a cor que ela sempre teve
	if got := daRota(c, "/v1/lojas/gestao"); got[primeira] != lojas[primeira] || got[meio] != lojas[meio] || got[ultima] != cor {
		t.Errorf("gestão com outra cor: %v", got)
	}

	// até a nona (direto no banco, para não depender do limite do plano): oito cores diferentes e a nona repete a primeira
	todas := []string{primeira, meio, ultima}
	for i := 4; i <= 9; i++ {
		id := uuid.Must(uuid.NewV7()).String()
		if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO lojas (id, tenant_id, nome) SELECT $1, tenant_id, $2 FROM lojas WHERE id = $3`, id, fmt.Sprintf("Loja %d", i), primeira); err != nil {
			t.Fatal(err)
		}
		todas = append(todas, id)
	}
	nove := daRota(c, "/v1/lojas/gestao")
	vistas := map[int]bool{}
	for i, id := range todas[:8] {
		vistas[nove[id]] = true
		if i > 0 && nove[id] != seguinte(nove[todas[i-1]]) {
			t.Errorf("a %dª não levou a cor seguinte: %v", i+1, nove)
		}
	}
	if len(vistas) != 8 || nove[todas[8]] != nove[primeira] {
		t.Errorf("oito cores e a nona repete a primeira: %v", nove)
	}
	if got := daRota(restrito, "/v1/lojas"); got[ultima] != cor {
		t.Errorf("lojas novas mudaram a cor de uma antiga: %v", got)
	}

	// outra empresa: conta só as suas
	fora, foraAtual := doMe(outra)
	for id, o := range fora {
		if id != foraAtual.ID && o != seguinte(foraAtual.Ordem) {
			t.Errorf("a outra empresa contou loja de fora: %v", fora)
		}
	}
	if len(fora) != 2 {
		t.Errorf("a outra empresa devia ver as suas duas: %v", fora)
	}

	// MCP: listar_lojas passa pelo mesmo service e traz o mesmo número
	leitura := h.sessaoMCPNome(t, c, "Leitura SELETOR-63", "mcp:read")
	res, recusou := chamarOuRecusa(leitura, "listar_lojas", map[string]any{})
	if recusou {
		t.Fatalf("listar_lojas: %s", textoMCP(res))
	}
	var porMCP []loja
	texto := textoMCP(res)
	if err := json.Unmarshal([]byte(texto), &porMCP); err != nil {
		var env map[string][]loja
		if err := json.Unmarshal([]byte(texto), &env); err != nil {
			t.Fatalf("resposta que não é lista: %v: %s", err, texto)
		}
		for _, v := range env {
			porMCP = v
		}
	}
	if got := porID(porMCP); got[ultima] != cor || got[primeira] != lojas[primeira] {
		t.Errorf("listar_lojas com outra cor: %v", got)
	}
}
