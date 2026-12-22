package pfx

import (
	"bytes"
	"crypto"
	"crypto/x509"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"strings"
)

// Origem: decodeAll é adaptado de DecodeChain, de software.sslmate.com/src/go-pkcs12 v0.7.4 (licença BSD de 3 cláusulas, ver LICENSE
// neste diretório e THIRD_PARTY_NOTICES.md na raiz do repositório).

// Resultado é o que se extrai de um A1: a chave privada, o certificado dela (a folha) e o
// restante da cadeia. Material sensível: não registrar em log.
type Resultado struct {
	Chave  crypto.PrivateKey
	Folha  *x509.Certificate
	Cadeia []*x509.Certificate
}

var (
	ErrSemCertificado = errors.New("pkcs12: certificate missing")
	ErrSemChave       = errors.New("pkcs12: private key missing")
	ErrChaveSemPar    = errors.New("pkcs12: nenhuma chave privada combina com os certificados do arquivo")
)

// Ler abre um A1 em PKCS#12 (DER ou BER, cifras antigas e PBES2, com ou sem MAC) ou em PEM
// (certificados + chave, a chave podendo estar em PKCS#8 cifrado). Quando o arquivo traz vários
// certificados (cadeia da AC) e/ou várias chaves, a folha é o certificado cuja chave pública
// combina com uma chave privada do arquivo; não a primeira por acaso.
func Ler(dados []byte, senha string) (*Resultado, error) {
	var chaves []crypto.PrivateKey
	var certs []*x509.Certificate
	var err error
	if bytes.Contains(dados, []byte("-----BEGIN ")) {
		chaves, certs, err = lerPEM(dados, senha)
	} else {
		chaves, certs, err = decodeAll(dados, senha)
	}
	if err != nil {
		return nil, err
	}
	if len(certs) == 0 {
		return nil, ErrSemCertificado
	}
	if len(chaves) == 0 {
		return nil, ErrSemChave
	}
	for _, k := range chaves {
		pub, ok := k.(interface{ Public() crypto.PublicKey })
		if !ok {
			continue
		}
		for i, c := range certs {
			if igual, ok := pub.Public().(interface{ Equal(crypto.PublicKey) bool }); ok && igual.Equal(c.PublicKey) {
				r := &Resultado{Chave: k, Folha: c}
				for j, o := range certs {
					if j != i {
						r.Cadeia = append(r.Cadeia, o)
					}
				}
				return r, nil
			}
		}
	}
	return nil, ErrChaveSemPar
}

// decodeAll é o DecodeChain original sem a exigência de uma só chave e sem supor que a primeira
// certidão é a folha.
func decodeAll(pfxData []byte, password string) (chaves []crypto.PrivateKey, certs []*x509.Certificate, err error) {
	decifradoSemMAC := false
	defer func() {
		if err != nil && decifradoSemMAC {
			err = ErrIncorrectPassword
		}
	}()
	encodedPassword, err := bmpStringZeroTerminated(password)
	if err != nil {
		return nil, nil, err
	}
	bags, encodedPassword, err := getSafeContents(pfxData, encodedPassword, 1, 16)
	if err != nil {
		return nil, nil, err
	}
	for _, bag := range bags {
		decifradoSemMAC = bag.semMACDecifrado
		switch {
		case bag.Id.Equal(oidCertBag):
			certsData, err := decodeCertBag(bag.Value.Bytes)
			if err != nil {
				return nil, nil, err
			}
			cs, err := x509.ParseCertificates(certsData)
			if err != nil {
				return nil, nil, err
			}
			certs = append(certs, cs...)
		case bag.Id.Equal(oidKeyBag):
			der, err := berParaDER(bag.Value.Bytes)
			if err != nil {
				return nil, nil, err
			}
			k, err := x509.ParsePKCS8PrivateKey(der)
			if err != nil {
				return nil, nil, err
			}
			chaves = append(chaves, k)
		case bag.Id.Equal(oidPKCS8ShroundedKeyBag):
			k, err := decodePkcs8ShroudedKeyBag(bag.Value.Bytes, encodedPassword, bag.semMAC)
			if err != nil {
				return nil, nil, err
			}
			chaves = append(chaves, k)
		default:
			// Sem MAC, um identificador fora dos tipos de bag do PKCS#12 (1.2.840.113549.1.12.10.1.x) só sai de lixo
			// decifrado com a senha errada. CRL, segredo e safeContents legítimos continuam ignorados, como antes.
			if decifradoSemMAC && !tipoDeBagPKCS12(bag.Id) {
				return nil, nil, ErrIncorrectPassword
			}
		}
	}
	return chaves, certs, nil
}

