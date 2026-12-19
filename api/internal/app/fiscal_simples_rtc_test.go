package app_test

import (
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/fiscal"
)

// X-30 (NT 2026.005): regime do IBS/CBS (tpRegimeIBSCBS) e atividade do Simples (cAtivSN) na configuração da loja e no XML.

func TestFiscalSimplesRTCConfig(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Simples RTC Config")
	montarFiscal(t, c)

	// Padrão: não informa o regime nem a atividade (o cAtivSN só sai depois que a loja grava a atividade confirmada pelo contador).
	var cfg map[string]any
	c.do("GET", "/v1/fiscal/config", nil).JSON(&cfg)
	if cfg["ibscbs_regime"] != float64(0) || cfg["atividade_sn"] != nil {
		t.Fatalf("padrões: regime %v, atividade %v", cfg["ibscbs_regime"], cfg["atividade_sn"])
	}

	// Coerência com o CRT (NT 2026.005 §2.1) e valores fora da lista.
	for nome, corpo := range map[string]map[string]any{
		"regime 1 no CRT 3":   {"crt": 3, "ibscbs_regime": 1},
		"regime 2 no CRT 1":   {"crt": 1, "ibscbs_regime": 2},
		"regime 5":            {"crt": 3, "ibscbs_regime": 5},
		"atividade 05":        {"crt": 1, "atividade_sn": "05"},
		"pendente com emitir": {"crt": 3, "ibscbs_regime": 2, "ibscbs_modo": "emitir"},
	} {
		r := c.do("PUT", "/v1/fiscal/config", configBody(corpo))
		expect(t, r, 422)
		campo := "ibscbs_regime"
		if _, ok := corpo["atividade_sn"]; ok {
			campo = "atividade_sn"
		}
		if !strings.Contains(string(r.Body), campo) {
			t.Fatalf("%s: o erro devia apontar %s: %s", nome, campo, r.Body)
		}
	}

	// Grava e devolve; vazio mantém o atual.
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 1, "ibscbs_regime": 1, "atividade_sn": "02"})), 200)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(nil)), 200)
	c.do("GET", "/v1/fiscal/config", nil).JSON(&cfg)
	if cfg["ibscbs_regime"] != float64(1) || cfg["atividade_sn"] != "02" {
		t.Fatalf("gravado: regime %v, atividade %v", cfg["ibscbs_regime"], cfg["atividade_sn"])
	}
	// Regime normal com opção pendente e regime regular (4) pode emitir IBS/CBS (não leva gTribSN).
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "ibscbs_regime": 4, "ibscbs_modo": "emitir"})), 200)
	// Trocar o CRT sem acertar o regime é barrado (o 4 só vale no CRT 3).
	r := c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 1, "ibscbs_modo": "informativo"}))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "ibscbs_regime") {
		t.Fatalf("trocar o CRT devia apontar o regime: %s", r.Body)
	}
}

func TestFiscalSimplesRTCLimparAtividade(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Limpar atividade do Simples")
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"ibscbs_regime": 1, "atividade_sn": "02"})), 200)

	conferir := func() {
		t.Helper()
		cfg := c.do("GET", "/v1/fiscal/config", nil)
		expect(t, cfg, 200)
		if cfg.M()["atividade_sn"] != nil || cfg.M()["ibscbs_regime"] != float64(1) {
			t.Fatalf("deveria apagar só a atividade: %s", cfg.Body)
		}
		var apagada bool
		err := h.db.Sys.QueryRow(t.Context(), `SELECT cativ_sn IS NULL FROM fiscal_lojas WHERE loja_id = $1`, cfg.M()["loja_id"]).Scan(&apagada)
		if err != nil || !apagada {
			t.Fatalf("cativ_sn deveria ficar NULL: %v", err)
		}
	}

	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"limpar_atividade_sn": true})), 200)
	conferir()

	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"atividade_sn": "01"})), 200)
	regrasMCP(t, c, true, map[string]string{"fiscal": "pedir"})
	ag, _ := novoAgente(t, h, c, "Agente Simples RTC")
	pedido := pendenteDe(t, ag.chama("salvar_simples_rtc", map[string]any{"limpar_atividade_sn": true}))
	if cfg := c.do("GET", "/v1/fiscal/config", nil); cfg.M()["atividade_sn"] != "01" {
		t.Fatalf("o MCP precisa esperar a aprovação: %s", cfg.Body)
	}
	r := c.do("POST", "/v1/aprovacoes-mcp/"+pedido+"/aprovar", map[string]any{})
	expect(t, r, 200)
	if r.M()["estado"] != "aprovada" {
		t.Fatalf("aprovação do MCP: %s", r.Body)
	}
	conferir()
}

