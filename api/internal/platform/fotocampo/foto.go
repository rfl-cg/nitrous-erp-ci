// Package fotocampo valida a foto que o Modo vendedor manda dentro do JSON (fachada no check-in e na assinatura do pedido):
// um JPEG já reduzido no aparelho, como data URL. Um limite só para todas as fotos de campo.
package fotocampo

import (
	"bytes"
	"encoding/base64"
	"strings"
)

const (
	PrefixoJPEG = "data:image/jpeg;base64,"
	// MaxBytes é o teto da foto de campo já reduzida (o aparelho reduz antes de mandar).
	MaxBytes = 400 << 10
)

// JPEGMagic são os primeiros bytes de todo JPEG.
var JPEGMagic = []byte{0xff, 0xd8, 0xff}

// DecodificarJPEG devolve os bytes do JPEG, ou o motivo da recusa. Vazio = sem foto.
func DecodificarJPEG(foto string) ([]byte, string) {
	switch {
	case foto == "":
		return nil, ""
	case !strings.HasPrefix(foto, PrefixoJPEG):
		return nil, "A foto deve ser um JPEG (data URL)."
	case len(foto) > base64.StdEncoding.EncodedLen(MaxBytes)+len(PrefixoJPEG):
		return nil, "A foto é grande demais (até 400 KB)."
	}
	b, err := base64.StdEncoding.DecodeString(foto[len(PrefixoJPEG):])
	if err != nil || !bytes.HasPrefix(b, JPEGMagic) {
		return nil, "A imagem não é um JPEG válido."
	}
	if len(b) > MaxBytes {
		return nil, "A foto é grande demais (até 400 KB)."
	}
	return b, ""
}
