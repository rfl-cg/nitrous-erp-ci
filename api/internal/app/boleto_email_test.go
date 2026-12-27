package app_test

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"nitrous/api/internal/financeiro"
	"nitrous/api/internal/financeiro/cnab"
	"nitrous/api/internal/platform/mail"
)

func memoriaBoleto(h *harness) *mail.Memoria { return h.app.Mail.(*mail.Memoria) }

// BOL-01: o e-mail leva o PDF, a linha digitável no corpo e o histórico da conta registra o envio; reenviar pede confirmação.
func TestBoletoEmailEnviaComPDFEReenvioPedeConfirmacao(t *testing.T) {
	h := setup(t)
	e := montarBoletos(t, h, "Boleto Email")
	ids := e.receber(t, nil)
	e.gerar(t, ids...)
	b := e.boletos(t, "")[0]
	linha := b["linha_digitavel"].(string)
	antes := len(memoriaBoleto(h).Todas())

	r := e.c.do("POST", "/v1/financeiro/contas-a-receber/"+ids[0]+"/enviar-boleto", map[string]any{})
	expect(t, r, 200)
	if r.M()["status"] != "enviado" || r.M()["para"] != "mercadoexemplo@empresa.com.br" {
		t.Fatalf("envio: %s", r.Body)
	}
	msgs := memoriaBoleto(h).Todas()
	if len(msgs) != antes+1 {
		t.Fatalf("e-mails: %d", len(msgs)-antes)
	}
	m := msgs[len(msgs)-1]
	if m.Para != "mercadoexemplo@empresa.com.br" || !strings.Contains(m.Corpo, linha) || !strings.Contains(m.Assunto, "Boleto bancário") || strings.Contains(m.Corpo, "[") {
		t.Fatalf("e-mail: %+v", m)
	}
	var pdf *mail.Anexo
	for i := range m.Anexos {
		if m.Anexos[i].Tipo == "application/pdf" {
			pdf = &m.Anexos[i]
		}
	}
	if pdf == nil || !bytes.HasPrefix(pdf.Dados, []byte("%PDF")) || !strings.HasSuffix(pdf.Nome, ".pdf") {
		t.Fatalf("anexo do boleto ausente: %+v", m.Anexos)
	}

	// histórico da conta e do boleto
	ev := e.c.do("GET", "/v1/financeiro/contas-a-receber/"+ids[0]+"/eventos", nil)
	if !strings.Contains(string(ev.Body), "boleto_enviado") {
		t.Fatalf("histórico sem o envio: %s", ev.Body)
	}

	// a aba «Envios» da conta (FIN-06/07) mostra o boleto, como mostra o Pix, o recibo e a fatura: um só histórico de e-mails
	en := e.c.do("GET", "/v1/financeiro/contas-a-receber/"+ids[0]+"/envios", nil)
	if !strings.Contains(string(en.Body), `"documento":"boleto"`) || !strings.Contains(string(en.Body), `"status":"enviado"`) {
		t.Fatalf("aba Envios sem o boleto: %s", en.Body)
	}

	// reenvio sem confirmar: 409, nada sai; confirmado: sai de novo
	expect(t, e.c.do("POST", "/v1/financeiro/contas-a-receber/"+ids[0]+"/enviar-boleto", map[string]any{}), 409)
	if len(memoriaBoleto(h).Todas()) != antes+1 {
		t.Fatal("o reenvio sem confirmar mandou e-mail")
	}
	r = e.c.do("POST", "/v1/financeiro/contas-a-receber/"+ids[0]+"/enviar-boleto", map[string]any{"reenviar": true, "para": "outro@nitrous.test"})
	expect(t, r, 200) // o dono da empresa tem config.gerais: endereço livre, registrado no histórico
	if len(memoriaBoleto(h).Todas()) != antes+2 || memoriaBoleto(h).Todas()[antes+1].Para != "outro@nitrous.test" {
		t.Fatalf("reenvio: %s", r.Body)
	}
	ev = e.c.do("GET", "/v1/financeiro/contas-a-receber/"+ids[0]+"/eventos", nil)
	if !strings.Contains(string(ev.Body), "boleto_destino_alterado") || !strings.Contains(string(ev.Body), "outro@nitrous.test") || !strings.Contains(string(ev.Body), "mercadoexemplo@empresa.com.br") {
		t.Fatalf("troca de destino fora do histórico: %s", ev.Body)
	}
	// WhatsApp: desligado neste ambiente (chave geral) e nada é enviado
	expect(t, e.c.do("POST", "/v1/financeiro/contas-a-receber/"+ids[0]+"/enviar-boleto", map[string]any{"canal": "whatsapp"}), 409)
}