func lerPEM(dados []byte, senha string) (chaves []crypto.PrivateKey, certs []*x509.Certificate, err error) {
	// Preflight: PEM também pode conter muitas chaves PKCS#8 cifradas.
	total, itens, nChaves := 0, 0, 0
	for restante := dados; ; {
		b, proximo := pem.Decode(restante)
		if b == nil {
			break
		}
		restante = proximo
		itens++
		if strings.Contains(b.Type, "PRIVATE KEY") {
			nChaves++
		}
		if itens > 64 || nChaves > 8 {
			return nil, nil, errors.New("pkcs12: formato inválido: limite de bags PEM excedido")
		}
		if b.Type == "ENCRYPTED PRIVATE KEY" {
			var info encryptedPrivateKeyInfo
			if err := unmarshal(b.Bytes, &info); err != nil {
				return nil, nil, err
			}
			if err := reservarAlgoritmo(&total, info.Algorithm()); err != nil {
				return nil, nil, err
			}
		}
	}

	for {
		var b *pem.Block
		b, dados = pem.Decode(dados)
		if b == nil {
			break
		}
		switch b.Type {
		case "CERTIFICATE":
			c, err := x509.ParseCertificate(b.Bytes)
			if err != nil {
				return nil, nil, err
			}
			certs = append(certs, c)
		case "PRIVATE KEY":
			k, err := x509.ParsePKCS8PrivateKey(b.Bytes)
			if err != nil {
				return nil, nil, err
			}
			chaves = append(chaves, k)
		case "RSA PRIVATE KEY":
			//lint:ignore SA1019 só para recusar com mensagem clara (a chave PEM cifrada no formato antigo não é aceita)
			if x509.IsEncryptedPEMBlock(b) {
				return nil, nil, NotImplementedError("chave PEM cifrada no formato antigo; converta para PKCS#8 ou envie o .pfx")
			}
			k, err := x509.ParsePKCS1PrivateKey(b.Bytes)
			if err != nil {
				return nil, nil, err
			}
			chaves = append(chaves, k)
		case "EC PRIVATE KEY":
			k, err := x509.ParseECPrivateKey(b.Bytes)
			if err != nil {
				return nil, nil, err
			}
			chaves = append(chaves, k)
		case "ENCRYPTED PRIVATE KEY":
			bmp, err := bmpStringZeroTerminated(senha)
			if err != nil {
				return nil, nil, err
			}
			k, err := decodePkcs8ShroudedKeyBag(b.Bytes, bmp)
			if err != nil {
				return nil, nil, err
			}
			chaves = append(chaves, k)
		}
	}
	return chaves, certs, nil
}

// tipoDeBagPKCS12 diz se o OID é um dos tipos de bag do PKCS#12 v1.1 (RFC 7292 §4.2: keyBag, shrouded, cert, crl, secret, safeContents).
func tipoDeBagPKCS12(id asn1.ObjectIdentifier) bool {
	base := asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 12, 10, 1}
	return len(id) == len(base)+1 && id[:len(base)].Equal(base) && id[len(base)] >= 1 && id[len(base)] <= 6
}
