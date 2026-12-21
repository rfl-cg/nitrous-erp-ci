package segredo

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
)

// HMAC é o HMAC-SHA256 das partes, concatenadas na ordem, com a chave, em bytes crus. É a única conta do produto: quem precisa
// de outro formato (base64, bytes dentro de um token) codifica o resultado (DUP-259).
func HMAC(chave []byte, partes ...[]byte) []byte {
	m := hmac.New(sha256.New, chave)
	for _, p := range partes {
		m.Write(p)
	}
	return m.Sum(nil)
}

// HMACHex é o HMAC das partes com a chave em hexadecimal minúsculo. É o formato de quase toda assinatura do produto (avisos de
// canais, webhooks, links, hashes de código) (DUP-257).
func HMACHex(chave []byte, partes ...[]byte) string {
	return hex.EncodeToString(HMAC(chave, partes...))
}

// HMACHexIgual diz, EM TEMPO CONSTANTE, se recebido (hexadecimal em qualquer caixa) é o HMACHex das partes com a chave. Hexadecimal
// inválido ou de outro tamanho não confere. Quem recebe o valor de um cabeçalho tira os espaços antes.
func HMACHexIgual(chave []byte, recebido string, partes ...[]byte) bool {
	r, err := hex.DecodeString(recebido)
	if err != nil {
		return false
	}
	return hmac.Equal(r, HMAC(chave, partes...))
}
