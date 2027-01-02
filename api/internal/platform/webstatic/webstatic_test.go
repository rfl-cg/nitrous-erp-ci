package webstatic

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func site(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(dir, "assets"), 0o755))
	must(os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>app</html>"), 0o644))
	must(os.WriteFile(filepath.Join(dir, "assets", "index-abc123.js"), []byte(strings.Repeat("console.log(1);", 200)), 0o644))
	must(os.WriteFile(filepath.Join(dir, "robots.txt"), []byte("User-agent: *"), 0o644))
	return dir
}

func pega(h http.Handler, metodo, alvo string, cab ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(metodo, alvo, nil)
	for i := 0; i+1 < len(cab); i += 2 {
		r.Header.Set(cab[i], cab[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// PEN-02: o app leva COOP same-origin-allow-popups; a página de consentimento do OAuth do MCP (aberta em popup por clientes de
// outra origem) fica de fora, para não cortar window.opener.
func TestCOOPForaDoConsentimentoOAuth(t *testing.T) {
	h := Handler(site(t), true)
	for _, p := range []string{"/", "/vendas/pedidos/12", "/oauth"} {
		if got := pega(h, "GET", p).Header().Get("Cross-Origin-Opener-Policy"); got != "same-origin-allow-popups" {
			t.Errorf("%s: COOP %q, quer same-origin-allow-popups", p, got)
		}
	}
	for _, p := range []string{"/oauth/autorizar", "/oauth/autorizar/"} {
		w := pega(h, "GET", p)
		if w.Code != 200 {
			t.Fatalf("%s: %d", p, w.Code)
		}
		if got := w.Header().Get("Cross-Origin-Opener-Policy"); got != "" {
			t.Errorf("%s: COOP %q, quer ausente", p, got)
		}
	}
}

func TestHandler(t *testing.T) {
	h := Handler(site(t), true)

	t.Run("rota do app devolve o index sem cache", func(t *testing.T) {
		for _, p := range []string{"/", "/vendas/pedidos/12", "/login", "/index.html"} {
			w := pega(h, "GET", p)
			if w.Code != 200 || !strings.Contains(w.Body.String(), "<html>app</html>") {
				t.Fatalf("%s: %d %q", p, w.Code, w.Body.String())
			}
			if cc := w.Header().Get("Cache-Control"); cc != "no-cache" {
				t.Fatalf("%s: Cache-Control %q", p, cc)
			}
			if w.Header().Get("Cross-Origin-Opener-Policy") != "same-origin-allow-popups" {
				t.Fatalf("%s: falta o Cross-Origin-Opener-Policy: %v", p, w.Header())
			}
			if w.Header().Get("X-Frame-Options") != "DENY" || w.Header().Get("Strict-Transport-Security") == "" {
				t.Fatalf("%s: faltam cabeçalhos de segurança: %v", p, w.Header())
			}
		}
	})
	t.Run("asset com hash fica um ano em cache", func(t *testing.T) {
		w := pega(h, "GET", "/assets/index-abc123.js")
		if w.Code != 200 || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") || !strings.Contains(w.Header().Get("Cache-Control"), "31536000") {
			t.Fatalf("%d %v", w.Code, w.Header())
		}
	})
	t.Run("arquivo fora de assets revalida", func(t *testing.T) {
		w := pega(h, "GET", "/robots.txt")
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-cache" {
			t.Fatalf("%d %v", w.Code, w.Header())
		}
	})
	t.Run("arquivo inexistente é 404, não o app", func(t *testing.T) {
		for _, p := range []string{"/assets/sumiu.js", "/favicon.ico"} {
			if w := pega(h, "GET", p); w.Code != 404 {
				t.Fatalf("%s: %d", p, w.Code)
			}
		}
	})
	t.Run("caminhos da API nunca viram o app", func(t *testing.T) {
		for _, p := range []string{"/v1/nao-existe", "/v1", "/mcp/x", "/.well-known/nada", "/healthz/x"} {
			if w := pega(h, "GET", p); w.Code != 404 || strings.Contains(w.Body.String(), "<html>") {
				t.Fatalf("%s: %d %q", p, w.Code, w.Body.String())
			}
		}
	})
	t.Run("só GET e HEAD", func(t *testing.T) {
		if w := pega(h, "POST", "/login"); w.Code != 404 {
			t.Fatalf("POST: %d", w.Code)
		}
		if w := pega(h, "HEAD", "/login"); w.Code != 200 {
			t.Fatalf("HEAD: %d", w.Code)
		}
	})
	t.Run("não sai do diretório", func(t *testing.T) {
		for _, p := range []string{"/../go.mod", "/assets/../../x", "/%2e%2e/etc/passwd"} {
			w := pega(h, "GET", p)
			if w.Code == 200 && !strings.Contains(w.Body.String(), "<html>app</html>") {
				t.Fatalf("%s vazou: %q", p, w.Body.String())
			}
		}
	})
	t.Run("comprime quando o navegador aceita", func(t *testing.T) {
		w := pega(h, "GET", "/assets/index-abc123.js", "Accept-Encoding", "gzip")
		if w.Header().Get("Content-Encoding") != "gzip" {
			t.Fatalf("sem gzip: %v", w.Header())
		}
		zr, err := gzip.NewReader(w.Body)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(zr)
		if !strings.HasPrefix(string(b), "console.log") {
			t.Fatalf("corpo: %q", b[:20])
		}
	})
	t.Run("HSTS com subdomínios em toda resposta, sem preload", func(t *testing.T) {
		for _, c := range [][2]string{{"GET", "/"}, {"GET", "/assets/index-abc123.js"}, {"GET", "/v1/qualquer"}, {"POST", "/"}, {"GET", "/nao-existe.png"}} {
			v := pega(h, c[0], c[1]).Header().Get("Strict-Transport-Security")
			if !strings.Contains(v, "includeSubDomains") || strings.Contains(v, "preload") {
				t.Errorf("%s %s: HSTS %q", c[0], c[1], v)
			}
		}
	})
	t.Run("sem HSTS fora de HTTPS", func(t *testing.T) {
		if w := pega(Handler(site(t), false), "GET", "/"); w.Header().Get("Strict-Transport-Security") != "" {
			t.Fatal("HSTS ligado sem pedir")
		}
	})
}

func TestExiste(t *testing.T) {
	if !Existe(site(t)) || Existe(t.TempDir()) || Existe("/nao/existe") {
		t.Fatal("Existe errou")
	}
}

func TestLinksEmailSemReferer(t *testing.T) {
	h := Handler(site(t), true)
	for _, caminho := range []string{"/redefinir-senha", "/confirmar-email", "/cancelar-troca-email"} {
		if got := pega(h, "GET", caminho+"?token=abc").Header().Get("Referrer-Policy"); got != "no-referrer" {
			t.Errorf("%s: Referrer-Policy %q", caminho, got)
		}
	}
	if w := pega(h, "GET", "/catalogo/abcdefgh1234"); w.Header().Get("Referrer-Policy") != "no-referrer" || w.Header().Get("X-Robots-Tag") != "noindex, nofollow" {
		t.Errorf("/catalogo: %v", w.Header())
	}
	if w := pega(h, "GET", "/lead/abcdefgh1234"); w.Header().Get("Referrer-Policy") != "no-referrer" || w.Header().Get("X-Robots-Tag") != "noindex, nofollow" || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("/lead (CRM-G10): %v", w.Header())
	}
	if got := pega(h, "GET", "/login").Header().Get("Referrer-Policy"); got != "strict-origin-when-cross-origin" {
		t.Errorf("/login: Referrer-Policy %q", got)
	}
}

func TestPortalDoClienteSemRefererIndiceNemCache(t *testing.T) {
	h := Handler(site(t), true)
	r := pega(h, "GET", "/portal/AAAAAAAAAAAAAAAAAAAAAA")
	if r.Header().Get("Referrer-Policy") != "no-referrer" || r.Header().Get("X-Robots-Tag") != "noindex, nofollow" || r.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("cabeçalhos do portal: %v", r.Header())
	}
	if pega(h, "GET", "/login").Header().Get("X-Robots-Tag") != "" {
		t.Error("o resto do app não deve levar X-Robots-Tag")
	}
}

