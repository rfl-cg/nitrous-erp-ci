package whatsapp

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// CO-03/CO-04: o áudio vem em base64 dentro do JSON e pode passar de 1 MiB (o teto padrão das respostas); o teto da chamada acompanha o do áudio.
func TestEvolutionBaixarAudio(t *testing.T) {
	grande := make([]byte, 2<<20) // 2 MiB → ~2,7 MiB em base64
	grande[0] = 'O'
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !strings.HasPrefix(r.URL.Path, "/chat/getBase64FromMediaMessage/") {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"base64":"data:audio/ogg;base64,` + base64.StdEncoding.EncodeToString(grande) + `"}`))
	}))
	defer srv.Close()
	e := &Evolution{URL: srv.URL, Chave: "k", Instancia: "i"}
	b, err := e.BaixarAudio(context.Background(), "ID1", 4<<20)
	if err != nil || len(b) != len(grande) || b[0] != 'O' {
		t.Fatalf("áudio de 2 MiB: %d bytes, erro %v", len(b), err)
	}
	if _, err := e.BaixarAudio(context.Background(), "ID1", 1<<20); err == nil {
		t.Fatal("áudio acima do teto pedido deveria ser recusado")
	}
}

func TestAudioSegundos(t *testing.T) {
	ev, ok := LerEvento([]byte(`{"event":"messages.upsert","instance":"i","data":{"key":{"remoteJid":"5571999991234@s.whatsapp.net","id":"V1"},"message":{"audioMessage":{"seconds":7,"ptt":true}}}}`))
	if !ok {
		t.Fatal("evento")
	}
	ms := ev.Mensagens()
	if len(ms) != 1 || ms[0].AudioSegundos() != 7 {
		t.Fatalf("duração da nota de voz: %+v", ms)
	}
	if (MensagemEvento{}).AudioSegundos() != 0 {
		t.Fatal("sem áudio, zero")
	}
}
