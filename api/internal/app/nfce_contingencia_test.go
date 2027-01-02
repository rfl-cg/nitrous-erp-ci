package app_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"nitrous/api/internal/fiscal"
	"nitrous/api/internal/fiscal/sefaz"
)

// preparaNFCeBahia configura a loja (Bahia, Simples) e devolve o corpo de uma venda à vista em dinheiro para emitir a NFC-e.
func preparaNFCeBahia(t *testing.T, c *client, x cenarioFiscal, razao string) (map[string]any, map[string]any) {
	t.Helper()
	cfg := configBody(map[string]any{"razao_social": razao, "crt": 1, "uf": "BA", "cidade": "Salvador", "codigo_municipio": "2927408", "csc": "12345678901234567890123456789012"})
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
	var formas []map[string]any
	c.do("GET", "/v1/formas-pagamento", nil).JSON(&formas)
	var dinheiro string
	for _, f := range formas {
		if f["tipo"] == "dinheiro" {
			dinheiro = f["id"].(string)
		}
	}
	return cfg, map[string]any{"chave": "nfce-contingencia", "emitir_nfce": true, "itens": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}, "pagamentos": []map[string]any{{"forma_id": dinheiro, "valor": "20"}}}
}

// sefazEnvioPerdido recebe o envio normal e perde a resposta; a consulta depois diz que a chave não consta (217).
type sefazEnvioPerdido struct {
	sefazFalsa
	ultimoCancelamento atomic.Pointer[fiscal.Evento]
	processouLote      atomic.Bool // a SEFAZ acabou processando o lote antigo: a consulta passa a responder 100
}

func (f *sefazEnvioPerdido) Autorizar(ctx context.Context, n fiscal.Nota) (fiscal.Retorno, error) {
	if n.TipoEmissao == 1 {
		f.autorizar.Add(1)
		return fiscal.Retorno{}, errors.New("timeout aguardando a SEFAZ")
	}
	return f.sefazFalsa.Autorizar(ctx, n)
}
func (f *sefazEnvioPerdido) Consultar(_ context.Context, chave string) (fiscal.Retorno, error) {
	f.consultar.Add(1)
	if f.processouLote.Load() {
		return fiscal.Retorno{CStat: 100, XMotivo: "Autorizado o uso da NF-e", Chave: chave, Protocolo: "135260000000777"}, nil
	}
	return fiscal.Retorno{CStat: 217, XMotivo: "NF-e nao consta na base de dados da SEFAZ"}, nil
}
func (f *sefazEnvioPerdido) Cancelar(ctx context.Context, ev fiscal.Evento) (fiscal.Retorno, error) {
	f.ultimoCancelamento.Store(&ev)
	return f.sefazFalsa.Cancelar(ctx, ev)
}

func (f *sefazEnvioPerdido) PrepararOffline(_ context.Context, n fiscal.Nota) (fiscal.DocumentoContingencia, error) {
	b, k, err := sefaz.GerarXML(n)
	return fiscal.DocumentoContingencia{XML: b, Chave: k, Simulado: true}, err
}

