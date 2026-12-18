package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/canais/conector/fake"
	"nitrous/api/internal/estoque/movimento"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/rede"
)

// CV-01: base dos Canais de venda, de ponta a ponta contra o canal falso (o servidor falso é o mesmo que a suíte de contrato usa).

type cenarioCanais struct {
	h      *harness
	c      *client
	email  string
	tenant uuid.UUID
	loja   string
	mundo  *fake.Mundo
}

// novoCenarioCanais cria uma empresa e liga o conector falso ao service (um servidor falso por teste).
func novoCenarioCanais(t *testing.T, h *harness, nome string) *cenarioCanais {
	t.Helper()
	m := fake.NovoMundo()
	t.Cleanup(m.Fechar)
	h.app.Canais.Registrar(fake.NovoConector(m.Servidor, nil))
	h.app.Canais.AjustarConfig(func(c *canaisConfig) {
		c.Espera = func(int) time.Duration { return time.Millisecond }
		c.JanelaEstoque = 0
	})
	return h.outraEmpresaCanais(t, nome, m)
}

func (h *harness) outraEmpresaCanais(t *testing.T, nome string, m *fake.Mundo) *cenarioCanais {
	t.Helper()
	c, email := h.empresa(nome)
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	return &cenarioCanais{h: h, c: c, email: email, tenant: tenantDe(t, h, email), loja: me["loja_atual"].(map[string]any)["id"].(string), mundo: m}
}

// conectar faz o OAuth inteiro: iniciar, «autorizar» no canal falso e voltar pelo retorno público. Devolve o id da conta.
func (x *cenarioCanais) conectar(t *testing.T, vendedor, tipo string) uuid.UUID {
	t.Helper()
	x.mundo.DefinirVendedor(vendedor, tipo)
	r := x.iniciar(t, map[string]any{"canal": "fake", "loja_id": x.loja, "apelido": "Minha loja"})
	expect(t, r, 200)
	u, err := url.Parse(r.M()["url"].(string))
	if err != nil || u.Query().Get("state") == "" {
		t.Fatalf("url de autorização sem state: %s", r.Body)
	}
	loc := x.retorno(t, u.Query().Get("state"), "ok-codigo")
	if !strings.Contains(loc, "conexao=ok") {
		t.Fatalf("a conexão deveria dar certo: %s", loc)
	}
	var id uuid.UUID
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT id FROM mkt_contas WHERE tenant_id = $1 AND ext_conta_id = $2`, x.tenant, vendedor).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// noncesCanais guarda, por state, o nonce do cookie que o navegador de quem iniciou recebeu.
var noncesCanais sync.Map

// iniciar começa a conexão (POST) e, como o navegador faria, guarda o cookie de nonce amarrado ao state devolvido.
func (x *cenarioCanais) iniciar(t *testing.T, corpo map[string]any) resp {
	t.Helper()
	r := x.c.do("POST", "/v1/canais/contas/iniciar", corpo)
	if r.Status != 200 {
		return r
	}
	u, _ := url.Parse(r.M()["url"].(string))
	for _, c := range (&http.Response{Header: r.Header}).Cookies() {
		if c.Name == "nitrous_canais_nonce" {
			if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/v1/canais/retorno" || c.MaxAge <= 0 {
				t.Fatalf("cookie do nonce sem os atributos de segurança: %v", c)
			}
			noncesCanais.Store(u.Query().Get("state"), c.Value)
		}
	}
	return r
}

// retorno chama o retorno público do OAuth, como o navegador que iniciou a conexão (com o cookie do nonce), sem seguir o
// redirecionamento, e devolve o Location.
func (x *cenarioCanais) retorno(t *testing.T, state, code string) string {
	t.Helper()
	n, _ := noncesCanais.Load(state)
	nonce, _ := n.(string)
	return x.retornoCom(t, state, code, nonce)
}

func (x *cenarioCanais) retornoCom(t *testing.T, state, code, nonce string) string {
	t.Helper()
	cl := &http.Client{CheckRedirect: rede.SemRedirecionar}
	req, _ := http.NewRequest(http.MethodGet, x.h.srv.URL+"/v1/canais/retorno/fake?"+url.Values{"state": {state}, "code": {code}}.Encode(), nil)
	if nonce != "" {
		req.AddCookie(&http.Cookie{Name: "nitrous_canais_nonce", Value: nonce})
	}
	res, err := cl.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusSeeOther {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("o retorno deveria redirecionar (303): %d %s", res.StatusCode, b)
	}
	return res.Header.Get("Location")
}

// aviso envia um aviso assinado do canal falso ao receptor público.
func (x *cenarioCanais) aviso(t *testing.T, vendedor, topico, recurso, id string) int {
	t.Helper()
	corpo, cab := x.mundo.Aviso(vendedor, topico, recurso, id)
	return postAviso(t, x.h, corpo, cab)
}

func postAviso(t *testing.T, h *harness, corpo []byte, cab http.Header) int {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, h.srv.URL+"/v1/canais/avisos/fake", strings.NewReader(string(corpo)))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range cab {
		req.Header[k] = v
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	return res.StatusCode
}

func rodadasCanais(t *testing.T, h *harness, quantas int) {
	t.Helper()
	for range quantas {
		if _, err := h.app.Canais.Rodada(context.Background()); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Millisecond)
	}
}

func contaSQL(t *testing.T, h *harness, q string, args ...any) int {
	t.Helper()
	var n int
	if err := h.db.Sys.QueryRow(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func textoSQL(t *testing.T, h *harness, q string, args ...any) string {
	t.Helper()
	var s string
	if err := h.db.Sys.QueryRow(context.Background(), q, args...).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

// ---------- conexão ----------

func TestCanaisConectarPeloOAuth(t *testing.T) {
	h := setup(t)
	a := novoCenarioCanais(t, h, "Canais Conectar A")

	// o canal e a loja precisam existir
	expect(t, a.c.do("POST", "/v1/canais/contas/iniciar", map[string]any{"canal": "naoexiste", "loja_id": a.loja}), 422)
	expect(t, a.c.do("POST", "/v1/canais/contas/iniciar", map[string]any{"canal": "fake", "loja_id": uuid.NewString()}), 422)

	conta := a.conectar(t, "V1", "PJ")
	var contas []map[string]any
	a.c.do("GET", "/v1/canais/contas", nil).JSON(&contas)
	if len(contas) != 1 || contas[0]["id"] != conta.String() || contas[0]["situacao"] != "conectada" || contas[0]["canal"] != "fake" || contas[0]["loja_id"] != a.loja || contas[0]["apelido"] != "Minha loja" {
		t.Fatalf("lista de contas: %v", contas)
	}
	// o cadastro de canais de venda ganhou o canal (os relatórios por canal funcionam sem mudança)
	if contaSQL(t, h, `SELECT count(*) FROM canais_venda cv JOIN mkt_contas c ON c.canal_venda_id = cv.id WHERE c.id = $1 AND cv.nome = 'Canal fake'`, conta) != 1 {
		t.Fatal("a conta deveria ligar a um canal de venda do cadastro")
	}
	// a conexão já agendou a primeira busca
	if contaSQL(t, h, `SELECT count(*) FROM mkt_jobs WHERE conta_id = $1 AND tipo = 'sync' AND estado = 'pendente'`, conta) != 1 {
		t.Fatal("deveria haver uma sincronização inicial na fila")
	}
	// auditado, sem segredo
	if contaSQL(t, h, `SELECT count(*) FROM audit_log WHERE entidade = 'canal_conta' AND entidade_id = $1 AND acao = 'conectada'`, conta) != 1 {
		t.Fatal("a conexão deveria ser auditada")
	}

	// o state é de uso único
	r := a.iniciar(t, map[string]any{"canal": "fake", "loja_id": a.loja})
	u, _ := url.Parse(r.M()["url"].(string))
	state := u.Query().Get("state")
	if loc := a.retorno(t, state, "ok-codigo"); !strings.Contains(loc, "conexao=ok") {
		t.Fatalf("1º uso: %s", loc)
	}
	if loc := a.retorno(t, state, "ok-codigo"); !strings.Contains(loc, "conexao=erro") {
		t.Fatalf("o state não pode valer duas vezes: %s", loc)
	}
	// state adulterado, de lixo, e código recusado
	if loc := a.retorno(t, state[:len(state)-3]+"AAA", "ok-codigo"); !strings.Contains(loc, "conexao=erro") {
		t.Fatalf("state adulterado: %s", loc)
	}
	if loc := a.retorno(t, "lixo", "ok-codigo"); !strings.Contains(loc, "conexao=erro") {
		t.Fatalf("state de lixo: %s", loc)
	}
	// o retorno só vale no navegador que iniciou: sem o cookie do nonce, ou com o de outra conexão, é recusado (e o state NÃO é gasto)
	r = a.iniciar(t, map[string]any{"canal": "fake", "loja_id": a.loja})
	u, _ = url.Parse(r.M()["url"].(string))
	st := u.Query().Get("state")
	nonceOk, _ := noncesCanais.Load(st)
	for nome, n := range map[string]string{"sem cookie": "", "cookie alheio": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"} {
		if loc := a.retornoCom(t, st, "ok-codigo", n); !strings.Contains(loc, "conexao=erro") {
			t.Fatalf("retorno %s deveria ser recusado: %s", nome, loc)
		}
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_contas WHERE tenant_id = $1 AND ext_conta_id = 'V1'`, a.tenant) != 1 {
		t.Fatal("o retorno recusado não pode alterar contas")
	}
	if loc := a.retornoCom(t, st, "ok-codigo", nonceOk.(string)); !strings.Contains(loc, "conexao=ok") {
		t.Fatalf("o navegador certo ainda deveria conseguir concluir: %s", loc)
	}
	r = a.iniciar(t, map[string]any{"canal": "fake", "loja_id": a.loja})
	u, _ = url.Parse(r.M()["url"].(string))
	if loc := a.retorno(t, u.Query().Get("state"), "ruim"); !strings.Contains(loc, "conexao=erro") {
		t.Fatalf("código recusado pelo canal: %s", loc)
	}
	// reconectar a mesma conta não duplica
	a.conectar(t, "V1", "PJ")
	if contaSQL(t, h, `SELECT count(*) FROM mkt_contas WHERE tenant_id = $1`, a.tenant) != 1 {
		t.Fatal("reconectar a mesma conta do canal não pode criar outra")
	}
}

