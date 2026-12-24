package sefaz

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"fmt"
	"github.com/beevik/etree"
	dsig "github.com/russellhaering/goxmldsig"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"nitrous/api/internal/fiscal"
	"software.sslmate.com/src/go-pkcs12"
	"strings"
	"testing"
	"time"
)

func notaTeste() fiscal.Nota {
	end := fiscal.Endereco{Logradouro: "Rua de Teste", Numero: "1", Bairro: "Centro", CodigoMunicipio: "3550308", Municipio: "SAO PAULO", UF: "SP", CEP: "01001000"}
	return fiscal.Nota{Modelo: 55, Serie: 1, Numero: 123, Ambiente: fiscal.Homologacao, UF: "SP", CodigoMunicipio: "3550308", NaturezaOperacao: "VENDA", Emissao: time.Date(2026, 11, 8, 12, 0, 0, 0, time.FixedZone("BRT", -10800)), TipoEmissao: 1, TipoOperacao: 1, Destino: 1, Finalidade: 1, ConsumidorFinal: 1, Presenca: 1, IndIntermed: intPtr(0), CodigoNumerico: "12345678", Emitente: fiscal.Emitente{CNPJ: "12345678000195", IE: "123456789", Nome: "EMPRESA DE TESTE", CRT: 1, Endereco: end}, Destinatario: &fiscal.Destinatario{Documento: "12345678909", Nome: "DESTINATARIO TESTE", IndicadorIE: 9, Endereco: &end}, Itens: []fiscal.Item{{Codigo: "1", Descricao: "PRODUTO TESTE", NCM: "61091000", CFOP: "5102", Unidade: "UN", Quantidade: "1.0000", ValorUnitario: "10.0000000000", ValorTotal: "10.00", ICMS: fiscal.ICMS{CSOSN: "102"}, PIS: fiscal.Contribuicao{CST: "07"}, COFINS: fiscal.Contribuicao{CST: "07"}}}, Totais: fiscal.Totais{Produtos: "10.00", Nota: "10.00"}, Pagamentos: []fiscal.Pagamento{{Meio: "01", Valor: "10.00"}}, Transporte: fiscal.Transporte{ModalidadeFrete: 9}}
}
func certificadoTeste(t testing.TB) *Certificado {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "teste.nitrous.test"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}, IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pfx, err := pkcs12.Modern.Encode(key, cert, nil, "senha-teste")
	if err != nil {
		t.Fatal(err)
	}
	c, err := CarregarA1(pfx, "senha-teste")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = CarregarA1(pfx, "senha-incorreta"); err == nil {
		t.Fatal("aceitou senha incorreta")
	}
	return c
}
func TestChave(t *testing.T) {
	n := notaTeste()
	k, cn, err := GerarChave(n)
	if err != nil {
		t.Fatal(err)
	}
	if cn != "12345678" || k != "35261112345678000195550010000001231123456788" {
		t.Fatalf("chave inesperada %s", k)
	}
	if err = ValidarChave(k); err != nil {
		t.Fatal(err)
	}
	if ValidarChave(k[:43]+"0") == nil {
		t.Fatal("aceitou DV incorreto")
	}
	n.CodigoNumerico = ""
	k2, cn, err := GerarChave(n)
	if err != nil || len(cn) != 8 || ValidarChave(k2) != nil {
		t.Fatal(k2, err)
	}
}
func TestXMLRegimes(t *testing.T) {
	for _, cod := range []string{"102", "500", "00", "60"} {
		t.Run(cod, func(t *testing.T) {
			n := notaTeste()
			if len(cod) == 3 {
				n.Itens[0].ICMS.CSOSN = cod
			} else {
				n.Emitente.CRT = 3
				n.Itens[0].ICMS = fiscal.ICMS{CST: cod, Base: "10.00", Aliquota: "18.00", Valor: "1.80"}
				if cod == "00" {
					n.Totais.BaseICMS, n.Totais.ICMS = "10.00", "1.80"
				}
			}
			b, _, err := GerarXML(n)
			if err != nil {
				t.Fatal(err)
			}
			d := etree.NewDocument()
			if err = d.ReadFromBytes(b); err != nil {
				t.Fatal(err)
			}
			if find(d.Root(), "ICMS") == nil || find(d.Root(), "ICMSTot") == nil {
				t.Fatal("grupos ausentes")
			}
			if strings.Contains(string(b), "DESTINATARIO TESTE") {
				t.Fatal("nome de homologação ausente")
			}
		})
	}
	n := notaTeste()
	n.Itens[0].ValorTotal = "NaN"
	if _, _, err := GerarXML(n); err == nil {
		t.Fatal("aceitou valor inválido")
	}
	n = notaTeste()
	n.Itens[0].ICMS.CSOSN = "999"
	if _, _, err := GerarXML(n); err == nil {
		t.Fatal("aceitou grupo não implementado")
	}
}
func TestQRCode(t *testing.T) {
	n := notaTeste()
	n.Modelo = 65
	k, _, _ := GerarChave(n)
	cfg := ConfigNFCe{IDToken: 1, CSC: "SEGREDO-TESTE", URLQRCode: "https://consulta.nitrous.test/qr"}
	q, err := QRCode(k, n.Ambiente, cfg)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(q)
	p := k + "|2|2|1"
	h := sha1.Sum([]byte(p + cfg.CSC))
	if u.Query().Get("p") != fmt.Sprintf("%s|%X", p, h) {
		t.Fatal(q)
	}
	if strings.Contains(q, cfg.CSC) {
		t.Fatal("CSC exposto")
	}
	n.TipoEmissao = 9
	k, _, _ = GerarChave(n)
	if _, err = QRCode(k, n.Ambiente, cfg); err == nil {
		t.Fatal("aceitou offline")
	}
}

