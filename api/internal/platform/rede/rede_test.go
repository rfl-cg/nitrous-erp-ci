package rede

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestEnderecoProibido(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254", "::1", "fe80::1", "fd00:ec2::254", "0.0.0.0", "100.64.0.1", "224.0.0.1",
		"::ffff:127.0.0.1", "::ffff:10.0.0.1", "64:ff9b::7f00:1", "2002:7f00:1::", "255.255.255.255", "203.0.113.7", "fc00::1"} {
		if !EnderecoProibido(netip.MustParseAddr(ip)) {
			t.Errorf("%s deveria ser proibido", ip)
		}
	}
	for _, ip := range []string{"8.8.8.8", "1.1.1.1", "93.184.216.34", "2606:4700:4700::1111"} {
		if EnderecoProibido(netip.MustParseAddr(ip)) {
			t.Errorf("%s é público e não deveria ser proibido", ip)
		}
	}
}

func TestPoliticaLocalNaoLiberaMetadados(t *testing.T) {
	dev := Politica{PermitirLocal: true}
	for _, ip := range []string{"169.254.169.254", "169.254.1.1", "fe80::1", "fd00:ec2::254", "::ffff:169.254.169.254", "0.0.0.0", "224.0.0.1"} {
		if !dev.Proibido(netip.MustParseAddr(ip)) {
			t.Errorf("%s fica proibido até em desenvolvimento", ip)
		}
	}
	for _, ip := range []string{"127.0.0.1", "10.0.0.5", "192.168.0.9", "::1"} {
		if dev.Proibido(netip.MustParseAddr(ip)) {
			t.Errorf("%s deveria ser liberado em desenvolvimento", ip)
		}
		if !(Politica{}).Proibido(netip.MustParseAddr(ip)) {
			t.Errorf("%s deveria ser proibido em produção", ip)
		}
	}
}

func TestResolverRecusaNomeQueApontaParaDentro(t *testing.T) {
	if _, err := (Politica{}).Resolver(context.Background(), "localhost"); !errors.Is(err, ErrDestinoInterno) {
		t.Fatalf("localhost deveria ser recusado: %v", err)
	}
	if _, err := (Politica{}).Resolver(context.Background(), "127.0.0.1"); !errors.Is(err, ErrDestinoInterno) {
		t.Fatalf("127.0.0.1: %v", err)
	}
	if _, err := (Politica{}).Resolver(context.Background(), "[::1]"); !errors.Is(err, ErrDestinoInterno) {
		t.Fatalf("[::1]: %v", err)
	}
	if ips, err := (Politica{}).Resolver(context.Background(), "8.8.8.8"); err != nil || len(ips) != 1 {
		t.Fatalf("IP público: %v %v", ips, err)
	}
}

// O cliente de produção não chega em servidor local (nem por nome, nem por IP) e nunca segue redirecionamento.
func TestClienteBloqueiaLocalESemRedirecionamento(t *testing.T) {
	var acessos int
	alvo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { acessos++ }))
	defer alvo.Close()
	prod := Politica{}.Cliente(2 * time.Second)
	for _, u := range []string{alvo.URL, strings.Replace(alvo.URL, "127.0.0.1", "localhost", 1)} {
		resp, err := prod.Get(u)
		if err == nil {
			resp.Body.Close()
			t.Fatalf("%s: o cliente de produção alcançou um servidor local", u)
		}
		if !errors.Is(err, ErrDestinoInterno) {
			t.Fatalf("%s: erro inesperado: %v", u, err)
		}
	}
	if acessos != 0 {
		t.Fatalf("o servidor local recebeu %d chamada(s)", acessos)
	}

	// em desenvolvimento chega, mas o redirecionamento não é seguido
	final := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { acessos++ }))
	defer final.Close()
	redir := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, final.URL, http.StatusFound) }))
	defer redir.Close()
	dev := Politica{PermitirLocal: true}.Cliente(2 * time.Second)
	resp, err := dev.Get(redir.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound || acessos != 0 {
		t.Fatalf("o redirecionamento foi seguido: HTTP %d, %d acesso(s) ao destino final", resp.StatusCode, acessos)
	}
}

func TestLerLimitado(t *testing.T) {
	s, err := LerLimitado(strings.NewReader(strings.Repeat("a", 5000)), 100, 1000)
	if err != nil || len(s) != 100 {
		t.Fatalf("len=%d err=%v", len(s), err)
	}
}

