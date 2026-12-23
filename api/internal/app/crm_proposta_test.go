package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/config"
)

// CRM-G12 (parte P): «cliente abriu a proposta» e o modelo de proposta. O sinal público de abertura é idempotente por sessão,
// só guarda o prefixo do IP, ignora robôs e DNT, respeita o «não rastrear» do link, avisa o sino uma vez e aparece na linha do tempo.

const uaPessoa = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Safari/537.36"
const uaCelular = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Mobile/15E148 Safari/604.1"

// abrir faz o sinal público de abertura, como o JavaScript da página do link.
func abrir(h *harness, tok, sessao, ua, ip string, extra map[string]string) resp {
	h.t.Helper()
	b, _ := json.Marshal(map[string]any{"sessao": sessao})
	req, _ := http.NewRequest("POST", h.srv.URL+"/v1/publico/pedidos/"+tok+"/abertura", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", ua)
	req.Header.Set("X-Forwarded-For", ip)
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	return h.anon().send(req)
}

type vistoOut struct {
	NaoRastrear bool    `json:"nao_rastrear"`
	Vezes       int     `json:"vezes"`
	PrimeiraEm  *string `json:"primeira_em"`
	UltimaEm    *string `json:"ultima_em"`
	Aberturas   []struct {
		Dispositivo string `json:"dispositivo"`
		Rede        string `json:"rede"`
	} `json:"aberturas"`
}

func visto(t *testing.T, c *client, id string) vistoOut {
	t.Helper()
	r := c.do("GET", "/v1/orcamentos/"+id+"/visto", nil)
	expect(t, r, 200)
	var v vistoOut
	r.JSON(&v)
	return v
}

func TestPropostaAbertura(t *testing.T) {
	// o IP do visitante vem do X-Forwarded-For, que só vale vindo de um proxy confiável (o servidor de teste é 127.0.0.1)
	h := setupCfg(t, func(c *config.Config) { c.TrustedProxies = "127.0.0.0/8" })
	c, _ := h.empresa("Loja Proposta Vista")
	x := montarVendas(t, c)
	r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}}})
	expect(t, r, 201)
	id, tok := r.M()["id"].(string), r.M()["token"].(string)

	if v := visto(t, c, id); v.Vezes != 0 || v.PrimeiraEm != nil || v.NaoRastrear {
		t.Fatalf("antes de abrir: %+v", v)
	}

	// o GET do documento (o que e-mail e antivírus fazem) não conta
	expect(t, h.anon().do("GET", "/v1/publico/pedidos/"+tok, nil), 200)
	if v := visto(t, c, id); v.Vezes != 0 {
		t.Fatalf("o GET contou como abertura: %+v", v)
	}

	// robôs, verificadores de link e pedidos com DNT/Sec-GPC são ignorados (a resposta é a mesma de uma abertura aceita)
	for nome, quando := range map[string]func() resp{
		"whatsapp": func() resp { return abrir(h, tok, "robo-sessao-0000001", "WhatsApp/2.23.20.0 A", "198.51.100.9", nil) },
		"googlebot": func() resp {
			return abrir(h, tok, "robo-sessao-0000002", "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)", "198.51.100.9", nil)
		},
		"python": func() resp {
			return abrir(h, tok, "robo-sessao-0000003", "python-requests/2.31.0", "198.51.100.9", nil)
		},
		"safelinks": func() resp {
			return abrir(h, tok, "robo-sessao-0000004", "Mozilla/5.0 Microsoft Office Safelinks Protection", "198.51.100.9", nil)
		},
		"sem-ua": func() resp { return abrir(h, tok, "robo-sessao-0000005", "", "198.51.100.9", nil) },
		"dnt": func() resp {
			return abrir(h, tok, "robo-sessao-0000006", uaPessoa, "198.51.100.9", map[string]string{"DNT": "1"})
		},
		"gpc": func() resp {
			return abrir(h, tok, "robo-sessao-0000007", uaPessoa, "198.51.100.9", map[string]string{"Sec-GPC": "1"})
		},
	} {
		expect(t, quando(), 204)
		if v := visto(t, c, id); v.Vezes != 0 {
			t.Fatalf("%s contou como abertura: %+v", nome, v)
		}
	}
	expect(t, abrir(h, "naoexiste123", "sessao-valida-00000001", uaPessoa, "198.51.100.9", nil), 404)
	expect(t, abrir(h, tok, "curta", uaPessoa, "198.51.100.9", nil), 422)

	// duas sessões; a primeira reabre a página várias vezes: o contador é por sessão
	expect(t, abrir(h, tok, "sessao-maria-0000001", uaPessoa, "203.0.113.77", nil), 204)
	expect(t, abrir(h, tok, "sessao-maria-0000001", uaPessoa, "203.0.113.77", nil), 204)
	expect(t, abrir(h, tok, "sessao-maria-0000001", uaPessoa, "203.0.113.77", nil), 204)
	v := visto(t, c, id)
	if v.Vezes != 1 || v.PrimeiraEm == nil || v.UltimaEm == nil {
		t.Fatalf("uma sessão: %+v", v)
	}
	expect(t, abrir(h, tok, "sessao-joao-00000002", uaCelular, "2001:db8:abcd:12::99", nil), 204)
	v = visto(t, c, id)
	if v.Vezes != 2 || len(v.Aberturas) != 2 {
		t.Fatalf("duas sessões: %+v", v)
	}
	// a coluna «atividade» da lista rica mostra a abertura (o fato mais recente do orçamento)
	var lista struct {
		Items []struct {
			ID        string `json:"id"`
			Atividade *struct {
				Tipo string `json:"tipo"`
			} `json:"atividade"`
		}
	}
	lr := c.do("GET", "/v1/orcamentos?colunas=atividade", nil)
	expect(t, lr, 200)
	lr.JSON(&lista)
	achou := false
	for _, it := range lista.Items {
		if it.ID == id {
			achou = it.Atividade != nil && it.Atividade.Tipo == "aberto"
		}
	}
	if !achou {
		t.Fatalf("a lista não mostrou a abertura do link na coluna atividade: %s", lr.Body)
	}
	// só o prefixo da rede é guardado: /24 no IPv4 e /48 no IPv6; nunca o IP inteiro
	redes := map[string]string{}
	for _, a := range v.Aberturas {
		redes[a.Dispositivo] = a.Rede
	}
	if redes["computador"] != "203.0.113.0/24" || redes["celular"] != "2001:db8:abcd::/48" {
		t.Fatalf("redes: %v", redes)
	}
	var ips []string
	rows, err := h.db.Sys.Query(context.Background(), `SELECT ip_aprox FROM pedido_aberturas WHERE pedido_id = $1`, id)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var ip string
		_ = rows.Scan(&ip)
		ips = append(ips, ip)
	}
	rows.Close()
	for _, ip := range ips {
		if !strings.Contains(ip, "/") || strings.Contains(ip, "203.0.113.77") || strings.Contains(ip, "::99") {
			t.Fatalf("IP completo guardado: %q", ip)
		}
	}
	// o hash do identificador, não o identificador
	var n int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM pedido_aberturas WHERE sessao LIKE 'sessao-%'`).Scan(&n)
	if n != 0 {
		t.Fatal("o identificador da sessão foi guardado em claro")
	}

	// sino: um aviso só (na primeira abertura do documento), para o dono do orçamento
	entregaTudo(t, h)
	p := notifs(t, c, "")
	achados := 0
	for _, it := range p.Items {
		if it.Aviso == "proposta_vista" {
			achados++
			if !strings.Contains(it.Titulo, "Cliente abriu o orçamento") || it.Link != "/orcamentos/"+id {
				t.Fatalf("aviso: %+v", it)
			}
		}
	}
	if achados != 1 {
		t.Fatalf("o sino avisou %d vezes: %+v", achados, p.Items)
	}

	// linha do tempo do cliente: uma entrada por sessão
	lt := linhaTempo(t, c, x.cliente, "?tipos=vendas", 200)
	visitas := 0
	for _, i := range lt.Itens {
		if i.Tipo == "vendas" && i.Evento == "visto" {
			visitas++
			if i.Link != "/orcamentos/"+id {
				t.Fatalf("link da linha do tempo: %+v", i)
			}
		}
	}
	if visitas != 2 {
		t.Fatalf("linha do tempo: %d aberturas, esperava 2: %+v", visitas, lt.Itens)
	}

	// MCP: ver_abertura sem o prefixo da rede
	s := h.sessaoMCPNome(t, c, "Agente proposta")
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "visto_orcamento", Arguments: map[string]any{"id": id}})
	if err != nil || res.IsError {
		t.Fatalf("visto_orcamento: %v %v", err, res)
	}
	if txt := res.Content[0].(*mcp.TextContent).Text; !strings.Contains(txt, `"vezes":2`) || strings.Contains(txt, "203.0.113") {
		t.Fatalf("MCP: %s", txt)
	}

	// «não rastrear»: nada novo é registrado; religado, volta a registrar
	rr := c.do("PUT", "/v1/orcamentos/"+id+"/visto/rastreio", map[string]any{"nao_rastrear": true})
	expect(t, rr, 200)
	expect(t, abrir(h, tok, "sessao-ana-000000003", uaPessoa, "203.0.113.5", nil), 204)
	if v := visto(t, c, id); v.Vezes != 2 || !v.NaoRastrear {
		t.Fatalf("não rastrear: %+v", v)
	}
	expect(t, c.do("PUT", "/v1/orcamentos/"+id+"/visto/rastreio", map[string]any{"nao_rastrear": false}), 200)
	expect(t, abrir(h, tok, "sessao-ana-000000003", uaPessoa, "203.0.113.5", nil), 204)
	if v := visto(t, c, id); v.Vezes != 3 || v.NaoRastrear {
		t.Fatalf("religado: %+v", v)
	}
	// o «visto em» é do documento da etapa da rota: o id de um orçamento pela rota de vendas é 404 (e não grava)
	expect(t, c.do("GET", "/v1/vendas/"+id+"/visto", nil), 404)
	expect(t, c.do("PUT", "/v1/vendas/"+id+"/visto/rastreio", map[string]any{"nao_rastrear": true}), 404)
	if v := visto(t, c, id); v.NaoRastrear {
		t.Fatalf("a rota de vendas não pode mudar o rastreio do orçamento: %+v", v)
	}
	entregaTudo(t, h)
	achados = 0
	for _, it := range notifs(t, c, "").Items {
		if it.Aviso == "proposta_vista" {
			achados++
		}
	}
	if achados != 1 {
		t.Fatalf("o sino avisou de novo: %d", achados)
	}
}

// A cobrança de uma venda não é rastreada: só orçamento.
func TestPropostaAberturaSoOrcamento(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Proposta Venda")
	x := montarVendas(t, c)
	r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	id, tok := r.M()["id"].(string), r.M()["token"].(string)
	expect(t, abrir(h, tok, "sessao-venda-0000001", uaPessoa, "203.0.113.5", nil), 204)
	var n int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM pedido_aberturas WHERE pedido_id = $1`, id).Scan(&n)
	if n != 0 {
		t.Fatalf("venda rastreada: %d", n)
	}
}

