package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/platform/config"
	"nitrous/api/internal/platform/db/dbtest"
)

// ENT-05: acompanhamento do dia e avisos ao cliente («saiu para entrega» e «entregue») pela fila da mensageria.

func (k cenarioEntrega) comTelefone(t *testing.T, h *harness, cliente, tel string) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET telefone = $2 WHERE id = $1`, cliente, tel); err != nil {
		t.Fatal(err)
	}
}

func (k cenarioEntrega) avisos(t *testing.T, saida, entregue bool, texto string) {
	t.Helper()
	expect(t, k.c.do("PUT", "/v1/entregas/acompanhamento/avisos", map[string]any{"saida_ativo": saida, "saida_texto": texto, "entregue_ativo": entregue, "entregue_texto": ""}), 200)
}

func (k cenarioEntrega) canalWhatsApp(t *testing.T, h *harness) {
	t.Helper()
	h.app.MensageriaFake.Reiniciar()
	expect(t, k.c.do("PUT", "/v1/canais-mensagem/whatsapp", map[string]any{"provedor": "fake", "ativo": true, "remetente": "5575900000000", "credenciais": map[string]string{"token": "segredo-do-bot-123"}}), 200)
}

// cargaSaida monta a carga com as vendas e já a faz sair.
func (k cenarioEntrega) cargaComVendas(t *testing.T, vendas ...string) (carga string, paradas []string) {
	t.Helper()
	var ps []map[string]any
	for _, v := range vendas {
		ps = append(ps, map[string]any{"pedido_id": v})
	}
	r := k.c.do("POST", "/v1/entregas", map[string]any{"entregador_id": k.diegoFunc, "paradas": ps})
	expect(t, r, 201)
	carga = r.M()["id"].(string)
	for _, p := range r.M()["paradas"].([]any) {
		paradas = append(paradas, p.(map[string]any)["id"].(string))
	}
	expect(t, k.diego.do("PUT", "/v1/entregas/"+carga+"/separacao", map[string]any{"conferida_papel": true}), 200)
	return carga, paradas
}

// esperarAvisos espera (até 5 s) o aviso de saída, que é enfileirado em segundo plano, chegar a n mensagens.
func esperarAvisos(t *testing.T, h *harness, tipo string, n int, cargas ...string) {
	t.Helper()
	dbtest.Esperar(t, func() bool { total, _ := avisosNaFila(t, h, tipo, cargas...); return total >= n }, 5*time.Second,
		func() string { return "o aviso de " + tipo + " não chegou à fila" }, 100*time.Millisecond)
}

// esperarMarcaSaida espera (até 5 s) o fim do enfileiramento de saída em segundo plano: a marca `aviso_saida_pendente` só é limpa
// depois que o serviço terminou de enfileirar (ou de ver que nada havia a enfileirar: aviso desligado, sem canal, sem telefone). É o
// estado terminal que os testes de «nada saiu» esperam em vez de dormir um tempo fixo (TEST-86).
func (k cenarioEntrega) esperarMarcaSaida(t *testing.T, h *harness, carga string) {
	t.Helper()
	dbtest.Esperar(t, func() bool { return k.marcaSaida(t, h, carga) == "false" }, 5*time.Second,
		func() string { return "a marca do aviso de saída não foi limpa" }, 100*time.Millisecond)
}

func (k cenarioEntrega) marcaSaida(t *testing.T, h *harness, carga string) string {
	t.Helper()
	return k.sql(t, h, `SELECT aviso_saida_pendente::text FROM entregas WHERE id = $1`, carga)
}

func avisosNaFila(t *testing.T, h *harness, tipo string, cargas ...string) (total int, porEstado map[string]int) {
	t.Helper()
	porEstado = map[string]int{}
	rows, err := h.db.Sys.Query(context.Background(), `SELECT estado FROM msg_outbox WHERE origem = $1 AND origem_id IN (SELECT id FROM entrega_paradas WHERE entrega_id::text = ANY($2))`, "entrega_"+tipo, cargas)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var e string
		if err := rows.Scan(&e); err != nil {
			t.Fatal(err)
		}
		porEstado[e]++
		total++
	}
	return total, porEstado
}

func TestEntregasAcompanhamentoDoDia(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas Acompanha")
	ca := k.clienteEm(t, "Cliente A", "Rua Alfa", "Centro", "Salvador")
	cb := k.clienteEm(t, "Cliente B", "Rua Beta", "Centro", "Salvador")
	va, vb := k.vendaPara(t, ca, ""), k.vendaPara(t, cb, "")
	carga, ps := k.cargaComVendas(t, va, vb)

	var a struct {
		Resumo map[string]any
		Cargas []map[string]any
	}
	k.c.do("GET", "/v1/entregas/acompanhamento", nil).JSON(&a)
	if len(a.Cargas) != 1 || a.Resumo["paradas"].(float64) != 2 || a.Resumo["na_rua"].(float64) != 0 {
		t.Fatalf("antes de sair: %+v", a)
	}
	expect(t, k.diego.do("POST", "/v1/entregas/"+carga+"/sair", nil), 200)
	expect(t, k.diego.do("POST", "/v1/entregas/"+carga+"/paradas/"+ps[0]+"/chegou", map[string]any{"lat": -12.9, "lng": -38.5}), 200)
	expect(t, k.diego.do("POST", "/v1/entregas/"+carga+"/paradas/"+ps[0]+"/entregar", provaEntrega()), 200)

	k.c.do("GET", "/v1/entregas/acompanhamento", nil).JSON(&a)
	c := a.Cargas[0]
	prog := c["progresso"].(map[string]any)
	if a.Resumo["na_rua"].(float64) != 1 || a.Resumo["entregues"].(float64) != 1 || a.Resumo["pendentes"].(float64) != 1 ||
		prog["percentual"].(float64) != 50 || c["ultimo_evento_em"] == nil || c["entregador_nome"] != "Diego" {
		t.Fatalf("depois da 1ª entrega: %+v", a)
	}
	par := c["paradas"].([]any)
	p1 := par[0].(map[string]any)
	ev := p1["eventos"].([]any)
	if p1["status"] != "entregue" || len(ev) != 2 || ev[0].(map[string]any)["tipo"] != "chegou" || ev[1].(map[string]any)["tipo"] != "entregue" || p1["lat"].(float64) != -12.9 {
		t.Fatalf("parada feita: %+v", p1)
	}
	// o dia sem cargas e dia inválido
	k.c.do("GET", "/v1/entregas/acompanhamento?dia=2020-01-01", nil).JSON(&a)
	if len(a.Cargas) != 0 {
		t.Fatalf("outro dia: %+v", a)
	}
	expect(t, k.c.do("GET", "/v1/entregas/acompanhamento?dia=ontem", nil), 422)
	// quem não vê entregas não acompanha
	g := k.c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Sem entregas", "permissoes": []string{"vendas.ver"}})
	expect(t, g, 201)
	r := k.c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Caio", "email": "caio@entregas.nitrous.test", "lojas": []string{k.loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": g.M()["id"], "senha": "senha-forte-123"}})
	expect(t, r, 201)
	expect(t, login(t, h, "caio@entregas.nitrous.test", "senha-forte-123").do("GET", "/v1/entregas/acompanhamento", nil), 403)
	// só o gestor liga os avisos (corpo completo: o esquema exige os quatro campos e responderia 422 antes da permissão)
	expect(t, k.diego.do("PUT", "/v1/entregas/acompanhamento/avisos", map[string]any{"saida_ativo": true, "saida_texto": "", "entregue_ativo": false, "entregue_texto": ""}), 403)
}

func TestEntregasAvisosAoCliente(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.MensageriaSituacao = true })
	k := novoCenarioEntrega(t, h, "Entregas Avisos")
	k.canalWhatsApp(t, h)
	// o padrão é tudo desligado
	var av map[string]any
	k.c.do("GET", "/v1/entregas/acompanhamento/avisos", nil).JSON(&av)
	if av["saida_ativo"] != false || av["entregue_ativo"] != false || !strings.Contains(av["padrao_saida"].(string), "[nome_cliente]") {
		t.Fatalf("padrão: %+v", av)
	}
	ca := k.clienteEm(t, "Cliente A", "Rua Alfa", "Centro", "Salvador")
	cb := k.clienteEm(t, "Cliente B", "Rua Beta", "Centro", "Salvador")
	cc := k.clienteEm(t, "Cliente C", "Rua Gama", "Centro", "Salvador")
	k.comTelefone(t, h, ca, "(75) 99999-0001")
	k.comTelefone(t, h, cb, "(75) 99999-0002")
	// cc fica sem telefone
	// desligado: sair não enfileira nada
	c0, _ := k.cargaComVendas(t, k.vendaPara(t, ca, ""))
	expect(t, k.diego.do("POST", "/v1/entregas/"+c0+"/sair", nil), 200)
	k.esperarMarcaSaida(t, h, c0)
	if n, _ := avisosNaFila(t, h, "saiu", c0); n != 0 {
		t.Fatalf("aviso desligado enfileirou %d", n)
	}

	// ligado: A (com consentimento) e B (sem) e C (sem telefone)
	k.avisos(t, true, true, "Oi [nome_cliente], o pedido [numero_venda] da [nome_empresa] saiu com [entregador].[previsao]")
	expect(t, k.c.do("POST", "/v1/canais-mensagem/consentimentos", map[string]any{"canal": "whatsapp", "contato": "75999990001", "situacao": "concedido", "origem": "manual"}), 201)
	carga, ps := k.cargaComVendas(t, k.vendaPara(t, ca, ""), k.vendaPara(t, cb, ""), k.vendaPara(t, cc, ""))
	expect(t, k.diego.do("POST", "/v1/entregas/"+carga+"/sair", nil), 200)
	esperarAvisos(t, h, "saiu", 2, carga)
	n, por := avisosNaFila(t, h, "saiu", carga)
	if n != 2 || por["pendente"] != 1 || por["bloqueada"] != 1 {
		t.Fatalf("saída: total %d %v (A pendente, B bloqueada sem consentimento, C sem telefone)", n, por)
	}
	// repetir a saída não manda de novo
	expect(t, k.diego.do("POST", "/v1/entregas/"+carga+"/sair", nil), 200)
	k.esperarMarcaSaida(t, h, carga)
	if n, _ := avisosNaFila(t, h, "saiu", carga); n != 2 {
		t.Fatalf("repetiu o aviso de saída: %d", n)
	}
	// o texto vem do modelo da empresa
	var texto string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT texto FROM msg_outbox WHERE origem = 'entrega_saiu' AND estado = 'pendente' AND origem_id IN (SELECT id FROM entrega_paradas WHERE entrega_id::text = $1)`, carga).Scan(&texto); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(texto, "Oi Cliente A, o pedido ") || !strings.Contains(texto, "com Diego.") || strings.Contains(texto, "[") {
		t.Fatalf("texto: %q", texto)
	}
	// só o consentido sai de verdade (pelo provedor de teste)
	if _, err := h.app.Mensageria.Rodada(context.Background()); err != nil {
		t.Fatal(err)
	}
	var paraA, paraB int
	for _, e := range h.app.MensageriaFake.Enviadas() {
		switch e.Mensagem.Destino {
		case "5575999990001":
			paraA++
		case "5575999990002":
			paraB++
		}
	}
	if paraA != 1 || paraB != 0 {
		t.Fatalf("enviadas: A=%d B=%d (só quem consentiu recebe)", paraA, paraB)
	}

	// entregue: um aviso por parada entregue, uma vez só, mesmo desfazendo e entregando de novo
	base := "/v1/entregas/" + carga + "/paradas/" + ps[0]
	expect(t, k.diego.do("POST", base+"/entregar", provaEntrega()), 200)
	expect(t, k.diego.do("POST", base+"/entregar", provaEntrega()), 200)
	if n, _ := avisosNaFila(t, h, "entregue", carga); n != 1 {
		t.Fatalf("aviso de entregue: %d", n)
	}
	expect(t, k.c.do("POST", base+"/desfazer", nil), 200)
	expect(t, k.diego.do("POST", base+"/entregar", provaEntrega()), 200)
	if n, _ := avisosNaFila(t, h, "entregue", carga); n != 1 {
		t.Fatalf("repetiu o aviso de entregue: %d", n)
	}
	// «não entregue» nunca avisa que entregou
	expect(t, k.diego.do("POST", "/v1/entregas/"+carga+"/paradas/"+ps[1]+"/nao-entregue", map[string]any{"motivo": "ausente", "depois": "voltar"}), 200)
	if n, _ := avisosNaFila(t, h, "entregue", carga); n != 1 {
		t.Fatalf("avisou entrega que não houve: %d", n)
	}
}