func TestCanaisSoVendedorPJEUmaContaPorEmpresa(t *testing.T) {
	h := setup(t)
	a := novoCenarioCanais(t, h, "Canais PJ A")
	b := h.outraEmpresaCanais(t, "Canais PJ B", a.mundo)

	// pessoa física: recusada, com a explicação em português
	a.mundo.DefinirVendedor("PF1", "PF")
	r := a.iniciar(t, map[string]any{"canal": "fake", "loja_id": a.loja})
	u, _ := url.Parse(r.M()["url"].(string))
	loc := a.retorno(t, u.Query().Get("state"), "ok-codigo")
	if !strings.Contains(loc, "conexao=erro") || !strings.Contains(loc, "jur%C3%ADdica") {
		t.Fatalf("pessoa física deveria ser recusada com o motivo: %s", loc)
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_contas WHERE ext_conta_id = 'PF1'`) != 0 {
		t.Fatal("conta PF não pode ficar gravada")
	}

	// a conta do canal só liga a uma empresa por vez
	a.conectar(t, "V9", "PJ")
	b.mundo.DefinirVendedor("V9", "PJ")
	r = b.iniciar(t, map[string]any{"canal": "fake", "loja_id": b.loja})
	u, _ = url.Parse(r.M()["url"].(string))
	loc = b.retorno(t, u.Query().Get("state"), "ok-codigo")
	if !strings.Contains(loc, "conexao=erro") || !strings.Contains(loc, "outra+empresa") {
		t.Fatalf("a conta já conectada em outra empresa deveria ser recusada: %s", loc)
	}
	var contasB []map[string]any
	b.c.do("GET", "/v1/canais/contas", nil).JSON(&contasB)
	if len(contasB) != 0 {
		t.Fatalf("a B não pode ver nem ficar com a conta da A: %v", contasB)
	}
	// desconectada, a conta fica livre para a outra empresa
	var contasA []map[string]any
	a.c.do("GET", "/v1/canais/contas", nil).JSON(&contasA)
	expect(t, a.c.do("POST", "/v1/canais/contas/"+contasA[0]["id"].(string)+"/desconectar", nil), 204)
	b.conectar(t, "V9", "PJ")
}

func TestCanaisDesconectarApagaCredenciaisEParaOsJobs(t *testing.T) {
	h := setup(t)
	a := novoCenarioCanais(t, h, "Canais Desconectar")
	conta := a.conectar(t, "V1", "PJ")
	if contaSQL(t, h, `SELECT count(*) FROM mkt_credenciais WHERE conta_id = $1`, conta) != 1 {
		t.Fatal("deveria haver credencial")
	}
	expect(t, a.c.do("POST", "/v1/canais/contas/"+conta.String()+"/desconectar", nil), 204)
	if contaSQL(t, h, `SELECT count(*) FROM mkt_credenciais WHERE conta_id = $1`, conta) != 0 {
		t.Fatal("as credenciais deveriam ser apagadas")
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_jobs WHERE conta_id = $1 AND estado IN ('pendente', 'reservado')`, conta) != 0 {
		t.Fatal("os jobs deveriam parar")
	}
	var contas []map[string]any
	a.c.do("GET", "/v1/canais/contas", nil).JSON(&contas)
	if len(contas) != 0 {
		t.Fatalf("a conta desconectada sai da lista: %v", contas)
	}
	expect(t, a.c.do("POST", "/v1/canais/contas/"+conta.String()+"/sincronizar", nil), 409)
	expect(t, a.c.do("POST", "/v1/canais/contas/"+conta.String()+"/desconectar", nil), 204) // idempotente
	// o histórico fica
	if contaSQL(t, h, `SELECT count(*) FROM mkt_log WHERE conta_id = $1 AND tipo = 'desconectada'`, conta) != 1 {
		t.Fatal("a desconexão deveria ficar na atividade")
	}
}

// ---------- credenciais ----------

// Nada de token fora do cofre: nem no banco em claro, nem na API, nem no MCP, nem na atividade ou na auditoria.
func TestCanaisCofreNaoVazaSegredos(t *testing.T) {
	h := setup(t)
	a := novoCenarioCanais(t, h, "Canais Cofre")
	conta := a.conectar(t, "V1", "PJ")
	cr, err := h.app.Canais.Credencial(context.Background(), a.tenant, conta)
	if err != nil || cr.Acesso == "" || cr.Renovacao == "" {
		t.Fatalf("credencial: %v", err)
	}
	segredos := []string{cr.Acesso, cr.Renovacao}

	// no banco: bytes cifrados
	var acc, ref []byte
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT access_cifrado, refresh_cifrado FROM mkt_credenciais WHERE conta_id = $1`, conta).Scan(&acc, &ref); err != nil {
		t.Fatal(err)
	}
	for _, s := range segredos {
		if strings.Contains(string(acc), s) || strings.Contains(string(ref), s) {
			t.Fatal("token em claro no banco")
		}
	}
	// nas tabelas de apoio e nos registros
	for _, q := range []string{
		`SELECT coalesce(string_agg(l::text, ' '), '') FROM mkt_log l`, `SELECT coalesce(string_agg(c::text, ' '), '') FROM mkt_contas c`,
		`SELECT coalesce(string_agg(a::text, ' '), '') FROM audit_log a`, `SELECT coalesce(string_agg(j::text, ' '), '') FROM mkt_jobs j`,
		`SELECT coalesce(string_agg(e::text, ' '), '') FROM eventos e`,
	} {
		txt := textoSQL(t, h, q)
		for _, s := range segredos {
			if strings.Contains(txt, s) {
				t.Fatalf("token em claro: %s", q)
			}
		}
	}
	// na API
	corpo := string(a.c.do("GET", "/v1/canais/contas", nil).Body) + string(a.c.do("GET", "/v1/canais/contas/"+conta.String(), nil).Body) + string(a.c.do("GET", "/v1/canais/atividade", nil).Body)
	for _, s := range segredos {
		if strings.Contains(corpo, s) {
			t.Fatal("token na resposta da API")
		}
	}
	for _, k := range []string{"access", "refresh", "token", "credencial", "cifrado"} {
		if strings.Contains(strings.ToLower(corpo), `"`+k) {
			t.Fatalf("campo de credencial na resposta da API: %s", k)
		}
	}
	// no MCP
	s := h.sessaoMCP(t, a.c)
	for _, ferr := range []string{"listar_contas_canais", "atividade_canais"} {
		res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: ferr, Arguments: map[string]any{}})
		if err != nil || res.IsError {
			t.Fatalf("%s: %v %+v", ferr, err, res)
		}
		b, _ := json.Marshal(res)
		for _, sg := range segredos {
			if strings.Contains(string(b), sg) {
				t.Fatalf("%s devolveu token", ferr)
			}
		}
		if ferr == "listar_contas_canais" && !strings.Contains(string(b), conta.String()) {
			t.Fatalf("o MCP deveria listar a conta: %s", b)
		}
	}
	// copiar a linha cifrada para outra conta não abre
	var outra uuid.UUID
	b := h.outraEmpresaCanais(t, "Canais Cofre B", a.mundo)
	outra = b.conectar(t, "V2", "PJ")
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE mkt_credenciais SET access_cifrado = $2, refresh_cifrado = $3 WHERE conta_id = $1`, outra, acc, ref); err != nil {
		t.Fatal(err)
	}
	if _, err := h.app.Canais.Credencial(context.Background(), b.tenant, outra); err == nil {
		t.Fatal("a credencial de outra conta não pode ser decifrada (contexto autenticado)")
	}
}

// O refresh token do canal gira e só vale uma vez: renovações simultâneas precisam virar UMA chamada ao canal.
func TestCanaisRenovacaoSerializada(t *testing.T) {
	h := setup(t)
	a := novoCenarioCanais(t, h, "Canais Refresh")
	a.mundo.VidaDoToken(2 * time.Minute) // nasce perto de vencer (a margem de renovação é de 10 minutos)
	conta := a.conectar(t, "V1", "PJ")
	a.mundo.VidaDoToken(time.Hour) // o token renovado dura
	a.mundo.AtrasarToken(150 * time.Millisecond)

	const n = 8
	var wg sync.WaitGroup
	acessos := make([]string, n)
	erros := make([]error, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cr, err := h.app.Canais.Credencial(context.Background(), a.tenant, conta)
			acessos[i], erros[i] = cr.Acesso, err
		}()
	}
	wg.Wait()
	for i := range n {
		if erros[i] != nil {
			t.Fatalf("goroutine %d: %v", i, erros[i])
		}
		if acessos[i] != acessos[0] {
			t.Fatalf("todas deveriam receber o mesmo token renovado: %q x %q", acessos[i], acessos[0])
		}
	}
	if got := a.mundo.Renovacoes(); got != 1 {
		t.Fatalf("o canal deveria receber UMA renovação, recebeu %d", got)
	}
	if sit := textoSQL(t, h, `SELECT situacao FROM mkt_contas WHERE id = $1`, conta); sit != "conectada" {
		t.Fatalf("a conta não pode cair em reconectar: %s", sit)
	}
	if v := contaSQL(t, h, `SELECT versao FROM mkt_credenciais WHERE conta_id = $1`, conta); v != 2 {
		t.Fatalf("a credencial deveria estar na versão 2: %d", v)
	}
	// com o token novo e valendo, nada mais é renovado
	if _, err := h.app.Canais.Credencial(context.Background(), a.tenant, conta); err != nil || a.mundo.Renovacoes() != 1 {
		t.Fatalf("não deveria renovar de novo: %v (%d)", err, a.mundo.Renovacoes())
	}
}

func TestCanaisRenovacaoRecusadaPedeReconexaoEOsJobsEsperam(t *testing.T) {
	h := setup(t)
	a := novoCenarioCanais(t, h, "Canais Reconectar")
	a.mundo.VidaDoToken(2 * time.Minute)
	conta := a.conectar(t, "V1", "PJ")
	a.mundo.RevogarTokens()
	// um job de preço espera na fila
	limparJobs(t, h)
	anuncio := semearAnuncio(t, h, a, conta, "A1", nil)
	enfileirarPrecoSQL(t, h, a.tenant, conta, anuncio, "9.90")

	if _, err := h.app.Canais.Credencial(context.Background(), a.tenant, conta); err == nil {
		t.Fatal("o canal revogou: deveria dar erro")
	} else if strings.Contains(err.Error(), "ref-") || strings.Contains(err.Error(), "acc-") {
		t.Fatalf("o erro vazou token: %v", err)
	}
	var sit, cod, msg string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT situacao, erro_codigo, erro_msg FROM mkt_contas WHERE id = $1`, conta).Scan(&sit, &cod, &msg); err != nil {
		t.Fatal(err)
	}
	if sit != "reconectar" || cod != "invalid_grant" || msg == "" {
		t.Fatalf("a conta deveria pedir reconexão com o motivo: %s %s %s", sit, cod, msg)
	}
	var contas []map[string]any
	a.c.do("GET", "/v1/canais/contas", nil).JSON(&contas)
	if contas[0]["situacao"] != "reconectar" || contas[0]["erro_msg"] == "" {
		t.Fatalf("a API deveria mostrar o motivo: %v", contas[0])
	}
	// os jobs da conta param (nem são escolhidos) e voltam quando ela reconecta
	rodadasCanais(t, h, 2)
	if contaSQL(t, h, `SELECT count(*) FROM mkt_jobs WHERE conta_id = $1 AND estado = 'pendente' AND tipo = 'preco'`, conta) != 1 || a.mundo.Chamadas("anuncio-preco") != 0 {
		t.Fatal("com a conta em «reconectar» nada vai ao canal")
	}
	expect(t, a.c.do("POST", "/v1/canais/contas/"+conta.String()+"/sincronizar", nil), 409)
	a.conectar(t, "V1", "PJ")
	if sit := textoSQL(t, h, `SELECT situacao FROM mkt_contas WHERE id = $1`, conta); sit != "conectada" {
		t.Fatalf("reconectada: %s", sit)
	}
	rodadasCanais(t, h, 3)
	if contaSQL(t, h, `SELECT count(*) FROM mkt_jobs WHERE conta_id = $1 AND tipo = 'preco' AND estado = 'feito'`, conta) != 1 {
		t.Fatal("o job pendente deveria seguir depois da reconexão")
	}
	an, _ := a.mundo.Anuncio("A1")
	if !an.Preco.Equal(decimal.RequireFromString("9.90")) {
		t.Fatalf("o preço deveria ter chegado ao canal: %v", an.Preco)
	}
}

