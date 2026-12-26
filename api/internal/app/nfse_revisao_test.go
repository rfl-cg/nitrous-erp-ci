package app_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/app"
	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/nfse"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/config"
)

// emissorFalso é o simulado com ganchos para reproduzir o que a Sefin faz de ruim: rejeitar uma DPS que ela guardou,
// responder que a DPS é duplicada, perder a resposta ou falhar na consulta.
type emissorFalso struct {
	*nfse.Simulado
	aposEmitir   func(fiscal.RetornoNFSe, error) (fiscal.RetornoNFSe, error)
	consultarDPS func(context.Context, string) (fiscal.RetornoNFSe, error)
}

func (e *emissorFalso) Emitir(ctx context.Context, n fiscal.DPS) (fiscal.RetornoNFSe, error) {
	r, err := e.Simulado.Emitir(ctx, n) // a DPS fica registrada no simulado, como na Sefin
	if e.aposEmitir != nil {
		return e.aposEmitir(r, err)
	}
	return r, err
}

func (e *emissorFalso) ConsultarDPS(ctx context.Context, id string) (fiscal.RetornoNFSe, error) {
	if e.consultarDPS != nil {
		return e.consultarDPS(ctx, id)
	}
	return e.Simulado.ConsultarDPS(ctx, id)
}

func rejeitada(r fiscal.RetornoNFSe, _ error) (fiscal.RetornoNFSe, error) {
	return fiscal.RetornoNFSe{Simulado: true, IdDPS: r.IdDPS, Erros: []fiscal.ErroNFSe{{Codigo: "E1235", Descricao: "Rejeição de teste"}}}, nil
}

func duplicada(r fiscal.RetornoNFSe, _ error) (fiscal.RetornoNFSe, error) {
	return fiscal.RetornoNFSe{Simulado: true, IdDPS: r.IdDPS, Erros: []fiscal.ErroNFSe{{Codigo: "SIM_DUPLICADA", Descricao: "DPS já recebida"}}}, nil
}

func perdida(fiscal.RetornoNFSe, error) (fiscal.RetornoNFSe, error) {
	return fiscal.RetornoNFSe{}, errors.New("timeout de rede")
}

func novaNota(t *testing.T, c *client, x cenarioFiscal, extra map[string]any) string {
	t.Helper()
	r := c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, extra))
	expect(t, r, 201)
	return r.M()["id"].(string)
}

func lerNotaNFSe(t *testing.T, c *client, id string) map[string]any {
	t.Helper()
	r := c.do("GET", "/v1/fiscal/nfse/"+id, nil)
	expect(t, r, 200)
	return r.M()
}

