package sefaz

import (
	"bytes"
	"crypto"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"github.com/beevik/etree"
	dsig "github.com/russellhaering/goxmldsig"
	"nitrous/api/internal/fiscal/pfx"
	"time"
)

// Certificado contém material sensível apenas em memória; não deve ser serializado.
type Certificado struct {
	tls   tls.Certificate
	chave *rsa.PrivateKey
	folha *x509.Certificate
}

// ConfigTLS compartilha o A1 entre os transportes fiscais, mantendo a verificação
// do servidor e exigindo TLS 1.2 ou superior. O chamador não deve registrar a configuração.
func (c *Certificado) ConfigTLS(raizes *x509.CertPool) (*tls.Config, error) {
	return c.configTLS(raizes, intermediariasICP)
}

func (c *Certificado) configTLS(raizes *x509.CertPool, intermediarias func() ([]*x509.Certificate, error)) (*tls.Config, error) {
	if c == nil || c.chave == nil {
		return nil, fmt.Errorf("certificado A1 não informado")
	}
	cert := c.tls
	if ac, err := intermediarias(); err == nil {
		cert.Certificate = completarCadeia(c.tls.Certificate, ac)
	}
	// O IIS da SEFAZ-BA só pede o A1 numa renegociação TLS 1.2 depois do handshake
	// (homologação X-08); sem isto o Go encerra com «tls: no renegotiation».
	// GetClientCertificate (X-52): o SVRS lista só as AC-Raiz como aceitas e o Go, com Certificates, só envia o A1 se a cadeia
	// do PFX chegar a uma delas; o PFX comum traz só o certificado final, e o SVRS respondia 403. O A1 vai sempre, com a cadeia
	// completada pelas AC intermediárias do pacote ICP-Brasil.
	return &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}, RootCAs: raizes, Renegotiation: tls.RenegotiateOnceAsClient,
		GetClientCertificate: func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return &cert, nil }}, nil
}

// completarCadeia ordena a cadeia do A1 a partir do certificado final (cadeia[0]) e acrescenta as AC intermediárias que faltam,
// procurando primeiro no próprio PFX e depois em extras. Para na AC-Raiz (que não vai no TLS) ou quando não acha o emissor. Os
// certificados do PFX que não entraram na cadeia seguem no fim, como antes. Uma cadeia ilegível volta como veio.
func completarCadeia(cadeia [][]byte, extras []*x509.Certificate) [][]byte {
	if len(cadeia) == 0 {
		return cadeia
	}
	certs := make([]*x509.Certificate, 0, len(cadeia))
	for _, der := range cadeia {
		c, err := x509.ParseCertificate(der)
		if err != nil {
			return cadeia
		}
		certs = append(certs, c)
	}
	candidatos := append(append([]*x509.Certificate{}, certs[1:]...), extras...)
	usado := map[*x509.Certificate]bool{}
	saida := [][]byte{certs[0].Raw}
	atual := certs[0]
	for range 10 {
		if bytes.Equal(atual.RawSubject, atual.RawIssuer) {
			break
		}
		// Prefere a AC válida agora: o pacote pode trazer a versão vencida e a renovada com o mesmo nome e chave.
		var emissor *x509.Certificate
		agora := time.Now()
		for _, p := range candidatos {
			if !usado[p] && bytes.Equal(atual.RawIssuer, p.RawSubject) && atual.CheckSignatureFrom(p) == nil {
				if !agora.Before(p.NotBefore) && !agora.After(p.NotAfter) {
					emissor = p
					break
				}
				if emissor == nil {
					emissor = p
				}
			}
		}
		if emissor == nil || bytes.Equal(emissor.RawSubject, emissor.RawIssuer) {
			break
		}
		usado[emissor] = true
		saida = append(saida, emissor.Raw)
		atual = emissor
	}
	for _, c := range certs[1:] {
		if !usado[c] {
			saida = append(saida, c.Raw)
		}
	}
	return saida
}

func (*Certificado) String() string     { return "Certificado{material sensível omitido}" }
func (c *Certificado) GoString() string { return c.String() }

// Motivos de recusa do A1, para a tela dizer o que fazer. As mensagens nunca incluem a senha nem o
// conteúdo do PFX.
var (
	ErrCertSenha    = errors.New("senha do certificado incorreta")
	ErrCertFormato  = errors.New("arquivo não é um certificado A1 (.pfx/.p12) que o sistema consiga ler")
	ErrCertChave    = errors.New("certificado A1 deve usar RSA de pelo menos 2048 bits")
	ErrCertPar      = errors.New("chave privada incompatível com certificado")
	ErrCertValidade = errors.New("certificado A1 fora do prazo de validade")
)

