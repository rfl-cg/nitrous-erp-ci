package arquivo

import (
	"archive/zip"
	"bytes"
	"testing"
)

func zipCom(nomes ...string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, n := range nomes {
		w, _ := z.Create(n)
		_, _ = w.Write([]byte("x"))
	}
	_ = z.Close()
	return b.Bytes()
}

const odt = "application/vnd.oasis.opendocument.text"

// zipDe monta um ZIP com os pares nome, conteúdo, nessa ordem.
func zipDe(pares ...string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for i := 0; i+1 < len(pares); i += 2 {
		w, _ := z.Create(pares[i])
		_, _ = w.Write([]byte(pares[i+1]))
	}
	_ = z.Close()
	return b.Bytes()
}

func TestLeituraDePedido(t *testing.T) {
	for _, c := range []struct {
		mime    string
		tamanho int64
		quer    string
	}{
		{"image/jpeg", MaxPedido, "ia"}, {"image/jpeg", MaxPedido + 1, "grande"}, {"application/pdf", 10, "ia"},
		{"audio/ogg", MaxPedidoAudio, "ia"}, {"audio/ogg", MaxPedidoAudio + 1, "grande"}, {"text/csv", 10, "planilha"},
		{mimeXlsx, 10, "planilha"}, {mimeDocx, 10, ""}, {"image/gif", 10, ""}, {"audio/amr", 10, ""},
	} {
		if got := LeituraDePedido(c.mime, c.tamanho); got != c.quer {
			t.Errorf("%s %d: %q, quero %q", c.mime, c.tamanho, got, c.quer)
		}
	}
}

func TestRecebido(t *testing.T) {
	aceitos := []struct {
		dados []byte
		nome  string
		ext   string
	}{
		{[]byte("\xff\xd8\xff\xe0xx"), "a.exe", ".jpg"},
		{[]byte("\x89PNG\r\n\x1a\nxx"), "", ".png"},
		{[]byte("%PDF-1.7 x"), "x.html", ".pdf"},
		{[]byte("OggS\x00\x02"), "", ".ogg"},
		{[]byte("\xff\xf1\x50\x80"), "", ".aac"},
		{[]byte("#!AMR\n"), "", ".amr"},
		{[]byte("a;b;c\n1;2;3\n"), "lista.CSV", ".csv"},
		{[]byte("<?xml version=\"1.0\"?><nfeProc/>"), "nota.xml", ".xml"},
		{[]byte("rem apaga tudo\n"), "a.bat", ".txt"},
		{zipCom("[Content_Types].xml", "xl/workbook.xml"), "p.zip", ".xlsx"},
		{zipCom("[Content_Types].xml", "word/document.xml"), "", ".docx"},
		{zipDe("mimetype", odt, "content.xml", "<x/>"), "", ".odt"},
		{[]byte("\x00\x00\x00\x18ftypM4A \x00\x00\x00\x20hdlr\x00\x00\x00\x00\x00\x00\x00\x00soun\x00"), "", ".m4a"},
		{[]byte("\x1a\x45\xdf\xa3....A_OPUS...."), "", ".webm"},
	}
	for _, c := range aceitos {
		if _, ext, ok := Recebido(c.dados, c.nome); !ok || ext != c.ext {
			t.Errorf("%q %q: ok=%v ext=%q, quero %q", c.dados[:4], c.nome, ok, ext, c.ext)
		}
	}
	recusados := [][]byte{
		nil,
		[]byte("<!DOCTYPE html><p>oi"),
		[]byte("   <svg xmlns=\"x\" onload=\"alert(1)\"/>"),
		[]byte("<?xml version=\"1.0\"?><svg/>"),
		[]byte("texto <script>alert(1)</script>"),
		[]byte("MZ\x90\x00\x03\x00\x00\x00"),
		[]byte("\x7fELF\x02\x01\x01\x00\x00\x00"),
		[]byte("\x00\x00\x00\x18ftypheic\x00\x00"),
		zipCom("qualquer.exe"),
		zipCom("[Content_Types].xml", "word/document.xml", "word/vbaProject.bin"),
		[]byte("\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1\x00\x00"),
		// ODF: o «mimetype» vem primeiro, e o resto do ZIP ainda é conferido
		zipDe("mimetype", odt, "content.xml", "<x/>", "Basic/Standard/Module1.xml", "Sub x"),
		zipDe("mimetype", odt, "content.xml", "<x/>", "Scripts/python/x.py", "import os"),
		zipDe("mimetype", odt, "content.xml", "<x/>", "virus.exe", "MZ"),
		zipDe("mimetype", odt, "virus.exe", "MZ"),
		zipDe("mimetype", odt), // sem content.xml não é documento
		zipDe("mimetype", "application/zip", "content.xml", "<x/>"),
		zipDe("[Content_Types].xml", `<Override ContentType="application/vnd.ms-office.vbaProject"/>`, "word/document.xml", "<x/>", "word/outro.bin", "x"),
		zipDe("[Content_Types].xml", `<Default ContentType="application/vnd.ms-excel.sheet.macroEnabled.main+xml"/>`, "xl/workbook.xml", "<x/>"),
		zipCom("[Content_Types].xml", "word/document.xml", "word/embeddings/payload.js"),
		// vídeo não entra, nem como documento
		[]byte("\x00\x00\x00\x18ftypisom\x00\x00\x00\x20hdlr\x00\x00\x00\x00\x00\x00\x00\x00vide\x00"),
		[]byte("\x00\x00\x00\x14ftypqt  \x00\x00\x00\x00"),
		[]byte("\x1a\x45\xdf\xa3....V_VP8....A_OPUS"),
	}
	for _, d := range recusados {
		if mime, _, ok := Recebido(d, "x.txt"); ok {
			t.Errorf("%q: aceito como %s", d, mime)
		}
	}
}
