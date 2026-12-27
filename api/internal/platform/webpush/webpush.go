// Package webpush envia notificação push para o navegador (Web Push, RFC 8030) com identificação VAPID (RFC 8292) e
// conteúdo cifrado em aes128gcm (RFC 8291). Sem biblioteca externa: crypto/ecdh, crypto/hkdf e o JWT que o projeto já usa.
// O Enviador é a interface que o resto do ERP conhece; Cliente fala com o serviço de push do navegador e PushFalsoEnviador (testes e E2E)
// só guarda o que receberia, para nenhum teste mandar push de verdade.
package webpush

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"nitrous/api/internal/platform/rede"
	"nitrous/api/internal/platform/token"
)

// Assinatura é o que o navegador entrega ao assinar: o endereço do serviço de push e as chaves do aparelho (base64url).
type Assinatura struct {
	Endpoint string
	P256dh   string
	Auth     string
}

// Enviador entrega uma carga (já em JSON) a um aparelho. ErrExpirada = o aparelho cancelou ou o navegador esqueceu a assinatura.
type Enviador interface {
	// Enviar entrega a carga; urgencia é «normal» ou «low» (cabeçalho Urgency do RFC 8030: aparelho dormindo só acorda no normal).
	Enviar(ctx context.Context, a Assinatura, carga []byte, urgencia string) error
	// ValidarEndpoint recusa o endereço de push que não é de um serviço de push de verdade (SSRF): https, porta 443, sem usuário,
	// nome que resolve só para endereço público e, em produção, só os serviços de push conhecidos.
	ValidarEndpoint(ctx context.Context, endpoint string) error
	// ChavePublica é a chave VAPID (base64url) que o navegador usa para assinar; vazia = push desligado.
	ChavePublica() string
}

// ErrExpirada: o serviço de push respondeu 404 ou 410; a assinatura deve ser apagada.
var ErrExpirada = errors.New("webpush: assinatura expirada")

var b64 = base64.RawURLEncoding

// decodifica aceita base64url com ou sem preenchimento (os navegadores variam).
func decodifica(s string) ([]byte, error) {
	for len(s) > 0 && s[len(s)-1] == '=' {
		s = s[:len(s)-1]
	}
	return b64.DecodeString(s)
}

// Cliente é o enviador de verdade.
type Cliente struct {
	pub     string
	priv    *ecdsa.PrivateKey
	assunto string
	http    *http.Client
	hosts   []string // serviços de push aceitos («exemplo.com» ou «*.exemplo.com»); vazio = qualquer host público
}

// HostsConhecidos são os serviços de push dos navegadores (produção aceita só estes, salvo NITROUS_PUSH_HOSTS).
var HostsConhecidos = []string{"fcm.googleapis.com", "*.push.apple.com", "*.push.services.mozilla.com", "*.notify.windows.com"}

// ComHosts restringe os endereços de push aos serviços informados (vazio = sem restrição de nome).
func (c *Cliente) ComHosts(hosts []string) *Cliente {
	c.hosts = hosts
	return c
}

func hostPermitido(host string, hosts []string) bool {
	if len(hosts) == 0 {
		return true
	}
	host = strings.ToLower(host)
	for _, h := range hosts {
		h = strings.ToLower(strings.TrimSpace(h))
		if suf, ok := strings.CutPrefix(h, "*"); ok && strings.HasPrefix(suf, ".") {
			if strings.HasSuffix(host, suf) {
				return true
			}
		} else if host == h {
			return true
		}
	}
	return false
}

// formaEndpoint confere o que não depende de rede: https, porta 443, sem usuário e sem fragmento.
func formaEndpoint(endpoint string, so443 bool) (*url.URL, error) {
	u, motivo := rede.ValidarURL(endpoint, rede.Regras{SoHTTPS: true, ExigeHost: true, SemUsuario: true, SemFragmento: true})
	if motivo != rede.URLOk {
		return nil, errors.New("endereço de push inválido")
	}
	if p := u.Port(); so443 && p != "" && p != "443" {
		return nil, errors.New("endereço de push inválido: só a porta 443")
	}
	return u, nil
}

// ValidarChaves confere as chaves do aparelho: ponto P-256 de 65 bytes e segredo de 16 bytes.
func ValidarChaves(p256dh, auth string) error {
	pub, err := decodifica(p256dh)
	if err != nil || len(pub) != 65 {
		return errors.New("chave p256dh inválida")
	}
	if _, err := ecdh.P256().NewPublicKey(pub); err != nil {
		return errors.New("chave p256dh inválida")
	}
	if a, err := decodifica(auth); err != nil || len(a) != 16 {
		return errors.New("segredo auth inválido")
	}
	return nil
}

