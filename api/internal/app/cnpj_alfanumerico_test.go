package app_test

import (
	"strings"
	"testing"
)

// CNPJ alfanumérico (IN RFB 2.229/2024): exemplo oficial da Receita.
const cnpjAlfa = "12.ABC.345/01DE-35"

func TestCNPJAlfanumericoEmClientesEFornecedores(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja CNPJ Alfa")

	// DV errado e letra no DV são recusados, nos dois cadastros
	for _, rota := range []string{"/v1/clientes", "/v1/fornecedores"} {
		for _, ruim := range []string{"12.ABC.345/01DE-36", "12.ABC.345/01DE-3A", "12.ABC.345/01DX-35"} {
			r := c.do("POST", rota, clientePJ(ruim, "Alfa Ruim"))
			expect(t, r, 422)
			if !strings.Contains(string(r.Body), "CNPJ inválido") {
				t.Fatalf("%s %s: %s", rota, ruim, r.Body)
			}
		}
	}

	// cliente: aceita com pontuação e minúsculas, guarda em maiúsculas sem pontuação
	r := c.do("POST", "/v1/clientes", clientePJ("12.abc.345/01de-35", "Alfa Cliente"))
	expect(t, r, 201)
	cli := r.M()
	if cli["documento"] != "12ABC34501DE35" || cli["documento_formatado"] != cnpjAlfa {
		t.Fatalf("cliente: %s", r.Body)
	}
	id := cli["id"].(string)

	// duplicado (mesmo CNPJ, escrito de outro jeito)
	r = c.do("POST", "/v1/clientes", clientePJ("12ABC34501DE35", "Alfa Duplicado"))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "Já existe cliente") {
		t.Fatalf("duplicado: %s", r.Body)
	}

	// fornecedor com o mesmo CNPJ
	r = c.do("POST", "/v1/fornecedores", clientePJ(cnpjAlfa, "Alfa Fornecedor"))
	expect(t, r, 201)
	if r.M()["documento"] != "12ABC34501DE35" {
		t.Fatalf("fornecedor: %s", r.Body)
	}

	// busca pelo CNPJ, com e sem pontuação, e leitura
	for _, q := range []string{"12ABC34501DE35", "12abc34501de35", "12.ABC.345"} {
		var page struct {
			Items []map[string]any `json:"items"`
		}
		c.do("GET", "/v1/clientes?q="+strings.ReplaceAll(q, "/", "%2F"), nil).JSON(&page)
		if len(page.Items) != 1 || page.Items[0]["id"] != id || page.Items[0]["documento_formatado"] != cnpjAlfa {
			t.Fatalf("busca %q: %v", q, page.Items)
		}
	}
	r = c.do("GET", "/v1/clientes/"+id, nil)
	expect(t, r, 200)
	if r.M()["documento_formatado"] != cnpjAlfa {
		t.Fatalf("leitura: %s", r.Body)
	}

	// edição para outro CNPJ alfanumérico inválido é recusada
	body := clientePJ("12ABC34501DE99", "Alfa Cliente")
	expect(t, c.do("PUT", "/v1/clientes/"+id, body), 422)
}

