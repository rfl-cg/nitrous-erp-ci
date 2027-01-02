// Package webstatic entrega o app web (build do Vite) pela própria API: em produção a web e a API ficam
// no mesmo domínio, então o cookie de sessão e o OAuth do MCP funcionam sem CORS nem proxy extra.
package webstatic

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5/middleware"

	"nitrous/api/internal/platform/rede"
)

// ValorHSTS vale para o domínio e todos os subdomínios. Sem «preload»: entrar na lista dos navegadores é praticamente irreversível
// e fica para o Rafael decidir (PENDENCIAS.md, SEG-13). A API (httpapi.HSTS) usa o mesmo valor.
const ValorHSTS = "max-age=31536000; includeSubDomains"

// Caminhos que pertencem à API: um 404 aqui nunca vira a página do app.
var reservados = []string{"/v1", "/mcp", "/.well-known", "/healthz", "/readyz"}

// Handler serve os arquivos de dir e, para rotas do app (sem extensão), devolve o index.html (SPA).
// Arquivos em /assets/ levam hash no nome e ficam em cache por um ano; o resto, sempre revalidado.
// hsts liga o Strict-Transport-Security (só faz sentido atrás de HTTPS).
func Handler(dir string, hsts bool) http.Handler {
	return HandlerComConexao(dir, hsts, "")
}

// HandlerComConexao permite conectar à origem de ingestão HTTPS validada pela configuração de observabilidade.
func HandlerComConexao(dir string, hsts bool, origemIngestao string) http.Handler {
	return HandlerComRelatorio(dir, hsts, origemIngestao, "")
}

// HandlerComRelatorio é o HandlerComConexao mais o endpoint de relatórios de violação da CSP (SEG-05): o navegador manda
// cada violação para urlRelatorio (o endpoint de segurança do Sentry). Vazio mantém a CSP como sempre foi, sem relatório.
func HandlerComRelatorio(dir string, hsts bool, origemIngestao, urlRelatorio string) http.Handler {
	return HandlerComOpcoes(dir, hsts, Opcoes{OrigemIngestao: origemIngestao, URLRelatorio: urlRelatorio})
}

