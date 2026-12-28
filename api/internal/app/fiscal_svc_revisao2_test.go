package app_test

// svc-55, segunda rodada da revisão: a nota do servidor reserva sem resposta tem saída, não é anunciada como segunda NF-e válida
// e o financeiro da operação não se duplica nem se perde.

import (
	"context"
	"strings"
	"testing"
	"time"
)

// duasSemResposta deixa a tentativa normal «a» e a nota do servidor reserva «b» sem resposta; a SEFAZ segue fora.
func duasSemResposta(t *testing.T, c *client, x cenarioFiscal, uf *sefazUF, svc *sefazReserva) (a, b string) {
	t.Helper()
	a = novaNFe(t, c, x, nil)["id"].(string)
	enviarSemResposta(t, c, uf, a)
	svc.cai.Store(true)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+a+"/emitir-svc", pedidoSVC()), 409)
	svc.cai.Store(false)
	b, _ = lerNFe(t, c, a)["contingencia_substituta_id"].(string)
	if b == "" {
		t.Fatal("o cenário deveria ter gerado a nota do servidor reserva")
	}
	return a, b
}

func consultarNFe(t *testing.T, c *client, id string) string {
	t.Helper()
	r := c.do("POST", "/v1/fiscal/nfe/"+id+"/consultar", nil)
	expect(t, r, 200)
	m, _ := r.M()["motivo"].(string)
	return m
}

func filaNFe(t *testing.T, c *client) []any {
	t.Helper()
	r := c.do("GET", "/v1/fiscal/nfe/contingencias", nil)
	expect(t, r, 200)
	return r.M()["items"].([]any)
}

func excluirNota(c *client, id string) resp {
	return c.do("POST", "/v1/fiscal/nfe/excluir", map[string]any{"ids": []string{id}})
}

