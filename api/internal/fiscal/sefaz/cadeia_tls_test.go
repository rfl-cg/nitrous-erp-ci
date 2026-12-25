package sefaz

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"software.sslmate.com/src/go-pkcs12"
)

// X-52: em Produção, o SVRS (NFC-e da BA) lista só as AC-Raiz no CertificateRequest. O PFX da loja traz só o certificado final
// (emitido por uma AC intermediária); o Go, com Certificates, não enviava o A1 e o IIS respondia 403.

type acTeste struct {
	cert *x509.Certificate
	key  *rsa.PrivateKey
}

func novaAC(t *testing.T, nome string, pai *acTeste) *acTeste {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: nome}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature, IsCA: true, BasicConstraintsValid: true}
	emissor, chaveEmissor := tmpl, key
	if pai != nil {
		emissor, chaveEmissor = pai.cert, pai.key
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, emissor, &key.PublicKey, chaveEmissor)
	if err != nil {
		t.Fatal(err)
	}
	c, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return &acTeste{cert: c, key: key}
}

// a1SoFolha monta um A1 cujo PFX traz só o certificado final, emitido por ac.
func a1SoFolha(t *testing.T, ac *acTeste) *Certificado {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "LOJA TESTE:12345678000195"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ac.cert, &key.PublicKey, ac.key)
	if err != nil {
		t.Fatal(err)
	}
	folha, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pfx, err := pkcs12.Modern.Encode(key, folha, nil, "senha-teste")
	if err != nil {
		t.Fatal(err)
	}
	c, err := CarregarA1(pfx, "senha-teste")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.tls.Certificate) != 1 {
		t.Fatalf("o PFX de teste deveria ter só a folha: %d", len(c.tls.Certificate))
	}
	return c
}

// servidorSoRaiz sobe um HTTPS que pede o certificado do cliente anunciando só a AC-Raiz como aceita.
func servidorSoRaiz(t *testing.T, raiz *x509.Certificate, auth tls.ClientAuthType, recebido func(*http.Request)) *httptest.Server {
	t.Helper()
	pool := x509.NewCertPool()
	pool.AddCert(raiz)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recebido(r)
		w.WriteHeader(http.StatusOK)
	}))
	srv.TLS = &tls.Config{ClientAuth: auth, ClientCAs: pool, MinVersion: tls.VersionTLS12}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return srv
}

func clienteCom(t *testing.T, cfg *tls.Config, srv *httptest.Server) *http.Client {
	t.Helper()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	cfg.RootCAs = roots
	return &http.Client{Transport: &http.Transport{TLSClientConfig: cfg}, Timeout: 10 * time.Second}
}

