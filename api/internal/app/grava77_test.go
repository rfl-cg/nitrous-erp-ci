package app_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/platform/mail"
)

// GRAVA-77: o toque repetido ou a resposta perdida não cadastram uma segunda nota, campanha ou promoção e não enviam o e-mail
// da venda duas vezes. Os números de nota seguem sem salto.

// mesmaResposta confere que a segunda chamada devolveu a resposta guardada da primeira.
func mesmaResposta(t *testing.T, status int, primeira, segunda resp) {
	t.Helper()
	expect(t, primeira, status)
	expect(t, segunda, status)
	if primeira.M()["id"] != segunda.M()["id"] || segunda.Header.Get("Idempotent-Replayed") != "true" || primeira.Header.Get("Idempotent-Replayed") != "" {
		t.Fatalf("a repetição não devolveu o original: %s | %s", primeira.Body, segunda.Body)
	}
}

// ambas dispara a mesma chamada duas vezes ao mesmo tempo: só o 2xx e o 409 («em andamento») são aceitos.
func ambas(t *testing.T, chamar func() resp) {
	t.Helper()
	var wg sync.WaitGroup
	rs := make([]resp, 2)
	for i := range rs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rs[i] = chamar()
		}()
	}
	wg.Wait()
	ok := 0
	for _, r := range rs {
		switch {
		case r.Status < 300:
			ok++
		case r.Status != 409:
			t.Fatalf("envio simultâneo: %d %s", r.Status, r.Body)
		}
	}
	if ok == 0 {
		t.Fatalf("nenhum dos envios simultâneos gravou: %s | %s", rs[0].Body, rs[1].Body)
	}
}

// repetidaMCP chama a ferramenta duas vezes com a mesma chave e depois com outro conteúdo, que é recusado.
func repetidaMCP(t *testing.T, h *harness, c *client, ferramenta string, args, outro map[string]any) {
	t.Helper()
	s := h.sessaoMCP(t, c, "mcp:read", "mcp:write")
	for range 2 {
		if res, recusou := chamarOuRecusa(s, ferramenta, args); recusou {
			t.Fatalf("%s: %s", ferramenta, textoMCP(res))
		}
	}
	if res, recusou := chamarOuRecusa(s, ferramenta, outro); !recusou {
		t.Fatalf("%s: a mesma chave com outro conteúdo é recusada: %s", ferramenta, textoMCP(res))
	}
}

