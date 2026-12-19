package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// FRT-02: frete próprio por regra, como mais um cotador da venda. Nenhum provedor externo conectado: só as regras da empresa.

func cotarPropria(t *testing.T, c *client, corpo map[string]any) (resp, cotFrete) {
	t.Helper()
	corpo["pacote"] = map[string]any{"peso_kg": corpo["peso"], "largura_cm": "10", "altura_cm": "10", "comprimento_cm": "10"}
	delete(corpo, "peso")
	r := c.do("POST", "/v1/vendas/frete/cotar", corpo)
	var out cotFrete
	if r.Status == 200 {
		r.JSON(&out)
	}
	return r, out
}

func regraFrete(t *testing.T, c *client, corpo map[string]any) string {
	t.Helper()
	r := c.do("POST", "/v1/frete-regras", corpo)
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func TestFretePropriaRegras(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Frete Próprio")
	prepararFrete(t, h, c, email) // CEP da loja de origem

	// sem nenhuma regra e sem provedor conectado: o convite é o de sempre (regra 11)
	r, _ := cotarPropria(t, c, map[string]any{"cep_destino": "44001-000", "peso": "1"})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "/problemas/frete-conexao") {
		t.Fatalf("sem regra o fluxo é o de hoje: %s", r.Body)
	}

	// validação
	expect(t, c.do("POST", "/v1/frete-regras", map[string]any{"nome": "x", "tipo": "cep", "cep_de": "44999-999", "cep_ate": "44000-000", "valor": "5"}), 422)
	expect(t, c.do("POST", "/v1/frete-regras", map[string]any{"nome": "x", "tipo": "cidade", "cidade_ibge": "1234567", "valor": "5"}), 422)
	expect(t, c.do("POST", "/v1/frete-regras", map[string]any{"nome": "x", "tipo": "bairro", "cidade_ibge": "2910800", "valor": "5"}), 422)
	expect(t, c.do("POST", "/v1/frete-regras", map[string]any{"nome": "x", "tipo": "cidade", "cidade_ibge": "2910800", "valor": "-1"}), 422)
	expect(t, c.do("POST", "/v1/frete-regras", map[string]any{"nome": "x", "tipo": "cidade", "cidade_ibge": "2910800", "valor": "5", "peso_ate": "0"}), 422)
	expect(t, c.do("POST", "/v1/frete-regras", map[string]any{"nome": "x", "tipo": "cidade", "cidade_ibge": "2910800", "valor": "5", "loja_id": "00000000-0000-4000-8000-000000000001"}), 422)

	faixa := regraFrete(t, c, map[string]any{"nome": "Centro da cidade", "tipo": "cep", "cep_de": "44000-000", "cep_ate": "44999-999", "valor": "12,50", "prazo_dias": 2})
	cidade := regraFrete(t, c, map[string]any{"nome": "Cidade toda", "tipo": "cidade", "cidade_ibge": "2910800", "valor": "20", "prazo_dias": 3})
	regraFrete(t, c, map[string]any{"nome": "Bairro Centro", "tipo": "bairro", "cidade_ibge": "2910800", "bairro": "Centro", "valor": "8", "prazo_dias": 1})

	// faixa de CEP certa
	r, out := cotarPropria(t, c, map[string]any{"cep_destino": "44001-000", "peso": "1"})
	expect(t, r, 200)
	if out.Provedor != "propria" || len(out.Opcoes) != 1 || out.Opcoes[0].Servico != "Centro da cidade" || out.Opcoes[0].Valor != "12.50" || out.Opcoes[0].ProvedorNome != "Entrega própria" || !out.Opcoes[0].Disponivel || out.Opcoes[0].Prazo != "2 dias úteis" {
		t.Fatalf("faixa de CEP: %s", r.Body)
	}
	// o bairro vence a faixa e a cidade
	r, out = cotarPropria(t, c, map[string]any{"cep_destino": "44001-000", "peso": "1", "cidade_ibge": "2910800", "bairro": "centro"})
	expect(t, r, 200)
	if len(out.Opcoes) != 1 || out.Opcoes[0].Servico != "Bairro Centro" || out.Opcoes[0].Valor != "8.00" || out.Opcoes[0].Prazo != "1 dia útil" {
		t.Fatalf("bairro: %s", r.Body)
	}
	// CEP fora da faixa, mesma cidade: a regra da cidade
	r, out = cotarPropria(t, c, map[string]any{"cep_destino": "45000-000", "peso": "1", "cidade_ibge": "2910800"})
	expect(t, r, 200)
	if len(out.Opcoes) != 1 || out.Opcoes[0].Servico != "Cidade toda" || out.Opcoes[0].Valor != "20.00" {
		t.Fatalf("cidade: %s", r.Body)
	}
	// fora de toda regra: sem preço inventado; sem nenhum outro provedor que responda, o convite é o de sempre (409)
	r, _ = cotarPropria(t, c, map[string]any{"cep_destino": "20040-020", "peso": "1", "cidade_ibge": "3304557"})
	expect(t, r, 409)

	// faixas de peso e frete grátis acima de X
	regraFrete(t, c, map[string]any{"nome": "Rio leve", "tipo": "cidade", "cidade_ibge": "3304557", "valor": "30", "peso_ate": "5", "gratis_acima": "200"})
	regraFrete(t, c, map[string]any{"nome": "Rio pesado", "tipo": "cidade", "cidade_ibge": "3304557", "valor": "55", "peso_ate": "30"})
	for _, caso := range []struct {
		peso, pedido, servico, valor string
	}{{"3", "", "Rio leve", "30.00"}, {"3", "199,99", "Rio leve", "30.00"}, {"3", "200", "Rio leve", "0.00"}, {"3", "200,00", "Rio leve", "0.00"}, {"3", "199,99", "Rio leve", "30.00"}, {"10", "500", "Rio pesado", "55.00"}} {
		corpo := map[string]any{"cep_destino": "20040-020", "peso": caso.peso, "cidade_ibge": "3304557"}
		if caso.pedido != "" {
			corpo["valor_pedido"] = caso.pedido
		}
		r, out = cotarPropria(t, c, corpo)
		expect(t, r, 200)
		if len(out.Opcoes) != 1 || out.Opcoes[0].Servico != caso.servico || out.Opcoes[0].Valor != caso.valor {
			t.Fatalf("peso %s pedido %s: %s", caso.peso, caso.pedido, r.Body)
		}
	}
	r, _ = cotarPropria(t, c, map[string]any{"cep_destino": "20040-020", "peso": "40", "cidade_ibge": "3304557"})
	expect(t, r, 409) // peso acima de toda faixa: nenhuma opção, nada inventado

	// regra inativa é ignorada; editar com versão desatualizada é recusado
	var lista []map[string]any
	c.do("GET", "/v1/frete-regras", nil).JSON(&lista)
	var atual map[string]any
	for _, x := range lista {
		if x["id"] == faixa {
			atual = x
		}
	}
	if len(lista) != 5 || atual == nil { // as 5 regras criadas acima
		t.Fatalf("lista de regras: %v", lista)
	}
	edit := map[string]any{"nome": "Centro da cidade", "tipo": "cep", "cep_de": "44000000", "cep_ate": "44999999", "valor": "12.50", "ativo": false, "versao": atual["atualizado_em"]}
	expect(t, c.do("PUT", "/v1/frete-regras/"+faixa, edit), 200)
	expect(t, c.do("PUT", "/v1/frete-regras/"+faixa, edit), 409) // a versão mudou
	r, _ = cotarPropria(t, c, map[string]any{"cep_destino": "44001-000", "peso": "1"})
	expect(t, r, 409) // a faixa inativa não é usada; a cidade e o bairro não foram informados
	expect(t, c.do("DELETE", "/v1/frete-regras/"+cidade, nil), 204)
	expect(t, c.do("DELETE", "/v1/frete-regras/"+cidade, nil), 404)
}