func TestEntregasAvisosSemCanalOuDesligado(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.MensageriaSituacao = true })
	k := novoCenarioEntrega(t, h, "Entregas Avisos Off")
	ca := k.clienteEm(t, "Cliente A", "Rua Alfa", "Centro", "Salvador")
	k.comTelefone(t, h, ca, "75999990001")
	k.avisos(t, true, true, "") // ligado, mas a empresa não tem o canal de WhatsApp
	carga, ps := k.cargaComVendas(t, k.vendaPara(t, ca, ""))
	expect(t, k.diego.do("POST", "/v1/entregas/"+carga+"/sair", nil), 200)
	expect(t, k.diego.do("POST", "/v1/entregas/"+carga+"/paradas/"+ps[0]+"/entregar", provaEntrega()), 200)
	k.esperarMarcaSaida(t, h, carga) // o «entregue» é enfileirado dentro da resposta; o «saiu», em segundo plano
	if n, _ := avisosNaFila(t, h, "saiu", carga); n != 0 {
		t.Fatalf("sem canal enfileirou: %d", n)
	}
	if n, _ := avisosNaFila(t, h, "entregue", carga); n != 0 {
		t.Fatalf("sem canal enfileirou: %d", n)
	}
}

func TestIsolamentoAcompanhamentoEntregas(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas Acomp Isola A")
	b, _ := h.empresa("Entregas Acomp Isola B")
	k.avisos(t, true, true, "texto da A")
	carga, _ := k.cargaComVendas(t, k.venda(t))
	expect(t, k.diego.do("POST", "/v1/entregas/"+carga+"/sair", nil), 200)
	var a struct {
		Cargas []map[string]any
		Resumo map[string]any
	}
	b.do("GET", "/v1/entregas/acompanhamento", nil).JSON(&a)
	if len(a.Cargas) != 0 || a.Resumo["cargas"].(float64) != 0 {
		t.Fatalf("B viu cargas da A: %+v", a)
	}
	var av map[string]any
	b.do("GET", "/v1/entregas/acompanhamento/avisos", nil).JSON(&av)
	if av["saida_ativo"] != false || av["saida_texto"] != "" {
		t.Fatalf("B viu os avisos da A: %+v", av)
	}
}