// Os campos só vão ao XML a partir de fiscal.InicioSimplesRTC (esquema PL 010h em produção); antes, a nota sai como sempre.
func TestFiscalSimplesRTCNoXML(t *testing.T) {
	f := &sefazFalsa{}
	_, c, x := cenarioEmissao(t, "Simples RTC XML", comFalsa(f), false)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 1})), 200)

	emitir := func() string {
		t.Helper()
		r := c.do("POST", "/v1/fiscal/nfe", notaBody(x, "Venda de mercadoria", destCompleto, "5", "20.00"))
		expect(t, r, 201)
		id := r.M()["id"].(string)
		expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 200)
		return string(c.do("GET", "/v1/fiscal/nfe/"+id+"/xml", nil).Body)
	}

	antes := fiscal.InicioSimplesRTC
	t.Cleanup(func() { fiscal.InicioSimplesRTC = antes })

	fiscal.InicioSimplesRTC = time.Now().Add(24 * time.Hour)
	if xml := emitir(); strings.Contains(xml, "tpRegimeIBSCBS") || strings.Contains(xml, "cAtivSN") {
		t.Fatalf("antes da vigência os campos não podem ir ao XML: %s", xml)
	}

	fiscal.InicioSimplesRTC = time.Now().Add(-24 * time.Hour)
	// Loja do Simples sem a atividade gravada: depois da vigência, o cAtivSN não sai (sem padrão).
	if xml := emitir(); strings.Contains(xml, "tpRegimeIBSCBS") || strings.Contains(xml, "cAtivSN") {
		t.Fatalf("sem a atividade gravada o cAtivSN não pode ir ao XML: %s", xml)
	}

	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 1, "ibscbs_regime": 1, "atividade_sn": "02"})), 200)
	xml := emitir()
	if !strings.Contains(xml, "<indTot>1</indTot><cAtivSN>02</cAtivSN>") {
		t.Fatalf("o XML devia conter cAtivSN: %s", xml)
	}
	emissao := strings.SplitN(strings.SplitN(xml, "<dhEmi>", 2)[1], "</dhEmi>", 2)[0]
	dhEmi, err := time.Parse(time.RFC3339, emissao)
	if err != nil {
		t.Fatal(err)
	}
	if temRegime, vigente := strings.Contains(xml, "<tpRegimeIBSCBS>1</tpRegimeIBSCBS>"), !dhEmi.Before(time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC)); temRegime != vigente {
		t.Fatalf("tpRegimeIBSCBS incompatível com a data de emissão %s: %s", dhEmi, xml)
	}

	// Simples sem opção pelo regime regular: sem tpRegimeIBSCBS, mas com cAtivSN.
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 1, "ibscbs_regime": 0})), 200)
	xml = emitir()
	if strings.Contains(xml, "tpRegimeIBSCBS") || !strings.Contains(xml, "<cAtivSN>02</cAtivSN>") {
		t.Fatalf("Simples sem regime regular: %s", xml)
	}

	if f.autorizar.Load() != 4 {
		t.Fatalf("esperava 4 envios, foram %d", f.autorizar.Load())
	}
}
