package cadastros

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

func TestValidarLogo(t *testing.T) {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	if mime, err := validarLogo(b.Bytes()); err != nil || mime != "image/png" {
		t.Fatalf("PNG: %s %v", mime, err)
	}
	for _, v := range [][]byte{nil, []byte("<svg xmlns='http://www.w3.org/2000/svg' onload='alert(1)'/>"), []byte("texto"), make([]byte, (2<<20)+1), b.Bytes()[:24]} {
		if _, err := validarLogo(v); err == nil {
			t.Fatal("aceitou arquivo inv?lido")
		}
	}
}
