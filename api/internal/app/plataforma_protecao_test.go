package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/config"
)

// CD-45 (SEG-77): bloqueio de endereço, somente leitura de emergência, encerramento de sessões e prazos. Os endereços são os de
// documentação (203.0.113.0/24 e vizinhos).

// limparProtecao deixa o banco sem bloqueio, prazo nem emergência: um teste não pode deixar o sistema travado para o seguinte.
func limparProtecao(t *testing.T, h *harness) {
	t.Helper()
	limpar := func() {
		if _, err := h.db.Sys.Exec(context.Background(), `TRUNCATE plataforma_bloqueios, plataforma_prazos; DELETE FROM plataforma_config WHERE chave = 'somente_leitura_geral'`); err != nil {
			t.Error(err)
		}
	}
	limpar()
	t.Cleanup(limpar)
}

func setupProtecao(t *testing.T, mod func(*config.Config)) (*harness, *client) {
	t.Helper()
	h := setupCfg(t, func(c *config.Config) {
		consoleCfg(c)
		c.TrustedProxies = "127.0.0.1/32,::1/128" // o proxy de teste: o endereço do cliente vem do X-Forwarded-For
		if mod != nil {
			mod(c)
		}
	})
	limparProtecao(t, h)
	if _, err := h.db.Sys.Exec(context.Background(), `TRUNCATE plataforma_auditoria, plataforma_sessoes`); err != nil {
		t.Fatal(err)
	}
	return h, donoComDuasEtapas(t, h)
}

// doIP faz a requisição como se viesse de `ip` (e, opcionalmente, para outro host).
func (c *client) doIP(method, path string, body any, ip, host string) resp {
	c.h.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.h.srv.URL+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if ip != "" {
		req.Header.Set("X-Forwarded-For", ip)
	}
	if host != "" {
		req.Host = host
	}
	return c.send(req)
}

type deIP struct{ token, ip string }

func (d deIP) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+d.token)
	r.Header.Set("X-Forwarded-For", d.ip)
	return http.DefaultTransport.RoundTrip(r)
}

func conectarMCPDe(h *harness, chave, ip string) (*mcp.ClientSession, error) {
	cl := mcp.NewClient(&mcp.Implementation{Name: "teste", Version: "1"}, nil)
	return cl.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: h.srv.URL + "/mcp", HTTPClient: &http.Client{Transport: deIP{chave, ip}}, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
}

type registroSeguro struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (r *registroSeguro) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.b.Write(p)
}

func (r *registroSeguro) texto() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.b.String()
}

func bloquear(t *testing.T, dono *client, endereco string, dias int) string {
	t.Helper()
	r := dono.do("POST", "/v1/plataforma/protecao/bloqueios", map[string]any{"endereco": endereco, "dias": dias, "motivo": "ataque repetido de senha"})
	expect(t, r, 201)
	var p struct {
		Bloqueios []struct{ ID, Endereco string }
	}
	r.JSON(&p)
	return p.Bloqueios[0].ID
}

