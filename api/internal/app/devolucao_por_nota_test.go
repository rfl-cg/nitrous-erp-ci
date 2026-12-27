package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/fiscal"
)

// chaveValida monta uma chave de 44 dígitos com o dígito verificador certo (o do pacote fiscal).
func chaveValida(modelo, serie, numero int) string {
	base := fmt.Sprintf("29261111222333000181%02d%03d%09d1%08d", modelo, serie, numero, numero)
	dv, _ := fiscal.DigitoVerificador(base)
	return fmt.Sprintf("%s%d", base, dv)
}

// DEV-02: a devolução acha a venda pelo número ou pela chave da NF-e e da NFC-e autorizada.
func TestDevolucaoPorNota(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Devolucao Nota")
	x := montarVendas(t, c)
	ctx := context.Background()
	var tenant string
	if err := h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Loja Devolucao Nota'`).Scan(&tenant); err != nil {
		t.Fatal(err)
	}
	v1 := vendaArroz(t, c, x, "3", nil)["id"].(string)
	v2 := vendaArroz(t, c, x, "1", nil)["id"].(string)
	// uma venda só tem uma NF-e ativa (índice notas_fiscais_pedido_ativo_uq): cada nota autorizada a mais vai para outra venda
	v3 := vendaArroz(t, c, x, "1", nil)["id"].(string)
	v4 := vendaArroz(t, c, x, "1", nil)["id"].(string)
	v5 := vendaArroz(t, c, x, "1", nil)["id"].(string)
	notaX := func(modelo, serie, numero int, status, pedido string, finalidade, ambiente int) string {
		chave := chaveValida(modelo, serie, numero)
		_, err := h.db.Sys.Exec(ctx, `INSERT INTO notas_fiscais (id, tenant_id, loja_id, modelo, serie, numero, status, ambiente, finalidade, emissao, chave, pedido_id, token)
			VALUES (gen_random_uuid(), $1, $2, $3, $4, $5, $6, $9, $10, now(), $7, NULLIF($8,'')::uuid, gen_random_uuid()::text)`, tenant, x.b.loja, modelo, serie, numero, status, chave, pedido, ambiente, finalidade)
		if err != nil {
			t.Fatal(err)
		}
		return chave
	}
	nota := func(modelo, serie, numero int, status, pedido string) string {
		return notaX(modelo, serie, numero, status, pedido, 1, 2)
	}
	chaveNFe := nota(55, 1, 101, "autorizada", v1)
	nota(65, 2, 7, "autorizada", v2)
	nota(55, 1, 102, "cancelada", v1)
	chaveDen := nota(55, 1, 103, "denegada", v1)
	nota(55, 1, 104, "autorizada", "")
	nota(55, 1, 300, "autorizada", v3) // mesmo número em duas séries
	nota(55, 2, 300, "autorizada", v2)
	notaX(55, 1, 400, "autorizada", v4, 4, 2) // NF-e de devolução (finalidade 4): não é a venda
	notaX(55, 1, 401, "autorizada", v5, 1, 1) // ambiente de produção com a loja em homologação
	chaveNFCe := chaveValida(65, 2, 7)

	// por número da NF-e e por chave levam à mesma venda
	r := c.do("GET", "/v1/devolucoes/venda?por=nfe&numero=101", nil)
	expect(t, r, 200)
	if r.M()["pedido_id"] != v1 || r.M()["pode_devolver"] != true {
		t.Fatalf("por número da NF-e: %s", r.Body)
	}
	expect(t, c.do("GET", "/v1/devolucoes/venda?por=nfe&numero=101/1", nil), 200)
	r = c.do("GET", "/v1/devolucoes/venda?por=nfe&numero="+chaveNFe, nil)
	expect(t, r, 200)
	if r.M()["pedido_id"] != v1 {
		t.Fatalf("por chave: %s", r.Body)
	}
	// o leitor manda espaços entre os grupos
	expect(t, c.do("GET", "/v1/devolucoes/venda?por=nfe&numero="+strings.Join([]string{chaveNFe[:4], chaveNFe[4:20], chaveNFe[20:]}, "%20"), nil), 200)
	// NFC-e pelo número; o modelo importa
	r = c.do("GET", "/v1/devolucoes/venda?por=nfce&numero=7", nil)
	expect(t, r, 200)
	if r.M()["pedido_id"] != v2 {
		t.Fatalf("por número da NFC-e: %s", r.Body)
	}
	expect(t, c.do("GET", "/v1/devolucoes/venda?por=nfe&numero=7", nil), 422)
	expect(t, c.do("GET", "/v1/devolucoes/venda?por=nfce&numero=101", nil), 422)
	expect(t, c.do("GET", "/v1/devolucoes/venda?por=nfce&numero="+chaveNFe, nil), 422)

	// finalidade de devolução, ambiente diferente do da loja e modelo trocado
	for _, n := range []string{"400", "401"} {
		expect(t, c.do("GET", "/v1/devolucoes/venda?por=nfe&numero="+n, nil), 422)
	}
	r = c.do("GET", "/v1/devolucoes/venda?por=nfe&numero="+chaveNFCe, nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "NFC-e") {
		t.Fatalf("dica do modelo: %s", r.Body)
	}
	expect(t, c.do("GET", "/v1/devolucoes/venda?por=nfe&numero=12-1", nil), 422) // traço vale como barra
	expect(t, c.do("GET", "/v1/devolucoes/venda?por=nfe&numero=101-1", nil), 200)
	expect(t, c.do("GET", "/v1/devolucoes/venda?por=nfe&numero=101.", nil), 200)

	// cancelada, denegada e sem venda não valem
	r = c.do("GET", "/v1/devolucoes/venda?por=nfe&numero=102", nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "não é uma venda válida") {
		t.Fatalf("cancelada: %s", r.Body)
	}
	expect(t, c.do("GET", "/v1/devolucoes/venda?por=nfe&numero="+chaveDen, nil), 422)
	expect(t, c.do("GET", "/v1/devolucoes/venda?por=nfe&numero=104", nil), 422)
	expect(t, c.do("GET", "/v1/devolucoes/venda?por=nfe&numero=999", nil), 422)
	expect(t, c.do("GET", "/v1/devolucoes/venda?por=nfe", nil), 422)

	// chave com o dígito errado ou curta
	ruim := chaveNFe[:43] + string(rune('0'+(int(chaveNFe[43]-'0')+1)%10))
	r = c.do("GET", "/v1/devolucoes/venda?por=nfe&numero="+ruim, nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "dígito verificador") {
		t.Fatalf("DV errado: %s", r.Body)
	}
	expect(t, c.do("GET", "/v1/devolucoes/venda?por=nfe&numero="+chaveNFe[:41], nil), 422)

	// mesmo número em duas séries pede a série
	r = c.do("GET", "/v1/devolucoes/venda?por=nfe&numero=300", nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "série") {
		t.Fatalf("pedir a série: %s", r.Body)
	}
	r = c.do("GET", "/v1/devolucoes/venda?por=nfe&numero=300&serie=2", nil)
	expect(t, r, 200)
	if r.M()["pedido_id"] != v2 {
		t.Fatalf("série 2: %s", r.Body)
	}
	r = c.do("GET", "/v1/devolucoes/venda?por=nfe&numero=300/1", nil)
	expect(t, r, 200)
	if r.M()["pedido_id"] != v3 {
		t.Fatalf("série 1: %s", r.Body)
	}

	// outra loja da mesma empresa não enxerga a nota
	r = c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Nota", "cnpj": "11222333000262"})
	expect(t, r, 201)
	expect(t, c.do("GET", "/v1/devolucoes/venda?por=nfe&numero=101&loja_id="+r.M()["id"].(string), nil), 422)

	// a busca pelo número da venda não muda
	expect(t, c.do("GET", "/v1/devolucoes/venda?numero=1", nil), 200)
	expect(t, c.do("GET", "/v1/devolucoes/venda?por=nfe&numero=1", nil), 422)

	// MCP: a mesma busca, sem regra nova
	s := h.sessaoMCP(t, c)
	res, _ := s.CallTool(ctx, &mcp.CallToolParams{Name: "buscar_venda_devolucao", Arguments: map[string]any{"por": "nfe", "numero": chaveNFe}})
	if res.IsError || !strings.Contains(textoMCP(res), v1) {
		t.Fatalf("buscar_venda_devolucao: %+v", res)
	}
	res, _ = s.CallTool(ctx, &mcp.CallToolParams{Name: "buscar_venda_devolucao", Arguments: map[string]any{"por": "nfe", "numero": "102"}})
	if !res.IsError {
		t.Fatal("nota cancelada deveria falhar no MCP")
	}

	// outra empresa não acha a nota (RLS), nem pela chave
	b, _ := h.empresa("Loja Devolucao Nota B")
	expect(t, b.do("GET", "/v1/devolucoes/venda?por=nfe&numero=101", nil), 422)
	expect(t, b.do("GET", "/v1/devolucoes/venda?por=nfe&numero="+chaveNFe, nil), 422)
	expect(t, b.do("GET", "/v1/devolucoes/venda?por=nfce&numero=7", nil), 422)
}