func TestNotaFiscalRepetidaNaoReservaOutroNumero(t *testing.T) {
	h := setup(t)
	a, emailA := h.empresa("Nota Repetida A")
	b, emailB := h.empresa("Nota Repetida B")
	xa, xb := montarFiscal(t, a), montarFiscal(t, b)
	notas := func(email string, modelo int) int {
		return contar(t, h, `SELECT count(*) FROM notas_fiscais WHERE tenant_id = $1 AND modelo = $2`, tenantDe(t, h, email), modelo)
	}
	maior := func(email string, modelo int) int {
		return contar(t, h, `SELECT coalesce(max(numero), 0) FROM notas_fiscais WHERE tenant_id = $1 AND modelo = $2`, tenantDe(t, h, email), modelo)
	}

	for _, m := range []struct {
		rota   string
		modelo int
	}{{"/v1/fiscal/nfe", 55}, {"/v1/fiscal/nfce", 65}} {
		corpo := func(x cenarioFiscal, qtd string) map[string]any {
			return notaBody(x, "Venda de mercadoria", destCompleto, qtd, "20,00")
		}
		chave := "nota-" + m.rota[len("/v1/fiscal/"):] + "-0001"
		r1 := a.doChave("POST", m.rota, chave, corpo(xa, "3"))
		mesmaResposta(t, 201, r1, a.doChave("POST", m.rota, chave, corpo(xa, "3")))
		expect(t, a.doChave("POST", m.rota, chave, corpo(xa, "4")), 422)
		if notas(emailA, m.modelo) != 1 || maior(emailA, m.modelo) != 1 {
			t.Fatalf("%s: a repetição criou outra nota: %d notas, maior número %d", m.rota, notas(emailA, m.modelo), maior(emailA, m.modelo))
		}
		// a mesma chave em outra empresa é a nota dela
		propria(t, r1, b.doChave("POST", m.rota, chave, corpo(xb, "3")))
		if notas(emailB, m.modelo) != 1 || notas(emailA, m.modelo) != 1 {
			t.Fatalf("%s: as empresas não ficaram isoladas", m.rota)
		}
		ambas(t, func() resp { return a.doChave("POST", m.rota, chave+"-b", corpo(xa, "1")) })
		// sem salto nem repetição na numeração
		if notas(emailA, m.modelo) != 2 || maior(emailA, m.modelo) != 2 {
			t.Fatalf("%s: dois toques ao mesmo tempo: %d notas, maior número %d", m.rota, notas(emailA, m.modelo), maior(emailA, m.modelo))
		}
	}

	args := func(qtd string) map[string]any {
		return map[string]any{"modelo": 55, "nota": notaBody(xa, "Venda de mercadoria", destCompleto, qtd, "20,00"), "idempotency_key": "nota-mcp-0001"}
	}
	// a classe fiscal vem bloqueada para agentes: a empresa libera
	regrasMCP(t, a, true, map[string]string{"fiscal": "liberar"})
	repetidaMCP(t, h, a, "criar_nota_fiscal", args("3"), args("5"))
	if notas(emailA, 55) != 3 || maior(emailA, 55) != 3 {
		t.Fatalf("MCP: %d notas, maior número %d", notas(emailA, 55), maior(emailA, 55))
	}
}

func TestNotaDeServicoRepetidaNaoReservaOutroNumero(t *testing.T) {
	h := setup(t)
	a, emailA := h.empresa("Servico Repetido A")
	b, emailB := h.empresa("Servico Repetido B")
	xa, xb := montarNFSe(t, a), montarNFSe(t, b)
	notas := func(email string) int {
		return contar(t, h, `SELECT count(*) FROM notas_servico WHERE tenant_id = $1`, tenantDe(t, h, email))
	}
	corpo := func(x cenarioFiscal, valor string) map[string]any {
		return notaServicoBody(x, map[string]any{"valor_servicos": valor})
	}

	r1 := a.doChave("POST", "/v1/fiscal/nfse", "nfse-0001", corpo(xa, "100.00"))
	mesmaResposta(t, 201, r1, a.doChave("POST", "/v1/fiscal/nfse", "nfse-0001", corpo(xa, "100.00")))
	expect(t, a.doChave("POST", "/v1/fiscal/nfse", "nfse-0001", corpo(xa, "200.00")), 422)
	propria(t, r1, b.doChave("POST", "/v1/fiscal/nfse", "nfse-0001", corpo(xb, "100.00")))
	ambas(t, func() resp { return a.doChave("POST", "/v1/fiscal/nfse", "nfse-0002", corpo(xa, "50.00")) })
	if notas(emailA) != 2 || notas(emailB) != 1 {
		t.Fatalf("notas de serviço: A %d, B %d", notas(emailA), notas(emailB))
	}

	args := func(valor string) map[string]any {
		m := corpo(xa, valor)
		m["idempotency_key"] = "nfse-mcp-0001"
		return m
	}
	// a classe fiscal vem bloqueada para agentes: a empresa libera
	regrasMCP(t, a, true, map[string]string{"fiscal": "liberar"})
	repetidaMCP(t, h, a, "criar_nota_servico", args("70.00"), args("80.00"))
	if notas(emailA) != 3 {
		t.Fatalf("MCP: %d notas de serviço", notas(emailA))
	}
}

