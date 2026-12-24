package app_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

// natureza-56: as regras fiscais citam a natureza de operação pelo nome. Renomear leva as regras junto (mesma transação, com a
// contagem na auditoria) e excluir uma natureza citada é recusado, dizendo onde.
func TestNatureza56RegrasSeguemONome(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Natureza 56")
	x := montarFiscal(t, c)
	const grupoNome = "Venda de mercadoria"
	grupo := x.grupo[grupoNome]
	regra := func(natureza, cfop string) map[string]any {
		return map[string]any{"grupo_tributacao": grupoNome, "cfop_interno": cfop, "natureza": natureza}
	}
	corpo := func(nome string) map[string]any {
		return map[string]any{"nome": nome, "tipo": "saida", "finalidade": 1, "consumidor_final": false, "atendimento": 0,
			"grupo_id": grupo, "cfop_interno": "5910", "cfop_interestadual": "6910", "lojas": []string{x.b.loja}}
	}
	criar := func(nome string) string {
		t.Helper()
		r := c.do("POST", "/v1/fiscal/naturezas", corpo(nome))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	id := criar("Bonificação")

	produtoCom := func(origem *client, b base, nome string, regras ...map[string]any) string {
		t.Helper()
		r := origem.do("POST", "/v1/produtos", produto(b, nome, map[string]any{"ncm": "10063021", "origem": 0, "valor_venda": "20.00", "regras_fiscais": regras}))
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	// Caixa e espaços diferentes valem para o motor, então valem aqui. A segunda regra cita um nome que ainda não existe.
	prod := produtoCom(c, x.b, "Arroz bonificado", regra("Nova", "5949"), regra("  BONIFICAÇÃO ", "5403"))
	r := c.do("POST", "/v1/grupos-produtos", map[string]any{"nome": "Brindes", "regras_fiscais": []map[string]any{regra("bonificação", "5405")}})
	expect(t, r, 201)
	r = c.do("POST", "/v1/fiscal/regras-ncm", map[string]any{"ncm": "10063021", "regras": []map[string]any{regra("Bonificação", "5401"), regra("", "5102")}})
	expect(t, r, 201)
	ncm := r.M()["id"].(string)

	// Outra empresa com o mesmo nome não é tocada.
	outra, _ := h.empresa("Outra Natureza 56")
	ox := montarFiscal(t, outra)
	alheio := produtoCom(outra, ox.b, "Feijão alheio", regra("Bonificação", "5403"))

	natDe := func(origem *client, rota string) []string {
		t.Helper()
		var out struct {
			Regras []map[string]any `json:"regras_fiscais"`
			NCM    []map[string]any `json:"regras"`
		}
		resposta := origem.do("GET", rota, nil)
		expect(t, resposta, 200)
		resposta.JSON(&out)
		var s []string
		for _, rg := range append(out.Regras, out.NCM...) {
			n, _ := rg["natureza"].(string)
			s = append(s, n)
		}
		return s
	}
	doProduto := func() []string { return natDe(c, "/v1/produtos/"+prod) }
	doGrupo := func() string {
		t.Helper()
		var gs []struct {
			Nome   string
			Regras []map[string]any `json:"regras_fiscais"`
		}
		c.do("GET", "/v1/grupos-produtos", nil).JSON(&gs)
		for _, g := range gs {
			if g.Nome == "Brindes" {
				n, _ := g.Regras[0]["natureza"].(string)
				return n
			}
		}
		t.Fatal("grupo de produtos não veio")
		return ""
	}
	cfop := func(natureza string) string {
		t.Helper()
		b := notaBody(x, "Venda de mercadoria", destCompleto, "1", "20")
		b["natureza_id"] = natureza
		b["itens"] = []map[string]any{{"item_id": prod, "quantidade": "1", "valor_unit": "20"}}
		r := c.do("POST", "/v1/fiscal/nfe/calcular", b)
		expect(t, r, 200)
		var out struct{ Itens []struct{ CFOP string } }
		r.JSON(&out)
		return out.Itens[0].CFOP
	}
	ver := func(id string) map[string]any {
		t.Helper()
		r := c.do("GET", "/v1/fiscal/naturezas/"+id, nil)
		expect(t, r, 200)
		return r.M()
	}
	renomear := func(id, nome string) resp {
		t.Helper()
		b := corpo(nome)
		b["versao"] = ver(id)["atualizado_em"]
		return c.do("PUT", "/v1/fiscal/naturezas/"+id, b)
	}

	uso := ver(id)
	if uso["em_regras"] != float64(3) || uso["em_itens"] != float64(1) || uso["em_grupos_produtos"] != float64(1) || uso["em_regras_ncm"] != float64(1) || uso["nome_repetido"] != false {
		t.Fatalf("uso nas regras: %v", uso)
	}
	r = c.do("DELETE", "/v1/fiscal/naturezas/"+id, nil)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "1 produto, 1 grupo de produtos e 1 regra por NCM") {
		t.Fatalf("a recusa não diz onde: %s", r.Body)
	}
	if got := cfop(id); got != "5403" {
		t.Fatalf("regra do produto antes: %s", got)
	}

	// Renomear para o nome que uma regra sem natureza já citava: a regra que valia continua na frente.
	r = renomear(id, "Nova")
	expect(t, r, 200)
	if r.M()["em_regras"] != float64(4) {
		t.Fatalf("depois de renomear: %s", r.Body)
	}
	if got := strings.Join(doProduto(), "|"); got != "Nova|Nova" {
		t.Fatalf("produto: %q", got)
	}
	if got := cfop(id); got != "5403" {
		t.Fatalf("a regra deveria seguir o nome: %s", got)
	}
	if got := doGrupo(); got != "Nova" {
		t.Fatalf("grupo de produtos: %q", got)
	}
	if got := strings.Join(natDe(c, "/v1/fiscal/regras-ncm/"+ncm), "|"); got != "Nova|" {
		t.Fatalf("regra por NCM (a geral não muda): %q", got)
	}
	if got := strings.Join(natDe(outra, "/v1/produtos/"+alheio), "|"); got != "Bonificação" {
		t.Fatalf("outra empresa: %q", got)
	}
	if n := contar8(t, h, `SELECT count(*) FROM audit_log WHERE entidade_id=$1 AND acao='atualizada' AND dados->>'regras_fiscais_atualizadas'='3' AND dados->>'nome_anterior'='Bonificação'`, id); n != 1 {
		t.Fatalf("auditoria: %d", n)
	}

	// Só a caixa: nada muda nas regras.
	expect(t, renomear(id, "NOVA"), 200)
	if got := doGrupo(); got != "Nova" {
		t.Fatalf("só a caixa: %q", got)
	}

	// Ir para o nome de outra natureza (sem contar maiúsculas) passaria as regras para ela: recusado.
	amostra := criar("Amostra")
	r = renomear(id, "amostra")
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "body.nome") || doGrupo() != "Nova" {
		t.Fatalf("homônima no destino: %s", r.Body)
	}

	// MCP usa o mesmo service (a classe fiscal vem bloqueada para agentes: a empresa libera a fila de aprovação).
	regrasMCP(t, c, true, map[string]string{"fiscal": "liberar"})
	ag, _ := novoAgente(t, h, c, "Agente Natureza 56")
	b := corpo("Brinde")
	b["versao"] = ver(id)["atualizado_em"]
	aprovadaOK(t, c, ag, "salvar_natureza", map[string]any{"id": id, "natureza": b})
	if got := doGrupo(); got != "Brinde" {
		t.Fatalf("MCP: %q", got)
	}

	// Com outra de mesmo nome (caixa diferente), as regras ficam com ela, e excluir uma delas é permitido.
	gemea := criar("BRINDE")
	if v := ver(id); v["nome_repetido"] != true {
		t.Fatalf("homônima: %v", v)
	}
	expect(t, renomear(id, "Outro nome"), 200)
	if got := doGrupo(); got != "Brinde" || ver(id)["em_regras"] != float64(0) || ver(gemea)["em_regras"] != float64(4) {
		t.Fatalf("com homônima as regras ficam: %q %v", got, ver(gemea))
	}
	expect(t, c.do("DELETE", "/v1/fiscal/naturezas/"+id, nil), 204)
	expect(t, c.do("DELETE", "/v1/fiscal/naturezas/"+amostra, nil), 204)
	// A última com o nome não sai enquanto for citada.
	expect(t, c.do("DELETE", "/v1/fiscal/naturezas/"+gemea, nil), 409)
	expect(t, c.do("DELETE", "/v1/fiscal/naturezas/"+uuid.NewString(), nil), 404)
}

