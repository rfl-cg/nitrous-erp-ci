package app_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// PERM-30 (§23.1): a chave de API tem IPs próprios; o agente lê os limites de quem o conectou e o texto das escritas lembra o limite.
func TestAcessoPERM30ChaveComIPsProprios(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Perm30 IPs")
	expect(t, c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Lixo", "escopos": []string{"mcp:read"}, "ips": []string{"não é ip"}}), 422)

	r := c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Fora", "escopos": []string{"mcp:read"}, "ips": []string{"10.9.9.9"}})
	expect(t, r, 201)
	if _, err := mcpSession(t, h, r.M()["chave"].(string)); err == nil { // mcp-sessao:ok chave presa a outro IP: a conexão tem de ser recusada, o helper do harness exige chave que entra
		t.Fatal("a chave restrita a outro IP deveria ser recusada")
	}
	r = c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Dentro", "escopos": []string{"mcp:read"}, "ips": []string{"127.0.0.1", "::1"}})
	expect(t, r, 201)
	s, err := mcpSession(t, h, r.M()["chave"].(string)) // mcp-sessao:ok chave criada com lista de IPs própria, que o helper do harness não aceita
	if err != nil {
		t.Fatalf("a chave com o IP da origem deveria entrar: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	r = c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Livre", "escopos": []string{"mcp:read"}})
	expect(t, r, 201)
	if l, _ := r.M()["ips"].([]any); len(l) != 0 {
		t.Fatalf("sem lista, qualquer IP: %v", r.M()["ips"])
	}
	var chaves []map[string]any
	c.do("GET", "/v1/chaves-api", nil).JSON(&chaves)
	com := 0
	for _, k := range chaves {
		if l, _ := k["ips"].([]any); len(l) > 0 {
			com++
		}
	}
	if com != 2 {
		t.Fatalf("a listagem deveria trazer os IPs de duas chaves: %v", chaves)
	}

	got, err := chamarMCP(s, "meus_limites", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if m, _ := got.(map[string]any); m["linhas"] == nil {
		t.Fatalf("meus_limites sem linhas: %v", got)
	}
}

func TestAcessoPERM30PedidoAprovadoPorOutraPessoaGrava(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Perm30 Aprova")
	aprov, _ := usuarioNoGrupo(t, h, c, "Aprovador30", perfilAprovador)
	regrasMCP(t, c, true, map[string]string{"cadastros": "pedir"})
	ag, _ := novoAgente(t, h, c, "Agente30")
	id := pendenteDe(t, ag.chama("criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente Perm30"}))
	aprovarPedidoMCP(t, aprov, id)
	if totalClientes(t, c, "Perm30") != 1 {
		t.Fatal("o pedido aprovado deveria gravar o cliente")
	}
}

func contarPedidos30(t *testing.T, h *harness) int {
	t.Helper()
	return contar8(t, h, `SELECT count(*) FROM pedidos`)
}

// PERM-30 (§23.2, P6): o pedido do agente do vendedor, aprovado pelo gerente, é re-executado com as permissões do gerente mas o limite de
// desconto é o do vendedor; quem pediu não aprova; criador revogado perde a chave; o aprovador que perdeu a permissão não grava nada.
func TestAcessoPERM30ReexecucaoContraOLimiteDoVendedor(t *testing.T) {
	h := setup(t)
	k := montarCampo(t, h, "Perm30 Replay")
	c := k.dono
	ctx := context.Background()
	vend := grupoGanha(t, c, "Vendedor", "config.chaves_api")
	_ = vend
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Vera Perm30", "email": "vera@perm30.nitrous.test", "lojas": []string{k.loja},
		"desconto_max_pct": "5", "acesso": map[string]any{"permitir": true, "grupo_id": grupoID(t, c, "Vendedor"), "senha": "vendedor-123"}}), 201)
	vc := login(t, h, "vera@perm30.nitrous.test", "vendedor-123")
	ger, _ := usuarioNoGrupo(t, h, c, "Gerente30", append(slices.Clone(perfilAprovador), "vendas.orcamentos.criar", "vendas.orcamentos.ver"))
	var me map[string]any
	ger.do("GET", "/v1/auth/me", nil).JSON(&me)
	if _, err := h.db.Sys.Exec(ctx, `UPDATE funcionarios SET desconto_max_pct = 100 WHERE user_id = $1`, me["user_id"]); err != nil {
		t.Fatal(err)
	}
	regrasMCP(t, c, false, map[string]string{"vendas_compras": "pedir"})
	ag, chaveID := novoAgente(t, h, vc, "Agente Vera 30", "mcp:read", "mcp:write")
	corpo := func(desc string) map[string]any {
		return map[string]any{"cliente_id": k.x.cliente, "data": "2026-11-08", "condicao": "avista",
			"itens": []map[string]any{{"item_id": k.x.arroz, "quantidade": "2", "desconto": desc, "desconto_tipo": "percentual"}}}
	}
	// dentro do limite do vendedor (4% ≤ 5%): o gerente aprova e grava; o vendedor não aprova o próprio pedido
	antes := contarPedidos30(t, h)
	id := pendenteDe(t, ag.chama("criar_orcamento", corpo("4")))
	if r := vc.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{}); r.Status < 400 {
		t.Fatalf("quem pediu não aprova: %d %s", r.Status, r.Body)
	}
	aprovarPedidoMCP(t, ger, id)
	if contarPedidos30(t, h) != antes+1 {
		t.Fatal("o pedido de 4% aprovado deveria gravar o orçamento")
	}
	// o gerente (100%) faria 10% direto, mas a re-execução vale o limite da Vera (5%): falha com o motivo e nada é gravado
	expect(t, ger.do("POST", "/v1/orcamentos", corpo("10")), 201)
	antes = contarPedidos30(t, h)
	id = pendenteDe(t, ag.chama("criar_orcamento", corpo("10")))
	r := ger.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{})
	expect(t, r, 200)
	if r.M()["estado"] != "falhou" || !strings.Contains(r.M()["erro_execucao"].(string), "acima do seu limite") {
		t.Fatalf("a re-execução deveria falhar pelo limite do vendedor: %s", r.Body)
	}
	if contarPedidos30(t, h) != antes {
		t.Fatal("o pedido recusado pelo limite não grava nada")
	}

	// o aprovador perde a permissão antes de aprovar: 403 e nada é gravado
	id = pendenteDe(t, ag.chama("criar_orcamento", corpo("3")))
	var grupos []map[string]any
	c.do("GET", "/v1/grupos-acesso", nil).JSON(&grupos)
	for _, g := range grupos {
		if g["nome"] == "Gerente30" {
			var ps []string
			for _, p := range g["permissoes"].([]any) {
				if p != "vendas.orcamentos.criar" {
					ps = append(ps, p.(string))
				}
			}
			expect(t, c.do("PUT", "/v1/grupos-acesso/"+g["id"].(string), map[string]any{"nome": "Gerente30", "permissoes": ps, "versao": g["versao"]}), 200)
		}
	}
	antes = contarPedidos30(t, h)
	expect(t, ger.do("POST", "/v1/aprovacoes-mcp/"+id+"/aprovar", map[string]any{}), 403)
	if contarPedidos30(t, h) != antes {
		t.Fatal("o aprovador sem a permissão não grava")
	}

	// criador desativado: a chave perde junto, na hora
	if _, err := h.db.Sys.Exec(ctx, `UPDATE users SET ativo = false WHERE id = (SELECT created_by FROM api_keys WHERE id = $1)`, chaveID); err != nil {
		t.Fatal(err)
	}
	if res, err := ag.s.CallTool(ctx, &mcp.CallToolParams{Name: "meus_limites", Arguments: map[string]any{}}); err == nil && !res.IsError {
		t.Fatalf("a chave de criador desativado deveria cair: %s", textoMCP(res))
	}
}

