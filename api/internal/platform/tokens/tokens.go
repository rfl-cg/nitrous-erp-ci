// Package tokens assina e confere os JWT HS256 do Nitrous com uma chave por finalidade (SEG-13).
//
// Cada finalidade (acesso do usuário, portal do contador, e-mail pendente) usa uma subchave HKDF da NITROUS_JWT_SECRET
// (platform/segredo.Subchave) e um «aud» próprio: um token de uma finalidade não assina nem abre a de outra, mesmo que alguém
// monte um token com o «typ» ou os campos certos.
//
// Janela de transição: antes desta mudança todos os tokens eram assinados com a própria NITROUS_JWT_SECRET. Para o deploy não
// derrubar sessão aberta, durante Compat a partir do início do processo o token assinado com a chave antiga ainda é aceito (sem
// conferir o «aud», que ele não tem). Compat 0 desliga. Veja PENDENCIAS.md (SEG-13).
package tokens

import (
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"nitrous/api/internal/platform/segredo"
)

// Finalidades (rótulos HKDF).
const (
	Acesso        = "acesso"
	Contador      = "contador"
	EmailPendente = "email-pendente"
)

// CompatPadrao é a janela de transição padrão (NITROUS_JWT_COMPAT_MIN). Cobre o token de acesso (15 min) com folga.
const CompatPadrao = 20 * time.Minute

// Chaves guarda o segredo mestre e as subchaves por finalidade.
type Chaves struct {
	mestre []byte
	subs   map[string][]byte
	// Compat é quanto tempo, contado de Inicio, o token da chave antiga ainda vale. Zero desliga.
	Compat time.Duration
	// Inicio é o instante em que esta instância subiu (a janela conta daqui).
	Inicio time.Time
}

// Novas deriva as subchaves de secret. Uma finalidade desconhecida também funciona (derivada na hora).
func Novas(secret string, inicio time.Time) *Chaves {
	c := &Chaves{mestre: []byte(secret), subs: map[string][]byte{}, Compat: CompatPadrao, Inicio: inicio}
	for _, f := range []string{Acesso, Contador, EmailPendente} {
		c.subs[f] = c.derivar(f)
	}
	return c
}

func (c *Chaves) derivar(f string) []byte {
	k, err := segredo.Subchave(c.mestre, "nitrous-jwt:"+f)
	if err != nil { // HKDF-SHA256 só falha acima de 8160 bytes
		panic(err)
	}
	return k
}

// Chave devolve a subchave da finalidade.
func (c *Chaves) Chave(f string) []byte {
	if k, ok := c.subs[f]; ok {
		return k
	}
	return c.derivar(f)
}

// Aud é o «aud» das finalidades.
func Aud(f string) string { return "nitrous-" + f }

// Assinar assina com a chave da finalidade. Quem chama põe Audience: jwt.ClaimStrings{tokens.Aud(f)} nos claims.
func (c *Chaves) Assinar(f string, cl jwt.Claims) (string, error) {
	return jwt.NewWithClaims(jwt.SigningMethodHS256, cl).SignedString(c.Chave(f))
}

// Ler confere assinatura, validade e «aud» da finalidade e preenche dst. Se só a assinatura não bate e a janela de transição
// ainda vale, tenta a chave antiga. antigo diz se o token veio da chave antiga.
func (c *Chaves) Ler(token string, dst jwt.Claims, f string, agora func() time.Time) (antigo bool, err error) {
	opc := []jwt.ParserOption{jwt.WithValidMethods([]string{"HS256"}), jwt.WithTimeFunc(agora)}
	_, err = jwt.ParseWithClaims(token, dst, func(*jwt.Token) (any, error) { return c.Chave(f), nil }, append(opc, jwt.WithAudience(Aud(f)))...)
	if err == nil || !errors.Is(err, jwt.ErrTokenSignatureInvalid) || !c.naJanela(agora()) {
		return false, err
	}
	_, err2 := jwt.ParseWithClaims(token, dst, func(*jwt.Token) (any, error) { return c.mestre, nil }, opc...)
	return err2 == nil, err2
}

func (c *Chaves) naJanela(agora time.Time) bool {
	return c.Compat > 0 && agora.Before(c.Inicio.Add(c.Compat))
}