// Achado 1 da revisão: um número que já foi transmitido normalmente não pode voltar em outro documento offline,
// nem quando a consulta devolve 217. A tentativa original fica para conciliação e a contingência usa outro número.
func TestNFCeVendaContingenciaNaoReusaNumeroTransmitido(t *testing.T) {
	f := &sefazEnvioPerdido{}
	h, c, x := cenarioEmissao(t, "Contingencia Numero Novo", func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }, false)
	_, in := preparaNFCeBahia(t, c, x, "Loja Bahia")
	r := vendaNFCe(t, h, c, x, in)
	expect(t, r, 201)
	if r.M()["nfce_token"] == nil {
		t.Fatalf("sem cupom: %s", r.Body)
	}

	type linha struct {
		id, status           string
		numero               int64
		forma                int
		chave                string
		substituta, pedidoID *string
	}
	var linhas []linha
	rows, err := h.db.Sys.Query(context.Background(), `SELECT id::text,status,numero,forma_emissao::int,coalesce(chave,''),contingencia_substituta_id::text,pedido_id::text FROM notas_fiscais WHERE modelo=65 ORDER BY numero`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var l linha
		if err := rows.Scan(&l.id, &l.status, &l.numero, &l.forma, &l.chave, &l.substituta, &l.pedidoID); err != nil {
			t.Fatal(err)
		}
		linhas = append(linhas, l)
	}
	rows.Close()
	if len(linhas) != 2 {
		t.Fatalf("esperava a tentativa normal e a substituta, veio %d notas: %+v", len(linhas), linhas)
	}
	orig, sub := linhas[0], linhas[1]
	if orig.forma != 1 || sub.forma != 9 || orig.numero == sub.numero {
		t.Fatalf("o número da tentativa transmitida foi reutilizado: %+v / %+v", orig, sub)
	}
	if orig.substituta == nil || *orig.substituta != sub.id || sub.pedidoID == nil || orig.chave == "" || orig.chave[34] != '1' || sub.chave[34] != '9' {
		t.Fatalf("a tentativa original deve ficar ligada à substituta, com a chave normal preservada: %+v / %+v", orig, sub)
	}

	// O documento offline nasce agora: dhEmi não herda a data da tentativa original nem fica antes do dhCont.
	var depois, naoAntesDhCont bool
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT s.emissao > o.emissao, s.emissao >= s.contingencia_em FROM notas_fiscais o, notas_fiscais s WHERE o.id=$1 AND s.id=$2`, orig.id, sub.id).Scan(&depois, &naoAntesDhCont); err != nil || !depois || !naoAntesDhCont {
		t.Fatalf("data de emissão da substituta: depois da original=%v, não antes do dhCont=%v (%v)", depois, naoAntesDhCont, err)
	}

	// A fila e o cupom são da substituta; a tentativa original não entra na fila e não se emite de novo.
	var fila struct {
		Items []map[string]any
		Total int
	}
	c.do("GET", "/v1/fiscal/nfce/contingencias", nil).JSON(&fila)
	if fila.Total != 1 || fila.Items[0]["id"] != sub.id || fila.Items[0]["token"] != r.M()["nfce_token"] {
		t.Fatalf("fila: %+v; venda: %s", fila, r.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfce/"+orig.id+"/emitir", nil), 409)
	original := c.do("GET", "/v1/fiscal/nfce/"+orig.id, nil).M()
	if original["editavel"] == true || original["contingencia_substituta_id"] != sub.id {
		t.Fatalf("original: %v", original)
	}

	// Repetir a venda devolve a mesma venda e o mesmo cupom, sem gerar outra nota nem outro número.
	rep := vendaNFCe(t, h, c, x, in)
	expect(t, rep, 201)
	if rep.M()["id"] != r.M()["id"] || rep.M()["nfce_token"] != r.M()["nfce_token"] {
		t.Fatalf("repetição: %s", rep.Body)
	}
	var total int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM notas_fiscais WHERE modelo=65`).Scan(&total); err != nil || total != 2 {
		t.Fatalf("notas depois da repetição: %d %v", total, err)
	}

	// Consultar a original: a SEFAZ confirma que a chave não consta e a nota registra a ausência sem exigir inutilização, sem virar a nota da venda.
	cons := c.do("POST", "/v1/fiscal/nfce/"+orig.id+"/consultar", nil)
	expect(t, cons, 200)
	var motivo string
	var incerta bool
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT motivo,emissao_incerta FROM notas_fiscais WHERE id=$1`, orig.id).Scan(&motivo, &incerta); err != nil || incerta || motivo != "Ausência da tentativa normal confirmada na consulta à SEFAZ." {
		t.Fatalf("conciliação: %q %v %v", motivo, incerta, err)
	}

	// Orientações gravadas antes da dispensa também deixam de aparecer nas leituras.
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE notas_fiscais SET motivo=$2 WHERE id=$1`, orig.id,
		"Ausência confirmada na consulta: inutilize a numeração da tentativa normal"); err != nil {
		t.Fatal(err)
	}
	detalhe := c.do("GET", "/v1/fiscal/nfce/"+orig.id, nil)
	expect(t, detalhe, 200)
	if detalhe.M()["motivo"] != motivo {
		t.Fatalf("detalhe da tentativa antiga: %s", detalhe.Body)
	}
	lista := c.do("GET", fmt.Sprintf("/v1/fiscal/nfce?numero=%d", orig.numero), nil)
	expect(t, lista, 200)
	var pagina struct{ Items []struct{ Motivo string } }
	lista.JSON(&pagina)
	if len(pagina.Items) != 1 || pagina.Items[0].Motivo != motivo {
		t.Fatalf("lista com a tentativa antiga: %s", lista.Body)
	}

	// A substituta transmite normalmente quando a SEFAZ volta, com a chave de contingência já gravada.
	emit := c.do("POST", "/v1/fiscal/nfce/"+sub.id+"/emitir", nil)
	expect(t, emit, 200)
	if emit.M()["status"] != "autorizada" || emit.M()["chave"] != sub.chave {
		t.Fatalf("transmissão da substituta: %s", emit.Body)
	}
}