// Token revogado no meio: 401 renova uma vez e tenta de novo; se continuar recusando, a conta pede reconexão.
func TestCanaisUnauthorizedRenovaUmaVez(t *testing.T) {
	h := setup(t)
	a := novoCenarioCanais(t, h, "Canais 401")
	conta := a.conectar(t, "V1", "PJ")
	limparJobs(t, h)
	anuncio := semearAnuncio(t, h, a, conta, "A1", nil)
	// o canal passa a recusar o token atual (revogado de lado), mas o refresh token continua valendo? Não: revoga tudo
	a.mundo.RevogarTokens()
	enfileirarPrecoSQL(t, h, a.tenant, conta, anuncio, "5.55")
	rodadasCanais(t, h, 2)
	if sit := textoSQL(t, h, `SELECT situacao FROM mkt_contas WHERE id = $1`, conta); sit != "reconectar" {
		t.Fatalf("depois de renovar e ainda ser recusada, a conta pede reconexão: %s", sit)
	}
	if n := a.mundo.Renovacoes(); n != 1 {
		t.Fatalf("uma renovação por 401, não %d", n)
	}
	// o job não gastou tentativa e continua na fila
	if contaSQL(t, h, `SELECT count(*) FROM mkt_jobs WHERE conta_id = $1 AND tipo = 'preco' AND estado = 'pendente' AND tentativas = 0`, conta) != 1 {
		t.Fatal("o job deveria voltar à fila sem gastar tentativa")
	}
}

// ---------- receptor de avisos ----------

