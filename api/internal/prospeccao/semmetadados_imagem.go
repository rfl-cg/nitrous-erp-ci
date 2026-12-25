package prospeccao

// CRM-G07: a foto do pedido pode ser JPEG, PNG ou WebP. O JPEG é recodificado (semMetadados); PNG e WebP têm os blocos de metadados
// (EXIF, texto, XMP, perfil de cor, data) descartados SEM decodificar os pixels: só os blocos da imagem seguem para o provedor de IA.

import (
	"bytes"
	"encoding/binary"
	"errors"
)

var errImagemInvalida = errors.New("imagem inválida")

// SemMetadadosImagem devolve a imagem sem EXIF, GPS nem textos embutidos. mediaType: image/jpeg, image/png ou image/webp.
func SemMetadadosImagem(mediaType string, b []byte) ([]byte, error) {
	switch mediaType {
	case "image/jpeg":
		return semMetadados(b)
	case "image/png":
		return pngSemMetadados(b)
	case "image/webp":
		return webpSemMetadados(b)
	}
	return nil, errImagemInvalida
}

var assinaturaPNG = []byte("\x89PNG\r\n\x1a\n")

// pngSemMetadados mantém só os blocos que formam a imagem (IHDR, PLTE, tRNS, IDAT, IEND); eXIf, tEXt, zTXt, iTXt, tIME, iCCP e o resto caem.
// O cabeçalho diz o tamanho ANTES de qualquer decodificação, com os mesmos limites do JPEG.
func pngSemMetadados(b []byte) ([]byte, error) {
	if !bytes.HasPrefix(b, assinaturaPNG) {
		return nil, errImagemInvalida
	}
	out := make([]byte, 0, len(b))
	out = append(out, assinaturaPNG...)
	pos, primeiro, fim := len(assinaturaPNG), true, false
	for pos+12 <= len(b) && !fim {
		n := int(binary.BigEndian.Uint32(b[pos : pos+4]))
		tipo := string(b[pos+4 : pos+8])
		if n < 0 || n > len(b)-pos-12 {
			return nil, errImagemInvalida
		}
		if primeiro {
			if tipo != "IHDR" || n != 13 {
				return nil, errImagemInvalida
			}
			w, h := int(binary.BigEndian.Uint32(b[pos+8:pos+12])), int(binary.BigEndian.Uint32(b[pos+12:pos+16]))
			if w < 1 || h < 1 || w > maxLadoPx || h > maxLadoPx || w*h > maxPixels {
				return nil, errImagemGrande
			}
			primeiro = false
		}
		switch tipo {
		case "IHDR", "PLTE", "tRNS", "IDAT", "IEND":
			out = append(out, b[pos:pos+12+n]...)
		}
		fim = tipo == "IEND"
		pos += 12 + n
	}
	if primeiro || !fim {
		return nil, errImagemInvalida
	}
	return out, nil
}

// webpSemMetadados remonta o contêiner RIFF sem os blocos EXIF, XMP e ICCP e baixa os bits correspondentes do VP8X.
func webpSemMetadados(b []byte) ([]byte, error) {
	if len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		return nil, errImagemInvalida
	}
	limite := 8 + int(binary.LittleEndian.Uint32(b[4:8]))
	if limite < 12 || limite > len(b) {
		return nil, errImagemInvalida
	}
	b = b[:limite]
	out := make([]byte, 12, len(b))
	copy(out, b[:12])
	pos := 12
	for pos+8 <= len(b) {
		tipo := string(b[pos : pos+4])
		n := int(binary.LittleEndian.Uint32(b[pos+4 : pos+8]))
		total := 8 + n + n&1 // o bloco tem sempre tamanho par
		if n < 0 || n > len(b)-pos-8 {
			return nil, errImagemInvalida
		}
		if pos+total > len(b) {
			total = len(b) - pos
		}
		switch tipo {
		case "EXIF", "XMP ", "ICCP":
		case "VP8X":
			if n < 10 {
				return nil, errImagemInvalida
			}
			ini := len(out)
			out = append(out, b[pos:pos+total]...)
			out[ini+8] &^= 0x20 | 0x08 | 0x04 // perfil ICC, EXIF e XMP
		default:
			out = append(out, b[pos:pos+total]...)
		}
		pos += total
	}
	if len(out) <= 12 {
		return nil, errImagemInvalida
	}
	binary.LittleEndian.PutUint32(out[4:8], uint32(len(out)-8))
	return out, nil
}