// meus_limites traz quanto do teto do mês já foi usado (campo «usado»), só dos limites acumulados; compat não muda os demais.
func TestAcessoPERM30MeusLimitesTrazOUsado(t *testing.T) {
	x := novoP22(t, "Perm30 Usado")
	vend, vid := x.pessoa(t, "Vend30", []string{"config.chaves_api"})
	x.modo(t, `{"vendas":"ativo"}`)
	if _, err := x.h.db.Sys.Exec(context.Background(), `INSERT INTO limite_consumos(tenant_id,usuario_id,chave,periodo,consumido)
		VALUES($1,$2,'vendas.desconto_mensal_valor',date_trunc('month',(now() AT TIME ZONE 'America/Sao_Paulo'))::date,123.45)`, x.tenant, vid); err != nil {
		t.Fatal(err)
	}
	var e struct {
		Linhas []map[string]any `json:"linhas"`
	}
	expect(t, vend.do("GET", "/v1/eu/limites", nil), 200)
	got, err := chamarMCP(x.h.sessaoMCP(t, vend), "meus_limites", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(got)
	_ = json.Unmarshal(b, &e)
	achou := false
	for _, l := range e.Linhas {
		if l["chave"] == "vendas.desconto_mensal_valor" {
			achou = true
			if u, _ := l["usado"].(string); u != "123.45" {
				t.Fatalf("usado do mês: %v", l["usado"])
			}
		} else if l["usado"] != nil && l["chave"] == "vendas.desconto_pedido_pct" {
			t.Fatalf("limite sem acúmulo não leva usado: %v", l)
		}
	}
	if !achou {
		t.Fatalf("faltou a linha do teto mensal: %s", b)
	}
}
