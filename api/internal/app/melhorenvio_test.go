package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/integracoes/melhorenvio"
	"nitrous/api/internal/platform/config"
)

// ME-01: Melhor Envio. OAuth da Central (o mesmo fluxo do Mercado Pago), cartão «aguardando credenciais» sem o aplicativo, cotação de
// frete (HTTP e MCP, um só service), renovação do acesso e isolamento entre empresas. O Melhor Envio é o falso do pacote
// melhorenvio (HTTP de verdade); nada aqui chama a rede.

func setupME(t *testing.T) (*harness, *melhorenvio.Falso) {
	t.Helper()
	f := melhorenvio.NovoFalso("me-client", "me-secret")
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	h := setupCfg(t, func(c *config.Config) {
		c.PublicURL, c.AppURL = "https://api.nitrous.test", "https://app.nitrous.test"
		c.MEClientID, c.MEClientSecret, c.MEAPIURL, c.MEAuthURL = "me-client", "me-secret", srv.URL, srv.URL
	})
	return h, f
}

// lojaComCEP põe o CEP de origem nas lojas da empresa: a cotação confere a origem antes dos provedores (fb0dd4c9a).
func lojaComCEP(t *testing.T, h *harness, email string) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE fiscal_lojas SET cep = '01310-100' WHERE tenant_id = $1`, tenantDe(t, h, email)); err != nil {
		t.Fatal(err)
	}
}

// prepararFrete põe o CEP da loja e cria dois produtos: um com peso e medidas (kg e cm) e outro sem.
func prepararFrete(t *testing.T, h *harness, c *client, email string) (completo, semPeso string) {
	t.Helper()
	b := carregarBase(t, c)
	lojaComCEP(t, h, email)
	r := c.do("POST", "/v1/produtos", produto(b, "Caixa de parafusos", map[string]any{"peso_bruto": "1,500", "largura": "20", "altura": "10", "comprimento": "30"}))
	expect(t, r, 201)
	completo = r.M()["id"].(string)
	r = c.do("POST", "/v1/produtos", produto(b, "Peça sem medidas", nil))
	expect(t, r, 201)
	return completo, r.M()["id"].(string)
}

func TestMEAguardandoCredenciais(t *testing.T) {
	h := setup(t) // sem o aplicativo do Melhor Envio no ambiente
	c, emailC := h.empresa("ME Sem Credenciais")
	lojaComCEP(t, h, emailC) // sem o CEP de origem a cotação para antes de olhar a conexão
	card := cartaoInteg(t, c, "me")
	if card["conector_pronto"] != true || card["aguardando_credenciais"] != true || card["estado"] != "disponivel" {
		t.Fatalf("o cartão deveria estar «aguardando credenciais»: %v", card)
	}
	r := c.do("POST", "/v1/integracoes/provedores/me/conexoes/iniciar", map[string]any{})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "Aguardando credenciais") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	// os outros cartões não são afetados
	if cartaoInteg(t, c, "mp")["aguardando_credenciais"] == true || cartaoInteg(t, c, "ml")["aguardando_credenciais"] == true {
		t.Fatal("só o Melhor Envio sem aplicativo fica aguardando")
	}
	r = c.do("POST", "/v1/vendas/frete/cotar", map[string]any{"cep_destino": "20040-020", "pacote": map[string]any{"peso_kg": "1", "largura_cm": "10", "altura_cm": "10", "comprimento_cm": "10"}})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "não está conectado") || !strings.Contains(string(r.Body), "/problemas/frete-conexao") {
		t.Fatalf("cotar sem conexão (com o código que leva à Central): %s", r.Body)
	}
}

func TestMEConectarECotarFrete(t *testing.T) {
	h, f := setupME(t)
	c, email := h.empresa("ME Cotar")
	completo, semPeso := prepararFrete(t, h, c, email)
	card := cartaoInteg(t, c, "me")
	if card["aguardando_credenciais"] == true || card["conector_pronto"] != true {
		t.Fatalf("com o aplicativo configurado o cartão conecta: %v", card)
	}
	id := conectarOAuthCentral(t, h, c, "me", "melhorenvio", "sandbox")

	// o token nunca aparece nas respostas nem em claro no banco
	if contar(t, h, `SELECT count(*) FROM integracoes_credenciais WHERE conexao_id = $1 AND campo IN ('access_token','refresh_token')`, id) != 2 {
		t.Fatal("deveria guardar o acesso e a renovação, cifrados")
	}
	if contar(t, h, `SELECT count(*) FROM integracoes_credenciais WHERE conexao_id = $1 AND position('ME-ACC'::bytea in cifrado) > 0`, id) != 0 {
		t.Fatal("o token está em claro no banco")
	}

	cot := func(corpo map[string]any) resp { return c.do("POST", "/v1/vendas/frete/cotar", corpo) }
	r := cot(map[string]any{"cep_destino": "20040-020", "itens": []map[string]any{{"item_id": completo, "quantidade": "2"}}, "valor_declarado": "200,00"})
	expect(t, r, 200)
	var out struct {
		CEPOrigem  string `json:"cep_origem"`
		CEPDestino string `json:"cep_destino"`
		Ambiente   string `json:"ambiente"`
		Opcoes     []struct {
			Servico, Transportadora, Valor, Prazo string
			PrazoMax                              int  `json:"prazo_max_dias"`
			Disponivel                            bool `json:"disponivel"`
		} `json:"opcoes"`
	}
	r.JSON(&out)
	// 2 × 1,5 kg = 3 kg: PAC 18,90 + 13,50 = 32,40; Jadlog 24 + 15 = 39,00; SEDEX 32,50 + 21 = 53,50 (valor da conta, não o de tabela)
	if out.CEPOrigem != "01310100" || out.CEPDestino != "20040020" || out.Ambiente != "sandbox" || len(out.Opcoes) != 3 {
		t.Fatalf("cotação: %s", r.Body)
	}
	for i, e := range []struct{ nome, valor string }{{"PAC", "32.40"}, {".Package", "39.00"}, {"SEDEX", "53.50"}} {
		if out.Opcoes[i].Servico != e.nome || out.Opcoes[i].Valor != e.valor || !out.Opcoes[i].Disponivel {
			t.Errorf("opção %d: %+v", i, out.Opcoes[i])
		}
	}
	if out.Opcoes[0].Prazo != "6 a 8 dias úteis" || out.Opcoes[0].Transportadora != "Correios" {
		t.Errorf("prazo: %+v", out.Opcoes[0])
	}
	enviado, _ := f.UltimaCotacao["products"].([]any)
	p0 := enviado[0].(map[string]any)
	if len(enviado) != 1 || p0["weight"].(float64) != 1.5 || p0["width"].(float64) != 20 || p0["quantity"].(float64) != 2 || p0["insurance_value"].(float64) != 100 {
		t.Fatalf("peso, medidas, quantidade e seguro por unidade vêm do cadastro: %v", f.UltimaCotacao)
	}

	// destino que o Jadlog não atende: vem no fim, marcado
	r = cot(map[string]any{"cep_destino": "99999000", "itens": []map[string]any{{"item_id": completo, "quantidade": "1"}}})
	expect(t, r, 200)
	r.JSON(&out)
	if last := out.Opcoes[len(out.Opcoes)-1]; last.Servico != ".Package" || last.Disponivel {
		t.Fatalf("serviço sem atendimento: %s", r.Body)
	}
	// caixa informada à mão vale no lugar dos produtos
	expect(t, cot(map[string]any{"cep_destino": "20040020", "pacote": map[string]any{"peso_kg": "0,5", "largura_cm": "10", "altura_cm": "5", "comprimento_cm": "15"}}), 200)
	// validações
	if r := cot(map[string]any{"cep_destino": "123", "itens": []map[string]any{{"item_id": completo, "quantidade": "1"}}}); r.Status != 422 {
		t.Fatalf("CEP curto: %d %s", r.Status, r.Body)
	}
	r = cot(map[string]any{"cep_destino": "20040020", "itens": []map[string]any{{"item_id": semPeso, "quantidade": "1"}}})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "Peça sem medidas") {
		t.Fatalf("o erro diz qual produto não tem peso e medidas: %s", r.Body)
	}
	expect(t, cot(map[string]any{"cep_destino": "20040020", "itens": []map[string]any{{"item_id": uuid.NewString(), "quantidade": "1"}}}), 422)
	expect(t, cot(map[string]any{"cep_destino": "20040020"}), 422)
	expect(t, cot(map[string]any{"cep_destino": "20040020", "pacote": map[string]any{"peso_kg": "0", "largura_cm": "1", "altura_cm": "1", "comprimento_cm": "1"}}), 422)
	// loja sem CEP: pede o cadastro
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE fiscal_lojas SET cep = '' WHERE tenant_id = $1`, tenantDe(t, h, email)); err != nil {
		t.Fatal(err)
	}
	r = cot(map[string]any{"cep_destino": "20040020", "itens": []map[string]any{{"item_id": completo, "quantidade": "1"}}})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "CEP") {
		t.Fatalf("loja sem CEP: %s", r.Body)
	}
	// indisponibilidade do provedor vira erro claro, sem derrubar a conexão
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE fiscal_lojas SET cep = '01310100' WHERE tenant_id = $1`, tenantDe(t, h, email)); err != nil {
		t.Fatal(err)
	}
	f.Falha = 503
	r = cot(map[string]any{"cep_destino": "20040020", "itens": []map[string]any{{"item_id": completo, "quantidade": "1"}}})
	expect(t, r, 409)
	f.Falha = 0
	if cartaoInteg(t, c, "me")["estado"] != "conectada" {
		t.Fatal("indisponibilidade não derruba a conexão")
	}

	// MCP: o mesmo service
	s := h.sessaoMCP(t, c)
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "cotar_frete", Arguments: map[string]any{"cep_destino": "20040-020", "itens": []map[string]any{{"item_id": completo, "quantidade": "2"}}}})
	if err != nil || res.IsError {
		t.Fatalf("cotar_frete: %v %+v", err, res)
	}
	b, _ := json.Marshal(res)
	if !strings.Contains(string(b), "SEDEX") || !strings.Contains(string(b), "32.40") || strings.Contains(string(b), "ME-ACC") {
		t.Fatalf("cotar_frete: %s", b)
	}
}

func TestMERetornoConfereOState(t *testing.T) {
	h, _ := setupME(t)
	c, _ := h.empresa("ME State")
	rr := c.do("POST", "/v1/integracoes/provedores/me/conexoes/iniciar", map[string]any{"ambiente": "sandbox"})
	expect(t, rr, 200)
	u, _ := url.Parse(rr.M()["url"].(string))
	if u.Query().Get("scope") == "" || u.Query().Get("client_id") != "me-client" {
		t.Fatalf("URL de autorização: %s", u)
	}
	state := u.Query().Get("state")
	for nome, cab := range map[string]string{"sem cookie": "", "cookie errado": "nitrous_integ_nonce=outro"} {
		req, _ := http.NewRequest(http.MethodGet, h.srv.URL+"/v1/integracoes/retorno/melhorenvio?code=x&state="+url.QueryEscape(state), nil)
		if cab != "" {
			req.Header.Set("Cookie", cab)
		}
		res, _ := semRedirecionar.Do(req)
		res.Body.Close()
		if !strings.Contains(res.Header.Get("Location"), "conexao=erro") {
			t.Fatalf("%s: o retorno deveria falhar: %s", nome, res.Header.Get("Location"))
		}
	}
	req, _ := http.NewRequest(http.MethodGet, h.srv.URL+"/v1/integracoes/retorno/melhorenvio?code=x&state=forjado", nil)
	res, _ := semRedirecionar.Do(req)
	res.Body.Close()
	if !strings.Contains(res.Header.Get("Location"), "conexao=erro") {
		t.Fatal("state forjado deveria falhar")
	}
	if contar(t, h, `SELECT count(*) FROM integracoes_conexoes WHERE provedor = 'me'`) != 0 {
		t.Fatal("retorno recusado não grava conexão")
	}
}

func TestMERenovaOAcessoEPedeReconexao(t *testing.T) {
	h, f := setupME(t)
	c, email := h.empresa("ME Renova")
	completo, _ := prepararFrete(t, h, c, email)
	f.ExpirarToken = true // o acesso nasce vencendo: a próxima cotação renova antes de chamar
	conectarOAuthCentral(t, h, c, "me", "melhorenvio", "producao")
	corpo := map[string]any{"cep_destino": "20040020", "itens": []map[string]any{{"item_id": completo, "quantidade": "1"}}}
	f.ExpirarToken = false
	expect(t, c.do("POST", "/v1/vendas/frete/cotar", corpo), 200)
	if f.Contagem("token") != 2 {
		t.Fatalf("a cotação deveria renovar o acesso uma vez (troca do código + renovação): %d", f.Contagem("token"))
	}
	expect(t, c.do("POST", "/v1/vendas/frete/cotar", corpo), 200)
	if f.Contagem("token") != 2 {
		t.Fatal("acesso novo não renova de novo")
	}
	// a pessoa revogou a autorização no site: com o acesso perto de vencer, a renovação é recusada e a conexão vira «reconectar»
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE integracoes_credenciais SET expira_em = now() + interval '1 minute' WHERE campo = 'access_token'`); err != nil {
		t.Fatal(err)
	}
	f.RevogarRenovacoes()
	r := c.do("POST", "/v1/vendas/frete/cotar", corpo)
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "reconecte") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	if cartaoInteg(t, c, "me")["estado"] != "erro" {
		t.Fatal("o cartão deveria pedir reconexão")
	}
}

func TestMEIsolamentoEPermissoes(t *testing.T) {
	h, _ := setupME(t)
	a, emailA := h.empresa("ME Iso A")
	b, emailB := h.empresa("ME Iso B")
	lojaComCEP(t, h, emailB)
	completo, _ := prepararFrete(t, h, a, emailA)
	conectarOAuthCentral(t, h, a, "me", "melhorenvio", "sandbox")
	// a conexão é da empresa A: a B não a usa para cotar (e nem enxerga o produto da A)
	r := b.do("POST", "/v1/vendas/frete/cotar", map[string]any{"cep_destino": "20040020", "pacote": map[string]any{"peso_kg": "1", "largura_cm": "10", "altura_cm": "10", "comprimento_cm": "10"}})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "não está conectado") {
		t.Fatalf("B: %s", r.Body)
	}
	if cartaoInteg(t, b, "me")["conexoes"].(float64) != 0 {
		t.Fatal("B viu a conexão da A")
	}
	// sem sessão: 401
	expect(t, h.anon().do("POST", "/v1/vendas/frete/cotar", map[string]any{"cep_destino": "20040020"}), 401)
	_ = completo
}