func TestCanaisReceptorDeAvisos(t *testing.T) {
	h := setup(t)
	a := novoCenarioCanais(t, h, "Canais Avisos A")
	b := h.outraEmpresaCanais(t, "Canais Avisos B", a.mundo)
	contaA := a.conectar(t, "VA", "PJ")
	b.conectar(t, "VB", "PJ")

	// aviso válido de VA: grava na empresa A, e só nela
	if st := a.aviso(t, "VA", "pedidos", "P1", "n-1"); st != 200 {
		t.Fatalf("aviso válido: %d", st)
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_avisos WHERE tenant_id = $1 AND conta_id = $2 AND topico = 'pedidos' AND recurso = 'P1' AND estado = 'pendente'`, a.tenant, contaA) != 1 {
		t.Fatal("o aviso deveria estar na caixa de entrada da A")
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_avisos WHERE tenant_id = $1`, b.tenant) != 0 {
		t.Fatal("a B não pode receber aviso da A")
	}
	if raw := textoSQL(t, h, `SELECT convert_from(corpo, 'UTF8') FROM mkt_avisos LIMIT 1`); !strings.Contains(raw, `"vendedor":"VA"`) {
		t.Fatalf("o corpo bruto deveria ficar guardado: %s", raw)
	}
	// o mesmo aviso reentregue: 200 e nada a mais (idempotência)
	for range 3 {
		if st := a.aviso(t, "VA", "pedidos", "P1", "n-1"); st != 200 {
			t.Fatal(st)
		}
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_avisos WHERE tenant_id = $1`, a.tenant) != 1 {
		t.Fatal("o aviso repetido não pode duplicar")
	}
	// outro aviso (id diferente) do MESMO pedido ainda pendente é juntado ao que já espera
	if st := a.aviso(t, "VA", "pedidos", "P1", "n-2"); st != 200 {
		t.Fatal(st)
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_avisos WHERE tenant_id = $1`, a.tenant) != 1 {
		t.Fatal("aviso do mesmo recurso ainda pendente deveria juntar, não duplicar")
	}
	// aviso de outro pedido entra
	if st := a.aviso(t, "VA", "pedidos", "P2", "n-2b"); st != 200 {
		t.Fatal(st)
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_avisos WHERE tenant_id = $1`, a.tenant) != 2 {
		t.Fatal("aviso novo deveria entrar")
	}
	// vendedor desconhecido: 200 (para o canal não desligar a assinatura) e nada gravado
	if st := a.aviso(t, "NINGUEM", "pedidos", "P9", "n-9"); st != 200 {
		t.Fatalf("vendedor desconhecido deveria dar 200: %d", st)
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_avisos`) != 2 {
		t.Fatal("vendedor desconhecido não grava nada")
	}
	// assinatura errada: 401 e nada gravado
	corpo, cab := a.mundo.AvisoAdulterado()
	if st := postAviso(t, h, corpo, cab); st != 401 {
		t.Fatalf("assinatura errada deveria dar 401: %d", st)
	}
	corpo, _ = a.mundo.Aviso("VA", "pedidos", "P1", "n-3")
	if st := postAviso(t, h, corpo, http.Header{}); st != 401 {
		t.Fatalf("sem assinatura deveria dar 401: %d", st)
	}
	if st := postAviso(t, h, []byte("lixo"), http.Header{}); st != 401 {
		t.Fatalf("lixo deveria dar 401: %d", st)
	}
	// canal que não existe, e corpo grande
	req, _ := http.NewRequest(http.MethodPost, h.srv.URL+"/v1/canais/avisos/inexistente", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	if res, _ := http.DefaultClient.Do(req); res.StatusCode != 404 {
		t.Fatalf("canal inexistente: %d", res.StatusCode)
	}
	grande := `{"vendedor":"VA","topico":"pedidos","recurso":"` + strings.Repeat("x", 70<<10) + `"}`
	if st := postAviso(t, h, []byte(grande), http.Header{"X-Fake-Assinatura": {fake.Assinar([]byte(grande))}}); st != 413 {
		t.Fatalf("corpo grande deveria dar 413: %d", st)
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_avisos`) != 2 {
		t.Fatal("nada mais deveria ter sido gravado")
	}
	// conta desconectada: o vendedor deixa de ser reconhecido
	expect(t, a.c.do("POST", "/v1/canais/contas/"+contaA.String()+"/desconectar", nil), 204)
	if st := a.aviso(t, "VA", "pedidos", "P1", "n-4"); st != 200 || contaSQL(t, h, `SELECT count(*) FROM mkt_avisos WHERE ext_conta_id = 'VA' AND recebido_em > now() - interval '5 seconds' AND estado = 'pendente'`) != 0 {
		t.Fatal("depois de desconectar, o aviso é ignorado")
	}
}

// O corpo do aviso nunca é confiado: o trabalhador busca o recurso no canal com o token da conta. Vários avisos do mesmo
// pedido viram uma busca só.
func TestCanaisAvisoViraBuscaDoRecurso(t *testing.T) {
	h := setup(t)
	a := novoCenarioCanais(t, h, "Canais Avisos Job")
	conta := a.conectar(t, "VA", "PJ")
	limparJobs(t, h) // sem a 1ª sincronização
	a.mundo.SemearPedidos([]conector.PedidoCanal{{ExtID: "P1", Status: "pago", CriadoEm: time.Now(), Total: decimal.RequireFromString("20")}})

	for _, id := range []string{"n-1", "n-2", "n-3"} {
		a.aviso(t, "VA", "pedidos", "P1", id)
	}
	a.aviso(t, "VA", "outro-topico", "X", "n-4") // tópico desconhecido: é gravado e dispensado
	if a.mundo.Chamadas("pedido") != 0 {
		t.Fatal("o receptor não pode falar com o canal")
	}
	rodadasCanais(t, h, 1)
	if contaSQL(t, h, `SELECT count(*) FROM mkt_avisos WHERE estado = 'feito'`) != 2 { // os 3 do P1 viraram 1 + o de outro tópico
		t.Fatal("os avisos deveriam ficar «feito»")
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_avisos WHERE estado = 'feito' AND length(corpo) > 0`) != 0 {
		t.Fatal("o corpo bruto deveria ser esvaziado depois do tratamento")
	}
	rodadasCanais(t, h, 1)
	if got := a.mundo.Chamadas("pedido"); got != 1 {
		t.Fatalf("três avisos do mesmo pedido deveriam virar UMA busca; foram %d", got)
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_log WHERE conta_id = $1 AND tipo = 'pedido' AND mensagem LIKE 'Pedido P1 recebido%'`, conta) != 1 {
		t.Fatal("o pedido buscado deveria chegar a AoPedido (na CV-01, a atividade)")
	}
	// pedido que não existe mais no canal: o job falha pela regra, sem repetir
	a.aviso(t, "VA", "pedidos", "FANTASMA", "n-5")
	rodadasCanais(t, h, 3)
	if contaSQL(t, h, `SELECT count(*) FROM mkt_jobs WHERE conta_id = $1 AND alvo = 'FANTASMA' AND estado = 'falhou' AND tentativas = 1`, conta) != 1 {
		t.Fatal("pedido inexistente deveria falhar na hora, sem repetir")
	}
}

// ---------- jobs, tentativas e limitador ----------

func TestCanaisJobsTentativasComEsperaEFalhaFinal(t *testing.T) {
	h := setup(t)
	a := novoCenarioCanais(t, h, "Canais Retry")
	h.app.Canais.AjustarConfig(func(c *canaisConfig) { c.MaxTentativas = 3 })
	conta := a.conectar(t, "V1", "PJ")
	limparJobs(t, h)
	anuncio := semearAnuncio(t, h, a, conta, "A1", nil)

	// canal fora do ar: espera crescente e, na 3ª, falha com a mensagem em português
	a.mundo.FalharProximas(100)
	enfileirarPrecoSQL(t, h, a.tenant, conta, anuncio, "7.00")
	rodadasCanais(t, h, 1)
	if contaSQL(t, h, `SELECT count(*) FROM mkt_jobs WHERE conta_id = $1 AND estado = 'pendente' AND tentativas = 1 AND proxima_em > now() - interval '1 second'`, conta) != 1 {
		t.Fatal("a 1ª falha deveria voltar à fila com espera")
	}
	rodadasCanais(t, h, 12)
	var estado, publico string
	var tent int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT estado, erro_publico, tentativas FROM mkt_jobs WHERE conta_id = $1 AND tipo = 'preco'`, conta).Scan(&estado, &publico, &tent); err != nil {
		t.Fatal(err)
	}
	if estado != "falhou" || tent != 3 || !strings.Contains(publico, "várias tentativas") {
		t.Fatalf("depois de 3 tentativas deveria falhar: %s %d %q", estado, tent, publico)
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_log WHERE conta_id = $1 AND tipo = 'falha_job' AND nivel = 'erro'`, conta) != 1 {
		t.Fatal("a falha final deveria ir à atividade")
	}
	if chamadas := a.mundo.Chamadas("anuncio-preco"); chamadas != 3 {
		t.Fatalf("o canal deveria ter sido tentado 3 vezes: %d", chamadas)
	}

	// recusa por regra (preço abaixo do mínimo): falha na primeira, com o motivo do canal
	a.mundo.FalharProximas(0)
	a.mundo.RecusarProxima("Preço abaixo do mínimo permitido.")
	enfileirarPrecoSQL(t, h, a.tenant, conta, anuncio, "0.10")
	rodadasCanais(t, h, 2)
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT estado, erro_publico, tentativas FROM mkt_jobs WHERE conta_id = $1 AND tipo = 'preco' ORDER BY criado_em DESC LIMIT 1`, conta).Scan(&estado, &publico, &tent); err != nil {
		t.Fatal(err)
	}
	if estado != "falhou" || tent != 1 || publico != "Preço abaixo do mínimo permitido." {
		t.Fatalf("erro de regra falha na hora, com o motivo: %s %d %q", estado, tent, publico)
	}
	// e a API mostra as falhas da conta
	var cc map[string]any
	a.c.do("GET", "/v1/canais/contas/"+conta.String(), nil).JSON(&cc)
	if cc["jobs_falhos"].(float64) != 2 {
		t.Fatalf("a conta deveria mostrar 2 tarefas com falha: %v", cc)
	}
}

// A cota é do aplicativo, compartilhada por todas as empresas: o 429 faz o canal inteiro recuar e o job espera o Retry-After.
func TestCanaisLimiteDoCanalRecuaParaTodos(t *testing.T) {
	h := setup(t)
	a := novoCenarioCanais(t, h, "Canais Limite A")
	b := h.outraEmpresaCanais(t, "Canais Limite B", a.mundo)
	contaA := a.conectar(t, "VA", "PJ")
	contaB := b.conectar(t, "VB", "PJ")
	limparJobs(t, h)
	anA := semearAnuncio(t, h, a, contaA, "A1", nil)
	enfileirarPrecoSQL(t, h, a.tenant, contaA, anA, "3.00")

	a.mundo.LimitarProximas(1, 1*time.Second)
	rodadasCanais(t, h, 1)
	// o job da A volta à fila sem gastar tentativa e só depois do Retry-After; o limitador global segurou o canal
	var quando time.Time
	var tent int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT proxima_em, tentativas FROM mkt_jobs WHERE conta_id = $1 AND tipo = 'preco'`, contaA).Scan(&quando, &tent); err != nil {
		t.Fatal(err)
	}
	if tent != 0 || time.Until(quando) < 500*time.Millisecond {
		t.Fatalf("o job deveria esperar o Retry-After (1s) sem gastar tentativa: tentativas=%d em %v", tent, time.Until(quando))
	}
	if h.app.Canais.Limitador().Reservar("fake") <= 0 {
		t.Fatal("o limitador global deveria estar recuado para o canal inteiro")
	}
	// por isso o job da B (outra empresa, mesmo canal) também espera: a cota é uma só
	anB := semearAnuncio(t, h, b, contaB, "B1", nil)
	enfileirarPrecoSQL(t, h, b.tenant, contaB, anB, "4.00")
	chamadas := a.mundo.Chamadas("anuncio-preco")
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, _ = h.app.Canais.Rodada(ctx) // o contexto curto interrompe a espera da ficha
	if a.mundo.Chamadas("anuncio-preco") != chamadas {
		t.Fatal("durante o recuo nenhuma empresa pode chamar o canal")
	}
}

// ---------- estoque ----------

func TestCanaisEstoqueEventoCoalescidoEEnviadoComSaldoAtual(t *testing.T) {
	h := setup(t)
	a := novoCenarioCanais(t, h, "Canais Estoque A")
	b := h.outraEmpresaCanais(t, "Canais Estoque B", a.mundo) // empresa sem canal: nada muda para ela
	conta := a.conectar(t, "V1", "PJ")
	limparJobs(t, h)
	base := carregarBase(t, a.c)
	rp := a.c.do("POST", "/v1/produtos", produto(base, "Camiseta canal", map[string]any{"lojas": []map[string]any{{"loja_id": base.loja, "minimo": "0", "atual": "10"}}}))
	expect(t, rp, 201)
	item := uuid.MustParse(rp.M()["id"].(string))
	a.mundo.SemearAnuncios([]conector.Anuncio{{ExtID: "A1", Titulo: "Camiseta", Estado: "ativo", Preco: decimal.RequireFromString("50"), Qtd: 10}})
	anuncio := semearAnuncio(t, h, a, conta, "A1", &item)

	base0 := contaSQL(t, h, `SELECT count(*) FROM eventos WHERE tenant_id = $1 AND tipo = 'estoque.saldo_alterado' AND agregado_id = $2`, a.tenant, item)
	// três ajustes seguidos: três eventos, UM job pendente (coalescência), enviado com o saldo ATUAL
	for _, q := range []string{"1", "2", "3"} {
		expect(t, a.c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "itens": []map[string]any{{"item_id": item, "quantidade": q}}}), 201)
	}
	if contaSQL(t, h, `SELECT count(*) FROM eventos WHERE tenant_id = $1 AND tipo = 'estoque.saldo_alterado' AND agregado_id = $2`, a.tenant, item) != base0+3 {
		t.Fatal("cada movimento deveria publicar o evento na mesma transação")
	}
	rodadas(t, h, 1) // despachante: entrega o evento ao consumidor «canais»
	if contaSQL(t, h, `SELECT count(*) FROM mkt_jobs WHERE conta_id = $1 AND tipo = 'estoque' AND estado = 'pendente'`, conta) != 1 {
		t.Fatalf("os três eventos deveriam coalescer em um job pendente por anúncio: %d", contaSQL(t, h, `SELECT count(*) FROM mkt_jobs WHERE conta_id = $1 AND tipo = 'estoque'`, conta))
	}
	rodadasCanais(t, h, 1)
	an, _ := a.mundo.Anuncio("A1")
	if an.Qtd != 16 { // 10 + 1 + 2 + 3
		t.Fatalf("o canal deveria receber o saldo atual (16): %d", an.Qtd)
	}
	if a.mundo.Chamadas("anuncio-estoque") != 1 {
		t.Fatalf("uma chamada só: %d", a.mundo.Chamadas("anuncio-estoque"))
	}
	if contaSQL(t, h, `SELECT qtd_enviada FROM mkt_anuncios WHERE id = $1`, anuncio) != 16 {
		t.Fatal("o espelho deveria guardar o enviado")
	}
	// evento repetido (entrega «pelo menos uma vez») com o canal já no número certo: o job vê e não chama
	if err := h.app.Canais.EmpurrarEstoque(context.Background(), a.tenant, item, uuid.MustParse(a.loja)); err != nil {
		t.Fatal(err)
	}
	rodadasCanais(t, h, 1)
	if a.mundo.Chamadas("anuncio-estoque") != 1 {
		t.Fatal("o canal já tem esse número: não deveria chamar de novo")
	}
	// uma saída de venda muda o número outra vez
	expect(t, a.c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": item, "quantidade": "6"}}}), 201)
	rodadas(t, h, 5)
	rodadasCanais(t, h, 1)
	if an, _ = a.mundo.Anuncio("A1"); an.Qtd != 10 {
		t.Fatalf("saldo 10 depois da saída: %d", an.Qtd)
	}
	// reserva de segurança da conta e saldo negativo (nunca envia menos que zero)
	h.db.Sys.Exec(context.Background(), `UPDATE mkt_contas SET config = '{"reserva_estoque": 4}' WHERE id = $1`, conta)
	expect(t, a.c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "itens": []map[string]any{{"item_id": item, "quantidade": "1"}}}), 201)
	rodadas(t, h, 5)
	rodadasCanais(t, h, 1)
	if an, _ = a.mundo.Anuncio("A1"); an.Qtd != 7 { // saldo 11 - reserva 4
		t.Fatalf("saldo 11 menos a reserva de 4: %d", an.Qtd)
	}
	expect(t, a.c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "saida", "itens": []map[string]any{{"item_id": item, "quantidade": "9"}}}), 201)
	rodadas(t, h, 5)
	rodadasCanais(t, h, 1)
	if an, _ = a.mundo.Anuncio("A1"); an.Qtd != 0 {
		t.Fatalf("saldo 2 menos a reserva de 4 nunca passa de zero: %d", an.Qtd)
	}

	// rollback não gera evento nem job
	antes := contaSQL(t, h, `SELECT count(*) FROM eventos WHERE tenant_id = $1 AND tipo = 'estoque.saldo_alterado'`, a.tenant)
	txEmpresa(t, h, a.tenant, false, func(ctx context.Context, tx pgx.Tx) error {
		_, err := movimento.Aplicar(authctx.With(ctx, authctx.Principal{TenantID: a.tenant, Perms: []string{"*"}}), tx, movimento.Mov{LojaID: uuid.MustParse(a.loja), ItemID: item, Tipo: movimento.Entrada, Qtd: decimal.NewFromInt(5), Origem: "ajuste", PermiteNegativo: true})
		return err
	})
	if contaSQL(t, h, `SELECT count(*) FROM eventos WHERE tenant_id = $1 AND tipo = 'estoque.saldo_alterado'`, a.tenant) != antes {
		t.Fatal("o rollback do movimento não pode deixar evento")
	}
	// empresa sem conta de canal: o movimento não publica nada (nenhuma mudança de comportamento)
	baseB := carregarBase(t, b.c)
	rb := b.c.do("POST", "/v1/produtos", produto(baseB, "Sem canal", nil))
	expect(t, rb, 201)
	expect(t, b.c.do("POST", "/v1/ajustes-estoque", map[string]any{"tipo": "entrada", "itens": []map[string]any{{"item_id": rb.M()["id"], "quantidade": "2"}}}), 201)
	if contaSQL(t, h, `SELECT count(*) FROM eventos WHERE tenant_id = $1 AND tipo = 'estoque.saldo_alterado'`, b.tenant) != 0 {
		t.Fatal("quem não tem canal não ganha evento de estoque")
	}
	// o evento é interno: nenhum webhook pode assiná-lo
	var tipos []map[string]any
	a.c.do("GET", "/v1/webhooks/eventos", nil).JSON(&tipos)
	for _, tp := range tipos {
		if tp["tipo"] == eventos.EstoqueSaldoAlterado {
			t.Fatal("estoque.saldo_alterado é interno e não pode ser assinado por webhook")
		}
	}
}

// ---------- consulta de reserva ----------

func TestCanaisSincronizarAgoraEConsultaDeReserva(t *testing.T) {
	h := setup(t)
	a := novoCenarioCanais(t, h, "Canais Sync")
	conta := a.conectar(t, "V1", "PJ")
	a.mundo.SemearAnuncios([]conector.Anuncio{
		{ExtID: "A1", Titulo: "Um", SKU: "S1", Estado: "ativo", Preco: decimal.RequireFromString("10"), Qtd: 3},
		{ExtID: "A2", Titulo: "Dois", SKU: "S2", Estado: "pausado", Preco: decimal.RequireFromString("20"), Qtd: 0, Variacoes: []conector.Variacao{{ExtID: "V1", SKU: "S2-1", Qtd: 5}}},
		{ExtID: "A3", Titulo: "Três", SKU: "S3", Estado: "ativo", Preco: decimal.RequireFromString("30"), Qtd: 7},
	})
	agora := time.Now()
	a.mundo.SemearPedidos([]conector.PedidoCanal{
		{ExtID: "P1", Status: "pago", CriadoEm: agora.Add(-time.Hour), Total: decimal.RequireFromString("10")},
		{ExtID: "P2", Status: "pago", CriadoEm: agora.Add(-2 * time.Hour), Total: decimal.RequireFromString("20")},
		{ExtID: "P3", Status: "pago", CriadoEm: agora.Add(-90 * 24 * time.Hour), Total: decimal.RequireFromString("30")}, // fora da janela de 30 dias
	})
	// a sincronização inicial (da conexão) importa os anúncios e os pedidos recentes
	rodadasCanais(t, h, 2)
	if contaSQL(t, h, `SELECT count(*) FROM mkt_anuncios WHERE conta_id = $1`, conta) != 3 || contaSQL(t, h, `SELECT count(*) FROM mkt_variacoes`) != 1 {
		t.Fatal("os anúncios (e a variação) deveriam estar no espelho")
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_log WHERE conta_id = $1 AND tipo = 'pedido'`, conta) != 2 {
		t.Fatal("só os 2 pedidos dentro de 30 dias deveriam chegar")
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_contas WHERE id = $1 AND marco_pedidos IS NOT NULL AND ultima_sync_em IS NOT NULL`, conta) != 1 {
		t.Fatal("o marco e a última sincronização deveriam avançar")
	}
	// sincronizar agora: 202 e uma só tarefa (duas chamadas juntam)
	expect(t, a.c.do("POST", "/v1/canais/contas/"+conta.String()+"/sincronizar", nil), 202)
	expect(t, a.c.do("POST", "/v1/canais/contas/"+conta.String()+"/sincronizar", nil), 202)
	if contaSQL(t, h, `SELECT count(*) FROM mkt_jobs WHERE conta_id = $1 AND tipo = 'sync' AND estado = 'pendente'`, conta) != 1 {
		t.Fatal("duas ordens de sincronizar viram uma tarefa")
	}
	rodadasCanais(t, h, 2)
	// o intervalo da consulta de reserva vence sozinho
	jobs := contaSQL(t, h, `SELECT count(*) FROM mkt_jobs WHERE conta_id = $1 AND tipo = 'sync'`, conta)
	rodadasCanais(t, h, 1)
	if contaSQL(t, h, `SELECT count(*) FROM mkt_jobs WHERE conta_id = $1 AND tipo = 'sync'`, conta) != jobs {
		t.Fatal("antes do intervalo não deveria haver consulta nova")
	}
	h.db.Sys.Exec(context.Background(), `UPDATE mkt_contas SET ultima_sync_em = now() - interval '20 minutes' WHERE id = $1`, conta)
	rodadasCanais(t, h, 1)
	if contaSQL(t, h, `SELECT count(*) FROM mkt_jobs WHERE conta_id = $1 AND tipo = 'sync'`, conta) != jobs+1 {
		t.Fatal("vencido o intervalo, a consulta de reserva deveria entrar sozinha")
	}
	// atividade
	var pag map[string]any
	a.c.do("GET", "/v1/canais/atividade?conta_id="+conta.String()+"&per_page=5", nil).JSON(&pag)
	if pag["total"].(float64) < 3 || len(pag["items"].([]any)) != 5 {
		t.Fatalf("atividade: %v", pag)
	}
	expect(t, a.c.do("GET", "/v1/canais/atividade?nivel=erro", nil), 200)
	expect(t, a.c.do("GET", "/v1/canais/atividade?nivel=xxx", nil), 422)
}

// ---------- isolamento, permissões e papéis do banco ----------

func TestIsolamentoCanais(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a := novoCenarioCanais(t, h, "Canais Iso A")
	b := h.outraEmpresaCanais(t, "Canais Iso B", a.mundo)
	contaA := a.conectar(t, "VA", "PJ")
	contaB := b.conectar(t, "VB", "PJ")
	anA := semearAnuncio(t, h, a, contaA, "A1", nil)
	a.aviso(t, "VA", "pedidos", "P1", "n-1")
	enfileirarPrecoSQL(t, h, a.tenant, contaA, anA, "1.00")
	h.db.Sys.Exec(ctx, `INSERT INTO mkt_variacoes (tenant_id, anuncio_id, ext_variacao_id) VALUES ($1, $2, 'V1')`, a.tenant, anA)

	// a API da B não enxerga nem mexe na conta da A
	var contas []map[string]any
	b.c.do("GET", "/v1/canais/contas", nil).JSON(&contas)
	if len(contas) != 1 || contas[0]["id"] != contaB.String() {
		t.Fatalf("a B viu conta da A: %v", contas)
	}
	expect(t, b.c.do("GET", "/v1/canais/contas/"+contaA.String(), nil), 404)
	expect(t, b.c.do("POST", "/v1/canais/contas/"+contaA.String()+"/desconectar", nil), 404)
	expect(t, b.c.do("POST", "/v1/canais/contas/"+contaA.String()+"/sincronizar", nil), 404)
	var pag map[string]any
	b.c.do("GET", "/v1/canais/atividade?conta_id="+contaA.String(), nil).JSON(&pag)
	if pag["total"].(float64) != 0 {
		t.Fatalf("a B viu a atividade da A: %v", pag)
	}
	r := b.c.do("POST", "/v1/canais/contas/iniciar", map[string]any{"canal": "fake", "loja_id": a.loja}) // loja da outra empresa
	expect(t, r, 422)

	// CV-09: a B não vê, não lê nem responde pergunta ou conversa da A
	var perguntaA uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `INSERT INTO mkt_perguntas (tenant_id, conta_id, ext_id, texto) VALUES ($1, $2, 'Q-A', 'x') RETURNING id`, a.tenant, contaA).Scan(&perguntaA); err != nil {
		t.Fatal(err)
	}
	h.db.Sys.Exec(ctx, `INSERT INTO mkt_mensagens (tenant_id, conta_id, ext_id, ext_pack_id, sentido, comprador_ext_id) VALUES ($1, $2, 'M-A', 'PK-A', 'recebida', '77')`, a.tenant, contaA)
	b.c.do("GET", "/v1/canais/perguntas", nil).JSON(&pag)
	if pag["total"].(float64) != 0 {
		t.Fatalf("a B viu pergunta da A: %v", pag)
	}
	expect(t, b.c.do("GET", "/v1/canais/perguntas/"+perguntaA.String(), nil), 404)
	expect(t, b.c.do("POST", "/v1/canais/perguntas/"+perguntaA.String()+"/responder", map[string]any{"texto": "oi"}), 404)
	expect(t, b.c.do("GET", "/v1/canais/mensagens/"+contaA.String()+"/PK-A", nil), 404)
	expect(t, b.c.do("POST", "/v1/canais/mensagens/"+contaA.String()+"/PK-A/enviar", map[string]any{"texto": "oi"}), 404)
	b.c.do("GET", "/v1/canais/mensagens", nil).JSON(&pag)
	if pag["total"].(float64) != 0 {
		t.Fatalf("a B viu conversa da A: %v", pag)
	}
}

func TestIsolamentoCanaisBanco(t *testing.T) {
	h := setup(t)
	ctx := context.Background()
	a := novoCenarioCanais(t, h, "Canais Banco A")
	b := h.outraEmpresaCanais(t, "Canais Banco B", a.mundo)
	contaA := a.conectar(t, "VA", "PJ")
	b.conectar(t, "VB", "PJ")
	anA := semearAnuncio(t, h, a, contaA, "A1", nil)
	a.aviso(t, "VA", "pedidos", "P1", "n-1")
	enfileirarPrecoSQL(t, h, a.tenant, contaA, anA, "1.00")

	h.db.Sys.Exec(ctx, `INSERT INTO mkt_pedidos (tenant_id, conta_id, ext_pedido_id) VALUES ($1, $2, 'P-ISO')`, a.tenant, contaA)
	h.db.Sys.Exec(ctx, `INSERT INTO mkt_status_mapa (tenant_id, conta_id, status_canal, situacao_id) SELECT $1, $2, 'pago', id FROM situacoes_pedido WHERE tenant_id = $1 AND etapa = 'venda' LIMIT 1`, a.tenant, contaA)
	// CV-08: uma publicação da A (com um produto da A) para o teste de visibilidade e de FK composta
	var itemA uuid.UUID
	if err := h.db.Sys.QueryRow(ctx, `INSERT INTO itens (id, tenant_id, tipo, codigo, nome) VALUES (gen_random_uuid(), $1, 'produto', 'ISO-PUB', 'Produto Iso') RETURNING id`, a.tenant).Scan(&itemA); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO mkt_publicacoes (tenant_id, conta_id, item_id, chave, titulo, categoria_id) VALUES ($1, $2, $3, 'iso', 'Iso', 'MLB1')`, a.tenant, contaA, itemA); err != nil {
		t.Fatal(err)
	}
	h.db.Sys.Exec(ctx, `INSERT INTO mkt_etiquetas_lotes (tenant_id, conta_id, formato, nome, tipo, dados, expira_em) VALUES ($1, $2, 'pdf', 'x.pdf', 'application/pdf', '\x25'::bytea, now() + interval '1 day')`, a.tenant, contaA)
	// CV-09: perguntas, mensagens e respostas rápidas
	h.db.Sys.Exec(ctx, `INSERT INTO mkt_perguntas (tenant_id, conta_id, ext_id, texto) VALUES ($1, $2, 'Q-ISO', 'x')`, a.tenant, contaA)
	h.db.Sys.Exec(ctx, `INSERT INTO mkt_mensagens (tenant_id, conta_id, ext_id, ext_pack_id, sentido) VALUES ($1, $2, 'M-ISO', 'P-ISO', 'recebida')`, a.tenant, contaA)
	h.db.Sys.Exec(ctx, `INSERT INTO mkt_respostas_rapidas (tenant_id, titulo, texto) VALUES ($1, 'iso', 'iso')`, a.tenant)
	h.db.Sys.Exec(ctx, `INSERT INTO mkt_privacidade (tenant_id, conta_id, ext_solicitacao_id, dados) VALUES ($1, $2, 'S-ISO', '{}')`, a.tenant, contaA)
	tabelas := []string{"mkt_contas", "mkt_credenciais", "mkt_oauth_estados", "mkt_log", "mkt_anuncios", "mkt_variacoes", "mkt_avisos", "mkt_jobs", "mkt_pedidos", "mkt_status_mapa", "mkt_privacidade", "mkt_publicacoes", "mkt_etiquetas_lotes", "mkt_perguntas", "mkt_mensagens", "mkt_respostas_rapidas"}
	// o papel da aplicação, dentro da empresa B, não enxerga linha da A em nenhuma tabela
	for _, tabela := range tabelas {
		txEmpresa(t, h, b.tenant, false, func(ctx context.Context, tx pgx.Tx) error {
			var outras int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+tabela+` WHERE tenant_id <> app_tenant()`).Scan(&outras); err != nil {
				return err
			}
			if outras != 0 {
				t.Fatalf("a empresa B enxerga %d linha(s) de %s da A", outras, tabela)
			}
			return nil
		})
	}
	// e não grava em nome da A
	txEmpresa(t, h, b.tenant, false, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO mkt_log (tenant_id, conta_id, tipo, mensagem) VALUES ($1, $2, 'x', 'x')`, a.tenant, contaA); err == nil {
			t.Fatal("B gravou atividade em nome da A")
		}
		return nil
	})
	// FK composta: nada aponta para linha de outra empresa
	for nome, q := range map[string]string{
		"anuncio de B numa conta da A":    `INSERT INTO mkt_anuncios (tenant_id, conta_id, ext_id) VALUES ($1, $2, 'X')`,
		"job de B numa conta da A":        `INSERT INTO mkt_jobs (tenant_id, conta_id, tipo, chave_idempotencia) VALUES ($1, $2, 'sync', 'x')`,
		"aviso de B numa conta da A":      `INSERT INTO mkt_avisos (tenant_id, conta_id, canal, ext_conta_id, topico, chave_dedupe) VALUES ($1, $2, 'fake', 'x', 'x', 'x')`,
		"log de B numa conta da A":        `INSERT INTO mkt_log (tenant_id, conta_id, tipo, mensagem) VALUES ($1, $2, 'x', 'x')`,
		"publicação de B numa conta da A": `INSERT INTO mkt_publicacoes (tenant_id, conta_id, item_id, chave, titulo, categoria_id) SELECT $1, $2, id, 'x', 'x', 'x' FROM itens WHERE codigo = 'ISO-PUB' AND tenant_id <> $1`,
		"pedido de B numa conta da A":     `INSERT INTO mkt_pedidos (tenant_id, conta_id, ext_pedido_id) VALUES ($1, $2, 'X')`,
		"mapa de B numa conta da A":       `INSERT INTO mkt_status_mapa (tenant_id, conta_id, status_canal, situacao_id) SELECT $1, $2, 'outro', id FROM situacoes_pedido WHERE tenant_id = $1 AND etapa = 'venda' LIMIT 1`,
		"etiquetas de B numa conta da A":  `INSERT INTO mkt_etiquetas_lotes (tenant_id, conta_id, formato, nome, tipo, dados, expira_em) VALUES ($1, $2, 'pdf', 'x', 'x', '\x25'::bytea, now())`,
		"pergunta de B numa conta da A":   `INSERT INTO mkt_perguntas (tenant_id, conta_id, ext_id) VALUES ($1, $2, 'X')`,
		"mensagem de B numa conta da A":   `INSERT INTO mkt_mensagens (tenant_id, conta_id, ext_id, ext_pack_id, sentido) VALUES ($1, $2, 'X', 'X', 'recebida')`,
		"pedido de dados de B na A":       `INSERT INTO mkt_privacidade (tenant_id, conta_id, ext_solicitacao_id, dados) VALUES ($1, $2, 'X', '{}')`,
	} {
		if _, err := h.db.Sys.Exec(ctx, q, b.tenant, contaA); err == nil || !strings.Contains(err.Error(), "tenant_fk") {
			t.Fatalf("FK composta deveria barrar %s: %v", nome, err)
		}
	}
	if _, err := h.db.Sys.Exec(ctx, `INSERT INTO mkt_contas (tenant_id, canal, ext_conta_id, loja_id) VALUES ($1, 'fake', 'Z9', $2)`, b.tenant, a.loja); err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("a conta da B não pode usar a loja da A: %v", err)
	}

	// O papel nitrous_sys (receptor e trabalhadores) NÃO lê as tabelas; só as funções SECURITY DEFINER, que devolvem ids.
	for _, tabela := range tabelas {
		var n int
		if err := h.api.Sys.QueryRow(ctx, `SELECT count(*) FROM `+tabela).Scan(&n); err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Fatalf("o papel sys não pode ler %s: %v", tabela, err)
		}
	}
	var tenant, conta uuid.UUID
	if err := h.api.Sys.QueryRow(ctx, `SELECT o_tenant, o_conta FROM app_mkt_conta_por_ext('fake', 'VA')`).Scan(&tenant, &conta); err != nil || tenant != a.tenant || conta != contaA {
		t.Fatalf("a função deveria devolver só (empresa, conta): %v %v %v", tenant, conta, err)
	}
	var n int
	if err := h.api.Sys.QueryRow(ctx, `SELECT count(*) FROM app_mkt_conta_por_ext('fake', 'NAO-EXISTE')`).Scan(&n); err != nil || n != 0 {
		t.Fatal("vendedor desconhecido não devolve nada")
	}
	if err := h.api.Sys.QueryRow(ctx, `SELECT count(*) FROM app_mkt_trabalho_vencido(10)`).Scan(&n); err != nil || n < 1 {
		t.Fatalf("a função de trabalho vencido deveria listar as empresas: %v %d", err, n)
	}
	// o papel da aplicação não chama as funções do sys
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM app_mkt_conta_por_ext('fake', 'VA')`).Scan(&n); err == nil {
		t.Fatal("o papel da aplicação não deveria poder executar a função do sys")
	}
	// expurgo: apaga o concluído antigo e mantém o resto
	h.db.Sys.Exec(ctx, `UPDATE mkt_jobs SET estado = 'feito', criado_em = now() - interval '40 days' WHERE conta_id = $1`, contaA)
	h.db.Sys.Exec(ctx, `UPDATE mkt_avisos SET estado = 'feito', recebido_em = now() - interval '40 days'`)
	if err := h.app.Canais.Expurgar(ctx); err != nil {
		t.Fatal(err)
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_jobs WHERE conta_id = $1 AND estado = 'feito'`, contaA) != 0 || contaSQL(t, h, `SELECT count(*) FROM mkt_avisos`) != 0 {
		t.Fatal("o expurgo deveria apagar o concluído com mais de 30 dias")
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_contas`) != 2 {
		t.Fatal("o expurgo não apaga contas")
	}
}

