package miniatura

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
	"time"
)

func TestLargura(t *testing.T) {
	casos := []struct{ in, want int }{
		{-5, 160}, {0, 160}, {1, 48}, {47, 48}, {48, 48}, {49, 64}, {64, 64}, {65, 80}, {100, 112},
		{160, 160}, {639, 640}, {640, 640}, {641, 640}, {100000, 640},
	}
	for _, c := range casos {
		got := Largura(c.in)
		if got != c.want {
			t.Errorf("Largura(%d) = %d, esperava %d", c.in, got, c.want)
		}
		if got%16 != 0 || got < LarguraMin || got > LarguraMax {
			t.Errorf("Largura(%d) = %d fora do intervalo ou não múltiplo de 16", c.in, got)
		}
	}
}

func pngDe(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func dims(t *testing.T, b []byte) (int, int) {
	t.Helper()
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("saída não é JPEG: %v", err)
	}
	return cfg.Width, cfg.Height
}

func TestGerar(t *testing.T) {
	vermelho := color.RGBA{R: 255, A: 255}
	casos := []struct {
		nome       string
		w, h, pedi int
		wantW      int
		wantH      int
	}{
		{"pequena não amplia", 20, 10, 160, 20, 10},
		{"larga", 400, 200, 100, 100, 50},
		{"alta", 200, 400, 100, 50, 100},
		{"quadrada", 300, 300, 150, 150, 150},
		{"muito larga mantém 1 de altura", 1000, 1, 100, 100, 1},
		{"do tamanho exato", 100, 80, 100, 100, 80},
	}
	for _, c := range casos {
		t.Run(c.nome, func(t *testing.T) {
			out, err := Gerar(pngDe(t, c.w, c.h, vermelho), c.pedi)
			if err != nil {
				t.Fatal(err)
			}
			gw, gh := dims(t, out)
			if gw != c.wantW || gh != c.wantH {
				t.Fatalf("saiu %dx%d, esperava %dx%d", gw, gh, c.wantW, c.wantH)
			}
			if max(gw, gh) > c.pedi {
				t.Fatalf("lado maior %d passa de %d", max(gw, gh), c.pedi)
			}
		})
	}
}

func TestGerarTransparenciaFicaBranca(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8)) // todo transparente
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	out, err := Gerar(b.Bytes(), 160)
	if err != nil {
		t.Fatal(err)
	}
	dec, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	r, g, bl, _ := dec.At(4, 4).RGBA()
	if r>>8 < 240 || g>>8 < 240 || bl>>8 < 240 {
		t.Fatalf("esperava fundo branco, veio %d,%d,%d", r>>8, g>>8, bl>>8)
	}
}

func TestGerarLixo(t *testing.T) {
	for _, in := range [][]byte{nil, {}, []byte("isto não é imagem"), {0x89, 'P', 'N', 'G'}} {
		if _, err := Gerar(in, 100); err == nil {
			t.Errorf("esperava erro para %q", in)
		}
	}
}

// pngCabecalhoGigante é um PNG válido só até o IHDR, que diz ser w x h: se Gerar decodificasse, falharia por falta de dados
// (ou alocaria memória demais); a recusa tem de vir antes, com a mensagem de «grande demais».
func pngCabecalhoGigante(w, h uint32) []byte {
	var b bytes.Buffer
	b.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], w)
	binary.BigEndian.PutUint32(ihdr[4:], h)
	ihdr[8], ihdr[9] = 8, 2 // 8 bits, RGB
	binary.Write(&b, binary.BigEndian, uint32(13))
	b.WriteString("IHDR")
	b.Write(ihdr)
	crc := crc32.NewIEEE()
	crc.Write([]byte("IHDR"))
	crc.Write(ihdr)
	binary.Write(&b, binary.BigEndian, crc.Sum32())
	return b.Bytes()
}

func TestGerarRecusaImagemGigante(t *testing.T) {
	ini := time.Now()
	_, err := Gerar(pngCabecalhoGigante(50000, 50000), 160)
	if err == nil {
		t.Fatal("esperava recusa")
	}
	if err.Error() != "imagem grande demais" {
		t.Fatalf("recusa pelo motivo errado: %v", err)
	}
	if d := time.Since(ini); d > 3*time.Second {
		t.Fatalf("demorou %v: parece que decodificou", d)
	}
	// logo abaixo do teto passa da checagem de tamanho (falha depois, por falta de dados, não por tamanho)
	if _, err := Gerar(pngCabecalhoGigante(6000, 6000), 160); err == nil || err.Error() == "imagem grande demais" {
		t.Fatalf("6000x6000 (36 Mpx) não devia ser recusada por tamanho: %v", err)
	}
}
