package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"nitrous/api/internal/fiscal/notas"
)

func TestFiscalNaturezaPadraoPorLoja(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Mercado Padrões por Loja")
	x := montarFiscal(t, c)
	r := c.do("POST", "/v1/lojas", map[string]any{"nome": "Loja Regime Normal", "cnpj": "11444777000161"})
	expect(t, r, 201)
	filial := r.M()["id"].(string)
	expect(t, c.do("PUT", "/v1/fiscal/config?loja_id="+filial, configBody(map[string]any{"crt": 3, "cnpj": "11444777000161"})), 200)
	login := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": email, "senha": "senha-forte-123", "loja_id": filial})
	expect(t, login, 200)
	cFilial := &client{h: h, token: login.M()["access_token"].(string)}

	regra := func(sit string, ufs ...string) map[string]any {
		return map[string]any{"ufs": append([]string{}, ufs...), "icms": map[string]any{"situacao": sit, "origem": 0, "aliquota": "18"},
			"pis": map[string]any{"situacao": "49"}, "cofins": map[string]any{"situacao": "49"},
			"ipi": map[string]any{"situacao": ""}, "ibscbs": map[string]any{"situacao": "000", "cbs": map[string]any{}, "ibs_estadual": map[string]any{}, "ibs_municipal": map[string]any{}}}
	}
	r = c.do("POST", "/v1/fiscal/tributacoes", map[string]any{"nome": "Grupo dos dois regimes", "regras": []any{regra("00"), regra("500", "SP"), regra("102")}})
	expect(t, r, 201)
	grupoID := r.M()["id"]
	natureza := func(nome string) map[string]any {
		return map[string]any{"nome": nome, "tipo": "saida", "finalidade": 1, "consumidor_final": false, "atendimento": 0,
			"grupo_id": grupoID, "cfop_interno": "5102", "cfop_interestadual": "6102", "lojas": []string{x.b.loja, filial}}
	}
	empresa := natureza("Padrão da empresa")
	empresa["padrao"] = "venda_contribuinte"
	expect(t, c.do("POST", "/v1/fiscal/naturezas", empresa), 201)
	local := natureza("Padrão da filial")
	local["padroes_por_loja"] = []map[string]string{{"loja_id": filial, "padrao": "venda_contribuinte"}}
	criada := c.do("POST", "/v1/fiscal/naturezas", local)
	expect(t, criada, 201)
	id := criada.M()["id"].(string)
	delete(local, "padroes_por_loja") // edições por clientes antigos preservam a configuração
	expect(t, c.do("PUT", "/v1/fiscal/naturezas/"+id, local), 200)

	var situacoes []map[string]any
	c.do("GET", "/v1/situacoes-pedido", nil).JSON(&situacoes)
	var situacao any
	for _, s := range situacoes {
		if s["etapa"] == "venda" && s["nome"] == "Em aberto" {
			situacao = s["id"]
		}
	}
	gerar := func(origem *client, modelo string) map[string]any {
		t.Helper()
		v := origem.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "situacao_id": situacao,
			"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "20.00"}}})
		expect(t, v, 201)
		nota := c.do("POST", "/v1/fiscal/"+modelo+"/de-venda", map[string]any{"pedido_id": v.M()["id"]})
		expect(t, nota, 201)
		return nota.M()
	}
	impostos := func(n map[string]any) map[string]any {
		return n["itens"].([]any)[0].(map[string]any)["impostos"].(map[string]any)
	}
	conferir := func(n map[string]any, loja, nome, sit string) {
		t.Helper()
		if icms := impostos(n)["icms"].(map[string]any); n["loja_id"] != loja || n["natureza_nome"] != nome || icms["situacao"] != sit {
			t.Fatalf("esperava loja %s, natureza %s e situação %s: %v", loja, nome, sit, n)
		}
	}
	conferir(gerar(c, "nfe"), x.b.loja, "Padrão da empresa", "500")
	conferir(gerar(cFilial, "nfe"), filial, "Padrão da filial", "00")

	local["padroes_por_loja"] = []any{}
	expect(t, c.do("PUT", "/v1/fiscal/naturezas/"+id, local), 200)
	conferir(gerar(cFilial, "nfe"), filial, "Padrão da empresa", "00")

	local["padroes_por_loja"] = []map[string]string{{"loja_id": filial, "padrao": "venda"}}
	expect(t, c.do("PUT", "/v1/fiscal/naturezas/"+id, local), 200)
	// O tipo específico da empresa vence o tipo de contingência da loja.
	conferir(gerar(cFilial, "nfe"), filial, "Padrão da empresa", "00")

	cupom := natureza("Cupom da empresa")
	cupom["padrao"], cupom["atendimento"] = "cupom_fiscal", 1
	expect(t, c.do("POST", "/v1/fiscal/naturezas", cupom), 201)
	conferir(gerar(cFilial, "nfce"), filial, "Cupom da empresa", "00")

	atual := c.do("GET", "/v1/fiscal/naturezas/"+id, nil)
	expect(t, atual, 200)
	local["versao"] = atual.M()["atualizado_em"]
	substituta := natureza("Novo padrão de venda da filial")
	substituta["padroes_por_loja"] = local["padroes_por_loja"]
	expect(t, c.do("POST", "/v1/fiscal/naturezas", substituta), 201)
	expect(t, c.do("PUT", "/v1/fiscal/naturezas/"+id, local), 409)

	mistoSemGeralCST := []any{regra("102"), regra("10", "MG")}
	invalido := c.do("POST", "/v1/fiscal/tributacoes", map[string]any{"nome": "Grupo sem geral CST", "regras": mistoSemGeralCST})
	expect(t, invalido, 422)
	if !strings.Contains(string(invalido.Body), "Cadastre uma regra CST para qualquer estado") {
		t.Fatalf("esperava erro no grupo sem regra geral CST: %s", invalido.Body)
	}
	// Reproduz um grupo gravado antes da validação por regime.
	raw, err := json.Marshal(mistoSemGeralCST)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(context.Background(), "UPDATE fiscal_grupos SET regras = $2 WHERE id = $1", grupoID, raw); err != nil {
		t.Fatal(err)
	}
	imp := impostos(gerar(cFilial, "nfe"))
	if avisos := imp["avisos"].([]any); len(avisos) == 0 || !strings.Contains(avisos[0].(string), "não tem regra para a UF de destino") {
		t.Fatalf("esperava aviso para destino SP sem regra geral CST: %v", imp)
	}
	if icms := imp["icms"].(map[string]any); icms["situacao"] == "10" {
		t.Fatalf("aplicou a regra de MG ao destino SP: %v", icms)
	}
}

