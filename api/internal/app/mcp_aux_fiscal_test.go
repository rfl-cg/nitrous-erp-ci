package app_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MCP-06: tributações, naturezas de operação e configuração da NFS-e pelo MCP, no mesmo service das rotas HTTP.

func regrasTributacaoMCP(aliquota string) []map[string]any {
	return []map[string]any{{
		"ufs": []string{}, "icms": map[string]any{"situacao": "00", "origem": 0, "aliquota": aliquota},
		"ipi": map[string]any{"situacao": ""}, "pis": map[string]any{"situacao": "01", "aliquota": "0.65"},
		"cofins": map[string]any{"situacao": "01", "aliquota": "3"},
		"ibscbs": map[string]any{"situacao": "000", "classificacao": "000001", "cbs": map[string]any{"aliquota": "0.9"},
			"ibs_estadual": map[string]any{"aliquota": "0.1"}, "ibs_municipal": map[string]any{}},
	}}
}

func itensPagina(t *testing.T, ag *agenteMCP, ferramenta string, args map[string]any) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, i := range mapaMCP(t, ag, ferramenta, args)["items"].([]any) {
		out = append(out, i.(map[string]any))
	}
	return out
}

func TestMCPAuxFiscalTributacoesENaturezas(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Fiscal A")
	x := montarFiscal(t, c)
	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente fiscal")

	// leitura sem aprovação: as naturezas e os grupos de fábrica aparecem
	if len(itensPagina(t, ag, "listar_tributacoes", map[string]any{})) == 0 || len(itensPagina(t, ag, "listar_naturezas", map[string]any{})) == 0 {
		t.Fatal("deveria listar os grupos e as naturezas de fábrica")
	}

	// grupo de tributação: cria (pede aprovação), edita com a versão, a versão velha é recusada, a rota HTTP vê
	g := aprovadaOK(t, c, ag, "salvar_tributacao", map[string]any{"grupo": map[string]any{"nome": "Grupo MCP", "regras": regrasTributacaoMCP("18")}})
	gid := g["id"].(string)
	g2 := aprovadaOK(t, c, ag, "salvar_tributacao", map[string]any{"id": gid, "grupo": map[string]any{"nome": "Grupo MCP 2", "regras": regrasTributacaoMCP("12"), "versao": g["atualizado_em"]}})
	if g2["nome"] != "Grupo MCP 2" {
		t.Fatalf("edição do grupo: %v", g2)
	}
	if _, e := aprovada(t, c, ag, "salvar_tributacao", map[string]any{"id": gid, "grupo": map[string]any{"nome": "Velho", "regras": regrasTributacaoMCP("18"), "versao": g["atualizado_em"]}}); e == "" || !strings.Contains(e, "mudou") {
		t.Fatalf("a versão velha deveria ser recusada: %q", e)
	}
	if v := mapaMCP(t, ag, "ver_tributacao", map[string]any{"id": gid}); v["nome"] != "Grupo MCP 2" {
		t.Fatalf("ver_tributacao: %v", v)
	}
	if r := c.do("GET", "/v1/fiscal/tributacoes/"+gid, nil); r.M()["nome"] != "Grupo MCP 2" {
		t.Fatalf("a rota HTTP deveria ver o que o MCP gravou: %s", r.Body)
	}
	if !listaTemID(itensPagina(t, ag, "listar_tributacoes", map[string]any{"busca": "Grupo MCP"}), gid) {
		t.Fatal("o grupo não apareceu na lista do MCP")
	}

	// natureza: cria apontando o grupo, edita com a versão, a velha é recusada, o HTTP vê
	nat := aprovadaOK(t, c, ag, "salvar_natureza", map[string]any{"natureza": map[string]any{"nome": "Remessa MCP", "tipo": "saida", "finalidade": 1, "consumidor_final": false,
		"atendimento": 0, "grupo_id": gid, "cfop_interno": "5915", "cfop_interestadual": "6915", "lojas": []string{x.b.loja}}})
	nid := nat["id"].(string)
	n2 := aprovadaOK(t, c, ag, "salvar_natureza", map[string]any{"id": nid, "natureza": map[string]any{"nome": "Remessa MCP 2", "tipo": "saida", "finalidade": 1, "consumidor_final": false,
		"atendimento": 0, "grupo_id": gid, "cfop_interno": "5916", "cfop_interestadual": "6916", "lojas": []string{x.b.loja}, "versao": nat["atualizado_em"]}})
	if n2["nome"] != "Remessa MCP 2" || n2["cfop_interno"] != "5916" {
		t.Fatalf("edição da natureza: %v", n2)
	}
	if _, e := aprovada(t, c, ag, "salvar_natureza", map[string]any{"id": nid, "natureza": map[string]any{"nome": "Velha", "tipo": "saida", "finalidade": 1, "consumidor_final": false,
		"atendimento": 0, "grupo_id": gid, "cfop_interno": "5915", "cfop_interestadual": "6915", "lojas": []string{x.b.loja}, "versao": nat["atualizado_em"]}}); e == "" || !strings.Contains(e, "mudou") {
		t.Fatalf("a versão velha da natureza deveria ser recusada: %q", e)
	}
	if r := c.do("GET", "/v1/fiscal/naturezas/"+nid, nil); r.M()["cfop_interno"] != "5916" {
		t.Fatalf("a rota HTTP deveria ver a natureza do MCP: %s", r.Body)
	}
	if v := mapaMCP(t, ag, "ver_natureza", map[string]any{"id": nid}); v["grupo_nome"] != "Grupo MCP 2" {
		t.Fatalf("ver_natureza: %v", v)
	}
	if !listaTemID(itensPagina(t, ag, "listar_naturezas", map[string]any{"tipo": "saida"}), nid) {
		t.Fatal("a natureza não apareceu na lista do MCP")
	}

	// o grupo em uso não se exclui; excluída a natureza, o grupo sai
	if _, e := aprovada(t, c, ag, "excluir_tributacao", map[string]any{"id": gid}); e == "" {
		t.Fatal("grupo usado por natureza não pode ser excluído")
	}
	if m := aprovadaOK(t, c, ag, "excluir_natureza", map[string]any{"id": nid}); m["excluido"] != true {
		t.Fatalf("excluir_natureza: %v", m)
	}
	if m := aprovadaOK(t, c, ag, "excluir_tributacao", map[string]any{"id": gid}); m["excluido"] != true {
		t.Fatalf("excluir_tributacao: %v", m)
	}
	if r := c.do("GET", "/v1/fiscal/tributacoes/"+gid, nil); r.Status != 404 {
		t.Fatalf("o grupo excluído pelo MCP não pode existir na rota HTTP: %d", r.Status)
	}
	if r := ag.chama("ver_natureza", map[string]any{"id": "nao-e-uuid"}); !r.IsError {
		t.Fatal("id inválido deveria ser recusado")
	}
}