func TestBoletoEmailErrosClaros(t *testing.T) {
	h := setup(t)
	e := montarBoletos(t, h, "Boleto Email Erros")
	ids := e.receber(t, nil)
	// sem boleto
	r := e.c.do("POST", "/v1/financeiro/contas-a-receber/"+ids[0]+"/enviar-boleto", map[string]any{})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "não tem boleto") {
		t.Fatalf("mensagem: %s", r.Body)
	}
	e.gerar(t, ids...)
	// cliente sem e-mail
	c := clientePJ("42407426000104", "Sem Email")
	delete(c, "email")
	r = e.c.do("POST", "/v1/clientes", c)
	expect(t, r, 201)
	semEmail := e.receber(t, map[string]any{"pessoa_id": r.M()["id"]})
	e.gerar(t, semEmail...)
	antes := len(memoriaBoleto(h).Todas())
	r = e.c.do("POST", "/v1/financeiro/contas-a-receber/"+semEmail[0]+"/enviar-boleto", map[string]any{})
	expect(t, r, 422)
	if !strings.Contains(string(r.Body), "e-mail") || len(memoriaBoleto(h).Todas()) != antes {
		t.Fatalf("sem e-mail: %s", r.Body)
	}
	expect(t, e.c.do("POST", "/v1/financeiro/contas-a-receber/"+ids[0]+"/enviar-boleto", map[string]any{"para": "invalido"}), 422)
	expect(t, e.c.do("POST", "/v1/financeiro/contas-a-receber/"+uuidZero+"/enviar-boleto", map[string]any{}), 404)
}

func TestBoletoEmailLoteComFalhaParcial(t *testing.T) {
	h := setup(t)
	e := montarBoletos(t, h, "Boleto Email Lote")
	ok1, ok2, semBoleto, jaEnviado := e.receber(t, nil)[0], e.receber(t, nil)[0], e.receber(t, nil)[0], e.receber(t, nil)[0]
	e.gerar(t, ok1, ok2, jaEnviado)
	expect(t, e.c.do("POST", "/v1/financeiro/contas-a-receber/"+jaEnviado+"/enviar-boleto", map[string]any{}), 200)
	antes := len(memoriaBoleto(h).Todas())

	pedido := map[string]any{"lancamento_ids": []string{ok1, semBoleto, jaEnviado, ok2, uuidZero}}
	r := e.c.do("POST", "/v1/financeiro/contas-a-receber/enviar-boleto-lote", pedido)
	expect(t, r, 200)
	m := r.M()
	if m["enviados"].(float64) != 2 || m["ja_enviados"].(float64) != 1 || m["erros"].(float64) != 2 {
		t.Fatalf("lote: %s", r.Body)
	}
	itens := m["itens"].([]any)
	status := []string{"enviado", "erro", "ja_enviado", "enviado", "erro"}
	for i, it := range itens {
		if it.(map[string]any)["status"] != status[i] || it.(map[string]any)["mensagem"] == "" {
			t.Fatalf("item %d: %v", i, it)
		}
	}
	if len(memoriaBoleto(h).Todas()) != antes+2 {
		t.Fatalf("e-mails do lote: %d", len(memoriaBoleto(h).Todas())-antes)
	}
	// confirmando o reenvio, o que já saiu sai de novo
	pedido["reenviar"] = true
	pedido["lancamento_ids"] = []string{jaEnviado}
	r = e.c.do("POST", "/v1/financeiro/contas-a-receber/enviar-boleto-lote", pedido)
	expect(t, r, 200)
	if r.M()["enviados"].(float64) != 1 {
		t.Fatalf("reenvio em lote: %s", r.Body)
	}
	expect(t, e.c.do("POST", "/v1/financeiro/contas-a-receber/enviar-boleto-lote", map[string]any{"lancamento_ids": []string{}}), 422)
	onze := make([]string, 11)
	for i := range onze {
		onze[i] = uuidZero
	}
	expect(t, e.c.do("POST", "/v1/financeiro/contas-a-receber/enviar-boleto-lote", map[string]any{"lancamento_ids": onze}), 422) // a tela envia em levas de 10
}