func TestCanaisPermissoesELojas(t *testing.T) {
	h := setup(t)
	a := novoCenarioCanais(t, h, "Canais Perm")
	conta := a.conectar(t, "V1", "PJ")

	sem, _ := usuarioNoGrupo(t, h, a.c, "Sem canais", []string{})
	ver, _ := usuarioNoGrupo(t, h, a.c, "Ver canais", []string{"canais.ver"})
	cfg, _ := usuarioNoGrupo(t, h, a.c, "Configurar canais", []string{"canais.ver", "canais.configurar"})
	syn, _ := usuarioNoGrupo(t, h, a.c, "Sincronizar canais", []string{"canais.ver", "canais.sincronizar"})
	id := conta.String()
	corpo := map[string]any{"canal": "fake", "loja_id": a.loja}

	for nome, rq := range map[string]resp{
		"listar":    sem.do("GET", "/v1/canais/contas", nil),
		"obter":     sem.do("GET", "/v1/canais/contas/"+id, nil),
		"atividade": sem.do("GET", "/v1/canais/atividade", nil),
		"iniciar":   ver.do("POST", "/v1/canais/contas/iniciar", corpo),
		"desconect": ver.do("POST", "/v1/canais/contas/"+id+"/desconectar", nil),
		"sincron":   ver.do("POST", "/v1/canais/contas/"+id+"/sincronizar", nil),
		"sinc-cfg":  cfg.do("POST", "/v1/canais/contas/"+id+"/sincronizar", nil),
		"cfg-sync":  syn.do("POST", "/v1/canais/contas/iniciar", corpo),
		"syn-desc":  syn.do("POST", "/v1/canais/contas/"+id+"/desconectar", nil),
	} {
		if rq.Status != 403 {
			t.Fatalf("%s deveria dar 403: %d %s", nome, rq.Status, rq.Body)
		}
	}
	expect(t, ver.do("GET", "/v1/canais/contas", nil), 200)
	expect(t, ver.do("GET", "/v1/canais/contas/"+id, nil), 200)
	expect(t, ver.do("GET", "/v1/canais/atividade", nil), 200)
	expect(t, cfg.do("POST", "/v1/canais/contas/iniciar", corpo), 200)
	expect(t, syn.do("POST", "/v1/canais/contas/"+id+"/sincronizar", nil), 202)
	// o catálogo de permissões e os escopos do MCP
	var cat []map[string]any
	a.c.do("GET", "/v1/permissoes", nil).JSON(&cat)
	achou := 0
	for _, m := range cat {
		for _, it := range m["itens"].([]any) {
			switch it.(map[string]any)["chave"] {
			case "canais.ver", "canais.configurar", "canais.sincronizar":
				achou++
			}
		}
	}
	if achou != 3 {
		t.Fatalf("as 3 permissões deveriam estar no catálogo: %d", achou)
	}

	// loja sem acesso: quem só tem a loja A não vê a conta de uma loja B
	r := a.c.do("POST", "/v1/lojas", map[string]any{"nome": "Filial Canais"})
	expect(t, r, 201)
	lojaB := r.M()["id"].(string)
	h.db.Sys.Exec(context.Background(), `UPDATE mkt_contas SET loja_id = $2 WHERE id = $1`, conta, lojaB)
	var contas []map[string]any
	ver.do("GET", "/v1/canais/contas", nil).JSON(&contas)
	if len(contas) != 0 {
		t.Fatalf("quem não acessa a loja não vê a conta: %v", contas)
	}
	expect(t, ver.do("GET", "/v1/canais/contas/"+id, nil), 403)
	expect(t, syn.do("POST", "/v1/canais/contas/"+id+"/sincronizar", nil), 403)
	expect(t, cfg.do("POST", "/v1/canais/contas/iniciar", map[string]any{"canal": "fake", "loja_id": lojaB}), 403)
	a.c.do("GET", "/v1/canais/contas", nil).JSON(&contas) // o administrador ("*") vê
	if len(contas) != 1 {
		t.Fatalf("o administrador vê todas: %v", contas)
	}
}

