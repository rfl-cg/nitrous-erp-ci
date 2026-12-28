package app_test

import (
	"strings"
	"testing"
)

// rtc-55: o envio do IBS/CBS da NFS-e em produção nasce desligado, só o administrador liga, loja a loja, e as datas de obrigatoriedade
// são só informação, iguais na tela e no MCP. O emissor simulado não emite em produção: o que a DPS de produção leva é conferido em
// internal/fiscal/nfse e internal/fiscal/notasservico.
func TestNFSeIBSCBSProducaoLiberacao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("NFSe IBS CBS Producao")
	montarNFSe(t, c)
	const rota = "/v1/fiscal/nfse/ibscbs-producao"

	antes := c.do("GET", "/v1/fiscal/nfse/config", nil)
	expect(t, antes, 200)
	if antes.M()["ibscbs_producao"] != false || antes.M()["ibscbs_modo"] != "nenhum" {
		t.Fatalf("nasce desligado: %s", antes.Body)
	}
	prazos, _ := antes.M()["ibscbs_prazos"].([]any)
	if len(prazos) == 0 || !strings.Contains(antes.M()["ibscbs_fonte"].(string), "Ato Conjunto") {
		t.Fatalf("prazos e fonte: %s", antes.Body)
	}

	// Desligar o que nunca foi ligado não mexe no modo da loja.
	nunca := c.do("PUT", rota, map[string]any{"ligada": false})
	expect(t, nunca, 200)
	if nunca.M()["ibscbs_modo"] != "nenhum" {
		t.Fatalf("desligar sem ter ligado: %s", nunca.Body)
	}

	// Nem quem tem todas as permissões fiscais liga.
	fiscalista, _ := usuarioNoGrupo(t, h, c, "Fiscalista IBS", []string{"fiscal.nfse.ver", "fiscal.nfse.criar", "fiscal.nfse.editar", "fiscal.nfse.emitir", "fiscal.certificado.ver"})
	expect(t, fiscalista.do("PUT", rota, map[string]any{"ligada": true}), 403)

	r := c.do("PUT", rota, map[string]any{"ligada": true})
	expect(t, r, 200)
	if r.M()["ibscbs_producao"] != true || r.M()["ibscbs_modo"] != "emitir" || r.M()["obra"] != false || r.M()["substituicao"] != false {
		t.Fatalf("ligar: %s", r.Body)
	}
	// Salvar as configurações de sempre não desliga.
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(map[string]any{"ultimo": 50})), 200)
	if r = c.do("GET", "/v1/fiscal/nfse/config", nil); r.M()["ibscbs_producao"] != true || r.M()["ibscbs_modo"] != "emitir" {
		t.Fatalf("salvar desligou: %s", r.Body)
	}
	// Sem ser administrador não desliga por esta rota.
	expect(t, fiscalista.do("PUT", rota, map[string]any{"ligada": false}), 403)

	ag, _ := novoAgente(t, h, c, "Agente IBS Producao")
	cfg := mapaMCP(t, ag, "obter_config_emissao_servicos", map[string]any{})
	if lista, _ := cfg["ibscbs_prazos"].([]any); cfg["ibscbs_producao"] != true || len(lista) != len(prazos) || cfg["ibscbs_fonte"] == "" {
		t.Fatalf("MCP: %v", cfg)
	}

	// Outra empresa não alcança a loja.
	outra, _ := h.empresa("NFSe IBS CBS Outra")
	expect(t, outra.do("PUT", rota+"?loja_id="+r.M()["loja_id"].(string), map[string]any{"ligada": true}), 404)

	r = c.do("PUT", rota, map[string]any{"ligada": false})
	expect(t, r, 200)
	if r.M()["ibscbs_producao"] != false || r.M()["ibscbs_modo"] != "informativo" {
		t.Fatalf("desligar: %s", r.Body)
	}

	// Mudar o regime tributário por qualquer caminho desfaz a liberação, com registro: nada passa a sair sem o administrador.
	loja := r.M()["loja_id"].(string)
	liberada := func() {
		t.Helper()
		expect(t, c.do("PUT", rota, map[string]any{"ligada": true}), 200)
	}
	conferirDesfeita := func(caminho string, quantas int) {
		t.Helper()
		if cfg := c.do("GET", "/v1/fiscal/nfse/config", nil); cfg.M()["ibscbs_producao"] != false {
			t.Fatalf("%s: a liberação continuou: %s", caminho, cfg.Body)
		}
		if n := contar8(t, h, `SELECT count(*) FROM audit_log WHERE entidade_id=$1 AND acao='ibscbs_producao_desligada'`, loja); n != quantas {
			t.Fatalf("%s: auditoria %d, queria %d", caminho, n, quantas)
		}
	}
	desligadas := contar8(t, h, `SELECT count(*) FROM audit_log WHERE entidade_id=$1 AND acao='ibscbs_producao_desligada'`, loja)
	// NFS-e: Simples -> normal
	liberada()
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(map[string]any{"ultimo": 50, "regime": "normal", "apuracao": 0})), 200)
	conferirDesfeita("configuração da NFS-e", desligadas+1)
	// dados da empresa: o CRT muda
	liberada()
	empresa := c.do("GET", "/v1/lojas/"+loja+"/empresa", nil)
	expect(t, empresa, 200)
	dados := empresa.M()
	dados["crt"] = 1
	if empresa.M()["crt"] == float64(1) {
		dados["crt"] = 3
	}
	expect(t, c.do("PUT", "/v1/lojas/"+loja+"/empresa", dados), 200)
	conferirDesfeita("dados da empresa", desligadas+2)
	// configurações fiscais: o CRT muda
	liberada()
	fiscalCfg := c.do("GET", "/v1/fiscal/config", nil)
	expect(t, fiscalCfg, 200)
	crt := 3
	if fiscalCfg.M()["crt"] == float64(3) {
		crt = 1
	}
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": crt})), 200)
	conferirDesfeita("configurações fiscais", desligadas+3)
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(map[string]any{"ultimo": 50})), 200)

	// Tirar a loja de «emitir» desfaz a liberação: voltar ao modo não a devolve, só o administrador liga de novo.
	expect(t, c.do("PUT", rota, map[string]any{"ligada": true}), 200)
	for _, modo := range []string{"informativo", "emitir"} {
		r = c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(map[string]any{"ultimo": 50, "ibscbs_modo": modo}))
		expect(t, r, 200)
		if r.M()["ibscbs_producao"] != false || r.M()["ibscbs_modo"] != modo {
			t.Fatalf("modo %s: %s", modo, r.Body)
		}
	}
}