func TestCSPComHashDoScriptInline(t *testing.T) {
	dir := t.TempDir()
	inline := "try { document.documentElement.dataset.theme = 'x'; } catch {}"
	html := `<html><head><script>` + inline + `</script></head><body><script type="module" src="/assets/a.js"></script></body></html>`
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(html), 0o644); err != nil {
		t.Fatal(err)
	}
	h := Handler(dir, true)
	soma := sha256.Sum256([]byte(inline))
	esperado := "'sha256-" + base64.StdEncoding.EncodeToString(soma[:]) + "'"
	for _, p := range []string{"/", "/login", "/redefinir-senha?token=x", "/p/orcamento/abc"} {
		w := pega(h, "GET", p)
		pol := w.Header().Get("Content-Security-Policy")
		if !strings.Contains(pol, "script-src 'self' "+esperado+";") {
			t.Fatalf("%s: script-src sem o hash do inline: %q", p, pol)
		}
		for _, d := range []string{"default-src 'self'", "frame-ancestors 'none'", "object-src 'none'", "base-uri 'self'", "form-action 'self'", "connect-src 'self'", "worker-src 'self' blob:"} {
			if !strings.Contains(pol, d) {
				t.Errorf("%s: falta %q em %q", p, d, pol)
			}
		}
		if strings.Contains(strings.SplitN(pol, ";", 2)[0], "unsafe-inline") {
			t.Errorf("%s: script-src com unsafe-inline", p)
		}
		if w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: sem nosniff", p)
		}
	}
	// O HTML mudou: a política acompanha, sem reiniciar.
	novo := strings.Replace(html, inline, "window.x=1", 1)
	time.Sleep(5 * time.Millisecond) // espera:ok separa o mtime do arquivo reescrito do anterior (resolução do sistema de arquivos)
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(novo), 0o644); err != nil {
		t.Fatal(err)
	}
	if pol := pega(h, "GET", "/").Header().Get("Content-Security-Policy"); strings.Contains(pol, esperado) {
		t.Errorf("hash velho continua na política: %q", pol)
	}
}