// Item 4: nota reprovada que a Sefin chegou a guardar volta a ser consultável; DPS duplicada não é rejeição;
// só um código da Sefin diz "DPS não recebida", nunca o texto de um erro de rede.
func TestNFSeConsultaDeReprovadaEDuplicada(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Consulta")
	x := montarNFSe(t, c)
	em := &emissorFalso{Simulado: &nfse.Simulado{}}
	h.app.NFSe.ComEmissor(em)

	// Rejeição que a Sefin depois autorizou (resposta enganosa): reprovada, mas consultável, e a consulta traz a NFS-e.
	em.aposEmitir = rejeitada
	id := novaNota(t, c, x, nil)
	r := c.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil)
	expect(t, r, 200)
	n := r.M()
	if n["status"] != "reprovada" || n["pode_consultar"] != true || n["id_dps"] == "" || !strings.Contains(n["motivo"].(string), "Rejeição de teste") {
		t.Fatalf("reprovada deve poder consultar: %s", r.Body)
	}
	// DANFSe e XML da NFS-e só existem para nota aprovada ou cancelada
	expect(t, c.do("GET", "/v1/fiscal/nfse/"+id+"/danfse", nil), 409)
	em.aposEmitir = nil
	r = c.do("POST", "/v1/fiscal/nfse/"+id+"/consultar", nil)
	expect(t, r, 200)
	if r.M()["status"] != "aprovada" || len(r.M()["chave"].(string)) != 50 {
		t.Fatalf("a consulta deveria trazer a NFS-e que a Sefin autorizou: %s", r.Body)
	}
	expect(t, c.do("GET", "/v1/fiscal/nfse/"+id+"/danfse", nil), 200)

	// Rejeição por DPS duplicada: não é rejeição, a nota fica "enviando" e a consulta a resolve.
	em.aposEmitir = duplicada
	id = novaNota(t, c, x, nil)
	r = c.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "enviando" || !strings.Contains(r.M()["motivo"].(string), "Consultar") || r.M()["pode_consultar"] != true {
		t.Fatalf("DPS duplicada vira enviando, consulte: %s", r.Body)
	}
	expect(t, c.do("GET", "/v1/fiscal/nfse/"+id+"/danfse", nil), 409) // enviando também não tem DANFSe
	em.aposEmitir = nil
	r = c.do("POST", "/v1/fiscal/nfse/"+id+"/consultar", nil)
	expect(t, r, 200)
	if r.M()["status"] != "aprovada" {
		t.Fatalf("duplicada consultada: %s", r.Body)
	}

	// Resposta perdida + consulta que falha com texto de "não encontrada": erro de transporte não decide nada, segue enviando.
	em.aposEmitir = perdida
	id = novaNota(t, c, x, nil)
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil), 200)
	em.consultarDPS = func(context.Context, string) (fiscal.RetornoNFSe, error) {
		return fiscal.RetornoNFSe{}, errors.New("simulado: DPS não encontrada")
	}
	r = c.do("POST", "/v1/fiscal/nfse/"+id+"/consultar", nil)
	expect(t, r, 200)
	if r.M()["status"] != "enviando" || !strings.Contains(r.M()["motivo"].(string), "Não foi possível consultar") {
		t.Fatalf("erro de consulta não pode virar reprovada: %s", r.Body)
	}
	// Com o código estruturado da Sefin, aí sim: DPS não recebida, a nota pode ser corrigida e enviada de novo.
	em.consultarDPS = func(_ context.Context, idDPS string) (fiscal.RetornoNFSe, error) {
		return fiscal.RetornoNFSe{IdDPS: idDPS, Erros: []fiscal.ErroNFSe{{Codigo: "SIM_DPS_NAO_ENCONTRADA", Descricao: "não existe"}}}, nil
	}
	r = c.do("POST", "/v1/fiscal/nfse/"+id+"/consultar", nil)
	expect(t, r, 200)
	if r.M()["status"] != "reprovada" || !strings.Contains(r.M()["motivo"].(string), "não tem esta DPS") {
		t.Fatalf("DPS não recebida: %s", r.Body)
	}
	// Outro erro qualquer da consulta (sem código de "não encontrada") deixa a nota como está.
	em.aposEmitir = perdida
	id = novaNota(t, c, x, nil)
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil), 200)
	em.consultarDPS = func(_ context.Context, idDPS string) (fiscal.RetornoNFSe, error) {
		return fiscal.RetornoNFSe{IdDPS: idDPS, Erros: []fiscal.ErroNFSe{{Codigo: "E0001", Descricao: "serviço indisponível"}}}, nil
	}
	r = c.do("POST", "/v1/fiscal/nfse/"+id+"/consultar", nil)
	expect(t, r, 200)
	if r.M()["status"] != "enviando" {
		t.Fatalf("código desconhecido não reprova: %s", r.Body)
	}
	// Reprovada de verdade: consultar e a Sefin não ter a DPS não apaga o motivo da rejeição.
	em.aposEmitir = nil
	em.consultarDPS = nil
	em.aposEmitir = func(r fiscal.RetornoNFSe, _ error) (fiscal.RetornoNFSe, error) {
		return fiscal.RetornoNFSe{Simulado: true, IdDPS: "DPS3550308212345678000195000010000000000009999", Erros: []fiscal.ErroNFSe{{Codigo: "E1235", Descricao: "Rejeição de teste"}}}, nil
	}
	id = novaNota(t, c, x, nil)
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil), 200)
	em.consultarDPS = func(_ context.Context, idDPS string) (fiscal.RetornoNFSe, error) {
		return fiscal.RetornoNFSe{IdDPS: idDPS, Erros: []fiscal.ErroNFSe{{Codigo: "SIM_DPS_NAO_ENCONTRADA", Descricao: "não existe"}}}, nil
	}
	r = c.do("POST", "/v1/fiscal/nfse/"+id+"/consultar", nil)
	expect(t, r, 200)
	if r.M()["status"] != "reprovada" || !strings.Contains(r.M()["motivo"].(string), "Rejeição de teste") {
		t.Fatalf("o motivo da rejeição continua: %s", r.Body)
	}
}