// ---------- helpers de dados ----------

// semearAnuncio grava um anúncio no espelho (como a sincronização faria), opcionalmente ligado a um produto.
func semearAnuncio(t *testing.T, h *harness, x *cenarioCanais, conta uuid.UUID, ext string, item *uuid.UUID) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO mkt_anuncios (id, tenant_id, conta_id, ext_id, titulo, item_id, vinculo) VALUES ($1, $2, $3, $4, $4, $5, CASE WHEN $5::uuid IS NULL THEN 'sem' ELSE 'ok' END)`,
		id, x.tenant, conta, ext, item); err != nil {
		t.Fatal(err)
	}
	if _, ok := x.mundo.Anuncio(ext); !ok {
		x.mundo.AdicionarAnuncio(conector.Anuncio{ExtID: ext, Titulo: ext, Estado: "ativo", Preco: decimal.RequireFromString("1"), Qtd: 1})
	}
	return id
}

func enfileirarPrecoSQL(t *testing.T, h *harness, tenant, conta, anuncio uuid.UUID, preco string) {
	t.Helper()
	p, _ := json.Marshal(map[string]any{"anuncio_id": anuncio, "preco": preco})
	if _, err := h.db.Sys.Exec(context.Background(), `INSERT INTO mkt_jobs (tenant_id, conta_id, tipo, alvo, chave_idempotencia, payload) VALUES ($1, $2, 'preco', $3, $4, $5)`,
		tenant, conta, anuncio.String(), fmt.Sprintf("preco:%s:%d", anuncio, time.Now().UnixNano()), p); err != nil {
		t.Fatal(err)
	}
}

// limparJobs dá por feita a sincronização inicial de todas as contas e adia a próxima consulta de reserva: o teste controla os jobs.
// vencerJobs deixa os jobs pendentes da conta prontos para a próxima rodada. A fila compara com o relógio do banco; um teste que
// adianta o relógio do service enfileira «no futuro» e precisa disto para a rodada pegar o job.
func vencerJobs(t *testing.T, h *harness, conta uuid.UUID) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE mkt_jobs SET proxima_em = now() WHERE conta_id = $1 AND estado = 'pendente'`, conta); err != nil {
		t.Fatal(err)
	}
}