func TestMCPAuxFiscalConfigNFSeSemSegredos(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Fiscal NFSe")
	montarFiscal(t, c)
	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente NFS-e")

	// certificado A1 na loja: nada dele pode aparecer em nenhuma resposta do MCP
	senha := "senha-do-certificado-mcp-91"
	pfx := certificadoA1(t, cnpjLoja, senha)
	b64 := base64.StdEncoding.EncodeToString(pfx)
	enviado := c.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": b64, "senha": senha})
	expect(t, enviado, 200)
	titular, _ := enviado.M()["titular"].(string) // não há GET do certificado: o titular vem na resposta do envio
	if titular == "" {
		t.Fatalf("o envio do certificado deveria devolver o titular: %s", enviado.Body)
	}

	cfg := mapaMCP(t, ag, "obter_config_emissao_servicos", map[string]any{})
	if cfg["ambiente"] != float64(2) || cfg["layout"] != "nacional" {
		t.Fatalf("config: %v", cfg)
	}
	novo := aprovadaOK(t, c, ag, "salvar_config_emissao_servicos", map[string]any{"config": map[string]any{"ambiente": 2, "serie": 7, "ultimo": 3, "regime": "sn", "regime_especial": 0, "apuracao": 1,
		"natureza": "tributacao_fora", "info_complementar": "Salvo pelo MCP", "im": "654321", "versao": cfg["atualizado_em"]}})
	if novo["serie"] != float64(7) || novo["natureza"] != "tributacao_fora" {
		t.Fatalf("salvar config: %v", novo)
	}
	if _, e := aprovada(t, c, ag, "salvar_config_emissao_servicos", map[string]any{"config": map[string]any{"ambiente": 2, "serie": 8, "ultimo": 3, "regime": "sn", "regime_especial": 0, "apuracao": 1,
		"natureza": "tributacao_fora", "info_complementar": "Versão velha", "im": "654321", "versao": cfg["atualizado_em"]}}); e == "" || !strings.Contains(e, "mudou") {
		t.Fatalf("a versão velha da configuração deveria ser recusada: %q", e)
	}
	if r := c.do("GET", "/v1/fiscal/nfse/config", nil); r.M()["serie"] != float64(7) || r.M()["im"] != "654321" {
		t.Fatalf("a rota HTTP deveria ver a configuração do MCP: %s", r.Body)
	}

	// vazamento: o resultado de leitura e de escrita, a lista de ferramentas e a fila de aprovações não levam senha, PFX nem certificado
	proibidas := []string{"senha", "pfx", "password", "arquivo", "chave_privada", "impressao"}
	var respostas []string
	for _, res := range []*mcp.CallToolResult{
		ag.chama("obter_config_emissao_servicos", map[string]any{}),
		ag.chama("opcoes_fiscais", map[string]any{}),
	} {
		b, _ := json.Marshal(res.StructuredContent)
		respostas = append(respostas, string(b), textoMCP(res))
	}
	b, _ := json.Marshal(novo)
	respostas = append(respostas, string(b))
	respostas = append(respostas, string(c.do("GET", "/v1/aprovacoes-mcp", nil).Body))
	for _, resp := range respostas {
		for _, segredo := range []string{senha, b64[:60], titular} {
			if strings.Contains(resp, segredo) {
				t.Fatalf("resposta do MCP vazou dado do certificado (%q): %.200s", segredo, resp)
			}
		}
	}
	if cert, ok := cfg["certificado"]; ok && cert != nil {
		t.Fatalf("a configuração não pode devolver o resumo do certificado: %v", cert)
	}
	var campos func(v any)
	campos = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, f := range x {
				for _, p := range proibidas {
					if strings.Contains(strings.ToLower(k), p) {
						t.Fatalf("campo %q não pode existir numa resposta de configuração da NFS-e", k)
					}
				}
				campos(f)
			}
		case []any:
			for _, f := range x {
				campos(f)
			}
		}
	}
	campos(cfg)
	campos(map[string]any(novo))

	// a entrada das ferramentas também não aceita segredo
	tools, err := ag.s.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tl := range tools.Tools {
		if tl.Name != "obter_config_emissao_servicos" && tl.Name != "salvar_config_emissao_servicos" {
			continue
		}
		raw, _ := json.Marshal(tl.InputSchema)
		for _, p := range proibidas {
			if strings.Contains(strings.ToLower(string(raw)), `"`+p) {
				t.Fatalf("%s aceita o campo %s", tl.Name, p)
			}
		}
	}
}

