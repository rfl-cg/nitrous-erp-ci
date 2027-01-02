package app

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/rede"
)

// cfAccess confere o cabeçalho Cf-Access-Jwt-Assertion que o Cloudflare Access anexa a cada requisição autorizada (assinatura RS256
// pelas chaves do time, emissor e AUD da aplicação). Sem isso, qualquer conta Cloudflare que aponte um nome para o servidor e
// mande «Host: console...» passaria pela checagem de IP do Cloudflare (SEG-08, item 5).
type cfAccess struct {
	emissor string // https://<time>.cloudflareaccess.com
	aud     string
	jwks    string // endereço das chaves públicas do time
	cliente *http.Client

	mu       sync.Mutex
	chaves   map[string]*rsa.PublicKey
	buscouEm time.Time
}

// novoCFAccess devolve nil quando o time ou o AUD estão vazios (verificação desligada: comportamento anterior).
func novoCFAccess(time_, aud string) *cfAccess {
	time_ = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(time_), "https://"), "http://"), "/")
	aud = strings.TrimSpace(aud)
	if time_ == "" || aud == "" {
		return nil
	}
	return &cfAccess{emissor: "https://" + time_, aud: aud, jwks: "https://" + time_ + "/cdn-cgi/access/certs", cliente: &http.Client{Timeout: 5 * time.Second, CheckRedirect: rede.SemRedirecionar}}
}

func (c *cfAccess) chave(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	c.mu.Lock()
	if k, ok := c.chaves[kid]; ok {
		c.mu.Unlock()
		return k, nil
	}
	// kid desconhecido (ou primeira busca que falhou): busca de novo, no máximo uma vez por minuto, para quem manda kid inventado
	// não virar carga no Cloudflare. O relógio anda antes da busca, e a busca roda sem segurar o mutex.
	if !c.buscouEm.IsZero() && time.Since(c.buscouEm) < time.Minute {
		c.mu.Unlock()
		return nil, fmt.Errorf("chave %q desconhecida", kid)
	}
	c.buscouEm = time.Now()
	c.mu.Unlock()
	// A busca não herda o cancelamento do pedido: quem derruba a conexão no meio não deixa o freio de um minuto armado com o cache vazio
	// (o cliente HTTP já tem tempo limite de 5 s).
	novas, err := c.baixar(context.WithoutCancel(ctx))
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.chaves = novas
	c.mu.Unlock()
	if k, ok := novas[kid]; ok {
		return k, nil
	}
	return nil, fmt.Errorf("chave %q desconhecida", kid)
}

func (c *cfAccess) baixar(ctx context.Context) (map[string]*rsa.PublicKey, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, c.jwks, nil)
	res, err := c.cliente.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("chaves do Access: HTTP %d", res.StatusCode)
	}
	var doc struct {
		Keys []struct{ Kid, Kty, N, E string } `json:"keys"`
	}
	if err := rede.LerJSON(res.Body, 1<<20, &doc); err != nil {
		if errors.Is(err, rede.ErrCorpoGrande) {
			return nil, fmt.Errorf("chaves do Access: %w", err)
		}
		return nil, err
	}
	novas := map[string]*rsa.PublicKey{}
	for _, k := range doc.Keys {
		if k.Kty != "RSA" {
			continue
		}
		n, err1 := base64.RawURLEncoding.DecodeString(k.N)
		e, err2 := base64.RawURLEncoding.DecodeString(k.E)
		if err1 != nil || err2 != nil {
			continue
		}
		novas[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
	}
	return novas, nil
}

// confere valida o JWT e devolve o e-mail que ele traz (vazio em token sem e-mail, como o de serviço).
func (c *cfAccess) confere(r *http.Request) (string, bool) {
	tok := r.Header.Get("Cf-Access-Jwt-Assertion")
	if tok == "" {
		return "", false
	}
	claims := jwt.MapClaims{}
	_, err := jwt.ParseWithClaims(tok, claims, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		return c.chave(r.Context(), kid)
	}, jwt.WithValidMethods([]string{"RS256"}), jwt.WithIssuer(c.emissor), jwt.WithAudience(c.aud), jwt.WithExpirationRequired(), jwt.WithLeeway(30*time.Second))
	if err != nil {
		slog.WarnContext(r.Context(), "console: Cf-Access-Jwt-Assertion recusado", "err", err)
		return "", false
	}
	email, _ := claims["email"].(string)
	return email, true
}

// exigeCFAccess recusa (404) as rotas do console no host do console quando faltam a assinatura do Cloudflare Access. Com v nil
// (time ou AUD não configurados) não faz nada.
func exigeCFAccess(host string, v *cfAccess) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if v == nil || host == "" {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if hostSemPorta(r.Host) == host && rotaDoConsole(r.URL.Path) {
				email, ok := v.confere(r)
				if !ok {
					http.NotFound(w, r)
					return
				}
				r = r.WithContext(authctx.WithEmailDoAccess(r.Context(), email))
			}
			next.ServeHTTP(w, r)
		})
	}
}
