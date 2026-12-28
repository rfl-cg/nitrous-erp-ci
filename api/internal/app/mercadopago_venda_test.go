package app_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MP-02b: link de pagamento do Mercado Pago a partir da venda. O alvo é a conta a receber (parcela) da venda; o Mercado Pago é o falso.

type mpVendaEnv struct {
	mpEnv
	x cenarioVenda
}

func montarMPVenda(t *testing.T, nome string) mpVendaEnv {
	t.Helper()
	e := montarMP(t, nome)
	return mpVendaEnv{mpEnv: e, x: montarVendas(t, e.c)}
}

func (e mpVendaEnv) parcelas(t *testing.T, venda string) []map[string]any {
	t.Helper()
	r := e.c.do("GET", "/v1/vendas/"+venda+"/mercado-pago", nil)
	expect(t, r, 200)
	var out []map[string]any
	for _, p := range r.M()["parcelas"].([]any) {
		out = append(out, p.(map[string]any))
	}
	return out
}

func TestMPVendaUmaParcelaEIdempotente(t *testing.T) {
	e := montarMPVenda(t, "MP Venda Uma")
	venda := vendaAPrazo(t, e.c, e.x, "2", "31,20")
	ps := e.parcelas(t, venda)
	if len(ps) != 1 || ps[0]["aberta"] != true || ps[0]["link"] != nil || ps[0]["saldo"] != "31.20" {
		t.Fatalf("parcelas antes do link: %v", ps)
	}
	r := e.c.do("POST", "/v1/vendas/"+venda+"/mercado-pago/links", map[string]any{})
	expect(t, r, 201)
	l := r.M()
	if l["situacao"] != "ativa" || l["valor"] != "31.20" || l["lancamento_id"] != ps[0]["lancamento_id"] {
		t.Fatalf("link da venda: %v", l)
	}
	// clicar de novo mostra o link ativo, sem outra preferência no Mercado Pago
	expect(t, e.c.do("POST", "/v1/vendas/"+venda+"/mercado-pago/links", map[string]any{}), 201)
	if outro := e.c.do("POST", "/v1/vendas/"+venda+"/mercado-pago/links", map[string]any{}); outro.M()["id"] != l["id"] {
		t.Fatal("o link ativo deveria ser reaproveitado")
	}
	if n := e.f.Contagem("preferencia"); n != 1 {
		t.Fatalf("preferências criadas: %d", n)
	}
	ps = e.parcelas(t, venda)
	if ps[0]["link"] == nil || ps[0]["link"].(map[string]any)["id"] != l["id"] {
		t.Fatalf("a lista deveria trazer o link: %v", ps)
	}
	// cancelar o link e gerar outro
	expect(t, e.c.do("POST", "/v1/financeiro/mercado-pago/links/"+l["id"].(string)+"/cancelar", nil), 200)
	novo := e.c.do("POST", "/v1/vendas/"+venda+"/mercado-pago/links", map[string]any{})
	expect(t, novo, 201)
	if novo.M()["id"] == l["id"] {
		t.Fatal("depois de cancelar, deveria nascer outro link")
	}
}

func TestMPVendaVariasParcelas(t *testing.T) {
	e := montarMPVenda(t, "MP Venda Varias")
	venda := vendaAPrazo(t, e.c, e.x, "2", "20,00", "11,20")
	ps := e.parcelas(t, venda)
	if len(ps) != 2 {
		t.Fatalf("parcelas: %v", ps)
	}
	// sem escolher a parcela: pede para escolher
	r := e.c.do("POST", "/v1/vendas/"+venda+"/mercado-pago/links", map[string]any{})
	expect(t, r, 422)
	if e.f.Contagem("preferencia") != 0 {
		t.Fatal("nada deveria ser criado sem a escolha")
	}
	segunda := ps[1]["lancamento_id"].(string)
	l := e.c.do("POST", "/v1/vendas/"+venda+"/mercado-pago/links", map[string]any{"lancamento_id": segunda})
	expect(t, l, 201)
	if l.M()["valor"] != "11.20" || l.M()["lancamento_id"] != segunda {
		t.Fatalf("link da segunda parcela: %s", l.Body)
	}
	// uma conta que não é da venda não vale
	avulsa := e.receber(t, nil)[0]
	expect(t, e.c.do("POST", "/v1/vendas/"+venda+"/mercado-pago/links", map[string]any{"lancamento_id": avulsa}), 422)
	// baixada a primeira, sobra uma só parcela em aberto: vale sem escolher (a segunda já tem link ativo)
	expect(t, e.c.do("POST", "/v1/financeiro/contas-a-receber/"+ps[0]["lancamento_id"].(string)+"/baixas", map[string]any{}), 200)
	r = e.c.do("POST", "/v1/vendas/"+venda+"/mercado-pago/links", map[string]any{})
	expect(t, r, 201)
	if r.M()["id"] != l.M()["id"] {
		t.Fatalf("deveria devolver o link ativo da única parcela em aberto: %s", r.Body)
	}
}

