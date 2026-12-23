package app_test

// svc-55, achados da revisão independente: nunca uma segunda NF-e da mesma operação, conciliação que não trava, fila de ação e
// financeiro sempre numa nota que vale.

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/notas"
	"nitrous/api/internal/fiscal/sefaz"
)

// substituidaPelaSVC deixa a tentativa normal «id» sem resposta e emite a substituta no servidor reserva; devolve a substituta.
func substituidaPelaSVC(t *testing.T, c *client, uf *sefazUF, id string) map[string]any {
	t.Helper()
	enviarSemResposta(t, c, uf, id)
	r := c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir-svc", pedidoSVC())
	expect(t, r, 200)
	if r.M()["id"] == id {
		t.Fatalf("esperava uma substituta: %s", r.Body)
	}
	return r.M()
}

// sefazVolta volta a responder dizendo que autorizou o que consultarem; a tentativa «id» é consultada e fica autorizada.
func sefazVolta(t *testing.T, c *client, uf *sefazUF, id string) {
	t.Helper()
	uf.fora.Store(false)
	uf.temNota.Store(true)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/consultar", nil), 200)
	if a := lerNFe(t, c, id); a["status"] != "autorizada" {
		t.Fatalf("a tentativa normal deveria estar autorizada: %v", a)
	}
}

// B1: com a tentativa normal autorizada, a substituta recusada pelo servidor reserva não sai por caminho nenhum.
func TestNFeSVCOriginalAutorizadaBloqueiaASubstituta(t *testing.T) {
	_, c, x, uf, svc := cenarioSVC(t, "Mercado SVC B1 Envio", true)
	id := novaNFe(t, c, x, nil)["id"].(string)
	svc.cstat.Store(778)
	sub := substituidaPelaSVC(t, c, uf, id)["id"].(string)
	svc.cstat.Store(0)

	// a SEFAZ volta e tinha a tentativa antiga, mas ninguém a consultou: o envio da substituta consulta antes e recusa
	uf.fora.Store(false)
	uf.temNota.Store(true)
	envios, reserva := uf.autorizar.Load(), svc.autorizar.Load()
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+sub+"/emitir", nil), 409)
	if a := lerNFe(t, c, id); a["status"] != "autorizada" || uf.autorizar.Load() != envios {
		t.Fatalf("a substituta saiu com a original autorizada: original %v, envios %d→%d", a["status"], envios, uf.autorizar.Load())
	}
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+sub+"/emitir", nil), 409)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+sub+"/disponibilidade-svc", nil), 409)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+sub+"/emitir-svc", pedidoSVC()), 409)
	if uf.autorizar.Load() != envios || svc.autorizar.Load() != reserva {
		t.Fatalf("envios depois de recusar: uf=%d svc=%d", uf.autorizar.Load(), svc.autorizar.Load())
	}
}

// B1: o reenvio ao servidor reserva de uma substituta sem resposta também para quando a original está autorizada.
func TestNFeSVCOriginalAutorizadaBloqueiaOReenvio(t *testing.T) {
	_, c, x, uf, svc := cenarioSVC(t, "Mercado SVC B1 Reenvio", true)
	id := novaNFe(t, c, x, nil)["id"].(string)
	enviarSemResposta(t, c, uf, id)
	svc.cai.Store(true)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir-svc", pedidoSVC()), 409)
	sub, _ := lerNFe(t, c, id)["contingencia_substituta_id"].(string)
	svc.cai.Store(false)
	uf.fora.Store(false)
	uf.temNota.Store(true)
	reserva := svc.autorizar.Load()
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+sub+"/emitir", nil), 409)
	if a := lerNFe(t, c, id); a["status"] != "autorizada" || svc.autorizar.Load() != reserva {
		t.Fatalf("reenvio com a original autorizada: original %v, envios ao reserva %d→%d", a["status"], reserva, svc.autorizar.Load())
	}
}

// B1: enquanto a tentativa normal não tem conclusão, a substituta só sai pelo servidor reserva.
func TestNFeSVCTentativaSemConclusaoSeguraOEnvioNormalDaSubstituta(t *testing.T) {
	_, c, x, uf, svc := cenarioSVC(t, "Mercado SVC B1 Inconclusiva", true)
	id := novaNFe(t, c, x, nil)["id"].(string)
	svc.cstat.Store(778)
	sub := substituidaPelaSVC(t, c, uf, id)["id"].(string)
	svc.cstat.Store(0)

	envios := uf.autorizar.Load()
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+sub+"/emitir", nil), 409) // a SEFAZ segue fora: a original não tem conclusão
	if uf.autorizar.Load() != envios {
		t.Fatal("a substituta foi ao ambiente normal com a original sem conclusão")
	}
	// a SEFAZ volta e não tem a original: a ausência é registrada e a substituta sai normal
	uf.fora.Store(false)
	r := c.do("POST", "/v1/fiscal/nfe/"+sub+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "autorizada" || lerNFe(t, c, id)["emissao_incerta"] != false {
		t.Fatalf("substituta com a original ausente: %s", r.Body)
	}
}