func TestFretePropriaSoInativasVoltaAoFluxoDeHoje(t *testing.T) {
	h := setup(t)
	c, email := h.empresa("Frete Próprio Inativa")
	prepararFrete(t, h, c, email)
	id := regraFrete(t, c, map[string]any{"nome": "Única", "tipo": "cidade", "cidade_ibge": "2910800", "valor": "9", "ativo": false})
	r, _ := cotarPropria(t, c, map[string]any{"cep_destino": "44001-000", "peso": "1", "cidade_ibge": "2910800"})
	expect(t, r, 409)
	expect(t, c.do("DELETE", "/v1/frete-regras/"+id, nil), 204)
}

func TestFretePropriaMCPEIsolamento(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a, emailA := h.empresa("Frete Próprio A")
	b, emailB := h.empresa("Frete Próprio B")
	prepararFrete(t, h, a, emailA)
	tenantA, tenantB := tenantDe(t, h, emailA), tenantDe(t, h, emailB)
	idA := regraFrete(t, a, map[string]any{"nome": "Só da A", "tipo": "cidade", "cidade_ibge": "2910800", "valor": "7"})

	// MCP: lista as regras e a cotação traz «Entrega própria» (o mesmo service da tela)
	s := h.sessaoMCP(t, a)
	res, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "listar_regras_frete", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("listar_regras_frete: %v %+v", err, res)
	}
	if j, _ := json.Marshal(res); !strings.Contains(string(j), "Só da A") {
		t.Fatalf("o MCP deveria listar a regra: %s", j)
	}
	res, err = s.CallTool(ctx, &mcp.CallToolParams{Name: "cotar_frete", Arguments: map[string]any{"cep_destino": "44001-000", "cidade_ibge": "2910800", "pacote": map[string]any{"peso_kg": "2", "largura_cm": "10", "altura_cm": "10", "comprimento_cm": "10"}}})
	if err != nil || res.IsError {
		t.Fatalf("cotar_frete: %v %+v", err, res)
	}
	if j, _ := json.Marshal(res); !strings.Contains(string(j), "Entrega própria") || !strings.Contains(string(j), "7.00") {
		t.Fatalf("o MCP deveria cotar a entrega própria: %s", j)
	}
	// as ferramentas de escrita existem (a aprovação humana é do catálogo, conferido por TestEscritasCatalogadas)
	lt, err := s.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	achou := map[string]bool{}
	for _, tl := range lt.Tools {
		achou[tl.Name] = true
	}
	for _, n := range []string{"listar_regras_frete", "salvar_regra_frete", "excluir_regra_frete"} {
		if !achou[n] {
			t.Fatalf("falta a ferramenta %s", n)
		}
	}

	// a empresa B não vê, não edita, não apaga e não cota com a regra da A
	var lb []map[string]any
	b.do("GET", "/v1/frete-regras", nil).JSON(&lb)
	if len(lb) != 0 {
		t.Fatal("B viu regras da A")
	}
	corpo := map[string]any{"nome": "Invasão", "tipo": "cidade", "cidade_ibge": "2910800", "valor": "1"}
	expect(t, b.do("PUT", "/v1/frete-regras/"+idA, corpo), 404)
	expect(t, b.do("DELETE", "/v1/frete-regras/"+idA, nil), 404)
	prepararFrete(t, h, b, emailB)
	r, _ := cotarPropria(t, b, map[string]any{"cep_destino": "44001-000", "peso": "1", "cidade_ibge": "2910800"})
	expect(t, r, 409)
	// loja da A numa regra da B é recusada
	var lojasA []map[string]any
	a.do("GET", "/v1/lojas", nil).JSON(&lojasA)
	corpo["loja_id"] = lojasA[0]["id"]
	expect(t, b.do("POST", "/v1/frete-regras", corpo), 422)

	// no banco: RLS e FK composta
	txEmpresa(t, h, tenantB, false, func(ctx context.Context, tx pgx.Tx) error {
		var outras int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM frete_regras WHERE tenant_id <> app_tenant()`).Scan(&outras); err != nil {
			return err
		}
		if outras != 0 {
			t.Fatalf("a empresa B enxerga %d regra(s) da A", outras)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO frete_regras (id, tenant_id, nome, tipo, cidade_ibge, valor) VALUES (gen_random_uuid(), $1, 'x', 'cidade', '2910800', 1)`, tenantA); err == nil {
			t.Fatal("B gravou regra em nome da A")
		}
		return nil
	})
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO frete_regras (id, tenant_id, loja_id, nome, tipo, cidade_ibge, valor) VALUES (gen_random_uuid(), $1, $2, 'x', 'cidade', '2910800', 1)`, tenantB, lojasA[0]["id"]); err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar a loja da A na regra da B: %v", err)
	}
}
