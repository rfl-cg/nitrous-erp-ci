package app_test

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/canais/conector"
	"nitrous/api/internal/canais/magalu"
	"nitrous/api/internal/canais/magalu/magalufake"
)

// CON-05: o conector do Magalu ligado ao service dos canais, de ponta a ponta contra o Magalu falso (OAuth com state, renovação,
// webhook v1 assinado, importação idempotente de pedidos, cancelamento, estoque/preço e NF-e). Reaproveita o cenário de pedidos
// do Mercado Livre e do Shopee: o motor dos canais é o mesmo.

type cenarioMagalu struct {
	*cenarioPedidos
	mg *magalufake.Mundo
}

func novoCenarioMagalu(t *testing.T, nome string) *cenarioMagalu {
	t.Helper()
	x := novoCenarioPedidos(t, nome, comFalsa(&sefazFalsa{}))
	m := magalufake.NovoMundo()
	t.Cleanup(m.Fechar)
	cn, err := magalu.Novo(magalu.Config{ClientID: magalufake.ClientID, ClientSecret: magalufake.ClientSecret, WebhookSecret: magalufake.SegredoWebhook, APIURL: m.URL, AuthURL: m.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	x.h.app.Canais.Registrar(cn)
	return &cenarioMagalu{cenarioPedidos: x, mg: m}
}

func (x *cenarioMagalu) conectarMagalu(t *testing.T, loja string) uuid.UUID {
	t.Helper()
	x.mg.DefinirLoja(loja, "PJ")
	_, state := x.iniciarCanal(t, "magalu", "Loja Magalu")
	if loc := x.retornoDe(t, "magalu", url.Values{"state": {state}, "code": {magalufake.CodigoValido}}); !strings.Contains(loc, "conexao=ok") {
		t.Fatalf("a conexão deveria dar certo: %s", loc)
	}
	var id uuid.UUID
	if err := x.h.db.Sys.QueryRow(context.Background(), `SELECT id FROM mkt_contas WHERE tenant_id = $1 AND canal = 'magalu' AND ext_conta_id = $2`, x.tenant, loja).Scan(&id); err != nil {
		t.Fatal(err)
	}
	limparJobs(t, x.h)
	return id
}

func (x *cenarioMagalu) aviso(t *testing.T, corpo []byte, cab http.Header) int {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, x.h.srv.URL+"/v1/canais/avisos/magalu", strings.NewReader(string(corpo)))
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

// OAuth do Magalu: a URL leva o client_id, o state e choose_tenants; state adulterado, código recusado, negação e PF são recusados.
func TestCanaisMagaluConectarPeloOAuth(t *testing.T) {
	x := novoCenarioMagalu(t, "Canais Magalu Conectar")
	u, state := x.iniciarCanal(t, "magalu", "Loja Magalu")
	if !strings.HasSuffix(u.Path, "/login") || u.Query().Get("client_id") != magalufake.ClientID || u.Query().Get("choose_tenants") != "true" || u.Query().Get("response_type") != "code" ||
		!strings.HasSuffix(u.Query().Get("redirect_uri"), "/v1/canais/retorno/magalu") || strings.Contains(u.String(), magalufake.ClientSecret) {
		t.Fatalf("URL de autorização: %s", u)
	}
	erro := func(nome string, q url.Values) {
		t.Helper()
		if loc := x.retornoDe(t, "magalu", q); !strings.Contains(loc, "conexao=erro") {
			t.Fatalf("%s deveria ser recusado: %s", nome, loc)
		}
	}
	erro("state adulterado", url.Values{"state": {state[:len(state)-3] + "AAA"}, "code": {magalufake.CodigoValido}})
	erro("state de lixo", url.Values{"state": {"lixo"}, "code": {magalufake.CodigoValido}})
	_, st := x.iniciarCanal(t, "magalu", "")
	erro("código recusado", url.Values{"state": {st}, "code": {"ruim"}})
	_, st = x.iniciarCanal(t, "magalu", "")
	erro("negada", url.Values{"state": {st}, "error": {"access_denied"}})
	x.mg.DefinirLoja("mg-pf", "PF")
	_, st = x.iniciarCanal(t, "magalu", "")
	erro("pessoa física", url.Values{"state": {st}, "code": {magalufake.CodigoValido}})
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_contas WHERE tenant_id = $1`, x.tenant) != 0 {
		t.Fatal("nenhuma conta pode ter sido gravada")
	}
	conta := x.conectarMagalu(t, "mg-7001")
	if contaSQL(t, x.h, `SELECT count(*) FROM canais_venda cv JOIN mkt_contas c ON c.canal_venda_id = cv.id WHERE c.id = $1 AND cv.nome = 'Magalu'`, conta) != 1 {
		t.Fatal("a conta liga ao canal de venda «Magalu»")
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_credenciais WHERE conta_id = $1 AND encode(access_cifrado, 'escape') NOT LIKE '%mg-acc-%' AND encode(refresh_cifrado, 'escape') NOT LIKE '%mg-ref-%'`, conta) != 1 {
		t.Fatal("os tokens não podem ficar legíveis no banco")
	}
	var disp []map[string]any
	x.c.do("GET", "/v1/canais/disponiveis", nil).JSON(&disp)
	achou := false
	for _, d := range disp {
		achou = achou || d["canal"] == "magalu"
	}
	if !achou {
		t.Fatalf("o Magalu deveria estar entre os canais disponíveis: %v", disp)
	}
}

// Renovação: renovações simultâneas viram uma só, a loja segue na credencial e o token renovado funciona; refresh recusado pede reconexão.
func TestCanaisMagaluRenovacaoSerializada(t *testing.T) {
	x := novoCenarioMagalu(t, "Canais Magalu Refresh")
	x.mg.VidaDoAcesso(2 * time.Minute) // nasce perto de vencer (a margem de renovação é de 10 minutos)
	conta := x.conectarMagalu(t, "mg-7001")
	x.mg.VidaDoAcesso(time.Hour)
	const n = 6
	var wg sync.WaitGroup
	creds := make([]conector.Credencial, n)
	erros := make([]error, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			creds[i], erros[i] = x.h.app.Canais.Credencial(context.Background(), x.tenant, conta)
		}()
	}
	wg.Wait()
	for i := range n {
		if erros[i] != nil || creds[i].Acesso != creds[0].Acesso || creds[i].ContaExtID != "mg-7001" {
			t.Fatalf("goroutine %d: %v %v", i, erros[i], creds[i].ContaExtID)
		}
	}
	if got := x.mg.Renovacoes(); got != 1 {
		t.Fatalf("o Magalu deveria receber UMA renovação, recebeu %d", got)
	}
	x.mg.AdicionarAnuncio(anuncioFake("SKU-5", "REF-5", "10", 3))
	expect(t, x.c.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": conta}), 202)
	rodadasCanais(t, x.h, 3)
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_anuncios WHERE conta_id = $1 AND ext_id = 'SKU-5'`, conta) != 1 {
		t.Fatal("o anúncio deveria entrar com o token renovado")
	}
	x.mg.RevogarTokens()
	x.mg.VencerAcessos()
	x.h.db.Sys.Exec(context.Background(), `UPDATE mkt_credenciais SET expira_em = now() WHERE conta_id = $1`, conta)
	if _, err := x.h.app.Canais.Credencial(context.Background(), x.tenant, conta); err == nil {
		t.Fatal("renovação recusada deveria dar erro")
	}
	if textoSQL(t, x.h, `SELECT situacao FROM mkt_contas WHERE id = $1`, conta) != "reconectar" {
		t.Fatal("a conta deveria pedir reconexão")
	}
}

// Webhook assinado: sem assinatura, com segredo errado, corpo trocado e hora velha dão 401 e não gravam; o válido repetido grava um só;
// o corpo nunca é confiado (o pedido é buscado de novo no Magalu); loja desconhecida dá 200 sem gravar.
func TestCanaisMagaluWebhookAssinadoEBuscaDoPedido(t *testing.T) {
	x := novoCenarioMagalu(t, "Canais Magalu Webhook")
	conta := x.conectarMagalu(t, "mg-7001")
	x.mg.SemearPedidos([]conector.PedidoCanal{pedidoMagalu("MG2000001", "pago", "SKU-5", "REF-5", 1, "30", "5", cpfComprador)})
	agora := time.Now().Unix()
	corpo, cab := magalufake.AvisoAssinado(magalufake.SegredoWebhook, agora, "mg-7001", "pedidos", "MG2000001", "e1")
	for range 3 {
		if st := x.aviso(t, corpo, cab); st != 200 {
			t.Fatalf("aviso válido: %d", st)
		}
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_avisos WHERE conta_id = $1`, conta) != 1 {
		t.Fatal("o mesmo aviso repetido não pode duplicar")
	}
	ruim, cabRuim := magalufake.AvisoAssinado("outro", agora, "mg-7001", "pedidos", "MG2000001", "e1")
	velho, cabVelho := magalufake.AvisoAssinado(magalufake.SegredoWebhook, agora-3600, "mg-7001", "pedidos", "MG2000001", "e1")
	mudado := []byte(strings.Replace(string(corpo), "MG2000001", "MG2000009", 1))
	for nome, req := range map[string]struct {
		c []byte
		h http.Header
	}{"sem cabeçalho": {corpo, http.Header{}}, "corpo trocado": {mudado, cab}, "segredo errado": {ruim, cabRuim}, "hora velha": {velho, cabVelho}, "lixo": {[]byte("lixo"), cab}} {
		if st := x.aviso(t, req.c, req.h); st != 401 {
			t.Fatalf("%s deveria dar 401: %d", nome, st)
		}
	}
	if desc, cabD := magalufake.AvisoAssinado(magalufake.SegredoWebhook, agora, "mg-9999", "pedidos", "MG2000001", "e9"); x.aviso(t, desc, cabD) != 200 ||
		contaSQL(t, x.h, `SELECT count(*) FROM mkt_avisos WHERE ext_conta_id = 'mg-9999'`) != 0 {
		t.Fatal("loja desconhecida: 200 e nada gravado")
	}
	if x.mg.Chamadas("pedido") != 0 {
		t.Fatal("o receptor não pode falar com o Magalu")
	}
	rodadasCanais(t, x.h, 4)
	if x.mg.Chamadas("pedido") < 1 {
		t.Fatal("o pedido deveria ser buscado no Magalu")
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_pedidos WHERE conta_id = $1 AND ext_pedido_id = 'MG2000001' AND status_canal = 'pago'`, conta) != 1 {
		t.Fatal("o pedido deveria entrar com o status que o Magalu informa")
	}
}

func pedidoMagalu(ext, status, sku, ref string, qtd int, preco, frete, doc string) conector.PedidoCanal {
	p := pedidoML(ext, status, sku, ref, qtd, preco, frete, doc)
	p.ExtEnvioID = "D" + ext
	return p
}

// Pedidos: importação idempotente com aviso e consulta chegando juntos; venda concretizada, estoque e financeiro; status de envio mantêm a
// venda; cancelamento estorna; o saldo vai ao canal; o intermediador da NF-e é o do Magalu.
func TestCanaisMagaluPedidosStatusEConcorrencia(t *testing.T) {
	x := novoCenarioMagalu(t, "Canais Magalu Pedidos")
	conta := x.conectarMagalu(t, "mg-7001")
	cam := prodCanal(t, x.cc, x.b, "Camiseta", "CAM-01", "10", "10", "60", map[string]any{"ncm": "10063021", "origem": 0})
	x.mg.AdicionarAnuncio(anuncioFake("MG-SKU-1", "CAM-01", "60", 99))
	expect(t, x.c.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": conta}), 202)
	rodadasCanais(t, x.h, 3)
	x.empurrar(t)
	if an, _ := x.mg.Anuncio("MG-SKU-1"); an.Qtd != 10 {
		t.Fatalf("o saldo 10 vai ao Magalu: %d", an.Qtd)
	}
	x.mg.AdicionarPedido(pedidoMagalu("MG1", "pago", "MG-SKU-1", "CAM-01", 2, "60", "15", cpfComprador))
	corpo, cab := magalufake.AvisoAssinado(magalufake.SegredoWebhook, time.Now().Unix(), "mg-7001", "pedidos", "MG1", "e1")
	expect(t, x.c.do("POST", "/v1/canais/pedidos/importar", map[string]any{"conta_id": conta}), 202)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(2)
		go func() { defer wg.Done(); x.aviso(t, corpo, cab) }()
		go func() { defer wg.Done(); _, _ = x.h.app.Canais.Rodada(context.Background()) }()
	}
	wg.Wait()
	x.importarPedidos(t, conta)
	p := x.pedido(t, "MG1")
	if p["pedido_id"] == nil || p["situacao"] != "Concretizada" || p["status_canal"] != "pago" {
		t.Fatalf("pedido pago vira venda concretizada: %v", p)
	}
	venda := p["pedido_id"].(string)
	if contaSQL(t, x.h, `SELECT count(*) FROM mkt_pedidos WHERE conta_id = $1`, conta) != 1 || contaSQL(t, x.h, `SELECT count(*) FROM pedidos WHERE canal_origem = 'canal'`) != 1 ||
		x.saldo(t, cam) != "8.000" || x.receber(t, venda) != 1 {
		t.Fatalf("a corrida entre aviso e consulta não pode duplicar: saldo %s", x.saldo(t, cam))
	}
	if p["bruto"] != "120.00" || p["frete_comprador"] != "15.00" {
		t.Fatalf("valores: %v", p)
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM pedidos p JOIN formas_pagamento f ON f.tenant_id = p.tenant_id WHERE p.id = $1 AND f.nome = 'Marketplace — Magalu'`, venda) < 1 {
		t.Fatal("a forma de pagamento é «Marketplace — Magalu»")
	}
	for _, st := range []string{"pronto_envio", "enviado", "entregue"} {
		x.mg.MudarStatus("MG1", st)
		x.importarPedidos(t, conta)
		if x.pedido(t, "MG1")["status_canal"] != st || x.situacaoDaVenda(t, venda) != "Concretizada" || x.saldo(t, cam) != "8.000" || x.receber(t, venda) != 1 {
			t.Fatalf("status %s: situação %s, saldo %s", st, x.situacaoDaVenda(t, venda), x.saldo(t, cam))
		}
	}
	x.mg.MudarStatus("MG1", "cancelado")
	x.importarPedidos(t, conta)
	if x.situacaoDaVenda(t, venda) != "Cancelada" || x.saldo(t, cam) != "10.000" || x.receber(t, venda) != 0 {
		t.Fatalf("o cancelamento estorna: %s, saldo %s", x.situacaoDaVenda(t, venda), x.saldo(t, cam))
	}
	x.empurrar(t)
	if an, _ := x.mg.Anuncio("MG-SKU-1"); an.Qtd != 10 {
		t.Fatalf("o saldo devolvido volta ao Magalu: %d", an.Qtd)
	}
	if contaSQL(t, x.h, `SELECT count(*) FROM fiscal_intermediadores WHERE tenant_id = $1 AND canal = 'magalu' AND id_cad_int_tran = 'mg-7001'`, x.tenant) != 1 {
		t.Fatal("o intermediador do Magalu deveria ser criado")
	}
}