// O navegador troca CRLF por LF no texto do script antes do hash: um index.html em CRLF tem de gerar o mesmo hash.
func TestCSPHashComCRLF(t *testing.T) {
	lf := "<script>\nconst a = 1;\nconst b = 2;\n</script>"
	crlf := strings.ReplaceAll(lf, "\n", "\r\n")
	cr := strings.ReplaceAll(lf, "\n", "\r")
	if csp([]byte(crlf)) != csp([]byte(lf)) || csp([]byte(cr)) != csp([]byte(lf)) {
		t.Fatalf("CRLF/CR mudaram o hash:\n%s\n%s", csp([]byte(crlf)), csp([]byte(lf)))
	}
	if !strings.Contains(csp([]byte(lf)), "'sha256-") {
		t.Fatal("sem hash")
	}
}

// data-src não é src: o script inline continua entrando na política.
func TestCSPDataSrcNaoEhSrc(t *testing.T) {
	if !strings.Contains(csp([]byte(`<script data-src="x">window.a=1</script>`)), "'sha256-") {
		t.Fatal("data-src foi confundido com src")
	}
	if strings.Contains(csp([]byte(`<script src = "/a.js">x</script>`)), "'sha256-") {
		t.Fatal("src com espaços não foi reconhecido")
	}
}

func TestCSPSemScriptInline(t *testing.T) {
	if pol := csp([]byte(`<script type="module" src="/a.js"></script>`)); !strings.HasPrefix(pol, "script-src 'self'; ") {
		t.Errorf("%q", pol)
	}
}

func TestCSPRelatorioSoComUrl(t *testing.T) {
	dir := site(t)
	sem := pega(HandlerComRelatorio(dir, true, "", ""), "GET", "/login")
	if strings.Contains(sem.Header().Get("Content-Security-Policy"), "report-") || sem.Header().Get("Reporting-Endpoints") != "" {
		t.Fatalf("sem URL não deve haver relatório: %v", sem.Header())
	}
	url := "https://o1.ingest.de.sentry.io/api/7/security/?sentry_key=abc"
	com := pega(HandlerComRelatorio(dir, true, "https://o1.ingest.de.sentry.io", url), "GET", "/login")
	politica := com.Header().Get("Content-Security-Policy")
	for _, quer := range []string{"report-uri " + url, "report-to csp-endpoint", "script-src 'self'", "connect-src 'self' https://o1.ingest.de.sentry.io;", "frame-ancestors 'none'"} {
		if !strings.Contains(politica, quer) {
			t.Errorf("CSP sem %q: %s", quer, politica)
		}
	}
	if got := com.Header().Get("Reporting-Endpoints"); got != `csp-endpoint="`+url+`"` {
		t.Errorf("Reporting-Endpoints %q", got)
	}
}

func TestPermissionsPolicyNasPaginas(t *testing.T) {
	h := Handler(site(t), true)
	if pega(h, "GET", "/assets/index-abc123.js").Header().Get("Permissions-Policy") == "" {
		t.Error("asset sem Permissions-Policy")
	}
	got := pega(h, "GET", "/vendas").Header().Get("Permissions-Policy")
	for _, quer := range []string{"camera=(self)", "geolocation=(self)", "microphone=()", "payment=()"} {
		if !strings.Contains(got, quer) {
			t.Errorf("Permissions-Policy sem %q: %s", quer, got)
		}
	}
}

