package melhoria

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type ghFalso struct {
	mu      sync.Mutex
	issues  []issue
	falhar  bool
	proximo int
}

type issue struct {
	titulo, corpo string
	etiquetas     []string
}

func (g *ghFalso) CriarIssue(_ context.Context, t, c string, e []string) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.falhar {
		return 0, errors.New("GitHub respondeu 500")
	}
	g.issues = append(g.issues, issue{t, c, e})
	g.proximo++
	return 100 + g.proximo, nil
}

type donoFalso map[string]bool

func (d donoFalso) DonoDoProdutoPorCelular(_ context.Context, n string) (bool, error) {
	return d[n], nil
}

const celDono, celOutro = "+5571999990001", "+5571999990002"

func novo(gh GitHub) (*Service, *time.Time) {
	s := New(gh, donoFalso{celDono: true}, "rfl-cg/nitrous-erp")
	agora := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	s.Agora = func() time.Time { return agora }
	s.lim.Agora = s.Agora
	return s, &agora
}

func TestSoDonoCria(t *testing.T) {
	gh := &ghFalso{}
	s, _ := novo(gh)
	if _, ok := s.Tentar(context.Background(), celOutro, "ideia: algo bom"); ok {
		t.Fatal("quem não é dono segue o fluxo normal (tratado=false)")
	}
	if len(gh.issues) != 0 {
		t.Fatal("criou issue para quem não é dono")
	}
	for _, txt := range []string{"oi", "minha ideia: x", "ideias sem dois pontos", "estoque do bug: 3"} {
		if _, ok := s.Tentar(context.Background(), celDono, txt); ok {
			t.Fatalf("%q não é pedido de melhoria", txt)
		}
	}
	r, ok := s.Tentar(context.Background(), celDono, "Ideia: Relatório de vendas por hora\nCom gráfico de barras")
	if !ok || !strings.Contains(r, "#101") || !strings.Contains(r, "rfl-cg/nitrous-erp") {
		t.Fatalf("resposta: %q %v", r, ok)
	}
	i := gh.issues[0]
	if i.titulo != "Relatório de vendas por hora" || i.etiquetas[0] != "ideia" || !strings.Contains(i.corpo, "gráfico de barras") {
		t.Fatalf("issue: %+v", i)
	}
	if _, ok := s.Tentar(context.Background(), celDono, "BUG:   botão salvar não responde"); !ok || gh.issues[1].etiquetas[0] != "bug" {
		t.Fatalf("bug: %+v", gh.issues)
	}
	if r, ok := s.Tentar(context.Background(), celDono, "ideia:   "); !ok || r != MsgVazia || len(gh.issues) != 2 {
		t.Fatalf("vazia: %q", r)
	}
}

func TestLimitePorHora(t *testing.T) {
	gh := &ghFalso{}
	s, agora := novo(gh)
	for i := 0; i < 10; i++ {
		if r, _ := s.Tentar(context.Background(), celDono, "ideia: numero "+string(rune('a'+i))); !strings.Contains(r, "registrad") {
			t.Fatalf("%d: %q", i, r)
		}
	}
	if r, ok := s.Tentar(context.Background(), celDono, "ideia: uma a mais"); !ok || r != MsgLimite || len(gh.issues) != 10 {
		t.Fatalf("11a: %q (%d)", r, len(gh.issues))
	}
	*agora = agora.Add(61 * time.Minute)
	if r, _ := s.Tentar(context.Background(), celDono, "ideia: uma a mais"); !strings.Contains(r, "registrad") {
		t.Fatalf("depois de 1 h: %q", r)
	}
}

func TestDuplicadaEm10Minutos(t *testing.T) {
	gh := &ghFalso{}
	s, agora := novo(gh)
	s.Tentar(context.Background(), celDono, "ideia: Exportar para Excel")
	*agora = agora.Add(5 * time.Minute)
	r, _ := s.Tentar(context.Background(), celDono, "ideia:   exportar  para EXCEL ")
	if len(gh.issues) != 1 || !strings.Contains(r, "Registrado há pouco") || !strings.Contains(r, "#101") {
		t.Fatalf("duplicada: %q (%d issues)", r, len(gh.issues))
	}
	// a duplicada não gasta o limite por hora
	if s.lim.Restam("criar") != 9 {
		t.Fatalf("restam %d", s.lim.Restam("criar"))
	}
	// tipo diferente com o mesmo texto não é duplicata
	s.Tentar(context.Background(), celDono, "bug: Exportar para Excel")
	if len(gh.issues) != 2 {
		t.Fatal("bug com o mesmo texto é outra issue")
	}
	*agora = agora.Add(6 * time.Minute) // 11 min do primeiro
	s.Tentar(context.Background(), celDono, "ideia: Exportar para Excel")
	if len(gh.issues) != 3 {
		t.Fatal("passada a janela, cria outra")
	}
}

func TestFalhaDoGitHubNaoMarcaDuplicata(t *testing.T) {
	gh := &ghFalso{falhar: true}
	s, _ := novo(gh)
	if r, _ := s.Tentar(context.Background(), celDono, "ideia: tentativa"); r != MsgFalha {
		t.Fatalf("falha: %q", r)
	}
	gh.falhar = false
	if r, _ := s.Tentar(context.Background(), celDono, "ideia: tentativa"); !strings.Contains(r, "registrad") {
		t.Fatalf("nova tentativa deve criar: %q", r)
	}
}

