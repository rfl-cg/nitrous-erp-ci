package app_test

import (
	"context"
	"errors"
	"fmt"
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
	var clienteA, itemA string
	orcamento := func(c *client) string {
		x := montarVendas(t, c)
		if c == a {
			clienteA, itemA = x.cliente, x.arroz
		}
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

	// O histórico parou de avançar no meio: com o último registro recente o envio ainda está em andamento, mesmo reservado há tempo;
	// sem registro novo além da janela, a repetição informa o que ficou sem confirmação.
	sql := func(consulta string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(context.Background(), consulta, args...); err != nil {
			t.Fatal(err)
		}
	}
	reservadoHa := func(chave, quanto string) {
		t.Helper()
		sql(`UPDATE chaves_idempotencia SET resposta = convert_to(jsonb_set(convert_from(resposta, 'UTF8')::jsonb, '{em}',
			to_jsonb(now() - $3::interval))::text, 'UTF8') WHERE tenant_id = $1 AND chave = $2`, tenantDe(t, h, emailA), chave, quanto)
	}
	lote := func() []string {
		t.Helper()
		var ids []string
		for range 2 {
			r := a.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": clienteA, "data": "2026-11-29",
				"itens": []map[string]any{{"item_id": itemA, "quantidade": "1"}}})
			expect(t, r, 201)
			ids = append(ids, r.M()["id"].(string))
		}
		return ids
	}
	sql(`UPDATE pessoas SET email = $2 WHERE id = $1`, clienteA, para)
	dois := lote()
	enviarDois := func() resp {
		return a.doChave("POST", "/v1/orcamentos/enviar", "envio-0003", map[string]any{"ids": dois})
	}
	primeiro := enviarDois()
	expect(t, primeiro, 200)
	sql(`DELETE FROM pedido_envios WHERE pedido_id = $1`, dois[1])
	reservadoHa("envio-0003", "1 hour")
	expect(t, enviarDois(), 409)
	sql(`UPDATE pedido_envios SET created_at = now() - interval '3 minutes' WHERE pedido_id = $1`, dois[0])
	r = enviarDois()
	expect(t, r, 200)
	if r.M()["enviados"] != float64(1) || strings.Count(string(r.Body), "sem confirmação") != 1 || recebidos() != 5 {
		t.Fatalf("lote interrompido: %s, %d e-mails", r.Body, recebidos())
	}
	// o registro falhou já na primeira mensagem: passada a janela curta, a resposta é verdadeira
	sql(`DELETE FROM pedido_envios WHERE pedido_id = $1`, dois[0])
	reservadoHa("envio-0003", "130 seconds")
	r = enviarDois()
	expect(t, r, 200)
	if r.M()["enviados"] != float64(0) || strings.Count(string(r.Body), "sem confirmação") != 2 || recebidos() != 5 {
		t.Fatalf("registro perdido: %s, %d e-mails", r.Body, recebidos())
	}

	// O token do link não fica em claro na chave, a repetição devolve o mesmo link e o endereço é o que recebeu a mensagem, mesmo
	// depois de o cadastro mudar.
	um := lote()[0]
	original := a.doChave("POST", "/v1/orcamentos/enviar", "envio-0004", map[string]any{"ids": []string{um}})
	expect(t, original, 200)
	link, _ := original.M()["link"].(string)
	token := link[strings.LastIndex(link, "/")+1:]
	if token == "" || original.M()["destino"] != para {
		t.Fatalf("resposta do envio: %s", original.Body)
	}
	if n := contar(t, h, `SELECT count(*) FROM chaves_idempotencia WHERE tenant_id = $1 AND position($2 in convert_from(resposta, 'UTF8')) > 0`,
		tenantDe(t, h, emailA), token); n != 0 {
		t.Fatal("o token do link foi guardado em claro")
	}
	sql(`UPDATE pessoas SET email = 'novo.endereco@nitrous.test' WHERE id = $1`, clienteA)
	repetida := a.doChave("POST", "/v1/orcamentos/enviar", "envio-0004", map[string]any{"ids": []string{um}})
	expect(t, repetida, 200)
	if repetida.M()["destino"] != para || repetida.M()["link"] != link || recebidos() != 6 {
		t.Fatalf("repetição: %s, %d e-mails", repetida.Body, recebidos())
	}
	sql(`UPDATE pessoas SET email = $2 WHERE id = $1`, clienteA, para)

	// MCP: pedido aprovado, repetido com a mesma chave e aprovado de novo pela mesma pessoa: um e-mail só. Vale com a repetição
	// criando outro pedido (antes do GRAVA-76) ou devolvendo o aprovado (depois; por isso o aprovado é envelhecido em 25 horas).
	ag, _ := novoAgente(t, h, a, "Agente envio repetido")
	args := map[string]any{"etapa": "orcamento", "ids": []string{idA}, "para": para, "idempotency_key": "envio-mcp-0001"}
	p1 := pendenteDe(t, ag.chama("enviar_pedidos", args))
	aprovarPedidoMCP(t, a, p1)
	if recebidos() != 7 {
		t.Fatalf("o envio aprovado não saiu: %d e-mails", recebidos())
	}
	sql(`UPDATE mcp_aprovacoes SET decidida_em = now() - interval '25 hours' WHERE id = $1`, p1)
	p2 := pendenteDe(t, ag.chama("enviar_pedidos", args))
	aprovarPedidoMCP(t, a, p2)
	if p2 == p1 || recebidos() != 7 {
		t.Fatalf("a mesma chave pelo MCP enviou de novo: %d e-mails", recebidos())
	}
	args["para"] = "outra.pessoa@nitrous.test"
	p3 := pendenteDe(t, ag.chama("enviar_pedidos", args))
	decisao := a.do("POST", "/v1/aprovacoes-mcp/"+p3+"/aprovar", map[string]any{})
	if (decisao.Status < 300 && decisao.M()["estado"] == "aprovada") || recebidos() != 7 {
		t.Fatalf("a mesma chave com outro destinatário é recusada: %s, %d e-mails", decisao.Body, recebidos())
	}
}

