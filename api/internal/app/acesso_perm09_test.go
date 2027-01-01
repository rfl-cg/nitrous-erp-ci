package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// PERM-09 (docs/modulos/permissoes-v2.md §10, §30): limites de venda da pessoa. Em compat nada muda mesmo com tudo configurado; em ativo o
// orçamento avisa, a venda devolve TODOS os excessos de uma vez (por campo), a igualdade passa, e virar venda recheca.

// cenario9 liga o modo «ativo» de vendas para uma empresa já montada e devolve o usuário do vendedor.
type cenario9 struct {
	t          *testing.T
	h          *harness
	k          cenarioCampo
	tenant     uuid.UUID
	vendedor   *client
	vendedorID string // usuário
}

func montar9(t *testing.T, h *harness, nome string) cenario9 {
	t.Helper()
	x := cenario9{t: t, h: h, k: montarCampo(t, h, nome)}
	ctx := context.Background()
	if err := h.db.Sys.QueryRow(ctx, `SELECT id FROM tenants WHERE nome = $1`, nome).Scan(&x.tenant); err != nil {
		t.Fatal(err)
	}
	var grupo string
	g := x.k.dono.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Vende 9", "permissoes": []string{
		"vendas.orcamentos.ver", "vendas.orcamentos.criar", "vendas.vendas.criar", "vendas.vendas.ver", "vendas.vendas.editar", "vendas.orcamentos.editar", "itens.produtos.ver", "config.chaves_api"}})
	expect(t, g, 201)
	grupo = g.M()["id"].(string)
	dominio := "perm9-" + strings.ToLower(strings.ReplaceAll(nome, " ", "")) + ".nitrous.test"
	expect(t, x.k.dono.do("POST", "/v1/funcionarios", map[string]any{"nome": "Vera Nove", "email": "vera@" + dominio, "lojas": []string{x.k.loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": grupo, "senha": "vendedor-123"}}), 201)
	expect(t, x.k.dono.do("POST", "/v1/funcionarios", map[string]any{"nome": "Marta Nove", "email": "marta@" + dominio, "lojas": []string{x.k.loja},
		"codigo_gerente": "7070", "acesso": map[string]any{"permitir": false}}), 201)
	x.vendedor = login(t, h, "vera@"+dominio, "vendedor-123")
	if err := h.db.Sys.QueryRow(ctx, `SELECT id::text FROM users WHERE email = $1`, "vera@"+dominio).Scan(&x.vendedorID); err != nil {
		t.Fatal(err)
	}
	return x
}

func (x cenario9) modo(json string) {
	x.t.Helper()
	if _, err := x.h.db.Sys.Exec(context.Background(), `UPDATE acesso_config SET modo = $2::jsonb WHERE tenant_id = $1`, x.tenant, json); err != nil {
		x.t.Fatal(err)
	}
}

// limites grava os limites da pessoa (vendedor) pelo editor.
func (x cenario9) limites(linhas ...map[string]any) {
	x.t.Helper()
	expect(x.t, limites8(x.k.dono, "usuario", x.vendedorID, linhas...), 200)
}

func (x cenario9) conjunto(chave string, livres, aprov []string) map[string]any {
	return map[string]any{"chave": chave, "papel_regra": "valor", "permitidos": livres, "com_aprovacao": aprov}
}

// pedido monta um pedido de arroz (R$ 15,60 na tabela) com desconto percentual e, se informado, parcelas.
func (x cenario9) pedido(qtd, desc string, extra map[string]any) map[string]any {
	item := map[string]any{"item_id": x.k.x.arroz, "quantidade": qtd}
	if desc != "" {
		item["desconto"], item["desconto_tipo"] = desc, "percentual"
	}
	m := map[string]any{"cliente_id": x.k.x.cliente, "data": "2026-11-08", "condicao": "avista", "itens": []map[string]any{item}}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func camposDe(t *testing.T, r resp) map[string]string {
	t.Helper()
	var p struct {
		Errors []struct {
			Location string `json:"location"`
			Message  string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(r.Body, &p); err != nil {
		t.Fatalf("%s: %v", r.Body, err)
	}
	out := map[string]string{}
	for _, e := range p.Errors {
		out[strings.TrimPrefix(e.Location, "body.")] = e.Message
	}
	return out
}

func TestAcessoPERM09Limites(t *testing.T) {
	h := setup(t)
	x := montar9(t, h, "Perm09 Limites")
	c, vc := x.k.dono, x.vendedor
	x.limites(
		linha8("vendas.desconto_item_pct", "valor", "5", "20"),
		linha8("vendas.parcelas_max", "valor", "1", ""),
		linha8("vendas.valor_max_pedido", "valor", "31.20", ""),
		x.conjunto("vendas.formas_pagamento", []string{x.k.x.formaDinheiro}, []string{}),
	)

	// compat (padrão): tudo configurado, nada muda
	expect(t, vc.do("POST", "/v1/vendas", x.pedido("5", "30", nil)), 201)

	x.modo(`{"vendas":"ativo"}`)
	// igualdade passa: desconto de 5% e total de R$ 31,20 exatos
	expect(t, vc.do("POST", "/v1/vendas", x.pedido("2", "", nil)), 201)
	expect(t, vc.do("POST", "/v1/vendas", x.pedido("2", "5", nil)), 201)

	// todos os excessos num só 422, por linha e campo: item acima do desconto, parcelas demais e total acima do máximo
	ruim := x.pedido("10", "10", map[string]any{"condicao": "parcelado", "parcelas": []map[string]any{
		{"vencimento": "2026-12-08", "valor": "70.20", "forma_id": x.k.x.formaDinheiro}, {"vencimento": "2027-01-08", "valor": "70.20", "forma_id": x.k.x.formaDinheiro}}})
	r := vc.do("POST", "/v1/vendas", ruim)
	expect(t, r, 422)
	campos := camposDe(t, r)
	for _, k := range []string{"itens.0.desconto", "parcelas", "total"} {
		if campos[k] == "" {
			t.Fatalf("faltou o excesso em %s: %v", k, campos)
		}
	}
	// o código de gerente libera a faixa de aprovação e fica na trilha
	ruim["codigo_gerente"] = "7070"
	r = vc.do("POST", "/v1/vendas", ruim)
	expect(t, r, 201)
	if n := contar8(t, h, `SELECT count(*) FROM pedido_liberacoes WHERE pedido_id = $1 AND regra = 'limite'`, r.M()["id"]); n != 1 {
		t.Fatalf("liberação do limite sem registro: %d", n)
	}
	// acima do teto (20%) nem o código libera
	acima := x.pedido("1", "25", map[string]any{"codigo_gerente": "7070"})
	r = vc.do("POST", "/v1/vendas", acima)
	expect(t, r, 422)
	if m := camposDe(t, r)["itens.0.desconto"]; !strings.Contains(m, "A aprovação não autoriza este valor") {
		t.Fatalf("acima do teto: %q", m)
	}

	// orçamento só avisa; virar venda recheca e pede o código ou a aprovação do pedido
	o := vc.do("POST", "/v1/orcamentos", x.pedido("2", "10", nil))
	expect(t, o, 201)
	if a, _ := o.M()["aviso_aprovacao"].(string); !strings.Contains(a, "exigirá aprovação") {
		t.Fatalf("aviso do orçamento: %v", o.M()["aviso_aprovacao"])
	}
	id := o.M()["id"].(string)
	converter := func() resp {
		return vc.do("POST", "/v1/orcamentos/"+id+"/gerar-venda", map[string]any{"situacao_id": x.k.x.sitVen["Concretizada"]})
	}
	r = converter()
	expect(t, r, 422)
	if camposDe(t, r)["itens.0.desconto"] == "" || !strings.Contains(string(r.Body), "codigo-gerente-exigido") {
		t.Fatalf("conversão deveria pedir a liberação: %s", r.Body)
	}
	aprovador, _ := usuarioNoGrupo(t, h, c, "Aprovador 9", []string{"alcada.aprovar", "alcada.ver"})
	ap := solicitar(t, vc, "venda", id)
	expect(t, aprovador.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), 200)
	expect(t, converter(), 200)

	// a aprovação antiga não vale para um pedido que mudou depois dela
	o = vc.do("POST", "/v1/orcamentos", x.pedido("1", "10", nil))
	expect(t, o, 201)
	id = o.M()["id"].(string)
	ap = solicitar(t, vc, "venda", id)
	expect(t, aprovador.do("POST", "/v1/aprovacoes/"+ap+"/aprovar", map[string]any{}), 200)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pedidos SET updated_at = now() WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	expect(t, converter(), 422)

	// o app de campo e o MCP veem o mesmo aviso, e o vendedor vê os próprios limites
	regras := vc.do("GET", "/v1/campo/regras", nil)
	expect(t, regras, 200)
	if !strings.Contains(string(regras.Body), "Desconto por item") || !strings.Contains(string(regras.Body), "vendas.valor_max_pedido") {
		t.Fatalf("o vendedor deveria ver os limites dele: %s", regras.Body)
	}
	got, err := chamarMCP(h.sessaoMCP(t, vc, "mcp:read", "mcp:write"), "conferir_pedido_campo", x.pedido("2", "10", nil))
	if err != nil {
		t.Fatal(err)
	}
	if bruto, _ := json.Marshal(got); !strings.Contains(string(bruto), "exigirá aprovação") {
		t.Fatalf("o MCP deveria trazer o aviso: %s", bruto)
	}

	// sombra: só registra, não barra
	x.modo(`{"vendas":"sombra"}`)
	expect(t, vc.do("POST", "/v1/vendas", x.pedido("5", "30", nil)), 201)
}

// Os pisos de preço e o editar preço: cada um barra por linha, e a lista de tabelas vale só para quem mudou.
func TestAcessoPERM09Precos(t *testing.T) {
	h := setup(t)
	x := montar9(t, h, "Perm09 Precos")
	vc := x.vendedor
	x.modo(`{"vendas":"ativo"}`)
	x.limites(
		linha8("vendas.preco_minimo_tabela_pct", "valor", "10", "50"),
		linha8("vendas.editar_preco", "valor", "0", "1"),
	)
	preco := func(valor string) map[string]any {
		m := x.pedido("2", "", nil)
		m["itens"] = []map[string]any{{"item_id": x.k.x.arroz, "quantidade": "2", "valor_unit": valor}}
		return m
	}
	// o preço da tabela passa; editar o preço pede liberação, e abaixo de tabela menos 10% também
	expect(t, vc.do("POST", "/v1/vendas", preco("15.60")), 201)
	r := vc.do("POST", "/v1/vendas", preco("10.00"))
	expect(t, r, 422)
	m := camposDe(t, r)["itens.0.valor_unit"]
	if m == "" {
		t.Fatalf("esperava o excesso no preço: %s", r.Body)
	}
	expect(t, vc.do("POST", "/v1/vendas", preco("15.60")), 201)

	// o editor recusa dar um limite maior que o seu a quem não é o dono
	chefe, _ := usuarioNoGrupo(t, h, x.k.dono, "Chefe 9", []string{"config.grupos", "vendas.vendas.criar"})
	expect(t, limites8(x.k.dono, "usuario", idDoUsuario9(t, h, chefe), x.conjunto("vendas.formas_pagamento", []string{x.k.x.formaDinheiro}, []string{})), 200)
	var formas []map[string]any
	x.k.dono.do("GET", "/v1/formas-pagamento", nil).JSON(&formas)
	outra := ""
	for _, f := range formas {
		if f["id"] != x.k.x.formaDinheiro {
			outra = f["id"].(string)
			break
		}
	}
	if outra != "" {
		r = limites8(chefe, "usuario", x.vendedorID, x.conjunto("vendas.formas_pagamento", []string{outra}, []string{}))
		expect(t, r, 403)
	}
}

func idDoUsuario9(t *testing.T, h *harness, c *client) string {
	t.Helper()
	r := c.do("GET", "/v1/auth/me", nil)
	expect(t, r, 200)
	m := r.M()
	if u, ok := m["user_id"].(string); ok {
		return u
	}
	t.Fatalf("eu sem user_id: %s", r.Body)
	return ""
}
