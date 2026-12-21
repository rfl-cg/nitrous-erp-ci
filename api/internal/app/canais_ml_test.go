package app_test

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/canais/ml"
	"nitrous/api/internal/canais/ml/mlfake"
	"nitrous/api/internal/platform/rede"
)

// CV-03: o conector do Mercado Livre ligado ao service dos canais, de ponta a ponta contra o servidor falso do Mercado Livre
// (os payloads são os de api/internal/canais/ml/mlfake/testdata).

type cenarioML struct {
	h      *harness
	c      *client
	tenant uuid.UUID
	loja   string
	mundo  *mlfake.Mundo
}

func novoCenarioML(t *testing.T, h *harness, nome string) *cenarioML {
	t.Helper()
	m := mlfake.NovoMundo()
	t.Cleanup(m.Fechar)
	cn, err := ml.Novo(ml.Config{ClientID: mlfake.ClientID, ClientSecret: mlfake.ClientSecret, APIURL: m.URL, AuthURL: m.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	h.app.Canais.Registrar(cn)
	h.app.Canais.AjustarConfig(func(c *canaisConfig) {
		c.Espera = func(int) time.Duration { return time.Millisecond }
		c.JanelaEstoque = 0
	})
	c, email := h.empresa(nome)
	var me map[string]any
	c.do("GET", "/v1/auth/me", nil).JSON(&me)
	return &cenarioML{h: h, c: c, tenant: tenantDe(t, h, email), loja: me["loja_atual"].(map[string]any)["id"].(string), mundo: m}
}

// retorno chama o retorno público do OAuth do Mercado Livre sem seguir o redirecionamento e devolve o Location.
func (x *cenarioML) retorno(t *testing.T, state, code string) string {
	t.Helper()
	return x.retornoDe(t, "ml", url.Values{"state": {state}, "code": {code}})
}

// retornoDe é o retorno público do OAuth de qualquer canal (consulta = os parâmetros que o canal devolve ao navegador).
func (x *cenarioML) retornoDe(t *testing.T, canal string, consulta url.Values) string {
	t.Helper()
	state := consulta.Get("state")
	cl := &http.Client{CheckRedirect: rede.SemRedirecionar}
	req, _ := http.NewRequest(http.MethodGet, x.h.srv.URL+"/v1/canais/retorno/"+canal+"?"+consulta.Encode(), nil)
	if n, ok := noncesCanais.Load(state); ok { // o navegador que iniciou a conexão leva o cookie do nonce
		req.AddCookie(&http.Cookie{Name: "nitrous_canais_nonce", Value: n.(string)})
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

// iniciar começa a conexão e devolve a URL de autorização do Mercado Livre e o state.
func (x *cenarioML) iniciar(t *testing.T) (*url.URL, string) {
	t.Helper()
	return x.iniciarCanal(t, "ml", "Loja ML")
}

// iniciarCanal começa a conexão de qualquer canal cujo state vai na URL de autorização (ML, Magalu).
func (x *cenarioML) iniciarCanal(t *testing.T, canal, apelido string) (*url.URL, string) {
	t.Helper()
	r := x.c.do("POST", "/v1/canais/contas/iniciar", map[string]any{"canal": canal, "loja_id": x.loja, "apelido": apelido})
	expect(t, r, 200)
	u, err := url.Parse(r.M()["url"].(string))
	if err != nil || u.Query().Get("state") == "" {
		t.Fatalf("url de autorização sem state: %s", r.Body)
	}
	for _, c := range (&http.Response{Header: r.Header}).Cookies() {
		if c.Name == "nitrous_canais_nonce" {
			noncesCanais.Store(u.Query().Get("state"), c.Value)
		}
	}
	return u, u.Query().Get("state")
}

func (x *cenarioML) conectar(t *testing.T, vendedor string) uuid.UUID {
	t.Helper()
	x.mundo.DefinirVendedor(vendedor, "PJ")
	_, state := x.iniciar(t)
	if loc := x.retorno(t, state, mlfake.CodigoValido); !strings.Contains(loc, "conexao=ok") {
		t.Fatalf("a conexão deveria dar certo: %s", loc)
	}
	var id uuid.UUID
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT id FROM mkt_contas WHERE tenant_id = $1 AND ext_conta_id = $2`, x.tenant, vendedor).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (x *cenarioML) aviso(t *testing.T, corpo []byte) int {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, x.h.srv.URL+"/v1/canais/avisos/ml", strings.NewReader(string(corpo)))
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, res.Body)
	return res.StatusCode
}

// OAuth do Mercado Livre: a URL leva o client_id e o state; o retorno confere o state (uso único, adulterado, lixo); só vendedor
// pessoa jurídica (CNPJ) entra.
func TestCanaisMLConectarPeloOAuthEPFRecusada(t *testing.T) {
	h := setup(t)
	x := novoCenarioML(t, h, "Canais ML Conectar")

	u, state := x.iniciar(t)
	if !strings.HasSuffix(u.Path, "/authorization") || u.Query().Get("client_id") != mlfake.ClientID || u.Query().Get("response_type") != "code" ||
		!strings.HasSuffix(u.Query().Get("redirect_uri"), "/v1/canais/retorno/ml") || strings.Contains(u.String(), mlfake.ClientSecret) {
		t.Fatalf("URL de autorização: %s", u)
	}
	// state adulterado e de lixo
	if loc := x.retorno(t, state[:len(state)-3]+"AAA", mlfake.CodigoValido); !strings.Contains(loc, "conexao=erro") {
		t.Fatalf("state adulterado: %s", loc)
	}
	if loc := x.retorno(t, "lixo", mlfake.CodigoValido); !strings.Contains(loc, "conexao=erro") {
		t.Fatalf("state de lixo: %s", loc)
	}
	// código recusado pelo Mercado Livre
	_, st2 := x.iniciar(t)
	if loc := x.retorno(t, st2, "TG-ruim"); !strings.Contains(loc, "conexao=erro") {
		t.Fatalf("código recusado: %s", loc)
	}
	// vendedor negou no Mercado Livre (volta com error=access_denied e sem code)
	_, st3 := x.iniciar(t)
	cl := &http.Client{CheckRedirect: rede.SemRedirecionar}
	res, err := cl.Get(h.srv.URL + "/v1/canais/retorno/ml?" + url.Values{"state": {st3}, "error": {"access_denied"}}.Encode())
	if err != nil || !strings.Contains(res.Header.Get("Location"), "conexao=erro") {
		t.Fatalf("autorização negada: %v %v", err, res)
	}
	res.Body.Close()

	// pessoa física e conta sem identificação: recusadas, com a explicação em português, e nada gravado
	for _, tipo := range []string{"PF", ""} {
		x.mundo.DefinirVendedor("2002", tipo)
		_, st := x.iniciar(t)
		loc := x.retorno(t, st, mlfake.CodigoValido)
		if !strings.Contains(loc, "conexao=erro") || !strings.Contains(loc, "jur%C3%ADdica") {
			t.Fatalf("tipo %q deveria ser recusado com o motivo: %s", tipo, loc)
		}
		if contaSQL(t, h, `SELECT count(*) FROM mkt_contas WHERE ext_conta_id = '2002'`) != 0 || contaSQL(t, h, `SELECT count(*) FROM mkt_credenciais WHERE tenant_id = $1`, x.tenant) != 0 {
			t.Fatal("conta PF não pode ficar gravada")
		}
	}

	// PJ: conecta, guarda o id do vendedor e os escopos, cifra os tokens e agenda a primeira busca
	conta := x.conectar(t, "1001")
	var contas []map[string]any
	x.c.do("GET", "/v1/canais/contas", nil).JSON(&contas)
	if len(contas) != 1 || contas[0]["canal"] != "ml" || contas[0]["situacao"] != "conectada" || contas[0]["ext_conta_id"] != "1001" || contas[0]["apelido"] != "Loja ML" {
		t.Fatalf("contas: %v", contas)
	}
	if contaSQL(t, h, `SELECT count(*) FROM canais_venda cv JOIN mkt_contas c ON c.canal_venda_id = cv.id WHERE c.id = $1 AND cv.nome = 'Mercado Livre'`, conta) != 1 {
		t.Fatal("a conta deveria ligar ao canal de venda «Mercado Livre» do cadastro")
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_contas WHERE id = $1 AND 'offline_access' = ANY(escopos)`, conta) != 1 {
		t.Fatal("os escopos do Mercado Livre deveriam ficar na conta")
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_credenciais WHERE conta_id = $1 AND encode(access_cifrado, 'escape') NOT LIKE '%APP_USR%'`, conta) != 1 {
		t.Fatal("o token de acesso não pode ficar legível no banco")
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_jobs WHERE conta_id = $1 AND tipo = 'sync' AND estado = 'pendente'`, conta) != 1 {
		t.Fatal("deveria haver uma sincronização inicial na fila")
	}
}

// Aviso do Mercado Livre -> caixa de entrada -> busca do pedido/anúncio no canal. O corpo do aviso nunca é confiado.
func TestCanaisMLAvisoViraBuscaDoRecurso(t *testing.T) {
	h := setup(t)
	x := novoCenarioML(t, h, "Canais ML Avisos")
	conta := x.conectar(t, "1001")
	limparJobs(t, h) // sem a 1ª sincronização
	x.mundo.SemearPedidos([]conector.PedidoCanal{{ExtID: "2000001", ExtPackID: "2000009", Status: "pago", CriadoEm: time.Now().Add(-time.Hour), Total: decimal.RequireFromString("30"), Comprador: "COMPRADOR.TESTE",
		Itens: []conector.ItemPedido{{AnuncioExtID: "MLB1", SKU: "SKU-1", Qtd: 1, Preco: decimal.RequireFromString("30")}}}})
	x.mundo.SemearAnuncios([]conector.Anuncio{{ExtID: "MLB1", Titulo: "Camiseta", SKU: "SKU-1", Estado: "ativo", Preco: decimal.RequireFromString("30"), Qtd: 5,
		Variacoes: []conector.Variacao{{ExtID: "175000000001", SKU: "SKU-1-P", Qtd: 5}}}})

	// notificações repetidas do mesmo pedido (mesmo _id) e outra do mesmo pedido (outro _id)
	corpo, _ := x.mundo.Aviso("1001", "pedidos", "2000001", "n-1")
	for range 3 {
		if st := x.aviso(t, corpo); st != 200 {
			t.Fatalf("aviso: %d", st)
		}
	}
	corpo2, _ := x.mundo.Aviso("1001", "pedidos", "2000001", "n-2")
	x.aviso(t, corpo2)
	corpoItem, _ := x.mundo.Aviso("1001", "anuncios", "MLB1", "n-3")
	x.aviso(t, corpoItem)
	if contaSQL(t, h, `SELECT count(*) FROM mkt_avisos WHERE conta_id = $1`, conta) != 2 {
		t.Fatal("o aviso repetido (mesmo _id) não pode duplicar e os pendentes do mesmo pedido viram um (n-1 e n-2); o do anúncio entra")
	}
	// tópico que não tratamos: 200 e nada gravado; application_id de outro aplicativo e lixo: 401; vendedor desconhecido: 200 sem gravar
	ship, _ := x.mundo.Aviso("1001", "shipments", "4000001", "n-4")
	if st := x.aviso(t, ship); st != 200 {
		t.Fatalf("shipments: %d", st)
	}
	falso, _ := x.mundo.AvisoAdulterado()
	if st := x.aviso(t, falso); st != 401 {
		t.Fatalf("application_id de outro aplicativo deveria dar 401: %d", st)
	}
	if st := x.aviso(t, []byte("lixo")); st != 401 {
		t.Fatalf("lixo deveria dar 401: %d", st)
	}
	desconhecido, _ := x.mundo.Aviso("9999", "pedidos", "2000001", "n-5")
	if st := x.aviso(t, desconhecido); st != 200 || contaSQL(t, h, `SELECT count(*) FROM mkt_avisos WHERE ext_conta_id = '9999'`) != 0 {
		t.Fatal("vendedor desconhecido: 200 e nada gravado")
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_avisos WHERE conta_id = $1`, conta) != 2 {
		t.Fatal("nada mais deveria ter sido gravado")
	}
	if x.mundo.Chamadas("order") != 0 {
		t.Fatal("o receptor não pode falar com o Mercado Livre")
	}

	rodadasCanais(t, h, 3)
	if got := x.mundo.Chamadas("order"); got != 1 {
		t.Fatalf("vários avisos do mesmo pedido deveriam virar UMA busca em /orders/{id}; foram %d", got)
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_log WHERE conta_id = $1 AND tipo = 'pedido' AND mensagem LIKE 'Pedido 2000001 recebido%(status: pago)%'`, conta) != 1 {
		t.Fatal("o pedido buscado deveria chegar a AoPedido (na CV-01, a atividade) com o status traduzido")
	}
	// o anúncio avisado foi buscado pelo multiget e entrou no espelho, com o SKU e a variação
	if contaSQL(t, h, `SELECT count(*) FROM mkt_anuncios WHERE conta_id = $1 AND ext_id = 'MLB1' AND sku = 'SKU-1' AND estado_canal = 'ativo'`, conta) != 1 ||
		contaSQL(t, h, `SELECT count(*) FROM mkt_variacoes v JOIN mkt_anuncios a ON a.id = v.anuncio_id WHERE a.conta_id = $1 AND v.ext_variacao_id = '175000000001' AND v.sku = 'SKU-1-P'`, conta) != 1 {
		t.Fatal("o anúncio e a variação deveriam entrar no espelho")
	}
	// pedido que sumiu no canal: o job falha pela regra, sem repetir
	fantasma, _ := x.mundo.Aviso("1001", "pedidos", "777", "n-6")
	x.aviso(t, fantasma)
	rodadasCanais(t, h, 3)
	if contaSQL(t, h, `SELECT count(*) FROM mkt_jobs WHERE conta_id = $1 AND alvo = '777' AND estado = 'falhou' AND tentativas = 1`, conta) != 1 {
		t.Fatal("pedido inexistente deveria falhar na hora, sem repetir")
	}
}

// A consulta de reserva usa a lista de pedidos e a de anúncios do Mercado Livre (scan + multiget) e renova o token que está vencendo.
func TestCanaisMLSincronizarEConsultaDeReserva(t *testing.T) {
	h := setup(t)
	x := novoCenarioML(t, h, "Canais ML Sync")
	conta := x.conectar(t, "1001")
	limparJobs(t, h)
	var peds []conector.PedidoCanal
	for _, id := range []string{"301", "302", "303"} {
		peds = append(peds, conector.PedidoCanal{ExtID: id, Status: "pago", CriadoEm: time.Now().Add(-time.Hour), Total: decimal.RequireFromString("10"), Comprador: "C" + id})
	}
	x.mundo.SemearPedidos(peds)
	var as []conector.Anuncio
	for _, id := range []string{"MLB11", "MLB12", "MLB13"} {
		as = append(as, conector.Anuncio{ExtID: id, Titulo: id, SKU: "S-" + id, Estado: "pausado", Preco: decimal.RequireFromString("9.90"), Qtd: 2})
	}
	x.mundo.SemearAnuncios(as)
	// o token está para vencer: a primeira chamada renova (refresh de uso único) antes de falar com o canal
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE mkt_credenciais SET expira_em = now() + interval '1 minute' WHERE conta_id = $1`, conta); err != nil {
		t.Fatal(err)
	}
	expect(t, x.c.do("POST", "/v1/canais/contas/"+conta.String()+"/sincronizar", nil), 202)
	rodadasCanais(t, h, 3)
	if x.mundo.Renovacoes() != 1 {
		t.Fatalf("deveria renovar o token uma vez: %d", x.mundo.Renovacoes())
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_log WHERE conta_id = $1 AND tipo = 'pedido'`, conta) != 3 {
		t.Fatal("os 3 pedidos deveriam chegar a AoPedido")
	}
	if contaSQL(t, h, `SELECT count(*) FROM mkt_anuncios WHERE conta_id = $1 AND estado_canal = 'pausado' AND sku LIKE 'S-MLB1%'`, conta) != 3 {
		t.Fatal("os 3 anúncios deveriam entrar no espelho (lista scan + multiget)")
	}
	if !strings.Contains(x.mundo.UltimaConsulta("orders-search"), "seller=1001") {
		t.Fatalf("a busca de pedidos é do vendedor da conta: %s", x.mundo.UltimaConsulta("orders-search"))
	}
}
