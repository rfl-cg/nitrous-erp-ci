package app_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/integracoes/jadlog"
	"nitrous/api/internal/integracoes/melhorenvio"
	"nitrous/api/internal/platform/config"
)

// CON-03b: Jadlog no composto de frete, ao lado do Melhor Envio. Token e contrato cifrados na Central, modalidades configuráveis por
// conexão, cache curto, provedor fora do ar vira aviso, isolamento entre empresas. Os provedores são falsos em HTTP de verdade.

func setupFreteJadlog(t *testing.T) (*harness, *melhorenvio.Falso, *jadlog.Falso) {
	t.Helper()
	me := melhorenvio.NovoFalso("me-client", "me-secret")
	meSrv := httptest.NewServer(me)
	t.Cleanup(meSrv.Close)
	jd := jadlog.NovoFalso()
	jdSrv := httptest.NewServer(jd)
	t.Cleanup(jdSrv.Close)
	h := setupCfg(t, func(c *config.Config) {
		c.PublicURL, c.AppURL = "https://api.nitrous.test", "https://app.nitrous.test"
		c.MEClientID, c.MEClientSecret, c.MEAPIURL, c.MEAuthURL = "me-client", "me-secret", meSrv.URL, meSrv.URL
		c.JadlogAPIURL = jdSrv.URL
	})
	return h, me, jd
}

var camposJadlog = map[string]any{"token": "e2e-jadlog-token", "cnpj": "11222333000181", "conta": "123456", "contrato": "123"}

func conectarJadlog(t *testing.T, c *client, ambiente string) string {
	t.Helper()
	r := c.do("POST", "/v1/integracoes/provedores/jadlog/conexoes", map[string]any{"ambiente": ambiente, "campos": camposJadlog})
	expect(t, r, 200)
	return r.M()["id"].(string)
}

func TestFreteJadlogComOMelhorEnvioOrdenaPorPreco(t *testing.T) {
	h, me, jd := setupFreteJadlog(t)
	c, email := h.empresa("Frete Jadlog")
	completo, _ := prepararFrete(t, h, c, email)

	// sem nenhum provedor: o convite é o do Melhor Envio, como sempre
	r, _ := cotar2(t, c, "20040-020", completo, "1")
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "/problemas/frete-conexao") {
		t.Fatalf("sem conexão: %s", r.Body)
	}
	// só a Jadlog: 1,5 kg (cubado 1,0): .Package 12,00 + 3,75 = 15,75 em 5 dias; Expresso 25,00 + 7,50 = 32,50 em 2 dias
	conectarJadlog(t, c, "producao")
	r, out := cotar2(t, c, "20040-020", completo, "1")
	expect(t, r, 200)
	if out.Provedor != "jadlog" || len(out.Opcoes) != 2 || out.Opcoes[0].Servico != ".Package" || out.Opcoes[0].Valor != "15.75" || out.Opcoes[0].Prazo != "5 dias úteis" || out.Opcoes[1].Valor != "32.50" || out.Opcoes[1].Prazo != "2 dias úteis" {
		t.Fatalf("só Jadlog: %s", r.Body)
	}
	if out.Opcoes[0].ProvedorNome != "Jadlog" {
		t.Fatalf("cada opção diz quem cotou: %+v", out.Opcoes[0])
	}

	// com o Melhor Envio também (2 × 1,5 kg = 3 kg): Jadlog .Package 19,50, Expresso 40,00; ME PAC 32,40, .Package 39,00, SEDEX 53,50
	conectarOAuthCentral(t, h, c, "me", "melhorenvio", "sandbox")
	r, out = cotar2(t, c, "20040-021", completo, "2")
	expect(t, r, 200)
	var ordem []string
	for _, o := range out.Opcoes {
		ordem = append(ordem, o.Provedor+":"+o.Servico+":"+o.Valor)
	}
	want := "jadlog:.Package:19.50 me:PAC:32.40 me:.Package:39.00 jadlog:Expresso:40.00 me:SEDEX:53.50"
	if strings.Join(ordem, " ") != want || out.Provedor != "me,jadlog" || len(out.Avisos) != 0 {
		t.Fatalf("ordem: %v (provedor %q, avisos %v)", ordem, out.Provedor, out.Avisos)
	}

	// a Jadlog fora do ar: o Melhor Envio responde e a tela recebe o aviso (a conexão não cai)
	jd.DefinirFalha(503)
	r, out = cotar2(t, c, "20040-022", completo, "1")
	expect(t, r, 200)
	if out.Provedor != "me" || len(out.Opcoes) != 3 || len(out.Avisos) != 1 || !strings.Contains(out.Avisos[0], "Jadlog") {
		t.Fatalf("Jadlog fora do ar: %s", r.Body)
	}
	jd.DefinirFalha(0)
	if cartaoInteg(t, c, "jadlog")["estado"] != "conectada" {
		t.Fatal("indisponibilidade não derruba a conexão")
	}
	// o Melhor Envio fora do ar: só a Jadlog
	me.Falha = 503
	r, out = cotar2(t, c, "20040-023", completo, "1")
	expect(t, r, 200)
	if out.Provedor != "jadlog" || len(out.Opcoes) != 2 || len(out.Avisos) != 1 || !strings.Contains(out.Avisos[0], "Melhor Envio") {
		t.Fatalf("ME fora do ar: %s", r.Body)
	}
	me.Falha = 0
}

