package app_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// VC-03: simulação da Conta da venda por item, perfis de percentuais e miniatura da foto.

func simular(c *client, corpo map[string]any) resp {
	return c.do("POST", "/v1/vendas/simulacao-item", corpo)
}

func TestCampoSimulacaoItemEPerfis(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo Conta")
	r := k.dono.do("GET", "/v1/campo/catalogo?q=arroz", nil)
	expect(t, r, 200)
	arroz := r.M()["items"].([]any)[0].(map[string]any)["id"].(string)
	// alíquotas da loja: ICMS 10% sobre o preço e PIS/COFINS 5% só sobre o valor agregado
	expect(t, k.dono.do("PUT", "/v1/lojas/"+k.loja+"/aliquotas", map[string]any{"itens": []map[string]any{
		{"nome": "ICMS", "percentual": "10", "base": "preco"}, {"nome": "PIS/COFINS", "percentual": "5", "base": "agregado"}}}), 200)

	// o vendedor não tem custos: nem simula nem lista perfis
	expect(t, simular(k.vendedor, map[string]any{"item_id": arroz, "preco": "20"}), 403)
	expect(t, k.vendedor.do("GET", "/v1/campo/perfis-percentuais", nil), 403)

	// custo 12,00 (10 + 2 de despesas), preço 20,00, margem desejada 10%: a mesma conta do LX-02
	r = simular(k.gerente, map[string]any{"item_id": arroz, "preco": "20", "margem_desejada": "10"})
	expect(t, r, 200)
	m := r.M()
	if m["origem"] != "loja" || m["custo"] != "12.00" || m["sai"] != "2.40" || m["sobra"] != "5.60" || m["margem"] != "28.00" || m["prejuizo"] != false ||
		m["minimo_sem_prejuizo"] != "13.42" || m["preco_com_margem"] != "15.20" || m["total_pct"] != "15.00" {
		t.Fatalf("simulação: %s", r.Body)
	}
	ps := m["percentuais"].([]any)
	if len(ps) != 2 || ps[0].(map[string]any)["valor"] != "2.00" || ps[1].(map[string]any)["valor"] != "0.40" {
		t.Fatalf("percentuais: %v", ps)
	}
	// abaixo do mínimo dá prejuízo
	r = simular(k.gerente, map[string]any{"item_id": arroz, "preco": "12"})
	expect(t, r, 200)
	if r.M()["prejuizo"] != true || r.M()["sobra"] != "-1.20" {
		t.Fatalf("prejuízo: %s", r.Body)
	}
	// calculadora avulsa: sem item, custo digitado, percentuais só desta simulação
	r = simular(k.gerente, map[string]any{"custo": "96", "preco": "120", "percentuais": []map[string]any{{"nome": "ICMS", "percentual": "12"}, {"nome": "PIS/COFINS", "percentual": "9.25"}, {"nome": "Comissão", "percentual": "3"}}})
	expect(t, r, 200)
	if r.M()["origem"] != "manual" || r.M()["sai"] != "29.10" || r.M()["sobra"] != "-5.10" || r.M()["minimo_sem_prejuizo"] != "126.74" {
		t.Fatalf("avulsa: %s", r.Body)
	}
	// sem item e sem custo: vale custo zero, com o selo «sem custo» (a calculadora ainda mostra o que sai do preço)
	if r := simular(k.gerente, map[string]any{"preco": "10"}); r.Status != 200 || !strings.Contains(string(r.Body), "sem_custo") || strings.Contains(string(r.Body), "minimo_sem_prejuizo") {
		t.Fatalf("sem custo: %d %s", r.Status, r.Body)
	}
	expect(t, simular(k.gerente, map[string]any{"custo": "5", "preco": "0"}), 422) // preço zero
	expect(t, simular(k.gerente, map[string]any{"custo": "5", "percentuais": []map[string]any{{"nome": "X", "percentual": "70"}}}), 422)

	// perfis: da pessoa, com limite e sem diferenciar maiúsculas no nome
	perfil := map[string]any{"nome": "Varejo SP", "itens": []map[string]any{{"nome": "ICMS", "percentual": "12"}, {"nome": "Comissão", "percentual": "3"}}}
	r = k.gerente.do("POST", "/v1/campo/perfis-percentuais", perfil)
	expect(t, r, 201)
	pid := r.M()["id"].(string)
	if r.M()["total"] != "15.00" {
		t.Fatalf("perfil: %s", r.Body)
	}
	r = simular(k.gerente, map[string]any{"item_id": arroz, "preco": "20", "perfil_id": pid})
	expect(t, r, 200)
	if r.M()["origem"] != "perfil" || r.M()["perfil_nome"] != "Varejo SP" || r.M()["sai"] != "3.00" {
		t.Fatalf("com perfil: %s", r.Body)
	}
	perfil["nome"], perfil["itens"] = "varejo sp", []map[string]any{{"nome": "ICMS", "percentual": "10"}}
	r = k.gerente.do("POST", "/v1/campo/perfis-percentuais", perfil)
	expect(t, r, 201)
	if r.M()["id"] != pid || r.M()["total"] != "10.00" {
		t.Fatalf("mesmo nome deve trocar o perfil: %s", r.Body)
	}
	var lista []map[string]any
	k.gerente.do("GET", "/v1/campo/perfis-percentuais", nil).JSON(&lista)
	if len(lista) != 1 {
		t.Fatalf("lista: %v", lista)
	}
	// perfil de outra pessoa não aparece, não se aplica e não se apaga (o dono tem custos, mas o perfil é do gerente)
	var doDono []map[string]any
	k.dono.do("GET", "/v1/campo/perfis-percentuais", nil).JSON(&doDono)
	if len(doDono) != 0 {
		t.Fatalf("perfil do gerente vazou para o dono: %v", doDono)
	}
	expect(t, simular(k.dono, map[string]any{"item_id": arroz, "preco": "20", "perfil_id": pid}), 404)
	expect(t, k.dono.do("DELETE", "/v1/campo/perfis-percentuais/"+pid, nil), 404)
	expect(t, k.vendedor.do("POST", "/v1/campo/perfis-percentuais", perfil), 403)
	// soma de 90% ou mais é recusada, e o nome é obrigatório
	expect(t, k.gerente.do("POST", "/v1/campo/perfis-percentuais", map[string]any{"nome": "Alto", "itens": []map[string]any{{"nome": "A", "percentual": "60"}, {"nome": "B", "percentual": "30"}}}), 422)
	expect(t, k.gerente.do("POST", "/v1/campo/perfis-percentuais", map[string]any{"nome": " ", "itens": []map[string]any{}}), 422)
	expect(t, k.gerente.do("DELETE", "/v1/campo/perfis-percentuais/"+pid, nil), 204)
	expect(t, k.gerente.do("DELETE", "/v1/campo/perfis-percentuais/"+pid, nil), 404)
	// o limite por pessoa
	for i := 0; i < 20; i++ {
		expect(t, k.gerente.do("POST", "/v1/campo/perfis-percentuais", map[string]any{"nome": fmt.Sprintf("Perfil %d", i), "itens": []map[string]any{{"nome": "ICMS", "percentual": "1"}}}), 201)
	}
	expect(t, k.gerente.do("POST", "/v1/campo/perfis-percentuais", map[string]any{"nome": "Um a mais", "itens": []map[string]any{}}), 409)
}

