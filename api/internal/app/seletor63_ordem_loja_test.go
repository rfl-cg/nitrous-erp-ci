package app_test

import (
	"encoding/json"
	"testing"
)

// SELETOR-63: a `ordem` da loja é a da criação entre todas as da empresa. A cor da marca sai dela, então ela não pode mudar conforme quem
// olha (acesso a uma loja só), nem quando uma loja anterior é inativada; e cada empresa conta só as suas.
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
	// os nomes saem na ordem contrária da criação: a lista vem por nome, a ordem não
	meio := criar(c, "Zeta Filial")
	ultima := criar(c, "Alfa Filial")
	criar(outra, "Filial de Fora")

	type loja struct {
		ID    string `json:"id"`
		Ordem int    `json:"ordem"`
	}
	porID := func(ls []loja) map[string]int {
		m := map[string]int{}
		for _, l := range ls {
			m[l.ID] = l.Ordem
		}
		return m
	}
	daRota := func(cl *client) map[string]int {
		t.Helper()
		var ls []loja
		r := cl.do("GET", "/v1/lojas", nil)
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
	if atual.Ordem != 1 || lojas[primeira] != 1 || lojas[meio] != 2 || lojas[ultima] != 3 {
		t.Fatalf("ordem de criação: atual=%d lojas=%v", atual.Ordem, lojas)
	}
	restrito := usuarioComLojas(t, h, c, "So a ultima", []string{"config.chaves_api", "cadastros.clientes.ver"}, []string{ultima})
	soMe, soAtual := doMe(restrito)
	if len(soMe) != 1 || soMe[ultima] != 3 || soAtual.Ordem != 3 || daRota(restrito)[ultima] != 3 {
		t.Fatalf("quem vê só a última precisa vê-la como 3: me=%v atual=%d", soMe, soAtual.Ordem)
	}

	expect(t, c.do("PUT", "/v1/lojas/"+meio, map[string]any{"nome": "Zeta Filial", "ativo": false}), 200)
	for quem, got := range map[string]map[string]int{"admin": daRota(c), "restrito": daRota(restrito)} {
		if got[ultima] != 3 {
			t.Errorf("%s: inativar a do meio mudou a ordem da última: %v", quem, got)
		}
	}
	if got := daRota(c); got[primeira] != 1 || len(got) != 2 {
		t.Errorf("depois de inativar: %v", got)
	}
	// a lista de gestão traz também a inativa, com o número que ela sempre teve
	var gestao []loja
	r := c.do("GET", "/v1/lojas/gestao", nil)
	expect(t, r, 200)
	r.JSON(&gestao)
	if got := porID(gestao); got[primeira] != 1 || got[meio] != 2 || got[ultima] != 3 {
		t.Errorf("gestão com outra ordem: %v", got)
	}
	if got := daRota(outra); len(got) != 2 {
		t.Errorf("a outra empresa devia ver as suas duas: %v", got)
	} else {
		for _, o := range got {
			if o < 1 || o > 2 {
				t.Errorf("a outra empresa contou loja de fora: %v", got)
			}
		}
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
	if got := porID(porMCP); got[ultima] != 3 || got[primeira] != 1 {
		t.Errorf("listar_lojas com outra ordem: %v", got)
	}
}
