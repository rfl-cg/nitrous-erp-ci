package app_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/integracoes/correios"
	"nitrous/api/internal/integracoes/melhorenvio"
	"nitrous/api/internal/platform/config"
)

// CON-03a: frete com vários provedores (Melhor Envio e Correios). Cotação em paralelo com prazo, ordem por preço e depois prazo,
// um provedor fora do ar ou lento vira aviso sem derrubar o outro, serviços dos Correios configuráveis por conexão, credenciais
// que nunca vazam e isolamento entre empresas. Os dois provedores são falsos em HTTP de verdade; nada chama a rede.

func setupFrete2(t *testing.T) (*harness, *melhorenvio.Falso, *correios.Falso) {
	t.Helper()
	me := melhorenvio.NovoFalso("me-client", "me-secret")
	meSrv := httptest.NewServer(me)
	t.Cleanup(meSrv.Close)
	co := correios.NovoFalso()
	coSrv := httptest.NewServer(co)
	t.Cleanup(coSrv.Close)
	h := setupCfg(t, func(c *config.Config) {
		c.PublicURL, c.AppURL = "https://api.nitrous.test", "https://app.nitrous.test"
		c.MEClientID, c.MEClientSecret, c.MEAPIURL, c.MEAuthURL = "me-client", "me-secret", meSrv.URL, meSrv.URL
		c.CorreiosAPIURL = coSrv.URL
	})
	return h, me, co
}

var camposCorreios = map[string]any{"usuario": "e2e-correios", "codigo_acesso": "e2e-codigo-acesso", "cartao_postagem": "0067599079", "contrato": "9912345678", "dr": "10"}

func conectarCorreios(t *testing.T, c *client, ambiente string) string {
	t.Helper()
	r := c.do("POST", "/v1/integracoes/provedores/correios/conexoes", map[string]any{"ambiente": ambiente, "campos": camposCorreios})
	expect(t, r, 200)
	return r.M()["id"].(string)
}

type opFrete struct {
	Provedor     string `json:"provedor"`
	ProvedorNome string `json:"provedor_nome"`
	Servico      string `json:"servico"`
	Valor        string `json:"valor"`
	Prazo        string `json:"prazo"`
	Disponivel   bool   `json:"disponivel"`
	Erro         string `json:"erro"`
}

type cotFrete struct {
	Provedor string    `json:"provedor"`
	Ambiente string    `json:"ambiente"`
	Opcoes   []opFrete `json:"opcoes"`
	Avisos   []string  `json:"avisos"`
}

func cotar2(t *testing.T, c *client, destino, itemID, qtd string) (resp, cotFrete) {
	t.Helper()
	r := c.do("POST", "/v1/vendas/frete/cotar", map[string]any{"cep_destino": destino, "itens": []map[string]any{{"item_id": itemID, "quantidade": qtd}}})
	var out cotFrete
	if r.Status == 200 {
		r.JSON(&out)
	}
	return r, out
}