func TestMCPEntregasAcompanhamento(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas MCP Acomp")
	carga, _ := k.cargaComVendas(t, k.venda(t))
	expect(t, k.diego.do("POST", "/v1/entregas/"+carga+"/sair", nil), 200)
	s := h.sessaoMCP(t, k.c)
	res, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: "acompanhamento_entregas_do_dia", Arguments: map[string]any{}})
	if err != nil || res.IsError {
		t.Fatalf("acompanhamento_entregas_do_dia: %v %+v", err, res)
	}
	txt := textoMCP(res)
	if !strings.Contains(txt, `"na_rua":1`) || !strings.Contains(txt, `"entregador_nome":"Diego"`) {
		t.Fatalf("conteúdo: %s", txt)
	}
}

// A chave geral NITROUS_MENSAGERIA_SITUACAO desligada manda mais que a empresa: nada é enfileirado, nem com o aviso ligado.
func TestEntregasAvisosChaveGeralDesligada(t *testing.T) {
	h := setup(t)
	k := novoCenarioEntrega(t, h, "Entregas Avisos Chave")
	k.canalWhatsApp(t, h)
	ca := k.clienteEm(t, "Cliente A", "Rua Alfa", "Centro", "Salvador")
	k.comTelefone(t, h, ca, "75999990001")
	expect(t, k.c.do("POST", "/v1/canais-mensagem/consentimentos", map[string]any{"canal": "whatsapp", "contato": "75999990001", "situacao": "concedido", "origem": "manual"}), 201)
	k.avisos(t, true, true, "")
	carga, ps := k.cargaComVendas(t, k.vendaPara(t, ca, ""))
	expect(t, k.diego.do("POST", "/v1/entregas/"+carga+"/sair", nil), 200)
	expect(t, k.diego.do("POST", "/v1/entregas/"+carga+"/paradas/"+ps[0]+"/entregar", provaEntrega()), 200)
	k.esperarMarcaSaida(t, h, carga) // o «entregue» é enfileirado dentro da resposta; o «saiu», em segundo plano
	for _, tipo := range []string{"saiu", "entregue"} {
		if n, _ := avisosNaFila(t, h, tipo, carga); n != 0 {
			t.Fatalf("chave geral desligada e enfileirou %s: %d", tipo, n)
		}
	}
}