// NF-e: o XML autorizado vai à entrega do pedido pelo mesmo caminho do canal, com o intermediador do Magalu na nota.
func TestCanaisMagaluNFeEnviadaAoCanal(t *testing.T) {
	x := novoCenarioMagalu(t, "Canais Magalu NFe")
	conta := x.conectarMagalu(t, "mg-7001")
	x.h.app.Canais.AjustarConfig(func(c *canaisConfig) { c.EsperaNota = time.Millisecond })
	prodCanal(t, x.cc, x.b, "Camiseta", "CAM-01", "10", "10", "60", map[string]any{"ncm": "10063021", "origem": 0})
	x.mg.AdicionarAnuncio(anuncioFake("MG-SKU-1", "CAM-01", "60", 99))
	expect(t, x.c.do("POST", "/v1/canais/anuncios/importar", map[string]any{"conta_id": conta}), 202)
	rodadasCanais(t, x.h, 3)
	x.mg.AdicionarPedido(pedidoMagalu("MG7", "pago", "MG-SKU-1", "CAM-01", 1, "60", "0", cnpjComprador))
	x.importarPedidos(t, conta)
	p := x.pedido(t, "MG7")
	if p["pedido_id"] == nil || p["situacao"] != "Concretizada" {
		t.Fatalf("pedido pago vira venda concretizada: %v", p)
	}
	r := x.c.do("POST", "/v1/canais/pedidos/nfe", map[string]any{"pedido_ids": []string{p["id"].(string)}})
	expect(t, r, 202)
	lote := esperarLoteNotas(t, x.c, r.M()["lote_id"].(string))
	if contagem(lote, "autorizadas") != 1 {
		t.Fatalf("a nota deveria ser autorizada: %v", lote)
	}
	rodadasCanais(t, x.h, 4)
	chave := textoSQL(t, x.h, `SELECT chave FROM notas_fiscais WHERE pedido_id = $1 AND modelo = 55 AND deleted_at IS NULL`, p["pedido_id"].(string))
	if chave == "" || x.mg.ChaveDaNota("MG7") != chave || x.pedido(t, "MG7")["nfe"] != "enviada" {
		t.Fatalf("a NF-e autorizada deveria chegar ao Magalu: %v", x.pedido(t, "MG7"))
	}
	status, xml := notaDoPedido(t, x.cenarioPedidos, p["pedido_id"].(string))
	if status != "autorizada" || !strings.Contains(xml, "<infIntermed><CNPJ>47960950000121</CNPJ><idCadIntTran>mg-7001</idCadIntTran></infIntermed>") {
		t.Fatalf("a nota leva o intermediador do Magalu: %.800s", xml)
	}
}