func limparJobs(t *testing.T, h *harness) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE mkt_jobs SET estado = 'feito'`); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE mkt_contas SET ultima_sync_em = now()`); err != nil {
		t.Fatal(err)
	}
}

// ---------- revisão da CV-01: avisos, trabalho vencido e configuração ----------

// A chave de dedupe vale por conta: o mesmo id de notificação em duas contas (de empresas diferentes) não se bloqueia.
func TestCanaisAvisoChaveDeDedupePorConta(t *testing.T) {
	h := setup(t)
	a := novoCenarioCanais(t, h, "Canais Dedupe A")
	b := h.outraEmpresaCanais(t, "Canais Dedupe B", a.mundo)
	a.conectar(t, "VA", "PJ")
	b.conectar(t, "VB", "PJ")
	if st := a.aviso(t, "VA", "pedidos", "P1", "mesmo-id"); st != 200 {
		t.Fatal(st)
	}
	if st := b.aviso(t, "VB", "pedidos", "P1", "mesmo-id"); st != 200 {
		t.Fatal(st)
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_avisos WHERE chave_dedupe = 'id:mesmo-id' AND tenant_id = $1`, a.tenant) != 1 ||
		contaSQL(t, h, `SELECT count(*) FROM mkt_avisos WHERE chave_dedupe = 'id:mesmo-id' AND tenant_id = $1`, b.tenant) != 1 {
		t.Fatal("o id de notificação de uma conta não pode bloquear o da outra")
	}
}

// Enxurrada de avisos: junta os pendentes do mesmo recurso, limita os pendentes por conta, limita por minuto (429) e o corpo
// não fica guardado depois do tratamento.
func TestCanaisReceptorContraEnxurrada(t *testing.T) {
	h := setup(t)
	a := novoCenarioCanais(t, h, "Canais Enxurrada")
	conta := a.conectar(t, "VA", "PJ")
	limparJobs(t, h)
	h.app.Canais.AjustarConfig(func(c *canaisConfig) { c.MaxAvisosFila = 3 })

	// sem id do canal (chave de contingência), o mesmo recurso repetido com corpos diferentes é um só aviso pendente
	for i := range 5 {
		corpo := []byte(fmt.Sprintf(`{"vendedor":"VA","topico":"pedidos","recurso":"P1","ruido":"%d"}`, i))
		if st := postAviso(t, h, corpo, http.Header{"X-Fake-Assinatura": {fake.Assinar(corpo)}}); st != 200 {
			t.Fatal(st)
		}
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_avisos WHERE conta_id = $1`, conta) != 1 {
		t.Fatal("corpos diferentes do mesmo recurso não podem furar o dedupe")
	}
	// recursos diferentes: só até o teto de pendentes da conta; o excesso é descartado (200)
	for i := range 10 {
		if st := a.aviso(t, "VA", "pedidos", fmt.Sprintf("Q%d", i), fmt.Sprintf("q-%d", i)); st != 200 {
			t.Fatal(st)
		}
	}
	if n := contaSQL(t, h, `SELECT count(*) FROM mkt_avisos WHERE conta_id = $1 AND estado = 'pendente'`, conta); n != 3 {
		t.Fatalf("o teto de pendentes por conta é 3; há %d", n)
	}
	// depois de tratados, o corpo some e a fila libera
	a.mundo.SemearPedidos(nil)
	rodadasCanais(t, h, 1)
	if contaSQL(t, h, `SELECT count(*) FROM mkt_avisos WHERE estado = 'feito' AND length(corpo) = 0`) != 3 {
		t.Fatal("avisos tratados deveriam ter o corpo esvaziado")
	}
	if st := a.aviso(t, "VA", "pedidos", "Z1", "z-1"); st != 200 || contaSQL(t, h, `SELECT count(*) FROM mkt_avisos WHERE estado = 'pendente'`) != 1 {
		t.Fatal("com a fila livre o aviso deveria entrar")
	}
	// limite por minuto da conta: acima dele, 429 (o canal repete depois)
	h.app.Canais.AjustarConfig(func(c *canaisConfig) { c.AvisosPorMin = 2; c.MaxAvisosFila = 100 })
	var codigos []int
	for i := range 4 {
		codigos = append(codigos, a.aviso(t, "VA", "pedidos", fmt.Sprintf("L%d", i), fmt.Sprintf("l-%d", i)))
	}
	if codigos[0] != 200 || codigos[1] != 200 || codigos[2] != 429 || codigos[3] != 429 {
		t.Fatalf("limite de 2 avisos por minuto: %v", codigos)
	}
}