// vendaSVC grava uma venda (situação «Em aberto») do cliente do cenário.
func vendaSVC(t *testing.T, c *client, x cenarioFiscal) string {
	t.Helper()
	formas := formasPorTipo(t, c)
	var sits []map[string]any
	c.do("GET", "/v1/situacoes-pedido", nil).JSON(&sits)
	sit := ""
	for _, s := range sits {
		if s["etapa"] == "venda" && s["nome"] == "Em aberto" {
			sit = s["id"].(string)
		}
	}
	r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": diaRelogio(0), "situacao_id": sit,
		"itens":    []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "20,00"}},
		"parcelas": []map[string]any{{"vencimento": diaRelogio(0), "valor": "20", "forma_id": formas["dinheiro"]}}})
	expect(t, r, 201)
	return r.M()["id"].(string)
}

// B2: excluir a substituta não libera a venda cuja nota original foi autorizada: nem «Gerar NF-e», nem o lote, criam outra.
func TestNFeSVCExcluirSubstitutaNaoLiberaAVenda(t *testing.T) {
	h, c, x, uf, svc := cenarioSVC(t, "Mercado SVC B2 Venda", true)
	venda := vendaSVC(t, c, x)
	r := c.do("POST", "/v1/fiscal/nfe/de-venda", map[string]any{"pedido_id": venda})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	svc.cstat.Store(778)
	sub := substituidaPelaSVC(t, c, uf, id)["id"].(string)
	svc.cstat.Store(0)
	sefazVolta(t, c, uf, id)
	expect(t, c.do("POST", "/v1/fiscal/nfe/excluir", map[string]any{"ids": []string{sub}}), 200)

	envios := uf.autorizar.Load()
	r = c.do("POST", "/v1/fiscal/nfe/de-venda", map[string]any{"pedido_id": venda})
	if r.Status != 409 {
		t.Fatalf("de-venda criou outra NF-e da venda já autorizada: %d %s", r.Status, r.Body)
	}
	lc := cenarioLote{h: h}
	r = c.do("POST", "/v1/fiscal/notas-lote", map[string]any{"modelo": 55, "pedido_ids": []string{venda}})
	expect(t, r, 202)
	lote := lc.esperar(t, c, r.M()["id"].(string))
	if it := itensPorPedido(lote)[venda]; it["status"] != "pulada" || uf.autorizar.Load() != envios {
		t.Fatalf("lote emitiu de novo: %v (envios %d→%d)", it, envios, uf.autorizar.Load())
	}
}

// B2: cancelar a substituta (a original foi com a mercadoria) não libera a transferência.
func TestNFeSVCCancelarSubstitutaNaoLiberaATransferencia(t *testing.T) {
	_, c, x, uf, _ := cenarioSVC(t, "Mercado SVC B2 Transferencia", true)
	filial := filialDaTransferencia(t, c)
	r := c.do("POST", "/v1/transferencias", map[string]any{"loja_origem_id": x.b.loja, "loja_destino_id": filial, "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}})
	expect(t, r, 201)
	tr := r.M()["id"].(string)
	r = c.do("POST", "/v1/fiscal/nfe/de-transferencia", map[string]any{"transferencia_id": tr})
	expect(t, r, 201)
	id := r.M()["id"].(string)
	sub := substituidaPelaSVC(t, c, uf, id)["id"].(string)
	sefazVolta(t, c, uf, id)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+sub+"/cancelar", map[string]any{"justificativa": "A mercadoria saiu com a nota normal"}), 200)
	r = c.do("POST", "/v1/fiscal/nfe/de-transferencia", map[string]any{"transferencia_id": tr})
	if r.Status != 409 {
		t.Fatalf("de-transferencia criou outra NF-e com a original autorizada: %d %s", r.Status, r.Body)
	}
}

