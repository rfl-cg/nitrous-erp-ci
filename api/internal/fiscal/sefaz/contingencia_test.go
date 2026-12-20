package sefaz

import (
	"context"
	"crypto/sha1"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"nitrous/api/internal/platform/br"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/beevik/etree"
	"nitrous/api/internal/fiscal"
)

// Na CI o xmllint é obrigatório; a imagem golang usada no Windows não o traz.
func exigeXMLLint(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("xmllint"); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("xmllint ausente na CI: instale libxml2-utils")
		}
		t.Skip("xmllint ausente: teste coberto na CI")
	}
}

// Esquemas próprios mínimos, exclusivos de testes; NÃO são os XSD oficiais.
func schemasTeste(t *testing.T) string {
	t.Helper()
	exigeXMLLint(t)
	dir := t.TempDir()
	for file, root := range map[string]string{
		"distDFeInt_v1.01.xsd": "distDFeInt",
		"nfe_v4.00.xsd":        "NFe", "enviNFe_v4.00.xsd": "enviNFe", "inutNFe_v4.00.xsd": "inutNFe",
		"consSitNFe_v4.00.xsd": "consSitNFe", "consStatServ_v4.00.xsd": "consStatServ", "consReciNFe_v4.00.xsd": "consReciNFe",
		"envEvento_v1.00.xsd": "envEvento", "e110111_v1.00.xsd": "detEvento", "e110110_v1.00.xsd": "detEvento",
		"e210200_v1.00.xsd": "detEvento", "e210210_v1.00.xsd": "detEvento", "e210220_v1.00.xsd": "detEvento", "e210240_v1.00.xsd": "detEvento",
	} {
		schema := fmt.Sprintf(`<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="%s" elementFormDefault="qualified"><xs:element name="%s"><xs:complexType><xs:sequence><xs:any minOccurs="0" maxOccurs="unbounded" processContents="skip"/></xs:sequence><xs:anyAttribute processContents="skip"/></xs:complexType></xs:element></xs:schema>`, namespace, root)
		if err := os.WriteFile(filepath.Join(dir, file), []byte(schema), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestXSDAntesDoEnvio(t *testing.T) {
	chamadas := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chamadas++
		fmt.Fprint(w, "erro: não deveria transmitir")
	}))
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	dir := schemasTeste(t)
	// Um esquema próprio que exige um elemento ausente dos XMLs montados pelo motor.
	strict := `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema" targetNamespace="` + namespace + `" elementFormDefault="qualified"><xs:element name="obrigatorio" type="xs:string"/></xs:schema>`
	for _, file := range []string{"enviNFe_v4.00.xsd", "envEvento_v1.00.xsd", "inutNFe_v4.00.xsd"} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(strict), 0600); err != nil {
			t.Fatal(err)
		}
	}
	c, err := Novo(Config{UF: "SP", Modelo: 55, Ambiente: 2, Certificado: certificadoTeste(t), DiretorioSchemas: dir, Raizes: roots, URLs: map[string]string{"Autorizacao": srv.URL, "Evento": srv.URL, "Inutilizacao": srv.URL}})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx := context.Background()
	n := notaTeste()
	k, _, _ := GerarChave(n)
	ev := fiscal.Evento{Chave: k, CNPJ: n.Emitente.CNPJ, Protocolo: "135260000000001", Sequencia: 1, Data: n.Emissao, Justificativa: "Cancelamento de teste sem valor fiscal", Correcao: "Correção de teste sem valor fiscal"}
	for _, op := range []func() (fiscal.Retorno, error){func() (fiscal.Retorno, error) { return c.Autorizar(ctx, n) }, func() (fiscal.Retorno, error) { return c.Cancelar(ctx, ev) }, func() (fiscal.Retorno, error) { return c.CartaCorrecao(ctx, ev) }, func() (fiscal.Retorno, error) {
		return c.Inutilizar(ctx, fiscal.Inutilizacao{CNPJ: n.Emitente.CNPJ, Ano: 26, Modelo: 55, Serie: 1, NumeroInicial: 124, NumeroFinal: 125, Justificativa: ev.Justificativa})
	}} {
		if _, err := op(); err == nil || !strings.Contains(err.Error(), "XSD") {
			t.Fatalf("XML inválido não barrado: %v", err)
		}
	}
	if chamadas != 0 {
		t.Fatalf("fez %d envios", chamadas)
	}
	// Sem diretório informado vale o pacote embutido, que também reprova XML inválido.
	c.cfg.DiretorioSchemas = ""
	if err := c.validarXSD(ctx, "nfe_v4.00.xsd", []byte("<NFe/>")); err == nil || !strings.Contains(err.Error(), "validação XSD falhou") {
		t.Fatalf("pacote embutido deveria reprovar o XML: %v", err)
	}
	c.cfg.DiretorioSchemas = dir
	if err := c.validarXSD(ctx, "ausente.xsd", []byte("<NFe/>")); err == nil {
		t.Fatal("aceitou esquema ausente")
	}
	c.cfg.ExecutavelXMLLint = filepath.Join(dir, "inexistente")
	if err := c.validarXSD(ctx, "nfe_v4.00.xsd", []byte("<NFe/>")); err == nil {
		t.Fatal("aceitou validador ausente")
	}
	if err := c.validarXSD(ctx, "nfe_v4.00.xsd", []byte(`<!DOCTYPE NFe SYSTEM "file:///etc/passwd"><NFe/>`)); err == nil {
		t.Fatal("aceitou DTD")
	}
}