// A SEFAZ acaba processando o lote antigo: a tentativa normal substituída volta autorizada. A venda fica com duas NFC-e
// autorizadas; o sistema não esconde isso: a nota e a fila avisam que uma precisa ser cancelada por substituição (110112).
func TestNFCeVendaOriginalAutorizadaDepoisDaSubstituta(t *testing.T) {
	f := &sefazEnvioPerdido{}
	h, c, x := cenarioEmissao(t, "Contingencia Duas Autorizadas", func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }, false)
	_, in := preparaNFCeBahia(t, c, x, "Loja Bahia")
	r := vendaNFCe(t, h, c, x, in)
	expect(t, r, 201)
	var origID, subID string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT o.id::text, s.id::text FROM notas_fiscais o JOIN notas_fiscais s ON s.id=o.contingencia_substituta_id`).Scan(&origID, &subID); err != nil {
		t.Fatalf("sem tentativa substituída: %v; venda: %s", err, r.Body)
	}
	emit := c.do("POST", "/v1/fiscal/nfce/"+subID+"/emitir", nil)
	expect(t, emit, 200)
	if emit.M()["status"] != "autorizada" {
		t.Fatalf("substituta: %s", emit.Body)
	}
	var fila struct {
		Items []map[string]any
		Total int
	}
	c.do("GET", "/v1/fiscal/nfce/contingencias", nil).JSON(&fila)
	if fila.Total != 0 {
		t.Fatalf("fila deveria estar vazia com a substituta autorizada: %+v", fila)
	}

	f.processouLote.Store(true)
	expect(t, c.do("POST", "/v1/fiscal/nfce/"+origID+"/consultar", nil), 200)
	orig := c.do("GET", "/v1/fiscal/nfce/"+origID, nil).M()
	if orig["status"] != "autorizada" || orig["motivo"] != "Autorizada depois da substituição: cancele por substituição (evento 110112)" || orig["alerta"] == nil || orig["alerta"] == "" {
		t.Fatalf("a original autorizada deve avisar a duplicidade: %v", orig)
	}
	if sub := c.do("GET", "/v1/fiscal/nfce/"+subID, nil).M(); sub["alerta"] != nil {
		t.Fatalf("a substituta não tem alerta: %v", sub)
	}
	// A fila volta a mostrar a pendência.
	c.do("GET", "/v1/fiscal/nfce/contingencias", nil).JSON(&fila)
	if fila.Total != 1 || fila.Items[0]["id"] != origID || fila.Items[0]["duplicidade"] != true || fila.Items[0]["status"] != "autorizada" || fila.Items[0]["alerta"] != false {
		t.Fatalf("fila com duas autorizadas: %+v", fila)
	}
	// A original não é a nota da venda: repetir a venda continua devolvendo o cupom da substituta; nada tenta transmiti-la de novo.
	rep := vendaNFCe(t, h, c, x, in)
	expect(t, rep, 201)
	if rep.M()["id"] != r.M()["id"] || rep.M()["nfce_token"] != r.M()["nfce_token"] {
		t.Fatalf("a venda passou a apontar para a original: %s", rep.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfce/"+origID+"/emitir", nil), 409)

	// O alerta nomeia a original como a nota a cancelar por substituição e cita a substituta; não diz "uma".
	alerta, _ := orig["alerta"].(string)
	numSub := int64(c.do("GET", "/v1/fiscal/nfce/"+subID, nil).M()["numero"].(float64))
	if !strings.Contains(alerta, "Cancele ESTA nota por substituição") || !strings.Contains(alerta, fmt.Sprintf("nº %d", numSub)) {
		t.Fatalf("o alerta deve nomear a original e citar a substituta nº %d: %q", numSub, alerta)
	}
	// Cancelar a substituta pelo cancelamento comum (110111) é recusado: quem se cancela por substituição é a original.
	canc := c.do("POST", "/v1/fiscal/nfce/"+subID+"/cancelar", map[string]any{"justificativa": "Cancelamento pedido pelo cliente"})
	expect(t, canc, 409)
	if !strings.Contains(string(canc.Body), "110112") {
		t.Fatalf("a mensagem deve explicar o cancelamento por substituição: %s", canc.Body)
	}
	var status string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT status FROM notas_fiscais WHERE id=$1`, subID).Scan(&status); err != nil || status != "autorizada" {
		t.Fatalf("a substituta deve continuar autorizada: %q %v", status, err)
	}

	// Robustez: com a substituta cancelada (à força), a original é a nota da venda: some da fila, perde o alerta e a repetição não emite outra.
	var antes int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM notas_fiscais WHERE modelo=65`).Scan(&antes)
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE notas_fiscais SET status='cancelada' WHERE id=$1`, subID); err != nil {
		t.Fatal(err)
	}
	c.do("GET", "/v1/fiscal/nfce/contingencias", nil).JSON(&fila)
	if fila.Total != 0 || len(fila.Items) != 0 {
		t.Fatalf("com a substituta cancelada não há duplicidade: %+v", fila)
	}
	if a := c.do("GET", "/v1/fiscal/nfce/"+origID, nil).M()["alerta"]; a != nil {
		t.Fatalf("a original não tem mais alerta: %v", a)
	}
	rep2 := vendaNFCe(t, h, c, x, in)
	expect(t, rep2, 201)
	var depois int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM notas_fiscais WHERE modelo=65`).Scan(&depois)
	if rep2.M()["id"] != r.M()["id"] || depois != antes || rep2.M()["aviso_fiscal"] != nil {
		t.Fatalf("a repetição gerou nota nova (%d -> %d) ou avisou: %s", antes, depois, rep2.Body)
	}
}

// Achado 2 e 3 da revisão: uma contingência rejeitada continua na fila, aceita a correção do conteúdo irregular
// (mantendo número, série e chave), gera o XML de novo e é retransmitida.
func TestNFCeVendaContingenciaRejeitadaCorrigeConteudo(t *testing.T) {
	h, c, x := cenarioEmissao(t, "Contingencia Corrige Conteudo", nil, true)
	cfg, in := preparaNFCeBahia(t, c, x, "SIMULAR INDISPONIBILIDADE")
	// NCM inexistente no cadastro: o documento offline sai com ele e o autorizador o rejeita (simulado: 00000000).
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE itens SET ncm='00000000' WHERE id=$1`, x.arroz); err != nil {
		t.Fatal(err)
	}
	expect(t, vendaNFCe(t, h, c, x, in), 201)
	var fila struct {
		Items []map[string]any
		Total int
	}
	c.do("GET", "/v1/fiscal/nfce/contingencias", nil).JSON(&fila)
	if fila.Total != 1 {
		t.Fatalf("sem contingência: %+v", fila)
	}
	id := fila.Items[0]["id"].(string)
	antes := c.do("GET", "/v1/fiscal/nfce/"+id, nil).M()

	cfg["razao_social"] = "Loja Bahia"
	expect(t, c.do("PUT", "/v1/fiscal/config", cfg), 200)
	rej := c.do("POST", "/v1/fiscal/nfce/"+id+"/emitir", nil)
	expect(t, rej, 200)
	if rej.M()["status"] != "rejeitada" {
		t.Fatalf("esperava rejeição: %s", rej.Body)
	}

	// Achado 3: a rejeição não tira a obrigação da fila.
	c.do("GET", "/v1/fiscal/nfce/contingencias", nil).JSON(&fila)
	if fila.Total != 1 || fila.Items[0]["id"] != id || fila.Items[0]["status"] != "rejeitada" || fila.Items[0]["motivo"] == "" || fila.Items[0]["documento_pronto"] != true {
		t.Fatalf("fila depois da rejeição: %+v", fila)
	}

	nota := c.do("GET", "/v1/fiscal/nfce/"+id, nil).M()
	if nota["editavel"] != true {
		t.Fatalf("contingência rejeitada deve aceitar correção: %v", nota)
	}
	corpo := func(qtd, ncm string) map[string]any {
		it := nota["itens"].([]any)[0].(map[string]any)
		return map[string]any{"natureza_id": nota["natureza_id"], "pagamentos": nota["pagamentos"], "info_complementar": nota["info_complementar"],
			"itens": []map[string]any{{"item_id": it["item_id"], "quantidade": qtd, "valor_unit": it["valor_unit"], "ncm": ncm}}}
	}
	// Valores e quantidades não mudam; número e série também não.
	expect(t, c.do("PUT", "/v1/fiscal/nfce/"+id, corpo("2", "10063021")), 422)
	trocaNumero := corpo("1", "10063021")
	trocaNumero["numero"] = int64(antes["numero"].(float64)) + 50
	expect(t, c.do("PUT", "/v1/fiscal/nfce/"+id, trocaNumero), 422)
	// Só a comparação com o snapshot barra estas: cada alteração é consistente com as demais validações da nota.
	recusada := func(nome string, muda func(m map[string]any)) {
		m := corpo("1", "10063021")
		muda(m)
		r := c.do("PUT", "/v1/fiscal/nfce/"+id, m)
		expect(t, r, 422)
		if !strings.Contains(string(r.Body), "Correção offline não pode alterar") {
			t.Fatalf("%s: recusada por outro motivo: %s", nome, r.Body)
		}
	}
	recusada("destinatário", func(m map[string]any) {
		m["destinatario"] = map[string]any{"documento": "52998224725", "nome": "Consumidor Novo"}
	})
	recusada("pagamento", func(m map[string]any) {
		m["pagamentos"] = []map[string]any{{"meio": "17", "valor": "15.60"}}
	})
	recusada("valor unitário", func(m map[string]any) {
		m["itens"].([]map[string]any)[0]["valor_unit"] = "16.00"
		m["pagamentos"] = []map[string]any{{"meio": "01", "valor": "16.00"}}
	})
	var xml string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT xml FROM notas_fiscais WHERE id=$1`, id).Scan(&xml); err != nil || !strings.Contains(xml, "<NCM>00000000</NCM>") {
		t.Fatalf("o XML não deveria ter mudado nas correções recusadas: %v", err)
	}

	// Correção do conteúdo irregular: o XML é gerado de novo com o mesmo número, série e chave.
	ok := c.do("PUT", "/v1/fiscal/nfce/"+id, corpo("1", "10063021"))
	expect(t, ok, 200)
	if ok.M()["numero"] != antes["numero"] || ok.M()["serie"] != antes["serie"] || ok.M()["chave"] != antes["chave"] || ok.M()["forma_emissao"] != float64(9) || ok.M()["status"] != "rascunho" {
		t.Fatalf("a correção mudou a identidade da nota: %s", ok.Body)
	}
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT xml FROM notas_fiscais WHERE id=$1`, id).Scan(&xml); err != nil || strings.Contains(xml, "<NCM>00000000</NCM>") || !strings.Contains(xml, "<NCM>10063021</NCM>") || !strings.Contains(xml, `Id="NFe`+antes["chave"].(string)+`"`) {
		t.Fatalf("o XML não foi gerado de novo com o conteúdo corrigido: %v\n%s", err, xml)
	}
	var snap string
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT contingencia_nota::text FROM notas_fiscais WHERE id=$1`, id).Scan(&snap); err != nil || strings.Contains(snap, `"NCM":"00000000"`) || !strings.Contains(snap, "10063021") {
		t.Fatalf("o conteúdo guardado para a retransmissão continua com o NCM antigo: %v", err)
	}
	c.do("GET", "/v1/fiscal/nfce/contingencias", nil).JSON(&fila)
	if fila.Total != 1 || fila.Items[0]["status"] != "rascunho" {
		t.Fatalf("fila depois da correção: %+v", fila)
	}

	// Retransmissão: o simulador só autoriza porque o conteúdo enviado agora tem o NCM corrigido.
	emit := c.do("POST", "/v1/fiscal/nfce/"+id+"/emitir", nil)
	expect(t, emit, 200)
	if emit.M()["status"] != "autorizada" || emit.M()["chave"] != antes["chave"] || emit.M()["numero"] != antes["numero"] {
		t.Fatalf("retransmissão: %s", emit.Body)
	}
	c.do("GET", "/v1/fiscal/nfce/contingencias", nil).JSON(&fila)
	if fila.Total != 0 {
		t.Fatalf("a fila deveria baixar depois da autorização: %+v", fila)
	}
}

// substituicaoPerdida monta a venda cujo envio normal se perdeu: a original fica incerta e a substituta offline, autorizada.
func substituicaoPerdida(t *testing.T, name string) (h *harness, c *client, f *sefazEnvioPerdido, in map[string]any, venda, origID, subID string, x cenarioFiscal) {
	t.Helper()
	f = &sefazEnvioPerdido{}
	h, c, x = cenarioEmissao(t, name, func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }, false)
	_, in = preparaNFCeBahia(t, c, x, "Loja Bahia")
	r := vendaNFCe(t, h, c, x, in)
	expect(t, r, 201)
	venda, _ = r.M()["id"].(string)
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT o.id::text, s.id::text FROM notas_fiscais o JOIN notas_fiscais s ON s.id=o.contingencia_substituta_id`).Scan(&origID, &subID); err != nil {
		t.Fatalf("sem tentativa substituída: %v; venda: %s", err, r.Body)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfce/"+subID+"/emitir", nil), 200)
	return
}