// Verificação independente: XMLDSig da NF-e referencia um filho da raiz,
// formato que o validador enveloped de goxmldsig não aceita diretamente.
func assinaturaValida(xml []byte, c *Certificado) error {
	d := etree.NewDocument()
	if err := d.ReadFromBytes(xml); err != nil {
		return err
	}
	sig := find(d.Root(), "Signature")
	if sig == nil {
		return fmt.Errorf("assinatura ausente")
	}
	si := sig.FindElement("SignedInfo")
	ref := si.FindElement("Reference")
	id := strings.TrimPrefix(ref.SelectAttrValue("URI", ""), "#")
	var alvo *etree.Element
	for _, e := range d.Root().ChildElements() {
		if e.SelectAttrValue("Id", "") == id {
			alvo = e
		}
	}
	if alvo == nil {
		return fmt.Errorf("referência inválida")
	}
	can := dsig.MakeC14N10RecCanonicalizer()
	b, err := can.Canonicalize(alvo)
	if err != nil {
		return err
	}
	h := sha1.Sum(b)
	if base64.StdEncoding.EncodeToString(h[:]) != texto(ref, "DigestValue") {
		return fmt.Errorf("digest divergente")
	}
	b, err = can.Canonicalize(si)
	if err != nil {
		return err
	}
	h = sha1.Sum(b)
	signature, err := base64.StdEncoding.DecodeString(texto(sig, "SignatureValue"))
	if err != nil {
		return err
	}
	return rsa.VerifyPKCS1v15(&c.chave.PublicKey, crypto.SHA1, h[:], signature)
}
func verificar(t *testing.T, xml []byte, c *Certificado) {
	t.Helper()
	if err := assinaturaValida(xml, c); err != nil {
		t.Fatal(err)
	}
}
func TestAssinatura(t *testing.T) {
	c := certificadoTeste(t)
	xml, _, _ := GerarXML(notaTeste())
	b, err := c.Assinar(xml, "infNFe")
	if err != nil {
		t.Fatal(err)
	}
	verificar(t, b, c)
	if !strings.Contains(string(b), "rsa-sha1") || !strings.Contains(string(b), "REC-xml-c14n-20010315") {
		t.Fatal("algoritmos incorretos")
	}
	d := etree.NewDocument()
	_ = d.ReadFromBytes(b)
	find(d.Root(), "xProd").SetText("ADULTERADO")
	b, _ = d.WriteToBytes()
	if err = assinaturaValida(b, c); err == nil {
		t.Fatal("assinatura aceitou adulteração")
	}
}