func TestSVCContingencia(t *testing.T) {
	for _, uf := range br.UFs {
		svc, tp, err := fiscal.SVCParaUF(uf)
		if err != nil {
			t.Fatal(err)
		}
		esperado := 6
		if strings.Contains(" AM BA GO MA MS MT PE PR ", " "+uf+" ") {
			esperado = 7
		}
		if tp != esperado {
			t.Fatalf("SVC incorreta para %s", uf)
		}
		n := notaTeste()
		n.UF = uf
		n.TipoEmissao = tp
		n.DataContingencia = n.Emissao
		n.JustificativaContingencia = "Falha de comunicação com autorizador"
		b, k, err := GerarXML(n)
		if err != nil || k[34:35] != fmt.Sprint(tp) || ValidarChave(k) != nil || !strings.Contains(string(b), "<dhCont>") || !strings.Contains(string(b), "<xJust>") {
			t.Fatalf("contingência %s: %v", uf, err)
		}
		for _, amb := range []fiscal.Ambiente{1, 2} {
			if _, err := URLServico(uf, amb, 55, "Autorizacao", svc); err != nil {
				t.Fatal(err)
			}
		}
		n.TipoEmissao = 13 - tp
		if _, _, err = GerarXML(n); err == nil {
			t.Fatal("aceitou SVC de outra UF")
		}
	}
	n := notaTeste()
	n.TipoEmissao = 9
	if _, _, err := GerarChave(n); err == nil {
		t.Fatal("aceitou NF-e offline")
	}
	n.Modelo = 65
	if _, _, err := GerarXML(n); err == nil {
		t.Fatal("aceitou contingência sem data/justificativa")
	}
	n.TipoEmissao = 6
	if _, _, err := GerarXML(n); err == nil {
		t.Fatal("aceitou NFC-e em SVC")
	}
}