const justCancela = "Cancelamento pedido pelo cliente"

// Cancelar a substituta só é seguro depois de conciliar a original: enquanto ela está incerta pode estar autorizada na SEFAZ.
// Conciliada como ausente (217), o cancelamento comum da substituta passa e a fila não acusa nada.
func TestNFCeVendaSubstitutaSoSeCancelaComOriginalConciliada(t *testing.T) {
	_, c, _, _, _, origID, subID, _ := substituicaoPerdida(t, "Contingencia Cancela Substituta")
	canc := c.do("POST", "/v1/fiscal/nfce/"+subID+"/cancelar", map[string]any{"justificativa": justCancela})
	expect(t, canc, 409)
	if !strings.Contains(string(canc.Body), "consulte a nota") {
		t.Fatalf("a mensagem deve mandar consultar a original: %s", canc.Body)
	}
	if st := c.do("GET", "/v1/fiscal/nfce/"+subID, nil).M()["status"]; st != "autorizada" {
		t.Fatalf("a substituta deve continuar autorizada: %v", st)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfce/"+origID+"/consultar", nil), 200) // 217: ausente na SEFAZ
	canc = c.do("POST", "/v1/fiscal/nfce/"+subID+"/cancelar", map[string]any{"justificativa": justCancela})
	expect(t, canc, 200)
	if canc.M()["status"] != "cancelada" {
		t.Fatalf("a substituta deveria estar cancelada: %s", canc.Body)
	}
	var fila struct{ Total int }
	c.do("GET", "/v1/fiscal/nfce/contingencias", nil).JSON(&fila)
	if fila.Total != 0 {
		t.Fatalf("a fila deveria estar vazia: %+v", fila)
	}
}

// Caminho natural: original ausente (217) → substituta cancelada → o lote antigo é processado e a original volta autorizada.
// Sem outra NFC-e vigente ela é a nota da venda: sem alerta, sem duplicidade, e a venda não gera nota nova.
func TestNFCeVendaOriginalAutorizadaComSubstitutaCanceladaEANotaDaVenda(t *testing.T) {
	h, c, f, in, venda, origID, subID, x := substituicaoPerdida(t, "Contingencia Original Vira Nota")
	expect(t, c.do("POST", "/v1/fiscal/nfce/"+origID+"/consultar", nil), 200)
	expect(t, c.do("POST", "/v1/fiscal/nfce/"+subID+"/cancelar", map[string]any{"justificativa": justCancela}), 200)
	f.processouLote.Store(true)
	expect(t, c.do("POST", "/v1/fiscal/nfce/"+origID+"/consultar", nil), 200)
	orig := c.do("GET", "/v1/fiscal/nfce/"+origID, nil).M()
	if orig["status"] != "autorizada" || orig["alerta"] != nil || strings.Contains(orig["motivo"].(string), "cancele por substituição") {
		t.Fatalf("a original autorizada, sem outra nota vigente, é a nota da venda: %v", orig)
	}
	var fila struct{ Total int }
	c.do("GET", "/v1/fiscal/nfce/contingencias", nil).JSON(&fila)
	if fila.Total != 0 {
		t.Fatalf("sem duplicidade a fila fica vazia: %+v", fila)
	}
	var antes, depois int
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM notas_fiscais WHERE modelo=65`).Scan(&antes)
	expect(t, c.do("POST", "/v1/fiscal/nfce/de-venda", map[string]any{"pedido_id": venda}), 409)
	rep := vendaNFCe(t, h, c, x, in)
	expect(t, rep, 201)
	h.db.Sys.QueryRow(context.Background(), `SELECT count(*) FROM notas_fiscais WHERE modelo=65`).Scan(&depois)
	if antes != depois || rep.M()["nfce_token"] != orig["token"] {
		t.Fatalf("a venda gerou nota nova (%d -> %d) ou não aponta para a original: %s", antes, depois, rep.Body)
	}
}

// A ordem inversa: substituta cancelada, outra NFC-e gerada para a venda e só então a original volta autorizada.
// Aí a venda tem duas NFC-e vigentes: a original avisa, e a fila acusa.
func TestNFCeVendaOriginalAutorizadaComOutraNotaGeradaDepois(t *testing.T) {
	_, c, f, _, venda, origID, subID, _ := substituicaoPerdida(t, "Contingencia Terceira Nota")
	expect(t, c.do("POST", "/v1/fiscal/nfce/"+origID+"/consultar", nil), 200)
	expect(t, c.do("POST", "/v1/fiscal/nfce/"+subID+"/cancelar", map[string]any{"justificativa": justCancela}), 200)
	terceira := c.do("POST", "/v1/fiscal/nfce/de-venda", map[string]any{"pedido_id": venda})
	expect(t, terceira, 201)
	numTerceira := int64(terceira.M()["numero"].(float64))
	f.processouLote.Store(true)
	expect(t, c.do("POST", "/v1/fiscal/nfce/"+origID+"/consultar", nil), 200)
	orig := c.do("GET", "/v1/fiscal/nfce/"+origID, nil).M()
	alerta, _ := orig["alerta"].(string)
	if orig["status"] != "autorizada" || !strings.Contains(alerta, "Cancele ESTA nota") || !strings.Contains(alerta, fmt.Sprintf("nº %d", numTerceira)) {
		t.Fatalf("a original autorizada deve avisar a duplicidade com a outra nota nº %d: %v", numTerceira, orig)
	}
	var fila struct {
		Items []map[string]any
		Total int
	}
	c.do("GET", "/v1/fiscal/nfce/contingencias", nil).JSON(&fila)
	if fila.Total != 1 || fila.Items[0]["id"] != origID || fila.Items[0]["duplicidade"] != true {
		t.Fatalf("a fila deve acusar a duplicidade: %+v", fila)
	}
}

// NFC-e avulsa (criada em Fiscal › NFC-e, sem venda): pedido_id é NULL nas duas notas, e a duplicidade tem de valer mesmo assim.
// A substituta é autorizada e depois a original volta autorizada: alerta, fila e motivo precisam acusar as duas autorizadas.
func TestNFCeAvulsaOriginalAutorizadaDepoisDaSubstituta(t *testing.T) {
	f := &sefazEnvioPerdido{}
	h, c, x := cenarioEmissao(t, "Contingencia Avulsa", func(sefaz.Config) (fiscal.Emissor, error) { return f, nil }, false)
	expect(t, c.do("PUT", "/v1/fiscal/config", configBody(map[string]any{"csc": "12345678901234567890123456789012"})), 200)
	corpo := notaBody(x, "Venda balc\u00e3o", nil, "1", "20")
	corpo["pagamentos"] = []map[string]any{{"meio": "01", "valor": "20"}}
	criada := c.do("POST", "/v1/fiscal/nfce", corpo)
	expect(t, criada, 201)
	expect(t, c.do("POST", "/v1/fiscal/nfce/"+criada.M()["id"].(string)+"/emitir", nil), 200) // o envio se perde (217): nasce a substituta
	var origID, subID string
	var pedidos int
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT o.id::text, s.id::text, count(o.pedido_id)+count(s.pedido_id) FROM notas_fiscais o JOIN notas_fiscais s ON s.id=o.contingencia_substituta_id GROUP BY 1,2`).Scan(&origID, &subID, &pedidos); err != nil || pedidos != 0 {
		t.Fatalf("a NFC-e avulsa não deve ter venda: %v, notas com pedido: %d", err, pedidos)
	}
	expect(t, c.do("POST", "/v1/fiscal/nfce/"+subID+"/emitir", nil), 200)
	f.processouLote.Store(true)
	expect(t, c.do("POST", "/v1/fiscal/nfce/"+origID+"/consultar", nil), 200)

	orig := c.do("GET", "/v1/fiscal/nfce/"+origID, nil).M()
	if orig["status"] != "autorizada" || orig["alerta"] == nil || orig["alerta"] == "" || orig["motivo"] != "Autorizada depois da substituição: cancele por substituição (evento 110112)" {
		t.Fatalf("a avulsa autorizada duas vezes deve avisar, sem dizer que a substituta foi cancelada: %v", orig)
	}
	var fila struct {
		Items []map[string]any
		Total int
	}
	c.do("GET", "/v1/fiscal/nfce/contingencias", nil).JSON(&fila)
	if fila.Total != 1 || fila.Items[0]["id"] != origID || fila.Items[0]["duplicidade"] != true {
		t.Fatalf("a fila deve acusar a duplicidade: %+v", fila)
	}
}
