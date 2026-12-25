package app_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
)

// Revisão do filtros-58: os descartes que sobraram (datas, campos só de dígitos, filtros que o MCP ignorava) e a ordem entre a
// permissão e o 422.

func TestFiltroInvalidoDataAvisosEAlertas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Filtros Datas")
	for _, path := range []string{
		"/v1/notificacoes?de=zzz",
		"/v1/notificacoes?ate=24/12/2026",
		"/v1/seguranca/alertas?de=zzz",
		"/v1/seguranca/alertas?ate=24/12/2026",
	} {
		if r := c.do("GET", path, nil); r.Status != 422 {
			t.Errorf("GET %s: esperava 422, veio %d: %s", path, r.Status, r.Body)
		}
	}
	expect(t, c.do("GET", "/v1/notificacoes?de=2026-01-01&ate=2026-12-31", nil), 200)
	expect(t, c.do("GET", "/v1/seguranca/alertas?de=2026-01-01&ate=2026-12-31", nil), 200)
	s := h.sessaoMCP(t, c)
	for _, campo := range []string{"de", "ate"} {
		if out, err := chamarMCP(s, "listar_notificacoes", map[string]any{campo: "zzz"}); err == nil || !strings.Contains(err.Error(), campo) {
			t.Errorf("listar_notificacoes %s=zzz: esperava erro no campo, veio %v (saída %v)", campo, err, out)
		}
	}
	if out, err := chamarMCP(s, "listar_jornadas_email", map[string]any{"ativa": "zzz"}); err == nil || !strings.Contains(err.Error(), "ativa") {
		t.Errorf("listar_jornadas_email ativa=zzz: esperava erro no campo, veio %v (saída %v)", err, out)
	}
}

// Sem a permissão a resposta é 403, mesmo com o filtro errado: o 422 não pode vir antes.
func TestFiltroInvalidoNaoPassaNaFrenteDaPermissao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Filtros Permissao")
	so := usuarioCom(t, h, c, "So Clientes", "so.clientes@nitrous.test", []string{"cadastros.clientes.ver"})
	for _, path := range []string{
		"/v1/etiquetas/itens?tabela_id=abc",
		"/v1/etiquetas/itens?ids=abc",
		"/v1/fiscal/pacote-contador/contagem?mes=2026-01&loja_ids=abc",
		"/v1/seguranca/alertas?de=zzz",
		"/v1/produtos?grupo_id=abc",
		"/v1/financeiro/contas-a-receber?pessoa_id=abc",
		"/v1/transferencias?codigo=abc",
		"/v1/cotacoes?numero=abc",
		"/v1/vendas?cliente_id=abc",
		"/v1/crm-campo/oportunidades?cliente_id=abc",
	} {
		if r := so.do("GET", path, nil); r.Status != 403 {
			t.Errorf("GET %s sem permissão: esperava 403, veio %d: %s", path, r.Status, r.Body)
		}
	}
	expect(t, c.do("GET", "/v1/etiquetas/itens?tabela_id=abc", nil), 422)
	expect(t, c.do("GET", "/v1/fiscal/pacote-contador/contagem?mes=2026-01&loja_ids=abc", nil), 422)
}

// Campo de busca que compara só os dígitos: texto sem dígito nenhum não casa com nada (antes tirava o filtro). Sem erro, porque
// o campo é digitado aos poucos.
func TestFiltroSoDeDigitosSemDigitoNaoAlarga(t *testing.T) {
	h := setup(t)
	e := montarBoletos(t, h, "Filtros Digitos")
	expect(t, e.c.do("POST", "/v1/financeiro/boletos", map[string]any{"lancamento_ids": e.receber(t, nil)}), 201)
	var lojas []map[string]any
	e.c.do("GET", "/v1/lojas", nil).JSON(&lojas)
	expect(t, e.c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Funcionário dos dígitos", "lojas": []any{lojas[0]["id"]}, "acesso": map[string]any{"permitir": false}}), 201)
	total := func(path string) float64 {
		t.Helper()
		r := e.c.do("GET", path, nil)
		expect(t, r, 200)
		return r.M()["total"].(float64)
	}
	for _, c := range []struct{ base, filtro string }{
		{"/v1/clientes", "telefone=abc"},
		{"/v1/financeiro/boletos", "nosso_numero=abc"},
		{"/v1/relatorios/clientes", "telefone=abc"},
		{"/v1/relatorios/funcionarios", "telefone=abc"},
	} {
		if n := total(c.base); n == 0 {
			t.Fatalf("GET %s: o preparo não criou registro", c.base)
		}
		if n := total(c.base + "?" + c.filtro); n != 0 {
			t.Errorf("GET %s?%s: esperava lista vazia, veio %v", c.base, c.filtro, n)
		}
	}
}

// A fila de contingência aplica os filtros que anuncia, no MCP e no HTTP.
func TestFiltroFilaDeContingencia(t *testing.T) {
	f := &sefazEnvioPerdido{}
	h, c, x := cenarioEmissao(t, "Filtros Contingencia", func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }, false)
	_, in := preparaNFCeBahia(t, c, x, "Loja Bahia")
	expect(t, vendaNFCe(t, h, c, x, in), 201)
	s := h.sessaoMCP(t, c)
	totalMCP := func(args map[string]any) float64 {
		t.Helper()
		out, err := chamarMCP(s, "listar_contingencias_nfce", args)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return normalizaJSON(out).(map[string]any)["total"].(float64)
	}
	if n := totalMCP(map[string]any{}); n != 1 {
		t.Fatalf("esperava uma nota na fila, veio %v", n)
	}
	for _, args := range []map[string]any{
		{"cliente_id": uuid.Must(uuid.NewV7()).String()},
		{"de": "2100-01-01"},
		{"ate": "2000-01-01"},
		{"situacao": "cancelada"},
		{"busca": "destinatario que nao existe"},
	} {
		if n := totalMCP(args); n != 0 {
			t.Errorf("MCP %v: esperava fila vazia, veio %v", args, n)
		}
	}
	for _, args := range []map[string]any{{"cliente_id": "abc"}, {"de": "zzz"}} {
		if out, err := chamarMCP(s, "listar_contingencias_nfce", args); err == nil {
			t.Errorf("MCP %v: esperava erro, veio %v", args, out)
		}
	}
	expect(t, c.do("GET", "/v1/fiscal/nfce/contingencias?de=zzz", nil), 422)
	r := c.do("GET", "/v1/fiscal/nfce/contingencias?de=2100-01-01", nil)
	expect(t, r, 200)
	if r.M()["total"].(float64) != 0 {
		t.Errorf("HTTP de=2100-01-01: %s", r.Body)
	}
}