func TestClienteTLSMutuo(t *testing.T) {
	c := certificadoTeste(t)
	pool := x509.NewCertPool()
	pool.AddCert(c.folha)
	codigo := 100
	chave, _, _ := GerarChave(notaTeste())
	chamadas := 0
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 {
			t.Error("cliente não autenticado")
		}
		chamadas++
		b, _ := io.ReadAll(r.Body)
		if !strings.Contains(r.Header.Get("Content-Type"), "application/soap+xml") {
			t.Error("não é SOAP 1.2")
		}
		d := etree.NewDocument()
		if err := d.ReadFromBytes(b); err != nil {
			t.Error(err)
			return
		}
		raiz := d.Root()
		res := ""
		switch {
		case find(raiz, "enviNFe") != nil:
			if texto(find(raiz, "enviNFe"), "indSinc") != "1" {
				t.Error("lote não síncrono")
			}
			nf := find(raiz, "NFe").Copy()
			doc := etree.NewDocument()
			doc.SetRoot(nf)
			xml, _ := doc.WriteToBytes()
			verificar(t, xml, c)
			res = fmt.Sprintf(`<retEnviNFe xmlns="%s" versao="4.00"><cStat>104</cStat><xMotivo>Lote processado</xMotivo><protNFe versao="4.00"><infProt><cStat>%d</cStat><xMotivo>Resultado de teste</xMotivo><chNFe>%s</chNFe><nProt>135260000000001</nProt></infProt></protNFe></retEnviNFe>`, namespace, codigo, chave)
		case find(raiz, "evento") != nil:
			ev := find(raiz, "evento").Copy()
			doc := etree.NewDocument()
			doc.SetRoot(ev)
			xml, _ := doc.WriteToBytes()
			verificar(t, xml, c)
			res = `<retEnvEvento><cStat>128</cStat><retEvento><infEvento><cStat>135</cStat><xMotivo>Evento registrado</xMotivo><nProt>135260000000002</nProt></infEvento></retEvento></retEnvEvento>`
		case find(raiz, "inutNFe") != nil:
			ev := find(raiz, "inutNFe").Copy()
			doc := etree.NewDocument()
			doc.SetRoot(ev)
			xml, _ := doc.WriteToBytes()
			verificar(t, xml, c)
			res = `<retInutNFe><infInut><cStat>102</cStat><xMotivo>Inutilização homologada</xMotivo><nProt>135260000000003</nProt></infInut></retInutNFe>`
		case find(raiz, "consStatServ") != nil:
			res = `<retConsStatServ><cStat>107</cStat><xMotivo>Serviço em operação</xMotivo></retConsStatServ>`
		case find(raiz, "consSitNFe") != nil:
			res = `<retConsSitNFe><cStat>100</cStat><xMotivo>Autorizada</xMotivo><protNFe><infProt><nProt>135260000000001</nProt></infProt></protNFe></retConsSitNFe>`
		case find(raiz, "consReciNFe") != nil:
			res = `<retConsReciNFe><cStat>105</cStat><xMotivo>Lote em processamento</xMotivo></retConsReciNFe>`
		default:
			t.Errorf("requisição inesperada %s", b)
		}
		w.Header().Set("Content-Type", "application/soap+xml")
		fmt.Fprintf(w, `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body>%s</s:Body></s:Envelope>`, res)
	}))
	srv.TLS = &tls.Config{ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool, MinVersion: tls.VersionTLS12}
	srv.StartTLS()
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	urls := map[string]string{}
	for s := range servicos {
		urls[s] = srv.URL
	}
	cli, err := Novo(Config{DiretorioSchemas: schemasTeste(t), UF: "SP", Ambiente: fiscal.Homologacao, Modelo: 55, Certificado: c, URLs: urls, Raizes: roots})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	ctx := context.Background()
	for _, stat := range []int{100, 204, 110, 301, 302} {
		codigo = stat
		r, e := cli.Autorizar(ctx, notaTeste())
		if e != nil || r.CStat != stat {
			t.Fatalf("autorizar %d: %+v %v", stat, r, e)
		}
		if stat == 100 {
			if len(r.XMLAutorizado) == 0 {
				t.Fatal("nfeProc ausente")
			}
			d := etree.NewDocument()
			_ = d.ReadFromBytes(r.XMLAutorizado)
			nf := find(d.Root(), "NFe").Copy()
			doc := etree.NewDocument()
			doc.SetRoot(nf)
			b, _ := doc.WriteToBytes()
			verificar(t, b, c)
		} else if len(r.XMLAutorizado) > 0 {
			t.Fatal("XML autorizado indevido")
		}
	}
	ev := fiscal.Evento{Chave: chave, CNPJ: notaTeste().Emitente.CNPJ, Protocolo: "135260000000001", Justificativa: "Cancelamento de teste sem valor fiscal", Correcao: "Correção da descrição do produto de teste", Sequencia: 1, Data: time.Now()}
	for _, f := range []func(context.Context, fiscal.Evento) (fiscal.Retorno, error){cli.Cancelar, cli.CartaCorrecao} {
		r, e := f(ctx, ev)
		if e != nil || r.CStat != 135 {
			t.Fatal(r, e)
		}
	}
	r, e := cli.Inutilizar(ctx, fiscal.Inutilizacao{CNPJ: ev.CNPJ, Ano: 26, Modelo: 55, Serie: 1, NumeroInicial: 124, NumeroFinal: 125, Justificativa: ev.Justificativa})
	if e != nil || r.CStat != 102 {
		t.Fatal(r, e)
	}
	r, e = cli.Consultar(ctx, chave)
	if e != nil || r.CStat != 100 || r.Protocolo == "" {
		t.Fatal(r, e)
	}
	r, e = cli.StatusServico(ctx)
	if e != nil || r.CStat != 107 {
		t.Fatal(r, e)
	}
	r, e = cli.ConsultarRecibo(ctx, "123456789012345")
	if e != nil || r.CStat != 105 {
		t.Fatal(r, e)
	}
	if chamadas != 11 {
		t.Fatal(chamadas)
	}
	nfc := notaTeste()
	nfc.Modelo = 65
	chave, _, _ = GerarChave(nfc)
	codigo = 100
	cli65, e := Novo(Config{DiretorioSchemas: schemasTeste(t), UF: "SP", Ambiente: fiscal.Homologacao, Modelo: 65, Certificado: c, URLs: urls, Raizes: roots, NFCe: ConfigNFCe{IDToken: 1, CSC: "TESTE"}})
	if e != nil {
		t.Fatal(e)
	}
	defer cli65.Close()
	r, e = cli65.Autorizar(ctx, nfc)
	if e != nil || !r.Autorizada() {
		t.Fatal(r, e)
	}
	if !strings.Contains(string(r.XMLAutorizado), "infNFeSupl") {
		t.Fatal("suplemento NFC-e ausente")
	}
	if _, e = cli65.CartaCorrecao(ctx, ev); e == nil {
		t.Fatal("aceitou CC-e de NFC-e")
	}
	// Sem certificado, o servidor recusa o handshake TLS.
	semCert := srv.Client()
	_, err = semCert.Get(srv.URL)
	if err == nil {
		t.Fatal("servidor aceitou cliente sem A1")
	}
}
func TestURLs(t *testing.T) {
	for _, uf := range []string{"SP", "MG", "PR", "RS", "BA", "GO", "MT", "MS", "PE", "AM", "MA", "RJ"} {
		for _, amb := range []fiscal.Ambiente{1, 2} {
			for s := range servicos {
				if s == "ConsultaCadastro" {
					continue // nem toda UF publica a consulta de cadastro (X-23); coberto por TestConsultaCadastroURLs
				}
				if _, e := URLServico(uf, amb, 55, s, ""); e != nil {
					t.Fatal(e)
				}
			}
		}
	}
}