func TestBoletoEmailPermissoesEIsolamento(t *testing.T) {
	h := setup(t)
	a := montarBoletos(t, h, "Boleto Email A")
	bb := montarBoletos(t, h, "Boleto Email B")
	ids := a.receber(t, nil)
	a.gerar(t, ids...)
	antes := len(memoriaBoleto(h).Todas())

	soVer := pixUsuario(t, h, a.c, "SoVerBoleto", "financeiro.boletos.ver", "financeiro.receber.ver")
	expect(t, soVer.do("POST", "/v1/financeiro/contas-a-receber/"+ids[0]+"/enviar-boleto", map[string]any{}), 403) // enviar é ação: precisa de editar
	semPerm := pixUsuario(t, h, a.c, "SemBoleto", "financeiro.receber.ver")
	expect(t, semPerm.do("POST", "/v1/financeiro/contas-a-receber/"+ids[0]+"/enviar-boleto", map[string]any{}), 403)
	expect(t, semPerm.do("POST", "/v1/financeiro/contas-a-receber/enviar-boleto-lote", map[string]any{"lancamento_ids": ids}), 403)
	expect(t, h.anon().do("POST", "/v1/financeiro/contas-a-receber/"+ids[0]+"/enviar-boleto", map[string]any{}), 401)
	comPerm := pixUsuario(t, h, a.c, "ComBoleto", "financeiro.boletos.editar", "financeiro.receber.ver")
	expect(t, comPerm.do("POST", "/v1/financeiro/contas-a-receber/"+ids[0]+"/enviar-boleto", map[string]any{"para": "qualquer@fora.nitrous.test"}), 403) // endereço livre exige config.gerais
	expect(t, comPerm.do("POST", "/v1/financeiro/contas-a-receber/"+ids[0]+"/enviar-boleto", map[string]any{"para": "MercadoExemplo@empresa.com.br"}), 200)
	if len(memoriaBoleto(h).Todas()) != antes+1 {
		t.Fatal("o envio recusado mandou e-mail")
	}

	// a empresa B não alcança a conta da A, nem em lote
	expect(t, bb.c.do("POST", "/v1/financeiro/contas-a-receber/"+ids[0]+"/enviar-boleto", map[string]any{}), 404)
	r := bb.c.do("POST", "/v1/financeiro/contas-a-receber/enviar-boleto-lote", map[string]any{"lancamento_ids": ids})
	expect(t, r, 200)
	if r.M()["erros"].(float64) != 1 || r.M()["enviados"].(float64) != 0 {
		t.Fatalf("B enviou boleto da A: %s", r.Body)
	}
	if len(memoriaBoleto(h).Todas()) != antes+1 {
		t.Fatal("e-mail a mais")
	}
}