func TestMCPFiscalAuxEscopoEAprovacao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("MCP Fiscal Escopo")
	x := montarFiscal(t, c)
	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"})
	leitor, _ := novoAgente(t, h, c, "Agente só leitura", "mcp:read")
	ag, _ := novoAgente(t, h, c, "Agente escrita")

	// chave só de leitura: lê, mas nenhuma escrita passa
	if len(itensPagina(t, leitor, "listar_naturezas", map[string]any{})) == 0 || mapaMCP(t, leitor, "obter_config_emissao_servicos", map[string]any{})["layout"] != "nacional" {
		t.Fatal("a leitura deveria funcionar")
	}
	nada := "00000000-0000-0000-0000-000000000000"
	for ferr, args := range map[string]map[string]any{
		"salvar_tributacao":              {"grupo": map[string]any{"nome": "Leitor", "regras": regrasTributacaoMCP("18")}},
		"excluir_tributacao":             {"id": nada},
		"salvar_natureza":                {"natureza": map[string]any{"nome": "Leitor", "tipo": "saida", "finalidade": 1, "grupo_id": nada, "cfop_interno": "5102", "cfop_interestadual": "6102", "lojas": []string{x.b.loja}}},
		"excluir_natureza":               {"id": nada},
		"salvar_config_emissao_servicos": {"config": map[string]any{"ambiente": 2, "serie": 9, "ultimo": 0, "regime": "sn", "regime_especial": 0, "apuracao": 1, "natureza": "imune", "info_complementar": "", "im": "1"}},
	} {
		if r := leitor.chama(ferr, args); !r.IsError {
			t.Fatalf("%s: a chave mcp:read não pode escrever", ferr)
		}
	}
	if r := c.do("GET", "/v1/fiscal/nfse/config", nil); r.M()["serie"] == float64(9) {
		t.Fatal("a chave de leitura mexeu na configuração")
	}

	// mesmo com a classe «fiscal» em «liberar», tudo o que muda o cálculo da nota espera uma pessoa e não grava antes
	pid := pendenteDe(t, ag.chama("salvar_tributacao", map[string]any{"grupo": map[string]any{"nome": "Grupo pendente", "regras": regrasTributacaoMCP("18")}}))
	pendenteDe(t, ag.chama("salvar_config_emissao_servicos", map[string]any{"config": map[string]any{"ambiente": 2, "serie": 9, "ultimo": 0, "regime": "sn", "regime_especial": 0, "apuracao": 1, "natureza": "imune", "info_complementar": "", "im": "1"}}))
	pendenteDe(t, ag.chama("excluir_natureza", map[string]any{"id": x.natureza["Venda de mercadoria"]}))
	if listaTemNome(itensPagina(t, ag, "listar_tributacoes", map[string]any{}), "Grupo pendente") {
		t.Fatal("o grupo pendente não pode existir antes da aprovação")
	}
	if r := c.do("GET", "/v1/fiscal/nfse/config", nil); r.M()["serie"] == float64(9) {
		t.Fatal("a configuração pendente não pode gravar antes da aprovação")
	}
	expect(t, c.do("POST", "/v1/aprovacoes-mcp/"+pid+"/aprovar", map[string]any{}), 200)
	if !listaTemNome(itensPagina(t, ag, "listar_tributacoes", map[string]any{}), "Grupo pendente") {
		t.Fatal("depois de aprovar o grupo deveria existir")
	}
}