func (c *Cliente) ValidarEndpoint(ctx context.Context, endpoint string) error {
	u, err := formaEndpoint(endpoint, true)
	if err != nil {
		return err
	}
	if !hostPermitido(u.Hostname(), c.hosts) {
		return errors.New("este endereço não é de um serviço de push conhecido")
	}
	if _, err := (rede.Politica{}).Resolver(ctx, u.Hostname()); err != nil {
		return errors.New("endereço de push recusado: " + err.Error())
	}
	return nil
}

// Novo monta o cliente com o par VAPID (chave pública de 65 bytes e privada de 32, em base64url). Assunto: «mailto:» ou https.
func Novo(publica, privada, assunto string) (*Cliente, error) {
	raw, err := decodifica(privada)
	if err != nil {
		return nil, fmt.Errorf("NITROUS_VAPID_PRIVATE inválida: %w", err)
	}
	k, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), raw)
	if err != nil {
		return nil, fmt.Errorf("NITROUS_VAPID_PRIVATE inválida: %w", err)
	}
	pubBytes, err := k.PublicKey.Bytes() // ponto não comprimido (65 bytes), o formato que o VAPID exige
	if err != nil {
		return nil, fmt.Errorf("NITROUS_VAPID_PRIVATE inválida: %w", err)
	}
	esperada := b64.EncodeToString(pubBytes)
	if p, err := decodifica(publica); err != nil || b64.EncodeToString(p) != esperada {
		return nil, errors.New("NITROUS_VAPID_PUBLIC não corresponde à NITROUS_VAPID_PRIVATE")
	}
	if assunto == "" {
		assunto = "mailto:suporte@nitrous.com.br"
	}
	if !strings.HasPrefix(assunto, "mailto:") && !strings.HasPrefix(assunto, "https:") {
		return nil, errors.New("NITROUS_VAPID_SUBJECT deve começar com mailto: ou https:")
	}
	// cliente que não segue redirecionamento, recusa endereço interno e de metadados na hora de conectar
	return &Cliente{pub: esperada, priv: k, assunto: assunto, http: (rede.Politica{}).Cliente(15 * time.Second)}, nil
}

// GerarChaves cria um par VAPID novo (para o `nitrous` imprimir na primeira configuração e para os testes).
func GerarChaves() (publica, privada string, err error) {
	k, err := ecdh.P256().GenerateKey(rand.Reader) //token:ok par de chaves VAPID (criptografia, não é token)
	if err != nil {
		return "", "", err
	}
	return b64.EncodeToString(k.PublicKey().Bytes()), b64.EncodeToString(k.Bytes()), nil
}

func (c *Cliente) ChavePublica() string { return c.pub }

func (c *Cliente) Enviar(ctx context.Context, a Assinatura, carga []byte, urgencia string) error {
	u, err := formaEndpoint(a.Endpoint, false) // a porta já foi conferida ao assinar
	if err != nil {
		return fmt.Errorf("webpush: %w", err)
	}
	if !hostPermitido(u.Hostname(), c.hosts) { // a lista pode ter encolhido depois de o aparelho assinar (NITROUS_PUSH_HOSTS)
		return errors.New("webpush: o endereço não é de um serviço de push permitido")
	}
	corpo, err := Cifrar(a, carga)
	if err != nil {
		return err
	}
	tok, err := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{"aud": u.Scheme + "://" + u.Host, "exp": time.Now().Add(12 * time.Hour).Unix(), "sub": c.assunto}).SignedString(c.priv)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.Endpoint, bytes.NewReader(corpo))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "vapid t="+tok+", k="+c.pub)
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", strconv.Itoa(24*3600))
	if urgencia != "low" {
		urgencia = "normal"
	}
	req.Header.Set("Urgency", urgencia)
	res, err := c.http.Do(req)
	if err != nil {
		// O erro do cliente HTTP traz o endereço inteiro (url.Error); o endereço identifica o aparelho e não vai para o log.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("webpush: falha ao falar com o serviço de push: %w", err)
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		return ErrExpirada
	case res.StatusCode >= 300:
		return fmt.Errorf("webpush: o serviço de push respondeu %d", res.StatusCode)
	}
	return nil
}

