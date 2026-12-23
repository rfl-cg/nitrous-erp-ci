package pfx

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"math/big"
	"testing"
	"time"
)

type pki struct {
	chave           *rsa.PrivateKey
	folha, inter, r *x509.Certificate
}

func novaPKI(t *testing.T) pki {
	t.Helper()
	gerar := func(cn string, pai *x509.Certificate, paiChave *rsa.PrivateKey, ca bool, n int64) (*x509.Certificate, *rsa.PrivateKey) {
		k, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		tmpl := &x509.Certificate{SerialNumber: big.NewInt(n), Subject: pkix.Name{CommonName: cn}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour), IsCA: ca, BasicConstraintsValid: true}
		if pai == nil {
			pai, paiChave = tmpl, k
		}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, pai, &k.PublicKey, paiChave)
		if err != nil {
			t.Fatal(err)
		}
		c, err := x509.ParseCertificate(der)
		if err != nil {
			t.Fatal(err)
		}
		return c, k
	}
	r, rk := gerar("AC Raiz Teste", nil, nil, true, 1)
	i, ik := gerar("AC Intermediaria Teste", r, rk, true, 2)
	f, fk := gerar("EMPRESA TESTE LTDA:12345678000195", i, ik, false, 3)
	return pki{chave: fk, folha: f, inter: i, r: r}
}

func montar(t *testing.T, p pki, o opcoes) []byte {
	t.Helper()
	out, err := montarFixture(p.chave, o)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func confere(t *testing.T, p pki, r *Resultado, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("Ler: %v", err)
	}
	if !r.Folha.Equal(p.folha) {
		t.Fatalf("folha errada: %s", r.Folha.Subject.CommonName)
	}
	if k, ok := r.Chave.(*rsa.PrivateKey); !ok || !k.Equal(p.chave) {
		t.Fatal("chave errada")
	}
}

func TestLerFormatos(t *testing.T) {
	p := novaPKI(t)
	cadeia := []*x509.Certificate{p.folha, p.inter, p.r}
	casos := []struct {
		nome  string
		enc   *Encoder
		ber   bool
		certs []*x509.Certificate
		senha string
	}{
		{"DER moderno AES-256", Modern2023, false, cadeia, "senha-teste"},
		{"DER legado 3DES", LegacyDES, false, cadeia, "senha-teste"},
		{"DER legado RC2-40", LegacyRC2, false, cadeia, "senha-teste"},
		{"BER moderno AES-256", Modern2023, true, cadeia, "senha-teste"},
		{"BER legado 3DES", LegacyDES, true, cadeia, "senha-teste"},
		{"BER legado RC2-40", LegacyRC2, true, cadeia, "senha-teste"},
		{"BER com acento", LegacyRC2, true, cadeia, "Sénha@çã#123"},
		{"DER com acento", Modern2023, false, cadeia, "Sénha@çã#123"},
		{"BER senha vazia", LegacyRC2, true, cadeia, ""},
		{"cadeia fora de ordem (folha no meio)", Modern2023, true, []*x509.Certificate{p.r, p.folha, p.inter}, "x"},
		{"cadeia fora de ordem (folha por último)", LegacyDES, false, []*x509.Certificate{p.r, p.inter, p.folha}, "x"},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			dados := montar(t, p, opcoes{enc: c.enc, ber: c.ber, certs: c.certs, senha: c.senha})
			if c.ber && !bytes.Contains(dados, []byte{0x30, 0x80}) {
				t.Fatal("fixture não ficou em BER")
			}
			r, err := Ler(dados, c.senha)
			confere(t, p, r, err)
			if len(r.Cadeia) != 2 {
				t.Fatalf("cadeia: %d certificados", len(r.Cadeia))
			}
		})
	}
}

func TestLerSemMAC(t *testing.T) {
	p := novaPKI(t)
	for _, ber := range []bool{false, true} {
		dados := montar(t, p, opcoes{enc: LegacyRC2, ber: ber, certs: []*x509.Certificate{p.folha, p.inter}, semMAC: true})
		r, err := Ler(dados, "")
		confere(t, p, r, err)
	}
}

func TestLerGeradoPelaBibliotecaOriginal(t *testing.T) {
	p := novaPKI(t)
	for nome, enc := range map[string]*Encoder{"moderno": Modern2023, "legado": LegacyDES, "rc2": LegacyRC2, "pbmac1": Modern2026} {
		dados, err := enc.Encode(p.chave, p.folha, []*x509.Certificate{p.inter, p.r}, "abc")
		if err != nil {
			t.Fatal(err)
		}
		r, err := Ler(dados, "abc")
		if err != nil {
			t.Fatalf("%s: %v", nome, err)
		}
		confere(t, p, r, nil)
	}
}