// O aviso de saída perdido (processo caiu, tempo estourou) fica marcado e o job de retomada enfileira de novo, sem repetir mensagem.
func TestEntregasAvisoSaidaRetomado(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.MensageriaSituacao = true })
	k := novoCenarioEntrega(t, h, "Entregas Avisos Retoma")
	k.canalWhatsApp(t, h)
	ca := k.clienteEm(t, "Cliente A", "Rua Alfa", "Centro", "Salvador")
	k.comTelefone(t, h, ca, "75999990001")
	expect(t, k.c.do("POST", "/v1/canais-mensagem/consentimentos", map[string]any{"canal": "whatsapp", "contato": "75999990001", "situacao": "concedido", "origem": "manual"}), 201)
	k.avisos(t, true, false, "")
	carga, _ := k.cargaComVendas(t, k.vendaPara(t, ca, ""))
	expect(t, k.diego.do("POST", "/v1/entregas/"+carga+"/sair", nil), 200)
	esperarAvisos(t, h, "saiu", 1, carga)
	marca := func() string { return k.marcaSaida(t, h, carga) }
	k.esperarMarcaSaida(t, h, carga) // a marca é limpa depois de enfileirar
	// simula a perda: apaga a mensagem, volta a marca e envelhece a saída
	if _, err := h.db.Sys.Exec(context.Background(), `DELETE FROM msg_outbox WHERE origem = 'entrega_saiu' AND origem_id IN (SELECT id FROM entrega_paradas WHERE entrega_id::text = $1)`, carga); err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE entregas SET aviso_saida_pendente = true, saiu_em = now() - interval '5 minutes' WHERE id::text = $1`, carga); err != nil {
		t.Fatal(err)
	}
	if err := h.app.Entregas.RetomarAvisos(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	esperarAvisos(t, h, "saiu", 1, carga)
	if n, _ := avisosNaFila(t, h, "saiu", carga); n != 1 {
		t.Fatalf("retomada: %d mensagens", n)
	}
	k.esperarMarcaSaida(t, h, carga)
	// uma segunda varredura não repete: com a marca limpa ela não acha carga pendente, então nada fica em segundo plano
	if err := h.app.Entregas.RetomarAvisos(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if n, _ := avisosNaFila(t, h, "saiu", carga); n != 1 || marca() != "false" {
		t.Fatalf("repetiu ou não limpou: %d %s", n, marca())
	}
}

// ENT-07: o aviso vai para o celular quando há; o telefone fixo só vale na falta dele.
func TestEntregasAvisosPreferemCelular(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.MensageriaSituacao = true })
	k := novoCenarioEntrega(t, h, "Entregas Avisos Celular")
	k.canalWhatsApp(t, h)
	k.avisos(t, true, false, "")
	somenteCel := k.clienteEm(t, "Cliente Celular", "Rua Alfa", "Centro", "Salvador")
	ambos := k.clienteEm(t, "Cliente Ambos", "Rua Beta", "Centro", "Salvador")
	somenteFixo := k.clienteEm(t, "Cliente Fixo", "Rua Gama", "Centro", "Salvador")
	nenhum := k.clienteEm(t, "Cliente Nenhum", "Rua Delta", "Centro", "Salvador")
	for _, c := range []struct{ id, cel, tel string }{
		{somenteCel, "(75) 99999-0001", ""},
		{ambos, "(75) 99999-0002", "(75) 3333-0002"},
		{somenteFixo, "", "(75) 99999-0003"},
	} {
		if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET celular = $2, telefone = $3 WHERE id = $1`, c.id, c.cel, c.tel); err != nil {
			t.Fatal(err)
		}
	}
	carga, _ := k.cargaComVendas(t, k.vendaPara(t, somenteCel, ""), k.vendaPara(t, ambos, ""), k.vendaPara(t, somenteFixo, ""), k.vendaPara(t, nenhum, ""))
	expect(t, k.diego.do("POST", "/v1/entregas/"+carga+"/sair", nil), 200)
	esperarAvisos(t, h, "saiu", 3, carga)
	k.esperarMarcaSaida(t, h, carga) // a marca só cai depois da última parada enfileirada
	rows, err := h.db.Sys.Query(context.Background(), `SELECT destino FROM msg_outbox WHERE origem = 'entrega_saiu' AND origem_id IN (SELECT id FROM entrega_paradas WHERE entrega_id::text = $1) ORDER BY destino`, carga)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var destinos []string
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			t.Fatal(err)
		}
		destinos = append(destinos, d)
	}
	if got, want := strings.Join(destinos, ","), "5575999990001,5575999990002,5575999990003"; got != want {
		t.Fatalf("destinos %s, esperado %s (celular primeiro, fixo só sem celular, nenhum sem os dois)", got, want)
	}
}