func TestCNPJAlfanumericoEmEmpresaLojaECampoExtra(t *testing.T) {
	h := setup(t)

	// cadastro da empresa
	r := h.anon().do("POST", "/v1/auth/cadastro?modo=token", map[string]any{"empresa": "Alfa SA", "nome": "Admin", "email": "alfa-sa@nitrous.test", "senha": "senha-forte-123", "cnpj": "12ABC34501DE36"})
	expect(t, r, 422)
	r = h.anon().do("POST", "/v1/auth/cadastro?modo=token", map[string]any{"empresa": "Alfa SA", "nome": "Admin", "email": "alfa-sa@nitrous.test", "senha": "senha-forte-123", "cnpj": "12abc34501de35"})
	expect(t, r, 200)
	c := &client{h: h, token: r.M()["access_token"].(string)}

	// loja nova
	expect(t, c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Ruim", "cnpj": "12ABC34501DE36"}), 422)
	r = c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Alfa", "cnpj": cnpjAlfa})
	expect(t, r, 201)
	if r.M()["cnpj"] != "12ABC34501DE35" {
		t.Fatalf("loja: %s", r.Body)
	}

	// campo extra do tipo cnpj
	r = c.do("POST", "/v1/campos-extras", map[string]any{"entidade": "cliente", "nome": "CNPJ da matriz", "tipo": "cnpj"})
	expect(t, r, 201)
	campo := r.M()["id"].(string)
	base := map[string]any{"tipo_pessoa": "PF", "nome": "Com extra"}
	base["campos_extras"] = map[string]any{campo: "12.ABC.345/01DE-36"}
	expect(t, c.do("POST", "/v1/clientes", base), 422)
	base["campos_extras"] = map[string]any{campo: cnpjAlfa}
	r = c.do("POST", "/v1/clientes", base)
	expect(t, r, 201)
	if extras := r.M()["campos_extras"].(map[string]any); extras[campo] != "12ABC34501DE35" {
		t.Fatalf("extra: %v", extras)
	}

	// consulta pública (modo fake nos testes) aceita o formato; DV errado não
	expect(t, c.do("GET", "/v1/consultas/cnpj/12ABC34501DE35", nil), 200)
	expect(t, c.do("GET", "/v1/consultas/cnpj/12ABC34501DE36", nil), 422)
}

func TestCNPJAlfanumericoNaChavePix(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Pix CNPJ Alfa")
	b := montarFin(t, c)
	put := func(chave string) resp {
		return c.do("PUT", "/v1/financeiro/contas-bancarias/"+b.conta2, map[string]any{"nome": "Banco Teste PJ", "pix_tipo": "cnpj", "pix_chave": chave})
	}
	expect(t, put("12.ABC.345/01DE-36"), 422)
	r := put("12.abc.345/01de-35")
	expect(t, r, 200)
	if r.M()["pix_chave"] != "12ABC34501DE35" || r.M()["pix_chave_mascarada"] == "12ABC34501DE35" {
		t.Fatalf("conta: %s", r.Body)
	}

	// o BR Code carrega a chave alfanumérica em maiúsculas
	r = c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(nil))
	expect(t, r, 201)
	r = c.do("POST", "/v1/financeiro/pix", map[string]any{"lancamento_id": r.M()["id"]})
	expect(t, r, 200)
	campos := pixCampos(t, r.M()["copia_e_cola"].(string))
	if campos["54"] != "500.00" || !strings.Contains(campos["26"], "011412ABC34501DE35") {
		t.Fatalf("BR Code: %v", campos)
	}
}

func TestCNPJCaracteresProibidosNosServices(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("CNPJ estrito")
	b := montarFin(t, c)
	r := c.do("POST", "/v1/campos-extras", map[string]any{"entidade": "cliente", "nome": "Matriz", "tipo": "cnpj"})
	expect(t, r, 201)
	campo := r.M()["id"].(string)
	for _, sufixo := range []string{"!", "\u00e9", "\x00", "\t", "\n"} {
		doc := "12ABC34501DE35" + sufixo
		expect(t, c.do("PUT", "/v1/financeiro/contas-bancarias/"+b.conta2, map[string]any{"nome": "Banco", "pix_tipo": "cnpj", "pix_chave": doc}), 422)
		expect(t, c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Extra", "campos_extras": map[string]any{campo: doc}}), 422)
		for _, rota := range []string{"/v1/clientes", "/v1/fornecedores"} {
			expect(t, c.do("POST", rota, clientePJ(doc, "Cliente estrito")), 422)
		}
		expect(t, c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial", "cnpj": doc}), 422)
		expect(t, h.anon().do("POST", "/v1/auth/cadastro?modo=token", map[string]any{"empresa": "Empresa", "nome": "Admin", "email": "estrito@nitrous.test", "senha": "senha-forte-123", "cnpj": doc}), 422)
	}
}
