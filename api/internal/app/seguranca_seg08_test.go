package app_test

import (
	"strings"
	"testing"
)

// SEG-08 M1: consultar CNPJ/CEP exige uma permissão de cadastro e tem limite por usuário.
func TestConsultasCNPJCEPExigemPermissaoELimite(t *testing.T) {
	h := setup(t)
	admin, _ := h.empresa("Seg Consultas")
	nada, _ := usuarioNoGrupo(t, h, admin, "Sem consulta", []string{"agenda.ver"})
	expect(t, nada.do("GET", "/v1/consultas/cnpj/11222333000181", nil), 403)
	expect(t, nada.do("GET", "/v1/consultas/cep/44001000", nil), 403)
	cad, _ := usuarioNoGrupo(t, h, admin, "Cadastra clientes", []string{"cadastros.clientes.criar"})
	expect(t, cad.do("GET", "/v1/consultas/cep/44001000", nil), 200)
	expect(t, cad.do("GET", "/v1/consultas/cnpj/11222333000181", nil), 200)
	// limite por usuário (30 por minuto): o administrador não é afetado pelo gasto do outro
	for i := 0; i < 28; i++ {
		expect(t, cad.do("GET", "/v1/consultas/cep/44001000", nil), 200)
	}
	r := cad.do("GET", "/v1/consultas/cep/44001000", nil)
	expect(t, r, 429)
	if r.Header.Get("Retry-After") == "" {
		t.Error("429 sem Retry-After")
	}
	expect(t, admin.do("GET", "/v1/consultas/cep/44001000", nil), 200)
}

// SEG-08 L1/L2: anexo que não é imagem nem PDF baixa como arquivo, com nosniff e CSP; nome sem aspas injetadas.
func TestAnexoNaoServeHTMLInline(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Seg Anexo")
	r := c.do("POST", "/v1/clientes", clientePJ("38392730000158", "Com Anexo"))
	expect(t, r, 201)
	id := r.M()["id"].(string)
	r = c.upload("/v1/anexos?entidade=cliente&entidade_id="+id, `x".html`, []byte("<html><script>alert(1)</script></html>"))
	expect(t, r, 201)
	aid := r.M()["id"].(string)
	r = c.do("GET", "/v1/anexos/"+aid, nil)
	expect(t, r, 200)
	if d := r.Header.Get("Content-Disposition"); !strings.HasPrefix(d, "attachment;") || strings.Contains(d, `x"`) {
		t.Errorf("Content-Disposition: %q", d)
	}
	if r.Header.Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(r.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("cabeçalhos de proteção ausentes: %v", r.Header)
	}
	if ct := r.Header.Get("Content-Type"); strings.Contains(ct, "html") {
		t.Errorf("Content-Type: %q", ct)
	}
	// PNG segue abrindo no navegador (prévia)
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89")
	r = c.upload("/v1/anexos?entidade=cliente&entidade_id="+id, "foto.png", png)
	expect(t, r, 201)
	r = c.do("GET", "/v1/anexos/"+r.M()["id"].(string), nil)
	if d := r.Header.Get("Content-Disposition"); !strings.HasPrefix(d, "inline;") || r.Header.Get("Content-Type") != "image/png" {
		t.Errorf("PNG: %q %q", d, r.Header.Get("Content-Type"))
	}
}
