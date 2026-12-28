package app_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/canais/tray"
	"nitrous/api/internal/canais/tray/trayfake"
)

// CON-04c: o conector da Tray ligado ao service dos canais, de ponta a ponta contra a Tray falsa (instalação por OAuth com o endereço da loja
// informado, retorno sem assinatura conferido contra a loja, notificações sem assinatura com a chave na URL, pedidos, estoque e preço).
// Nenhuma chamada real.

const lojaTray = "loja-teste.commercesuite.com.br"

type cenarioTray struct {
	*cenarioPedidos
	tr *trayfake.Mundo
}

func novoCenarioTray(t *testing.T, nome string) *cenarioTray {
	t.Helper()
	x := novoCenarioPedidos(t, nome, comFalsa(&sefazFalsa{}))
	m := trayfake.NovoMundo()
	t.Cleanup(m.Fechar)
	cn, err := tray.Novo(tray.Config{ConsumerKey: trayfake.ConsumerKey, ConsumerSecret: trayfake.ConsumerSecret, AvisosSegredo: trayfake.AvisosSegredo, BaseURL: m.URL, SiteURL: m.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	x.h.app.Canais.Registrar(cn)
	return &cenarioTray{cenarioPedidos: x, tr: m}
}

// iniciarTray começa a conexão informando o endereço da loja e devolve a URL de autorização e o state (que a Tray recebe DENTRO do callback).
func iniciarTray(t *testing.T, c *client, loja, dominio string) (*url.URL, string) {
	t.Helper()
	r := c.do("POST", "/v1/canais/contas/iniciar", map[string]any{"canal": "tray", "loja_id": loja, "apelido": "Loja Tray", "dominio": dominio})
	expect(t, r, 200)
	u, err := url.Parse(r.M()["url"].(string))
	if err != nil {
		t.Fatal(err)
	}
	cb, err := url.Parse(u.Query().Get("callback"))
	if err != nil || cb.Query().Get("state") == "" {
		t.Fatalf("o callback da autorização precisa levar o state: %s", r.Body)
	}
	state := cb.Query().Get("state")
	for _, ck := range (&http.Response{Header: r.Header}).Cookies() {
		if ck.Name == "nitrous_canais_nonce" {
			noncesCanais.Store(state, ck.Value)
		}
	}
	return u, state
}

// retornoTray chama o retorno público como o navegador do lojista depois da Tray: state (do callback), code, api_address e store, sem assinatura.
func retornoTray(t *testing.T, h *harness, state, code, apiAddress, store string) string {
	t.Helper()
	q := url.Values{"code": {code}}
	if apiAddress != "" {
		q.Set("api_address", apiAddress)
	}
	if store != "" {
		q.Set("store", store)
	}
	return retornoCanal(t, h, "tray", state, q)
}

func (x *cenarioTray) conectarTray(t *testing.T, dominio string) uuid.UUID {
	t.Helper()
	_, state := iniciarTray(t, x.c, x.loja, dominio)
	if loc := retornoTray(t, x.h, state, trayfake.CodigoValido, "https://"+dominio+"/web_api", trayfake.IDPadrao); !strings.Contains(loc, "conexao=ok") {
		t.Fatalf("a conexão deveria dar certo: %s", loc)
	}
	var id uuid.UUID
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT id FROM mkt_contas WHERE tenant_id = $1 AND canal = 'tray' AND ext_conta_id = $2`, x.tenant, trayfake.IDPadrao).Scan(&id); err != nil {
		t.Fatal(err)
	}
	limparJobs(t, x.h)
	return id
}

// avisoTray entrega uma notificação como a Tray: formulário, sem assinatura, com a chave na URL cadastrada.
func avisoTray(t *testing.T, h *harness, loja, escopo, acao, id string) int {
	t.Helper()
	consulta := trayfake.Consulta(loja)
	corpo, _ := trayfake.Aviso(loja, escopo, acao, id, consulta)
	return postAvisoCanalEm(t, h, "tray", consulta, "application/x-www-form-urlencoded", corpo, nil)
}

// OAuth: o endereço da loja é obrigatório e válido (nome de domínio público) e vai ao state; o state vai dentro do callback; retorno com
// api_address de outro servidor, store diferente, código recusado, negado ou sem state não conecta; a conexão guarda os tokens cifrados e a
// renovação gira o refresh token; acesso revogado pede reconexão e desconectar apaga a credencial.
func TestCanaisTrayConectarPeloOAuth(t *testing.T) {
	x := novoCenarioTray(t, "Canais Tray Conectar")
	for _, dom := range []string{"", "evil", "127.0.0.1", "localhost", "loja.com.br:8443", "usuario@loja.com.br", "10.0.0.1", "api.internal",
		"www.minhaloja.com.br", "evil.com", "loja.tray.com.br", "loja.commercesuite.com.br.evil.com"} { // domínio fora da Tray: o consumer_secret nunca vai até lá
		expect(t, x.c.do("POST", "/v1/canais/contas/iniciar", map[string]any{"canal": "tray", "loja_id": x.loja, "dominio": dom}), 422)
	}
	u, state := iniciarTray(t, x.c, x.loja, "https://"+strings.ToUpper(lojaTray)+"/")
	cb, _ := url.Parse(u.Query().Get("callback"))
	if u.Path != "/"+lojaTray+"/auth.php" || u.Query().Get("consumer_key") != trayfake.ConsumerKey || u.Query().Get("response_type") != "code" || strings.Contains(u.String(), trayfake.ConsumerSecret) ||
		cb.Path != "/v1/canais/retorno/tray" {
		t.Fatalf("URL de autorização: %s", u)
	}
	loc := func(st string, f func(string) string) string { return f(st) }
	cenarios := map[string]func(st string) string{
		"código recusado": func(st string) string {
			return retornoTray(t, x.h, st, "ruim", "https://"+lojaTray+"/web_api", trayfake.IDPadrao)
		},
		"api_address de outro servidor": func(st string) string {
			return retornoTray(t, x.h, st, trayfake.CodigoValido, "https://invasora.com.br/web_api", trayfake.IDPadrao)
		},
		"api_address de outra loja da Tray": func(st string) string {
			return retornoTray(t, x.h, st, trayfake.CodigoValido, "https://outra.commercesuite.com.br/web_api", trayfake.IDPadrao)
		},
		"api_address em http": func(st string) string {
			return retornoTray(t, x.h, st, trayfake.CodigoValido, "http://"+lojaTray+"/web_api", trayfake.IDPadrao)
		},
		"api_address para IP interno": func(st string) string {
			return retornoTray(t, x.h, st, trayfake.CodigoValido, "https://169.254.169.254/web_api", trayfake.IDPadrao)
		},
		"store diferente do token": func(st string) string {
			return retornoTray(t, x.h, st, trayfake.CodigoValido, "https://"+lojaTray+"/web_api", "999")
		},
		"sem code": func(st string) string {
			return retornoCanal(t, x.h, "tray", st, url.Values{"api_address": {"https://" + lojaTray + "/web_api"}})
		},
		"negada": func(st string) string {
			return retornoCanal(t, x.h, "tray", st, url.Values{"error": {"access_denied"}})
		},
	}
	for nome, f := range cenarios {
		_, st := iniciarTray(t, x.c, x.loja, lojaTray)
		if l := loc(st, f); !strings.Contains(l, "conexao=erro") {
			t.Fatalf("%s deveria ser recusado: %s", nome, l)
		}
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_contas WHERE tenant_id = $1`, x.tenant) != 0 {
		t.Fatal("nenhuma tentativa recusada pode criar conta")
	}
	// o state adulterado nunca vale; o state de uso único não serve duas vezes; o nonce do navegador é exigido
	if l := retornoTray(t, x.h, state[:len(state)-3]+"AAA", trayfake.CodigoValido, "", ""); !strings.Contains(l, "conexao=erro") {
		t.Fatalf("state adulterado: %s", l)
	}
	noncesCanais.Delete(state)
	if l := retornoTray(t, x.h, state, trayfake.CodigoValido, "", ""); !strings.Contains(l, "conexao=erro") {
		t.Fatalf("sem o cookie do nonce o retorno não vale: %s", l)
	}
	_, estadoOutroNavegador := iniciarTray(t, x.c, x.loja, lojaTray)
	conta := x.conectarTray(t, lojaTray)
	if l := retornoTray(t, x.h, estadoOutroNavegador, trayfake.CodigoValido, "", ""); !strings.Contains(l, "conexao=ok") {
		t.Fatalf("reconectar a mesma loja com um state novo é válido: %s", l)
	}
	if l := retornoTray(t, x.h, estadoOutroNavegador, trayfake.CodigoValido, "", ""); !strings.Contains(l, "conexao=erro") {
		t.Fatalf("state já usado: %s", l)
	}
	var contas []map[string]any
	x.c.do("GET", "/v1/canais/contas", nil).JSON(&contas)
	if len(contas) != 1 || contas[0]["canal"] != "tray" || contas[0]["situacao"] != "conectada" || contas[0]["ext_conta_id"] != trayfake.IDPadrao || contas[0]["apelido"] != "Loja Tray" {
		t.Fatalf("contas: %v", contas)
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM canais_venda cv JOIN mkt_contas c ON c.canal_venda_id = cv.id WHERE c.id = $1 AND cv.nome = 'Tray'`, conta) != 1 {
		t.Fatal("a conta liga ao canal de venda «Tray»")
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_credenciais WHERE conta_id = $1 AND encode(access_cifrado, 'escape') NOT LIKE '%tray-acesso-%' AND encode(refresh_cifrado, 'escape') NOT LIKE '%tray-refresh-%' AND encode(refresh_cifrado, 'escape') NOT LIKE '%commercesuite%'`, conta) != 1 {
		t.Fatal("os tokens e o servidor da API não podem ficar legíveis no banco")
	}
	var disp []map[string]any
	x.c.do("GET", "/v1/canais/disponiveis", nil).JSON(&disp)
	achou := false
	for _, d := range disp {
		achou = achou || d["canal"] == "tray"
	}
	if !achou {
		t.Fatalf("a Tray deveria estar entre os canais disponíveis: %v", disp)
	}
	// o token vence: com o relógio adiante o service renova (o refresh token gira) e a conta segue conectada
	versao := contaSQL(t, x.h, `SELECT versao FROM mkt_credenciais WHERE conta_id = $1`, conta)
	x.h.app.Canais.DefinirRelogio(func() time.Time { return time.Now().Add(4 * time.Hour) })
	expect(t, x.c.do("POST", "/v1/canais/contas/"+conta.String()+"/sincronizar", nil), 202)
	vencerJobs(t, x.h, conta)
	rodadasCanais(t, x.h, 4)
	x.h.app.Canais.DefinirRelogio(time.Now)
	if contaSQL(t, x.h, `SELECT versao FROM mkt_credenciais WHERE conta_id = $1`, conta) <= versao || textoSQL(t, x.h, `SELECT situacao FROM mkt_contas WHERE id = $1`, conta) != "conectada" {
		t.Fatal("o token vencido deveria ser renovado e a conta continuar conectada")
	}
	// a Tray recusa a renovação (aplicativo desinstalado ou autorização vencida): reconectar
	x.tr.RevogarTokens()
	x.h.app.Canais.DefinirRelogio(func() time.Time { return time.Now().Add(8 * time.Hour) })
	expect(t, x.c.do("POST", "/v1/canais/contas/"+conta.String()+"/sincronizar", nil), 202)
	vencerJobs(t, x.h, conta)
	rodadasCanais(t, x.h, 4)
	x.h.app.Canais.DefinirRelogio(time.Now)
	if textoSQL(t, x.h, `SELECT situacao FROM mkt_contas WHERE id = $1`, conta) != "reconectar" {
		t.Fatal("a renovação recusada deveria pedir reconexão")
	}
	expect(t, x.c.do("POST", "/v1/canais/contas/"+conta.String()+"/desconectar", nil), 204)
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_credenciais WHERE conta_id = $1`, conta) != 0 || textoSQL(t, x.h, `SELECT situacao FROM mkt_contas WHERE id = $1`, conta) != "desconectada" {
		t.Fatal("desconectar apaga as credenciais")
	}
}

// Notificação sem assinatura: só vale com a chave da URL (o cabeçalho de consulta que o remetente forja é sobrescrito); o corpo nunca é
// confiado (o pedido é buscado de novo na Tray, que diz o status). Repetição não duplica e a corrida entre notificação e consulta
// periódica importa o pedido uma vez só; o cancelamento estorna estoque e financeiro.
func TestCanaisTrayNotificacaoEImportacaoIdempotente(t *testing.T) {
	x := novoCenarioTray(t, "Canais Tray Aviso")
	conta := x.conectarTray(t, lojaTray)
	cam := prodCanal(t, x.cc, x.b, "Camiseta", "CAM-01", "10", "10", "60", map[string]any{"ncm": "10063021", "origem": 0})
	x.tr.AdicionarAnuncio(anuncioFake("5001", "CAM-01", "60", 99))
	expect(t, x.c.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": conta}), 202)
	rodadasCanais(t, x.h, 3)
	x.empurrar(t)
	if an, _ := x.tr.Anuncio("5001"); an.Qtd != 10 {
		t.Fatalf("o saldo 10 vai à Tray: %d", an.Qtd)
	}
	x.tr.AdicionarPedido(pedidoLojaPropria("1001", "pago", "5001", "CAM-01", 2, "60", "15", cpfComprador))
	for range 3 {
		if st := avisoTray(t, x.h, trayfake.IDPadrao, "order", "update", "1001"); st != 200 {
			t.Fatalf("notificação válida: %d", st)
		}
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_avisos WHERE conta_id = $1`, conta) != 1 {
		t.Fatal("a mesma notificação repetida não pode duplicar")
	}
	boa := trayfake.Consulta(trayfake.IDPadrao)
	corpo, cab := trayfake.Aviso(trayfake.IDPadrao, "order", "update", "1001", boa)
	forjado := http.Header{conector.CabecalhoConsulta: {boa}}
	chaveDeOutra := trayfake.Consulta("999999") // chave válida, mas de OUTRA conta
	trocada := "conta=" + trayfake.IDPadrao + "&chave=" + url.QueryEscape(strings.SplitN(chaveDeOutra, "chave=", 2)[1])
	for nome, req := range map[string]struct {
		consulta string
		tipo     string
		corpo    []byte
		cab      http.Header
	}{
		"sem chave":                       {"", "application/x-www-form-urlencoded", corpo, nil},
		"chave errada":                    {"conta=" + trayfake.IDPadrao + "&chave=errada-errada-errada", "application/x-www-form-urlencoded", corpo, nil},
		"chave vazia":                     {"conta=" + trayfake.IDPadrao + "&chave=", "application/x-www-form-urlencoded", corpo, nil},
		"chave de outra conta":            {trocada, "application/x-www-form-urlencoded", corpo, nil},
		"o segredo-base como chave":       {"conta=" + trayfake.IDPadrao + "&chave=" + trayfake.AvisosSegredo, "application/x-www-form-urlencoded", corpo, nil},
		"cabeçalho de consulta forjado":   {"", "application/x-www-form-urlencoded", corpo, forjado},
		"forjado com chave errada na URL": {"conta=" + trayfake.IDPadrao + "&chave=errada-errada-errada", "application/x-www-form-urlencoded", corpo, forjado},
		"lixo com a chave certa":          {boa, "application/x-www-form-urlencoded", []byte("lixo"), cab},
		"sem scope_name":                  {boa, "application/x-www-form-urlencoded", []byte("seller_id=1&scope_id=1"), cab},
	} {
		if st := postAvisoCanalEm(t, x.h, "tray", req.consulta, req.tipo, req.corpo, req.cab); st != 401 {
			t.Fatalf("%s deveria dar 401: %d", nome, st)
		}
	}
	if st := avisoTray(t, x.h, "999999", "order", "update", "1001"); st != 200 || contaSQL(t, x.h, `SELECT count(*) FROM mkt_avisos WHERE ext_conta_id = '999999'`) != 0 {
		t.Fatal("loja desconhecida: 200 e nada gravado")
	}
	for _, par := range [][2]string{{"product", "update"}, {"customer", "insert"}, {"order", "delete"}} { // aceitos e ignorados
		if st := avisoTray(t, x.h, trayfake.IDPadrao, par[0], par[1], "1001"); st != 200 {
			t.Fatalf("%v: %d", par, st)
		}
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_avisos WHERE conta_id = $1`, conta) != 1 {
		t.Fatal("outros escopos e a exclusão não geram aviso")
	}
	// o mesmo corpo em JSON também vale (a Tray manda formulário, mas o receptor aceita os dois)
	if st := postAvisoCanalEm(t, x.h, "tray", boa, "application/json", []byte(`{"seller_id":"`+trayfake.IDPadrao+`","scope_id":"1001","scope_name":"order","act":"update"}`), nil); st != 200 {
		t.Fatalf("JSON: %d", st)
	}
	if x.tr.Chamadas("pedido") != 0 {
		t.Fatal("o receptor não pode falar com a Tray")
	}
	expect(t, x.c.do("POST", "/v1/canais/pedidos/importar", map[string]any{"conta_id": conta}), 202)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			avisoTray(t, x.h, trayfake.IDPadrao, "order", "update", "1001")
		}()
		go func() { defer wg.Done(); _, _ = x.h.app.Canais.Rodada(context.Background()) }()
	}
	wg.Wait()
	x.importarPedidos(t, conta)
	p := x.pedido(t, "1001")
	if p["pedido_id"] == nil || p["situacao"] != "Concretizada" || p["status_canal"] != "pago" || p["bruto"] != "120.00" || p["frete_comprador"] != "15.00" {
		t.Fatalf("pedido pago vira venda concretizada com os valores do canal: %v", p)
	}
	venda := p["pedido_id"].(string)
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_pedidos WHERE conta_id = $1`, conta) != 1 || contaSQL(t, x.h, `SELECT count(*) FROM pedidos WHERE canal_origem = 'canal'`) != 1 ||
		x.saldo(t, cam) != "8.000" || x.receber(t, venda) != 1 {
		t.Fatalf("pedido repetido não pode duplicar: saldo %s", x.saldo(t, cam))
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM pedidos p JOIN pessoas c ON c.id = p.cliente_id WHERE p.id = $1 AND c.documento = $2`, venda, cpfComprador) != 1 {
		t.Fatal("o cliente deveria ser criado com o CPF do comprador")
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM pedidos p JOIN formas_pagamento f ON f.tenant_id = p.tenant_id WHERE p.id = $1 AND f.nome = 'Marketplace — Tray'`, venda) < 1 {
		t.Fatal("a forma de pagamento é «Marketplace — Tray»")
	}
	for _, st := range []string{"pronto_envio", "enviado"} {
		x.tr.MudarStatus("1001", st)
		x.importarPedidos(t, conta)
		if x.pedido(t, "1001")["status_canal"] != st || x.situacaoDaVenda(t, venda) != "Concretizada" || x.saldo(t, cam) != "8.000" {
			t.Fatalf("status %s: situação %s, saldo %s", st, x.situacaoDaVenda(t, venda), x.saldo(t, cam))
		}
	}
	x.tr.MudarStatus("1001", "cancelado")
	x.importarPedidos(t, conta)
	if x.situacaoDaVenda(t, venda) != "Cancelada" || x.saldo(t, cam) != "10.000" || x.receber(t, venda) != 0 {
		t.Fatalf("o cancelamento estorna: %s, saldo %s", x.situacaoDaVenda(t, venda), x.saldo(t, cam))
	}
	x.empurrar(t)
	if an, _ := x.tr.Anuncio("5001"); an.Qtd != 10 {
		t.Fatalf("o saldo devolvido volta à Tray: %d", an.Qtd)
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM fiscal_intermediadores WHERE tenant_id = $1 AND canal = 'tray'`, x.tenant) != 0 {
		t.Fatal("a Tray não tem intermediador na NF-e")
	}
}

// Estoque e preço: o saldo do Nitrous vai ao produto simples e à variação certa, com a reserva de segurança; o preço respeita ajuste e
// arredondamento. A NF-e sai em lote sem tentar enviar a nota ao canal (a loja própria não a recebe).
func TestCanaisTrayEstoquePrecoENFeEmLote(t *testing.T) {
	x := novoCenarioTray(t, "Canais Tray Estoque")
	conta := x.conectarTray(t, lojaTray)
	prodCanal(t, x.cc, x.b, "Camiseta P", "CAM-P", "10", "10", "100", map[string]any{"ncm": "10063021", "origem": 0})
	prodCanal(t, x.cc, x.b, "Camiseta M", "CAM-M", "6", "10", "100", map[string]any{"ncm": "10063021", "origem": 0})
	prodCanal(t, x.cc, x.b, "Caneca", "CAN-01", "4", "10", "30", map[string]any{"ncm": "10063021", "origem": 0})
	x.tr.AdicionarAnuncio(conector.Anuncio{ExtID: "5002", Titulo: "Camiseta", Estado: "ativo", Preco: decimal.RequireFromString("100"),
		Variacoes: []conector.Variacao{{ExtID: "50021", SKU: "CAM-P", Qtd: 99}, {ExtID: "50022", SKU: "CAM-M", Qtd: 99}}})
	x.tr.AdicionarAnuncio(anuncioFake("5003", "CAN-01", "30", 99))
	expect(t, x.c.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": conta}), 202)
	rodadasCanais(t, x.h, 3)
	x.empurrar(t)
	a, _ := x.tr.Anuncio("5002")
	c, _ := x.tr.Anuncio("5003")
	if a.Variacoes[0].Qtd != 10 || a.Variacoes[1].Qtd != 6 || c.Qtd != 4 {
		t.Fatalf("cada variação e o produto simples recebem o saldo do seu produto: %+v / %d", a.Variacoes, c.Qtd)
	}
	expect(t, x.c.do("PUT", "/v1/canais/contas/"+conta.String()+"/config", map[string]any{
		"preco":   map[string]any{"ajuste_pct": "8", "arredondar_90": true, "margem_minima_pct": "0", "enviar_automatico": false},
		"estoque": map[string]any{"regra": "compartilhado", "reserva_seguranca": 2, "pausar_a_zero": false}}), 200)
	for _, ext := range []string{"5002", "5003"} {
		id := x.cc.anuncio(t, ext)["id"].(string)
		expect(t, x.c.do("PUT", "/v1/canais/anuncios/"+id+"/regras", map[string]any{"envia_estoque": true, "envia_preco": true}), 200)
		expect(t, x.c.do("POST", "/v1/canais/anuncios/"+id+"/reenviar", map[string]any{"estoque": true, "preco": true}), 202)
	}
	rodadasCanais(t, x.h, 4)
	a, _ = x.tr.Anuncio("5002")
	c, _ = x.tr.Anuncio("5003")
	if a.Variacoes[0].Qtd != 8 || a.Variacoes[1].Qtd != 4 || !a.Preco.Equal(decimal.RequireFromString("108.90")) || c.Qtd != 2 || !c.Preco.Equal(decimal.RequireFromString("32.90")) {
		t.Fatalf("reserva de 2 e preço com ajuste: %+v preço %s / simples %d a %s", a.Variacoes, a.Preco, c.Qtd, c.Preco)
	}
	// o produto com variações: o pedido da Tray traz o variant_id da variação vendida (CAM-P é a 50021)
	vendido := pedidoLojaPropria("1101", "pago", "5002", "CAM-P", 1, "100", "0", cnpjComprador)
	vendido.Itens[0].VariacaoExtID = "50021"
	x.tr.AdicionarPedido(vendido)
	x.importarPedidos(t, conta)
	p := x.pedido(t, "1101")
	if p["pedido_id"] == nil {
		t.Fatalf("o pedido pago deveria virar venda: %v", p)
	}
	r := x.c.do("POST", "/v1/canais/pedidos/nfe", map[string]any{"pedido_ids": []string{p["id"].(string)}})
	expect(t, r, 202)
	if r.M()["enviando_ao_canal"].(float64) != 0 {
		t.Fatalf("faturar em lote não envia a nota à Tray: %s", r.Body)
	}
	if lote := esperarLoteNotas(t, x.c, r.M()["lote_id"].(string)); contagem(lote, "autorizadas") != 1 {
		t.Fatalf("a nota deveria ser autorizada: %v", lote)
	}
	status, xml := notaDoPedido(t, x.cenarioPedidos, p["pedido_id"].(string))
	if status != "autorizada" || !strings.Contains(xml, "<indPres>2</indPres>") || strings.Contains(xml, "infIntermed") {
		t.Fatalf("a nota da loja própria leva indPres 2 e nenhum intermediador: %.1500s", xml)
	}
	rodadasCanais(t, x.h, 3)
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_jobs WHERE tipo = 'nfe_canal'`) != 0 {
		t.Fatal("nenhum envio de nota ao canal deveria ser enfileirado")
	}
	expect(t, x.c.do("POST", "/v1/canais/pedidos/"+p["id"].(string)+"/enviar-nfe", nil), 409)
}