func TestFreteDoisProvedoresOrdenaPorPrecoEPrazo(t *testing.T) {
	h, _, co := setupFrete2(t)
	c, email := h.empresa("Frete Dois")
	completo, _ := prepararFrete(t, h, c, email)

	// só o Melhor Envio conectado: a tela e a resposta são as de sempre (um provedor, sem aviso)
	conectarOAuthCentral(t, h, c, "me", "melhorenvio", "sandbox")
	r, out := cotar2(t, c, "20040-020", completo, "2")
	expect(t, r, 200)
	if out.Provedor != "me" || len(out.Opcoes) != 3 || len(out.Avisos) != 0 || co.Contagem("token") != 0 {
		t.Fatalf("só ME: %s", r.Body)
	}
	for _, o := range out.Opcoes {
		if o.Provedor != "me" || o.ProvedorNome != "Melhor Envio" {
			t.Fatalf("cada opção diz quem cotou: %+v", o)
		}
	}

	// com os Correios conectados também: 3 kg (2 × 1,5): ME PAC 32,40, Jadlog 39,00, SEDEX 53,50; Correios PAC 16,40 + 9,60 por
	// objeto de 1,5 kg ×2 = 2 × (16,40 + 4,80) = 42,40; SEDEX 2 × (29,80 + 9,15) = 77,90
	conectarCorreios(t, c, "sandbox")
	r, out = cotar2(t, c, "20040-020", completo, "2")
	expect(t, r, 200)
	var ordem []string
	for _, o := range out.Opcoes {
		ordem = append(ordem, o.Provedor+":"+o.Servico+":"+o.Valor)
	}
	want := "me:PAC:32.40 me:.Package:39.00 correios:PAC:42.40 me:SEDEX:53.50 correios:SEDEX:77.90"
	if strings.Join(ordem, " ") != want || out.Provedor != "me,correios" || len(out.Avisos) != 0 {
		t.Fatalf("ordem: %v (provedor %q, avisos %v)", ordem, out.Provedor, out.Avisos)
	}
	for _, o := range out.Opcoes {
		if o.Provedor == "correios" && (o.ProvedorNome != "Correios" || !o.Disponivel || o.Prazo == "") {
			t.Fatalf("opção dos Correios: %+v", o)
		}
	}
	// os pedidos aos Correios levaram contrato, DR e peso em gramas
	itens := co.UltimoPreco["parametrosProduto"].([]any)
	it := itens[0].(map[string]any)
	if it["nuContrato"] != "9912345678" || it["psObjeto"] != "1500" || len(itens) != 4 { // 2 serviços × 2 unidades
		t.Fatalf("pedido aos Correios: %v", co.UltimoPreco)
	}
	// destino sem atendimento nos Correios: o serviço vem no fim, marcado
	r, out = cotar2(t, c, "99999-000", completo, "1")
	expect(t, r, 200)
	nd := 0
	for _, o := range out.Opcoes {
		if !o.Disponivel {
			nd++
		}
	}
	if nd != 3 || out.Opcoes[len(out.Opcoes)-1].Disponivel {
		t.Fatalf("indisponíveis no fim: %s", r.Body)
	}
}

func TestFreteUmProvedorForaDoArNaoDerrubaOOutro(t *testing.T) {
	h, me, co := setupFrete2(t)
	c, email := h.empresa("Frete Falha")
	completo, _ := prepararFrete(t, h, c, email)
	conectarOAuthCentral(t, h, c, "me", "melhorenvio", "producao")
	idCo := conectarCorreios(t, c, "producao")

	// Correios fora do ar: o Melhor Envio responde e a tela recebe o aviso
	co.DefinirFalha(503)
	r, out := cotar2(t, c, "20040-020", completo, "1")
	expect(t, r, 200)
	if len(out.Opcoes) != 3 || out.Provedor != "me" || len(out.Avisos) != 1 || !strings.Contains(out.Avisos[0], "Correios") {
		t.Fatalf("Correios fora do ar: %s", r.Body)
	}
	co.DefinirFalha(0)

	// Melhor Envio fora do ar: só os Correios
	me.Falha = 503
	r, out = cotar2(t, c, "20040-021", completo, "1")
	expect(t, r, 200)
	if len(out.Opcoes) != 2 || out.Provedor != "correios" || len(out.Avisos) != 1 || !strings.Contains(out.Avisos[0], "Melhor Envio") {
		t.Fatalf("ME fora do ar: %s", r.Body)
	}
	// os dois fora do ar: erro claro
	co.DefinirFalha(503)
	r, _ = cotar2(t, c, "20040-022", completo, "1")
	expect(t, r, 409)
	co.DefinirFalha(0)
	me.Falha = 0

	// um provedor lento: passado o prazo, segue com quem respondeu
	h.app.Frete.ComPrazo(600 * time.Millisecond)
	co.DefinirAtraso(5 * time.Second)
	ini := time.Now()
	r, out = cotar2(t, c, "20040-023", completo, "1")
	expect(t, r, 200)
	if time.Since(ini) > 3*time.Second || len(out.Opcoes) != 3 || len(out.Avisos) != 1 || !strings.Contains(out.Avisos[0], "excedeu o tempo de resposta") {
		t.Fatalf("provedor lento (%v): %s", time.Since(ini), r.Body)
	}
	co.DefinirAtraso(0)
	if cartaoInteg(t, c, "correios")["estado"] != "conectada" {
		t.Fatal("indisponibilidade não derruba a conexão")
	}

	// credencial vencida nos Correios: avisa para reconectar e marca a conexão; o Melhor Envio segue
	if _, err := h.db.Sys.Exec(context.Background(), `DELETE FROM integracoes_credenciais WHERE conexao_id = $1 AND campo = 'codigo_acesso'`, idCo); err != nil {
		t.Fatal(err)
	}
	r, out = cotar2(t, c, "20040-024", completo, "1")
	expect(t, r, 200)
	if len(out.Avisos) != 1 || out.Provedor != "me" {
		t.Fatalf("credencial dos Correios: %s", r.Body)
	}
	if cartaoInteg(t, c, "correios")["estado"] != "erro" {
		t.Fatal("o cartão dos Correios deveria pedir atenção")
	}
}