func TestMPVendaSemParcelaEmAbertoDaErroClaro(t *testing.T) {
	e := montarMPVenda(t, "MP Venda Sem Parcela")
	// situação que não lança no financeiro: venda sem conta a receber
	r := e.c.do("POST", "/v1/vendas", map[string]any{"cliente_id": e.x.cliente, "data": "2026-11-08", "situacao_id": e.x.sitVen["Em aberto"],
		"itens": []map[string]any{{"item_id": e.x.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	semConta := r.M()["id"].(string)
	r = e.c.do("POST", "/v1/vendas/"+semConta+"/mercado-pago/links", map[string]any{})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "não tem conta a receber") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	// tudo recebido
	paga := vendaAPrazo(t, e.c, e.x, "1", "15,60")
	expect(t, e.c.do("POST", "/v1/financeiro/contas-a-receber/"+e.parcelas(t, paga)[0]["lancamento_id"].(string)+"/baixas", map[string]any{}), 200)
	r = e.c.do("POST", "/v1/vendas/"+paga+"/mercado-pago/links", map[string]any{})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "já foram recebidas") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	// venda inexistente
	expect(t, e.c.do("POST", "/v1/vendas/00000000-0000-4000-8000-000000000000/mercado-pago/links", map[string]any{}), 404)
}

func TestMPVendaIntegracaoDesligadaOuSemConexao(t *testing.T) {
	// ambiente com o Mercado Pago configurado, mas sem conta conectada
	h, _ := setupMP(t)
	b := montarBoletos(t, h, "MP Venda Sem Conexao")
	x := montarVendas(t, b.c)
	venda := vendaAPrazo(t, b.c, x, "1", "15,60")
	r := b.c.do("POST", "/v1/vendas/"+venda+"/mercado-pago/links", map[string]any{})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "não está conectado") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	// ambiente sem Mercado Pago nenhum
	h2 := setup(t)
	c, _ := h2.empresa("MP Venda Desligado")
	x2 := montarVendas(t, c)
	venda2 := vendaAPrazo(t, c, x2, "1", "15,60")
	r = c.do("POST", "/v1/vendas/"+venda2+"/mercado-pago/links", map[string]any{})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "não está disponível") {
		t.Fatalf("mensagem: %s", r.Body)
	}
}

func TestMPVendaPermissoes(t *testing.T) {
	e := montarMPVenda(t, "MP Venda Permissoes")
	venda := vendaAPrazo(t, e.c, e.x, "1", "15,60")
	ver, _ := usuarioNoGrupo(t, e.h, e.c, "So ver venda", []string{"financeiro.receber.ver", "vendas.vendas.ver", "integracoes.ver"})
	expect(t, ver.do("GET", "/v1/vendas/"+venda+"/mercado-pago", nil), 200)
	expect(t, ver.do("POST", "/v1/vendas/"+venda+"/mercado-pago/links", map[string]any{}), 403)
	semFin, _ := usuarioNoGrupo(t, e.h, e.c, "Cobrador sem financeiro", []string{"integracoes.mercadopago.cobrar"})
	expect(t, semFin.do("POST", "/v1/vendas/"+venda+"/mercado-pago/links", map[string]any{}), 403)
	expect(t, semFin.do("GET", "/v1/vendas/"+venda+"/mercado-pago", nil), 403)
	// sem ver vendas, o link da venda não sai nem se lista, mesmo com financeiro e cobrança
	semVendas, _ := usuarioNoGrupo(t, e.h, e.c, "Cobrador sem vendas", []string{"financeiro.receber.ver", "integracoes.mercadopago.cobrar"})
	expect(t, semVendas.do("POST", "/v1/vendas/"+venda+"/mercado-pago/links", map[string]any{}), 403)
	expect(t, semVendas.do("GET", "/v1/vendas/"+venda+"/mercado-pago", nil), 403)
	cobrador, _ := usuarioNoGrupo(t, e.h, e.c, "Cobrador venda", []string{"financeiro.receber.ver", "vendas.vendas.ver", "integracoes.mercadopago.cobrar"})
	expect(t, cobrador.do("POST", "/v1/vendas/"+venda+"/mercado-pago/links", map[string]any{}), 201)
}