// A chave mcp:read não tem relatorios.custos.ver: o agente não recebe a conta (a mesma regra do conta_da_venda).
func TestCampoSimulacaoMCPSemCustos(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo Conta MCP")
	s := h.sessaoMCP(t, k.dono)
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "simular_conta_item", Arguments: map[string]any{"custo": "12", "preco": "20"}})
	if err != nil || !res.IsError || strings.Contains(textoMCP(res), "sobra") {
		t.Fatalf("MCP sem custos devia recusar: %v %v", err, textoMCP(res))
	}
}

func TestIsolamentoCampoPerfis(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Perfis RLS A")
	b, _ := h.empresa("Perfis RLS B")
	expect(t, a.do("POST", "/v1/campo/perfis-percentuais", map[string]any{"nome": "A", "itens": []map[string]any{{"nome": "ICMS", "percentual": "12"}}}), 201)
	var n int
	if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM campo_perfis_percentuais`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS: %d %v", n, err)
	}
	var lista []map[string]any
	b.do("GET", "/v1/campo/perfis-percentuais", nil).JSON(&lista)
	if len(lista) != 0 {
		t.Fatalf("os perfis de A vazaram para B: %v", lista)
	}
}

func fotoPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x * 255 / w), uint8(y * 255 / h), 120, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestCampoMiniaturaDaFoto(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Campo Foto")
	outro, _ := h.empresa("Campo Foto Outro")
	r := k.dono.do("GET", "/v1/campo/catalogo?q=cabo+com+saldo", nil)
	expect(t, r, 200)
	cabo := r.M()["items"].([]any)[0].(map[string]any)["id"].(string)
	expect(t, k.dono.upload("/v1/produtos/"+cabo+"/fotos", "cabo.png", fotoPNG(t, 400, 300)), 201)
	r = k.vendedor.do("GET", "/v1/campo/catalogo?q=cabo+com+saldo", nil)
	expect(t, r, 200)
	foto := r.M()["items"].([]any)[0].(map[string]any)["foto_id"].(string)

	get := func(c *client, path string, extra map[string]string) resp {
		req, _ := http.NewRequest(http.MethodGet, h.srv.URL+path, nil)
		if c.token != "" {
			req.Header.Set("Authorization", "Bearer "+c.token)
		}
		for k, v := range extra {
			req.Header.Set(k, v)
		}
		return c.send(req)
	}
	r = get(k.vendedor, "/v1/campo/foto/"+foto+"?w=160", nil)
	expect(t, r, 200)
	cfg, formato, err := image.DecodeConfig(bytes.NewReader(r.Body))
	if err != nil || formato != "jpeg" || cfg.Width != 160 || cfg.Height != 120 {
		t.Fatalf("miniatura: %v %s %dx%d", err, formato, cfg.Width, cfg.Height)
	}
	if len(r.Body) > 12_000 || !strings.Contains(r.Header.Get("Cache-Control"), "max-age") || r.Header.Get("Content-Type") != "image/jpeg" || r.Header.Get("ETag") == "" {
		t.Fatalf("cabeçalhos/tamanho: %d %v", len(r.Body), r.Header)
	}
	// o mesmo ETag volta 304; imagem menor que o pedido não é ampliada
	expect(t, get(k.vendedor, "/v1/campo/foto/"+foto+"?w=160", map[string]string{"If-None-Match": r.Header.Get("ETag")}), 304)
	r = get(k.vendedor, "/v1/campo/foto/"+foto+"?w=640", nil)
	expect(t, r, 200)
	if cfg, _, _ := image.DecodeConfig(bytes.NewReader(r.Body)); cfg.Width != 400 {
		t.Fatalf("não deve ampliar: %d", cfg.Width)
	}
	// sem login, de outra empresa, sem permissão de vendas e id que não é foto de produto
	expect(t, get(h.anon(), "/v1/campo/foto/"+foto, nil), 401)
	expect(t, get(outro, "/v1/campo/foto/"+foto, nil), 404)
	g := k.dono.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Só agenda", "permissoes": []string{"agenda.ver"}})
	expect(t, g, 201)
	expect(t, k.dono.do("POST", "/v1/funcionarios", map[string]any{"nome": "Estoquista", "email": "estoque@foto.nitrous.test", "lojas": []string{k.loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-forte-123"}}), 201)
	expect(t, get(login(t, h, "estoque@foto.nitrous.test", "senha-forte-123"), "/v1/campo/foto/"+foto, nil), 403)
	// linha de produto (26/12/2026): quem vê o produto, ou uma tela em que ele é linha, também vê a miniatura
	for i, perm := range []string{"itens.produtos.ver", "estoque.compras.ver", "fiscal.notas.ver", "canais.pedidos.ver"} {
		g := k.dono.do("POST", "/v1/grupos-acesso", map[string]any{"nome": fmt.Sprintf("Só tela %d", i), "permissoes": []string{perm}})
		expect(t, g, 201)
		email := fmt.Sprintf("tela%d@foto.nitrous.test", i)
		expect(t, k.dono.do("POST", "/v1/funcionarios", map[string]any{"nome": fmt.Sprintf("Tela %d", i), "email": email, "lojas": []string{k.loja},
			"acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-forte-123"}}), 201)
		expect(t, get(login(t, h, email, "senha-forte-123"), "/v1/campo/foto/"+foto+"?w=96", nil), 200)
	}
	expect(t, get(k.vendedor, "/v1/campo/foto/00000000-0000-4000-8000-000000000000", nil), 404)

	// com o arquivo sumido do armazenamento: quem já tem a imagem (If-None-Match) recebe 304 sem o servidor ler nada, a já reduzida sai do
	// cache em memória, e só a que precisaria ler o arquivo falha
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE anexos SET storage_key = $2 WHERE id = $1`, foto, "sumiu/"+foto); err != nil {
		t.Fatal(err)
	}
	etag160 := fmt.Sprintf(`"%s-160"`, foto)
	expect(t, get(k.vendedor, "/v1/campo/foto/"+foto+"?w=160", map[string]string{"If-None-Match": etag160}), 304)
	expect(t, get(k.vendedor, "/v1/campo/foto/"+foto+"?w=320", map[string]string{"If-None-Match": fmt.Sprintf(`"%s-320"`, foto)}), 304)
	r = get(k.vendedor, "/v1/campo/foto/"+foto+"?w=160", nil)
	expect(t, r, 200)
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(r.Body)); err != nil || cfg.Width != 160 {
		t.Fatalf("a miniatura em cache: %v", err)
	}
	expect(t, get(k.vendedor, "/v1/campo/foto/"+foto+"?w=320", nil), 404)
	// o cache só é consultado depois da permissão e da empresa: outra empresa não o alcança
	expect(t, get(outro, "/v1/campo/foto/"+foto+"?w=160", map[string]string{"If-None-Match": etag160}), 404)
}
