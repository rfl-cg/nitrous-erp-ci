package app_test

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MCP-G1: na tela «Permitir» a pessoa concede só uma parte do que o aplicativo pediu («Só consultar»).

func oauthConsentir(c *client, p map[string]any, escopos []string) resp {
	body := map[string]any{"pedido": p, "loja_id": lojaDe(c.h.t, c), "permitir": true}
	if escopos != nil {
		body["escopos"] = escopos
	}
	return c.do("POST", "/v1/oauth/consentimento", body)
}

func oauthCodigoDe(t *testing.T, r resp) string {
	t.Helper()
	expect(t, r, 200)
	u, err := url.Parse(r.M()["url"].(string))
	if err != nil {
		t.Fatal(err)
	}
	return u.Query().Get("code")
}

func oauthRefresh(p map[string]any, refresh, scope string) url.Values {
	v := url.Values{"grant_type": {"refresh_token"}, "client_id": {p["client_id"].(string)}, "resource": {p["resource"].(string)}, "refresh_token": {refresh}}
	if scope != "" {
		v.Set("scope", scope)
	}
	return v
}

// escritaOAuth chama criar_cliente e devolve o resultado: a concessão de leitura é recusada com a mensagem de sempre.
func escritaOAuth(t *testing.T, h *harness, access, documento string) (*mcp.CallToolResult, string) {
	t.Helper()
	s, err := mcpSession(t, h, access) // mcp-sessao:ok token OAuth
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "criar_cliente", Arguments: clientePJ(documento, "Pelo agente")})
	if err != nil {
		t.Fatal(err)
	}
	return res, textoMCP(res)
}

func TestOAuthSoConsultar(t *testing.T) {
	h := setup(t)
	c, _ := oauthEmpresa(h, "OAuth leitura")
	p := oauthPedido(t, c) // pede mcp:read mcp:write
	// uma conexão completa, de antes: a escolha de outra não a muda
	completa := oauthAccess(t, c, p)
	if completa["scope"] != "mcp:read mcp:write" {
		t.Fatal(completa["scope"])
	}

	code := oauthCodigoDe(t, oauthConsentir(c, p, []string{"mcp:read"}))
	// o cliente que repete o pedido original na troca do código recebe o concedido
	v := oauthExchange(p, code)
	v.Set("scope", "mcp:read mcp:write")
	r := oauthForm(c, "/oauth/token", v)
	expect(t, r, 200)
	leitura := r.M()
	if leitura["scope"] != "mcp:read" {
		t.Fatal("concedeu mais que o escolhido", leitura["scope"])
	}

	s, err := mcpSession(t, h, leitura["access_token"].(string)) // mcp-sessao:ok token OAuth
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "buscar_clientes", Arguments: map[string]any{}})
	s.Close()
	if err != nil || res.IsError {
		t.Fatal("leitura recusada", err, textoMCP(res))
	}
	res, texto := escritaOAuth(t, h, leitura["access_token"].(string), "42407426000104")
	if !res.IsError || !strings.Contains(texto, "só tem o escopo mcp:read") {
		t.Fatal("gravou com concessão de leitura", texto)
	}
	if n := contar(t, h, `SELECT count(*) FROM pessoas WHERE nome = 'Pelo agente'`); n != 0 {
		t.Fatal("cliente gravado", n)
	}

	// o cliente que repete o pedido original no refresh segue conectado, só com a leitura
	refresh := leitura["refresh_token"].(string)
	for _, scope := range []string{"mcp:read mcp:write", "", "mcp:read mcp:write"} {
		r = oauthForm(c, "/oauth/token", oauthRefresh(p, refresh, scope))
		expect(t, r, 200)
		if r.M()["scope"] != "mcp:read" {
			t.Fatal(scope, "alargou", r.M()["scope"])
		}
		res, texto = escritaOAuth(t, h, r.M()["access_token"].(string), "11222333000181")
		if !res.IsError || !strings.Contains(texto, "só tem o escopo mcp:read") {
			t.Fatal(scope, "o refresh alargou", texto)
		}
		refresh = r.M()["refresh_token"].(string)
	}
	// sem nada em comum com o concedido, ou com escopo desconhecido: recusado, e a recusa não gasta o refresh
	for _, scope := range []string{"mcp:write", "mcp:read inexistente", "automacao"} {
		r = oauthForm(c, "/oauth/token", oauthRefresh(p, refresh, scope))
		expect(t, r, 400)
		if r.M()["error"] != "invalid_scope" {
			t.Fatal(scope, r.M())
		}
	}
	expect(t, oauthForm(c, "/oauth/token", oauthRefresh(p, refresh, "")), 200)

	// a conexão completa segue como era
	r = oauthForm(c, "/oauth/token", oauthRefresh(p, completa["refresh_token"].(string), ""))
	expect(t, r, 200)
	if r.M()["scope"] != "mcp:read mcp:write" {
		t.Fatal(r.M()["scope"])
	}
	if _, texto = escritaOAuth(t, h, r.M()["access_token"].(string), "04221987000125"); strings.Contains(texto, "só tem o escopo mcp:read") {
		t.Fatal("conexão completa virou leitura", texto)
	}

	// «Aplicativos conectados» mostra o concedido
	var conexoes struct {
		Items []struct {
			Escopos []string `json:"escopos"`
		} `json:"items"`
	}
	c.do("GET", "/v1/oauth/conexoes?sort=autorizado_em&order=asc", nil).JSON(&conexoes)
	if len(conexoes.Items) != 2 || !slices.Equal(conexoes.Items[0].Escopos, []string{"mcp:read", "mcp:write"}) || !slices.Equal(conexoes.Items[1].Escopos, []string{"mcp:read"}) {
		t.Fatal(conexoes.Items)
	}
}

