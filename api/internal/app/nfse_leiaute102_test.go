package app_test

import (
	"strings"
	"testing"
)

// nfse102-56: o leiaute 1.02 nasce desligado nos dois ambientes, só o administrador liga (um ambiente por vez, loja a loja) e a nota
// sai na versão da loja. A nota já enviada é cancelada no leiaute em que saiu, mesmo com a chave desligada depois.
func TestNFSeLeiaute102(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("NFSe Leiaute 102")
	x := montarNFSe(t, c)
	const rota = "/v1/fiscal/nfse/leiaute-102"

	antes := c.do("GET", "/v1/fiscal/nfse/config", nil)
	expect(t, antes, 200)
	if antes.M()["leiaute102_homologacao"] != false || antes.M()["leiaute102_producao"] != false {
		t.Fatalf("nasce desligado: %s", antes.Body)
	}
	emitir := func() (string, string) {
		t.Helper()
		r := c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, nil))
		expect(t, r, 201)
		id := r.M()["id"].(string)
		expect(t, c.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil), 200)
		xml := c.do("GET", "/v1/fiscal/nfse/"+id+"/xml", nil)
		expect(t, xml, 200)
		return id, string(xml.Body)
	}
	if _, xml := emitir(); !strings.Contains(xml, `versao="1.01"`) || strings.Contains(xml, `versao="1.02"`) {
		t.Fatalf("desligado sai no 1.01: %s", xml)
	}

	// Nem quem tem todas as permissões fiscais liga.
	fiscalista, _ := usuarioNoGrupo(t, h, c, "Fiscalista Leiaute", []string{"fiscal.nfse.ver", "fiscal.nfse.criar", "fiscal.nfse.editar", "fiscal.nfse.emitir", "fiscal.certificado.ver"})
	expect(t, fiscalista.do("PUT", rota, map[string]any{"producao": false, "ligada": true}), 403)

	r := c.do("PUT", rota, map[string]any{"producao": false, "ligada": true})
	expect(t, r, 200)
	if r.M()["leiaute102_homologacao"] != true || r.M()["leiaute102_producao"] != false || r.M()["ibscbs_producao"] != false {
		t.Fatalf("ligar homologação: %s", r.Body)
	}
	loja := r.M()["loja_id"].(string)
	// Salvar as configurações de sempre não desliga.
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(map[string]any{"ultimo": 50})), 200)
	ag, _ := novoAgente(t, h, c, "Agente Leiaute")
	if cfg := mapaMCP(t, ag, "obter_config_emissao_servicos", map[string]any{}); cfg["leiaute102_homologacao"] != true || cfg["leiaute102_producao"] != false {
		t.Fatalf("MCP: %v", cfg)
	}
	em102, xml := emitir()
	if !strings.Contains(xml, `versao="1.02"`) {
		t.Fatalf("ligado sai no 1.02: %s", xml)
	}
	expect(t, c.do("GET", "/v1/fiscal/nfse/"+em102+"/danfse", nil), 200)

	// Produção é uma chave à parte.
	r = c.do("PUT", rota, map[string]any{"producao": true, "ligada": true})
	expect(t, r, 200)
	if r.M()["leiaute102_producao"] != true || r.M()["leiaute102_homologacao"] != true {
		t.Fatalf("ligar produção: %s", r.Body)
	}

	// Outra empresa não alcança a loja.
	outra, _ := h.empresa("NFSe Leiaute 102 Outra")
	expect(t, outra.do("PUT", rota+"?loja_id="+loja, map[string]any{"producao": false, "ligada": true}), 404)
	expect(t, fiscalista.do("PUT", rota, map[string]any{"producao": false, "ligada": false}), 403)

	for _, producao := range []bool{false, true} {
		r = c.do("PUT", rota, map[string]any{"producao": producao, "ligada": false})
		expect(t, r, 200)
	}
	if r.M()["leiaute102_homologacao"] != false || r.M()["leiaute102_producao"] != false {
		t.Fatalf("desligar: %s", r.Body)
	}
	for _, acao := range []string{"leiaute102_homologacao_ligada", "leiaute102_homologacao_desligada", "leiaute102_producao_ligada", "leiaute102_producao_desligada"} {
		if n := contar8(t, h, `SELECT count(*) FROM audit_log WHERE entidade_id=$1 AND acao=$2`, loja, acao); n != 1 {
			t.Errorf("auditoria %s: %d", acao, n)
		}
	}
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+em102+"/cancelar", map[string]any{"motivo": 2, "justificativa": "Serviço não prestado ao tomador"}), 200)
}