func TestCSPLiberaImagensDasPecasDoMapa(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(`<html><body></body></html>`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := OrigemDe("https://tile.openstreetmap.org/{z}/{x}/{y}.png"); got != "https://tile.openstreetmap.org" {
		t.Fatalf("origem = %q", got)
	}
	if OrigemDe("") != "" || OrigemDe("tiles/{z}") != "" {
		t.Fatal("endereço sem http(s) não tem origem")
	}
	pol := pega(HandlerComOpcoes(dir, true, Opcoes{OrigensImg: OrigemDe("https://tile.openstreetmap.org/{z}/{x}/{y}.png")}), "GET", "/").Header().Get("Content-Security-Policy")
	if !strings.Contains(pol, "img-src 'self' blob: data: https://tile.openstreetmap.org;") {
		t.Fatalf("img-src sem a origem das peças: %q", pol)
	}
	if sem := pega(Handler(dir, true), "GET", "/").Header().Get("Content-Security-Policy"); strings.Contains(sem, "openstreetmap") {
		t.Fatalf("sem origem informada o img-src não muda: %q", sem)
	}
}

// EMP-01: a CSP só se abre para a Cloudflare quando o Turnstile está ligado.
func TestCSPTurnstileSoQuandoLigado(t *testing.T) {
	dir := site(t)
	desligado := pega(HandlerComOpcoes(dir, true, Opcoes{}), "GET", "/login").Header().Get("Content-Security-Policy")
	if strings.Contains(desligado, "cloudflare") {
		t.Fatalf("CSP com Cloudflare sem Turnstile: %q", desligado)
	}
	ligado := pega(HandlerComOpcoes(dir, true, Opcoes{Turnstile: true, OrigemIngestao: "https://o1.ingest.sentry.io"}), "GET", "/login").Header().Get("Content-Security-Policy")
	for _, d := range []string{"script-src 'self' https://challenges.cloudflare.com", "connect-src 'self' https://challenges.cloudflare.com https://o1.ingest.sentry.io;", "frame-src 'self' https://challenges.cloudflare.com"} {
		if !strings.Contains(ligado, d) {
			t.Errorf("falta %q em %q", d, ligado)
		}
	}
	if strings.Count(ligado, "challenges.cloudflare.com") != 3 {
		t.Errorf("a Cloudflare deve aparecer só em script, connect e frame: %q", ligado)
	}
}

func TestAssetsDoMapaFicamEmCacheSemImmutable(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"index.html", "mapa/sprites/v4/light.json", "outro.json"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, f), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h := Handler(dir, false)
	if cc := pega(h, "GET", "/mapa/sprites/v4/light.json").Header().Get("Cache-Control"); cc != "public, max-age=604800" {
		t.Fatalf("Cache-Control do mapa = %q", cc)
	}
	if cc := pega(h, "GET", "/outro.json").Header().Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("Cache-Control do resto = %q", cc)
	}
}

// MAPA-01: a origem do arquivo PMTiles entra no connect-src junto da do Sentry, e o worker do MapLibre (blob:) fica liberado.
func TestCSPLiberaOPMTilesNoConnectSrc(t *testing.T) {
	dir := site(t)
	pol := pega(HandlerComOpcoes(dir, true, Opcoes{OrigemIngestao: "https://o1.ingest.sentry.io https://mapas.exemplo.com.br"}), "GET", "/").Header().Get("Content-Security-Policy")
	for _, d := range []string{"connect-src 'self' https://o1.ingest.sentry.io https://mapas.exemplo.com.br;", "worker-src 'self' blob:"} {
		if !strings.Contains(pol, d) {
			t.Errorf("falta %q em %q", d, pol)
		}
	}
	if sem := pega(HandlerComOpcoes(dir, true, Opcoes{}), "GET", "/").Header().Get("Content-Security-Policy"); !strings.Contains(sem, "connect-src 'self';") {
		t.Errorf("sem PMTiles o connect-src não muda: %q", sem)
	}
}

// O áudio das ideias toca a partir de blob: só no console; o ERP não abre essa origem.
func TestCSPMidiaBlobSoNoConsole(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html></html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	for ligada, o := range map[bool]Opcoes{false: {}, true: {Midia: true}} {
		pol := pega(HandlerComOpcoes(dir, true, o), "GET", "/").Header().Get("Content-Security-Policy")
		if strings.Contains(pol, "media-src 'self' blob:") != ligada {
			t.Fatalf("Midia=%v: %s", ligada, pol)
		}
	}
}