func TestPlataformaProtecaoSoDoDono(t *testing.T) {
	h, _ := setupProtecao(t, nil)
	outro, _ := h.empresa("Empresa Comum Protecao")
	id := "00000000-0000-0000-0000-000000000001"
	motivo := map[string]any{"motivo": "tentando sem ser o dono"}
	for _, x := range []struct {
		metodo, rota string
		corpo        any
	}{
		{"GET", "/v1/plataforma/protecao", nil},
		{"GET", "/v1/plataforma/protecao/bloqueios/previa?endereco=203.0.113.0/24", nil},
		{"POST", "/v1/plataforma/protecao/bloqueios", map[string]any{"endereco": "203.0.113.0/24", "motivo": "tentando sem ser o dono"}},
		{"POST", "/v1/plataforma/protecao/bloqueios/" + id + "/remover", motivo},
		{"PUT", "/v1/plataforma/protecao/somente-leitura", map[string]any{"ligada": true, "motivo": "tentando sem ser o dono"}},
		{"POST", "/v1/plataforma/protecao/sessoes/encerrar", map[string]any{"email": emailDono, "motivo": "tentando sem ser o dono"}},
		{"GET", "/v1/plataforma/prazos", nil},
		{"POST", "/v1/plataforma/prazos", map[string]any{"tipo": "chave", "titulo": "x", "vence_em": "2031-01-31", "aviso_dias": 30, "motivo": "tentando sem ser o dono"}},
		{"PUT", "/v1/plataforma/prazos/" + id, map[string]any{"tipo": "chave", "titulo": "x", "vence_em": "2031-01-31", "aviso_dias": 30, "motivo": "tentando sem ser o dono"}},
		{"POST", "/v1/plataforma/prazos/" + id + "/concluir", motivo},
		{"POST", "/v1/plataforma/prazos/" + id + "/excluir", motivo},
	} {
		expect(t, h.anon().do(x.metodo, x.rota, x.corpo), 401)
		expect(t, outro.do(x.metodo, x.rota, x.corpo), 404)
	}
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM plataforma_bloqueios) + (SELECT count(*) FROM plataforma_prazos)`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("quem não é dono gravou: %d %v", n, err)
	}
}

func TestPlataformaBloqueioDeEndereco(t *testing.T) {
	h, dono := setupProtecao(t, nil)
	cliente, email := h.empresa("Loja Bloqueio")
	chave, _ := h.chaveMCP(t, cliente, "Agente do bloqueio")
	login := map[string]any{"email": email, "senha": "senha-forte-123"}

	// sem bloqueio cadastrado, nada muda
	expect(t, cliente.doIP("GET", "/v1/auth/me", nil, "203.0.113.9", ""), 200)

	// o dono não se tranca fora: o próprio endereço, redes internas, redes enormes e texto qualquer são recusados
	for _, endereco := range []string{"198.51.100.10", "198.51.100.0/24", "10.0.0.5", "127.0.0.1", "::1", "0.0.0.0/0", "203.0.0.0/8", "2001::/16", "abc"} {
		r := dono.doIP("POST", "/v1/plataforma/protecao/bloqueios", map[string]any{"endereco": endereco, "motivo": "ataque repetido de senha"}, "198.51.100.10", "")
		expect(t, r, 422)
		if !strings.Contains(string(r.Body), "endereco") {
			t.Fatalf("%s: o erro tem de estar no campo do endereço: %s", endereco, r.Body)
		}
	}
	expect(t, dono.do("POST", "/v1/plataforma/protecao/bloqueios", map[string]any{"endereco": "203.0.113.0/24", "motivo": "curto"}), 422)

	bloquear(t, dono, "203.0.113.0/24", 1)
	expect(t, dono.do("POST", "/v1/plataforma/protecao/bloqueios", map[string]any{"endereco": "203.0.113.0/24", "motivo": "ataque repetido de senha"}), 409)

	// o endereço bloqueado não entra, não lê, não alcança nem o healthz nem o MCP
	for _, r := range []resp{
		cliente.doIP("GET", "/v1/auth/me", nil, "203.0.113.9", ""),
		h.anon().doIP("POST", "/v1/auth/login?modo=token", login, "203.0.113.9", ""),
		h.anon().doIP("GET", "/healthz", nil, "203.0.113.9", ""),
	} {
		expect(t, r, 403)
		if !strings.Contains(string(r.Body), "/problemas/endereco-bloqueado") {
			t.Fatalf("problema: %s", r.Body)
		}
	}
	if _, err := conectarMCPDe(h, chave, "203.0.113.9"); err == nil {
		t.Fatal("o MCP tem de recusar o endereço bloqueado")
	}
	s, err := conectarMCPDe(h, chave, "192.0.2.1")
	if err != nil {
		t.Fatalf("MCP de outro endereço: %v", err)
	}
	s.Close()
	// quem vale é o endereço que o proxy confiável viu (o último): o que o cliente escreveu antes não conta
	expect(t, cliente.doIP("GET", "/v1/auth/me", nil, "203.0.113.9, 192.0.2.1", ""), 200)
	expect(t, cliente.doIP("GET", "/v1/auth/me", nil, "192.0.2.1, 203.0.113.9", ""), 403)

	// a requisição comum não consulta o banco: a lista fica em memória por um prazo curto
	antes := h.app.Plataforma.LeiturasDosBloqueios()
	for range 20 {
		expect(t, cliente.doIP("GET", "/v1/auth/me", nil, "192.0.2.1", ""), 200)
	}
	if n := h.app.Plataforma.LeiturasDosBloqueios() - antes; n != 0 {
		t.Fatalf("20 requisições leram a lista %d vez(es)", n)
	}

	// o prazo do bloqueio vence sozinho
	h.app.Plataforma.Now = func() time.Time { return relogioFixo(t).Add(72 * time.Hour) }
	expect(t, cliente.doIP("GET", "/v1/auth/me", nil, "203.0.113.9", ""), 200)

	// remover libera na hora. O relógio volta (adiantado, a sessão do console vence) e a rede /24 vale de novo: o endereço é de fora dela
	h.app.Plataforma.Now = time.Now
	id := bloquear(t, dono, "192.0.2.77", 0)
	expect(t, cliente.doIP("GET", "/v1/auth/me", nil, "192.0.2.77", ""), 403)
	expect(t, dono.do("POST", "/v1/plataforma/protecao/bloqueios/"+id+"/remover", map[string]any{"motivo": "ataque encerrado"}), 200)
	expect(t, cliente.doIP("GET", "/v1/auth/me", nil, "192.0.2.77", ""), 200)
	expect(t, dono.do("POST", "/v1/plataforma/protecao/bloqueios/"+id+"/remover", map[string]any{"motivo": "ataque encerrado"}), 404)

	var n int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM plataforma_auditoria WHERE acao IN ('protecao.bloquear', 'protecao.desbloquear') AND motivo <> ''`).Scan(&n); err != nil || n != 3 {
		t.Fatalf("auditoria: %d %v", n, err)
	}
}