// conciliarSVC roda o job que confere as tentativas substituídas. A fila é de todas as empresas: as dos outros testes vão para o fim.
func conciliarSVC(t *testing.T, h *harness, x cenarioFiscal) {
	t.Helper()
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE notas_fiscais SET svc_conferida_em = now() + interval '1 year'
		WHERE contingencia_substituta_id IS NOT NULL AND loja_id <> $1`, x.b.loja); err != nil {
		t.Fatal(err)
	}
	h.app.Fiscal.ConciliarSVC(context.Background())
}

// M1: pendentes que a SEFAZ nunca recebeu (ou que a consulta não alcança) não escondem a que foi autorizada; e o «Emitir»
// de outra nota não faz essas consultas.
func TestNFeSVCConciliacaoAlcancaTodasAsPendentes(t *testing.T) {
	h, c, x, uf, _ := cenarioSVC(t, "Mercado SVC M1", true)
	var ids, chaves []string
	for i := 0; i < 4; i++ {
		id := novaNFe(t, c, x, nil)["id"].(string)
		substituidaPelaSVC(t, c, uf, id)
		ids = append(ids, id)
		chaves = append(chaves, lerNFe(t, c, id)["chave"].(string))
		uf.fora.Store(false)
	}
	uf.falha.Store(chaves[0], true)
	uf.tem.Store(chaves[3], true)

	outra := novaNFe(t, c, x, nil)["id"].(string)
	antes := uf.consultar.Load()
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+outra+"/emitir", nil), 200)
	if d := uf.consultar.Load() - antes; d != 0 {
		t.Errorf("o «Emitir» consultou %d tentativas pendentes", d)
	}
	// uma por rodada: só chega à quarta se a fila girar, inclusive depois da que falha
	defer notas.AjustarConciliacaoSVCParaTeste(1)()
	for range ids {
		conciliarSVC(t, h, x)
	}
	if a := lerNFe(t, c, ids[3]); a["status"] != "autorizada" {
		t.Fatalf("a quarta pendente nunca foi conferida: %v", a["status"])
	}
}

// M2: a NF-e substituída pendente de conciliação e a duplicidade ficam na fila de ação, como na NFC-e.
func TestNFeSVCFilaDeAcao(t *testing.T) {
	_, c, x, uf, _ := cenarioSVC(t, "Mercado SVC M2", true)
	id := novaNFe(t, c, x, nil)["id"].(string)
	sub := substituidaPelaSVC(t, c, uf, id)["id"].(string)
	fila := func() []any {
		t.Helper()
		r := c.do("GET", "/v1/fiscal/nfe/contingencias", nil)
		expect(t, r, 200)
		return r.M()["items"].([]any)
	}
	f := fila()
	if len(f) != 1 || f[0].(map[string]any)["id"] != id || f[0].(map[string]any)["duplicidade"] != false {
		t.Fatalf("pendente de conciliação: %v", f)
	}
	res, err := c.h.sessaoMCP(t, c).CallTool(context.Background(), &mcp.CallToolParams{Name: "listar_contingencias_nfe", Arguments: map[string]any{}})
	if err != nil || res.IsError || !strings.Contains(textoMCP(res), id) {
		t.Fatalf("fila pelo MCP: %v %s", err, textoMCP(res))
	}
	sefazVolta(t, c, uf, id)
	f = fila()
	if len(f) != 1 || f[0].(map[string]any)["duplicidade"] != true {
		t.Fatalf("duplicidade: %v", f)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+sub+"/cancelar", map[string]any{"justificativa": "A mercadoria saiu com a nota normal"}), 200)
	if f = fila(); len(f) != 0 {
		t.Fatalf("fila depois de resolver: %v", f)
	}
}

// M4: a original recusada pelo lote não prende o cancelamento da nota do servidor reserva.
func TestNFeSVCOriginalRejeitadaLiberaOCancelamentoDaSubstituta(t *testing.T) {
	_, c, x, uf, _ := cenarioSVC(t, "Mercado SVC M4", true)
	id := novaNFe(t, c, x, nil)["id"].(string)
	uf.lote.Store(true)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 409)
	uf.fora.Store(true)
	r := c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir-svc", pedidoSVC())
	expect(t, r, 200)
	sub := r.M()["id"].(string)
	uf.fora.Store(false)
	uf.reciboCStat.Store(225)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/consultar", nil), 200)
	if a := lerNFe(t, c, id); a["status"] != "rejeitada" || a["chave"] != "" {
		t.Fatalf("original rejeitada pelo lote: %v", a)
	}
	r = c.do("POST", "/v1/fiscal/nfe/"+sub+"/cancelar", map[string]any{"justificativa": "Venda desfeita pelo cliente"})
	if r.Status != 200 {
		t.Fatalf("a nota do servidor reserva ficou sem saída: %d %s", r.Status, r.Body)
	}
}

// notaAvulsaComContas cria uma NF-e avulsa com pagamento, gera o financeiro e devolve a nota e a conta.
func notaAvulsaComContas(t *testing.T, c *client, x cenarioFiscal) (id, conta string) {
	t.Helper()
	r := c.do("POST", "/v1/fiscal/nfe", notaAvulsa(x, "Venda de mercadoria", "20", pagto(formasPorTipo(t, c)["boleto"], "20", diaRelogio(10))))
	expect(t, r, 201)
	id = r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/financeiro", nil), 200)
	cs := contasDaOrigem(t, c, "receber", "nota", id)
	if len(cs) != 1 {
		t.Fatalf("contas da nota avulsa: %v", cs)
	}
	return id, cs[0]["id"].(string)
}

// contasEm confere que o único conjunto de contas da cadeia (a mesma conta, sem recriar) está na nota «com».
func contasEm(t *testing.T, c *client, passo, conta, com string, sem ...string) {
	t.Helper()
	cs := contasDaOrigem(t, c, "receber", "nota", com)
	if len(cs) != 1 || cs[0]["id"] != conta {
		t.Fatalf("%s: a conta deveria estar na nota %s: %v", passo, com, cs)
	}
	for _, n := range sem {
		if cs := contasDaOrigem(t, c, "receber", "nota", n); len(cs) != 0 {
			t.Fatalf("%s: conta duplicada: %v", passo, cs)
		}
	}
}

// M3: um só conjunto de contas, sempre numa nota que vale. Cancelar a substituta devolve as contas à original autorizada,
// mesmo com recebimento registrado.
func TestNFeSVCFinanceiroSempreNumaNotaQueVale(t *testing.T) {
	for _, caso := range []string{"cancela substituta", "cancela substituta recebida", "cancela original"} {
		t.Run(caso, func(t *testing.T) {
			_, c, x, uf, _ := cenarioSVC(t, "Mercado SVC M3 "+caso, true)
			id, conta := notaAvulsaComContas(t, c, x)
			sub := substituidaPelaSVC(t, c, uf, id)["id"].(string)
			contasEm(t, c, "emitida pelo reserva", conta, sub, id)
			// a tentativa substituída não gera outra conta enquanto a substituta vale
			if r := c.do("POST", "/v1/fiscal/nfe/"+id+"/financeiro", nil); r.Status == 200 {
				t.Fatalf("a tentativa substituída gerou financeiro: %s", r.Body)
			}
			sefazVolta(t, c, uf, id)
			contasEm(t, c, "as duas autorizadas", conta, sub, id)
			if caso == "cancela original" {
				expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/cancelar", map[string]any{"justificativa": "Cancelamento depois da conferencia"}), 200)
				contasEm(t, c, caso, conta, sub, id)
				return
			}
			if caso == "cancela substituta recebida" {
				expect(t, c.do("POST", "/v1/financeiro/contas-a-receber/"+conta+"/baixas", map[string]any{}), 200)
			}
			expect(t, c.do("POST", "/v1/fiscal/nfe/"+sub+"/cancelar", map[string]any{"justificativa": "A mercadoria saiu com a nota normal"}), 200)
			contasEm(t, c, caso, conta, id, sub)
			expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/financeiro", nil), 200)
			contasEm(t, c, "gerar de novo na original", conta, id, sub)
		})
	}
	t.Run("original autorizada com a substituta recusada", func(t *testing.T) {
		_, c, x, uf, svc := cenarioSVC(t, "Mercado SVC M3 Recusada", true)
		id, conta := notaAvulsaComContas(t, c, x)
		svc.cstat.Store(778)
		sub := substituidaPelaSVC(t, c, uf, id)["id"].(string)
		sefazVolta(t, c, uf, id)
		contasEm(t, c, "original autorizada", conta, id, sub)
		expect(t, c.do("POST", "/v1/fiscal/nfe/excluir", map[string]any{"ids": []string{sub}}), 200)
		contasEm(t, c, "substituta excluída", conta, id, sub)
	})
}

// m2 da revisão: com a chave desligada a NFC-e offline fica como em produção hoje, com o financeiro na tentativa original.
func TestNFeSVCDesligadaNaoMoveOFinanceiroDaNFCe(t *testing.T) {
	f := &sefazEnvioPerdido{}
	h, c, x := cenarioEmissao(t, "SVC Desligada NFCe", func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }, false)
	preparaNFCeBahia(t, c, x, "Loja Bahia")
	corpo := notaBody(x, "Venda balcão", nil, "1", "20")
	corpo["pagamentos"] = []map[string]any{{"forma_id": formasPorTipo(t, c)["boleto"], "valor": "20", "vencimento": diaRelogio(10)}}
	r := c.do("POST", "/v1/fiscal/nfce", corpo)
	expect(t, r, 201)
	id := r.M()["id"].(string)
	expect(t, c.do("POST", "/v1/fiscal/nfce/"+id+"/financeiro", nil), 200)
	cs := contasDaOrigem(t, c, "receber", "nota", id)
	if len(cs) != 1 {
		t.Fatalf("contas: %v", cs)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfce/"+id+"/emitir", nil), 200)
	var sub string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT contingencia_substituta_id::text FROM notas_fiscais WHERE id=$1`, id).Scan(&sub); err != nil && err != pgx.ErrNoRows {
		t.Fatal(err)
	}
	if sub == "" {
		t.Fatal("o cenário deveria ter gerado a substituta offline")
	}
	contasEm(t, c, "NFC-e offline", cs[0]["id"].(string), id, sub)
}

