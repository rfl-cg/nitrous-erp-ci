package storage

import (
	"encoding/hex"
	"net/http"
	"sort"
	"strings"
	"time"

	"nitrous/api/internal/platform/segredo"
	"nitrous/api/internal/platform/token"
)

// Assinatura AWS Signature V4 mínima para S3 (R2, MinIO): só o que o cliente de s3.go precisa.

// hmacSHA256 é o passo da cadeia de chaves da SigV4; a conta é a única do produto (segredo.HMAC, DUP-259).
func hmacSHA256(key []byte, data string) []byte { return segredo.HMAC(key, []byte(data)) }

// uriEncode codifica como o S3 espera: só A-Z a-z 0-9 - _ . ~ ficam; "/" fica quando preservaBarra.
func uriEncode(s string, preservaBarra bool) string {
	const hexa = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-', c == '_', c == '.', c == '~':
			b.WriteByte(c)
		case c == '/' && preservaBarra:
			b.WriteByte(c)
		default:
			b.WriteByte('%')
			b.WriteByte(hexa[c>>4])
			b.WriteByte(hexa[c&15])
		}
	}
	return b.String()
}

// assinar acrescenta Authorization, x-amz-date e x-amz-content-sha256 à requisição. Assina todos os cabeçalhos x-amz-*
// já presentes, mais host.
func assinar(req *http.Request, acesso, chaveSecreta, regiao, payloadHash string, agora time.Time) {
	agora = agora.UTC()
	data := agora.Format("20060102T150405Z")
	dia := agora.Format("20060102")
	req.Header.Set("x-amz-date", data)
	req.Header.Set("x-amz-content-sha256", payloadHash)

	nomes := []string{"host"}
	valores := map[string]string{"host": req.URL.Host}
	for k, v := range req.Header {
		lk := strings.ToLower(k)
		if strings.HasPrefix(lk, "x-amz-") {
			nomes = append(nomes, lk)
			valores[lk] = strings.TrimSpace(strings.Join(v, ","))
		}
	}
	sort.Strings(nomes)
	var canonCab strings.Builder
	for _, n := range nomes {
		canonCab.WriteString(n + ":" + valores[n] + "\n")
	}
	assinados := strings.Join(nomes, ";")

	// Consulta canônica: pares codificados, ordenados pelo nome e, no empate, pelo valor (não pelo texto «nome=valor»: com
	// nomes que um é prefixo do outro, como «a» e «a-b», a ordem seria outra).
	type par struct{ k, v string }
	q := req.URL.Query()
	pares := make([]par, 0, len(q))
	for k, vs := range q {
		for _, v := range vs {
			pares = append(pares, par{uriEncode(k, false), uriEncode(v, false)})
		}
	}
	sort.Slice(pares, func(i, j int) bool {
		if pares[i].k != pares[j].k {
			return pares[i].k < pares[j].k
		}
		return pares[i].v < pares[j].v
	})
	consulta := make([]string, len(pares))
	for i, p := range pares {
		consulta[i] = p.k + "=" + p.v
	}

	canonica := strings.Join([]string{
		req.Method,
		uriEncode(req.URL.Path, true),
		strings.Join(consulta, "&"),
		canonCab.String(),
		assinados,
		payloadHash,
	}, "\n")

	escopo := dia + "/" + regiao + "/s3/aws4_request"
	paraAssinar := "AWS4-HMAC-SHA256\n" + data + "\n" + escopo + "\n" + token.HashHexDe([]byte(canonica))
	k := hmacSHA256([]byte("AWS4"+chaveSecreta), dia)
	k = hmacSHA256(k, regiao)
	k = hmacSHA256(k, "s3")
	k = hmacSHA256(k, "aws4_request")
	assinatura := hex.EncodeToString(hmacSHA256(k, paraAssinar))
	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+acesso+"/"+escopo+", SignedHeaders="+assinados+", Signature="+assinatura)
}