func TestBoletoEmailTravaECota(t *testing.T) {
	h := setup(t)
	e := montarBoletos(t, h, "Boleto Email Cota")
	ids := []string{e.receber(t, nil)[0], e.receber(t, nil)[0]}
	e.gerar(t, ids...)
	ctx := context.Background()
	var tenant, loja string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM tenants WHERE nome = 'Boleto Email Cota'`).Scan(&tenant)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM lojas WHERE tenant_id = $1`, tenant).Scan(&loja)
	var b0, b1 string
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM boletos WHERE lancamento_id = $1`, ids[0]).Scan(&b0)
	h.db.Sys.QueryRow(ctx, `SELECT id::text FROM boletos WHERE lancamento_id = $1`, ids[1]).Scan(&b1)
	envio := func(boleto, lanc, status, idade string) {
		t.Helper()
		if _, err := h.db.Sys.Exec(ctx, `INSERT INTO boleto_envios (tenant_id, loja_id, boleto_id, lancamento_id, canal, tentativa, status, created_at)
			VALUES ($1, $2, $3, $4, 'email', (SELECT coalesce(max(tentativa),0)+1 FROM boleto_envios WHERE boleto_id = $3), $5, now() - $6::interval)`, tenant, loja, boleto, lanc, status, idade); err != nil {
			t.Fatal(err)
		}
	}
	antes := len(memoriaBoleto(h).Todas())

	// envio em andamento: o segundo pedido espera (409) e nada sai; travado há mais de 10 min não bloqueia
	envio(b0, ids[0], "enviando", "1 minute")
	r := e.c.do("POST", "/v1/financeiro/contas-a-receber/"+ids[0]+"/enviar-boleto", map[string]any{})
	expect(t, r, 409)
	if !strings.Contains(string(r.Body), "em andamento") || len(memoriaBoleto(h).Todas()) != antes {
		t.Fatalf("trava: %s", r.Body)
	}
	h.db.Sys.Exec(ctx, `UPDATE boleto_envios SET created_at = now() - interval '30 minutes' WHERE boleto_id = $1`, b0)
	expect(t, e.c.do("POST", "/v1/financeiro/contas-a-receber/"+ids[0]+"/enviar-boleto", map[string]any{}), 200)
	var st string
	h.db.Sys.QueryRow(ctx, `SELECT status FROM boleto_envios WHERE boleto_id = $1 ORDER BY tentativa DESC LIMIT 1`, b0).Scan(&st)
	if st != "enviado" {
		t.Fatalf("registro do envio: %s", st)
	}

	// cota de 300 por hora: cheia, o próximo (e o reenvio) é recusado com 429
	for i := 0; i < 300; i++ {
		envio(b0, ids[0], "enviado", "10 minutes")
	}
	r = e.c.do("POST", "/v1/financeiro/contas-a-receber/"+ids[1]+"/enviar-boleto", map[string]any{})
	expect(t, r, 429)
	expect(t, e.c.do("POST", "/v1/financeiro/contas-a-receber/"+ids[0]+"/enviar-boleto", map[string]any{"reenviar": true}), 429)
	lote := e.c.do("POST", "/v1/financeiro/contas-a-receber/enviar-boleto-lote", map[string]any{"lancamento_ids": []string{ids[1]}})
	expect(t, lote, 200)
	if lote.M()["erros"].(float64) != 1 || !strings.Contains(string(lote.Body), "Limite") {
		t.Fatalf("lote na cota: %s", lote.Body)
	}
	// a hora passou: libera
	h.db.Sys.Exec(ctx, `UPDATE boleto_envios SET created_at = now() - interval '2 hours'`)
	expect(t, e.c.do("POST", "/v1/financeiro/contas-a-receber/"+ids[1]+"/enviar-boleto", map[string]any{}), 200)

	// isolamento: a tabela é por empresa
	outra := montarBoletos(t, h, "Boleto Email Cota B")
	_ = outra
	var n int
	if err := h.db.App.QueryRow(ctx, `SELECT count(*) FROM boleto_envios`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("RLS em boleto_envios: %d (%v)", n, err)
	}
}

func codigoBarrasDeTeste() string {
	base := "0019" + "9999" + "0000050000" + "0000000123456789012345678"[:25] // 4 + (DV) + 4 + 10 + 25 = 44
	c := base[:4] + "0" + base[4:]
	return c[:4] + fmt.Sprint(cnab.Mod11Barras(c[:4]+c[5:])) + c[5:]
}

func TestPDFBoletoDesenhaCodigoDeBarras(t *testing.T) {
	d := financeiro.BoletoDetalhe{}
	d.BancoNome, d.Banco, d.BancoDV, d.Homologado = "Banco do Brasil", "001", "9", true
	d.NossoNumero, d.Vencimento, d.Emissao, d.Valor = "123", "2026-12-10", "2026-12-01", "500.00"
	d.LinhaDigitavel = "00190.00009 01234.567890 12345.678901 1 99990000050000"
	d.CodigoBarras = codigoBarrasDeTeste()
	d.Carteira, d.Especie, d.Aceite = "17", "DM", true
	d.Instrucoes = []string{"Não receber após o vencimento", "Cobrar juros e multa de mora, uma instrução bem longa que precisa quebrar a linha dentro da caixa de instruções do boleto"}
	d.PixCopiaECola = "00020126580014br.gov.bcb.pix"
	pdf, err := financeiro.PDFBoleto(d)
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF")) || len(pdf) < 1000 {
		t.Fatalf("pdf: %v (%d bytes)", err, len(pdf))
	}
	for _, ruim := range []string{"", "123", strings.Repeat("1", 44), strings.Repeat("a", 44)} { // sem 44 dígitos ou com DV errado
		d.CodigoBarras = ruim
		if _, err := financeiro.PDFBoleto(d); err == nil {
			t.Fatalf("aceitou o código %q", ruim)
		}
	}
}