func TestFalhasSOAP(t *testing.T) {
	c := certificadoTeste(t)
	resposta := `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope"><s:Body><s:Fault/></s:Body></s:Envelope>`
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, resposta) }))
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	cli, e := Novo(Config{DiretorioSchemas: schemasTeste(t), UF: "SP", Ambiente: 2, Modelo: 55, Certificado: c, URLs: map[string]string{"Status": srv.URL}, Raizes: roots})
	if e != nil {
		t.Fatal(e)
	}
	defer cli.Close()
	if _, e = cli.StatusServico(context.Background()); e == nil {
		t.Fatal("aceitou SOAP Fault")
	}
	resposta = "XML incompleto"
	if _, e = cli.StatusServico(context.Background()); e == nil {
		t.Fatal("aceitou XML inválido")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e = cli.StatusServico(ctx); e != context.Canceled {
		t.Fatal(e)
	}
	for _, uf := range []string{"SP", "MG", "DF", "PE"} {
		for _, a := range []fiscal.Ambiente{1, 2} {
			if _, _, e = URLsConsultaNFCe(uf, a); e != nil {
				t.Fatal(e)
			}
		}
	}
	if _, _, e = URLsConsultaNFCe("XX", 2); e == nil {
		t.Fatal("inventou URL")
	}
	for _, svc := range []string{"SVC-AN", "SVC-RS"} {
		for _, a := range []fiscal.Ambiente{1, 2} {
			if _, e = URLServico(map[string]string{"SVC-AN": "SP", "SVC-RS": "PR"}[svc], a, 55, "Autorizacao", svc); e != nil {
				t.Fatal(e)
			}
		}
	}
}

