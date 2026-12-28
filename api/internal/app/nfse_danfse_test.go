package app_test

import (
	"regexp"
	"strings"
	"testing"
)

// X-21: o DANFSe sai do XML autorizado (NT 008 v1.02): título v1.02, QR da consulta pública nacional com a chave, marca d'água de
// homologação e, depois do cancelamento, «CANCELADA» e a data na situação; sem script nem on*= (a CSP do app bloqueia).
func TestDANFSeDoXMLAutorizado(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado DANFSe XML")
	x := montarNFSe(t, c)
	id := novaNota(t, c, x, map[string]any{"informacoes": "Pedido 55 do tomador"})
	r := c.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil)
	expect(t, r, 200)
	chave := r.M()["chave"].(string)

	r = c.do("GET", "/v1/fiscal/nfse/"+id+"/danfse", nil)
	expect(t, r, 200)
	d := string(r.Body)
	for _, s := range []string{"DANFSe v1.02", "Documento Auxiliar da NFS-e", "<svg ", "https://www.nfse.gov.br/ConsultaPublica/?tpc=1&amp;chave=" + chave,
		`aria-hidden="true">SEM VALOR FISCAL</div>`, "NFS-e SEM VALIDADE JURÍDICA", "NFS-e Regular", "Comercial Serra Ltda", "Pedido 55 do tomador",
		"Totais aproximados dos Tributos", "@page{size:A4"} {
		if !strings.Contains(d, s) {
			t.Errorf("o DANFSe não tem %q", s)
		}
	}
	if strings.Contains(d, "<script") || regexp.MustCompile(`(?i)\son\w+\s*=`).MatchString(d) {
		t.Fatal("o DANFSe não pode ter script nem manipulador inline")
	}

	r = c.do("POST", "/v1/fiscal/nfse/"+id+"/cancelar", map[string]any{"motivo": 2, "justificativa": "Serviço não prestado ao tomador"})
	expect(t, r, 200)
	r = c.do("GET", "/v1/fiscal/nfse/"+id+"/danfse", nil)
	expect(t, r, 200)
	d = string(r.Body)
	if !strings.Contains(d, `aria-hidden="true">CANCELADA</div>`) || strings.Contains(d, ">SEM VALOR FISCAL</div>") || !regexp.MustCompile(`NFS-e Cancelada em \d{2}/\d{2}/\d{4} \d{2}:\d{2}`).MatchString(d) {
		t.Fatalf("depois de cancelar a marca é CANCELADA: %.400s", d)
	}
}
