// Package token é o lugar único do sorteio de segredos (bytes, base64url, hex, códigos curtos) e do hash SHA-256 de token.
// Desde o Go 1.24 o crypto/rand.Read não devolve erro (aborta o programa se o sistema falhar), por isso nada aqui devolve erro.
package token

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"io"
	"strings"
)

// Novo devolve 128 bits aleatórios em base32 minúsculo, sem preenchimento (26 caracteres).
// Links antigos de 80 bits continuam valendo: só o formato novo mudou de tamanho, não de alfabeto.
func Novo() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
}

// Bytes devolve n bytes do gerador criptográfico.
func Bytes(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}

// URL devolve n bytes aleatórios em base64url sem preenchimento.
func URL(n int) string { return base64.RawURLEncoding.EncodeToString(Bytes(n)) }

// Hex devolve n bytes aleatórios em hexadecimal minúsculo (2n caracteres).
func Hex(n int) string { return hex.EncodeToString(Bytes(n)) }

// Codigo devolve n símbolos do alfabeto, sem viés: bytes acima do maior múltiplo do alfabeto são descartados.
// O alfabeto tem de ter de 1 a 256 símbolos.
func Codigo(n int, alfabeto string) string {
	k := len(alfabeto)
	if k == 0 || k > 256 {
		panic("token.Codigo: alfabeto de 1 a 256 símbolos")
	}
	limite := 256 - 256%k
	out := make([]byte, 0, n)
	for len(out) < n {
		for _, b := range Bytes(n - len(out) + 8) {
			if int(b) < limite && len(out) < n {
				out = append(out, alfabeto[int(b)%k])
			}
		}
	}
	return string(out)
}

// HashHexDe devolve o SHA-256 de b em hexadecimal minúsculo (64 caracteres): a forma para bytes de HashHex (DUP-117).
// Resumo cortado é HashHexDe(b)[:2n]: o hexadecimal dos primeiros n bytes é o começo do hexadecimal inteiro.
func HashHexDe(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// Hash devolve o SHA-256 de s.
func Hash(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}

// HashHexLeitor devolve o SHA-256 em hexadecimal minúsculo de tudo o que o leitor entrega, e quantos bytes foram (arquivo grande, sem
// carregá-lo inteiro na memória).
func HashHexLeitor(r io.Reader) (string, int64, error) {
	h := sha256.New()
	n, err := io.Copy(h, r)
	return hex.EncodeToString(h.Sum(nil)), n, err
}

// HashHex devolve o SHA-256 de s em hexadecimal minúsculo (64 caracteres), a forma que fica guardada no banco.
func HashHex(s string) string { return HashHexDe([]byte(s)) }

// Igual compara um segredo recebido com o configurado em tempo constante. Compara os resumos SHA-256 dos dois, e não os
// textos: subtle.ConstantTimeCompare sai na hora quando os tamanhos diferem, e isso deixaria medir o tamanho do segredo.
// Aqui o tamanho não vaza. É a única comparação de segredo do projeto (DUP-118); fora deste pacote a guarda de arquitetura
// reprova subtle.ConstantTimeCompare.
func Igual(a, b string) bool {
	ha, hb := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(ha[:], hb[:]) == 1
}