func TestXMLAutXMLDoContadorAntesDosItens(t *testing.T) {
	n := notaTeste()
	n.AutorizadosXML = []string{"11444777000161", "52998224725"}
	xml, _, err := GerarXML(n)
	if err != nil {
		t.Fatal(err)
	}
	s := string(xml)
	cnpj, cpf, det := strings.Index(s, "<autXML><CNPJ>11444777000161</CNPJ></autXML>"), strings.Index(s, "<autXML><CPF>52998224725</CPF></autXML>"), strings.Index(s, "<det ")
	if cnpj < 0 || cpf < 0 || cnpj > cpf || cpf > det {
		t.Fatalf("autXML deveria vir antes dos itens (CNPJ=%d CPF=%d det=%d): %s", cnpj, cpf, det, s)
	}
	n.AutorizadosXML = nil
	xml, _, _ = GerarXML(n)
	if strings.Contains(string(xml), "autXML") {
		t.Fatal("sem autorizados não pode haver autXML")
	}
	n.AutorizadosXML = make([]string, 11)
	for i := range n.AutorizadosXML {
		n.AutorizadosXML[i] = "11444777000161"
	}
	if _, _, err := GerarXML(n); err == nil {
		t.Fatal("mais de 10 autXML deveria ser recusado")
	}
	n.AutorizadosXML = []string{"123"}
	if _, _, err := GerarXML(n); err == nil {
		t.Fatal("documento inválido em autXML deveria ser recusado")
	}
}

func TestXMLConfereEmitenteCCCLCCAntesDeAssinar(t *testing.T) {
	for _, caso := range []struct {
		ie   string
		crt  int
		erro string
	}{
		{"", 1, "inscrição estadual (IE) da loja"},
		{"000000000", 1, "inscrição estadual (IE) da loja"},
		{"A123456789", 1, "inscrição estadual (IE) da loja"},
		{"123456789", 5, "regime tributário (CRT"},
		{"123456789", 1, ""},
	} {
		n := notaTeste()
		n.Emitente.IE, n.Emitente.CRT = caso.ie, caso.crt
		_, _, err := GerarXML(n)
		if (caso.erro == "" && err != nil) || (caso.erro != "" && (err == nil || !strings.Contains(err.Error(), caso.erro))) {
			t.Errorf("IE %q, CRT %d: %v, esperado %q", caso.ie, caso.crt, err, caso.erro)
		}
	}
}

func TestXMLPrecisaoComercial(t *testing.T) {
	for _, modelo := range []int{55, 65} {
		n := notaTeste()
		n.Modelo = modelo
		n.Destinatario = nil
		n.Itens[0].Quantidade = "1.2345"
		n.Itens[0].ValorUnitario = "8.1004455240"
		xml, _, err := GerarXML(n)
		if err != nil {
			t.Fatalf("modelo %d: %v", modelo, err)
		}
		for _, campo := range []string{"<qCom>1.2345</qCom>", "<vUnCom>8.1004455240</vUnCom>", "<vProd>10.00</vProd>", "<qTrib>1.2345</qTrib>", "<vUnTrib>8.1004455240</vUnTrib>"} {
			if !strings.Contains(string(xml), campo) {
				t.Errorf("modelo %d: falta %s", modelo, campo)
			}
		}
	}
}