// Cifrar monta o corpo de uma mensagem aes128gcm (RFC 8291) para o aparelho da assinatura.
func Cifrar(a Assinatura, carga []byte) ([]byte, error) {
	uaPub, err := decodifica(a.P256dh)
	if err != nil {
		return nil, fmt.Errorf("webpush: chave do aparelho inválida: %w", err)
	}
	segredoAuth, err := decodifica(a.Auth)
	if err != nil || len(segredoAuth) == 0 {
		return nil, errors.New("webpush: segredo de autenticação inválido")
	}
	efemera, err := ecdh.P256().GenerateKey(rand.Reader) //token:ok chave efêmera do ECDH do RFC 8291 (criptografia, não é token)
	if err != nil {
		return nil, err
	}
	sal := token.Bytes(16)
	return cifrarCom(uaPub, segredoAuth, efemera, sal, carga)
}

// cifrarCom é a cifra com a chave efêmera e o sal dados (separada de Cifrar para o teste do apêndice A do RFC 8291).
func cifrarCom(uaPub, segredoAuth []byte, efemera *ecdh.PrivateKey, sal, carga []byte) ([]byte, error) {
	uaKey, err := ecdh.P256().NewPublicKey(uaPub)
	if err != nil {
		return nil, fmt.Errorf("webpush: chave do aparelho inválida: %w", err)
	}
	compartilhado, err := efemera.ECDH(uaKey)
	if err != nil {
		return nil, err
	}
	asPub := efemera.PublicKey().Bytes()
	prkChave, err := hkdf.Extract(sha256.New, compartilhado, segredoAuth)
	if err != nil {
		return nil, err
	}
	info := append(append([]byte("WebPush: info\x00"), uaPub...), asPub...)
	ikm, err := hkdf.Expand(sha256.New, prkChave, string(info), 32)
	if err != nil {
		return nil, err
	}
	prk, err := hkdf.Extract(sha256.New, ikm, sal)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	bloco, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(bloco)
	if err != nil {
		return nil, err
	}
	const tamRegistro = 4096
	if len(carga) > tamRegistro-86-16 {
		return nil, errors.New("webpush: carga grande demais (máx. ~3,9 KB)")
	}
	cifrado := gcm.Seal(nil, nonce, append(append([]byte{}, carga...), 0x02), nil)
	out := make([]byte, 0, 86+len(cifrado))
	out = append(out, sal...)
	out = binary.BigEndian.AppendUint32(out, tamRegistro)
	out = append(out, byte(len(asPub)))
	out = append(out, asPub...)
	return append(out, cifrado...), nil
}

// EnvioPush é uma entrega registrada pelo PushFalsoEnviador.
type EnvioPush struct {
	Assinatura Assinatura
	Carga      []byte
	Urgencia   string
}

// PushFalsoEnviador não fala com a rede: guarda o que receberia. Só existe fora de produção (testes e E2E).
type PushFalsoEnviador struct {
	Chave string

	mu        sync.Mutex
	enviados  []EnvioPush
	Expiradas map[string]bool // endpoints que respondem «expirada»
}

// NovoFalso cria o enviador falso com uma chave pública VAPID de mentira, mas bem formada.
func NovoFalso() *PushFalsoEnviador {
	pub, _, _ := GerarChaves()
	return &PushFalsoEnviador{Chave: pub, Expiradas: map[string]bool{}}
}

func (f *PushFalsoEnviador) ChavePublica() string { return f.Chave }

// ValidarEndpoint do falso confere só a forma (nenhuma consulta de DNS: os testes usam nomes inventados).
func (f *PushFalsoEnviador) ValidarEndpoint(_ context.Context, endpoint string) error {
	_, err := formaEndpoint(endpoint, true)
	return err
}

func (f *PushFalsoEnviador) Enviar(_ context.Context, a Assinatura, carga []byte, urgencia string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Expiradas[a.Endpoint] {
		return ErrExpirada
	}
	f.enviados = append(f.enviados, EnvioPush{a, append([]byte(nil), carga...), urgencia})
	return nil
}

// Enviados devolve uma cópia do que foi entregue até agora.
func (f *PushFalsoEnviador) Enviados() []EnvioPush {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]EnvioPush(nil), f.enviados...)
}

// Limpar esquece o que foi entregue.
func (f *PushFalsoEnviador) Limpar() {
	f.mu.Lock()
	f.enviados = nil
	f.mu.Unlock()
}