func TestOAuthConsentimentoNuncaAlarga(t *testing.T) {
	h := setup(t)
	c, _ := oauthEmpresa(h, "OAuth alargar")
	p := oauthPedido(t, c)
	p["scope"] = "mcp:read"
	for _, escopos := range [][]string{{"mcp:read", "mcp:write"}, {"mcp:write"}, {"automacao"}, {""}, {}} {
		expect(t, oauthConsentir(c, p, escopos), 422)
	}
	if n := contar(t, h, `SELECT count(*) FROM oauth_concessoes`); n != 0 {
		t.Fatal("concessão criada", n)
	}
	// recusar não olha a escolha
	expect(t, c.do("POST", "/v1/oauth/consentimento", map[string]any{"pedido": p, "loja_id": lojaDe(t, c), "permitir": false, "escopos": []string{"mcp:write"}}), 200)
}

// A escolha é feita depois do código das duas etapas: a recusa de uma escolha inválida não gasta a prova.
func TestDuasEtapasProvaOAuthComSoConsultar(t *testing.T) {
	h := setup(t)
	avancar := relogioDe(h)
	c, _ := oauthEmpresa(h, "Duas Etapas Leitura")
	seg, _ := ligarDuasEtapas(t, h, c)
	p := oauthPedido(t, c)
	avancar(1)
	r := c.do("POST", "/v1/auth/2fa/oauth", provaCorpo(p, codigoAgora(t, h, seg)))
	expect(t, r, 200)
	corpo := map[string]any{"pedido": p, "loja_id": lojaDe(t, c), "permitir": true, "prova_2fa": r.M()["prova"], "escopos": []string{"automacao"}}
	expect(t, c.do("POST", "/v1/oauth/consentimento", corpo), 422)
	corpo["escopos"] = []string{"mcp:read"}
	code := oauthCodigoDe(t, c.do("POST", "/v1/oauth/consentimento", corpo))
	r = oauthForm(c, "/oauth/token", oauthExchange(p, code))
	expect(t, r, 200)
	if r.M()["scope"] != "mcp:read" {
		t.Fatal(r.M()["scope"])
	}
	expect(t, c.do("POST", "/v1/oauth/consentimento", corpo), 403) // uso único, como antes
}

// Deixar de fora parte do concedido continua recusado, e a recusa não gasta o refresh.
func TestOAuthRefreshPedindoMenosRecusado(t *testing.T) {
	h := setup(t)
	c, _ := oauthEmpresa(h, "OAuth menos")
	p := oauthPedido(t, c)
	refresh := oauthAccess(t, c, p)["refresh_token"].(string)
	for _, scope := range []string{"mcp:read", "mcp:write"} {
		r := oauthForm(c, "/oauth/token", oauthRefresh(p, refresh, scope))
		expect(t, r, 400)
		if r.M()["error"] != "invalid_scope" {
			t.Fatal(scope, r.M())
		}
	}
	r := oauthForm(c, "/oauth/token", oauthRefresh(p, refresh, "mcp:write mcp:read"))
	expect(t, r, 200)
	if r.M()["scope"] != "mcp:read mcp:write" {
		t.Fatal(r.M()["scope"])
	}
}

