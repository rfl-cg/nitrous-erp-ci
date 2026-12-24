package app_test

// conversas-57 (L5): o arquivo que o cliente manda pelo WhatsApp é baixado, conferido pelo conteúdo e guardado como anexo comum, nos
// dois provedores; sai pela conversa e some com a retenção e a anonimização. Nada vai a um provedor de verdade.

import (
	"bytes"
	"context"
	"io/fs"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/db/dbtest"
	"nitrous/api/internal/platform/mensageria"
)

var (
	midiaJPEG = []byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00 foto de teste")
	midiaPDF  = []byte("%PDF-1.4\n pedido de teste")
)

func midiaEsperaCurta(t *testing.T) {
	antes := mensageria.EsperaMidia
	mensageria.EsperaMidia = time.Millisecond
	t.Cleanup(func() { mensageria.EsperaMidia = antes })
}

// arquivoNaCaixa espera o download terminar e devolve a mensagem com arquivo na posição pedida.
func arquivoNaCaixa(t *testing.T, c *client, conversa uuid.UUID, posicao int) mensageria.MensagemContato {
	t.Helper()
	var m mensageria.MensagemContato
	dbtest.Esperar(t, func() bool {
		det := detalheConversa(t, c, conversa)
		if len(det.Mensagens) <= posicao {
			return false
		}
		if m = det.Mensagens[posicao]; m.Arquivo == nil {
			t.Fatalf("mensagem sem arquivo: %+v", m)
		}
		return m.Arquivo.Estado != mensageria.MidiaBaixando
	}, 15*time.Second, func() string { return "o arquivo não saiu de «baixando»" })
	return m
}

func rotaArquivo(conversa, msg uuid.UUID) string {
	return "/v1/conversas/" + conversa.String() + "/mensagens/" + msg.String() + "/arquivo"
}

func arquivosEm(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	_ = filepath.WalkDir(dir, func(caminho string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.Contains(filepath.ToSlash(caminho), "/"+mensageria.EntidadeMidia+"/") {
			n++
		}
		return nil
	})
	return n
}