func TestSemTokenConfiguracaoPendente(t *testing.T) {
	s, _ := novo(nil)
	r, ok := s.Tentar(context.Background(), celDono, "ideia: algo")
	if !ok || r != MsgSemToken || !strings.Contains(r, "pendente") {
		t.Fatalf("sem token: %q", r)
	}
	// quem não é dono não descobre nada
	if _, ok := s.Tentar(context.Background(), celOutro, "ideia: algo"); ok {
		t.Fatal("não dono deve seguir o fluxo normal")
	}
}

func TestSanitizar(t *testing.T) {
	gh := &ghFalso{}
	s, _ := novo(gh)
	s.Tentar(context.Background(), celDono, "ideia: Avisar @rfl-cg e joao@loja.com.br sobre #12\nCPF 123.456.789-09 CNPJ 12.345.678/0001-95 tel (71) 99999-1234 +55 71 98888-7777 ip 10.0.0.1\nghp_abcdefghijklmnop Bearer abcdefghijklmnopqrstu eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.abc")
	i := gh.issues[0]
	todo := i.titulo + "\n" + i.corpo
	for _, vazou := range []string{"joao@loja", "123.456.789-09", "12.345.678/0001-95", "99999-1234", "98888-7777", "10.0.0.1", "ghp_abcdefghijklmnop", "abcdefghijklmnopqrstu", "eyJhbGci", " @rfl", "#12"} {
		if strings.Contains(todo, vazou) {
			t.Errorf("vazou %q em:\n%s", vazou, todo)
		}
	}
	for _, marca := range []string{"[email]", "[cpf]", "[cnpj]", "[telefone]", "[ip]", "[segredo]", "[jwt]", "@\u200brfl-cg", "# 12"} {
		if !strings.Contains(todo, marca) {
			t.Errorf("faltou %q em:\n%s", marca, todo)
		}
	}
	if strings.Contains(i.titulo, "\n") || len([]rune(i.titulo)) > maxTitulo {
		t.Errorf("título: %q", i.titulo)
	}
	// texto grande é cortado
	s.Tentar(context.Background(), celDono, "ideia: "+strings.Repeat("palavra ", 2000))
	if n := len([]rune(gh.issues[1].corpo)); n > maxCorpo+300 {
		t.Errorf("corpo com %d caracteres", n)
	}
}

// DUP-111: o CNPJ alfanumérico (formatado ou não) também vira «[cnpj]» na issue.
func TestSanitizarCNPJAlfanumerico(t *testing.T) {
	got := Sanitizar("CNPJ 12.ABC.345/01DE-35 e 12ABC34501DE35")
	if got != "CNPJ [cnpj] e [cnpj]" {
		t.Fatalf("CNPJ alfanumérico: %q", got)
	}
	// O CNPJ alfanumérico roda depois de JWT e segredos: não come pedaço deles (o resto vazaria).
	for entrada, esperada := range map[string]string{
		"token=abcdefghijkl12/restOfSecretValueXYZ":     "token=[segredo]",
		"Bearer Ab3dEfGh1jKl99+MoreSecretBytesHere":     "Bearer=[segredo]",
		"eyJhbGciOiJIUzI1NiJ9.abcdefghijkl12.sigsigsig": "[jwt]",
	} {
		if got := Sanitizar(entrada); got != esperada {
			t.Errorf("Sanitizar(%q) = %q, esperado %q", entrada, got, esperada)
		}
	}
}

func TestClienteGitHub(t *testing.T) {
	var auth, caminho, corpo string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, caminho = r.Header.Get("Authorization"), r.URL.Path
		b := make([]byte, 2000)
		n, _ := r.Body.Read(b)
		corpo = string(b[:n])
		w.WriteHeader(201)
		w.Write([]byte(`{"number":77}`))
	}))
	defer srv.Close()
	c := &ClienteGitHub{Token: "ghp_segredo_de_teste_123", Repo: "rfl-cg/nitrous-erp", Base: srv.URL, PermitirLocal: true} // servidor de teste em 127.0.0.1
	n, err := c.CriarIssue(context.Background(), "t", "c", []string{"ideia"})
	if err != nil || n != 77 || auth != "Bearer ghp_segredo_de_teste_123" || caminho != "/repos/rfl-cg/nitrous-erp/issues" || !strings.Contains(corpo, `"labels":["ideia"]`) {
		t.Fatalf("%d %v %q %q %q", n, err, auth, caminho, corpo)
	}
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) }))
	defer srv2.Close()
	c.Base = srv2.URL
	if _, err := c.CriarIssue(context.Background(), "t", "c", nil); err == nil || strings.Contains(err.Error(), "ghp_") {
		t.Fatalf("erro: %v", err)
	}
	// ROB-13: resposta de 5 MB passa do teto e vira «resposta inesperada», sem ler tudo.
	srvGrande := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(201)
		_, _ = w.Write([]byte(`{"number":78,"x":"` + strings.Repeat("a", 5<<20) + `"}`))
	}))
	defer srvGrande.Close()
	c.Base = srvGrande.URL
	if n, err := c.CriarIssue(context.Background(), "t", "c", nil); err == nil || n != 0 || !strings.Contains(err.Error(), "inesperada") {
		t.Fatalf("corpo gigante: %d %v", n, err)
	}
	c.Base = "http://127.0.0.1:1"
	if _, err := c.CriarIssue(context.Background(), "t", "c", nil); err == nil || strings.Contains(err.Error(), "ghp_") {
		t.Fatalf("erro de rede não pode vazar o token: %v", err)
	}
}