func TestMPVendaMCPComPedidoID(t *testing.T) {
	e := montarMPVenda(t, "MP Venda MCP")
	venda := vendaAPrazo(t, e.c, e.x, "1", "15,60")
	s := e.h.sessaoMCPNome(t, e.c, "Cobrança venda", "mcp:read", "mcp:write")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "criar_link_pagamento", Arguments: map[string]any{"pedido_id": venda}})
	if err != nil || res.IsError {
		t.Fatalf("criar_link_pagamento por pedido_id: %v %+v", err, res)
	}
	b, _ := json.Marshal(res)
	var sc struct {
		StructuredContent map[string]any `json:"structuredContent"`
	}
	_ = json.Unmarshal(b, &sc)
	if sc.StructuredContent["situacao"] != "ativa" || sc.StructuredContent["valor"] != "15.60" {
		t.Fatalf("link pelo MCP: %s", b)
	}
}

// Pedidos simultâneos do mesmo link: o Mercado Pago falso recebe uma criação só; os outros pedidos devolvem o link pronto ou pedem para aguardar.
func TestMPLinkSimultaneoCriaUmSo(t *testing.T) {
	e := montarMPVenda(t, "MP Venda Simultaneo")
	venda := vendaAPrazo(t, e.c, e.x, "1", "15,60")
	const n = 6
	codigos := make(chan int, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codigos <- e.c.do("POST", "/v1/vendas/"+venda+"/mercado-pago/links", map[string]any{}).Status
		}()
	}
	wg.Wait()
	close(codigos)
	criados := 0
	for c := range codigos {
		switch c {
		case 201:
			criados++
		case 409:
		default:
			t.Fatalf("status inesperado: %d", c)
		}
	}
	if criados == 0 {
		t.Fatal("pelo menos um pedido deveria devolver o link")
	}
	if got := e.f.Contagem("preferencia"); got != 1 {
		t.Fatalf("preferências criadas no Mercado Pago: %d (deveria ser 1)", got)
	}
	if ps := e.parcelas(t, venda); ps[0]["link"] == nil {
		t.Fatal("a parcela deveria ter o link")
	}
}

// MP-02b: com pedido_id o service pede também vendas.vendas.ver; a chave sem ela recusa na hora, sem abrir pedido de aprovação.
func TestMPVendaMCPPedidoExigeVerVendas(t *testing.T) {
	e := montarMPVenda(t, "MP Venda MCP Perm")
	venda := vendaAPrazo(t, e.c, e.x, "1", "15,60")
	regrasMCP(t, e.c, true, map[string]string{"financeiro": "pedir"})
	agente, pedidos := agentesDeGrupo(t, e.h, e.c)
	semVendas := agente("Cobra sem ver vendas", "financeiro.receber.ver", "integracoes.mercadopago.cobrar")
	if res := semVendas.chama("criar_link_pagamento", map[string]any{"pedido_id": venda}); !res.IsError || strings.Contains(textoMCP(res), "aguardando_aprovacao") {
		t.Fatalf("sem vendas.vendas.ver deveria recusar na hora: %s", textoMCP(res))
	}
	if n := pedidos(); n != 0 {
		t.Fatalf("chave recusada não abre pedido: %d", n)
	}
	comVendas := agente("Cobra vendo vendas", "financeiro.receber.ver", "integracoes.mercadopago.cobrar", "vendas.vendas.ver")
	pendenteDe(t, comVendas.chama("criar_link_pagamento", map[string]any{"pedido_id": venda}))
	// a leitura das parcelas pelo agente
	res := comVendas.chama("listar_links_pagamento_venda", map[string]any{"pedido_id": venda})
	if res.IsError || !strings.Contains(textoMCP(res), venda) {
		t.Fatalf("listar_links_pagamento_venda: %s", textoMCP(res))
	}
}
