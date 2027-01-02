package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestEmpresaDados(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Empresa CF03")
	b, _ := h.empresa("Empresa B")
	me := a.do("GET", "/v1/auth/me", nil).M()
	id := me["loja_atual"].(map[string]any)["id"].(string)
	path := "/v1/lojas/" + id + "/empresa"
	r := a.do("GET", path, nil)
	expect(t, r, 200)
	v := r.M()
	v["fantasia"] = "Empresa teste"
	v["cnpj"] = cnpjLoja
	v["razao_social"] = "Empresa teste LTDA"
	v["ie"] = "ISENTO"
	v["cep"] = "44001000"
	v["crt"] = 3
	v["regime_especial"] = 2
	for k, x := range map[string]string{"email": "empresa@nitrous.test", "telefone": "7532220000", "logradouro": "Rua de teste", "numero": "10", "bairro": "Centro", "cidade": "Feira de Santana", "uf": "BA"} {
		v[k] = x
	}
	v["inscricoes_st"] = []map[string]any{{"uf": "BA", "inscricao": "123456789"}}
	expect(t, a.do("PUT", path, v), 200)
	nfse := a.do("GET", "/v1/fiscal/nfse/config", nil)
	expect(t, nfse, 200)
	if nfse.M()["regime"] != "normal" || nfse.M()["regime_especial"] != float64(2) {
		t.Fatalf("NFS-e deve compartilhar o regime especial e manter o CRT inicial: %s", nfse.Body)
	}
	var semTenant int
	if err := h.db.App.QueryRow(context.Background(), `SELECT count(*) FROM loja_inscricoes_st`).Scan(&semTenant); err != nil || semTenant != 0 {
		t.Fatalf("RLS de inscrições ST: %d, %v", semTenant, err)
	}
	var tenantB string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM tenants WHERE nome='Empresa B'`).Scan(&tenantB); err != nil {
		t.Fatal(err)
	}
	_, errFK := h.db.Sys.Exec(context.Background(), `INSERT INTO loja_inscricoes_st(tenant_id,loja_id,uf,inscricao) VALUES($1,$2,'SP','123456789')`, tenantB, id)
	if errFK == nil || !strings.Contains(errFK.Error(), "tenant_fk") {
		t.Fatalf("FK composta ST deve recusar outra empresa: %v", errFK)
	}
	fiscal := a.do("GET", "/v1/fiscal/config", nil)
	expect(t, fiscal, 200)
	if fiscal.M()["fantasia"] != "Empresa teste" || fiscal.M()["cnpj"] != cnpjLoja {
		t.Fatal("Fiscal não viu os dados da empresa")
	}
	fv := fiscal.M()
	for _, k := range []string{"loja_id", "loja_nome", "numeracao", "pendencias", "certificado", "csc_definido", "csc_definido_homologacao", "csc_definido_producao", "qr_versao_travada", "avisos_virada"} {
		delete(fv, k)
	}
	fv["fantasia"] = "Alterado no Fiscal"
	expect(t, a.do("PUT", "/v1/fiscal/config", fv), 200)
	r = a.do("GET", path, nil)
	expect(t, r, 200)
	if r.M()["fantasia"] != "Alterado no Fiscal" {
		t.Fatal("Empresa não viu os dados fiscais")
	}
	for _, k := range []string{"cnpj", "cep", "ie", "cnae"} {
		old := v[k]
		v[k] = "inválido"
		if k == "cnae" { // como no Fiscal, só os números contam: letras somem e o que sobra precisa ter 7
			v[k] = "123"
		}
		expect(t, a.do("PUT", path, v), 422)
		v[k] = old
	}
	for _, st := range []any{[]map[string]any{{"uf": "XX", "inscricao": "123"}}, []map[string]any{{"uf": "BA", "inscricao": "abc"}}, []map[string]any{{"uf": "BA", "inscricao": "123"}, {"uf": "BA", "inscricao": "456"}}} {
		v["inscricoes_st"] = st
		expect(t, a.do("PUT", path, v), 422)
	}
	if b.do("GET", path, nil).Status == 200 {
		t.Fatal("outra empresa acessou a loja")
	}
	grupo := a.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Sem empresa", "permissoes": []string{"vendas.vendas.ver"}})
	expect(t, grupo, 201)
	expect(t, a.do("POST", "/v1/funcionarios", map[string]any{"nome": "Restrito", "email": "cf03.restrito@nitrous.test", "lojas": []string{id}, "acesso": map[string]any{"permitir": true, "grupo_id": grupo.M()["id"], "senha": "senha-forte-123"}}), 201)
	u := login(t, h, "cf03.restrito@nitrous.test", "senha-forte-123")
	expect(t, u.do("GET", path, nil), 403)
	v["inscricoes_st"] = []any{}
	expect(t, u.do("PUT", path, v), 403)
	sess := h.sessaoMCP(t, a)
	res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: "obter_dados_empresa", Arguments: map[string]any{"loja_id": id}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), "Alterado no Fiscal") {
		t.Fatalf("MCP: %v %v", res, err)
	}
	v["tipo_pessoa"] = "PF"
	v["cnpj"] = "52998224725"
	// A loja tem configuração fiscal: a NF-e emite com CNPJ, então pessoa física é recusada.
	if r := a.do("PUT", path, v); r.Status != 422 || !strings.Contains(string(r.Body), "CNPJ") {
		t.Fatalf("PF com configuração fiscal: %d %s", r.Status, r.Body)
	}
	v["cnpj"] = "52998224724"
	expect(t, a.do("PUT", path, v), 422)
}