// A chave da empresa só muda pela pessoa que administra, no navegador: nem chave de API, nem suporte.
func TestSuporteNaoLigaNemChaveDeAPIANFeSVC(t *testing.T) {
	c := setupSuporte(t)
	chave, _ := c.h.chaveMCP(t, c.admin, "Robô", "mcp:read", "mcp:write")
	robo := &client{h: c.h, token: chave}
	if r := robo.do("PUT", "/v1/fiscal/nfe/contingencia-svc", map[string]any{"ativa": true}); r.Status != 401 && r.Status != 403 {
		t.Fatalf("chave de API ligou a chave: %d %s", r.Status, r.Body)
	}
	c.ligar(t, "todas")
	c.permitir(t, true)
	recusadoPeloSuporte(t, c.entrar(t).do("PUT", "/v1/fiscal/nfe/contingencia-svc", map[string]any{"ativa": true}))
	if r := c.admin.do("GET", "/v1/fiscal/nfe/contingencia-svc", nil); r.M()["ativa"] != false {
		t.Fatalf("a chave mudou: %s", r.Body)
	}
}

// A loja da Bahia usa o SVC-RS (tpEmis 7), que se consulta só pela chave; a UF não atendida (582) não libera nada.
func TestNFeSVCRSNaBahiaEUFNaoAtendida(t *testing.T) {
	_, c, x, uf, svc := cenarioSVCDe(t, "Mercado SVC RS", "SVC-RS", true)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"uf": "BA", "cidade": "Salvador", "codigo_municipio": "2927408"})), 200)
	id := novaNFe(t, c, x, nil)["id"].(string)
	uf.fora.Store(true)

	svc.status.Store(582)
	r := c.do("POST", "/v1/fiscal/nfe/"+id+"/disponibilidade-svc", nil)
	expect(t, r, 200)
	if r.M()["disponivel"] != false || r.M()["autorizador"] != "SVC-RS" || !strings.Contains(r.M()["motivo"].(string), "582") {
		t.Fatalf("UF não atendida: %s", r.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir-svc", pedidoSVC()), 409)
	if a := lerNFe(t, c, id); a["chave"] != "" || a["forma_emissao"].(float64) != 1 || svc.autorizar.Load() != 0 {
		t.Fatalf("582 mexeu na nota: %v", a)
	}
	svc.status.Store(0)

	svc.cai.Store(true)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir-svc", pedidoSVC()), 409)
	a := lerNFe(t, c, id)
	if a["forma_emissao"].(float64) != 7 || a["chave"].(string)[34] != '7' || svc.enviada().TipoEmissao != 7 {
		t.Fatalf("SVC-RS: %v", a)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/consultar", nil), 200)
	if svc.consultar.Load() == 0 || uf.consultar.Load() != 0 {
		t.Fatalf("consulta da nota do SVC-RS: uf=%d svc=%d", uf.consultar.Load(), svc.consultar.Load())
	}
	svc.cai.Store(false)
	r = c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil)
	expect(t, r, 200)
	if r.M()["status"] != "autorizada" || r.M()["servidor_reserva"].(map[string]any)["autorizador"] != "SVC-RS" {
		t.Fatalf("reenvio ao SVC-RS: %s", r.Body)
	}
}