func TestPlataformaBloqueioDesligadoPeloAmbiente(t *testing.T) {
	h, dono := setupProtecao(t, func(c *config.Config) { c.Console.BloqueioIPDesligado = true })
	cliente, _ := h.empresa("Loja Variavel")
	bloquear(t, dono, "203.0.113.0/24", 0)
	expect(t, cliente.doIP("GET", "/v1/auth/me", nil, "203.0.113.9", ""), 200)
	r := dono.do("GET", "/v1/plataforma/protecao", nil)
	expect(t, r, 200)
	if r.M()["bloqueio_desligado"] != true {
		t.Fatalf("a tela precisa saber que o bloqueio está desativado: %s", r.Body)
	}
}

func TestPlataformaBloqueioNaoAlcancaOHostDoConsole(t *testing.T) {
	h, _ := setupProtecao(t, func(c *config.Config) { c.Console.Host = "console.nitrous.test" })
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO plataforma_bloqueios (id, rede, descricao, criado_em, criado_por)
		VALUES (gen_random_uuid(), '203.0.113.0/24', 'teste', now(), 'dono@nitrous.test')`); err != nil {
		t.Fatal(err)
	}
	h.app.Plataforma.Now = func() time.Time { return time.Now().Add(time.Minute) } // a lista em memória venceu
	expect(t, h.anon().doIP("GET", "/healthz", nil, "203.0.113.9", ""), 403)
	expect(t, h.anon().doIP("GET", "/healthz", nil, "203.0.113.9", "console.nitrous.test"), 200)
}

func TestPlataformaBloqueioFalhaDeLeituraDeixaPassar(t *testing.T) {
	h, dono := setupProtecao(t, nil)
	cliente, _ := h.empresa("Loja Falha")
	bloquear(t, dono, "203.0.113.0/24", 0)
	expect(t, cliente.doIP("GET", "/v1/auth/me", nil, "203.0.113.9", ""), 403)

	ctx := context.Background()
	devolver := func() {
		if _, err := h.db.Sys.Exec(ctx, `GRANT SELECT ON plataforma_bloqueios TO nitrous_sys`); err != nil {
			t.Error(err)
		}
	}
	if _, err := h.db.Sys.Exec(ctx, `REVOKE SELECT ON plataforma_bloqueios FROM nitrous_sys`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(devolver)
	log, anterior := &registroSeguro{}, slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(log, nil)))
	t.Cleanup(func() { slog.SetDefault(anterior) })

	h.app.Plataforma.Now = func() time.Time { return time.Now().Add(time.Minute) } // a lista em memória venceu
	expect(t, cliente.doIP("GET", "/v1/auth/me", nil, "203.0.113.9", ""), 200)
	if !strings.Contains(log.texto(), "a lista não pôde ser lida") {
		t.Fatalf("a falha tem de ir para o log: %s", log.texto())
	}
}

func TestPlataformaSomenteLeituraDeEmergencia(t *testing.T) {
	h, dono := setupProtecao(t, nil)
	loja, email := h.empresa("Loja Emergencia")
	agente := h.sessaoMCP(t, loja, "mcp:read", "mcp:write")
	cadastro := func(doc, nome string) resp { return loja.do("POST", "/v1/clientes", clientePJ(doc, nome)) }

	// nada ligado: tudo como sempre
	expect(t, cadastro("42407426000104", "Antes da Emergencia"), 201)
	antes := h.app.Plataforma.LeiturasDaEmergencia()
	for range 5 {
		expect(t, loja.do("POST", "/v1/clientes", map[string]any{}), 422)
	}
	if n := h.app.Plataforma.LeiturasDaEmergencia() - antes; n != 0 {
		t.Fatalf("as gravações seguintes leram o estado %d vez(es)", n)
	}

	ligar := func(v bool) {
		expect(t, dono.do("PUT", "/v1/plataforma/protecao/somente-leitura", map[string]any{"ligada": v, "motivo": "incidente em análise"}), 200)
	}
	ligar(true)

	r := cadastro("11222333000181", "Durante a Emergencia")
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "/problemas/somente-leitura-emergencia") {
		t.Fatalf("problema: %s", r.Body)
	}
	if _, err := chamarMCP(agente, "criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Pelo Agente"}); err == nil || !strings.Contains(err.Error(), "somente consulta") {
		t.Fatalf("o MCP tem de recusar a gravação: %v", err)
	}
	// leituras, login, o console e a própria saída continuam
	expect(t, loja.do("GET", "/v1/clientes", nil), 200)
	if _, err := chamarMCP(agente, "buscar_clientes", map[string]any{}); err != nil {
		t.Fatalf("leitura pelo MCP: %v", err)
	}
	expect(t, h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": email, "senha": "senha-forte-123"}), 200)
	expect(t, dono.do("GET", "/v1/plataforma/protecao", nil), 200)
	expect(t, dono.do("POST", "/v1/plataforma/prazos", map[string]any{"tipo": "obrigacao", "titulo": "Gravação no console", "vence_em": "2031-01-31", "aviso_dias": 30, "motivo": "console continua gravando"}), 201)

	ligar(false)
	expect(t, cadastro("11222333000181", "Depois da Emergencia"), 201)
	if _, err := chamarMCP(agente, "criar_cliente", map[string]any{"tipo_pessoa": "PF", "nome": "Pelo Agente"}); err != nil {
		t.Fatalf("depois de desativar: %v", err)
	}
}

func TestPlataformaEncerrarSessoes(t *testing.T) {
	h, dono := setupProtecao(t, nil)
	a, _ := h.empresa("Loja Sessoes A")
	b, emailB := h.empresa("Loja Sessoes B")
	encerrar := func(corpo map[string]any) resp {
		corpo["motivo"] = "aparelho perdido na loja"
		return dono.do("POST", "/v1/plataforma/protecao/sessoes/encerrar", corpo)
	}
	idDe := func(nome string) (id string) {
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT id::text FROM tenants WHERE nome = $1`, nome).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return
	}

	// o dono não encerra a própria sessão, nem pelo e-mail nem pela empresa
	expect(t, encerrar(map[string]any{"email": strings.ToUpper(emailDono)}), 422)
	expect(t, encerrar(map[string]any{"empresa_id": idDe("Empresa do Dono")}), 422)
	expect(t, encerrar(map[string]any{}), 422)
	expect(t, encerrar(map[string]any{"email": emailB, "empresa_id": idDe("Loja Sessoes A")}), 422)
	expect(t, encerrar(map[string]any{"email": "ninguem@nitrous.test"}), 422)
	expect(t, dono.do("GET", "/v1/plataforma/eu", nil), 200)

	r := encerrar(map[string]any{"empresa_id": idDe("Loja Sessoes A")})
	expect(t, r, 200)
	if r.M()["sessoes"].(float64) < 1 || r.M()["usuarios"].(float64) != 1 {
		t.Fatalf("contagem: %s", r.Body)
	}
	expect(t, a.do("GET", "/v1/auth/me", nil), 401)
	expect(t, b.do("GET", "/v1/auth/me", nil), 200)
	expect(t, encerrar(map[string]any{"email": emailB}), 200)
	expect(t, b.do("GET", "/v1/auth/me", nil), 401)
	expect(t, dono.do("GET", "/v1/plataforma/eu", nil), 200)
}

