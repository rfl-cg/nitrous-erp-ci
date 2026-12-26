// Package miniatura reduz fotos (PNG, JPEG, GIF) para o tamanho de uma lista, só com a biblioteca padrão.
// A saída é JPEG: a biblioteca padrão não tem codificador de WebP.
package miniatura

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
)

const (
	// LarguraMin e LarguraMax limitam o `w` pedido (cada largura distinta é uma cópia a mais em cache).
	LarguraMin = 48
	LarguraMax = 640
	// maxPixels evita decodificar uma imagem gigante só para fazer uma miniatura.
	maxPixels = 40_000_000
	qualidade = 78
)

// Largura leva o pedido ao intervalo aceito e a múltiplos de 16 (poucas cópias distintas).
func Largura(w int) int {
	if w <= 0 {
		return 160
	}
	if w < LarguraMin {
		w = LarguraMin
	}
	if w > LarguraMax {
		w = LarguraMax
	}
	return (w + 15) / 16 * 16
}

// Gerar devolve um JPEG com no máximo w pixels de largura (e de altura), mantendo a proporção. Imagem menor que isso
// não é ampliada.
func Gerar(data []byte, w int) ([]byte, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > maxPixels {
		return nil, errors.New("imagem grande demais")
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	dw, dh := sw, sh
	if sw > w || sh > w {
		if sw >= sh {
			dw, dh = w, max(1, sh*w/sw)
		} else {
			dw, dh = max(1, sw*w/sh), w
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	// média da área de origem que cobre cada pixel de destino (filtro de caixa): suficiente para uma miniatura
	for y := 0; y < dh; y++ {
		y0, y1 := b.Min.Y+y*sh/dh, b.Min.Y+max(y*sh/dh+1, (y+1)*sh/dh)
		for x := 0; x < dw; x++ {
			x0, x1 := b.Min.X+x*sw/dw, b.Min.X+max(x*sw/dw+1, (x+1)*sw/dw)
			var r, g, bl, n uint64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					cr, cg, cb, ca := src.At(sx, sy).RGBA()
					// transparência sobre fundo branco: o JPEG não tem alfa
					r += uint64(cr) + uint64(0xffff-ca)
					g += uint64(cg) + uint64(0xffff-ca)
					bl += uint64(cb) + uint64(0xffff-ca)
					n++
				}
			}
			dst.SetRGBA(x, y, color.RGBA{R: uint8(r / n >> 8), G: uint8(g / n >> 8), B: uint8(bl / n >> 8), A: 255})
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: qualidade}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
