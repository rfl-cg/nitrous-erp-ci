package conversa

import (
	"bytes"
	"context"
	"fmt"
	"strings"
)

// Transcritor é o provedor de transcrição de voz no servidor (CO-01). É a camada trocável: hoje só existe o «simulado» (testes e E2E);
// o provedor pago real entra no CO-03 implementando esta interface, sem mexer no resto. O áudio nunca é guardado: vive só na memória
// da requisição.
type Transcritor interface {
	Nome() string
	// Transcrever recebe o áudio curto (WAV, Ogg ou WebM/Opus) e devolve o texto. segundos é a duração informada pelo app.
	Transcrever(ctx context.Context, audio []byte, tipo string) (string, error)
}

// ComCusto é opcional: o provedor informa o custo por segundo de áudio em micro-dólares (o do simulado e o padrão da conversa é 40).
type ComCusto interface{ CustoSegundoMicro() int64 }

// STTConfig é a configuração do provedor de transcrição (NITROUS_STT_*).
type STTConfig struct {
	Provedor string // vazio = desligada; «simulado» (testes); «openai» = qualquer serviço no formato de /audio/transcriptions (OpenAI, Groq…)
	URL      string // base do serviço (padrão https://api.openai.com/v1)
	Chave    string
	Modelo   string // padrão whisper-1
	// CustoSegMicro: custo por segundo de áudio, em micro-dólares, para o teto diário. Padrão 100 (US$ 0,006/min).
	CustoSegMicro int64
}

// NovoTranscritorCom monta o provedor pela configuração completa (CO-03). «openai» sem chave dá erro: a transcrição fica desligada.
func NovoTranscritorCom(c STTConfig) (Transcritor, error) {
	switch strings.ToLower(strings.TrimSpace(c.Provedor)) {
	case "openai", "compativel":
		return NovoOpenAICompat(c)
	}
	return NovoTranscritor(c.Provedor)
}

// NovoTranscritor escolhe o provedor pelo nome da configuração (NITROUS_STT_PROVEDOR). Vazio = desligado (nil).
func NovoTranscritor(nome string) (Transcritor, error) {
	switch strings.ToLower(strings.TrimSpace(nome)) {
	case "":
		return nil, nil
	case "simulado":
		return Simulado{}, nil
	}
	return nil, fmt.Errorf("provedor de transcrição desconhecido: %q", nome)
}

// Simulado não ouve nada: se o áudio começa com «SIMULADO:», devolve o texto depois dele; senão, uma frase fixa de venda. Serve aos testes.
type Simulado struct{}

func (Simulado) Nome() string { return "simulado" }

func (Simulado) Transcrever(_ context.Context, audio []byte, _ string) (string, error) {
	if i := bytes.Index(audio, []byte("SIMULADO:")); i >= 0 {
		return strings.TrimSpace(string(audio[i+len("SIMULADO:"):])), nil
	}
	return "duas caixas de parafuso", nil
}