func TestConversasMidiaGuardaConfereEServe(t *testing.T) {
	midiaEsperaCurta(t)
	h, dir := setupCH(t)
	x := montarMsg(t, h, "Midia A", 0)
	outra := montarMsg(t, h, "Midia B", 0)
	h.app.MensageriaFake.Reiniciar()
	inst := instanciaDe(t, h, x.tenant)
	const fone = "5575999990080"
	manda := func(id, campo string, dados []byte, extra map[string]any) {
		t.Helper()
		if dados != nil {
			h.app.MensageriaFake.ReceberMidia(id, dados)
		}
		ev := entradaWA(inst, id, fone, "")
		ev["data"].(map[string]any)["message"] = map[string]any{campo: extra}
		expect(t, webhookCH(t, h, "Bearer "+segredoCH, ev), 204)
	}
	manda("md1", "imageMessage", midiaJPEG, map[string]any{"mimetype": "text/html"}) // o tipo que veio no webhook não vale
	pg := conversasDe(t, x.c, "")
	if pg.Total != 1 || pg.Items[0].Previa != "[imagem]" {
		t.Fatalf("conversa: %+v", pg)
	}
	conv := pg.Items[0].ID
	foto := arquivoNaCaixa(t, x.c, conv, 0)
	if foto.Texto != "[imagem]" || foto.Arquivo.Estado != mensageria.MidiaGuardada || foto.Arquivo.Mime != "image/jpeg" || foto.Arquivo.Nome != "imagem.jpg" || foto.Arquivo.Tamanho != int64(len(midiaJPEG)) {
		t.Fatalf("foto: %+v", foto.Arquivo)
	}
	r := x.c.do("GET", rotaArquivo(conv, foto.ID), nil)
	expect(t, r, 200)
	if !bytes.Equal(r.Body, midiaJPEG) || r.Header.Get("Content-Type") != "image/jpeg" || r.Header.Get("X-Content-Type-Options") != "nosniff" ||
		!strings.HasPrefix(r.Header.Get("Content-Security-Policy"), "sandbox") || !strings.HasPrefix(r.Header.Get("Content-Disposition"), "inline") {
		t.Fatalf("cabeçalhos: %v", r.Header)
	}

	// documento com nome malicioso: vira só o último trecho, com a extensão do conteúdo
	manda("md2", "documentMessage", midiaPDF, map[string]any{"fileName": "../../etc/pedido.html"})
	doc := arquivoNaCaixa(t, x.c, conv, 1)
	if doc.Arquivo.Estado != mensageria.MidiaGuardada || doc.Arquivo.Nome != "pedido.pdf" || doc.Arquivo.Mime != "application/pdf" {
		t.Fatalf("documento: %+v", doc.Arquivo)
	}
	if n := contar(t, h, `SELECT count(*) FROM anexos WHERE tenant_id = $1 AND storage_key LIKE '%..%'`, x.tenant); n != 0 {
		t.Fatal("caminho do remetente entrou na chave")
	}

	// o que não entra: HTML disfarçado de imagem, arquivo grande, mídia que o provedor não entrega
	manda("md3", "imageMessage", []byte("<!doctype html><script>alert(1)</script>"), map[string]any{})
	if m := arquivoNaCaixa(t, x.c, conv, 2); m.Arquivo.Estado != mensageria.MidiaTipo {
		t.Fatalf("html: %+v", m.Arquivo)
	} else {
		expect(t, x.c.do("GET", rotaArquivo(conv, m.ID), nil), 404)
	}
	manda("md4", "documentMessage", append([]byte("%PDF-"), make([]byte, mensageria.MaxMidia)...), map[string]any{})
	if m := arquivoNaCaixa(t, x.c, conv, 3); m.Arquivo.Estado != mensageria.MidiaGrande {
		t.Fatalf("grande: %+v", m.Arquivo)
	}
	manda("md5", "audioMessage", nil, map[string]any{})
	if m := arquivoNaCaixa(t, x.c, conv, 4); m.Arquivo.Estado != mensageria.MidiaAguardando { // o provedor falhou: tenta de novo depois
		t.Fatalf("sem mídia: %+v", m.Arquivo)
	}
	// vídeo não se guarda
	manda("md6", "videoMessage", []byte("video"), map[string]any{})
	if det := detalheConversa(t, x.c, conv); det.Mensagens[len(det.Mensagens)-1].Arquivo != nil {
		t.Fatal("vídeo ganhou arquivo")
	}
	// espaço da empresa cheio
	cota := mensageria.CotaMidia
	mensageria.CotaMidia = int64(len(midiaJPEG)+len(midiaPDF)) + 4
	t.Cleanup(func() { mensageria.CotaMidia = cota })
	manda("md7", "imageMessage", midiaJPEG, map[string]any{})
	if m := arquivoNaCaixa(t, x.c, conv, 6); m.Arquivo.Estado != mensageria.MidiaCota {
		t.Fatalf("cota: %+v", m.Arquivo)
	}
	mensageria.CotaMidia = cota
	if n := contar(t, h, `SELECT count(*) FROM notificacoes WHERE tenant_id = $1 AND aviso = 'conversa_arquivos'`, x.tenant); n == 0 {
		t.Fatal("o sino não avisou que o espaço acabou")
	}
	// reenvio do webhook não duplica
	manda("md1", "imageMessage", midiaJPEG, map[string]any{})
	if n := contar(t, h, `SELECT count(*) FROM anexos WHERE tenant_id = $1 AND entidade = 'conversa_midia'`, x.tenant); n != 2 {
		t.Fatalf("anexos: %d", n)
	}
	if n := arquivosEm(t, dir); n != 2 {
		t.Fatalf("arquivos no armazenamento: %d", n)
	}

	// isolamento: a outra empresa não baixa nem enxerga; e as rotas comuns de anexo não abrem o da conversa
	expect(t, outra.c.do("GET", rotaArquivo(conv, foto.ID), nil), 404)
	txEmpresa(t, h, outra.tenant, false, func(ctx context.Context, tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM anexos WHERE entidade = 'conversa_midia'`).Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			t.Errorf("a empresa B enxerga %d anexo(s) da conversa de A", n)
		}
		return nil
	})
	var anexoID uuid.UUID
	if err := h.db.Sys.QueryRow(context.Background(), `SELECT id FROM anexos WHERE entidade_id = $1`, foto.ID).Scan(&anexoID); err != nil {
		t.Fatal(err)
	}
	expect(t, x.c.do("GET", "/v1/anexos/"+anexoID.String(), nil), 422)
	expect(t, x.c.do("DELETE", "/v1/anexos/"+anexoID.String(), nil), 422)
	// sem conversas.ver não baixa
	vendedor := usuarioCom(t, h, x.c, "Sem caixa", "semcaixa.midia@nitrous.test", []string{"cadastros.clientes.ver"})
	expect(t, vendedor.do("GET", rotaArquivo(conv, foto.ID), nil), 403)
	// a mensagem tem de ser da conversa
	expect(t, x.c.do("GET", rotaArquivo(uuid.New(), foto.ID), nil), 404)

	// retenção: passado o prazo o arquivo sai, a mensagem fica
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE msg_conversa_msgs SET criado_em = now() - interval '181 days' WHERE id = $1`, foto.ID); err != nil {
		t.Fatal(err)
	}
	n, err := h.app.Mensageria.LimparMidias(context.Background())
	if err != nil || n != 1 {
		t.Fatalf("retenção: %d %v", n, err)
	}
	expect(t, x.c.do("GET", rotaArquivo(conv, foto.ID), nil), 404)
	if det := detalheConversa(t, x.c, conv); det.Mensagens[0].Arquivo == nil || det.Mensagens[0].Arquivo.Estado != mensageria.MidiaApagada || det.Mensagens[0].Texto != "[imagem]" {
		t.Fatalf("depois da retenção: %+v", det.Mensagens[0])
	}
	if n := contar(t, h, `SELECT count(*) FROM arquivos_remocao_pendente WHERE tenant_id = $1 AND origem = 'conversa_midia'`, x.tenant); n != 1 {
		t.Fatalf("fila de remoção: %d", n)
	}
}

func TestConversasMidiaAnonimizacaoApaga(t *testing.T) {
	midiaEsperaCurta(t)
	h, dir := setupCH(t)
	x := montarMsg(t, h, "Midia LGPD", 0)
	inst := instanciaDe(t, h, x.tenant)
	r := x.c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Titular da Foto", "celular": "(75) 99999-0081"})
	expect(t, r, 201)
	cliente, codigo := r.M()["id"].(string), int(r.M()["codigo"].(float64))
	h.app.MensageriaFake.ReceberMidia("lg1", midiaPDF)
	ev := entradaWA(inst, "lg1", "5575999990081", "")
	ev["data"].(map[string]any)["message"] = map[string]any{"documentMessage": map[string]any{"fileName": "contrato-do-titular.pdf"}}
	expect(t, webhookCH(t, h, "Bearer "+segredoCH, ev), 204)
	conv := conversasDe(t, x.c, "").Items[0].ID
	msg := arquivoNaCaixa(t, x.c, conv, 0)
	if msg.Arquivo.Estado != mensageria.MidiaGuardada || arquivosEm(t, dir) != 1 {
		t.Fatalf("antes: %+v", msg.Arquivo)
	}
	rel := x.c.do("POST", "/v1/clientes/"+cliente+"/privacidade/relatorio", map[string]any{"formato": "json", "solicitante": "no balcão"})
	expect(t, rel, 200)
	if !strings.Contains(string(rel.Body), "contrato-do-titular.pdf") {
		t.Fatalf("o relatório do titular não lista o arquivo: %s", rel.Body)
	}
	expect(t, x.c.do("POST", "/v1/clientes/"+cliente+"/privacidade/anonimizar", map[string]any{"confirmacao": "ANONIMIZAR " + itoa(codigo)}), http.StatusOK)
	if n := contar(t, h, `SELECT count(*) FROM anexos WHERE tenant_id = $1 AND entidade = 'conversa_midia'`, x.tenant); n != 0 {
		t.Fatalf("o anexo ficou: %d", n)
	}
	if n := arquivosEm(t, dir); n != 0 {
		t.Fatalf("o arquivo ficou no armazenamento: %d", n)
	}
	if n := contar(t, h, `SELECT count(*) FROM msg_conversa_msgs WHERE id = $1 AND midia_estado = 'apagada'`, msg.ID); n != 1 {
		t.Fatal("a mensagem não ficou marcada como apagada")
	}
}

func TestConversasMidiaDoWhatsAppOficial(t *testing.T) {
	midiaEsperaCurta(t)
	h, f := setupOficial(t)
	c, _ := h.empresa("Midia Oficial")
	conectarOficial(t, c)
	f.ReceberMidia("midia-1", []byte("\x89PNG\r\n\x1a\n conteúdo"))
	img := msgMeta("wamid.M1", oficialCliente, "", time.Now())
	delete(img, "text")
	img["type"], img["image"] = "image", map[string]any{"id": "midia-1", "mime_type": "image/png"}
	expect(t, webhookMeta(t, h, cargaMeta(oficialNumero, []map[string]any{img}, nil), oficialSecret), 200)
	conv := conversasDe(t, c, "").Items[0].ID
	m := arquivoNaCaixa(t, c, conv, 0)
	if m.Arquivo.Estado != mensageria.MidiaGuardada || m.Arquivo.Mime != "image/png" || m.Texto != "[imagem]" {
		t.Fatalf("oficial: %+v", m.Arquivo)
	}
	r := c.do("GET", rotaArquivo(conv, m.ID), nil)
	expect(t, r, 200)
	if !bytes.HasPrefix(r.Body, []byte("\x89PNG")) {
		t.Fatalf("conteúdo: %q", r.Body)
	}
}

// conversaDe devolve a conversa do telefone.
func conversaDe(t *testing.T, c *client, fone string) uuid.UUID {
	t.Helper()
	for _, conv := range conversasDe(t, c, "").Items {
		if conv.Contato == fone {
			return conv.ID
		}
	}
	t.Fatalf("sem conversa de %s", fone)
	return uuid.Nil
}

// mandaArquivo faz o contato mandar um documento pelo webhook (dados nil = o provedor não consegue entregar) e espera o download.
func mandaArquivo(t *testing.T, h *harness, c *client, inst, fone, id string, dados []byte) (uuid.UUID, mensageria.MensagemContato) {
	t.Helper()
	if dados != nil {
		h.app.MensageriaFake.ReceberMidia(id, dados)
	}
	ev := entradaWA(inst, id, fone, "")
	ev["data"].(map[string]any)["message"] = map[string]any{"documentMessage": map[string]any{"fileName": id + ".pdf"}}
	expect(t, webhookCH(t, h, "Bearer "+segredoCH, ev), 204)
	conv := conversaDe(t, c, fone)
	return conv, arquivoNaCaixa(t, c, conv, len(detalheConversa(t, c, conv).Mensagens)-1)
}

// retomarAte roda a retomada até o arquivo chegar no estado pedido.
func retomarAte(t *testing.T, h *harness, c *client, conversa uuid.UUID, posicao int, estado string) {
	t.Helper()
	dbtest.Esperar(t, func() bool {
		if _, err := h.app.Mensageria.RetomarMidias(context.Background()); err != nil {
			t.Fatal(err)
		}
		return detalheConversa(t, c, conversa).Mensagens[posicao].Arquivo.Estado == estado
	}, 20*time.Second, func() string { return "o arquivo não chegou em «" + estado + "»" })
}

// A fila de download está no banco: o que falhou, ou ficou pelo meio numa queda, é baixado depois; o que passa do prazo do provedor
// é dado como perdido.
func TestConversasMidiaRetomaEExpira(t *testing.T) {
	midiaEsperaCurta(t)
	tentativas := mensageria.TentativasMidia
	mensageria.TentativasMidia = 3
	t.Cleanup(func() { mensageria.TentativasMidia = tentativas })
	h, _ := setupCH(t)
	x := montarMsg(t, h, "Midia Retoma", 0)
	inst := instanciaDe(t, h, x.tenant)
	const fone = "5575999990096"
	sql := func(consulta string, args ...any) {
		t.Helper()
		if _, err := h.db.Sys.Exec(context.Background(), consulta, args...); err != nil {
			t.Fatal(err)
		}
	}

	conv, m := mandaArquivo(t, h, x.c, inst, fone, "rt1", nil)
	if m.Arquivo.Estado != mensageria.MidiaAguardando {
		t.Fatalf("falha passageira: %+v", m.Arquivo)
	}
	h.app.MensageriaFake.ReceberMidia("rt1", midiaPDF)
	retomarAte(t, h, x.c, conv, 0, mensageria.MidiaGuardada)

	// a API caiu no meio do download: ficou «baixando» com a reserva vencida
	_, m = mandaArquivo(t, h, x.c, inst, fone, "rt2", nil)
	sql(`UPDATE msg_conversa_msgs SET midia_estado = 'baixando', midia_proxima = now() - interval '1 minute' WHERE id = $1`, m.ID)
	h.app.MensageriaFake.ReceberMidia("rt2", midiaPDF)
	retomarAte(t, h, x.c, conv, 1, mensageria.MidiaGuardada)

	// nunca chega: desiste depois das tentativas, sem guardar o endereço
	_, m = mandaArquivo(t, h, x.c, inst, fone, "rt3", nil)
	retomarAte(t, h, x.c, conv, 2, mensageria.MidiaFalhou)
	if n := contar(t, h, `SELECT count(*) FROM msg_conversa_msgs WHERE id = $1 AND midia_ref = '' AND midia_tentativas = 3`, m.ID); n != 1 {
		t.Fatal("não parou nas três tentativas")
	}

	// passou do prazo do provedor: não tenta mais, mesmo que ele fosse entregar
	_, m = mandaArquivo(t, h, x.c, inst, fone, "rt4", nil)
	sql(`UPDATE msg_conversa_msgs SET criado_em = now() - interval '25 hours', midia_proxima = now() - interval '1 minute' WHERE id = $1`, m.ID)
	h.app.MensageriaFake.ReceberMidia("rt4", midiaPDF)
	if _, err := h.app.Mensageria.RetomarMidias(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := contar(t, h, `SELECT count(*) FROM msg_conversa_msgs WHERE id = $1 AND midia_estado = 'falhou' AND midia_tentativas = 1`, m.ID); n != 1 {
		t.Fatal("tentou depois do prazo")
	}
}

// Um estranho não enche o espaço da empresa: há teto por número e por dia e uma fatia só para os números sem cadastro; quem responde
// pode apagar um arquivo (fica na auditoria) e o sino avisa.
func TestConversasMidiaTetosEApagar(t *testing.T) {
	midiaEsperaCurta(t)
	teto, fatia := mensageria.TetoDesconhecido, mensageria.CotaDesconhecidos
	mensageria.TetoDesconhecido = mensageria.TetoDiario{Arquivos: 2, Bytes: 1 << 20}
	t.Cleanup(func() { mensageria.TetoDesconhecido, mensageria.CotaDesconhecidos = teto, fatia })
	h, dir := setupCH(t)
	x := montarMsg(t, h, "Midia Teto", 0)
	outra := montarMsg(t, h, "Midia Teto B", 0)
	h.app.MensageriaFake.Reiniciar()
	inst := instanciaDe(t, h, x.tenant)
	expect(t, x.c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Cliente Conhecido", "celular": "(75) 99999-0097"}), 201)
	const estranho, outroEstranho, cliente = "5575999990098", "5575999990099", "5575999990097"

	conv, primeiro := mandaArquivo(t, h, x.c, inst, estranho, "tt1", midiaPDF)
	_, segundo := mandaArquivo(t, h, x.c, inst, estranho, "tt2", midiaPDF)
	_, terceiro := mandaArquivo(t, h, x.c, inst, estranho, "tt3", midiaPDF)
	if primeiro.Arquivo.Estado != mensageria.MidiaGuardada || segundo.Arquivo.Estado != mensageria.MidiaGuardada || terceiro.Arquivo.Estado != mensageria.MidiaLimite {
		t.Fatalf("teto do dia: %s %s %s", primeiro.Arquivo.Estado, segundo.Arquivo.Estado, terceiro.Arquivo.Estado)
	}
	if n := contar(t, h, `SELECT count(*) FROM notificacoes WHERE tenant_id = $1 AND aviso = 'conversa_arquivos'`, x.tenant); n == 0 {
		t.Fatal("o sino não avisou do limite")
	}
	mensageria.CotaDesconhecidos = int64(2*len(midiaPDF)) + 1
	if _, m := mandaArquivo(t, h, x.c, inst, outroEstranho, "tt4", midiaPDF); m.Arquivo.Estado != mensageria.MidiaCota {
		t.Fatalf("fatia dos sem cadastro: %+v", m.Arquivo)
	}
	if _, m := mandaArquivo(t, h, x.c, inst, cliente, "tt5", midiaPDF); m.Arquivo.Estado != mensageria.MidiaGuardada {
		t.Fatalf("o estranho tomou o espaço do cliente: %+v", m.Arquivo)
	}

	// apagar: só quem responde; some do armazenamento, fica na auditoria, a mensagem continua
	soVe := usuarioCom(t, h, x.c, "So Ve Conversas", "sove.midia@nitrous.test", []string{"conversas.ver"})
	rota := rotaArquivo(conv, primeiro.ID)
	expect(t, soVe.do("DELETE", rota, nil), 403)
	expect(t, outra.c.do("DELETE", rota, nil), 404)
	antes := arquivosEm(t, dir)
	expect(t, x.c.do("DELETE", rota, nil), 204)
	expect(t, x.c.do("DELETE", rota, nil), 404)
	expect(t, x.c.do("GET", rota, nil), 404)
	if m := detalheConversa(t, x.c, conv).Mensagens[0]; m.Arquivo == nil || m.Arquivo.Estado != mensageria.MidiaApagada {
		t.Fatalf("depois de apagar: %+v", m)
	}
	if arquivosEm(t, dir) != antes-1 {
		t.Fatal("o arquivo ficou no armazenamento")
	}
	if n := contar(t, h, `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND acao = 'arquivo_apagado' AND entidade_id = $2`, x.tenant, primeiro.ID); n != 1 {
		t.Fatalf("auditoria: %d", n)
	}
}

// «Ler pedido» da caixa: o cliente é o da conversa, decidido pelo servidor. O arquivo nunca entra no pedido de outro cliente, e o de
// um número sem cadastro só entra num pedido vazio.
func TestConversasMidiaLerPedidoComOClienteDaConversa(t *testing.T) {
	midiaEsperaCurta(t)
	h, _ := setupCH(t)
	m := montarMsg(t, h, "Midia Pedido", 0)
	outra := montarMsg(t, h, "Midia Pedido B", 0)
	h.app.MensageriaFake.Reiniciar()
	c := m.c
	x := montarVendas(t, c)
	inst := instanciaDe(t, h, m.tenant)
	novoCliente := func(nome, celular string) string {
		t.Helper()
		r := c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": nome, "celular": celular})
		expect(t, r, 201)
		return r.M()["id"].(string)
	}
	primeiro := novoCliente("Cliente da Foto", "(75) 99999-0091")
	novoCliente("Outro da Foto", "(75) 99999-0094")
	type origem struct {
		conv uuid.UUID
		msg  uuid.UUID
	}
	manda := func(fone, id string) origem {
		t.Helper()
		conv, msg := mandaArquivo(t, h, c, inst, fone, id, midiaPDF)
		return origem{conv, msg.ID}
	}
	doCliente := manda("5575999990091", "lp1")
	estranho := manda("5575999990092", "lp2")
	outroEstranho := manda("5575999990093", "lp3")
	doOutro := manda("5575999990094", "lp4")
	aplicar := func(quem *client, o origem) resp {
		return quem.do("POST", "/v1/ia/pedido-vivo/ler-arquivo/aplicar", map[string]any{
			"linhas": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}, "conversa_id": o.conv, "mensagem_id": o.msg})
	}

	expect(t, aplicar(c, origem{doCliente.conv, estranho.msg}), 404) // a mensagem é de outra conversa
	expect(t, aplicar(outra.c, doCliente), 404)                      // outra empresa
	semCaixa := usuarioCom(t, h, c, "Vende Sem Caixa", "vendesemcaixa.midia@nitrous.test", []string{"vendas.orcamentos.criar", "itens.produtos.ver"})
	expect(t, aplicar(semCaixa, doCliente), 403)
	expect(t, c.do("POST", "/v1/ia/pedido-vivo/ler-arquivo/aplicar", map[string]any{
		"linhas": []map[string]any{{"item_id": x.arroz, "quantidade": "1"}}, "conversa_id": doCliente.conv}), 422)
	semPedidoGravado(t, c)

	// número sem cadastro num pedido vazio: fica anotado; nada mais entra junto
	expect(t, aplicar(c, estranho), 200)
	expect(t, aplicar(c, outroEstranho), 409)
	expect(t, aplicar(c, doCliente), 409)
	falarVivo(t, c, "cancela tudo")

	r := aplicar(c, doCliente)
	expect(t, r, 200)
	pid, _ := pedidoVivoDe(r.M())["pedido_id"].(string)
	var orc map[string]any
	c.do("GET", "/v1/orcamentos/"+pid, nil).JSON(&orc)
	if pid == "" || orc["cliente_id"] != primeiro || len(orc["itens"].([]any)) != 1 {
		t.Fatalf("o orçamento nasce com o cliente da conversa: %s", r.Body)
	}
	expect(t, aplicar(c, doCliente), 200) // o mesmo cliente completa o mesmo pedido
	expect(t, aplicar(c, estranho), 409)  // número desconhecido nunca entra no pedido de um cliente
	expect(t, aplicar(c, doOutro), 409)
	c.do("GET", "/v1/orcamentos/"+pid, nil).JSON(&orc)
	linhas := orc["itens"].([]any)
	if orc["cliente_id"] != primeiro || len(linhas) != 1 || !strings.HasPrefix(linhas[0].(map[string]any)["quantidade"].(string), "2") {
		t.Fatalf("o orçamento não recebeu o que não era dele: %v", orc)
	}

	// o cliente do orçamento trocado na tela: vale o do orçamento, não o que o pedido vivo tinha anotado
	soft(t, c.do("POST", "/v1/orcamentos", map[string]any{"cliente_id": primeiro, "data": "2026-11-08",
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "3"}}}), 201) // um pedido antigo do primeiro, para o «repetir»
	segundo := novoCliente("Trocado na Tela", "(75) 99999-0095")
	soft(t, c.do("PUT", "/v1/orcamentos/"+pid, map[string]any{"cliente_id": segundo, "data": "2026-11-08",
		"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "7"}}}), 200)
	repor := func() {
		soft(t, c.do("PUT", "/v1/orcamentos/"+pid, map[string]any{"cliente_id": segundo, "data": "2026-11-08",
			"itens": []map[string]any{{"item_id": x.arroz, "quantidade": "7"}}}), 200)
	}
	intacto := func(passo string) {
		t.Helper()
		var o map[string]any
		c.do("GET", "/v1/orcamentos/"+pid, nil).JSON(&o)
		l := o["itens"].([]any)
		if o["cliente_id"] != segundo || len(l) != 1 || !strings.HasPrefix(l[0].(map[string]any)["quantidade"].(string), "7") {
			t.Errorf("%s: o orçamento trocado na tela mudou: %v", passo, o)
		}
	}
	soft(t, aplicar(c, doCliente), 409) // o arquivo do primeiro não devolve o orçamento a ele
	intacto("arquivo do cliente anterior")
	repor()
	soft(t, aplicar(c, estranho), 409) // e o arquivo sem cliente não entra num orçamento que tem um
	intacto("arquivo sem cliente")
	repor()
	falarVivo(t, c, "repetir o último pedido") // sem nome: é do cliente que o orçamento tem agora (sem pedido anterior)
	intacto("repetir")
	var vivo map[string]any
	c.do("GET", "/v1/ia/pedido-vivo", nil).JSON(&vivo)
	if pedidoVivoDe(vivo)["cliente_id"] != segundo {
		t.Errorf("o Assistente mostra o cliente do orçamento: %v", vivo)
	}
	falarVivo(t, c, "cancela tudo")

	// cliente da conversa inativado: 409 com a saída na tela, não «não encontrado»
	if _, err := h.db.Sys.Exec(context.Background(), `UPDATE pessoas SET ativo = false WHERE id = $1`, primeiro); err != nil {
		t.Fatal(err)
	}
	r = aplicar(c, doCliente)
	soft(t, r, 409)
	if !strings.Contains(string(r.Body), "inativo ou foi excluído") {
		t.Errorf("o aviso do cliente inativo: %s", r.Body)
	}
	semPedidoGravado(t, c)

	// número que casa com dois clientes ativos: não escolhe nenhum (quem decide é a pessoa)
	solto := manda("5575999990097", "lp6") // conversa sem cliente: os cadastros vêm depois do arquivo
	novoCliente("Telefone Repetido A", "(75) 99999-0097")
	novoCliente("Telefone Repetido B", "(75) 99999-0097")
	soft(t, aplicar(c, solto), 200)
	c.do("GET", "/v1/ia/pedido-vivo", nil).JSON(&vivo)
	if p := pedidoVivoDe(vivo); p["cliente_id"] != nil || len(p["itens"].([]any)) != 1 {
		t.Errorf("com dois clientes no número, ninguém é escolhido: %v", vivo)
	}
	// sonda: o mesmo número no celular e no telefone de UM cliente; a consulta nova (copiada de ca5d9772a) devolve quantas linhas?
	soft(t, c.do("POST", "/v1/clientes", map[string]any{"tipo_pessoa": "PF", "nome": "Um So Dois Campos", "celular": "(75) 99999-0098", "telefone": "(75) 99999-0098"}), 201)
	rows, err := h.db.Sys.Query(context.Background(), `SELECT p.nome FROM pessoas p, LATERAL (SELECT regexp_replace(regexp_replace(coalesce(n, ''), '\D', '', 'g'), '^55(\d{10,11})$', '\1') AS d
		FROM unnest(ARRAY[p.celular, p.telefone]) AS n) f
		WHERE p.tenant_id = $4 AND p.deleted_at IS NULL AND p.papel = 'cliente' AND right(f.d, 8) = $1 AND (length(f.d) < 10 OR $2 = '' OR left(f.d, 2) = $2)
		AND (p.ativo OR NOT $3::boolean)
		ORDER BY p.ativo DESC, p.updated_at DESC LIMIT 2`, "99990098", "75", true, m.tenant)
	if err != nil {
		t.Fatal(err)
	}
	nomes, err := pgx.CollectRows(rows, pgx.RowTo[string])
	t.Logf("SONDA linhas para um único cliente: %d %v (%v)", len(nomes), nomes, err)
}

func soft(t *testing.T, r resp, status int) {
	t.Helper()
	if r.Status != status {
		t.Errorf("status %d, quero %d: %s", r.Status, status, r.Body)
	}
}
