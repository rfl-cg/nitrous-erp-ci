package sefaz

import (
	"crypto/x509"
	"encoding/asn1"

	"nitrous/api/internal/platform/br"
)

var (
	oidSAN       = asn1.ObjectIdentifier{2, 5, 29, 17}
	oidICPCNPJ   = asn1.ObjectIdentifier{2, 16, 76, 1, 3, 3}
	oidICPPessoa = asn1.ObjectIdentifier{2, 16, 76, 1, 3, 1}
)

// DocumentoICP devolve o CNPJ (14 dígitos) ou, na falta, o CPF (11 dígitos) gravado nos campos
// otherName do ICP-Brasil (OIDs 2.16.76.1.3.3 e 2.16.76.1.3.1). Vazio se o certificado não os traz.
func DocumentoICP(c *x509.Certificate) string {
	if c == nil {
		return ""
	}
	for _, ext := range c.Extensions {
		if !ext.Id.Equal(oidSAN) {
			continue
		}
		var nomes asn1.RawValue
		if rest, err := asn1.Unmarshal(ext.Value, &nomes); err != nil || len(rest) != 0 {
			return ""
		}
		var cnpj, cpf string
		corpo := nomes.Bytes
		for len(corpo) > 0 {
			var gn asn1.RawValue
			var err error
			if corpo, err = asn1.Unmarshal(corpo, &gn); err != nil {
				break
			}
			if gn.Class != asn1.ClassContextSpecific || gn.Tag != 0 {
				continue
			}
			var oid asn1.ObjectIdentifier
			resto, err := asn1.Unmarshal(gn.Bytes, &oid)
			if err != nil {
				continue
			}
			var val asn1.RawValue
			if _, err = asn1.Unmarshal(resto, &val); err != nil {
				continue
			}
			var txt asn1.RawValue
			if _, err = asn1.Unmarshal(val.Bytes, &txt); err != nil {
				continue
			}
			t := string(txt.Bytes)
			switch {
			case oid.Equal(oidICPCNPJ) && len(t) == 14 && br.DocCNPJ(t) == t && br.ValidCNPJ(t):
				cnpj = t
			case oid.Equal(oidICPPessoa) && len(t) >= 19 && br.SoDigitos(t[8:19]) && br.ValidCPF(t[8:19]):
				cpf = t[8:19]
			}
		}
		if cnpj != "" {
			return cnpj
		}
		return cpf
	}
	return ""
}
