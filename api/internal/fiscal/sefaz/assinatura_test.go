package sefaz

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/beevik/etree"
	"nitrous/api/internal/fiscal"
)

func nfeAssinada(t *testing.T, c *Cliente) []byte {
	t.Helper()
	b, _, err := c.AssinarNota(notaTeste())
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func exigeFalha(t *testing.T, err error, trecho string) {
	t.Helper()
	if !errors.Is(err, ErrAssinatura) || !strings.Contains(err.Error(), trecho) {
		t.Fatalf("esperava ErrAssinatura com %q, veio: %v", trecho, err)
	}
}

// X-18: a assinatura gerada confere; mudar UM byte do infNFe depois de assinar derruba a verificação.
func TestVerificarAssinaturaAdulteracao(t *testing.T) {
	c, _ := clienteOficial(t, 55, ConfigNFCe{})
	folha := c.cfg.Certificado.Folha()
	b := nfeAssinada(t, c)
	if err := VerificarAssinatura(b, "infNFe", folha); err != nil {
		t.Fatalf("assinatura recém-gerada não confere: %v", err)
	}
	if err := VerificarAssinatura(b, "infNFe", nil); err != nil {
		t.Fatalf("sem certificado esperado deveria usar o embutido: %v", err)
	}
	// Um byte do infNFe: PRODUTO TESTE → PRODUTO TESTF.
	adulterado := bytes.Replace(b, []byte("PRODUTO TESTE"), []byte("PRODUTO TESTF"), 1)
	if bytes.Equal(adulterado, b) {
		t.Fatal("o teste não alterou nada")
	}
	exigeFalha(t, VerificarAssinatura(adulterado, "infNFe", folha), "digest")
	// Valor do total.
	exigeFalha(t, VerificarAssinatura(bytes.Replace(b, []byte("<vNF>10.00</vNF>"), []byte("<vNF>11.00</vNF>"), 1), "infNFe", folha), "digest")
	// SignatureValue (um caractere trocado) e SignedInfo (DigestValue forjado junto com o conteúdo) quebram o RSA.
	d := etree.NewDocument()
	_ = d.ReadFromBytes(b)
	sv := d.FindElement("//SignatureValue")
	t1 := sv.Text()
	if t1[0] == 'A' {
		sv.SetText("B" + t1[1:])
	} else {
		sv.SetText("A" + t1[1:])
	}
	adSV, _ := d.WriteToBytes()
	exigeFalha(t, VerificarAssinatura(adSV, "infNFe", folha), "RSA")
	// Digest recalculado para o conteúdo novo, mas sem refazer o RSA: o SignedInfo mudou.
	d = etree.NewDocument()
	_ = d.ReadFromBytes(b)
	d.FindElement("//DigestValue").SetText("AAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	forjado, _ := d.WriteToBytes()
	exigeFalha(t, VerificarAssinatura(forjado, "infNFe", folha), "digest")
}

func TestVerificarAssinaturaEstruturaECertificado(t *testing.T) {
	c, _ := clienteOficial(t, 55, ConfigNFCe{})
	folha := c.cfg.Certificado.Folha()
	b := nfeAssinada(t, c)
	// Outro A1 (a assinatura é válida, mas não é a da loja).
	outro := certificadoTeste(t)
	exigeFalha(t, VerificarAssinatura(b, "infNFe", outro.Folha()), "A1 da loja")
	// Sem Signature.
	d := etree.NewDocument()
	_ = d.ReadFromBytes(b)
	d.Root().RemoveChild(d.FindElement("//Signature"))
	sem, _ := d.WriteToBytes()
	exigeFalha(t, VerificarAssinatura(sem, "infNFe", folha), "0")
	// Duas Signature.
	d = etree.NewDocument()
	_ = d.ReadFromBytes(b)
	d.Root().AddChild(d.FindElement("//Signature").Copy())
	duas, _ := d.WriteToBytes()
	exigeFalha(t, VerificarAssinatura(duas, "infNFe", folha), "2")
	// Referência para outro Id.
	exigeFalha(t, VerificarAssinatura(bytes.Replace(b, []byte(`URI="#NFe`), []byte(`URI="#XFe`), 1), "infNFe", folha), "não referencia")
	// Algoritmo diferente.
	exigeFalha(t, VerificarAssinatura(bytes.Replace(b, []byte("#rsa-sha1"), []byte("#rsa-sha256"), 1), "infNFe", folha), "RSA-SHA1")
	// XML ilegível e elemento ausente.
	exigeFalha(t, VerificarAssinatura([]byte("<NFe"), "infNFe", folha), "ilegível")
	exigeFalha(t, VerificarAssinatura(b, "infEvento", folha), "esperava um infEvento")
}

// O lote enviNFe e o nfeProc final carregam o mesmo NFe: a assinatura vale dentro deles, e a adulteração dentro deles é pega.
func TestVerificarAssinaturaEnvelopeENfeProc(t *testing.T) {
	c, _ := clienteOficial(t, 55, ConfigNFCe{})
	folha := c.cfg.Certificado.Folha()
	b := nfeAssinada(t, c)
	nd := etree.NewDocument()
	_ = nd.ReadFromBytes(b)

	lote := requisicao("enviNFe")
	tag(lote.Root(), "idLote", "1")
	tag(lote.Root(), "indSinc", "1")
	lote.Root().AddChild(nd.Root().Copy())
	bl, _ := lote.WriteToBytes()
	if err := VerificarAssinatura(bl, "infNFe", folha); err != nil {
		t.Fatalf("enviNFe: %v", err)
	}
	exigeFalha(t, VerificarAssinatura(bytes.Replace(bl, []byte("PRODUTO TESTE"), []byte("PRODUTO TESTF"), 1), "infNFe", folha), "digest")

	proc := requisicao("nfeProc")
	proc.Root().AddChild(nd.Root().Copy())
	prot := etree.NewElement("protNFe")
	tag(prot.CreateElement("infProt"), "nProt", "135260000000001")
	proc.Root().AddChild(prot)
	bp, _ := proc.WriteToBytes()
	if err := VerificarAssinatura(bp, "infNFe", folha); err != nil {
		t.Fatalf("nfeProc: %v", err)
	}
	exigeFalha(t, VerificarAssinatura(bytes.Replace(bp, []byte("<vNF>10.00</vNF>"), []byte("<vNF>10.01</vNF>"), 1), "infNFe", folha), "digest")
}

// NFC-e: o suplemento (infNFeSupl) entra depois da assinatura e fica fora do infNFe: a assinatura continua válida.
func TestVerificarAssinaturaNFCeComSuplemento(t *testing.T) {
	c, _ := clienteOficial(t, 65, ConfigNFCe{IDToken: 1, CSC: "ABCDEF123456", URLConsulta: "https://www.sefaz.exemplo.test/nfce/consulta"})
	n := notaTeste()
	n.Modelo, n.Emitente.CRT = 65, 1
	n.Destinatario = nil
	n.Itens[0].PIS, n.Itens[0].COFINS = fiscal.Contribuicao{CST: "49", Base: "0.00", Aliquota: "0.0000", Valor: "0.00"}, fiscal.Contribuicao{CST: "49", Base: "0.00", Aliquota: "0.0000", Valor: "0.00"}
	b, _, err := c.AssinarNota(n)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(b, []byte("<infNFeSupl>")) {
		t.Fatal("sem suplemento")
	}
	if err := VerificarAssinatura(b, "infNFe", c.cfg.Certificado.Folha()); err != nil {
		t.Fatal(err)
	}
	exigeFalha(t, VerificarAssinatura(bytes.Replace(b, []byte("<cProd>1</cProd>"), []byte("<cProd>2</cProd>"), 1), "infNFe", c.cfg.Certificado.Folha()), "digest")
}

// Eventos e inutilização também passam pela autoverificação dentro de Assinar.
func TestVerificarAssinaturaEventoEInutilizacao(t *testing.T) {
	cert := certificadoTeste(t)
	for _, caso := range []struct{ raiz, inf, id string }{
		{"evento", "infEvento", "ID1101113526111234567800019555001000000123112345678801"},
		{"inutNFe", "infInut", "ID35261234567800019555001000000001000000001"},
	} {
		d := etree.NewDocument()
		r := d.CreateElement(caso.raiz)
		r.CreateAttr("xmlns", namespace)
		r.CreateAttr("versao", "1.00")
		i := r.CreateElement(caso.inf)
		i.CreateAttr("Id", caso.id)
		tag(i, "xJust", "Justificativa de teste sem valor fiscal")
		b, _ := d.WriteToBytes()
		b, err := cert.Assinar(b, caso.inf)
		if err != nil {
			t.Fatalf("%s: %v", caso.raiz, err)
		}
		if err = VerificarAssinatura(b, caso.inf, cert.Folha()); err != nil {
			t.Fatalf("%s: %v", caso.raiz, err)
		}
		exigeFalha(t, VerificarAssinatura(bytes.Replace(b, []byte("Justificativa de teste"), []byte("Justificativa de teste!"), 1), caso.inf, cert.Folha()), "digest")
	}
}

// Revisão X-18: o XML guardado (NFC-e offline, ou assinado antes da renovação do A1) é transmitido mesmo que o certificado
// atual da loja seja outro; a verificação no envio é só digest + RSA e a identidade fica em Certificado.Assinar.
func TestAutorizarXMLNaoExigeIdentidadeDoA1Atual(t *testing.T) {
	antigo, _ := clienteOficial(t, 55, ConfigNFCe{})
	xml, chave, err := antigo.AssinarNota(notaTeste())
	if err != nil {
		t.Fatal(err)
	}
	var enviado atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		enviado.Add(1)
		fmt.Fprint(w, `<soap12:Envelope xmlns:soap12="http://www.w3.org/2003/05/soap-envelope"><soap12:Body><retEnviNFe xmlns="`+namespace+`"><protNFe><infProt><cStat>100</cStat><xMotivo>Autorizado</xMotivo><chNFe>`+chave+`</chNFe><nProt>135260000000001</nProt></infProt></protNFe></retEnviNFe></soap12:Body></soap12:Envelope>`)
	}))
	t.Cleanup(srv.Close)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	urls := map[string]string{}
	for s := range servicos {
		urls[s] = srv.URL
	}
	// Cliente com OUTRO A1 (renovado): o XML do A1 anterior tem de seguir para a SEFAZ.
	novo, err := Novo(Config{UF: "SP", Modelo: 55, Ambiente: fiscal.Homologacao, Certificado: certificadoTeste(t), DiretorioSchemas: esquemasOficiais(t), Raizes: roots, URLs: urls})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(novo.Close)
	r, err := novo.AutorizarXML(context.Background(), notaTeste(), xml, chave)
	if errors.Is(err, ErrAssinatura) || err != nil {
		t.Fatalf("XML assinado com o A1 anterior não deveria falhar na verificação local: %v", err)
	}
	if enviado.Load() != 1 || !r.Autorizada() || r.Protocolo == "" {
		t.Fatalf("o XML não chegou à SEFAZ ou o retorno veio incompleto: envios=%d retorno=%+v", enviado.Load(), r)
	}
	// O nfeProc devolvido traz o NFe com a assinatura original (confere por digest + RSA) e o protocolo.
	if err = VerificarAssinatura(r.XMLAutorizado, "infNFe", nil); err != nil {
		t.Fatalf("nfeProc autorizado com assinatura inválida: %v", err)
	}
	if !strings.Contains(string(r.XMLAutorizado), "<nProt>135260000000001</nProt>") {
		t.Fatal("nfeProc sem o protocolo")
	}
	// A identidade continua conferida onde a assinatura nasce: Assinar recusa a chave que não é a do A1 da loja.
	exigeFalha(t, VerificarAssinatura(xml, "infNFe", novo.cfg.Certificado.Folha()), "A1 da loja")

	// Adulteração depois de assinar continua barrando o envio: nada chega à SEFAZ.
	ruim := bytes.Replace(xml, []byte("<vNF>10.00</vNF>"), []byte("<vNF>11.00</vNF>"), 1)
	if _, err = novo.AutorizarXML(context.Background(), notaTeste(), ruim, chave); !errors.Is(err, ErrAssinatura) || enviado.Load() != 1 {
		t.Fatalf("XML adulterado deveria falhar antes do envio: %v (envios=%d)", err, enviado.Load())
	}
}