func listaTemNome(l []map[string]any, nome string) bool {
	for _, i := range l {
		if i["nome"] == nome {
			return true
		}
	}
	return false
}

func TestMCPAuxFiscalIsolamento(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("MCP Fiscal Iso A")
	bc, _ := h.empresa("MCP Fiscal Iso B")
	xa, xb := montarFiscal(t, a), montarFiscal(t, bc)
	for _, c := range []*client{a, bc} {
		regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"})
	}
	agA, _ := novoAgente(t, h, a, "Agente iso A")
	agB, _ := novoAgente(t, h, bc, "Agente iso B")

	g := aprovadaOK(t, a, agA, "salvar_tributacao", map[string]any{"grupo": map[string]any{"nome": "Grupo só da A", "regras": regrasTributacaoMCP("18")}})
	gid := g["id"].(string)
	nat := aprovadaOK(t, a, agA, "salvar_natureza", map[string]any{"natureza": map[string]any{"nome": "Natureza só da A", "tipo": "saida", "finalidade": 1, "consumidor_final": false,
		"atendimento": 0, "grupo_id": gid, "cfop_interno": "5915", "cfop_interestadual": "6915", "lojas": []string{xa.b.loja}}})
	nid := nat["id"].(string)

	// B não vê, não edita e não exclui nada da A
	if listaTemID(itensPagina(t, agB, "listar_tributacoes", map[string]any{}), gid) || listaTemID(itensPagina(t, agB, "listar_naturezas", map[string]any{}), nid) {
		t.Fatal("B viu grupo ou natureza da A")
	}
	if r := agB.chama("ver_tributacao", map[string]any{"id": gid}); !r.IsError {
		t.Fatal("B não pode ver o grupo da A")
	}
	if r := agB.chama("ver_natureza", map[string]any{"id": nid}); !r.IsError {
		t.Fatal("B não pode ver a natureza da A")
	}
	if _, e := aprovada(t, bc, agB, "salvar_tributacao", map[string]any{"id": gid, "grupo": map[string]any{"nome": "Roubado", "regras": regrasTributacaoMCP("18")}}); e == "" {
		t.Fatal("B não pode editar o grupo da A")
	}
	if _, e := aprovada(t, bc, agB, "excluir_tributacao", map[string]any{"id": gid}); e == "" {
		t.Fatal("B não pode excluir o grupo da A")
	}
	if _, e := aprovada(t, bc, agB, "excluir_natureza", map[string]any{"id": nid}); e == "" {
		t.Fatal("B não pode excluir a natureza da A")
	}
	// B não cria natureza apontando o grupo nem a loja da A
	corpo := func(grupo, loja string) map[string]any {
		return map[string]any{"natureza": map[string]any{"nome": "Natureza cruzada", "tipo": "saida", "finalidade": 1, "consumidor_final": false,
			"atendimento": 0, "grupo_id": grupo, "cfop_interno": "5915", "cfop_interestadual": "6915", "lojas": []string{loja}}}
	}
	if _, e := aprovada(t, bc, agB, "salvar_natureza", corpo(gid, xb.b.loja)); e == "" {
		t.Fatal("B não pode usar o grupo da A")
	}
	if _, e := aprovada(t, bc, agB, "salvar_natureza", corpo(xb.grupo["Venda de mercadoria"], xa.b.loja)); e == "" {
		t.Fatal("B não pode usar a loja da A")
	}
	// B grava a configuração da NFS-e na loja da A: recusada, e a da A não muda
	if _, e := aprovada(t, bc, agB, "salvar_config_emissao_servicos", map[string]any{"loja_id": xa.b.loja, "config": map[string]any{"ambiente": 2, "serie": 5, "ultimo": 0, "regime": "sn", "regime_especial": 0, "apuracao": 1, "natureza": "imune", "info_complementar": "", "im": "1"}}); e == "" {
		t.Fatal("B não pode gravar a configuração da loja da A")
	}
	if r := agB.chama("obter_config_emissao_servicos", map[string]any{"loja_id": xa.b.loja}); !r.IsError {
		t.Fatal("B não pode ler a configuração da loja da A")
	}
	if r := a.do("GET", "/v1/fiscal/nfse/config", nil); r.M()["serie"] == float64(5) {
		t.Fatal("a configuração da A mudou")
	}
	if !listaTemID(itensPagina(t, agA, "listar_naturezas", map[string]any{}), nid) {
		t.Fatal("a natureza da A sumiu")
	}
}