func TestLerSenhaErrada(t *testing.T) {
	p := novaPKI(t)
	cadeia := []*x509.Certificate{p.folha, p.inter}
	for _, ber := range []bool{false, true} {
		dados := montar(t, p, opcoes{enc: LegacyDES, ber: ber, certs: cadeia, senha: "certa"})
		if _, err := Ler(dados, "errada"); !errors.Is(err, ErrIncorrectPassword) {
			t.Fatalf("ber=%v: esperava senha incorreta, veio %v", ber, err)
		}
		// sem MAC, a senha errada aparece como falha de decifragem.
		for range 32 {
			dados = montar(t, p, opcoes{enc: LegacyDES, ber: ber, certs: cadeia, senha: "certa", semMAC: true})
			if _, err := Ler(dados, "errada"); !errors.Is(err, ErrIncorrectPassword) && !errors.Is(err, ErrDecryption) {
				t.Fatalf("ber=%v sem MAC: esperava erro de senha, veio %v", ber, err)
			}
		}
	}
}

// Cifra lixo com padding correto: reproduz sem depender da sorte os bytes que
// uma senha errada pode produzir. Inclui SafeContents e chave PKCS#8 isolada.
func TestLerSenhaErradaPaddingValido(t *testing.T) {
	marshal := func(v any) []byte {
		t.Helper()
		b, err := asn1.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	pw, _ := bmpStringZeroTerminated("errada")
	algo := pkix.AlgorithmIdentifier{Algorithm: oidPBEWithSHAAnd3KeyTripleDESCBC,
		Parameters: asn1.RawValue{FullBytes: marshal(pbeParams{Salt: []byte("saltfixo"), Iterations: 1})}}
	for _, chave := range []bool{false, true} {
		for _, lixo := range [][]byte{{0xff}, marshal(42), marshal([]safeBag{{Id: asn1.ObjectIdentifier{1, 2, 3}, Value: asn1.RawValue{Class: 2, Tag: 0, IsCompound: true, Bytes: marshal(42)}}})} {
			var ci contentInfo
			ci.Content = asn1.RawValue{Class: 2, Tag: 0, IsCompound: true}
			if chave {
				info := encryptedPrivateKeyInfo{AlgorithmIdentifier: algo}
				if err := pbEncrypt(&info, lixo, pw); err != nil {
					t.Fatal(err)
				}
				ci.ContentType = oidDataContentType
				ci.Content.Bytes = marshal(marshal([]safeBag{{Id: oidPKCS8ShroundedKeyBag, Value: asn1.RawValue{Class: 2, Tag: 0, IsCompound: true, Bytes: marshal(info)}}}))
			} else {
				ed := encryptedData{EncryptedContentInfo: encryptedContentInfo{ContentType: oidDataContentType, ContentEncryptionAlgorithm: algo}}
				if err := pbEncrypt(&ed.EncryptedContentInfo, lixo, pw); err != nil {
					t.Fatal(err)
				}
				ci.ContentType = oidEncryptedDataContentType
				ci.Content.Bytes = marshal(ed)
			}
			for _, comMAC := range []bool{false, true} {
				safe := marshal([]contentInfo{ci})
				pdu := pfxPdu{Version: 3, AuthSafe: contentInfo{ContentType: oidDataContentType, Content: asn1.RawValue{Class: 2, Tag: 0, IsCompound: true, Bytes: marshal(safe)}}}
				if comMAC {
					pdu.MacData = macData{MacSalt: []byte("saltfixo"), Iterations: 1}
					pdu.MacData.Mac.Algorithm.Algorithm = oidSHA1
					if err := computeMac(&pdu.MacData, safe, pw); err != nil {
						t.Fatal(err)
					}
				}
				_, err := Ler(marshal(pdu), "errada")
				if err == nil || errors.Is(err, ErrIncorrectPassword) == comMAC {
					t.Fatalf("chave=%v MAC=%v: erro inesperado: %v", chave, comMAC, err)
				}
			}
		}
	}
}

func TestLerChaveSemPar(t *testing.T) {
	p := novaPKI(t)
	dados := montar(t, p, opcoes{enc: LegacyDES, ber: true, certs: []*x509.Certificate{p.inter, p.r}, senha: "x"})
	if _, err := Ler(dados, "x"); !errors.Is(err, ErrChaveSemPar) {
		t.Fatalf("esperava ErrChaveSemPar, veio %v", err)
	}
}

func TestLerLixo(t *testing.T) {
	for nome, dados := range map[string][]byte{
		"vazio":       nil,
		"texto":       []byte("isto não é um certificado"),
		"BER cortado": {0x30, 0x80, 0x02, 0x01, 0x03, 0x30, 0x80},
		"pdf":         []byte("%PDF-1.4 ..."),
	} {
		_, err := Ler(dados, "x")
		if err == nil || errors.Is(err, ErrIncorrectPassword) || errors.Is(err, ErrDecryption) {
			t.Fatalf("%s: esperava erro de formato, veio %v", nome, err)
		}
	}
}

func TestLerPEM(t *testing.T) {
	p := novaPKI(t)
	der, _ := x509.MarshalPKCS8PrivateKey(p.chave)
	var certs bytes.Buffer
	for _, c := range []*x509.Certificate{p.r, p.folha, p.inter} {
		_ = pem.Encode(&certs, &pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})
	}
	com := func(blocos ...[]byte) []byte {
		return append(append([]byte{}, certs.Bytes()...), bytes.Join(blocos, nil)...)
	}
	r, err := Ler(com(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})), "")
	confere(t, p, r, err)

	r, err = Ler(com(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(p.chave)})), "")
	confere(t, p, r, err)

	pw, _ := bmpStringZeroTerminated("pê")
	cifrada, err := encodePkcs8ShroudedKeyBag(rand.Reader, p.chave, Modern2023.keyAlgorithm, pw, 2048, 16)
	if err != nil {
		t.Fatal(err)
	}
	enc := pem.EncodeToMemory(&pem.Block{Type: "ENCRYPTED PRIVATE KEY", Bytes: cifrada})
	r, err = Ler(com(enc), "pê")
	confere(t, p, r, err)
	if _, err = Ler(com(enc), "errada"); err == nil {
		t.Fatal("senha errada no PEM cifrado deveria falhar")
	}
}

