package sefaz

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"github.com/beevik/etree"
	"io"
	"net/http"
	"net/http/httptest"
	"nitrous/api/internal/fiscal"
	"strings"
	"testing"
	"time"
)

func TestDestinatarioNacionalTLS(t *testing.T) {
	cert := certificadoTeste(t)
	pool := x509.NewCertPool()
	pool.AddCert(cert.folha)
	chave, _, _ := GerarChave(notaTeste())
	tipo := ""
	distribuir := false
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 {
			t.Error("sem autenticação A1")
		}
		b, _ := io.ReadAll(r.Body)
		if !distribuir && (!strings.Contains(r.Header.Get("Content-Type"), "/wsdl/NFeRecepcaoEvento4/nfeRecepcaoEvento") || bytes.Contains(b, []byte("nfeCabecMsg"))) {
			t.Error("Manifestação não usa o contrato nacional 4.00")
		}
		d := etree.NewDocument()
		if err := d.ReadFromBytes(b); err != nil {
			t.Error(err)
			return
		}
		if distribuir {
			if !strings.Contains(string(b), "<nfeDistDFeInteresse") || !strings.Contains(string(b), "<ultNSU>000000000000000</ultNSU>") {
				t.Error(string(b))
			}
			var zipped bytes.Buffer
			gz := gzip.NewWriter(&zipped)
			gz.Write([]byte(`<resNFe><chNFe>` + chave + `</chNFe></resNFe>`))
			gz.Close()
			fmt.Fprintf(w, `<retDistDFeInt><cStat>138</cStat><ultNSU>000000000000001</ultNSU><maxNSU>000000000000001</maxNSU><loteDistDFeInt><docZip NSU="000000000000001" schema="resNFe_v1.01.xsd">%s</docZip></loteDistDFeInt></retDistDFeInt>`, base64.StdEncoding.EncodeToString(zipped.Bytes()))
			return
		}
		evento := find(d.Root(), "evento")
		if evento == nil {
			t.Error("evento ausente")
			return
		}
		doc := etree.NewDocument()
		doc.SetRoot(evento.Copy())
		signed, _ := doc.WriteToBytes()
		verificar(t, signed, cert)
		if texto(find(evento, "infEvento"), "cOrgao") != "91" || texto(find(evento, "infEvento"), "CNPJ") != "11222333000181" || find(evento, "tpEvento").Text() != tipo {
			t.Error(string(b))
		}
		fmt.Fprintf(w, `<retEvento><infEvento><cStat>135</cStat><chNFe>%s</chNFe><tpEvento>%s</tpEvento><nSeqEvento>1</nSeqEvento><nProt>135260000000001</nProt></infEvento></retEvento>`, chave, tipo)
	}))
	srv.TLS = &tls.Config{ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool, MinVersion: tls.VersionTLS12}
	srv.StartTLS()
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	cli, err := Novo(Config{UF: "BA", Modelo: 55, Ambiente: 2, Certificado: cert, DiretorioSchemas: schemasTeste(t), Raizes: roots, URLs: map[string]string{"Manifestacao": srv.URL, "Distribuicao": srv.URL}})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	for _, tipo = range []string{"210210", "210200", "210220", "210240"} {
		r, err := cli.Manifestar(context.Background(), fiscal.Evento{Chave: chave, CNPJ: "11222333000181", Sequencia: 1, Data: time.Now(), Justificativa: "Mercadoria recusada na entrega"}, tipo)
		if err != nil || r.CStat != 135 || r.Protocolo == "" {
			t.Fatalf("%s: %+v %v", tipo, r, err)
		}
	}
	distribuir = true
	r, err := cli.Distribuir(context.Background(), "11222333000181", "000000000000000")
	if err != nil || len(r.Documentos) != 1 || !bytes.Contains(r.Documentos[0].XML, []byte(chave)) {
		t.Fatalf("distribuição: %+v %v", r, err)
	}
}

// X-09d: a distribuição por chave pede consChNFe (sem NSU), com A1, e devolve o nfeProc descompactado.
func TestBaixarXMLPorChave(t *testing.T) {
	cert := certificadoTeste(t)
	pool := x509.NewCertPool()
	pool.AddCert(cert.folha)
	chave, _, _ := GerarChave(notaTeste())
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 {
			t.Error("sem autenticação A1")
		}
		b, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(b), "<nfeDistDFeInteresse") || !strings.Contains(string(b), "<consChNFe><chNFe>"+chave+"</chNFe></consChNFe>") || strings.Contains(string(b), "distNSU") ||
			!strings.Contains(string(b), "<CNPJ>11222333000181</CNPJ>") {
			t.Error(string(b))
		}
		var zipped bytes.Buffer
		gz := gzip.NewWriter(&zipped)
		gz.Write([]byte(`<nfeProc xmlns="http://www.portalfiscal.inf.br/nfe"><NFe><infNFe Id="NFe` + chave + `"/></NFe></nfeProc>`))
		gz.Close()
		fmt.Fprintf(w, `<retDistDFeInt><cStat>138</cStat><xMotivo>Documento localizado</xMotivo><ultNSU>000000000000000</ultNSU><maxNSU>000000000000000</maxNSU><loteDistDFeInt><docZip NSU="000000000000007" schema="procNFe_v4.00.xsd">%s</docZip></loteDistDFeInt></retDistDFeInt>`, base64.StdEncoding.EncodeToString(zipped.Bytes()))
	}))
	srv.TLS = &tls.Config{ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool, MinVersion: tls.VersionTLS12}
	srv.StartTLS()
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	cli, err := Novo(Config{UF: "BA", Modelo: 55, Ambiente: 2, Certificado: cert, DiretorioSchemas: schemasTeste(t), Raizes: roots, URLs: map[string]string{"Distribuicao": srv.URL}})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	r, err := cli.BaixarXMLPorChave(context.Background(), "11222333000181", chave)
	if err != nil || r.CStat != 138 || len(r.Documentos) != 1 || r.Documentos[0].Schema != "procNFe_v4.00.xsd" || !bytes.Contains(r.Documentos[0].XML, []byte(chave)) {
		t.Fatalf("baixar por chave: %+v %v", r, err)
	}
	if _, err := cli.BaixarXMLPorChave(context.Background(), "11222333000181", "123"); err == nil {
		t.Fatal("chave inválida não vai à SEFAZ")
	}
	if _, err := cli.BaixarXMLPorChave(context.Background(), "123", chave); err == nil {
		t.Fatal("CNPJ inválido não vai à SEFAZ")
	}
}