// N1: com a original autorizada, o 217 da nota do servidor reserva fica registrado; ela pode ser excluída e o aviso some.
func TestNFeSVCReservaQueNaoConstaTemSaida(t *testing.T) {
	_, c, x, uf, svc := cenarioSVC(t, "Mercado SVC N1", true)
	a, b := duasSemResposta(t, c, x, uf, svc)
	sefazVolta(t, c, uf, a)

	// logo depois do envio o 217 ainda não prova nada
	if m := consultarNFe(t, c, b); !strings.Contains(m, "recente") {
		t.Fatalf("217 logo após o envio: %q", m)
	}
	if n := lerNFe(t, c, b); n["emissao_incerta"] != true || n["chave"] == "" {
		t.Fatalf("a ausência não podia valer ainda: %v", n)
	}
	expect(t, excluirNota(c, b), 409)

	envelhecerEnvio(t, c.h, b)
	consultarNFe(t, c, b)
	n := lerNFe(t, c, b)
	if n["emissao_incerta"] != false || n["status"] != "rejeitada" || n["cstat"].(float64) != 217 || n["forma_emissao"].(float64) != 1 || n["chave"] != "" {
		t.Fatalf("o 217 deveria devolver a nota à emissão normal, recusada: %v", n)
	}
	var trilha int
	if err := c.h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM audit_log WHERE entidade_id = $1 AND acao = 'conciliacao_ausencia_confirmada'
		AND dados->>'cstat' = '217' AND length(dados->>'chave') = 44 AND dados->>'autorizador' = 'SVC-AN'`, b).Scan(&trilha); err != nil || trilha != 1 {
		t.Fatalf("a consulta deveria ficar na auditoria: %d %v", trilha, err)
	}
	if m, _ := n["motivo"].(string); strings.Contains(m, "emitida de novo ou") {
		t.Fatalf("com a original autorizada não se promete reenvio: %q", m)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+b+"/emitir", nil), 409) // a original está autorizada
	orig := lerNFe(t, c, a)
	if alerta, _ := orig["alerta"].(string); alerta != "" {
		t.Fatalf("aviso depois da ausência provada: %q", alerta)
	}
	if f := filaNFe(t, c); len(f) != 0 {
		t.Fatalf("fila: %v", f)
	}
	expect(t, excluirNota(c, b), 200)
}

// R1: com a chave divergente registrada (539), o 217 da consulta não apaga o conflito; a saída continua sendo «Conciliar».
func TestNFeSVCReservaComChaveDivergenteNaoPerdeOConflito(t *testing.T) {
	_, c, x, uf, svc := cenarioSVC(t, "Mercado SVC R1", true)
	a := novaNFe(t, c, x, nil)["id"].(string)
	enviarSemResposta(t, c, uf, a)
	svc.duplicada.Store(true)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+a+"/emitir-svc", pedidoSVC()), 409)
	b, _ := lerNFe(t, c, a)["contingencia_substituta_id"].(string)
	outra, _ := svc.outra.Load().(string)

	envelhecerEnvio(t, c.h, b)
	consultarNFe(t, c, b)
	n := lerNFe(t, c, b)
	dv, _ := n["divergencia"].(map[string]any)
	if n["status"] != "rascunho" || n["emissao_incerta"] != true || n["cstat"] != float64(539) || dv == nil || dv["chave_sefaz"] != outra {
		t.Fatalf("a consulta apagou o conflito de chave: %v", n)
	}
	expect(t, excluirNota(c, b), 409)

	expect(t, c.do("POST", "/v1/fiscal/nfe/"+b+"/conciliar", map[string]any{"acao": "desistir"}), 200)
	if n := lerNFe(t, c, b); n["emissao_incerta"] != false || n["status"] != "rejeitada" || n["forma_emissao"] != float64(1) {
		t.Fatalf("desistir: %v", n)
	}
}

// N1: sem a original autorizada, a nota que o servidor reserva não tem pode ser emitida de novo, com o mesmo número.
func TestNFeSVCReservaQueNaoConstaPodeReenviar(t *testing.T) {
	_, c, x, uf, svc := cenarioSVC(t, "Mercado SVC N1 Reenvio", true)
	_, b := duasSemResposta(t, c, x, uf, svc)
	numero := lerNFe(t, c, b)["numero"]
	envelhecerEnvio(t, c.h, b)
	consultarNFe(t, c, b) // o servidor reserva responde; a SEFAZ da UF segue fora
	r := c.do("POST", "/v1/fiscal/nfe/"+b+"/emitir-svc", pedidoSVC())
	expect(t, r, 200)
	if r.M()["id"] != b || r.M()["numero"] != numero || r.M()["status"] != "autorizada" {
		t.Fatalf("reenvio: %s", r.Body)
	}
}

// A ausência da tentativa normal também só vale depois do envio.
func TestNFeSVCAusenciaDaOriginalSoValeDepoisDoEnvio(t *testing.T) {
	_, c, x, uf, _ := cenarioSVC(t, "Mercado SVC N1 Original", true)
	id := novaNFe(t, c, x, nil)["id"].(string)
	uf.fora.Store(true)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir", nil), 409)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+id+"/emitir-svc", pedidoSVC()), 200)
	uf.fora.Store(false)
	if m := consultarNFe(t, c, id); !strings.Contains(m, "recente") {
		t.Fatalf("217 logo após o envio: %q", m)
	}
	if n := lerNFe(t, c, id); n["emissao_incerta"] != true {
		t.Fatalf("a ausência não podia valer ainda: %v", n)
	}
	envelhecerEnvio(t, c.h, id)
	consultarNFe(t, c, id)
	if n := lerNFe(t, c, id); n["emissao_incerta"] != false {
		t.Fatalf("a ausência deveria valer: %v", n)
	}
}

// N2: a nota do servidor reserva sem resposta não é uma segunda NF-e válida, e a original não se cancela enquanto ela não se resolve.
func TestNFeSVCReservaSemRespostaNaoEDuplicidade(t *testing.T) {
	h, c, x, uf, svc := cenarioSVC(t, "Mercado SVC N2", true)
	a, b := duasSemResposta(t, c, x, uf, svc)
	sefazVolta(t, c, uf, a)

	n := lerNFe(t, c, a)
	alerta, _ := n["alerta"].(string)
	if !strings.Contains(alerta, "sem resposta") || strings.Contains(alerta, "duas NF-e") || strings.Contains(n["motivo"].(string), "não acompanhou") {
		t.Fatalf("aviso da original: %q / %v", alerta, n["motivo"])
	}
	if lista := string(c.do("GET", "/v1/fiscal/nfe", nil).Body); strings.Contains(lista, `"contingencia":"duplicada"`) {
		t.Fatalf("selo de duplicidade sem duas notas: %s", lista)
	}
	f := filaNFe(t, c)
	if len(f) != 1 || f[0].(map[string]any)["id"] != b || f[0].(map[string]any)["duplicidade"] != false {
		t.Fatalf("a fila deveria pedir a conferência da nota do servidor reserva: %v", f)
	}
	r := c.do("POST", "/v1/fiscal/nfe/"+a+"/cancelar", map[string]any{"justificativa": "Cancelamento da nota original"})
	if r.Status != 409 || !strings.Contains(string(r.Body), "sem resposta") {
		t.Fatalf("cancelou a original com a outra sem resposta: %d %s", r.Status, r.Body)
	}

	// o job também confere essa nota: se o servidor reserva a tinha autorizado, aí sim são duas
	svc.temNota.Store(true)
	conciliarSVC(t, h, x)
	if nb := lerNFe(t, c, b); nb["status"] != "autorizada" {
		t.Fatalf("o job não conferiu a nota do servidor reserva: %v", nb["status"])
	}
	if alerta, _ = lerNFe(t, c, a)["alerta"].(string); !strings.Contains(alerta, "duas NF-e") {
		t.Fatalf("duplicidade real: %q", alerta)
	}
}

// N3: duas notas autorizadas da mesma operação avulsa geram o financeiro uma de cada vez, e só uma.
func TestNFeSVCGerarFinanceiroEmSerieNaCadeia(t *testing.T) {
	h, c, x, uf, _ := cenarioSVC(t, "Mercado SVC N3", true)
	r := c.do("POST", "/v1/fiscal/nfe", notaAvulsa(x, "Venda de mercadoria", "20", pagto(formasPorTipo(t, c)["boleto"], "20", diaRelogio(10))))
	expect(t, r, 201)
	a := r.M()["id"].(string)
	b := substituidaPelaSVC(t, c, uf, a)["id"].(string)
	sefazVolta(t, c, uf, a)

	ctx := context.Background()
	tx, err := h.db.Sys.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT 1 FROM notas_fiscais WHERE id = $1 FOR UPDATE`, a); err != nil {
		t.Fatal(err)
	}
	feito := make(chan resp, 1)
	go func() { feito <- c.do("POST", "/v1/fiscal/nfe/"+b+"/financeiro", nil) }()
	select {
	case r = <-feito:
		t.Fatalf("«Gerar financeiro» não esperou a outra nota da operação: %d %s", r.Status, r.Body)
	case <-time.After(1500 * time.Millisecond):
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	expect(t, <-feito, 200)
	expect(t, c.do("POST", "/v1/fiscal/nfe/"+a+"/financeiro", nil), 409)
}

