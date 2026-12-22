package texto

import (
	netmail "net/mail"
	"strings"
	"unicode"
)

// tamanhoMaxEmail é o limite prático de um endereço (RFC 5321: caminho de 256 octetos menos os «<>»); o número mora em MaxEmail.
const tamanhoMaxEmail = MaxEmail

// EmailValido diz se s é só um endereço de e-mail completo, como «nome@empresa.com.br» (DUP-100): sem nome na frente
// («Fulano <a@b.com>»), sem espaço nem caractere de controle, com até 254 bytes e domínio com ponto que não começa nem
// termina em ponto. Não apara nem muda a caixa: quem recebe texto do usuário apara antes (ou usa NormalizarEmail).
// É a validação única de e-mail do produto; net/mail só aparece aqui e em platform/mail.
func EmailValido(s string) bool {
	if s == "" || len(s) > tamanhoMaxEmail || strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) {
		return false
	}
	a, err := netmail.ParseAddress(s)
	if err != nil || a.Address != s {
		return false
	}
	dom := s[strings.LastIndex(s, "@")+1:]
	return strings.Contains(dom, ".") && !strings.HasPrefix(dom, ".") && !strings.HasSuffix(dom, ".")
}

// EnderecoEmail apara s e devolve o endereço de destino de um envio: o próprio texto quando já é EmailValido, ou o
// endereço de dentro de «Fulano <a@b.com>» (forma que cadastros antigos guardaram e que o envio sempre aceitou), desde
// que ele seja EmailValido. Só para caminhos que leem ou enviam; quem grava exige EmailValido.
func EnderecoEmail(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if EmailValido(s) {
		return s, true
	}
	if a, err := netmail.ParseAddress(s); err == nil && EmailValido(a.Address) {
		return a.Address, true
	}
	return "", false
}

// NormalizarEmail apara os espaços e põe em minúsculas: a forma em que o e-mail é gravado e comparado.
func NormalizarEmail(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// TemArroba diz se o texto tem «@»: pode ser um endereço ou um pedaço dele (busca, máscara). Não valida: para isso é EmailValido.
func TemArroba(s string) bool { return strings.IndexByte(s, '@') >= 0 }