func TestFreteSoCorreiosConectadosEServicosConfiguraveis(t *testing.T) {
	h, _, co := setupFrete2(t)
	c, email := h.empresa("Frete Correios")
	completo, _ := prepararFrete(t, h, c, email)
	// sem nenhum provedor conectado: o convite é o do Melhor Envio, como sempre
	r, _ := cotar2(t, c, "20040-020", completo, "1")
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "/problemas/frete-conexao") {
		t.Fatalf("sem conexão: %s", r.Body)
	}
	id := conectarCorreios(t, c, "producao")
	r, out := cotar2(t, c, "20040-020", completo, "1")
	expect(t, r, 200)
	// 1,5 kg: PAC 16,40 + 4,80 = 21,20 em 5 dias; SEDEX 29,80 + 9,15 = 38,95 em 2 dias
	if len(out.Opcoes) != 2 || out.Opcoes[0].Servico != "PAC" || out.Opcoes[0].Valor != "21.20" || out.Opcoes[0].Prazo != "5 dias úteis" || out.Opcoes[1].Valor != "38.95" || out.Opcoes[1].Prazo != "2 dias úteis" {
		t.Fatalf("Correios: %s", r.Body)
	}

	// o detalhe da integração traz os serviços configurados da conexão (nunca credencial)
	det := c.do("GET", "/v1/integracoes/provedores/correios", nil)
	expect(t, det, 200)
	for _, proibido := range []string{"e2e-codigo-acesso", "COR-TOK", "9912345678"} {
		if strings.Contains(string(det.Body), proibido) {
			t.Fatalf("o detalhe vazou %q: %s", proibido, det.Body)
		}
	}

	// serviços: PAC e um do contrato; SEDEX sai
	cfg := map[string]any{"servicos": []map[string]any{{"codigo": "03298", "nome": "PAC"}, {"codigo": "03050", "nome": "Contrato Expresso"}}}
	expect(t, c.do("PUT", "/v1/integracoes/conexoes/"+id+"/config", map[string]any{"config": cfg}), 200)
	r, out = cotar2(t, c, "20040-020", completo, "1")
	expect(t, r, 200)
	if len(out.Opcoes) != 2 || out.Opcoes[1].Servico != "Contrato Expresso" || out.Opcoes[1].Valor != "27.00" { // 21,00 + 4,00 × 1,5
		t.Fatalf("serviços configurados: %s", r.Body)
	}
	var d struct {
		Lista []struct {
			Config map[string]any `json:"config"`
		} `json:"conexoes_lista"`
	}
	c.do("GET", "/v1/integracoes/provedores/correios", nil).JSON(&d)
	if len(d.Lista) != 1 || d.Lista[0].Config["servicos"] == nil {
		t.Fatalf("o detalhe traz a configuração: %v", d)
	}
	// validações
	expect(t, c.do("PUT", "/v1/integracoes/conexoes/"+id+"/config", map[string]any{"config": map[string]any{"servicos": []any{}}}), 422)
	expect(t, c.do("PUT", "/v1/integracoes/conexoes/"+id+"/config", map[string]any{"config": map[string]any{"servicos": []map[string]any{{"codigo": "ab"}}}}), 422)
	// cotação em cache: a mesma consulta não vai de novo aos Correios
	antes := co.Contagem("preco")
	cotar2(t, c, "20040-020", completo, "1")
	if co.Contagem("preco") != antes {
		t.Fatalf("a mesma cotação deveria vir do cache curto: %d -> %d", antes, co.Contagem("preco"))
	}
	// o acesso errado é recusado e nada é gravado
	r = c.do("POST", "/v1/integracoes/provedores/correios/conexoes", map[string]any{"ambiente": "producao", "campos": map[string]any{"usuario": "e2e-correios", "codigo_acesso": "errado-segredo-123", "cartao_postagem": "0067599079"}})
	expect(t, r, 422)
	if strings.Contains(string(r.Body), "errado-segredo-123") {
		t.Fatalf("a recusa vazou o código: %s", r.Body)
	}
}