func montarVendaComServico(t *testing.T, c *client) (x cenarioVenda, manut string) {
	t.Helper()
	x = montarVendas(t, c)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(nil)), 200)
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(nil)), 200)
	r := c.do("POST", "/v1/servicos", map[string]any{"nome": "Manutenção mensal", "custo": "50", "valor_venda": "300,00", "lojas": []map[string]any{{"loja_id": x.b.loja}},
		"fiscal_servico": map[string]any{"codigo_tributacao": "010101", "iss": "5", "cnae": "6209100"}})
	expect(t, r, 201)
	return x, r.M()["id"].(string)
}

func novaVenda(t *testing.T, c *client, x cenarioVenda, item string) string {
	t.Helper()
	r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-09", "itens": []map[string]any{{"item_id": item, "quantidade": "1"}}})
	expect(t, r, 201)
	return r.M()["id"].(string)
}

// Item 3: "Gerar NFS-e da venda" e a automação da situação (que roda no service, depois da troca), todas ao mesmo tempo,
// devolvem a mesma nota e não registram falha nenhuma.
func TestNFSeDeVendaEmParalelo(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Paralelo")
	x, manut := montarVendaComServico(t, c)
	venda := novaVenda(t, c, x, manut)
	var tenant, loja, user uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT t.id, l.id, u.id FROM tenants t JOIN lojas l ON l.tenant_id = t.id JOIN users u ON u.tenant_id = t.id WHERE t.nome = 'Mercado NFSe Paralelo' LIMIT 1`).Scan(&tenant, &loja, &user); err != nil {
		t.Fatal(err)
	}
	ctx := authctx.With(context.Background(), authctx.Principal{TenantID: tenant, UserID: user, LojaID: loja, Tipo: "usuario", Canal: "api", Perms: []string{"*"}})
	pedido := uuid.MustParse(venda)

	const n = 6
	ids := make([]string, n)
	status := make([]int, n)
	erros := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(2)
		go func() {
			defer wg.Done()
			r := c.do("POST", "/v1/fiscal/nfse/de-venda", map[string]any{"pedido_id": venda})
			status[i] = r.Status
			if r.Status == 201 {
				ids[i] = r.M()["id"].(string)
			} else {
				t.Logf("de-venda %d: %d %s", i, r.Status, r.Body)
			}
		}()
		go func() {
			defer wg.Done()
			erros[i] = h.app.NFSe.AutomacaoVenda(ctx, pedido, false)
		}()
	}
	wg.Wait()
	for i := range n {
		if status[i] != 201 || ids[i] != ids[0] {
			t.Fatalf("a venda tem uma nota ativa só: %v %v", status, ids)
		}
		if erros[i] != nil {
			t.Fatalf("automação %d falhou: %v", i, erros[i])
		}
	}
	var l struct{ Total int }
	c.do("GET", "/v1/fiscal/nfse", nil).JSON(&l)
	if l.Total != 1 {
		t.Fatalf("notas da venda: %d", l.Total)
	}
	var falhas int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE acao = 'nota_servico_falhou'`).Scan(&falhas); err != nil || falhas != 0 {
		t.Fatalf("a concorrência não pode virar falha da automação: %d, %v", falhas, err)
	}
}

// Item 8: a venda já tem outra NFS-e ativa. A mensagem diz qual, em vez de "já existe uma nota com este número" ou erro 500.
func TestNFSeVendaJaTemOutraAtiva(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Outra Ativa")
	x, manut := montarVendaComServico(t, c)
	em := &emissorFalso{Simulado: &nfse.Simulado{}, aposEmitir: rejeitada}
	h.app.NFSe.ComEmissor(em)
	venda := novaVenda(t, c, x, manut)

	r := c.do("POST", "/v1/fiscal/nfse/de-venda", map[string]any{"pedido_id": venda})
	expect(t, r, 201)
	velha := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+velha+"/emitir", nil), 200)
	if lerNotaNFSe(t, c, velha)["status"] != "reprovada" {
		t.Fatal("a primeira nota deveria estar reprovada")
	}
	// Reprovada não é ativa: a venda ganha outra nota.
	r = c.do("POST", "/v1/fiscal/nfse/de-venda", map[string]any{"pedido_id": venda})
	expect(t, r, 201)
	nova := r.M()
	if nova["id"] == velha {
		t.Fatal("a venda deveria ganhar uma nota nova")
	}
	num := nova["numero"].(float64)
	// Mas a reprovada não pode voltar a ser ativa enquanto a nova existir.
	for _, rr := range []resp{
		c.do("POST", "/v1/fiscal/nfse/"+velha+"/emitir", nil),
		c.do("PUT", "/v1/fiscal/nfse/"+velha, notaServicoBody(cenarioFiscal{cliente: x.cliente}, nil)),
	} {
		expect(t, rr, 409)
		if !strings.Contains(string(rr.Body), "Esta venda já tem a NFS-e nº") || !strings.Contains(string(rr.Body), "ativa") || strings.Contains(string(rr.Body), "este número") {
			t.Fatalf("mensagem da outra nota ativa (nº %v): %s", num, rr.Body)
		}
	}
}