// ErroCertificado guarda o motivo (um dos Err* acima) e, para diagnóstico em log, o erro do
// decodificador (que não contém a senha nem o conteúdo do arquivo).
type ErroCertificado struct {
	Motivo   error
	Detalhe  string
	Validade time.Time
}

func (e *ErroCertificado) Error() string { return e.Motivo.Error() }
func (e *ErroCertificado) Unwrap() error { return e.Motivo }

// CarregarA1 recebe o PFX já decifrado pela camada de armazenamento. Aceita PKCS#12 em DER e BER
// (ver pacote pfx) e PEM; a folha é o certificado que combina com a chave privada.
func CarregarA1(pfxDados []byte, senha string) (*Certificado, error) {
	r, e := pfx.Ler(pfxDados, senha)
	if e != nil {
		switch {
		case errors.Is(e, pfx.ErrIncorrectPassword), errors.Is(e, pfx.ErrDecryption):
			return nil, &ErroCertificado{Motivo: ErrCertSenha}
		case errors.Is(e, pfx.ErrChaveSemPar):
			return nil, &ErroCertificado{Motivo: ErrCertPar}
		}
		return nil, &ErroCertificado{Motivo: ErrCertFormato, Detalhe: e.Error()}
	}
	key, ok := r.Chave.(*rsa.PrivateKey)
	if !ok || key.N.BitLen() < 2048 {
		return nil, &ErroCertificado{Motivo: ErrCertChave}
	}
	c := r.Folha
	agora := time.Now()
	if agora.Before(c.NotBefore) || agora.After(c.NotAfter) {
		return nil, &ErroCertificado{Motivo: ErrCertValidade, Validade: c.NotAfter}
	}
	cadeia := [][]byte{c.Raw}
	for _, v := range r.Cadeia {
		cadeia = append(cadeia, v.Raw)
	}
	return &Certificado{tls: tls.Certificate{Certificate: cadeia, PrivateKey: key, Leaf: c}, chave: key, folha: c}, nil
}

// Folha é o certificado do titular (público).
func (c *Certificado) Folha() *x509.Certificate {
	if c == nil {
		return nil
	}
	return c.folha
}

// Assinar coloca Signature como irmã do elemento referenciado (infNFe, infEvento
// ou infInut), usando C14N 1.0 inclusivo, RSA-SHA1 e referência por Id.
func (c *Certificado) Assinar(xml []byte, elemento string) ([]byte, error) {
	if c == nil || c.chave == nil {
		return nil, fmt.Errorf("certificado A1 não informado")
	}
	d := etree.NewDocument()
	if err := d.ReadFromBytes(xml); err != nil {
		return nil, fmt.Errorf("XML inválido para assinatura")
	}
	root := d.Root()
	if root == nil {
		return nil, fmt.Errorf("XML sem raiz")
	}
	el := root.FindElement(elemento)
	if el == nil || el.SelectAttrValue("Id", "") == "" {
		return nil, fmt.Errorf("elemento de assinatura ausente")
	}
	ctx, err := dsig.NewSigningContext(c.chave, [][]byte{c.folha.Raw})
	if err != nil {
		return nil, err
	}
	ctx.Hash = crypto.SHA1
	ctx.IdAttribute = "Id"
	ctx.Prefix = ""
	ctx.Canonicalizer = dsig.MakeC14N10RecCanonicalizer()
	if err = ctx.SetSignatureMethod(dsig.RSASHA1SignatureMethod); err != nil {
		return nil, err
	}
	sig, err := ctx.ConstructSignature(el, true)
	if err != nil {
		return nil, fmt.Errorf("não foi possível assinar XML")
	}
	root.AddChild(sig)
	b, err := d.WriteToBytes()
	if err != nil {
		return nil, err
	}
	// X-18: autoverificação. O que sai daqui vai à SEFAZ (ou a um arquivo): se a assinatura não confere, nada segue.
	if err := VerificarAssinatura(b, elemento, c.folha); err != nil {
		return nil, fmt.Errorf("a assinatura que acabou de ser gerada não passou na autoverificação: %w", err)
	}
	return b, nil
}

// assinarSHA1 usa RSA PKCS#1 v1.5 com SHA-1, conforme o Manual DANFE NFC-e v6.0.
func (c *Certificado) assinarSHA1(dados []byte) ([]byte, error) {
	if c == nil || c.chave == nil {
		return nil, fmt.Errorf("certificado A1 não informado")
	}
	digest := sha1.Sum(dados)
	return rsa.SignPKCS1v15(nil, c.chave, crypto.SHA1, digest[:])
}
