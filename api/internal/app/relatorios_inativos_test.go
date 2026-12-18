package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/relatorios"
)

func TestClientesInativosRelatorioPainelMCP(t *testing.T) {
	h := setup(t)
	x := novoCenarioLojas(t, h, "Clientes inativos")
	v := montarVendas(t, x.admin)
	ctx := context.Background()
	clientes := []struct {
		id   string
		dias []int
	}{{v.cliente, []int{100, 80}}}
	for _, caso := range []struct {
		nome string
		dias []int
	}{
		{"Cliente ativo", []int{100, 80, 10}},
		{"Cliente antigo", []int{1120, 1100}},
		{"Cliente com uma compra", []int{80}},
	} {
		r := x.admin.do("POST", "/v1/clientes", map[string]any{"nome": caso.nome, "tipo_pessoa": "PF"})
		expect(t, r, 201)
		clientes = append(clientes, struct {
			id   string
			dias []int
		}{r.M()["id"].(string), caso.dias})
	}
	numero := 910
	for _, comprador := range clientes {
		for _, dias := range comprador.dias {
			_, err := h.db.Sys.Exec(ctx, `
				INSERT INTO pedidos(id,tenant_id,loja_id,cliente_id,etapa,numero_venda,situacao_venda_id,data_venda,total,total_produtos,token)
				SELECT gen_random_uuid(),tenant_id,id,$2,'venda',$3,$4,$5::date-$6::int,100,100,gen_random_uuid()::text
				FROM lojas WHERE id=$1`, x.lojaA, comprador.id, numero, v.sitVen["Concretizada"], br.Hoje(), dias)
			if err != nil {
				t.Fatal(err)
			}
			numero++
		}
	}
	const path = "/v1/relatorios/clientes-inativos"
	var out relatorios.RelatorioResultado
	r := x.admin.do("GET", path, nil)
	expect(t, r, 200)
	r.JSON(&out)
	if out.Total != 1 || out.Inativos == nil || out.Inativos.Base != 2 || out.Inativos.Perdido != "400.00" ||
		out.Inativos.Taxa != "50.00" || out.Inativos.Dias != 60 || out.Inativos.Minimo != 2 ||
		len(out.AcoesInativos) != 1 || out.AcoesInativos[0].ClienteID != v.cliente {
		t.Fatalf("inatividade: %+v, resumo %+v", out, out.Inativos)
	}
	for _, q := range []string{"?dias_inativo=90", "?minimo_compras=3", "?loja_id=" + x.lojaB} {
		if total := gerarRel(t, x.admin, path+q).Total; total != 0 {
			t.Errorf("%s: %d inativos", q, total)
		}
	}
	var longo relatorios.RelatorioResultado
	r = x.admin.do("GET", path+"?dias_inativo=1000", nil)
	expect(t, r, 200)
	r.JSON(&longo)
	if longo.Total != 0 || longo.Inativos == nil || longo.Inativos.Taxa != "100.00" || longo.Inativos.Perdido != "0.00" {
		t.Fatalf("o horizonte limita lista e valor, mas não a taxa: %+v, resumo %+v", longo, longo.Inativos)
	}

	expect(t, x.admin.do("GET", path+"?minimo_compras=0", nil), 422)
	soA := usuarioComLojas(t, h, x.admin, "Inativos loja A", relatorios.PermsInativos, []string{x.lojaA})
	expect(t, soA.do("GET", path+"?loja_id="+x.lojaB, nil), 403)
	csv := x.admin.do("GET", path+"/exportar?formato=csv&colunas=cliente,telefone,cidade", nil)
	expect(t, csv, 200)
	if !strings.Contains(string(csv.Body), "Telefone") || !strings.Contains(string(csv.Body), "Cidade") {
		t.Fatalf("colunas da lista de visitas: %s", csv.Body)
	}
	outra, _ := h.empresa("Outra empresa de clientes inativos")
	if total := gerarRel(t, outra, path).Total; total != 0 {
		t.Fatalf("cliente de outra empresa: %d", total)
	}

	painel := painelDados(t, x.admin, map[string]any{"widgets": []any{widget("inativos", "kpi_inativos")}})
	if p := painel["inativos"]; valorDe(t, p, "valor") != "1" || p.Dados["inativos"].(map[string]any)["taxa"] != out.Inativos.Taxa {
		t.Fatalf("widget difere do relatório: %+v", p)
	}
	s := h.sessaoMCPNome(t, x.admin, "Clientes inativos", "mcp:read")
	m, err := s.CallTool(ctx, &mcp.CallToolParams{Name: "gerar_relatorio", Arguments: map[string]any{"id": "clientes-inativos"}})
	if err != nil {
		t.Fatal(err)
	}
	var rel relatorios.RelatorioResultado
	if m.IsError || json.Unmarshal([]byte(textoMCP(m)), &rel) != nil || rel.Inativos == nil || *rel.Inativos != *out.Inativos {
		t.Fatalf("MCP difere do relatório HTTP: %s", textoMCP(m))
	}
}