// OrigemDe devolve «https://host» de um endereço (aceita o modelo de peças com {z}/{x}/{y}), ou vazio se não for http(s).
func OrigemDe(endereco string) string {
	u, motivo := rede.ValidarURL(strings.TrimSpace(endereco), rede.Regras{ExigeHost: true})
	if motivo != rede.URLOk {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// Opcoes são os ajustes opcionais da política de conteúdo do app.
type Opcoes struct {
	OrigemIngestao string // origem HTTPS da observabilidade, liberada em connect-src
	URLRelatorio   string // endpoint de relatórios de violação da CSP
	// OrigensImg são as origens de imagem além do próprio app (as peças raster do mapa, LX-05: o <img> vem de
	// tile.openstreetmap.org ou de NITROUS_TILES_URL e o img-src 'self' as bloquearia).
	OrigensImg string
	Turnstile  bool // EMP-01: libera challenges.cloudflare.com (script, quadro e conexão) para o desafio do cadastro
	Midia      bool // só o console: o áudio anexado a uma ideia toca a partir de blob:
}

// HandlerComOpcoes é o HandlerComRelatorio com os ajustes reunidos; a política só se abre para a Cloudflare quando Turnstile é true.
func HandlerComOpcoes(dir string, hsts bool, o Opcoes) http.Handler {
	fsys := os.DirFS(dir)
	ci := &indexCache{}
	comprimir := middleware.Compress(5, "text/html", "text/css", "application/javascript", "text/javascript", "application/json", "image/svg+xml")
	return comprimir(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hsts { // em toda resposta (também 404 e métodos recusados), com includeSubDomains e sem preload (SEG-13)
			w.Header().Set("Strict-Transport-Security", ValorHSTS)
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}
		p := path.Clean("/" + r.URL.Path)
		for _, rs := range reservados {
			if p == rs || strings.HasPrefix(p, rs+"/") {
				http.NotFound(w, r)
				return
			}
		}
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Permissions-Policy", permissoes)
		nome := strings.TrimPrefix(p, "/")
		if nome != "" && nome != "index.html" {
			if info, err := fs.Stat(fsys, nome); err == nil && info.Mode().IsRegular() {
				if strings.HasPrefix(p, "/assets/") {
					h.Set("Cache-Control", "public, max-age=31536000, immutable")
				} else if strings.HasPrefix(p, "/mapa/") { // fontes e sprites do mapa (MAPA-01): sem hash no nome, mudam raramente
					h.Set("Cache-Control", "public, max-age=604800")
				} else {
					h.Set("Cache-Control", "no-cache")
				}
				http.ServeFileFS(w, r, fsys, nome)
				return
			}
			if path.Ext(nome) != "" { // pedido de arquivo que não existe: 404 de verdade, não a página do app
				http.NotFound(w, r)
				return
			}
		}
		h.Set("Cache-Control", "no-cache")
		h.Set("X-Frame-Options", "DENY")
		// PEN-02 (ZAP 90004, Spectre): o documento não compartilha grupo de navegação com sites que o abrem; os popups que o próprio
		// app abre (window.open do encarte e da nova aba) continuam ligados a ele, por isso allow-popups e não same-origin.
		// Exceção: /oauth/autorizar (consentimento do OAuth do MCP) pode ser aberta em popup por um cliente de outra origem, que
		// depende de window.opener/postMessage; COOP ali cortaria essa ligação.
		if p != "/oauth/autorizar" && !strings.HasPrefix(p, "/oauth/autorizar/") {
			h.Set("Cross-Origin-Opener-Policy", "same-origin-allow-popups")
		}
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		switch p {
		case "/redefinir-senha", "/confirmar-email", "/cancelar-troca-email": // links de e-mail levam o token na URL
			h.Set("Referrer-Policy", "no-referrer")
		}
		// Portal do cliente, pesquisa de satisfação (NPS-01) e catálogo público (CAT-01) e formulário de leads (CRM-G10): o token vai na URL; nada de Referer, indexação nem cache.
		if strings.HasPrefix(p, "/portal/") || strings.HasPrefix(p, "/pesquisa/") || strings.HasPrefix(p, "/catalogo/") || strings.HasPrefix(p, "/lead/") {
			h.Set("Referrer-Policy", "no-referrer")
			h.Set("X-Robots-Tag", "noindex, nofollow")
			h.Set("Cache-Control", "no-store")
		}
		servirIndex(w, r, fsys, h, ci, o)
	}))
}

// Política de conteúdo do app. O app só fala com a própria origem (o navegador não chama ViaCEP/CNPJ: isso passa pela API),
// carrega fontes e ícones do próprio build, mostra QR/Pix em data: e foto de cadastro em blob:. O script só roda se for
// do próprio build ('self') ou for um inline cujo hash entra em scriptSrc; style-src leva 'unsafe-inline' porque o app usa style={...} do React.
const cspBase = "default-src 'self'; img-src 'self' blob: data:; style-src 'self' 'unsafe-inline'; font-src 'self' data:; worker-src 'self' blob:; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'; object-src 'none'"

// permissoes é o Permissions-Policy das páginas: só o que o app usa fica ligado (câmera do leitor de código, GPS do modo campo);
// o resto, que o app nunca pede, fica desligado para que um script injetado também não consiga pedir.
const permissoes = "camera=(self), geolocation=(self), microphone=(), payment=(), usb=(), bluetooth=(), serial=(), hid=(), midi=()"

var scriptInline = regexp.MustCompile(`(?is)<script(\s[^>]*)?>(.*?)</script>`)

var temSrc = regexp.MustCompile(`(?i)\ssrc\s*=`)

// normalizarQuebras troca CRLF e CR por LF: o navegador faz isso no texto do script antes de calcular o hash da CSP.
func normalizarQuebras(b []byte) []byte {
	b = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	return bytes.ReplaceAll(b, []byte("\r"), []byte("\n"))
}

