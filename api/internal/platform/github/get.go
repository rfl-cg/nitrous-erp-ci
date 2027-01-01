package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"nitrous/api/internal/platform/rede"
)

const (
	tetoLeitura    = 8 << 20  // corpo máximo aceito de uma leitura
	tetoCache      = 1 << 20  // acima disso a resposta não é guardada
	tetoCacheTotal = 16 << 20 // soma dos corpos guardados por cliente; passando disso, o cache recomeça
	tetoRecusa     = 64 << 10 // o que se lê de uma recusa para reconhecer o limite
	maxEspera      = time.Hour
)

var (
	// ErrNaoEncontrado: o GitHub respondeu 404 (inexistente ou sem acesso do token).
	ErrNaoEncontrado = errors.New("não encontrado no GitHub")

	reRepo    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+$`)
	reProxima = regexp.MustCompile(`<([^>]*)>\s*;\s*rel="next"`)
)

// ErroLimite: o GitHub pediu espera (403 ou 429). Até Ate o cliente nem chama.
type ErroLimite struct{ Ate time.Time }

func (e *ErroLimite) Error() string {
	return "limite de uso do GitHub atingido até " + e.Ate.UTC().Format(time.RFC3339)
}

// Resposta descreve uma leitura: Proxima é o endereço da página seguinte (cabeçalho Link), para GetPagina; DoCache diz que o GitHub
// respondeu 304 e o conteúdo é o guardado.
type Resposta struct {
	Proxima string
	DoCache bool
}

type entradaCache struct {
	etag, proxima string
	corpo         []byte
}

// caminhoValido recusa segmentos «.» e «..» (também escritos com %2e), consulta e fragmento. «a...b», do compare, é um segmento comum.
func caminhoValido(caminho string) bool {
	if caminho == "" {
		return true
	}
	decodificado, err := url.PathUnescape(caminho)
	if err != nil || !strings.HasPrefix(caminho, "/") || strings.ContainsAny(caminho, "?#\\") {
		return false
	}
	for _, s := range strings.Split(decodificado, "/") {
		if s == "." || s == ".." {
			return false
		}
	}
	return true
}

// Get lê /repos/{repo}{caminho} para dentro de saida, com cache por ETag e respeito ao limite de uso.
func (c *Cliente) Get(ctx context.Context, repo, caminho string, q url.Values, saida any) (Resposta, error) {
	_, nome, _ := strings.Cut(repo, "/")
	if !reRepo.MatchString(repo) || nome == "." || nome == ".." || !caminhoValido(caminho) {
		return Resposta{}, errors.New("pedido inválido")
	}
	u := c.base() + "/repos/" + repo + caminho
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return c.ler(ctx, u, saida)
}

// GetPagina lê a página seguinte devolvida em Resposta.Proxima. Só aceita o mesmo servidor da base: o token não vai a outro lugar.
func (c *Cliente) GetPagina(ctx context.Context, proxima string, saida any) (Resposta, error) {
	b, errB := url.Parse(c.base())
	p, errP := url.Parse(proxima)
	if errB != nil || errP != nil || p.Scheme != b.Scheme || p.Host != b.Host {
		return Resposta{}, errors.New("pedido inválido")
	}
	return c.ler(ctx, proxima, saida)
}

func (c *Cliente) ler(ctx context.Context, endereco string, saida any) (Resposta, error) {
	c.mu.Lock()
	ate, guardada := c.bloqueadoAte, c.cache[endereco]
	c.mu.Unlock()
	if time.Now().Before(ate) {
		return Resposta{}, &ErroLimite{ate}
	}
	req, err := c.pedido(ctx, http.MethodGet, endereco, nil)
	if err != nil {
		return Resposta{}, err
	}
	if guardada.etag != "" {
		req.Header.Set("If-None-Match", guardada.etag)
	}
	res, err := c.http().Do(req)
	if err != nil {
		return Resposta{}, errors.New("falha de rede ao falar com o GitHub")
	}
	defer res.Body.Close()
	nova, r := entradaCache{}, Resposta{}
	switch {
	case res.StatusCode == http.StatusNotModified && guardada.etag != "":
		nova, r.DoCache = guardada, true
	case res.StatusCode == http.StatusOK:
		nova.etag = res.Header.Get("ETag")
		if m := reProxima.FindStringSubmatch(res.Header.Get("Link")); m != nil {
			nova.proxima = m[1]
		}
		if nova.corpo, err = rede.LerCorpo(res.Body, tetoLeitura); err != nil {
			return Resposta{}, errors.New("resposta inesperada do GitHub")
		}
	case res.StatusCode == http.StatusNotFound:
		return Resposta{}, ErrNaoEncontrado
	default:
		if ate, ok := c.recusa(res, time.Now()); ok {
			return Resposta{}, &ErroLimite{ate}
		}
		return Resposta{}, fmt.Errorf("GitHub respondeu %d", res.StatusCode)
	}
	if json.Unmarshal(nova.corpo, saida) != nil {
		return Resposta{}, errors.New("resposta inesperada do GitHub")
	}
	r.Proxima = nova.proxima
	c.guardar(endereco, nova, r.DoCache)
	return r, nil
}

// guardar mantém o cache por ETag dentro do teto em bytes e zera a contagem de recusas: a leitura deu certo.
func (c *Cliente) guardar(endereco string, nova entradaCache, doCache bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seguidas = 0
	if doCache || nova.etag == "" || len(nova.corpo) > tetoCache {
		return
	}
	c.cacheBytes -= len(c.cache[endereco].corpo)
	if c.cache == nil || c.cacheBytes+len(nova.corpo) > tetoCacheTotal {
		c.cache, c.cacheBytes = map[string]entradaCache{}, 0
	}
	c.cache[endereco] = nova
	c.cacheBytes += len(nova.corpo)
}

// recusa diz até quando esperar quando o GitHub recusa por limite de uso, e guarda o prazo no cliente. O limite secundário pode vir
// sem Retry-After e com saldo: é reconhecido pela mensagem, e a espera começa em 1 minuto e dobra a cada recusa seguida. Um 403 sem
// nenhum desses sinais é falta de permissão, não limite.
func (c *Cliente) recusa(res *http.Response, agora time.Time) (time.Time, bool) {
	if res.StatusCode != http.StatusForbidden && res.StatusCode != http.StatusTooManyRequests {
		return time.Time{}, false
	}
	var ate time.Time
	if s, err := strconv.Atoi(res.Header.Get("Retry-After")); err == nil && s > 0 {
		ate = agora.Add(time.Duration(min(s, int(maxEspera/time.Second))) * time.Second)
	} else if res.Header.Get("X-RateLimit-Remaining") == "0" {
		if s, err := strconv.ParseInt(res.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
			ate = time.Unix(s, 0)
		}
	} else if res.StatusCode != http.StatusTooManyRequests && !falaDeLimite(res.Body) {
		return time.Time{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !ate.After(agora) {
		ate = agora.Add(time.Minute << min(c.seguidas, 6))
		c.seguidas++
	}
	if ate.After(agora.Add(maxEspera)) {
		ate = agora.Add(maxEspera)
	}
	c.bloqueadoAte = ate
	return ate, true
}

// falaDeLimite lê a mensagem da recusa («secondary rate limit», ou «abuse detection» nas versões antigas). Ela não é repassada a ninguém.
func falaDeLimite(r io.Reader) bool {
	var m struct {
		Message string `json:"message"`
	}
	if rede.LerJSON(r, tetoRecusa, &m) != nil {
		return false
	}
	texto := strings.ToLower(m.Message)
	return strings.Contains(texto, "rate limit") || strings.Contains(texto, "abuse")
}