func TestIsolamentoNaturezaPadraoPorLoja(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Padrão Fiscal A")
	b, _ := h.empresa("Padrão Fiscal B")
	lojaA := lojaAtual(a)
	lojaB := lojaAtual(b)
	var lista struct{ Items []notas.NaturezaOperacao }
	a.do("GET", "/v1/fiscal/naturezas", nil).JSON(&lista)
	n := lista.Items[0]
	n.PadroesPorLoja = []notas.NaturezaPadraoLoja{{LojaID: uuid.MustParse(lojaB), Padrao: "venda"}}
	n.Lojas = []uuid.UUID{uuid.MustParse(lojaA), uuid.MustParse(lojaB)}
	r := a.do("PUT", "/v1/fiscal/naturezas/"+n.ID.String(), n.NaturezaOperacaoInput)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "Algum registro selecionado não existe") {
		t.Fatalf("a validação deveria recusar a loja da outra empresa: %s", r.Body)
	}

	ctx := context.Background()
	const inserir = `INSERT INTO fiscal_naturezas_padroes_loja (tenant_id, loja_id, natureza_id, padrao)
		SELECT tenant_id, id, $2, 'venda' FROM lojas WHERE id=$1`
	if _, err := h.db.Sys.Exec(ctx, inserir, lojaB, n.ID); err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("a FK composta deveria bloquear o vínculo entre empresas: %v", err)
	}
	if _, err := h.db.Sys.Exec(ctx, inserir, lojaA, n.ID); err != nil {
		t.Fatal(err)
	}
	var total int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM fiscal_naturezas_padroes_loja`).Scan(&total); err != nil || total != 0 {
		t.Fatalf("padrão visível sem tenant: %d, %v", total, err)
	}
}
