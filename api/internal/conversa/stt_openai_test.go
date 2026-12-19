package conversa

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOpenAICompatTranscreve(t *testing.T) {
	var auth, ct, corpo string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, ct = r.Header.Get("Authorization"), r.Header.Get("Content-Type")
		b, _ := io.ReadAll(r.Body)
		corpo = string(b)
		if r.URL.Path != "/v1/audio/transcriptions" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"text":"  duas caixas de arroz "}`))
	}))
	defer srv.Close()
	tr, err := NovoTranscritorCom(STTConfig{Provedor: "openai", URL: srv.URL + "/v1", Chave: "segredo-x", CustoSegMicro: 80})
	if err != nil {
		t.Fatal(err)
	}
	txt, err := tr.Transcrever(context.Background(), []byte("RIFF\x00\x00\x00\x00WAVEdados"), "audio/wav")
	if err != nil || txt != "duas caixas de arroz" {
		t.Fatalf("texto %q erro %v", txt, err)
	}
	if auth != "Bearer segredo-x" || !strings.HasPrefix(ct, "multipart/form-data") || !strings.Contains(corpo, `name="model"`) || !strings.Contains(corpo, "language") {
		t.Fatalf("pedido: %q %q", auth, ct)
	}
	if c := tr.(ComCusto).CustoSegundoMicro(); c != 80 {
		t.Fatalf("custo %d", c)
	}
}

func TestOpenAICompatErrosNaoVazamChaveNemURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "chave segredo-x inválida", http.StatusUnauthorized)
	}))
	defer srv.Close()
	tr, _ := NovoTranscritorCom(STTConfig{Provedor: "openai", URL: srv.URL, Chave: "segredo-x"})
	_, err := tr.Transcrever(context.Background(), []byte("x"), "audio/ogg")
	if err == nil || strings.Contains(err.Error(), "segredo-x") || strings.Contains(err.Error(), srv.URL) {
		t.Fatalf("erro vaza dados: %v", err)
	}
	if _, err := NovoTranscritorCom(STTConfig{Provedor: "openai"}); err == nil {
		t.Fatal("sem chave a transcrição não liga")
	}
	if _, err := NovoTranscritorCom(STTConfig{Provedor: "openai", URL: "http://exemplo.com", Chave: "k"}); err == nil {
		t.Fatal("http fora de localhost é recusado")
	}
}
