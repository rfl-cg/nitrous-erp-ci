package pfx

import (
	"bytes"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"strings"
	"testing"
	"time"
)

func TestLerIteracoesAltas(t *testing.T) {
	marshal := func(v any) []byte {
		b, err := asn1.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for _, n := range []int{maxIterations + 1, 1 << 31} {
		for _, modo := range []string{"PBE", "PBES2", "MAC", "PBMAC1"} {
			t.Run(modo, func(t *testing.T) {
				var p pfxPdu
				p.Version = 3
				ci := contentInfo{ContentType: oidDataContentType, Content: asn1.RawValue{Class: 2, Tag: 0, IsCompound: true, Bytes: marshal([]byte{0x30, 0})}}
				if modo == "MAC" || modo == "PBMAC1" {
					p.MacData = macData{Mac: digestInfo{Algorithm: pkix.AlgorithmIdentifier{Algorithm: oidSHA256}, Digest: []byte{1}}, Iterations: n}
					if modo == "PBMAC1" {
						b, err := makePBMAC1Parameters([]byte("salt"), n)
						if err != nil {
							t.Fatal(err)
						}
						p.MacData.Mac.Algorithm = pkix.AlgorithmIdentifier{Algorithm: oidPBMAC1, Parameters: asn1.RawValue{FullBytes: b}}
					}
				} else {
					alg := pkix.AlgorithmIdentifier{Algorithm: oidPBEWithSHAAnd3KeyTripleDESCBC, Parameters: asn1.RawValue{FullBytes: marshal(pbeParams{Salt: []byte("salt"), Iterations: n})}}
					if modo == "PBES2" {
						b, err := makePBES2Parameters(bytes.NewReader(make([]byte, 16)), []byte("salt"), n)
						if err != nil {
							t.Fatal(err)
						}
						alg = pkix.AlgorithmIdentifier{Algorithm: oidPBES2, Parameters: asn1.RawValue{FullBytes: b}}
					}
					ed := encryptedData{EncryptedContentInfo: encryptedContentInfo{ContentType: oidDataContentType, ContentEncryptionAlgorithm: alg, EncryptedContent: asn1.RawValue{Class: 2, Tag: 0, Bytes: make([]byte, 16)}}}
					ci = contentInfo{ContentType: oidEncryptedDataContentType, Content: asn1.RawValue{Class: 2, Tag: 0, IsCompound: true, Bytes: marshal(ed)}}
				}
				p.AuthSafe = contentInfo{ContentType: oidDataContentType, Content: asn1.RawValue{Class: 2, Tag: 0, IsCompound: true, Bytes: marshal(marshal([]contentInfo{ci}))}}
				inicio := time.Now()
				_, err := Ler(marshal(p), "")
				if err == nil || !strings.Contains(err.Error(), "iterações") {
					t.Fatalf("esperava erro de iterações: %v", err)
				}
				if time.Since(inicio) > time.Second {
					t.Fatal("recusa demorou mais de um segundo")
				}
			})
		}
	}
}

func TestOctetosCifradosMalformados(t *testing.T) {
	info := encryptedContentInfo{EncryptedContent: asn1.RawValue{Class: 2, Tag: 0, IsCompound: true, Bytes: []byte{4, 2, 1}}}
	params, _ := asn1.Marshal(pbeParams{Salt: []byte("salt"), Iterations: 1})
	info.ContentEncryptionAlgorithm = pkix.AlgorithmIdentifier{Algorithm: oidPBEWithSHAAnd3KeyTripleDESCBC, Parameters: asn1.RawValue{FullBytes: params}}
	_, err := pbDecrypt(info, nil)
	if err == nil || !strings.Contains(err.Error(), "arquivo do certificado corrompido") {
		t.Fatalf("esperava erro de formato: %v", err)
	}
}

func TestLimiteIteracoes(t *testing.T) {
	for _, n := range []int{1, maxIterations} {
		if err := validarIteracoes(n); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []int{-1, 0, maxIterations + 1} {
		if err := validarIteracoes(n); err == nil {
			t.Fatalf("aceitou %d", n)
		}
	}
}

func TestOrcamentoEBags(t *testing.T) {
	marshal := func(v any) []byte {
		b, e := asn1.Marshal(v)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	for _, caso := range []struct {
		nome             string
		quantidade, iter int
		chave            bool
		erro             string
	}{
		{"orçamento", 8, 100_000, true, "orçamento"},
		{"chaves", 9, 1, true, "8 bags"},
		{"bags", 65, 1, false, "64 bags"},
	} {
		t.Run(caso.nome, func(t *testing.T) {
			var bags []safeBag
			for i := 0; i < caso.quantidade; i++ {
				bag := safeBag{Id: oidCertBag, Value: asn1.RawValue{Class: 2, Tag: 0, IsCompound: true, Bytes: []byte{0x30, 0}}}
				if caso.chave {
					bag.Id = oidPKCS8ShroundedKeyBag
					bag.Value.Bytes = marshal(encryptedPrivateKeyInfo{AlgorithmIdentifier: pkix.AlgorithmIdentifier{Algorithm: oidPBEWithSHAAnd3KeyTripleDESCBC, Parameters: asn1.RawValue{FullBytes: marshal(pbeParams{Salt: []byte("salt"), Iterations: caso.iter})}}, EncryptedData: make([]byte, 8)})
				}
				bags = append(bags, bag)
			}
			ci := contentInfo{ContentType: oidDataContentType, Content: asn1.RawValue{Class: 2, Tag: 0, IsCompound: true, Bytes: marshal(marshal(bags))}}
			p := pfxPdu{Version: 3, AuthSafe: contentInfo{ContentType: oidDataContentType, Content: asn1.RawValue{Class: 2, Tag: 0, IsCompound: true, Bytes: marshal(marshal([]contentInfo{ci}))}}}
			inicio := time.Now()
			_, err := Ler(marshal(p), "teste")
			duracao := time.Since(inicio)
			t.Logf("recusa: %s", duracao)
			if err == nil || !strings.Contains(err.Error(), caso.erro) {
				t.Fatalf("erro: %v", err)
			}
			if duracao >= time.Second {
				t.Fatal("recusa deve levar menos de 1 s")
			}
		})
	}
}

func TestIteracoesCompativeis(t *testing.T) {
	p := novaPKI(t)
	for _, n := range []int{2048, 10000, 100000} {
		for _, base := range []*Encoder{LegacyRC2, LegacyDES, Modern2023, Modern2026} {
			enc := *base
			enc.macIterations = n
			enc.encryptionIterations = n
			dados, err := enc.Encode(p.chave, p.folha, nil, "teste")
			if err != nil {
				t.Fatal(err)
			}
			r, err := Ler(dados, "teste")
			confere(t, p, r, err)
		}
	}
}

func TestOrcamentoPEM(t *testing.T) {
	params, _ := asn1.Marshal(pbeParams{Salt: []byte("salt"), Iterations: 100_000})
	info, _ := asn1.Marshal(encryptedPrivateKeyInfo{AlgorithmIdentifier: pkix.AlgorithmIdentifier{Algorithm: oidPBEWithSHAAnd3KeyTripleDESCBC, Parameters: asn1.RawValue{FullBytes: params}}, EncryptedData: make([]byte, 8)})
	dados := bytes.Repeat(pem.EncodeToMemory(&pem.Block{Type: "ENCRYPTED PRIVATE KEY", Bytes: info}), 8)
	inicio := time.Now()
	_, err := Ler(dados, "teste")
	if err == nil || !strings.Contains(err.Error(), "orçamento") {
		t.Fatalf("erro: %v", err)
	}
	if time.Since(inicio) >= time.Second {
		t.Fatal("recusa PEM lenta")
	}
}