func TestIsolamentoPropostaAberturas(t *testing.T) {
	h := setup(t)
	a, _ := h.empresa("Proposta Iso A")
	b, _ := h.empresa("Proposta Iso B")
	xa := montarVendas(t, a)
	r := a.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": xa.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": xa.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	id, tok := r.M()["id"].(string), r.M()["token"].(string)
	expect(t, abrir(h, tok, "sessao-iso-000000001", uaPessoa, "203.0.113.5", nil), 204)

	expect(t, b.do("GET", "/v1/orcamentos/"+id+"/visto", nil), 404)
	expect(t, b.do("PUT", "/v1/orcamentos/"+id+"/visto/rastreio", map[string]any{"nao_rastrear": true}), 404)

	ctx := context.Background()
	var tenantB string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Proposta Iso B'`).Scan(&tenantB)
	_, err := h.db.Sys.Exec(ctx, `INSERT INTO pedido_aberturas (id, tenant_id, pedido_id, sessao) VALUES ($1, $2, $3, repeat('a', 64))`, uuid.New(), tenantB, id)
	if err == nil || !strings.Contains(err.Error(), "tenant_fk") {
		t.Fatalf("FK composta deveria barrar: %v", err)
	}
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM pedido_aberturas`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("RLS falhou em pedido_aberturas: %d linhas sem tenant", n)
	}
}

// Modelo de proposta: capa, condições e fotos saem no mesmo documento (link, A4 e PDF); a venda não leva o modelo.
func TestPropostaModelo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Loja Proposta Modelo")
	x := montarVendas(t, c)
	expect(t, c.upload("/v1/produtos/"+x.arroz+"/fotos", "arroz.png", fotoPNG(t, 800, 600)), 201)
	r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "2"}}})
	expect(t, r, 201)
	id, tok := r.M()["id"].(string), r.M()["token"].(string)

	// padrão: sem capa, sem condições e sem fotos (nada muda para quem não ligou)
	r = h.anon().do("GET", "/v1/publico/pedidos/"+tok, nil)
	expect(t, r, 200)
	if r.M()["proposta"] != nil || r.M()["itens"].([]any)[0].(map[string]any)["foto"] != nil {
		t.Fatalf("padrão mudou: %s", r.Body)
	}

	cfg := c.do("GET", "/v1/vendas-config", nil)
	expect(t, cfg, 200)
	m := cfg.M()
	m["proposta_capa"], m["proposta_capa_titulo"], m["proposta_capa_texto"] = true, "Proposta para você", "Obrigado pela preferência."
	m["proposta_fotos"], m["proposta_condicoes"] = true, "Validade de 10 dias. Frete por conta do comprador."
	expect(t, c.do("PUT", "/v1/vendas-config", m), 200)

	for _, caminho := range []string{"/v1/publico/pedidos/" + tok, "/v1/orcamentos/" + id + "/impressao"} {
		r = c.do("GET", caminho, nil)
		expect(t, r, 200)
		pr, _ := r.M()["proposta"].(map[string]any)
		if pr == nil || pr["capa"] != true || pr["capa_titulo"] != "Proposta para você" || !strings.Contains(pr["condicoes"].(string), "Validade de 10 dias") {
			t.Fatalf("%s sem o modelo: %s", caminho, r.Body)
		}
		foto, _ := r.M()["itens"].([]any)[0].(map[string]any)["foto"].(string)
		if !strings.HasPrefix(foto, "data:image/jpeg;base64,") || len(foto) > 60000 {
			t.Fatalf("%s: foto em miniatura ausente ou grande demais (%d)", caminho, len(foto))
		}
	}
	// título vazio volta ao padrão
	m["proposta_capa_titulo"] = ""
	expect(t, c.do("PUT", "/v1/vendas-config", m), 200)
	r = h.anon().do("GET", "/v1/publico/pedidos/"+tok, nil)
	if r.M()["proposta"].(map[string]any)["capa_titulo"] != "Proposta comercial" {
		t.Fatalf("título padrão: %s", r.Body)
	}

	// a venda não leva o modelo nem as fotos
	r = c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	r = h.anon().do("GET", "/v1/publico/pedidos/"+r.M()["token"].(string), nil)
	if r.M()["proposta"] != nil || r.M()["itens"].([]any)[0].(map[string]any)["foto"] != nil {
		t.Fatalf("venda com modelo: %s", r.Body)
	}
}