// Cobertura: a devolução com a NF-e substituída não gera outra nota.
func TestNFeSVCDevolucaoComNotaSubstituida(t *testing.T) {
	h, c, x, uf, svc := cenarioSVC(t, "Mercado SVC Devolucao", true)
	// só uma venda concretizada se devolve
	r := c.do("POST", "/v1/vendas", map[string]any{"cliente_id": x.cliente, "data": "2026-11-08", "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1", "valor_unit": "20"}}})
	expect(t, r, 201)
	venda := r.M()["id"].(string)
	origemAutorizada(t, h, c, venda, notaBody(x, "Venda de mercadoria", destCompleto, "1", "20"))
	r = c.do("POST", "/v1/devolucoes", map[string]any{"pedido_id": venda, "tipo": "devolucao", "destino": "vale", "itens": []map[string]any{{"ordem": 1, "quantidade": "1"}}})
	expect(t, r, 201)
	in := map[string]any{"id": r.M()["id"], "tipo": "venda"}
	r = c.do("POST", rotaNFeDevolucao, in)
	expect(t, r, 200)
	a := r.M()["id"].(string)
	svc.cstat.Store(778)
	b := substituidaPelaSVC(t, c, uf, a)["id"].(string)
	svc.cstat.Store(0)
	sefazVolta(t, c, uf, a)
	expect(t, excluirNota(c, b), 200)
	envios := uf.autorizar.Load()
	r = c.do("POST", rotaNFeDevolucao, in)
	expect(t, r, 200)
	if r.M()["id"] != a || uf.autorizar.Load() != envios {
		t.Fatalf("a devolução ganhou outra NF-e: %s", r.Body)
	}
}

// Cobertura: a automação da situação da venda não emite uma segunda NF-e da operação.
func TestNFeSVCSituacaoDaVendaNaoDuplica(t *testing.T) {
	_, c, x, uf, svc := cenarioSVC(t, "Mercado SVC Situacao", true)
	var situacoes []string
	for _, nome := range []string{"Faturar", "Faturar de novo"} {
		r := c.do("POST", "/v1/situacoes-pedido/venda", map[string]any{"nome": nome, "cor": "verde", "nota_produto": "emitir"})
		expect(t, r, 201)
		situacoes = append(situacoes, r.M()["id"].(string))
	}
	venda := vendaSVC(t, c, x)
	mudar := func(sit string) {
		t.Helper()
		expect(t, c.do("PUT", "/v1/vendas/"+venda+"/situacao", map[string]any{"situacao_id": sit}), 200)
	}
	notas := func() (ids []string) {
		var l struct{ Items []map[string]any }
		c.do("GET", "/v1/fiscal/nfe?per_page=100", nil).JSON(&l)
		for _, n := range l.Items {
			if n["pedido_id"] == venda {
				ids = append(ids, n["id"].(string))
			}
		}
		return ids
	}
	uf.fora.Store(true)
	mudar(situacoes[0])
	ids := notas()
	if len(ids) != 1 {
		t.Fatalf("notas da venda: %v", ids)
	}
	a := ids[0]
	envelhecerEnvio(t, c.h, a)
	svc.cstat.Store(778)
	r := c.do("POST", "/v1/fiscal/nfe/"+a+"/emitir-svc", pedidoSVC())
	expect(t, r, 200)
	svc.cstat.Store(0)
	sefazVolta(t, c, uf, a)
	envios, reserva := uf.autorizar.Load(), svc.autorizar.Load()
	mudar(situacoes[1])
	mudar(situacoes[0])
	if len(notas()) != 2 || uf.autorizar.Load() != envios || svc.autorizar.Load() != reserva {
		t.Fatalf("a automação emitiu de novo: %v (uf %d→%d, reserva %d→%d)", notas(), envios, uf.autorizar.Load(), reserva, svc.autorizar.Load())
	}
}
