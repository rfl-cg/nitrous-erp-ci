package pfx

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/asn1"
	"errors"
)

// Este arquivo existe só para os testes (deste pacote e dos que precisam de um A1 em BER, como
// o do Windows). Nada aqui é chamado em produção.

type opcoes struct {
	enc    *Encoder
	ber    bool
	certs  []*x509.Certificate // na ordem em que entram no arquivo
	semMAC bool
	senha  string
}

// FixtureBER gera um PKCS#12 em BER (comprimentos indefinidos, strings em pedaços), com RC2-40 nos
// certificados, 3DES na chave e MAC SHA-1, como os A1 gerados pelo Windows. Os certificados entram
// na ordem dada. Só para testes.
func FixtureBER(chave *rsa.PrivateKey, certs []*x509.Certificate, senha string) ([]byte, error) {
	return montarFixture(chave, opcoes{enc: LegacyRC2, ber: true, certs: certs, senha: senha})
}

// derParaBERFixture reescreve um DER como BER: todo elemento construído vira comprimento indefinido e
// OCTET STRING (e [0] implícito primitivo) com mais de 20 bytes vira construído, em pedaços de 7.
// Não entra em strings primitivas (o conteúdo delas é opaco, como no arquivo real).
func derParaBERFixture(der []byte) ([]byte, error) {
	var out bytes.Buffer
	for len(der) > 0 {
		tag, _, _, construido, comprimento, resto, err := berCabecalho(der)
		if err != nil || comprimento < 0 || comprimento > len(resto) {
			return nil, errors.New("DER inválido na fixture")
		}
		corpo := resto[:comprimento]
		der = resto[comprimento:]
		switch {
		case construido:
			filho, err := derParaBERFixture(corpo)
			if err != nil {
				return nil, err
			}
			out.Write(tag)
			out.WriteByte(0x80)
			out.Write(filho)
			out.Write([]byte{0, 0})
		case (tag[0] == 0x04 || tag[0] == 0x80) && len(corpo) > 20:
			if tag[0] == 0x04 {
				out.Write([]byte{0x24, 0x80})
			} else {
				out.Write([]byte{0xa0, 0x80})
			}
			for len(corpo) > 0 {
				n := min(7, len(corpo))
				out.Write([]byte{0x04, byte(n)})
				out.Write(corpo[:n])
				corpo = corpo[n:]
			}
			out.Write([]byte{0, 0})
		default:
			escreverDER(&out, tag, corpo)
		}
	}
	return out.Bytes(), nil
}

// montarFixture replica Encoder.Encode, mas permite BER (com o MAC recalculado sobre o conteúdo
// BER) e escolher a ordem dos certificados.
func montarFixture(chave *rsa.PrivateKey, o opcoes) ([]byte, error) {
	pw, err := bmpStringZeroTerminated(o.senha)
	if err != nil {
		return nil, err
	}
	paraBER := func(b []byte) ([]byte, error) {
		if !o.ber {
			return b, nil
		}
		return derParaBERFixture(b)
	}
	var certBags []safeBag
	for _, c := range o.certs {
		cb, err := makeCertBag(c.Raw, nil)
		if err != nil {
			return nil, err
		}
		certBags = append(certBags, *cb)
	}
	var keyBag safeBag
	keyBag.Id = oidPKCS8ShroundedKeyBag
	keyBag.Value = asn1.RawValue{Class: 2, Tag: 0, IsCompound: true}
	if keyBag.Value.Bytes, err = encodePkcs8ShroudedKeyBag(rand.Reader, chave, o.enc.keyAlgorithm, pw, o.enc.encryptionIterations, o.enc.saltLen); err != nil {
		return nil, err
	}
	cifra := func(bags []safeBag, algo asn1.ObjectIdentifier) (ci contentInfo, err error) {
		data, err := asn1.Marshal(bags)
		if err != nil {
			return ci, err
		}
		if data, err = paraBER(data); err != nil {
			return ci, err
		}
		ci.Content = asn1.RawValue{Class: 2, Tag: 0, IsCompound: true}
		if algo == nil {
			ci.ContentType = oidDataContentType
			ci.Content.Bytes, err = asn1.Marshal(data)
			return ci, err
		}
		salt := make([]byte, o.enc.saltLen)
		_, _ = rand.Read(salt)
		var ed encryptedData
		ed.EncryptedContentInfo.ContentType = oidDataContentType
		ed.EncryptedContentInfo.ContentEncryptionAlgorithm.Algorithm = algo
		if algo.Equal(oidPBES2) {
			ed.EncryptedContentInfo.ContentEncryptionAlgorithm.Parameters.FullBytes, err = makePBES2Parameters(rand.Reader, salt, o.enc.encryptionIterations)
		} else {
			ed.EncryptedContentInfo.ContentEncryptionAlgorithm.Parameters.FullBytes, err = asn1.Marshal(pbeParams{Salt: salt, Iterations: o.enc.encryptionIterations})
		}
		if err != nil {
			return ci, err
		}
		if err = pbEncrypt(&ed.EncryptedContentInfo, data, pw); err != nil {
			return ci, err
		}
		ci.ContentType = oidEncryptedDataContentType
		ci.Content.Bytes, err = asn1.Marshal(ed)
		return ci, err
	}
	c0, err := cifra(certBags, o.enc.certAlgorithm)
	if err != nil {
		return nil, err
	}
	c1, err := cifra([]safeBag{keyBag}, nil)
	if err != nil {
		return nil, err
	}
	autenticado, err := asn1.Marshal([]contentInfo{c0, c1})
	if err != nil {
		return nil, err
	}
	if autenticado, err = paraBER(autenticado); err != nil {
		return nil, err
	}
	pdu := pfxPdu{Version: 3}
	if !o.semMAC {
		macSalt := make([]byte, o.enc.saltLen)
		_, _ = rand.Read(macSalt)
		pdu.MacData.Mac.Algorithm.Algorithm = o.enc.macAlgorithm
		pdu.MacData.MacSalt = macSalt
		pdu.MacData.Iterations = o.enc.macIterations
		if err = computeMac(&pdu.MacData, autenticado, pw); err != nil {
			return nil, err
		}
	}
	pdu.AuthSafe.ContentType = oidDataContentType
	pdu.AuthSafe.Content = asn1.RawValue{Class: 2, Tag: 0, IsCompound: true}
	if pdu.AuthSafe.Content.Bytes, err = asn1.Marshal(autenticado); err != nil {
		return nil, err
	}
	out, err := asn1.Marshal(pdu)
	if err != nil {
		return nil, err
	}
	return paraBER(out)
}
