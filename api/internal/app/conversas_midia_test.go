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
	if m := arquivoNaCaixa(t, x.c, conv, 4); m.Arquivo.Estado != mensageria.MidiaFalhou {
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
