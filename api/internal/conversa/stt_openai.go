package conversa

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"time"

	"nitrous/api/internal/platform/rede"
)

// OpenAICompat é o provedor real de transcrição (CO-03): fala o formato POST {URL}/audio/transcriptions (multipart: file, model, language,
// response_format), que a OpenAI, a Groq e outros serviços aceitam, então trocar de serviço é só mudar URL, chave e modelo. Privacidade:
// o áudio vive só na memória da requisição, vai direto ao provedor e nunca é gravado aqui; a chave e a URL nunca entram em log nem em erro.
type OpenAICompat struct {
	base   string
	chave  string
	modelo string
	custo  int64
	nome   string
	HTTP   *http.Client
}

const (
	sttURLPadrao    = "https://api.openai.com/v1"
	sttModeloPadrao = "whisper-1"
	sttCustoPadrao  = 100 // US$ 0,006/min ≈ 100 µUSD/s
)

func NovoOpenAICompat(c STTConfig) (*OpenAICompat, error) {
	if strings.TrimSpace(c.Chave) == "" {
		return nil, errors.New("NITROUS_STT_CHAVE ausente: a transcrição no servidor fica desativada")
	}
	base := strings.TrimRight(strings.TrimSpace(c.URL), "/")
	if base == "" {
		base = sttURLPadrao
	}
	// o endereço é configuração de quem instala (não de usuário): só a forma é conferida, https (http só em máquina local)
	if _, motivo := rede.ValidarURL(base, rede.Regras{SoHTTPS: true, HTTPLocal: true, SemUsuario: true, ExigeHost: true}); motivo != rede.URLOk {
		return nil, errors.New("NITROUS_STT_URL: use https (http só em localhost)")
	}
	modelo := strings.TrimSpace(c.Modelo)
	if modelo == "" {
		modelo = sttModeloPadrao
	}
	custo := c.CustoSegMicro
	if custo <= 0 {
		custo = sttCustoPadrao
	}
	return &OpenAICompat{base: base, chave: c.Chave, modelo: modelo, custo: custo, nome: "openai", HTTP: rede.ClienteHostFixo(45 * time.Second)}, nil
}

func (o *OpenAICompat) Nome() string { return o.nome }

func (o *OpenAICompat) CustoSegundoMicro() int64 { return o.custo }

func extensaoDe(tipo string) string {
	switch tipo {
	case "audio/webm":
		return "webm"
	case "audio/ogg":
		return "ogg"
	case "audio/mp4":
		return "m4a"
	case "audio/wav":
		return "wav"
	case "audio/mpeg":
		return "mp3"
	}
	return "bin"
}

func (o *OpenAICompat) Transcrever(ctx context.Context, audio []byte, tipo string) (string, error) {
	var corpo bytes.Buffer
	mw := multipart.NewWriter(&corpo)
	_ = mw.WriteField("model", o.modelo)
	_ = mw.WriteField("language", "pt")
	_ = mw.WriteField("response_format", "json")
	_ = mw.WriteField("temperature", "0")
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="audio.%s"`, extensaoDe(tipo)))
	h.Set("Content-Type", tipo)
	fw, err := mw.CreatePart(h)
	if err != nil {
		return "", errors.New("transcrição: montagem do pedido")
	}
	if _, err := fw.Write(audio); err != nil {
		return "", errors.New("transcrição: montagem do pedido")
	}
	if err := mw.Close(); err != nil {
		return "", errors.New("transcrição: montagem do pedido")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.base+"/audio/transcriptions", &corpo)
	if err != nil {
		return "", errors.New("transcrição: montagem do pedido")
	}
	req.Header.Set("Authorization", "Bearer "+o.chave)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := o.HTTP.Do(req)
	if err != nil { // o erro do net/http carrega a URL: não o propagamos
		return "", errors.New("transcrição: o serviço não respondeu")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return "", fmt.Errorf("transcrição: o serviço recusou (HTTP %d)", resp.StatusCode)
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := rede.LerJSON(resp.Body, 1<<20, &out); err != nil {
		return "", errors.New("transcrição: resposta ilegível")
	}
	return strings.TrimSpace(out.Text), nil
}
