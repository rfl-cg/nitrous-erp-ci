package app_test

import (
	"strings"
	"testing"
)

// X-41: perfil «contribuinte exclusivo de IBS/CBS» por loja, desligado por padrão e isolado por empresa.
func TestFiscalPerfilEmissorExclusivoIBSCBS(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Perfil exclusivo fiscal")
	outra, _ := h.empresa("Perfil normal fiscal")

	perfil := func(cliente *client) map[string]any {
		t.Helper()
		r := cliente.do("GET", "/v1/fiscal/config", nil)
		expect(t, r, 200)
		return r.M()
	}
	if perfil(c)["perfil_emissor"] != "normal" {
		t.Fatal("o padrão do perfil é normal")
	}
	// Valor inválido e perfil sem IBS/CBS em «emitir» são recusados.
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"perfil_emissor": "outro"})), 422)
	r := c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"perfil_emissor": "exclusivo_ibscbs", "crt": 3, "ie": ""}))
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "perfil_emissor") {
		t.Fatalf("erro devia citar o campo: %s", r.Body)
	}
	if perfil(c)["perfil_emissor"] != "normal" {
		t.Fatal("recusa não pode gravar o perfil")
	}
	// Com IBS/CBS em emitir e CNPJ, grava; sem IE não há pendência de IE; a lista oficial de CFOP pendente vira aviso.
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"perfil_emissor": "exclusivo_ibscbs", "crt": 3, "ie": "", "ibscbs_modo": "emitir"})), 200)
	m := perfil(c)
	if m["perfil_emissor"] != "exclusivo_ibscbs" {
		t.Fatalf("perfil não gravado: %v", m["perfil_emissor"])
	}
	if pend, _ := m["pendencias"].([]any); len(pend) > 0 && strings.Contains(strings.Join(anyStrings(pend), "|"), "Inscrição estadual") {
		t.Fatalf("o perfil exclusivo não exige IE: %v", pend)
	}
	if av, _ := m["avisos_perfil"].([]any); len(av) != 1 || !strings.Contains(av[0].(string), "indExcIBSCBS") {
		t.Fatalf("faltou o aviso da lista de CFOP pendente: %v", m["avisos_perfil"])
	}
	// CRT 1 com o perfil, ou trocar o CRT com o perfil ligado, é recusado (422).
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"perfil_emissor": "exclusivo_ibscbs", "crt": 1, "ie": ""})), 422)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 1, "ie": "123456789"})), 422)
	if perfil(c)["perfil_emissor"] != "exclusivo_ibscbs" || perfil(c)["crt"] != float64(3) {
		t.Fatal("recusas não podem alterar a loja")
	}
	// Omitir mantém; outra empresa continua normal (isolamento da coluna).
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"crt": 3, "ie": "", "ibscbs_modo": "emitir"})), 200)
	if perfil(c)["perfil_emissor"] != "exclusivo_ibscbs" {
		t.Fatal("omitir o campo deve manter o perfil")
	}
	if perfil(outra)["perfil_emissor"] != "normal" {
		t.Fatal("o perfil de uma empresa vazou para outra")
	}
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"perfil_emissor": "normal", "crt": 3, "ie": "123456789", "ibscbs_modo": "emitir"})), 200)
	if m := perfil(c); m["perfil_emissor"] != "normal" || m["avisos_perfil"] != nil {
		t.Fatalf("voltar ao normal limpa o perfil e o aviso: %v", m)
	}
}
