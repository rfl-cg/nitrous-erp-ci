package app_test

import (
	"encoding/base64"
	"strings"
	"testing"
)

// A recusa do A1 diz o motivo (senha × arquivo ilegível) sem repetir a senha nem o conteúdo.
func TestFiscalCertificadoMotivoDaRecusa(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado Motivo Certificado")
	montarFiscal(t, c)
	pfx := certificadoA1(t, cnpjLoja, "senha-certa-1")

	r := c.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": base64.StdEncoding.EncodeToString(pfx), "senha": "senha-errada-2"})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "senha não confere") || strings.Contains(string(r.Body), "senha-errada-2") {
		t.Fatalf("senha errada deveria dizer que a senha não confere, sem repeti-la: %s", r.Body)
	}

	r = c.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": base64.StdEncoding.EncodeToString([]byte("isto não é um pfx")), "senha": "qualquer"})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "Não foi possível ler este arquivo como certificado A1") {
		t.Fatalf("arquivo ilegível deveria dizer que o arquivo não foi lido: %s", r.Body)
	}
}

func TestFiscalCertificadoLimiteEnvios(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Limite certificado")
	for i := 0; i < 5; i++ {
		expect(t, c.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": base64.StdEncoding.EncodeToString([]byte("inválido")), "senha": "teste"}), 422)
	}
	r := c.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": base64.StdEncoding.EncodeToString([]byte("inválido")), "senha": "teste"})
	expect(t, r, 429)
	if !strings.Contains(string(r.Body), "Muitos envios de certificado") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	outro, _ := h.empresa("Outro usuário certificado")
	expect(t, outro.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": base64.StdEncoding.EncodeToString([]byte("inválido")), "senha": "teste"}), 422)
}
func TestFiscalCertificadoCNInvalido(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("CN inválido")
	montarFiscal(t, c)
	arquivo := certificadoA1(t, "11111111111111", "teste")
	r := c.do("PUT", "/v1/fiscal/certificado", map[string]any{"arquivo": base64.StdEncoding.EncodeToString(arquivo), "senha": "teste"})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "não contém o CNPJ nem o CPF") {
		t.Fatalf("mensagem: %s", r.Body)
	}
}