func hexa(t *testing.T, s string) []byte {
	t.Helper()
	out := make([]byte, 0, len(s)/2)
	for i := 0; i+1 < len(s); i += 2 {
		var b byte
		for _, c := range s[i : i+2] {
			b <<= 4
			if c >= '0' && c <= '9' {
				b |= byte(c - '0')
			} else {
				b |= byte(c-'a') + 10
			}
		}
		out = append(out, b)
	}
	return out
}

func TestBerParaDER(t *testing.T) {
	casos := []struct{ nome, entrada, esperado string }{
		{"octet string em pedaços", "30802480" + "0402aabb0401cc0000" + "0000", "300504" + "03aabbcc"},
		{"comprimento não mínimo", "30820003" + "020101", "3003020101"},
		{"aninhado", "3080" + "3080020101" + "0000" + "0000", "3005300302" + "0101"},
		{"DER permanece", "3003020101", "3003020101"},
		{"pedaço construído dentro de construído", "2480" + "2480" + "0401aa" + "0000" + "0401bb" + "0000", "0402aabb"},
	}
	for _, c := range casos {
		ent, esp := hexa(t, c.entrada), hexa(t, c.esperado)
		got, err := berParaDER(ent)
		if err != nil || !bytes.Equal(got, esp) {
			t.Errorf("%s: got %x err %v, quer %x", c.nome, got, err, esp)
		}
	}
	for _, ruim := range []string{"3080", "308002", "30820010020101", "300302010100"} {
		if _, err := berParaDER(hexa(t, ruim)); err == nil {
			t.Errorf("%s deveria falhar", ruim)
		}
	}
}

func TestTipoDeBagPKCS12(t *testing.T) {
	for i := 1; i <= 6; i++ {
		if !tipoDeBagPKCS12(asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 12, 10, 1, i}) {
			t.Errorf("bag 1.2.840.113549.1.12.10.1.%d deveria ser reconhecido (CRL, segredo e safeContents são legítimos)", i)
		}
	}
	for _, id := range []asn1.ObjectIdentifier{{1, 2, 840, 113549, 1, 12, 10, 1, 7}, {1, 2, 840, 113549, 1, 12, 10, 1}, {2, 5, 4, 3}, {1, 2, 840, 113549, 1, 12, 10, 1, 3, 1}} {
		if tipoDeBagPKCS12(id) {
			t.Errorf("%v não é tipo de bag do PKCS#12", id)
		}
	}
}
