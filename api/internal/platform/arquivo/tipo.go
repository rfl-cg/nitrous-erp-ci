// Package arquivo reconhece o tipo de um arquivo pelo CONTEÚDO (nunca pelo nome nem pelo Content-Type de quem manda).
package arquivo

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"strings"

	"nitrous/api/internal/platform/texto"
)

// Audio reconhece o formato de áudio pelos primeiros bytes (WebM, Ogg, MP4/M4A, WAV, MP3) e devolve o tipo canônico; vazio = não é.
func Audio(b []byte) string {
	switch {
	case len(b) >= 4 && bytes.Equal(b[:4], []byte{0x1A, 0x45, 0xDF, 0xA3}):
		return "audio/webm"
	case len(b) >= 4 && string(b[:4]) == "OggS":
		return "audio/ogg"
	case len(b) >= 12 && string(b[4:8]) == "ftyp":
		return "audio/mp4"
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WAVE":
		return "audio/wav"
	case len(b) >= 3 && string(b[:3]) == "ID3", len(b) >= 2 && b[0] == 0xFF && b[1]&0xE0 == 0xE0:
		return "audio/mpeg"
	}
	return ""
}

var extensoes = map[string]string{
	"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp", "image/gif": ".gif", "application/pdf": ".pdf",
	"audio/ogg": ".ogg", "audio/mp4": ".m4a", "audio/mpeg": ".mp3", "audio/wav": ".wav", "audio/webm": ".webm", "audio/aac": ".aac", "audio/amr": ".amr",
}

// Recebido diz o tipo e a extensão de um arquivo que veio de fora (o que o cliente manda pelo WhatsApp). ok=false: não é aceito.
// Entram imagem, áudio, PDF, documento de escritório sem macro e texto (CSV e XML). HTML, SVG, programa, ZIP comum e o resto ficam de
// fora. A extensão sai daqui, nunca do nome de quem mandou; nome só separa CSV de texto.
func Recebido(b []byte, nome string) (mime, ext string, ok bool) {
	switch {
	case len(b) == 0:
		return "", "", false
	case len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		mime = "image/jpeg"
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		mime = "image/png"
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		mime = "image/webp"
	case bytes.HasPrefix(b, []byte("GIF87a")), bytes.HasPrefix(b, []byte("GIF89a")):
		mime = "image/gif"
	case bytes.HasPrefix(b, []byte("%PDF-")):
		mime = "application/pdf"
	case bytes.HasPrefix(b, []byte("#!AMR")):
		mime = "audio/amr"
	case len(b) >= 2 && b[0] == 0xFF && (b[1] == 0xF1 || b[1] == 0xF9):
		mime = "audio/aac"
	case len(b) >= 12 && string(b[4:8]) == "ftyp" && fotoISO(string(b[8:12])):
		return "", "", false // HEIC/AVIF: mesma caixa do MP4, mas não é áudio
	case bytes.HasPrefix(b, []byte("PK\x03\x04")):
		return escritorio(b)
	case ehTexto(b):
		return tipoDeTexto(b, nome)
	default:
		mime = Audio(b)
	}
	ext, ok = extensoes[mime]
	if !ok {
		return "", "", false
	}
	return mime, ext, true
}

func fotoISO(marca string) bool {
	switch marca {
	case "heic", "heix", "hevc", "mif1", "msf1", "avif", "avis":
		return true
	}
	return false
}

func ehTexto(b []byte) bool {
	return strings.HasPrefix(http.DetectContentType(b), "text/") && !bytes.Contains(b, []byte{0})
}

// marcasDeAtivo são o começo de um conteúdo que o navegador executaria se o abrisse como página.
var marcasDeAtivo = [][]byte{[]byte("<!doctype html"), []byte("<html"), []byte("<head"), []byte("<body"), []byte("<script"), []byte("<svg"), []byte("<iframe")}

func tipoDeTexto(b []byte, nome string) (string, string, bool) {
	baixo := bytes.ToLower(b)
	for _, m := range marcasDeAtivo {
		if bytes.Contains(baixo, m) {
			return "", "", false
		}
	}
	if bytes.HasPrefix(bytes.TrimLeft(texto.SemBOMBytes(baixo), " \t\r\n"), []byte("<?xml")) {
		return "application/xml", ".xml", true
	}
	if strings.HasSuffix(strings.ToLower(nome), ".csv") {
		return "text/csv", ".csv", true
	}
	return "text/plain", ".txt", true
}

const (
	mimeDocx = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	mimeXlsx = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	mimePptx = "application/vnd.openxmlformats-officedocument.presentationml.presentation"
)

var odf = map[string]string{
	"application/vnd.oasis.opendocument.text":         ".odt",
	"application/vnd.oasis.opendocument.spreadsheet":  ".ods",
	"application/vnd.oasis.opendocument.presentation": ".odp",
}

// escritorio aceita o ZIP só quando é um documento de escritório sem macro (lê o índice do ZIP, sem descompactar o conteúdo).
func escritorio(b []byte) (string, string, bool) {
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return "", "", false
	}
	tipos, mime, ext := false, "", ""
	for _, f := range z.File {
		n := strings.ToLower(f.Name)
		switch {
		case strings.HasSuffix(n, "vbaproject.bin"), strings.HasPrefix(n, "basic/"), strings.HasPrefix(n, "scripts/"):
			return "", "", false // macro
		case f.Name == "[Content_Types].xml":
			tipos = true
		case n == "word/document.xml":
			mime, ext = mimeDocx, ".docx"
		case n == "xl/workbook.xml":
			mime, ext = mimeXlsx, ".xlsx"
		case n == "ppt/presentation.xml":
			mime, ext = mimePptx, ".pptx"
		case f.Name == "mimetype":
			r, err := f.Open()
			if err != nil {
				return "", "", false
			}
			m, err := io.ReadAll(io.LimitReader(r, 100))
			_ = r.Close()
			if e, ok := odf[string(m)]; ok && err == nil {
				return string(m), e, true
			}
		}
	}
	if !tipos || mime == "" {
		return "", "", false
	}
	return mime, ext, true
}