func TestCampanhaEPromocaoRepetidasNaoDuplicam(t *testing.T) {
	h := setup(t)
	a, emailA := h.empresa("Campanha Repetida A")
	b, emailB := h.empresa("Campanha Repetida B")
	quantas := func(tabela, email string) int {
		return contar(t, h, `SELECT count(*) FROM `+tabela+` WHERE tenant_id = $1`, tenantDe(t, h, email))
	}
	roi := func(nome string) map[string]any {
		return map[string]any{"nome": nome, "canal": "Instagram", "inicio": "2026-11-29", "fim": "2026-11-30", "ativo": true,
			"observacoes": "", "custos": []map[string]any{{"data": "2026-11-29", "descricao": "Anúncio", "valor": "4.00"}}}
	}
	promo := func(nome string) map[string]any {
		return map[string]any{"nome": nome, "assunto": "Um presente para você", "combinar": "e", "condicoes": []any{},
			"blocos": []any{map[string]any{"tipo": "texto", "texto": "Olá!"}}}
	}

	for _, caso := range []struct {
		rota, tabela, ferramenta, chave string
		corpo                           func(string) map[string]any
	}{
		{"/v1/marketing/campanhas-roi", "roi_campanhas", "salvar_campanha_marketing", "roi", roi},
		{"/v1/marketing/campanhas", "mk_campanhas", "criar_rascunho_promocao", "promo", promo},
	} {
		r1 := a.doChave("POST", caso.rota, caso.chave+"-0001", caso.corpo("Aniversário"))
		mesmaResposta(t, 200, r1, a.doChave("POST", caso.rota, caso.chave+"-0001", caso.corpo("Aniversário")))
		expect(t, a.doChave("POST", caso.rota, caso.chave+"-0001", caso.corpo("Outra")), 422)
		r2 := b.doChave("POST", caso.rota, caso.chave+"-0001", caso.corpo("Aniversário"))
		expect(t, r2, 200)
		if r2.Header.Get("Idempotent-Replayed") != "" || r2.M()["id"] == r1.M()["id"] {
			t.Fatalf("%s: a chave de outra empresa foi reaproveitada: %s", caso.rota, r2.Body)
		}
		ambas(t, func() resp { return a.doChave("POST", caso.rota, caso.chave+"-0002", caso.corpo("Natal")) })
		if quantas(caso.tabela, emailA) != 2 || quantas(caso.tabela, emailB) != 1 {
			t.Fatalf("%s: A %d, B %d", caso.rota, quantas(caso.tabela, emailA), quantas(caso.tabela, emailB))
		}

		args, outro := caso.corpo("Agente"), caso.corpo("Agente 2")
		args["idempotency_key"], outro["idempotency_key"] = caso.chave+"-mcp-0001", caso.chave+"-mcp-0001"
		repetidaMCP(t, h, a, caso.ferramenta, args, outro)
		if quantas(caso.tabela, emailA) != 3 {
			t.Fatalf("%s pelo MCP: %d", caso.ferramenta, quantas(caso.tabela, emailA))
		}
	}
}

