package app_test

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// X-12b: NBS com mais de uma combinação cIndOp/cClassTrib exige escolha (padrão na atividade, troca na nota); NBS de combinação única não muda.

const (
	nbsAmbiguo = "101011100" // várias combinações vigentes em 2026
	nbsUnico   = "101021200" // uma só
)

func opcoesNBS(t *testing.T, c *client, nbs string) (total int, ops []map[string]any) {
	t.Helper()
	r := c.do("GET", "/v1/fiscal/nfse/ibscbs/opcoes?nbs="+nbs+"&data=2026-11-23", nil)
	expect(t, r, 200)
	var m struct {
		Total              int              `json:"total"`
		EscolhaObrigatoria bool             `json:"escolha_obrigatoria"`
		Opcoes             []map[string]any `json:"opcoes"`
	}
	r.JSON(&m)
	if m.EscolhaObrigatoria != (m.Total > 1) || len(m.Opcoes) != m.Total {
		t.Fatalf("opções do NBS %s: %s", nbs, r.Body)
	}
	return m.Total, m.Opcoes
}

func TestNFSeIBSCBSEscolhaDaCombinacao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("NFSe IBS CBS Escolha")
	x := montarNFSe(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(map[string]any{"ibscbs_modo": "emitir"})), 200)

	// Leitura das combinações (HTTP e MCP: o mesmo service).
	total, ops := opcoesNBS(t, c, nbsAmbiguo)
	if total < 2 || ops[0]["indicador_operacao"] == "" || ops[0]["tipo_operacao"] == "" || ops[0]["classificacao_descricao"] == "" || ops[0]["cst"] == "" {
		t.Fatalf("o NBS ambíguo devia listar combinações descritas: %d %v", total, ops)
	}
	if u, _ := opcoesNBS(t, c, nbsUnico); u != 1 {
		t.Fatalf("o NBS %s devia ter uma só combinação: %d", nbsUnico, u)
	}
	expect(t, c.do("GET", "/v1/fiscal/nfse/ibscbs/opcoes?nbs=123", nil), 422)
	expect(t, c.do("GET", "/v1/fiscal/nfse/ibscbs/opcoes?nbs="+nbsAmbiguo+"&data=hoje", nil), 422)
	r := c.do("POST", "/v1/chaves-api", map[string]any{"nome": "Agente NFSe IBS", "escopos": []string{"mcp:read"}})
	expect(t, r, 201)
	s, err := mcpSession(t, h, r.M()["chave"].(string))
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: "listar_opcoes_ibscbs_nfse", Arguments: map[string]any{"nbs": nbsAmbiguo, "data": "2026-11-23"}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), `"escolha_obrigatoria":true`) || !strings.Contains(textoMCP(res), ops[0]["classificacao"].(string)) {
		t.Fatalf("listar_opcoes_ibscbs_nfse: %v %s", err, textoMCP(res))
	}
	par := func(i int) (string, string) {
		return ops[i]["indicador_operacao"].(string), ops[i]["classificacao"].(string)
	}
	ind0, cls0 := par(0)
	ind1, cls1 := par(len(ops) - 1)

	// Sem escolha: a nota avisa e não emite (e não grava cIndOp).
	corpo := notaServicoBody(x, map[string]any{"nbs": nbsAmbiguo, "competencia": "2026-11-23"})
	r = c.do("POST", "/v1/fiscal/nfse", corpo)
	expect(t, r, 201)
	if !strings.Contains(strings.Join(avisosDe(r.M()), "|"), "combinações de cIndOp e cClassTrib") || r.M()["ibscbs_ind_op"] != "" {
		t.Fatalf("NBS ambíguo sem escolha devia avisar: %s", r.Body)
	}
	id := r.M()["id"].(string)
	if r = c.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil); r.Status != 422 && r.Status != 409 {
		t.Fatalf("sem escolha a emissão devia parar: %d %s", r.Status, r.Body)
	}

	// Escolha inválida na nota: só metade, par que não existe e NBS ausente.
	for nome, extra := range map[string]map[string]any{
		"só o cIndOp":   {"ibscbs_ind_op": ind0},
		"só o cClass":   {"ibscbs_class_trib": cls0},
		"par inválido":  {"ibscbs_ind_op": "999999", "ibscbs_class_trib": cls0},
		"sem NBS":       {"nbs": "", "ibscbs_ind_op": ind0, "ibscbs_class_trib": cls0},
		"cIndOp curto":  {"ibscbs_ind_op": "12", "ibscbs_class_trib": cls0},
		"outro NBS":     {"nbs": nbsUnico, "ibscbs_ind_op": ind0, "ibscbs_class_trib": cls0},
		"só espaços":    {"ibscbs_ind_op": " ", "ibscbs_class_trib": cls0},
		"classe de 5":   {"ibscbs_ind_op": ind0, "ibscbs_class_trib": "00000"},
		"com separador": {"ibscbs_ind_op": ind0 + "-", "ibscbs_class_trib": "x"},
	} {
		b := notaServicoBody(x, map[string]any{"nbs": nbsAmbiguo, "competencia": "2026-11-23"})
		for k, v := range extra {
			b[k] = v
		}
		if r = c.do("POST", "/v1/fiscal/nfse", b); r.Status != 422 || !strings.Contains(string(r.Body), "ibscbs_") {
			t.Errorf("%s: devia recusar com 422 apontando ibscbs_*: %d %s", nome, r.Status, r.Body)
		}
	}

	// Escolha válida na nota: grava, tira o aviso e vai na DPS.
	corpo["ibscbs_ind_op"], corpo["ibscbs_class_trib"] = ind1, cls1
	r = c.do("PUT", "/v1/fiscal/nfse/"+id, corpo)
	expect(t, r, 200)
	if r.M()["ibscbs_ind_op"] != ind1 || r.M()["ibscbs_class_trib"] != cls1 || strings.Contains(strings.Join(avisosDe(r.M()), "|"), "combinações") {
		t.Fatalf("a escolha da nota devia gravar e tirar o aviso: %s", r.Body)
	}
	r = c.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "aprovada" {
		t.Fatalf("a nota devia aprovar: %s", r.Body)
	}
	xml := string(c.do("GET", "/v1/fiscal/nfse/"+id+"/xml", nil).Body)
	if !strings.Contains(xml, "<cIndOp>"+ind1+"</cIndOp>") || !strings.Contains(xml, "<cClassTrib>"+cls1+"</cClassTrib>") {
		t.Fatalf("a DPS devia levar a combinação escolhida %s/%s: %s", ind1, cls1, xml)
	}

	// Padrão da atividade: vale para a nota que não escolhe; a nota pode trocar; combinação inválida na atividade é recusada.
	atv := map[string]any{"nome": "Serviço com NBS ambíguo", "codigo_tributacao": "010101", "nbs": nbsAmbiguo, "aliquota_iss": "5.00", "ibscbs_ind_op": ind0, "ibscbs_class_trib": cls0}
	bad := map[string]any{"nome": "Atividade ruim", "codigo_tributacao": "010101", "nbs": nbsAmbiguo, "ibscbs_ind_op": "999999", "ibscbs_class_trib": cls0}
	expect(t, c.do("POST", "/v1/fiscal/nfse/atividades", bad), 422)
	bad["nbs"], bad["ibscbs_ind_op"] = "", ind0
	expect(t, c.do("POST", "/v1/fiscal/nfse/atividades", bad), 422) // escolha sem NBS
	r = c.do("POST", "/v1/fiscal/nfse/atividades", atv)
	expect(t, r, 201)
	if r.M()["ibscbs_ind_op"] != ind0 || r.M()["ibscbs_class_trib"] != cls0 {
		t.Fatalf("a atividade devia guardar o padrão: %s", r.Body)
	}
	ativ := r.M()["id"].(string)
	r = c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, map[string]any{"atividade_id": ativ, "competencia": "2026-11-23"}))
	expect(t, r, 201)
	if r.M()["ibscbs_ind_op"] != ind0 || r.M()["ibscbs_class_trib"] != cls0 || strings.Contains(strings.Join(avisosDe(r.M()), "|"), "combinações") {
		t.Fatalf("a nota devia herdar o padrão da atividade: %s", r.Body)
	}
	r = c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, map[string]any{"atividade_id": ativ, "competencia": "2026-11-23", "ibscbs_ind_op": ind1, "ibscbs_class_trib": cls1}))
	expect(t, r, 201)
	if r.M()["ibscbs_ind_op"] != ind1 || r.M()["ibscbs_class_trib"] != cls1 {
		t.Fatalf("a escolha da nota devia vencer o padrão: %s", r.Body)
	}
	// NBS trocado na nota: o padrão da atividade (de outro NBS) não vale e o aviso volta.
	r = c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, map[string]any{"atividade_id": ativ, "nbs": "101011200", "competencia": "2026-11-23"}))
	expect(t, r, 201)
	if r.M()["ibscbs_ind_op"] != "" {
		t.Fatalf("o padrão não vale para outro NBS: %s", r.Body)
	}

	// Regra 11: NBS de combinação única continua sem escolha, sem aviso, e a emissão segue.
	r = c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, map[string]any{"nbs": nbsUnico, "competencia": "2026-11-23"}))
	expect(t, r, 201)
	if strings.Contains(strings.Join(avisosDe(r.M()), "|"), "combinações") || r.M()["ibscbs_ind_op"] != "" {
		t.Fatalf("NBS único não pede escolha: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+r.M()["id"].(string)+"/emitir", nil), 200)
}

func avisosDe(m map[string]any) []string {
	var out []string
	if l, ok := m["avisos"].([]any); ok {
		for _, v := range l {
			if s, ok := v.(string); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

// REG-NI-006 na NFS-e: serviço cujo NBS tem Imposto Seletivo (existeNbsAdValorem da Receita) não emite IBS/CBS a partir de 2027, porque o cálculo do IS
// não existe. A base 1.7.2 da Receita não tem NBS com IS (a V0053 tirou o do concurso de prognóstico); a linha abaixo é de teste (superusuário), apagada no fim.
func TestNFSeIBSCBSImpostoSeletivoDoNBSBloqueia(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO rtc_aliquota_ad_valorem (id, valor, tributo_id, inicio_vigencia) VALUES (990001, 5, 1, '2027-01-01')`,
		`INSERT INTO rtc_aliquota_ad_valorem_servico (id, nbs_codigo, aliquota_ad_valorem_id, inicio_vigencia) VALUES (990001, '125080000', 990001, '2027-01-01')`,
	} {
		if _, err := h.db.Sys.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		h.db.Sys.Exec(ctx, `DELETE FROM rtc_aliquota_ad_valorem_servico WHERE id = 990001`)
		h.db.Sys.Exec(ctx, `DELETE FROM rtc_aliquota_ad_valorem WHERE id = 990001`)
	})
	c, _ := h.empresa("NFSe IBS CBS IS")
	x := montarNFSe(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(map[string]any{"ibscbs_modo": "emitir"})), 200)

	// 2027: o aviso trava o botão Emitir e a emissão para antes da DPS.
	r := c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, map[string]any{"nbs": "125080000", "emissao": "2027-03-10T10:00", "competencia": "2027-03-10"}))
	expect(t, r, 201)
	if !strings.Contains(strings.Join(avisosDe(r.M()), "|"), "REG-NI-006") {
		t.Fatalf("NBS com IS em 2027 devia avisar REG-NI-006: %s", r.Body)
	}
	id := r.M()["id"].(string)
	if r = c.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil); (r.Status != 422 && r.Status != 409) || !strings.Contains(string(r.Body), "Imposto Seletivo") {
		t.Fatalf("a emissão devia parar citando o Imposto Seletivo: %d %s", r.Status, r.Body)
	}
	// 2026 (antes da vigência) o mesmo NBS não tem IS.
	r = c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, map[string]any{"nbs": "125080000", "competencia": "2026-11-23"}))
	expect(t, r, 201)
	if strings.Contains(string(r.Body), "REG-NI-006") {
		t.Fatalf("em 2026 o NBS não tem Imposto Seletivo: %s", r.Body)
	}
}
