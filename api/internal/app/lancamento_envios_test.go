package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/mail"
)

func enviosLanc(t *testing.T, c *client, tipo, id string) []map[string]any {
	t.Helper()
	r := c.do("GET", "/v1/financeiro/"+tipo+"/"+id+"/envios", nil)
	expect(t, r, 200)
	var out []map[string]any
	r.JSON(&out)
	return out
}

// FIN-06: o e-mail do Pix entra no histórico do lançamento; a falha também, como falha.
func TestLancamentoEnvios(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Envios Lancamento")
	b := montarFin(t, c)
	expect(t, c.do("PUT", "/v1/financeiro/contas-bancarias/"+b.conta2, map[string]any{"nome": "Banco Teste PJ", "pix_tipo": "cnpj", "pix_chave": "42407426000104"}), 200)
	r := c.do("POST", "/v1/clientes", clientePJ("11222333000181", "Cliente Envios"))
	expect(t, r, 201)
	r = c.do("POST", "/v1/financeiro/contas-a-receber", b.receber(map[string]any{"pessoa_id": r.M()["id"], "vencimento": "2026-12-10"}))
	expect(t, r, 201)
	id := r.M()["id"].(string)

	if len(enviosLanc(t, c, "contas-a-receber", id)) != 0 {
		t.Fatal("lançamento novo não tem envios")
	}
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+id+"/enviar-pix", map[string]any{"para": "cliente@nitrous.test"}), 200)
	mem := h.app.Mail.(*mail.Memoria)
	mem.Erro = errors.New("servidor de e-mail fora do ar")
	defer func() { mem.Erro = nil }()
	expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+id+"/enviar-pix", map[string]any{"para": "outro@nitrous.test"}), 422)

	lista := enviosLanc(t, c, "contas-a-receber", id)
	if len(lista) != 2 {
		t.Fatalf("esperava 2 envios: %v", lista)
	}
	falha, ok := lista[0], lista[1] // mais novo primeiro
	if falha["status"] != "falhou" || falha["destino"] != "outro@nitrous.test" || falha["documento"] != "pix" || !strings.Contains(falha["erro"].(string), "fora do ar") {
		t.Fatalf("falha: %v", falha)
	}
	if ok["status"] != "enviado" || ok["destino"] != "cliente@nitrous.test" || ok["canal"] != "email" || ok["erro"] != "" {
		t.Fatalf("enviado: %v", ok)
	}

	// o tipo errado não enxerga o lançamento
	expect(t, c.do("GET", "/v1/financeiro/contas-a-pagar/"+id+"/envios", nil), 404)

	// só ver: o endereço vem mascarado; editar: inteiro
	soVer := pixUsuario(t, h, c, "SoVerEnvios", "financeiro.receber.ver")
	for _, e := range enviosLanc(t, soVer, "contas-a-receber", id) {
		if strings.Contains(e["destino"].(string), "nitrous") && !strings.HasSuffix(e["destino"].(string), "•••@nitrous.test") {
			t.Fatalf("destino sem máscara: %v", e)
		}
		if strings.HasPrefix(e["destino"].(string), "cliente@") {
			t.Fatalf("destino inteiro para quem só vê: %v", e)
		}
	}
	editor := pixUsuario(t, h, c, "EditaEnvios", "financeiro.receber.ver", "financeiro.receber.editar")
	if enviosLanc(t, editor, "contas-a-receber", id)[1]["destino"] != "cliente@nitrous.test" {
		t.Fatal("quem edita vê o endereço inteiro")
	}
	// sem a permissão do lado
	expect(t, pixUsuario(t, h, c, "SoPagarEnvios", "financeiro.pagar.ver").do("GET", "/v1/financeiro/contas-a-receber/"+id+"/envios", nil), 403)
	expect(t, h.anon().do("GET", "/v1/financeiro/contas-a-receber/"+id+"/envios", nil), 401)

	// MCP: mesma leitura
	s := h.sessaoMCP(t, c)
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "envios_lancamento", Arguments: map[string]any{"tipo": "receber", "id": id}})
	if err != nil || res.IsError {
		t.Fatalf("envios_lancamento: %v %v", err, res)
	}
	// a chave mcp:read só tem financeiro.receber.ver (sem .editar): vê o destino mascarado, como quem só vê na tela
	if txt := textoMCP(res); !strings.Contains(txt, "falhou") || !strings.Contains(txt, "•••@nitrous.test") || strings.Contains(txt, "cliente@nitrous.test") {
		t.Fatalf("resposta: %s", txt)
	}
}

func TestLancamentoEnviosIsolamento(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Envios Empresa A")
	b2, _ := h.empresa("Envios Empresa B")
	fa, fb := montarFin(t, a), montarFin(t, b2)
	expect(t, a.do("PUT", "/v1/financeiro/contas-bancarias/"+fa.conta2, map[string]any{"nome": "Banco Teste PJ", "pix_tipo": "cnpj", "pix_chave": "42407426000104"}), 200)
	r := a.do("POST", "/v1/financeiro/contas-a-receber", fa.receber(nil))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	r = b2.do("POST", "/v1/financeiro/contas-a-receber", fb.receber(nil))
	expect(t, r, 201)
	idB := r.M()["id"].(string)
	// a empresa A tem um envio gravado (com lancamento_id preenchido); a B não o enxerga nem pelo id do lançamento da A
	expect(t, a.do("POST", "/v1/financeiro/contas-a-receber/"+id+"/enviar-pix", map[string]any{"para": "a@nitrous.test"}), 200)
	if len(enviosLanc(t, a, "contas-a-receber", id)) != 1 {
		t.Fatal("a empresa A deveria ter 1 envio")
	}
	expect(t, b2.do("GET", "/v1/financeiro/contas-a-receber/"+id+"/envios", nil), 404)
	if len(enviosLanc(t, b2, "contas-a-receber", idB)) != 0 {
		t.Fatal("B viu envio da A")
	}
	// no banco: a FK composta não deixa a B gravar envio apontando para o lançamento da A
	ctx := context.Background()
	var tenantA, tenantB string
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id FROM lancamentos WHERE id = $1`, id).Scan(&tenantA); err != nil {
		t.Fatal(err)
	}
	if err := h.db.Sys.QueryRow(ctx, `SELECT tenant_id FROM lancamentos WHERE id = $1`, idB).Scan(&tenantB); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO nota_envios (id, tenant_id, lancamento_id, destino, status) VALUES (gen_random_uuid(), $1, $2, 'x@nitrous.test', 'enviado')`, tenantB, id); err == nil {
		t.Fatal("a FK composta deveria recusar envio da empresa B no lançamento da A")
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO nota_envios (id, tenant_id, lancamento_id, destino, status) VALUES (gen_random_uuid(), $1, $2, 'x@nitrous.test', 'enviado')`, tenantA, id); err != nil {
		t.Fatalf("o envio da própria empresa deveria entrar: %v", err)
	}
}