func TestClienteTLSEnviaA1MesmoQuandoServidorListaSoARaiz(t *testing.T) {
	raiz := novaAC(t, "AC Raiz Teste", nil)
	inter := novaAC(t, "AC Intermediaria Teste", raiz)
	a1 := a1SoFolha(t, inter)

	// Sem a intermediária em lugar nenhum: o servidor só pede (sem verificar) e anuncia a raiz; o A1 tem de ir mesmo assim.
	var folhaRecebida *x509.Certificate
	srv := servidorSoRaiz(t, raiz.cert, tls.RequireAnyClientCert, func(r *http.Request) {
		if len(r.TLS.PeerCertificates) > 0 {
			folhaRecebida = r.TLS.PeerCertificates[0]
		}
	})
	cfg, err := a1.configTLS(nil, func() ([]*x509.Certificate, error) { return nil, nil })
	if err != nil {
		t.Fatal(err)
	}
	resp, err := clienteCom(t, cfg, srv).Get(srv.URL)
	if err != nil {
		t.Fatalf("o servidor recusou o cliente: %v", err)
	}
	resp.Body.Close()
	if folhaRecebida == nil || !folhaRecebida.Equal(a1.Folha()) {
		t.Fatal("o cliente não apresentou o A1 a um servidor que lista só a AC-Raiz")
	}

	// Servidor que verifica a cadeia até a raiz: a intermediária vem do pacote (aqui, a lista injetada) e completa a cadeia.
	var cadeias int
	srv = servidorSoRaiz(t, raiz.cert, tls.RequireAndVerifyClientCert, func(r *http.Request) { cadeias = len(r.TLS.VerifiedChains) })
	cfg, err = a1.configTLS(nil, func() ([]*x509.Certificate, error) {
		return []*x509.Certificate{novaAC(t, "AC Outra", nil).cert, inter.cert}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	resp, err = clienteCom(t, cfg, srv).Get(srv.URL)
	if err != nil {
		t.Fatalf("a cadeia completada não foi aceita: %v", err)
	}
	resp.Body.Close()
	if cadeias == 0 {
		t.Fatal("o servidor deveria verificar a cadeia do A1")
	}

	// O endurecimento da X-08 continua: TLS 1.2+, uma renegociação e as raízes informadas.
	if cfg.MinVersion != tls.VersionTLS12 || cfg.Renegotiation != tls.RenegotiateOnceAsClient {
		t.Fatal("a configuração TLS perdeu o endurecimento da X-08")
	}
}

func TestCompletarCadeiaComAsIntermediariasDoPacoteICP(t *testing.T) {
	raiz := novaAC(t, "AC Raiz Teste", nil)
	inter := novaAC(t, "AC Intermediaria Teste", raiz)
	a1 := a1SoFolha(t, inter)

	// Só a folha + a intermediária no pacote: entra a intermediária; a raiz (autoassinada) não vai no TLS.
	got := completarCadeia(a1.tls.Certificate, []*x509.Certificate{raiz.cert, inter.cert})
	if len(got) != 2 || !inter.cert.Equal(mustParse(t, got[1])) {
		t.Fatalf("a cadeia deveria ser folha + intermediária: %d certificados", len(got))
	}
	// Sem o emissor no pacote: a cadeia volta como veio.
	if got := completarCadeia(a1.tls.Certificate, []*x509.Certificate{novaAC(t, "AC Outra", nil).cert}); len(got) != 1 {
		t.Fatalf("sem o emissor, a cadeia não deveria mudar: %d", len(got))
	}
	// Um PFX que já traz a cadeia (inclusive a raiz) não perde nada nem duplica.
	cheia := [][]byte{a1.tls.Certificate[0], raiz.cert.Raw, inter.cert.Raw}
	got = completarCadeia(cheia, []*x509.Certificate{inter.cert})
	if len(got) != 3 || !mustParse(t, got[1]).Equal(inter.cert) || !mustParse(t, got[2]).Equal(raiz.cert) {
		t.Fatalf("a cadeia do PFX deveria ficar folha, intermediária, raiz: %d", len(got))
	}

	// Com o pacote do ITI: a «AC SAFEWEB RFB v5» (emissora do A1 da LUXUS) encadeia na AC RFB, e a busca para antes da raiz.
	ac, err := intermediariasICP()
	if err != nil {
		t.Fatal(err)
	}
	var safeweb *x509.Certificate
	for _, c := range ac {
		if c.Subject.CommonName == "AC SAFEWEB RFB v5" {
			safeweb = c
		}
	}
	if safeweb == nil {
		t.Fatal("AC SAFEWEB RFB v5 ausente do pacote ICP-Brasil")
	}
	got = completarCadeia([][]byte{safeweb.Raw}, ac)
	if len(got) < 2 {
		t.Fatal("a AC SAFEWEB RFB v5 deveria encadear numa AC intermediária do pacote")
	}
	ultimo := mustParse(t, got[len(got)-1])
	if string(ultimo.RawSubject) == string(ultimo.RawIssuer) {
		t.Fatal("a AC-Raiz não deveria entrar na cadeia enviada")
	}
	op, err := cadeiaICP()
	if err != nil {
		t.Fatal(err)
	}
	inters := x509.NewCertPool()
	for _, d := range got[1:] {
		inters.AddCert(mustParse(t, d))
	}
	if _, err := safeweb.Verify(x509.VerifyOptions{Roots: op.Roots, Intermediates: inters, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageAny}}); err != nil {
		t.Fatalf("a cadeia completada deveria chegar a uma AC-Raiz ICP-Brasil: %v", err)
	}
}

func mustParse(t *testing.T, der []byte) *x509.Certificate {
	t.Helper()
	c, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// O pacote pode trazer a AC intermediária vencida e a renovada (mesmo nome e mesma chave): vai a válida agora.
func TestCompletarCadeiaPrefereACValidaAgora(t *testing.T) {
	raiz := novaAC(t, "AC Raiz Teste", nil)
	inter := novaAC(t, "AC Intermediaria Teste", raiz)
	a1 := a1SoFolha(t, inter)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: inter.cert.Subject, NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: time.Now().Add(-24 * time.Hour),
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature, IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, raiz.cert, &inter.key.PublicKey, raiz.key)
	if err != nil {
		t.Fatal(err)
	}
	vencida := mustParse(t, der)
	got := completarCadeia(a1.tls.Certificate, []*x509.Certificate{vencida, inter.cert})
	if len(got) != 2 || !mustParse(t, got[1]).Equal(inter.cert) {
		t.Fatal("a cadeia deveria usar a AC intermediária válida, não a vencida")
	}
	// Só a vencida: ainda entra (melhor que cadeia incompleta).
	got = completarCadeia(a1.tls.Certificate, []*x509.Certificate{vencida})
	if len(got) != 2 || !mustParse(t, got[1]).Equal(vencida) {
		t.Fatal("sem a renovada, a vencida deveria completar a cadeia")
	}
}