func TestLerJSON(t *testing.T) {
	corpo := func(n int) string { return `{"a":"` + strings.Repeat("x", n) + `"}` } // 8 bytes de moldura
	casos := []struct {
		nome    string
		corpo   string
		limite  int64
		wantErr error
		invalid bool
	}{
		{"abaixo do limite", corpo(10), 100, nil, false},
		{"no limite exato", corpo(10), int64(len(corpo(10))), nil, false},
		{"um byte acima", corpo(10), int64(len(corpo(10))) - 1, ErrCorpoGrande, false},
		{"muito acima", corpo(5 << 20), 1 << 20, ErrCorpoGrande, false},
		{"JSON inválido abaixo do limite", `{"a":`, 100, nil, true},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			var out struct {
				A string `json:"a"`
			}
			err := LerJSON(strings.NewReader(c.corpo), c.limite, &out)
			if c.invalid {
				if err == nil || errors.Is(err, ErrCorpoGrande) {
					t.Fatalf("queria erro de JSON, veio %v", err)
				}
				return
			}
			if !errors.Is(err, c.wantErr) {
				t.Fatalf("erro = %v, quer %v", err, c.wantErr)
			}
			if c.wantErr == nil && !strings.HasPrefix(out.A, "x") {
				t.Fatalf("não decodificou: %q", out.A)
			}
		})
	}
}

type contador struct{ lidos int64 }

func (c *contador) Read(p []byte) (int, error) { c.lidos += int64(len(p)); return len(p), nil }

func TestLerJSONNaoLeMaisQueOLimite(t *testing.T) {
	c := &contador{}
	var out map[string]any
	if err := LerJSON(c, 1<<20, &out); !errors.Is(err, ErrCorpoGrande) {
		t.Fatalf("erro = %v", err)
	}
	if c.lidos > 1<<20+64<<10 {
		t.Fatalf("leu %d bytes de um corpo infinito", c.lidos)
	}
}

type leitorQueFalha struct{ n int }

func (l *leitorQueFalha) Read(p []byte) (int, error) {
	if l.n > 0 {
		n := min(l.n, len(p))
		for i := range n {
			p[i] = 'a'
		}
		l.n -= n
		return n, nil
	}
	return 0, errors.New("conexão caiu")
}

func TestLerCorpo(t *testing.T) {
	casos := []struct {
		nome    string
		corpo   string
		limite  int64
		wantErr error
	}{
		{"vazio", "", 10, nil},
		{"abaixo do limite", "abc", 10, nil},
		{"no limite exato", strings.Repeat("a", 10), 10, nil},
		{"um byte acima", strings.Repeat("a", 11), 10, ErrCorpoGrande},
		{"muito acima", strings.Repeat("a", 5<<20), 1 << 20, ErrCorpoGrande},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			b, err := LerCorpo(strings.NewReader(c.corpo), c.limite)
			if !errors.Is(err, c.wantErr) {
				t.Fatalf("erro = %v, quer %v", err, c.wantErr)
			}
			if c.wantErr == nil && string(b) != c.corpo {
				t.Fatalf("corpo = %q, quer %q", b, c.corpo)
			}
			if c.wantErr != nil && b != nil {
				t.Fatalf("corpo grande demais não pode voltar cortado: %d bytes", len(b))
			}
		})
	}
	t.Run("leitor que falha", func(t *testing.T) {
		b, err := LerCorpo(&leitorQueFalha{n: 3}, 10)
		if err == nil || errors.Is(err, ErrCorpoGrande) || !strings.Contains(err.Error(), "conexão caiu") || b != nil {
			t.Fatalf("b=%q err=%v", b, err)
		}
	})
	t.Run("não lê mais que o limite", func(t *testing.T) {
		c := &contador{}
		if _, err := LerCorpo(c, 1<<20); !errors.Is(err, ErrCorpoGrande) {
			t.Fatalf("erro = %v", err)
		}
		if c.lidos > 1<<20+64<<10 {
			t.Fatalf("leu %d bytes de um corpo infinito", c.lidos)
		}
	})
}