// Isolamento: a notificação de uma loja só chega à empresa dona dela; outra empresa não conecta a mesma loja nem enxerga a conta.
func TestCanaisTrayIsolamentoEntreEmpresas(t *testing.T) {
	a := novoCenarioTray(t, "Canais Tray Iso A")
	contaA := a.conectarTray(t, lojaTray)
	cB, emailB := a.h.empresa("Canais Tray Iso B")
	var me map[string]any
	cB.do("GET", "/v1/auth/me", nil).JSON(&me)
	lojaB := me["loja_atual"].(map[string]any)["id"].(string)
	a.tr.AdicionarPedido(pedidoLojaPropria("1201", "pago", "5001", "CAM-01", 1, "60", "0", cpfComprador))
	if avisoTray(t, a.h, trayfake.IDPadrao, "order", "insert", "1201") != 200 {
		t.Fatal("notificação válida")
	}
	if contaSQL(t, a.h, `SELECT count(*) FROM mkt_avisos WHERE conta_id = $1`, contaA) != 1 || contaSQL(t, a.h, `SELECT count(*) FROM mkt_avisos WHERE tenant_id = $1`, tenantDe(t, a.h, emailB)) != 0 {
		t.Fatal("o aviso só chega à empresa dona da loja")
	}
	_, state := iniciarTray(t, cB, lojaB, lojaTray)
	if l := retornoTray(t, a.h, state, trayfake.CodigoValido, "https://"+lojaTray+"/web_api", trayfake.IDPadrao); !strings.Contains(l, "conexao=erro") || strings.Contains(l, "Iso+A") {
		t.Fatalf("a mesma loja não conecta em duas empresas: %s", l)
	}
	var contas []map[string]any
	cB.do("GET", "/v1/canais/contas", nil).JSON(&contas)
	if len(contas) != 0 {
		t.Fatalf("a outra empresa viu conta alheia: %v", contas)
	}
	expect(t, cB.do("GET", "/v1/canais/contas/"+contaA.String(), nil), 404)
	expect(t, cB.do("POST", "/v1/canais/contas/"+contaA.String()+"/desconectar", nil), 404)
}
