package sefaz

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"nitrous/api/internal/fiscal"
)

func TestConsultaCadastroSOAP(t *testing.T) {
	for _, tt := range []struct {
		nome       string
		chave      ConsultaCadastroChave
		cstat      int
		cadastros  string
		quantidade int
	}{
		{"múltiplas inscrições", ConsultaCadastroChave{UF: "BA", CNPJ: "12ABC34501DE35"}, 112,
			`<infCad><IE>123456789</IE><CNPJ>12ABC34501DE35</CNPJ><cSit>1</cSit></infCad>
			<infCad><IE>987654321</IE><CNPJ>12ABC34501DE35</CNPJ><cSit>0</cSit></infCad>
			<infCad><IE>123456789</IE><CNPJ>47960950000121</CNPJ><cSit>1</cSit></infCad>`, 2},
		{"IE não encontrada", ConsultaCadastroChave{UF: "BA", IE: "123456789"}, 261, "", 0},
		{"serviço indisponível", ConsultaCadastroChave{UF: "BA", CNPJ: "47960950000121"}, 108, "", 0},
	} {
		t.Run(tt.nome, func(t *testing.T) {
			srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if len(r.TLS.PeerCertificates) == 0 {
					t.Error("A1 ausente no TLS")
				}
				ns := namespace + "/wsdl/CadConsultaCadastro4"
				if !strings.Contains(r.Header.Get("Content-Type"), ns+"/consultaCadastro") {
					t.Error("ação SOAP incorreta")
				}
				xml := string(lerCorpo(r))
				if !strings.Contains(xml, `<nfeDadosMsg xmlns="`+ns+`">`) || !strings.Contains(xml, "<UF>BA</UF>") {
					t.Error("envelope ou UF incorretos")
				}
				tag, valor := "CNPJ", tt.chave.CNPJ
				if valor == "" {
					tag, valor = "IE", tt.chave.IE
				}
				if !strings.Contains(xml, "<"+tag+">"+valor+"</"+tag+">") {
					t.Error("chave ausente no XML")
				}
				fmt.Fprintf(w, `<soap:Envelope xmlns:soap="http://www.w3.org/2003/05/soap-envelope"><soap:Body><retConsCad xmlns="%s"><infCons><cStat>%d</cStat><UF>BA</UF>%s</infCons></retConsCad></soap:Body></soap:Envelope>`, namespace, tt.cstat, tt.cadastros)
			}))
			srv.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert}
			srv.StartTLS()
			t.Cleanup(srv.Close)
			roots := x509.NewCertPool()
			roots.AddCert(srv.Certificate())
			c, err := Novo(Config{UF: "BA", Modelo: 55, Ambiente: fiscal.Homologacao, Certificado: certificadoTeste(t), Raizes: roots, URLs: map[string]string{"ConsultaCadastro": srv.URL}})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(c.Close)
			res, err := c.ConsultarCadastro(context.Background(), tt.chave)
			if err != nil || res.CStat != tt.cstat || len(res.Inscricoes) != tt.quantidade {
				t.Fatalf("retorno=%+v, erro=%v", res, err)
			}
			if tt.quantidade == 2 && (res.Inscricoes[0] != (CadastroICMS{IE: "123456789", Situacao: "1"}) ||
				res.Inscricoes[1] != (CadastroICMS{IE: "987654321", Situacao: "0"})) {
				t.Fatalf("inscrições incorretas: %+v", res.Inscricoes)
			}
		})
	}
}

func TestConsultaCadastroURLs(t *testing.T) {
	for _, amb := range []fiscal.Ambiente{fiscal.Producao, fiscal.Homologacao} {
		for _, uf := range []string{"AM", "BA", "GO", "MG", "MS", "MT", "PE", "PR", "RS", "SP", "AC", "ES", "RN", "PB", "SC"} {
			if u, err := URLServico(uf, amb, 55, "ConsultaCadastro", ""); err != nil || !strings.Contains(strings.ToLower(u), "cadconsultacadastro4") {
				t.Errorf("UF %s, ambiente %d: %q, %v", uf, amb, u, err)
			}
		}
		for _, uf := range []string{"AL", "MA", "RJ"} {
			if _, err := URLServico(uf, amb, 55, "ConsultaCadastro", ""); err == nil {
				t.Errorf("UF %s roteada para consulta sem endpoint publicado", uf)
			}
		}
	}
}
