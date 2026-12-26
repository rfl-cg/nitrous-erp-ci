package app_test

import (
	"strings"
	"testing"

	"nitrous/api/internal/fiscal/nfse"
)

// competencia102 é fixa para o resultado não depender do dia: o Simples só passa a precisar do IBS/CBS no 1.02 a partir de 2027.
var competencia102 = map[string]any{"competencia": "2026-12-01"}

// nfse102-56: o leiaute 1.02 nasce desligado, só o administrador liga (loja a loja) e a nota sai na versão da loja. Em produção ele
// fica indisponível enquanto o endereço não for confirmado: ligar é recusado, desligar continua permitido.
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
		r := c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, competencia102))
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

	// Produção: recusada com o motivo, que a configuração também informa (a tela mostra o mesmo texto na chave desabilitada).
	motivo, _ := r.M()["leiaute102_producao_indisponivel"].(string)
	if !strings.Contains(motivo, "ainda não foi confirmado") {
		t.Fatalf("motivo: %s", r.Body)
	}
	recusa := c.do("PUT", rota, map[string]any{"producao": true, "ligada": true})
	expect(t, recusa, 422)
	if !strings.Contains(string(recusa.Body), motivo) {
		t.Fatalf("recusa: %s", recusa.Body)
	}
	r = c.do("PUT", rota, map[string]any{"producao": true, "ligada": false})
	expect(t, r, 200)
	if r.M()["leiaute102_producao"] != false || r.M()["leiaute102_homologacao"] != true {
		t.Fatalf("produção: %s", r.Body)
	}

	// Outra empresa não alcança a loja.
	outra, _ := h.empresa("NFSe Leiaute 102 Outra")
	expect(t, outra.do("PUT", rota+"?loja_id="+loja, map[string]any{"producao": false, "ligada": true}), 404)
	expect(t, fiscalista.do("PUT", rota, map[string]any{"producao": false, "ligada": false}), 403)

	r = c.do("PUT", rota, map[string]any{"producao": false, "ligada": false})
	expect(t, r, 200)
	if r.M()["leiaute102_homologacao"] != false || r.M()["leiaute102_producao"] != false {
		t.Fatalf("desligar: %s", r.Body)
	}
	for acao, quantas := range map[string]int{"leiaute102_homologacao_ligada": 1, "leiaute102_homologacao_desligada": 1, "leiaute102_producao_ligada": 0} {
		if n := contar8(t, h, `SELECT count(*) FROM audit_log WHERE entidade_id=$1 AND acao=$2`, loja, acao); n != quantas {
			t.Errorf("auditoria %s: %d, queria %d", acao, n, quantas)
		}
	}
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+em102+"/cancelar", map[string]any{"motivo": 2, "justificativa": "Serviço não prestado ao tomador"}), 200)
}

// Consulta, cancelamento e substituição vão no leiaute em que a nota saiu, mesmo com a chave virada depois, nos dois sentidos, também
// quando o envio ficou sem resposta. O emissor simulado, como o real, só atende o documento pelo endereço do leiaute dele.
func TestNFSeLeiaute102SegueANotaEnviada(t *testing.T) {
	for _, enviada := range []string{"1.02", "1.01"} {
		t.Run(enviada, func(t *testing.T) {
			h := setup(t)
			c, _ := h.empresa("NFSe Leiaute Enviado " + enviada)
			x := montarNFSe(t, c)
			em := &emissorFalso{Simulado: &nfse.Simulado{}}
			h.app.NFSe.ComEmissor(em)
			ligarSubstituicao(t, c, true)
			chave := func(ligada bool) {
				t.Helper()
				expect(t, c.do("PUT", "/v1/fiscal/nfse/leiaute-102", map[string]any{"producao": false, "ligada": ligada}), 200)
			}
			xmlDe := func(id string) string {
				t.Helper()
				r := c.do("GET", "/v1/fiscal/nfse/"+id+"/xml", nil)
				expect(t, r, 200)
				return string(r.Body)
			}
			emitir := func(id, status string) {
				t.Helper()
				r := c.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil)
				expect(t, r, 200)
				if r.M()["status"] != status {
					t.Fatalf("emitir: %s", r.Body)
				}
			}
			consultar := func(id string) {
				t.Helper()
				r := c.do("POST", "/v1/fiscal/nfse/"+id+"/consultar", nil)
				expect(t, r, 200)
				if motivo, _ := r.M()["motivo"].(string); r.M()["status"] != "aprovada" || strings.Contains(motivo, "consultar agora") {
					t.Fatalf("consultar: %s", r.Body)
				}
			}
			chave(enviada == "1.02")
			cancelada, trocada, perdidaID := novaNota(t, c, x, competencia102), novaNota(t, c, x, competencia102), novaNota(t, c, x, competencia102)
			emitir(cancelada, "aprovada")
			emitir(trocada, "aprovada")
			em.aposEmitir = perdida
			emitir(perdidaID, "enviando")
			em.aposEmitir = nil

			chave(enviada != "1.02")
			consultar(perdidaID)
			consultar(cancelada)
			r := c.do("POST", "/v1/fiscal/nfse/"+cancelada+"/cancelar", map[string]any{"motivo": 2, "justificativa": "Serviço não prestado ao tomador"})
			expect(t, r, 200)
			if r.M()["status"] != "cancelada" {
				t.Fatalf("cancelar: %s", r.Body)
			}
			substituta := substituirNota(t, c, trocada)
			emitir(substituta, "aprovada")
			if xml := xmlDe(substituta); !strings.Contains(xml, `versao="`+enviada+`"`) {
				t.Fatalf("a substituta sai no leiaute da original (%s): %s", enviada, xml)
			}
		})
	}
}

// No regime normal o 1.02 sem o IBS/CBS é recusado antes do envio (E0855), e a recusa diz como emitir: a nota de teste em homologação
// sai depois de ligar a chave do IBS/CBS.
func TestNFSeLeiaute102RegimeNormalPedeIBSCBS(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("NFSe Leiaute Normal")
	x := montarNFSe(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(map[string]any{"regime": "normal", "apuracao": 0, "info_complementar": ""})), 200)
	expect(t, c.do("PUT", "/v1/fiscal/nfse/leiaute-102", map[string]any{"producao": false, "ligada": true}), 200)
	id := novaNota(t, c, x, map[string]any{"competencia": "2026-12-01", "nbs": "115021000"})
	r := c.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil)
	expect(t, r, 422)
	for _, trecho := range []string{"E0855", "IBS/CBS na NFS-e de produção", "leiaute 1.02"} {
		if !strings.Contains(string(r.Body), trecho) {
			t.Errorf("a recusa não diz %q: %s", trecho, r.Body)
		}
	}
	expect(t, c.do("PUT", "/v1/fiscal/nfse/ibscbs-producao", map[string]any{"ligada": true}), 200)
	r = c.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "aprovada" {
		t.Fatalf("emitir: %s", r.Body)
	}
	xml := c.do("GET", "/v1/fiscal/nfse/"+id+"/xml", nil)
	if !strings.Contains(string(xml.Body), `versao="1.02"`) || !strings.Contains(string(xml.Body), "<IBSCBS>") || !strings.Contains(string(xml.Body), "<cClassTrib>") {
		t.Fatalf("DPS 1.02 com o grupo: %s", xml.Body)
	}
}
