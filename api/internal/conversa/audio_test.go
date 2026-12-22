package conversa

import (
	"encoding/binary"
	"testing"
)

func oggCom(granulo int64, extra int) []byte {
	b := []byte("OggS\x00\x04")
	g := make([]byte, 8)
	binary.LittleEndian.PutUint64(g, uint64(granulo))
	b = append(b, g...)
	return append(b, make([]byte, extra)...)
}

func TestDuracaoOgg(t *testing.T) {
	if d := duracaoOgg(oggCom(48000*30, 100)); d != 30 {
		t.Fatalf("30 s: %d", d)
	}
	if d := duracaoOgg(oggCom(48000*2+1, 10)); d != 3 {
		t.Fatalf("arredonda para cima: %d", d)
	}
	if duracaoOgg([]byte("RIFF\x00\x00\x00\x00WAVE")) != 0 || duracaoOgg(oggCom(-5, 4)) != 0 || duracaoOgg([]byte("OggS")) != 0 {
		t.Fatal("não-Ogg, grânulo inválido e cabeçalho curto valem 0")
	}
	if maxBytesPorSegundoDe("audio/ogg") >= maxBytesPorSegundoDe("audio/wav") {
		t.Fatal("áudio comprimido tem teto menor que o WAV")
	}
}