func TestLerResposta(t *testing.T) {
	resp := func(status int, corpo string) *http.Response {
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(corpo))}
	}
	if b, err := LerResposta(resp(200, "abc"), 3); err != nil || string(b) != "abc" {
		t.Fatalf("sucesso no limite: %q %v", b, err)
	}
	if b, err := LerResposta(resp(200, "abcd"), 3); !errors.Is(err, ErrCorpoGrande) || b != nil {
		t.Fatalf("sucesso acima do limite: %q %v", b, err)
	}
	if b, err := LerResposta(resp(429, "abc"), 3); err != nil || string(b) != "abc" {
		t.Fatalf("recusa no limite mantém o corpo: %q %v", b, err)
	}
	if b, err := LerResposta(resp(401, "abcd"), 3); err != nil || b != nil {
		t.Fatalf("recusa acima do limite vale pelo status, sem corpo: %q %v", b, err)
	}
}

// DUP-101: o cliente com SemRedirecionar devolve o 302 como está e não chama o destino.
func TestSemRedirecionar(t *testing.T) {
	var chamouDestino bool
	destino := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { chamouDestino = true }))
	defer destino.Close()
	origem := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destino.URL+"/novo", http.StatusFound)
	}))
	defer origem.Close()
	res, err := (&http.Client{CheckRedirect: SemRedirecionar}).Get(origem.URL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusFound || res.Header.Get("Location") != destino.URL+"/novo" || chamouDestino {
		t.Fatalf("status %d, Location %q, chamou o destino: %v", res.StatusCode, res.Header.Get("Location"), chamouDestino)
	}
}

// SEG-31: SeguirSemCredenciais segue o redirecionamento, mas Authorization, Cookie e os cabeçalhos extras só vão ao mesmo esquema, host e porta.
func TestSeguirSemCredenciais(t *testing.T) {
	var destino http.Header
	segundo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { destino = r.Header.Clone() }))
	defer segundo.Close()
	var mesmo http.Header
	origem := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/fora":
			http.Redirect(w, r, segundo.URL+"/novo", http.StatusTemporaryRedirect)
		case "/dentro":
			http.Redirect(w, r, "/aqui", http.StatusTemporaryRedirect)
		default:
			mesmo = r.Header.Clone()
		}
	}))
	defer origem.Close()
	cli := &http.Client{CheckRedirect: SeguirSemCredenciais("X-Chave")}
	pegar := func(caminho string) {
		req, _ := http.NewRequest(http.MethodGet, origem.URL+caminho, nil)
		req.Header.Set("Authorization", "Basic abc")
		req.Header.Set("Cookie", "s=1")
		req.Header.Set("X-Chave", "k")
		req.Header.Set("Accept", "application/xml")
		res, err := cli.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
	}
	pegar("/fora")
	if destino == nil || destino.Get("Authorization") != "" || destino.Get("Cookie") != "" || destino.Get("X-Chave") != "" || destino.Get("Accept") == "" {
		t.Fatalf("em outro endereço: cabeçalhos %v (sem credencial, com o Accept)", destino)
	}
	pegar("/dentro")
	if mesmo.Get("Authorization") == "" || mesmo.Get("X-Chave") == "" {
		t.Fatalf("no mesmo endereço a credencial continua: %v", mesmo)
	}
	// laço de redirecionamentos para
	laco := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/", http.StatusFound) }))
	defer laco.Close()
	if res, err := cli.Get(laco.URL); err == nil {
		res.Body.Close()
		t.Fatal("o laço de redirecionamentos deveria falhar")
	}
}

// ROB-54: o erro de nome que não resolveu é um valor (errors.Is), com a mesma frase de sempre.
func TestResolverNomeNaoEncontrado(t *testing.T) {
	_, err := (Politica{}).Resolver(context.Background(), "nao-existe.invalid")
	if !errors.Is(err, ErrEnderecoNaoEncontrado) {
		t.Fatalf("err = %v, esperava ErrEnderecoNaoEncontrado", err)
	}
	if got := err.Error(); got != "não foi possível encontrar o endereço; confira o nome" {
		t.Fatalf("a mensagem mudou: %q", got)
	}
}

func TestSeguirSemCredenciaisRecusaHTTPSParaHTTP(t *testing.T) {
	origem, _ := http.NewRequest(http.MethodGet, "https://a.exemplo/x", nil)
	destino, _ := http.NewRequest(http.MethodGet, "http://a.exemplo/y", nil)
	if err := SeguirSemCredenciais()(destino, []*http.Request{origem}); err == nil {
		t.Fatal("aceitou cair de https para http")
	}
}