// Item 6: salvar uma situação de venda que emite NFS-e sozinha exige poder emitir NFS-e.
func TestNFSeSituacaoQueEmiteExigePermissao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Situacao")
	x := montarVendas(t, c)
	r := c.do("POST", "/v1/grupos-acesso", map[string]any{"nome": "Config vendas", "permissoes": []string{"vendas.auxiliares.ver", "vendas.auxiliares.criar", "vendas.auxiliares.editar"}})
	expect(t, r, 201)
	expect(t, c.do("POST", "/v1/funcionarios", map[string]any{"nome": "Configurador", "email": "configurador@nitrous.test", "lojas": []string{x.b.loja},
		"acesso": map[string]any{"permitir": true, "grupo_id": r.M()["id"], "senha": "atendente-123"}}), 201)
	l := h.anon().do("POST", "/v1/auth/login", map[string]any{"email": "configurador@nitrous.test", "senha": "atendente-123"})
	expect(t, l, 200)
	sem := &client{h: h, token: l.M()["access_token"].(string)}

	expect(t, sem.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Faturada", "cor": "verde", "nota_servico": "emitir"}), 403)
	expect(t, sem.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Preparada", "cor": "azul", "nota_servico": "gerar"}), 201)
	// quem pode emitir configura
	expect(t, c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": "Faturada", "cor": "verde", "nota_servico": "emitir"}), 201)
	// e quem não pode não muda uma situação existente para "emitir"
	r = c.do("GET", "/v1/situacoes-pedido", nil)
	expect(t, r, 200)
	var sits []map[string]any
	r.JSON(&sits)
	for _, s := range sits {
		if s["nome"] == "Preparada" && s["etapa"] == "venda" {
			expect(t, sem.do("PUT", "/v1/situacoes-pedido/venda/"+s["id"].(string), map[string]any{"nome": "Preparada", "cor": "azul", "nota_servico": "emitir"}), 403)
		}
	}
}

// Item 7: a busca por nome do tomador acha com e sem acento.
func TestNFSeBuscaPorNomeComAcento(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Acento")
	x := montarNFSe(t, c)
	expect(t, c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, map[string]any{"tomador": map[string]any{"documento": "11444777000161", "nome": "José da Conceição Ação Ltda"}})), 201)
	for _, q := range []string{"jose", "JOSÉ", "conceicao", "conceição", "acao", "ação"} {
		var l struct{ Total int }
		c.do("GET", "/v1/fiscal/nfse?nome="+q, nil).JSON(&l)
		if l.Total != 1 {
			t.Fatalf("nome=%s achou %d", q, l.Total)
		}
	}
	var l struct{ Total int }
	c.do("GET", "/v1/fiscal/nfse?nome=maria", nil).JSON(&l)
	if l.Total != 0 {
		t.Fatalf("nome inexistente achou %d", l.Total)
	}
}