// Quem perdeu o acesso à loja do documento entre as duas chamadas não recebe a resposta guardada.
func TestRepeticaoConfereOAcessoAoDocumento(t *testing.T) {
	h := setup(t)
	a, emailA := h.empresa("Acesso Repetido")
	x := montarNFSe(t, a)
	cli := a.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente", "email": "acesso.envio@nitrous.test"})
	expect(t, cli, 201)
	item := a.do("POST", "/v1/produtos", produto(x.b, "Bolo", map[string]any{"valor_venda": "20.00"}))
	expect(t, item, 201)
	// a filial nasce depois dos cadastros, que com duas lojas pediriam a lista de lojas
	filial := a.do("POST", "/v1/lojas", map[string]any{"nome": "Filial", "cnpj": "11222333000181"})
	expect(t, filial, 201)
	outra := filial.M()["id"].(string)
	g := a.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "DuasLojas", "permissoes": []string{"vendas.orcamentos.ver",
		"vendas.orcamentos.criar", "vendas.orcamentos.editar", "fiscal.notas.criar", "fiscal.notas.ver", "fiscal.nfse.criar", "fiscal.nfse.ver"}})
	expect(t, g, 201)
	var me map[string]any
	a.do("GET", "/v1/auth/me", nil).JSON(&me)
	loja := me["loja_atual"].(map[string]any)["id"].(string)
	expect(t, a.do("POST", "/v1/funcionarios", map[string]any{"nome": "Duas Lojas", "email": "duas.lojas@nitrous.test", "lojas": []string{loja, outra},
		"acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-duas-lojas-1"}}), 201)
	// os documentos são da matriz; a sessão da pessoa passa para a filial, que ela continua acessando depois
	l := h.anon().do("POST", "/v1/auth/login?modo=token", map[string]any{"email": "duas.lojas@nitrous.test", "senha": "senha-duas-lojas-1"})
	expect(t, l, 200)
	t2 := h.anon().do("POST", "/v1/auth/refresh?modo=token", map[string]any{"refresh_token": l.M()["refresh_token"], "loja_id": outra})
	expect(t, t2, 200)
	u := &client{h: h, token: t2.M()["access_token"].(string)}

	o := a.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": cli.M()["id"], "data": "2026-11-29",
		"itens": []map[string]any{{"item_id": item.M()["id"], "quantidade": "1"}}})
	expect(t, o, 201)
	nfe := notaBody(x, "Venda de mercadoria", destCompleto, "1", "20,00")
	nfe["loja_id"] = loja
	nfse := notaServicoBody(x, map[string]any{"valor_servicos": "50.00", "loja_id": loja})
	chamadas := []struct {
		rota   string
		corpo  any
		status int
	}{
		{"/v1/orcamentos/enviar", map[string]any{"ids": []any{o.M()["id"]}}, 200},
		{"/v1/fiscal/nfe", nfe, 201},
		{"/v1/fiscal/nfse", nfse, 201},
	}
	for i, c := range chamadas {
		expect(t, u.doChave("POST", c.rota, fmt.Sprintf("acesso-%04d", i), c.corpo), c.status)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `DELETE FROM user_lojas WHERE loja_id = $2 AND tenant_id = $1`, tenantDe(t, h, emailA), loja); err != nil {
		t.Fatal(err)
	}
	for i, c := range chamadas {
		r := u.doChave("POST", c.rota, fmt.Sprintf("acesso-%04d", i), c.corpo)
		if r.Status != 403 && r.Status != 404 {
			t.Fatalf("%s: a repetição respondeu a quem perdeu o acesso: %d %s", c.rota, r.Status, r.Body)
		}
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