func TestEnvioDaVendaPorEmailNaoSeRepete(t *testing.T) {
	h := setup(t)
	a, emailA := h.empresa("Envio Repetido A")
	b, _ := h.empresa("Envio Repetido B")
	memoria := h.app.Mail.(*mail.Memoria)
	const para = "cliente.envio@nitrous.test"
	recebidos := func() (n int) {
		for _, m := range memoria.Todas() {
			if m.Para == para {
				n++
			}
		}
		return n
	}
	orcamento := func(c *client) string {
		x := montarVendas(t, c)
		r := c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	idA, idB := orcamento(a), orcamento(b)
	corpo := func(id, destino string) map[string]any { return map[string]any{"ids": []string{id}, "para": destino} }
	enviar := func(c *client, chave, id string) resp {
		return c.doChave("POST", "/v1/orcamentos/enviar", chave, corpo(id, para))
	}
	historico := func() int {
		return contar(t, h, `SELECT count(*) FROM pedido_envios WHERE pedido_id = $1`, idA)
	}

	r1 := enviar(a, "envio-0001", idA)
	expect(t, r1, 200)
	r2 := enviar(a, "envio-0001", idA)
	expect(t, r2, 200)
	if r2.M()["enviados"] != float64(1) || r2.Header.Get("Idempotent-Replayed") != "true" || recebidos() != 1 || historico() != 1 {
		t.Fatalf("a repetição enviou de novo: %s, %d e-mails, %d no histórico", r2.Body, recebidos(), historico())
	}
	expect(t, a.doChave("POST", "/v1/orcamentos/enviar", "envio-0001", corpo(idA, "outra.pessoa@nitrous.test")), 422)
	expect(t, enviar(b, "envio-0001", idB), 200)
	if recebidos() != 2 {
		t.Fatalf("a chave é por empresa: %d e-mails", recebidos())
	}
	ambas(t, func() resp { return enviar(a, "envio-0002", idA) })
	if recebidos() != 3 || historico() != 2 {
		t.Fatalf("dois toques ao mesmo tempo: %d e-mails, %d no histórico", recebidos(), historico())
	}

	// O servidor parou entre reservar e gravar o histórico: dentro do prazo a repetição pede para aguardar; depois, avisa que não há
	// confirmação. Em nenhum dos casos envia de novo.
	if _, err := h.db.Sys.Exec(context.Background(), `DELETE FROM pedido_envios WHERE pedido_id = $1`, idA); err != nil {
		t.Fatal(err)
	}
	expect(t, enviar(a, "envio-0001", idA), 409)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE chaves_idempotencia
		SET resposta = convert_to(jsonb_set(convert_from(resposta, 'UTF8')::jsonb, '{em}', '"2026-01-01T00:00:00Z"')::text, 'UTF8')
		WHERE tenant_id = $1 AND chave = 'envio-0001'`, tenantDe(t, h, emailA)); err != nil {
		t.Fatal(err)
	}
	r := enviar(a, "envio-0001", idA)
	expect(t, r, 200)
	if r.M()["enviados"] != float64(0) || !strings.Contains(string(r.Body), "sem confirmação") || recebidos() != 3 {
		t.Fatalf("envio sem confirmação: %s, %d e-mails", r.Body, recebidos())
	}

	// MCP: o agente pede, a pessoa aprova; dois pedidos com a mesma chave enviam um e-mail só
	ag, _ := novoAgente(t, h, a, "Agente envio repetido")
	args := map[string]any{"etapa": "orcamento", "ids": []string{idA}, "para": para, "idempotency_key": "envio-mcp-0001"}
	primeiro := pendenteDe(t, ag.chama("enviar_pedidos", args))
	segundo := pendenteDe(t, ag.chama("enviar_pedidos", args))
	aprovarPedidoMCP(t, a, primeiro)
	if segundo != primeiro {
		aprovarPedidoMCP(t, a, segundo)
	}
	if recebidos() != 4 {
		t.Fatalf("a mesma chave pelo MCP enviou de novo: %d e-mails", recebidos())
	}
}

// A carta sem resposta da SEFAZ fica «pendente» nas duas listas (é o que a tela mostra como aguardando confirmação), nunca recusada.
func TestCartaSemRespostaDaSefazFicaPendente(t *testing.T) {
	f := novoRoteiro()
	f.cartaFn = func(fiscal.Evento) (fiscal.Retorno, error) {
		return fiscal.Retorno{}, errors.New("tempo esgotado aguardando a SEFAZ")
	}
	_, c, x := cenarioEmissao(t, "Mercado Carta Pendente", comRoteiro(f), false)
	id := novaNFe(t, c, x, nil)["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 200)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/carta-correcao", map[string]any{"texto": "Corrige o endereço de entrega"}), 409)
	for _, rota := range []string{"/v1/fiscal/nfe/" + id + "/cartas", "/v1/fiscal/nfe-cartas"} {
		r := c.do("GET", rota, nil)
		expect(t, r, 200)
		if !strings.Contains(string(r.Body), `"status":"pendente"`) || strings.Contains(string(r.Body), `"status":"rejeitado"`) {
			t.Fatalf("%s: %s", rota, r.Body)
		}
	}
}