func TestPlataformaPrazosELembretes(t *testing.T) {
	_, dono := setupProtecao(t, nil)
	criar := func(tipo, titulo, vence, repete string) []map[string]any {
		t.Helper()
		r := dono.do("POST", "/v1/plataforma/prazos", map[string]any{"tipo": tipo, "titulo": titulo, "vence_em": vence, "repete": repete, "aviso_dias": 30, "motivo": "controle de prazos"})
		expect(t, r, 201)
		var l []map[string]any
		r.JSON(&l)
		return l
	}
	achar := func(l []map[string]any, titulo string) map[string]any {
		t.Helper()
		for _, x := range l {
			if x["titulo"] == titulo {
				return x
			}
		}
		t.Fatalf("faltou %q em %v", titulo, l)
		return nil
	}
	criar("chave", "Token de envio 1", diaRelogio(-2), "")
	criar("chave", "Token de envio 2", diaRelogio(10), "")
	l := criar("obrigacao", "Declaração mensal", "2031-01-31", "mensal")
	if x := achar(l, "Declaração mensal"); x["situacao"] != "em_dia" {
		t.Fatalf("situação: %v", x)
	}

	r := dono.do("GET", "/v1/plataforma/visao-geral", nil)
	expect(t, r, 200)
	corpo := string(r.Body)
	for _, quer := range []string{"Chave com prazo vencido: Token de envio 1", "Chave vence em 10 dias: Token de envio 2"} {
		if !strings.Contains(corpo, quer) {
			t.Fatalf("faltou o lembrete %q: %s", quer, corpo)
		}
	}
	if strings.Contains(corpo, "Declaração mensal") {
		t.Fatal("o que está fora do prazo de aviso não é alerta")
	}

	// concluir o que se repete avança sem perder o dia do mês; concluir de novo o mesmo vencimento é recusado
	concluir := func(id, visto string) resp {
		return dono.do("POST", "/v1/plataforma/prazos/"+id+"/concluir", map[string]any{"motivo": "obrigação cumprida", "vence_em": visto})
	}
	id := achar(l, "Declaração mensal")["id"].(string)
	var depois []map[string]any
	r = concluir(id, "2031-01-31")
	expect(t, r, 200)
	r.JSON(&depois)
	if x := achar(depois, "Declaração mensal"); x["vence_em"] != "2031-02-28" {
		t.Fatalf("próxima data: %v", x)
	}
	expect(t, concluir(id, "2031-01-31"), 409)
	r = concluir(id, "2031-02-28")
	expect(t, r, 200)
	r.JSON(&depois)
	if x := achar(depois, "Declaração mensal"); x["vence_em"] != "2031-03-31" {
		t.Fatalf("o dia do mês se perdeu: %v", x)
	}

	expect(t, dono.do("POST", "/v1/plataforma/prazos", map[string]any{"tipo": "chave", "titulo": " ", "vence_em": "31/01/2031", "aviso_dias": 30, "motivo": "curto"}), 422)
	expect(t, dono.do("POST", "/v1/plataforma/prazos/"+id+"/excluir", map[string]any{"motivo": "registro lançado por engano"}), 204)
	expect(t, dono.do("POST", "/v1/plataforma/prazos/"+id+"/excluir", map[string]any{"motivo": "registro lançado por engano"}), 404)
}