// ENT-10: o job retoma só as empresas com aviso pendente e vencido (saiu há mais de 1 minuto); ler o acompanhamento não enfileira nada.
func TestEntregasAvisoSaidaJobPorEmpresa(t *testing.T) {
	h := setupCfg(t, func(c *config.Config) { c.MensageriaSituacao = true })
	ctx := context.Background()
	prepara := func(nome, tel string) (cenarioEntrega, string) {
		k := novoCenarioEntrega(t, h, nome)
		k.canalWhatsApp(t, h)
		ca := k.clienteEm(t, "Cliente A", "Rua Alfa", "Centro", "Salvador")
		k.comTelefone(t, h, ca, tel)
		expect(t, k.c.do("POST", "/v1/canais-mensagem/consentimentos", map[string]any{"canal": "whatsapp", "contato": tel, "situacao": "concedido", "origem": "manual"}), 201)
		k.avisos(t, true, false, "")
		carga, _ := k.cargaComVendas(t, k.vendaPara(t, ca, ""))
		expect(t, k.diego.do("POST", "/v1/entregas/"+carga+"/sair", nil), 200)
		esperarAvisos(t, h, "saiu", 1, carga)
		k.esperarMarcaSaida(t, h, carga)
		if _, err := h.db.Sys.Exec(ctx, `DELETE FROM msg_outbox WHERE origem = 'entrega_saiu' AND origem_id IN (SELECT id FROM entrega_paradas WHERE entrega_id::text = $1)`, carga); err != nil {
			t.Fatal(err)
		}
		return k, carga
	}
	envelhece := func(carga string, atras string) {
		if _, err := h.db.Sys.Exec(ctx, `UPDATE entregas SET aviso_saida_pendente = true, saiu_em = now() - $2::interval WHERE id::text = $1`, carga, atras); err != nil {
			t.Fatal(err)
		}
	}
	ka, cargaA := prepara("Entregas Job A", "75999990011")
	_, cargaB := prepara("Entregas Job B", "75999990012")
	envelhece(cargaA, "2 minutes")
	envelhece(cargaB, "20 seconds") // ainda não venceu: fica intacta

	// a função devolve só a empresa da carga A
	var pendentes []string
	rows, err := h.api.Sys.Query(ctx, `SELECT tenant_id::text FROM app_entregas_avisos_pendentes($1)`, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		pendentes = append(pendentes, id)
	}
	rows.Close()
	tenantA := ka.sql(t, h, `SELECT tenant_id::text FROM entregas WHERE id = $1`, cargaA)
	if len(pendentes) != 1 || pendentes[0] != tenantA {
		t.Fatalf("empresas pendentes: %v (esperado só %s)", pendentes, tenantA)
	}

	// ler o acompanhamento não enfileira nada
	expect(t, ka.c.do("GET", "/v1/entregas/acompanhamento", nil), 200) // a leitura é síncrona: se enfileirasse, já estaria na fila
	if n, _ := avisosNaFila(t, h, "saiu", cargaA, cargaB); n != 0 {
		t.Fatalf("o GET enfileirou: %d", n)
	}

	// o job retoma a carga A sem ninguém abrir a tela; duas rodadas não duplicam; a B segue intacta
	for i := 0; i < 2; i++ {
		if err := h.app.Entregas.RetomarAvisos(ctx, time.Now()); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			esperarAvisos(t, h, "saiu", 1, cargaA)
		}
	}
	ka.esperarMarcaSaida(t, h, cargaA) // a chave de idempotência da mensagem impede a segunda; o fim do enfileiramento é o estado terminal
	if n, _ := avisosNaFila(t, h, "saiu", cargaA); n != 1 {
		t.Fatalf("carga A: %d mensagens", n)
	}
	if n, _ := avisosNaFila(t, h, "saiu", cargaB); n != 0 {
		t.Fatalf("carga B (não vencida) foi retomada: %d", n)
	}
}

// provaEntrega é o corpo mínimo de «entregar»: quem recebeu e a foto (a prova é obrigatória desde a entrega pelo celular).
func provaEntrega() map[string]any {
	return map[string]any{"recebeu_nome": "Ana", "foto": jpegMini}
}