func TestOfflineSemRedeEQR(t *testing.T) {
	n := notaTeste()
	n.Modelo = 65
	n.TipoEmissao = 9
	n.DataContingencia = n.Emissao
	n.JustificativaContingencia = "Indisponibilidade de comunicação com SEFAZ"
	cfg := Config{UF: "SP", Modelo: 65, Ambiente: 2, Certificado: certificadoTeste(t), DiretorioSchemas: schemasTeste(t), NFCe: ConfigNFCe{IDToken: 1, CSC: "SEGREDO-TESTE"}}
	c, err := Novo(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	doc, err := c.PrepararOffline(context.Background(), n)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Chave[34:35] != "9" || doc.Simulado {
		t.Fatal("documento offline incorreto")
	}
	verificar(t, doc.XML, cfg.Certificado)
	d := etree.NewDocument()
	if err = d.ReadFromBytes(doc.XML); err != nil {
		t.Fatal(err)
	}
	qr, err := url.Parse(find(d.Root(), "qrCode").Text())
	if err != nil {
		t.Fatal(err)
	}
	p := strings.Split(qr.Query().Get("p"), "|")
	digest := find(d.Root(), "DigestValue").Text()
	if len(p) != 8 || p[0] != doc.Chave || p[3] != "08" || p[4] != "10.00" || p[5] != strings.ToUpper(hex.EncodeToString([]byte(digest))) {
		t.Fatalf("QR offline incorreto: %v", p)
	}
	h := sha1.Sum([]byte(strings.Join(p[:7], "|") + cfg.NFCe.CSC))
	if p[7] != strings.ToUpper(hex.EncodeToString(h[:])) {
		t.Fatal("hash offline incorreto")
	}
	if strings.Contains(qr.String(), cfg.NFCe.CSC) {
		t.Fatal("CSC exposto")
	}
	if _, err = QRCodeOffline(doc.Chave, n.Ambiente, n.Emissao, "10.00", "invalido", cfg.NFCe); err == nil {
		t.Fatal("aceitou digest inválido")
	}
	// A transmissão posterior mantém o XML, a chave e o tpEmis; sem converter para online.
	chamadas := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chamadas++
		fmt.Fprint(w, `<retEnviNFe xmlns="`+namespace+`"><cStat>204</cStat><xMotivo>Teste</xMotivo></retEnviNFe>`)
	}))
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	cfg.Raizes = roots
	cfg.URLs = map[string]string{"Autorizacao": srv.URL}
	online, err := Novo(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer online.Close()
	if _, err = online.Autorizar(context.Background(), n); err != nil || chamadas != 1 {
		t.Fatalf("transmissão offline posterior: %v", err)
	}
	n.CodigoNumerico = ""
	if _, err = c.PrepararOffline(context.Background(), n); err == nil {
		t.Fatal("aceitou cNF variável")
	}
}

func TestXSDTiposEIncludeLocal(t *testing.T) {
	dir := t.TempDir()
	arquivos := map[string]string{
		"tipo.xsd":    `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:simpleType name="Numero"><xs:restriction base="xs:integer"><xs:minInclusive value="1"/></xs:restriction></xs:simpleType></xs:schema>`,
		"entrada.xsd": `<xs:schema xmlns:xs="http://www.w3.org/2001/XMLSchema"><xs:include schemaLocation="tipo.xsd"/><xs:element name="numero" type="Numero"/></xs:schema>`,
	}
	for nome, schema := range arquivos {
		if err := os.WriteFile(filepath.Join(dir, nome), []byte(schema), 0600); err != nil {
			t.Fatal(err)
		}
	}
	exigeXMLLint(t)
	c := &Cliente{cfg: Config{DiretorioSchemas: dir}}
	if err := c.validarXSD(context.Background(), "entrada.xsd", []byte("<numero>1</numero>")); err != nil {
		t.Fatal(err)
	}
	for _, xml := range []string{"<numero>zero</numero>", "<numero>0</numero>", "<numero>"} {
		if err := c.validarXSD(context.Background(), "entrada.xsd", []byte(xml)); err == nil {
			t.Fatal("aceitou XML inválido:", xml)
		}
	}
	if err := os.Remove(filepath.Join(dir, "tipo.xsd")); err != nil {
		t.Fatal(err)
	}
	if err := c.validarXSD(context.Background(), "entrada.xsd", []byte("<numero>1</numero>")); err == nil {
		t.Fatal("aceitou include ausente")
	}
}
