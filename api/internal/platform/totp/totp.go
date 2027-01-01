// Package totp implementa a senha de uso único por tempo (RFC 6238, sobre o HOTP da RFC 4226): HMAC-SHA1, 6 dígitos e
// passo de 30 segundos, o formato que os aplicativos autenticadores (Google Authenticator, 1Password etc.) esperam.
// Só biblioteca padrão; nada é gravado nem registrado em log aqui.
package totp

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // o SHA-1 é o algoritmo padrão do TOTP (RFC 6238); os aplicativos autenticadores o esperam
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"nitrous/api/internal/platform/token"
	"strings"
	"time"
)

const (
	// Passo é a duração de cada código.
	Passo = 30 * time.Second
	// Digitos é o tamanho do código.
	Digitos = 6
	// TamanhoSegredo em bytes (160 bits, o recomendado pela RFC 4226).
	TamanhoSegredo = 20
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// NovoSegredo sorteia um segredo e o devolve em base32 sem preenchimento (o formato dos aplicativos).
func NovoSegredo() (string, error) {
	b := make([]byte, TamanhoSegredo)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return b32.EncodeToString(b), nil
}

// decodificar aceita o segredo com espaços, hífens e minúsculas (como a pessoa o digita).
func decodificar(segredo string) ([]byte, error) {
	s := strings.ToUpper(strings.NewReplacer(" ", "", "-", "", "=", "").Replace(segredo))
	return b32.DecodeString(s)
}

// PassoDe devolve o número do passo (a contagem de 30 s desde 1970) do instante.
func PassoDe(t time.Time) int64 { return t.Unix() / int64(Passo/time.Second) }

// Codigo calcula o código de 6 dígitos de um passo.
func Codigo(segredo string, passo int64) (string, error) {
	k, err := decodificar(segredo)
	if err != nil {
		return "", err
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(passo))
	h := hmac.New(sha1.New, k)
	h.Write(msg[:])
	s := h.Sum(nil)
	o := s[len(s)-1] & 0x0f
	n := (uint32(s[o])&0x7f)<<24 | uint32(s[o+1])<<16 | uint32(s[o+2])<<8 | uint32(s[o+3])
	return fmt.Sprintf("%0*d", Digitos, n%1_000_000), nil
}

// Conferir procura o código entre o passo atual e um passo para cada lado (relógios do celular e do servidor nunca batem
// exatamente). Devolve o passo que bateu. Quem chama deve recusar um passo menor ou igual ao último já usado: um código
// vale uma vez só.
func Conferir(segredo, codigo string, agora time.Time) (passo int64, ok bool) {
	codigo = strings.NewReplacer(" ", "", "-", "").Replace(codigo)
	if len(codigo) != Digitos {
		return 0, false
	}
	base := PassoDe(agora)
	achou := false
	for _, d := range []int64{0, -1, 1} { // sem desvio de tempo curto-circuitando: confere os três sempre
		c, err := Codigo(segredo, base+d)
		if err != nil {
			return 0, false
		}
		if token.Igual(c, codigo) && !achou {
			achou, passo = true, base+d
		}
	}
	return passo, achou
}

// URI monta o endereço otpauth:// que o QR code carrega (formato do Google Authenticator).
func URI(emissor, conta, segredo string) string {
	rotulo := url.PathEscape(emissor) + ":" + url.PathEscape(conta)
	q := url.Values{"secret": {segredo}, "issuer": {emissor}, "algorithm": {"SHA1"}, "digits": {"6"}, "period": {"30"}}
	return "otpauth://totp/" + rotulo + "?" + q.Encode()
}

// Formatar agrupa o segredo de quatro em quatro para a pessoa digitar (JBSW Y3DP ...).
func Formatar(segredo string) string {
	var p []string
	for i := 0; i < len(segredo); i += 4 {
		p = append(p, segredo[i:min(i+4, len(segredo))])
	}
	return strings.Join(p, " ")
}