// natureza-56: a chave «IBS/CBS na NFS-e de homologação» deixa testar o leiaute 1.02 no regime normal sem mudar o modo da loja nem
// a produção.
func TestNatureza56IBSCBSSoNaHomologacao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("NFSe Homologação IBS")
	x := montarNFSe(t, c)
	const rota = "/v1/fiscal/nfse/ibscbs-homologacao"
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(map[string]any{"regime": "normal", "apuracao": 0, "info_complementar": ""})), 200)
	if r := c.do("GET", "/v1/fiscal/nfse/config", nil); r.M()["ibscbs_homologacao"] != false {
		t.Fatalf("nasce desligada: %s", r.Body)
	}
	fiscalista, _ := usuarioNoGrupo(t, h, c, "Fiscalista IBS", []string{"fiscal.nfse.ver", "fiscal.nfse.editar", "fiscal.auxiliares.editar"})
	expect(t, fiscalista.do("PUT", rota, map[string]any{"ligada": true}), 403)

	expect(t, c.do("PUT", "/v1/fiscal/nfse/leiaute-102", map[string]any{"producao": false, "ligada": true}), 200)
	id := novaNota(t, c, x, map[string]any{"competencia": "2026-12-01", "nbs": "115021000"})
	r := c.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil)
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "IBS/CBS na NFS-e de homologação") {
		t.Fatalf("a recusa não indica a chave de homologação: %s", r.Body)
	}

	r = c.do("PUT", rota, map[string]any{"ligada": true})
	expect(t, r, 200)
	if r.M()["ibscbs_homologacao"] != true || r.M()["ibscbs_producao"] != false || r.M()["ibscbs_modo"] != "nenhum" {
		t.Fatalf("a chave de teste não muda o modo nem a produção: %s", r.Body)
	}
	loja := r.M()["loja_id"].(string)
	// Salvar as configurações de sempre não desliga.
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(map[string]any{"ultimo": 50, "regime": "normal", "apuracao": 0, "info_complementar": ""})), 200)
	ag, _ := novoAgente(t, h, c, "Agente IBS")
	if cfg := mapaMCP(t, ag, "obter_config_emissao_servicos", map[string]any{}); cfg["ibscbs_homologacao"] != true {
		t.Fatalf("MCP: %v", cfg)
	}
	r = c.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "aprovada" {
		t.Fatalf("emitir: %s", r.Body)
	}
	xml := c.do("GET", "/v1/fiscal/nfse/"+id+"/xml", nil)
	if !strings.Contains(string(xml.Body), `versao="1.02"`) || !strings.Contains(string(xml.Body), "<IBSCBS>") {
		t.Fatalf("DPS 1.02 com o grupo: %s", xml.Body)
	}

	expect(t, c.do("PUT", rota, map[string]any{"ligada": false}), 200)
	outra := novaNota(t, c, x, map[string]any{"competencia": "2026-12-01", "nbs": "115021000"})
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+outra+"/emitir", nil), 422)
	for _, acao := range []string{"ibscbs_homologacao_ligada", "ibscbs_homologacao_desligada"} {
		if n := contar8(t, h, `SELECT count(*) FROM audit_log WHERE entidade_id=$1 AND acao=$2`, loja, acao); n != 1 {
			t.Errorf("%s: %d", acao, n)
		}
	}
}