// Item 10: ler a configuração e as notas não grava nada; a linha da loja nasce quando algo grava.
func TestNFSeLeituraNaoGrava(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Leitura")
	contar := func(tabela string) int {
		var n int
		if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM `+tabela).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	antesN, antesF := contar("nfse_lojas"), contar("fiscal_lojas")
	var cfg map[string]any
	r := c.do("GET", "/v1/fiscal/nfse/config", nil)
	expect(t, r, 200)
	r.JSON(&cfg)
	if cfg["serie"].(float64) != 1 || cfg["ultimo"].(float64) != 0 || cfg["ambiente"].(float64) != 2 || cfg["regime"] != "sn" || cfg["natureza"] != "tributacao_municipio" {
		t.Fatalf("padrão em memória: %s", r.Body)
	}
	expect(t, c.do("GET", "/v1/fiscal/nfse", nil), 200)
	expect(t, c.do("GET", "/v1/fiscal/nfse/atividades", nil), 200)
	expect(t, c.do("POST", "/v1/fiscal/nfse/calcular", map[string]any{"descricao": "x", "codigo_tributacao": "010101", "valor_servicos": "10.00"}), 200)
	if contar("nfse_lojas") != antesN || contar("fiscal_lojas") != antesF {
		t.Fatalf("a leitura gravou: nfse_lojas %d→%d, fiscal_lojas %d→%d", antesN, contar("nfse_lojas"), antesF, contar("fiscal_lojas"))
	}
	// gravar a configuração cria a linha e o padrão vira o que foi salvo
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(map[string]any{"serie": 5})), 200)
	if contar("nfse_lojas") != antesN+1 {
		t.Fatalf("salvar deveria criar a linha da loja: %d", contar("nfse_lojas"))
	}
	r = c.do("GET", "/v1/fiscal/nfse/config", nil)
	if r.M()["serie"].(float64) != 5 {
		t.Fatalf("config salva: %s", r.Body)
	}
}

// Item 9: o emissor simulado não emite em ambiente de produção e não liga em produção.
func TestNFSeSimuladoNaoEmiteEmProducao(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Simulado")
	x := montarNFSe(t, c)
	id := novaNota(t, c, x, nil)
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(map[string]any{"ambiente": 1, "ultimo": 1})), 200)
	var cfg struct{ Pendencias []string }
	c.do("GET", "/v1/fiscal/nfse/config", nil).JSON(&cfg)
	if len(cfg.Pendencias) != 1 || !strings.Contains(cfg.Pendencias[0], "simulado não emite em produção") {
		t.Fatalf("pendência do simulado em produção: %v", cfg.Pendencias)
	}
	// a nota do ambiente de homologação continua emitindo; a de produção é que não sai
	r := c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, nil))
	expect(t, r, 201)
	prod := r.M()
	if prod["ambiente"].(float64) != 1 {
		t.Fatalf("nota de produção: %s", r.Body)
	}
	r = c.do("POST", "/v1/fiscal/nfse/"+prod["id"].(string)+"/emitir", nil)
	if r.Status == 200 || !strings.Contains(string(r.Body), "não emite em produção") {
		t.Fatalf("o simulado emitiu em produção: %d %s", r.Status, r.Body)
	}
	if lerNotaNFSe(t, c, prod["id"].(string))["status"] != "aberta" {
		t.Fatal("a nota deveria continuar em rascunho")
	}
	_ = id

	// NITROUS_ENV=prod ignora NITROUS_NFSE_SIMULADO
	p := app.New(config.Config{Env: "prod", NFSeSimulado: true, JWTSecret: "segredo-de-teste-com-tamanho-suficiente", UploadDir: t.TempDir()}, h.db)
	if p.NFSe.Modo() != "nacional" {
		t.Fatalf("em produção o emissor é o nacional, nunca o simulado: %s", p.NFSe.Modo())
	}
}

// Itens 5 e 13: informações complementares (loja + nota) vão no xInfComp e no DANFSe; o total retido segue o líquido.
func TestNFSeInformacoesComplementaresERetido(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("Mercado NFSe Info")
	x := montarNFSe(t, c)

	id := novaNota(t, c, x, map[string]any{"informacoes": "Pedido 123 do tomador"})
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil), 200)
	r := c.do("GET", "/v1/fiscal/nfse/"+id+"/xml", nil)
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), "<xInfComp>Documento emitido por ME ou EPP optante pelo Simples Nacional. Pedido 123 do tomador</xInfComp>") {
		t.Fatalf("o xInfComp deveria juntar as da loja e as da nota: %s", r.Body)
	}
	r = c.do("GET", "/v1/fiscal/nfse/"+id+"/danfse", nil)
	expect(t, r, 200)
	if !strings.Contains(string(r.Body), "Documento emitido por ME ou EPP optante") || !strings.Contains(string(r.Body), "Pedido 123 do tomador") {
		t.Fatalf("o DANFSe mostra as duas: %s", r.Body)
	}

	// Só as da loja também saem
	id = novaNota(t, c, x, nil)
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil), 200)
	r = c.do("GET", "/v1/fiscal/nfse/"+id+"/xml", nil)
	if !strings.Contains(string(r.Body), "<xInfComp>Documento emitido por ME ou EPP optante pelo Simples Nacional.</xInfComp>") {
		t.Fatalf("informações da loja: %s", r.Body)
	}
	// Somadas passam de 2000: aviso e o Emitir trava
	r = c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, map[string]any{"informacoes": strings.Repeat("x", 1990)}))
	expect(t, r, 201)
	avisos := strings.Join(anyStrings(r.M()["avisos"]), "|")
	if !strings.Contains(avisos, "passam de 2000") {
		t.Fatalf("aviso das informações: %v", avisos)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfse/"+r.M()["id"].(string)+"/emitir", nil), 422)
	// Na produção o XSD só aceita Latin-1 em xInfComp: o aviso aparece antes de a Sefin recusar
	expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(map[string]any{"ambiente": 1, "ultimo": 4, "info_complementar": "Prazo – 30 dias"})), 200)
	r = c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, nil))
	expect(t, r, 201)
	if avisos = strings.Join(anyStrings(r.M()["avisos"]), "|"); !strings.Contains(avisos, "só aceita letras") {
		t.Fatalf("aviso de caractere fora do Latin-1 na produção: %v", avisos)
	}

	// Total retido = o que sai do líquido
	corpo := notaServicoBody(x, map[string]any{"iss_retido": true, "descontar_impostos": false, "competencia": "2026-11-01", "impostos": map[string]any{"ir": map[string]any{"aliquota": "1.50"}, "pis": map[string]any{"aliquota": "0.65"}}})
	r = c.do("POST", "/v1/fiscal/nfse/calcular", corpo)
	expect(t, r, 200)
	tot := r.M()["totais"].(map[string]any)
	if tot["retido"] != "15.00" || tot["liquido"] != "985.00" { // IR 1,5% de 1000; PIS e ISS retido não saem sem "Descontar impostos"
		t.Fatalf("retido sem descontar: %v", tot)
	}
	corpo["descontar_impostos"] = true
	r = c.do("POST", "/v1/fiscal/nfse/calcular", corpo)
	tot = r.M()["totais"].(map[string]any)
	if tot["retido"] != "71.50" || tot["liquido"] != "928.50" { // + PIS 6,50 + ISS 50
		t.Fatalf("retido descontando: %v", tot)
	}
}

// A competência padrão preserva o dia civil de Brasília, inclusive antes das 21h.
func TestNFSeCompetenciaDiaBrasilia(t *testing.T) {
	h := setup(t)
	c, _ := h.empresa("NFSe datas Brasília")
	x := montarNFSe(t, c)
	for _, emissao := range []string{"2026-11-01T00:30:00-03:00", "2026-11-01T12:00:00-03:00", "2026-11-01T23:30:00-03:00"} {
		r := c.do("POST", "/v1/fiscal/nfse", notaServicoBody(x, map[string]any{"emissao": emissao}))
		expect(t, r, 201)
		if r.M()["competencia"] != "2026-11-01" {
			t.Fatalf("competência para %s: %s", emissao, r.Body)
		}
	}
}

func TestNFSeBahiaSimplesELucroReal(t *testing.T) {
	for _, regime := range []string{"sn", "normal"} {
		t.Run(regime, func(t *testing.T) {
			h := setup(t)
			c, _ := h.empresa("NFSe Bahia " + regime)
			x := montarNFSe(t, c)
			crt := 1
			opcao := "3"
			if regime == "normal" {
				crt = 3
				opcao = "1"
			}
			expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"uf": "BA", "cidade": "Salvador", "codigo_municipio": "2927408", "cep": "40020000", "crt": crt})), 200)
			expect(t, c.do("PUT", "/v1/fiscal/nfse/config", configNFSe(map[string]any{"regime": regime})), 200)
			id := novaNota(t, c, x, nil)
			r := c.do("POST", "/v1/fiscal/nfse/"+id+"/emitir", nil)
			expect(t, r, 200)
			if r.M()["status"] != "aprovada" {
				t.Fatalf("emissão BA %s: %s", regime, r.Body)
			}
			r = c.do("GET", "/v1/fiscal/nfse/"+id+"/xml", nil)
			expect(t, r, 200)
			for _, trecho := range []string{"<cLocEmi>2927408</cLocEmi>", "<opSimpNac>" + opcao + "</opSimpNac>"} {
				if !strings.Contains(string(r.Body), trecho) {
					t.Fatalf("XML BA %s sem %s: %s", regime, trecho, r.Body)
				}
			}
		})
	}
}