func TestFreteJadlogModalidadesCacheECredenciais(t *testing.T) {
	h, _, jd := setupFreteJadlog(t)
	c, email := h.empresa("Frete Jadlog Cfg")
	completo, _ := prepararFrete(t, h, c, email)
	id := conectarJadlog(t, c, "producao")

	// o detalhe da integração nunca traz credencial
	det := c.do("GET", "/v1/integracoes/provedores/jadlog", nil)
	expect(t, det, 200)
	for _, proibido := range []string{"e2e-jadlog-token", "11222333000181"} {
		if strings.Contains(string(det.Body), proibido) {
			t.Fatalf("o detalhe vazou %q: %s", proibido, det.Body)
		}
	}
	// modalidades: .Package e Rodoviário (4); Expresso sai
	cfg := map[string]any{"modalidades": []map[string]any{{"codigo": "3", "nome": ".Package"}, {"codigo": "4", "nome": "Rodoviário"}}}
	expect(t, c.do("PUT", "/v1/integracoes/conexoes/"+id+"/config", map[string]any{"config": cfg}), 200)
	r, out := cotar2(t, c, "20040-020", completo, "1")
	expect(t, r, 200)
	if len(out.Opcoes) != 2 || out.Opcoes[1].Servico != "Rodoviário" || out.Opcoes[1].Valor != "17.70" { // 15,00 + 1,80 × 1,5
		t.Fatalf("modalidades configuradas: %s", r.Body)
	}
	var d struct {
		Lista []struct {
			Config map[string]any `json:"config"`
		} `json:"conexoes_lista"`
	}
	c.do("GET", "/v1/integracoes/provedores/jadlog", nil).JSON(&d)
	if len(d.Lista) != 1 || d.Lista[0].Config["modalidades"] == nil {
		t.Fatalf("o detalhe traz a configuração: %v", d)
	}
	expect(t, c.do("PUT", "/v1/integracoes/conexoes/"+id+"/config", map[string]any{"config": map[string]any{"modalidades": []any{}}}), 422)
	expect(t, c.do("PUT", "/v1/integracoes/conexoes/"+id+"/config", map[string]any{"config": map[string]any{"modalidades": []map[string]any{{"codigo": "abc"}}}}), 422)
	// cache curto: a mesma consulta não vai de novo à Jadlog
	antes := jd.Contagem()
	cotar2(t, c, "20040-020", completo, "1")
	if jd.Contagem() != antes {
		t.Fatalf("a mesma cotação deveria vir do cache curto: %d -> %d", antes, jd.Contagem())
	}
	// token errado e contrato inválido são recusados na conexão, sem vazar o segredo
	r = c.do("POST", "/v1/integracoes/provedores/jadlog/conexoes", map[string]any{"ambiente": "producao", "campos": map[string]any{"token": "token-errado-123", "cnpj": "11222333000181"}})
	expect(t, r, 422)
	if strings.Contains(string(r.Body), "token-errado-123") {
		t.Fatalf("a recusa vazou o token: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/integracoes/provedores/jadlog/conexoes", map[string]any{"ambiente": "producao", "campos": map[string]any{"token": "e2e-jadlog-token", "cnpj": "11222333000181", "contrato": "999"}}), 422)
	// token vencido (campo apagado): avisa para reconectar e marca a conexão
	if _, err := h.db.Sys.Exec(context.Background(), `DELETE FROM integracoes_credenciais WHERE conexao_id = $1 AND campo = 'token'`, id); err != nil {
		t.Fatal(err)
	}
	r, _ = cotar2(t, c, "20040-024", completo, "1")
	expect(t, r, 409)
	if cartaoInteg(t, c, "jadlog")["estado"] != "erro" {
		t.Fatal("o cartão da Jadlog deveria pedir atenção")
	}
}

