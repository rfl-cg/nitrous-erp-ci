package prospeccao

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/png"
	"testing"
)

func blocoPNG(tipo string, dados []byte) []byte {
	b := make([]byte, 8, 12+len(dados))
	binary.BigEndian.PutUint32(b, uint32(len(dados)))
	copy(b[4:], tipo)
	b = append(b, dados...)
	return binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(b[4:]))
}

// pngComMetadados insere eXIf, tEXt e tIME (com GPS e endereço) depois do IHDR de um PNG válido.
func pngComMetadados(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	b := buf.Bytes()
	ini := 8 + 12 + 13 // assinatura + IHDR
	extra := append(blocoPNG("eXIf", []byte("Exif\x00\x00GPSLatitude")), blocoPNG("tEXt", []byte("Comment\x00Rua Exemplo 123"))...)
	extra = append(extra, blocoPNG("tIME", make([]byte, 7))...)
	return append(append(append([]byte{}, b[:ini]...), extra...), b[ini:]...)
}

func TestPNGSemMetadados(t *testing.T) {
	foto := pngComMetadados(t, 20, 10)
	for _, m := range []string{"Exif", "GPSLatitude", "Rua Exemplo"} {
		if !bytes.Contains(foto, []byte(m)) {
			t.Fatalf("o PNG de teste devia conter %q", m)
		}
	}
	limpa, err := SemMetadadosImagem("image/png", foto)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"Exif", "GPSLatitude", "Rua Exemplo", "eXIf", "tEXt", "tIME"} {
		if bytes.Contains(limpa, []byte(m)) {
			t.Errorf("a saída ainda contém %q", m)
		}
	}
	c, err := png.DecodeConfig(bytes.NewReader(limpa))
	if err != nil || c.Width != 20 || c.Height != 10 {
		t.Errorf("a saída devia ser o mesmo PNG 20×10: %+v, %v", c, err)
	}
	if _, err := png.Decode(bytes.NewReader(limpa)); err != nil {
		t.Errorf("a saída devia decodificar: %v", err)
	}
}

func TestPNGLimitesEQuebrado(t *testing.T) {
	grande := pngComMetadados(t, 10, 10)
	binary.BigEndian.PutUint32(grande[16:20], maxLadoPx+1) // largura no IHDR
	if _, err := SemMetadadosImagem("image/png", grande); !errors.Is(err, errImagemGrande) {
		t.Errorf("lado acima do limite: %v", err)
	}
	ok := pngComMetadados(t, 10, 10)
	for nome, b := range map[string][]byte{"cortado": ok[:len(ok)-20], "sem assinatura": ok[8:], "vazio": nil, "tamanho absurdo": append(append([]byte{}, assinaturaPNG...), 0xFF, 0xFF, 0xFF, 0xFF, 'I', 'H', 'D', 'R')} {
		if _, err := SemMetadadosImagem("image/png", b); err == nil {
			t.Errorf("%s: devia recusar", nome)
		}
	}
}

func blocoRIFF(tipo string, dados []byte) []byte {
	b := append([]byte(tipo), 0, 0, 0, 0)
	binary.LittleEndian.PutUint32(b[4:], uint32(len(dados)))
	b = append(b, dados...)
	if len(dados)&1 == 1 {
		b = append(b, 0)
	}
	return b
}

func TestWebPSemMetadados(t *testing.T) {
	vp8x := make([]byte, 10)
	vp8x[0] = 0x20 | 0x10 | 0x08 | 0x04 // ICC, alfa, EXIF e XMP
	corpo := []byte("WEBP")
	corpo = append(corpo, blocoRIFF("VP8X", vp8x)...)
	corpo = append(corpo, blocoRIFF("ICCP", []byte("perfil"))...)
	corpo = append(corpo, blocoRIFF("VP8L", []byte("pixels!"))...)
	corpo = append(corpo, blocoRIFF("EXIF", []byte("Exif\x00\x00GPSLatitude"))...)
	corpo = append(corpo, blocoRIFF("XMP ", []byte("<x:xmpmeta>Rua Exemplo</x:xmpmeta>"))...)
	foto := append([]byte("RIFF\x00\x00\x00\x00"), corpo...)
	binary.LittleEndian.PutUint32(foto[4:], uint32(len(corpo)))

	limpa, err := SemMetadadosImagem("image/webp", foto)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"Exif", "GPSLatitude", "xmpmeta", "Rua Exemplo", "perfil", "EXIF", "XMP ", "ICCP"} {
		if bytes.Contains(limpa, []byte(m)) {
			t.Errorf("a saída ainda contém %q", m)
		}
	}
	if !bytes.Contains(limpa, []byte("pixels!")) || !bytes.Contains(limpa, []byte("VP8L")) {
		t.Error("a saída perdeu os pixels")
	}
	if got := int(binary.LittleEndian.Uint32(limpa[4:8])); got != len(limpa)-8 {
		t.Errorf("tamanho RIFF %d, esperado %d", got, len(limpa)-8)
	}
	if i := bytes.Index(limpa, []byte("VP8X")); i < 0 || limpa[i+8] != 0x10 {
		t.Errorf("os bits de ICC, EXIF e XMP do VP8X deviam estar baixos (só alfa fica): %x", limpa)
	}
	for nome, b := range map[string][]byte{"vazio": nil, "sem WEBP": []byte("RIFF\x04\x00\x00\x00WAVE"), "tamanho maior que o arquivo": append([]byte("RIFF\xff\x00\x00\x00WEBP"), blocoRIFF("VP8L", []byte("x"))...)} {
		if _, err := SemMetadadosImagem("image/webp", b); err == nil {
			t.Errorf("%s: devia recusar", nome)
		}
	}
}