// `scope` só vale na gramática do RFC 6749 §3.3: outro separador é recusado em toda entrada, sem gastar código nem refresh.
func TestOAuthEscopoForaDaGramatica(t *testing.T) {
	h := setup(t)
	c, _ := oauthEmpresa(h, "OAuth gramática")
	p := oauthPedido(t, c)
	separadores := []string{"\t", "\n", "\r", "\v", "\u0085", "\u00a0", "\u2003", ",\"", "\\"}
	for _, sep := range separadores {
		p["scope"] = "mcp:read" + sep + "mcp:write"
		expect(t, c.do("POST", "/v1/oauth/solicitacao", p), 422)
		expect(t, oauthConsentir(c, p, nil), 422)
		q := url.Values{}
		for k, v := range p {
			q.Set(k, v.(string))
		}
		r := c.do("GET", "/oauth/authorize?"+q.Encode(), nil)
		expect(t, r, 400)
		if r.M()["error"] != "invalid_scope" {
			t.Fatalf("%q: %v", sep, r.M())
		}
	}
	if n := contar(t, h, `SELECT count(*) FROM oauth_concessoes`); n != 0 {
		t.Fatal("concessão criada", n)
	}
	// espaço repetido e nome repetido valem, e a lista da tela sai sem repetição
	p["scope"] = "  mcp:read   mcp:write  mcp:read "
	var solicitacao struct {
		Escopos []string `json:"escopos"`
	}
	c.do("POST", "/v1/oauth/solicitacao", p).JSON(&solicitacao)
	if !slices.Equal(solicitacao.Escopos, []string{"mcp:read", "mcp:write"}) {
		t.Fatal(solicitacao.Escopos)
	}

	// no token e no refresh
	recusado := func(v url.Values) {
		t.Helper()
		for _, sep := range []string{"\t", "\u0085"} {
			v.Set("scope", "mcp:read"+sep+"mcp:write")
			r := oauthForm(c, "/oauth/token", v)
			expect(t, r, 400)
			if r.M()["error"] != "invalid_scope" {
				t.Fatalf("%q: %v", sep, r.M())
			}
		}
		v.Del("scope")
	}
	v := oauthExchange(p, oauthCode(t, c, p))
	recusado(v)
	r := oauthForm(c, "/oauth/token", v)
	expect(t, r, 200)
	v = oauthRefresh(p, r.M()["refresh_token"].(string), "")
	recusado(v)
	expect(t, oauthForm(c, "/oauth/token", v), 200)
}

// Na troca do código, pedir menos que o concedido é recusado e não gasta o código.
func TestOAuthCodigoPedindoMenosNaoGasta(t *testing.T) {
	h := setup(t)
	c, _ := oauthEmpresa(h, "OAuth código menos")
	p := oauthPedido(t, c)
	v := oauthExchange(p, oauthCode(t, c, p))
	v.Set("scope", "mcp:read")
	r := oauthForm(c, "/oauth/token", v)
	expect(t, r, 400)
	if r.M()["error"] != "invalid_scope" {
		t.Fatal(r.M())
	}
	v.Del("scope")
	expect(t, oauthForm(c, "/oauth/token", v), 200)
}

// Refresh já usado revoga a família, venha o `scope` que vier: o que passa do concedido, o que deixa parte de fora ou o mal formado.
func TestOAuthRefreshReusadoRevogaComQualquerScope(t *testing.T) {
	h := setup(t)
	c, _ := oauthEmpresa(h, "OAuth reúso")
	p := oauthPedido(t, c)
	for _, caso := range []struct {
		concedido []string
		scope     string
	}{
		{[]string{"mcp:read"}, "mcp:read mcp:write"},
		{nil, "mcp:read"},
		{nil, "mcp:read\tmcp:write"},
	} {
		code := oauthCodigoDe(t, oauthConsentir(c, p, caso.concedido))
		r := oauthForm(c, "/oauth/token", oauthExchange(p, code))
		expect(t, r, 200)
		velho := r.M()["refresh_token"].(string)
		r = oauthForm(c, "/oauth/token", oauthRefresh(p, velho, ""))
		expect(t, r, 200)
		novo := r.M()
		r = oauthForm(c, "/oauth/token", oauthRefresh(p, velho, caso.scope))
		expect(t, r, 400)
		if r.M()["error"] != "invalid_grant" {
			t.Fatalf("%q: %v", caso.scope, r.M())
		}
		if s, err := mcpSession(t, h, novo["access_token"].(string)); err == nil { // mcp-sessao:ok token OAuth
			s.Close()
			t.Fatalf("%q: o reúso não revogou a família", caso.scope)
		}
		expect(t, oauthForm(c, "/oauth/token", oauthRefresh(p, novo["refresh_token"].(string), "")), 400)
	}
}
