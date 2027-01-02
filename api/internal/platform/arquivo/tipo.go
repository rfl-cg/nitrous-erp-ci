// Package arquivo reconhece o tipo de um arquivo pelo CONTEÚDO (nunca pelo nome nem pelo Content-Type de quem manda).
package arquivo

import (
	"archive/zip"
	"bytes"
	"net/http"
	"path"
	"slices"
	"strings"

	"nitrous/api/internal/platform/rede"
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

// Imagem reconhece JPEG, PNG, WebP e GIF pelos primeiros bytes e devolve o tipo; vazio = não é.
func Imagem(b []byte) string {
	switch {
	case len(b) >= 3 && b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF:
		return "image/jpeg"
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "image/webp"
	case bytes.HasPrefix(b, []byte("GIF87a")), bytes.HasPrefix(b, []byte("GIF89a")):
		return "image/gif"
	}
	return ""
}

// PDF diz se os primeiros bytes são de um PDF.
func PDF(b []byte) bool { return bytes.HasPrefix(b, []byte("%PDF-")) }

// Tetos do «Ler pedido»: foto, PDF e planilha; o áudio tem o da transcrição. Quem lê e quem oferece o botão usam estes.
const (
	MaxPedido      = 10 << 20
	MaxPedidoAudio = 4 << 20
)

// LeituraDePedido diz se o «Ler pedido» lê um arquivo deste tipo e tamanho: "ia" (lê com IA), "planilha" (lê sem IA), "grande" (o tipo
// serve, mas passa do teto) ou "" (não lê).
func LeituraDePedido(mime string, tamanho int64) string {
	leitura, teto := "ia", int64(MaxPedido)
	switch mime {
	case "image/jpeg", "image/png", "image/webp", "application/pdf":
	case "audio/ogg", "audio/mp4", "audio/mpeg", "audio/wav", "audio/webm":
		teto = MaxPedidoAudio
	case mimeXlsx, "text/csv", "text/plain":
		leitura = "planilha"
	default:
		return ""
	}
	if tamanho > teto {
		return "grande"
	}
	return leitura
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
	case Imagem(b) != "":
		mime = Imagem(b)
	case PDF(b):
		mime = "application/pdf"
	case bytes.HasPrefix(b, []byte("#!AMR")):
		mime = "audio/amr"
	case len(b) >= 2 && b[0] == 0xFF && (b[1] == 0xF1 || b[1] == 0xF9):
		mime = "audio/aac"
	case len(b) >= 12 && string(b[4:8]) == "ftyp" && fotoISO(string(b[8:12])):
		return "", "", false // HEIC/AVIF: mesma caixa do MP4, mas não é áudio
	case temVideo(b):
		return "", "", false // vídeo não se guarda, nem mandado como documento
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

// temVideo diz se um MP4/MOV ou WebM traz imagem em movimento (o mesmo invólucro serve ao áudio): a trilha «vide» no MP4, a marca
// QuickTime, ou um codec de vídeo («V_…») no cabeçalho do WebM.
func temVideo(b []byte) bool {
	switch {
	case len(b) >= 12 && string(b[4:8]) == "ftyp":
		if string(b[8:12]) == "qt  " {
			return true
		}
		// caixa hdlr: tipo, 4 bytes de versão e marcas, 4 reservados, e o tipo da trilha
		for resto := b; ; {
			i := bytes.Index(resto, []byte("hdlr"))
			if i < 0 || i+16 > len(resto) {
				return false
			}
			if string(resto[i+12:i+16]) == "vide" {
				return true
			}
			resto = resto[i+4:]
		}
	case bytes.HasPrefix(b, []byte{0x1A, 0x45, 0xDF, 0xA3}):
		cabecalho := b[:min(len(b), 64<<10)]
		for _, codec := range []string{"V_VP8", "V_VP9", "V_AV1", "V_MPEG", "V_THEORA"} {
			if bytes.Contains(cabecalho, []byte(codec)) {
				return true
			}
		}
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

// executaveis são as extensões que um documento de escritório nunca traz dentro.
var executaveis = []string{".exe", ".dll", ".com", ".scr", ".msi", ".bat", ".cmd", ".ps1", ".vbs", ".js", ".jar", ".apk", ".sh", ".lnk", ".hta"}

// lerDoZip é a única porta para inflar uma entrada; o teste soma o que passa por ela.
var lerDoZip = lerEntrada

// maxEntradasZip é folgado para um documento de verdade; acima disso não se examina.
const maxEntradasZip = 10_000

// escritorio aceita o ZIP só quando é um documento de escritório de verdade (ODF ou OOXML) sem macro. Confere TODAS as entradas antes
// de decidir; do conteúdo, lê só o «mimetype» e o índice de tipos.
func escritorio(b []byte) (string, string, bool) {
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil || len(z.File) > maxEntradasZip {
		return "", "", false
	}
	var tipos, mimetype, conteudo bool
	var ooxml, extOoxml, odfMime string
	for _, f := range z.File {
		n := strings.ToLower(f.Name)
		if strings.HasSuffix(n, "vbaproject.bin") || strings.HasPrefix(n, "basic/") || strings.HasPrefix(n, "scripts/") ||
			slices.Contains(executaveis, path.Ext(n)) {
			return "", "", false // macro ou programa
		}
		switch {
		case f.Name == "[Content_Types].xml":
			// só um: um índice central que repete a entrada faria inflar o mesmo bloco milhares de vezes
			if tipos {
				return "", "", false
			}
			// a macro pode ter outro nome: o índice de tipos a denuncia
			indice, ok := lerDoZip(f, 1<<20)
			minusculo := bytes.ToLower(indice)
			if !ok || bytes.Contains(minusculo, []byte("vbaproject")) || bytes.Contains(minusculo, []byte("macroenabled")) {
				return "", "", false
			}
			tipos = true
		case n == "word/document.xml":
			ooxml, extOoxml = mimeDocx, ".docx"
		case n == "xl/workbook.xml":
			ooxml, extOoxml = mimeXlsx, ".xlsx"
		case n == "ppt/presentation.xml":
			ooxml, extOoxml = mimePptx, ".pptx"
		case n == "content.xml":
			conteudo = true
		case f.Name == "mimetype":
			if mimetype {
				return "", "", false
			}
			mimetype = true
			m, ok := lerDoZip(f, 100)
			if !ok {
				return "", "", false
			}
			odfMime = string(m)
		}
	}
	if ext, ok := odf[odfMime]; ok && conteudo {
		return odfMime, ext, true
	}
	if odfMime == "" && tipos && ooxml != "" {
		return ooxml, extOoxml, true
	}
	return "", "", false
}

// lerEntrada lê uma entrada pequena do ZIP; maior que max (ou ilegível) é recusada.
func lerEntrada(f *zip.File, max int64) ([]byte, bool) {
	r, err := f.Open()
	if err != nil {
		return nil, false
	}
	defer r.Close()
	b, err := rede.LerCorpo(r, max)
	return b, err == nil
}

// Avisos de um arquivo recebido de terceiros (não há antivírus): por que abrir com cuidado.
const (
	AvisoExecutavel = "executavel"
	AvisoMacro      = "macro"
	AvisoPagina     = "pagina" // HTML, SVG e afins: o navegador executaria
	AvisoCompactado = "compactado"
)

var (
	extensoesMacro      = []string{".docm", ".dotm", ".xlsm", ".xltm", ".xlam", ".xlsb", ".pptm", ".potm", ".ppsm", ".ppam"}
	extensoesPagina     = []string{".html", ".htm", ".xhtml", ".shtml", ".svg", ".mht", ".mhtml"}
	extensoesCompactado = []string{".zip", ".rar", ".7z", ".gz", ".tgz", ".bz2", ".xz", ".tar", ".iso", ".img", ".cab"}
	assinaturasDe       = []struct {
		aviso string
		marca []byte
	}{
		{AvisoExecutavel, []byte("MZ")}, {AvisoExecutavel, []byte("\x7fELF")}, {AvisoExecutavel, []byte("#!")},
		{AvisoMacro, []byte{0xD0, 0xCF, 0x11, 0xE0}}, // Office antigo: pode trazer macro e não há como saber
		{AvisoCompactado, []byte("Rar!")}, {AvisoCompactado, []byte{'7', 'z', 0xBC, 0xAF}}, {AvisoCompactado, []byte{0x1F, 0x8B}},
	}
)

// Aviso classifica o risco de um arquivo de terceiros pelo nome e pelo conteúdo; vazio = nada a avisar. O conteúdo compactado
// não é aberto.
func Aviso(nome string, b []byte) string {
	ext := strings.ToLower(path.Ext(nome))
	switch {
	case slices.Contains(executaveis, ext):
		return AvisoExecutavel
	case slices.Contains(extensoesMacro, ext):
		return AvisoMacro
	case slices.Contains(extensoesPagina, ext):
		return AvisoPagina
	}
	if bytes.HasPrefix(b, []byte("PK\x03\x04")) {
		if _, _, ok := escritorio(b); ok {
			return ""
		}
		if bytes.Contains(bytes.ToLower(b), []byte("vbaproject.bin")) {
			return AvisoMacro
		}
		return AvisoCompactado
	}
	for _, a := range assinaturasDe {
		if bytes.HasPrefix(b, a.marca) {
			return a.aviso
		}
	}
	if slices.Contains(extensoesCompactado, ext) {
		return AvisoCompactado
	}
	inicio := bytes.ToLower(b[:min(len(b), 64<<10)])
	if ehTexto(b) {
		for _, m := range marcasDeAtivo {
			if bytes.Contains(inicio, m) {
				return AvisoPagina
			}
		}
	}
	return ""
}

// TipoDe é o tipo de um arquivo de terceiros pelo conteúdo, para quem guarda qualquer um (o anexo de um e-mail): o de
// Recebido quando é um formato aceito, senão o que os primeiros bytes indicam.
func TipoDe(b []byte, nome string) string {
	if mime, _, ok := Recebido(b, nome); ok {
		return mime
	}
	mime, _, _ := strings.Cut(http.DetectContentType(b), ";")
	return mime
}