func TestFreteMCPDizOProvedorEIsolamento(t *testing.T) {
	h, _, _ := setupFrete2(t)
	a, emailA := h.empresa("Frete MCP A")
	b, _ := h.empresa("Frete MCP B")
	completo, _ := prepararFrete(t, h, a, emailA)
	conectarOAuthCentral(t, h, a, "me", "melhorenvio", "sandbox")
	idA := conectarCorreios(t, a, "sandbox")

	s := h.sessaoMCP(t, a)
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "cotar_frete", Arguments: map[string]any{"cep_destino": "20040-020", "itens": []map[string]any{{"item_id": completo, "quantidade": "1"}}}})
	if err != nil || res.IsError {
		t.Fatalf("cotar_frete: %v %+v", err, res)
	}
	b2, _ := json.Marshal(res)
	for _, quero := range []string{`provedor_nome`, `Correios`, `Melhor Envio`} {
		if !strings.Contains(string(b2), quero) {
			t.Fatalf("o MCP deveria trazer %q: %s", quero, b2)
		}
	}
	for _, proibido := range []string{"e2e-codigo-acesso", "COR-TOK", "ME-ACC"} {
		if strings.Contains(string(b2), proibido) {
			t.Fatalf("o MCP vazou %q", proibido)
		}
	}

	// as chaves ficam cifradas no banco, nunca em claro
	if contar(t, h, `SELECT count(*) FROM integracoes_credenciais WHERE conexao_id = $1 AND position('e2e-codigo-acesso'::bytea in cifrado) > 0`, idA) != 0 {
		t.Fatal("o código de acesso está em claro no banco")
	}
	if contar(t, h, `SELECT count(*) FROM integracoes_credenciais WHERE conexao_id = $1`, idA) != 5 {
		t.Fatal("deveria guardar os cinco campos")
	}
	// a empresa B não usa a conexão da A, não a configura e não a vê
	r := b.do("POST", "/v1/vendas/frete/cotar", map[string]any{"cep_destino": "20040020", "pacote": map[string]any{"peso_kg": "1", "largura_cm": "10", "altura_cm": "10", "comprimento_cm": "10"}})
	expect(t, r, 409)
	expect(t, b.do("PUT", "/v1/integracoes/conexoes/"+idA+"/config", map[string]any{"config": map[string]any{"servicos": []map[string]any{{"codigo": "03298"}}}}), 404)
	if cartaoInteg(t, b, "correios")["conexoes"].(float64) != 0 {
		t.Fatal("B viu a conexão da A")
	}
	// sem a permissão de configurar, não configura
	expect(t, h.anon().do("PUT", "/v1/integracoes/conexoes/"+idA+"/config", map[string]any{"config": map[string]any{}}), 401)
}