func TestFreteJadlogMCPCifraEIsolamento(t *testing.T) {
	h, _, _ := setupFreteJadlog(t)
	a, emailA := h.empresa("Frete Jadlog MCP A")
	b, _ := h.empresa("Frete Jadlog MCP B")
	completo, _ := prepararFrete(t, h, a, emailA)
	idA := conectarJadlog(t, a, "sandbox")

	s := h.sessaoMCP(t, a)
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "cotar_frete", Arguments: map[string]any{"cep_destino": "20040-020", "itens": []map[string]any{{"item_id": completo, "quantidade": "1"}}}})
	if err != nil || res.IsError {
		t.Fatalf("cotar_frete: %v %+v", err, res)
	}
	b2, _ := json.Marshal(res)
	for _, quero := range []string{`provedor_nome`, `Jadlog`, `.Package`} {
		if !strings.Contains(string(b2), quero) {
			t.Fatalf("o MCP deveria trazer %q: %s", quero, b2)
		}
	}
	if strings.Contains(string(b2), "e2e-jadlog-token") {
		t.Fatal("o MCP vazou o token")
	}
	// as chaves ficam cifradas no banco, nunca em claro
	if contar(t, h, `SELECT count(*) FROM integracoes_credenciais WHERE conexao_id = $1 AND position('e2e-jadlog-token'::bytea in cifrado) > 0`, idA) != 0 {
		t.Fatal("o token está em claro no banco")
	}
	if contar(t, h, `SELECT count(*) FROM integracoes_credenciais WHERE conexao_id = $1`, idA) != 4 {
		t.Fatal("deveria guardar os quatro campos")
	}
	// a empresa B não usa a conexão da A, não a configura e não a vê
	r := b.do("POST", "/v1/vendas/frete/cotar", map[string]any{"cep_destino": "20040020", "pacote": map[string]any{"peso_kg": "1", "largura_cm": "10", "altura_cm": "10", "comprimento_cm": "10"}})
	expect(t, r, 409)
	expect(t, b.do("PUT", "/v1/integracoes/conexoes/"+idA+"/config", map[string]any{"config": map[string]any{"modalidades": []map[string]any{{"codigo": "3"}}}}), 404)
	if cartaoInteg(t, b, "jadlog")["conexoes"].(float64) != 0 {
		t.Fatal("B viu a conexão da A")
	}
	expect(t, h.anon().do("PUT", "/v1/integracoes/conexoes/"+idA+"/config", map[string]any{"config": map[string]any{}}), 401)
}