// Sem id do canal (Tray), o aviso repetido do mesmo recurso no mesmo minuto só se junta ao pendente: se o anterior já foi
// tratado, a mudança nova (pago → enviado em segundos) entra como outro aviso em vez de se perder.
func TestCanaisAvisoSemIDDepoisDeTratadoNaoSePerde(t *testing.T) {
	h := setup(t)
	a := novoCenarioCanais(t, h, "Canais Aviso Sem ID")
	conta := a.conectar(t, "VA", "PJ")
	limparJobs(t, h)
	// relógio parado: os quatro avisos caem no mesmo minuto da chave sem id, senão a virada do minuto faria o teste passar sem
	// passar pelo caminho do aviso já tratado
	fixo := time.Now()
	h.app.Canais.DefinirRelogio(func() time.Time { return fixo })
	t.Cleanup(func() { h.app.Canais.DefinirRelogio(time.Now) })
	a.mundo.SemearPedidos(nil)
	corpo := []byte(`{"vendedor":"VA","topico":"pedidos","recurso":"P1"}`)
	cab := http.Header{"X-Fake-Assinatura": {fake.Assinar(corpo)}}
	for range 2 {
		if st := postAviso(t, h, corpo, cab); st != 200 {
			t.Fatal(st)
		}
	}
	if n := contaSQL(t, h, `SELECT count(*) FROM mkt_avisos WHERE conta_id = $1`, conta); n != 1 {
		t.Fatalf("repetição com o pendente na fila deveria se juntar a ele; há %d avisos", n)
	}
	rodadasCanais(t, h, 1)
	if st := postAviso(t, h, corpo, cab); st != 200 {
		t.Fatal(st)
	}
	if n := contaSQL(t, h, `SELECT count(*) FROM mkt_avisos WHERE conta_id = $1 AND estado = 'pendente'`, conta); n != 1 {
		t.Fatalf("o aviso que chega depois do anterior tratado (mesmo minuto) não pode se perder; pendentes: %d", n)
	}
	if st := postAviso(t, h, corpo, cab); st != 200 || contaSQL(t, h, `SELECT count(*) FROM mkt_avisos WHERE conta_id = $1`, conta) != 2 {
		t.Fatal("a nova repetição deveria se juntar ao pendente")
	}
}

// Aviso pendente de conta que não está conectada não acorda o trabalhador da empresa (nem fica girando).
func TestCanaisTrabalhoVencidoIgnoraContaNaoConectada(t *testing.T) {
	h := setup(t)
	a := novoCenarioCanais(t, h, "Canais Vencido")
	conta := a.conectar(t, "VA", "PJ")
	limparJobs(t, h)
	a.aviso(t, "VA", "pedidos", "P1", "n-1")
	vencidas := func() int {
		return contaSQL(t, h, `SELECT count(*) FROM app_mkt_trabalho_vencido(100) WHERE o_tenant = $1`, a.tenant)
	}
	if vencidas() != 1 {
		t.Fatal("aviso pendente de conta conectada deveria acordar a empresa")
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE mkt_contas SET situacao = 'reconectar' WHERE id = $1`, conta); err != nil {
		t.Fatal(err)
	}
	if vencidas() != 0 {
		t.Fatal("aviso de conta que precisa reconectar não pode manter a empresa em rodadas vazias")
	}
}

// config.sync_min inválido não derruba a busca de trabalho de outras empresas, e o banco recusa valores ruins.
func TestCanaisSyncMinInvalido(t *testing.T) {
	h := setup(t)
	a := novoCenarioCanais(t, h, "Canais SyncMin A")
	b := h.outraEmpresaCanais(t, "Canais SyncMin B", a.mundo)
	contaA := a.conectar(t, "VA", "PJ")
	b.conectar(t, "VB", "PJ")
	ctx := context.Background()
	if _, err := h.db.Sys.Exec(ctx, `UPDATE mkt_contas SET config = '{"sync_min": "abc"}' WHERE id = $1`, contaA); err == nil {
		t.Fatal("o banco deveria recusar sync_min que não é número")
	}
	if _, err := h.db.Sys.Exec(ctx, `UPDATE mkt_contas SET config = '{"sync_min": "0"}' WHERE id = $1`, contaA); err != nil {
		t.Fatal(err)
	}
	// defesa em profundidade: mesmo se um valor ruim existisse (constraint solta numa transação que desfazemos), as funções não quebram
	tx, err := h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	var nome string
	if err := tx.QueryRow(ctx, `SELECT conname FROM pg_constraint WHERE conrelid = 'mkt_contas'::regclass AND contype = 'c' AND pg_get_constraintdef(oid) LIKE '%sync_min%'`).Scan(&nome); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `ALTER TABLE mkt_contas DROP CONSTRAINT `+nome); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE mkt_contas SET config = '{"sync_min": "abc"}' WHERE id = $1`, contaA); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM app_mkt_trabalho_vencido(100)`).Scan(&n); err != nil {
		t.Fatalf("valor ruim derrubou a busca de trabalho: %v", err)
	}
}