// hashesInline devolve 'sha256-...' de cada <script> inline (sem src) do HTML.
func hashesInline(html []byte) []string {
	var hs []string
	for _, m := range scriptInline.FindAllSubmatch(html, -1) {
		if temSrc.Match(m[1]) || len(bytes.TrimSpace(m[2])) == 0 {
			continue
		}
		soma := sha256.Sum256(normalizarQuebras(m[2]))
		hs = append(hs, "'sha256-"+base64.StdEncoding.EncodeToString(soma[:])+"'")
	}
	return hs
}

// csp monta a política com o hash dos scripts inline do index.html servido.
func csp(html []byte) string {
	script := "script-src 'self'"
	if hs := hashesInline(html); len(hs) > 0 {
		script += " " + strings.Join(hs, " ")
	}
	return script + "; " + cspBase
}

type indexCache struct {
	mu   sync.Mutex
	mod  time.Time
	size int64
	html []byte
	csp  string
}

// carregar lê o index.html e recalcula a CSP só quando o arquivo muda.
func (c *indexCache) carregar(fsys fs.FS) ([]byte, string, time.Time, error) {
	info, err := fs.Stat(fsys, "index.html")
	if err != nil {
		return nil, "", time.Time{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.html == nil || !info.ModTime().Equal(c.mod) || info.Size() != c.size {
		b, err := fs.ReadFile(fsys, "index.html")
		if err != nil {
			return nil, "", time.Time{}, err
		}
		c.html, c.mod, c.size, c.csp = b, info.ModTime(), info.Size(), csp(b)
	}
	return c.html, c.csp, c.mod, nil
}

// servirIndex entrega o index.html direto (ServeFileFS redirecionaria /index.html para ./), com a CSP calculada dele.
func servirIndex(w http.ResponseWriter, r *http.Request, fsys fs.FS, h http.Header, ci *indexCache, o Opcoes) {
	origemIngestao, urlRelatorio, origensImg := o.OrigemIngestao, o.URLRelatorio, o.OrigensImg
	html, politica, mod, err := ci.carregar(fsys)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if origemIngestao != "" {
		politica = strings.Replace(politica, "connect-src 'self';", "connect-src 'self' "+origemIngestao+";", 1)
	}
	if origensImg != "" {
		politica = strings.Replace(politica, "img-src 'self' blob: data:;", "img-src 'self' blob: data: "+origensImg+";", 1)
	}
	if o.Midia {
		politica = strings.Replace(politica, "style-src", "media-src 'self' blob:; style-src", 1)
	}
	if o.Turnstile {
		politica = ComTurnstile(politica)
	}
	if urlRelatorio != "" {
		// report-uri (todos os navegadores) e report-to + Reporting-Endpoints (Chromium moderno): a mesma URL do Sentry.
		politica += "; report-uri " + urlRelatorio + "; report-to csp-endpoint"
		h.Set("Reporting-Endpoints", `csp-endpoint="`+urlRelatorio+`"`)
	}
	h.Set("Content-Security-Policy", politica)
	http.ServeContent(w, r, "index.html", mod, bytes.NewReader(html))
}

// OrigemTurnstile é o único endereço externo que a CSP libera, e só com o Turnstile ligado.
const OrigemTurnstile = "https://challenges.cloudflare.com"

// ComTurnstile abre a política para o widget da Cloudflare: o script, o quadro do desafio e a conexão dele.
func ComTurnstile(politica string) string {
	politica = strings.Replace(politica, "script-src 'self'", "script-src 'self' "+OrigemTurnstile, 1)
	politica = strings.Replace(politica, "connect-src 'self'", "connect-src 'self' "+OrigemTurnstile, 1)
	// sem frame-src valia o default-src 'self': o 'self' continua, senão ligar o desafio bloquearia quadros do próprio app
	return politica + "; frame-src 'self' " + OrigemTurnstile
}

// Existe diz se dir tem um index.html (o build do app web).
func Existe(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, "index.html"))
	return err == nil && info.Mode().IsRegular()
}
