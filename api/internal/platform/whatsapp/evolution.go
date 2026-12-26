package whatsapp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"nitrous/api/internal/platform/rede"
)

// Cliente da Evolution API v2 (https://github.com/EvolutionAPI/evolution-api, Apache-2.0; nenhum código dela é copiado aqui,
// só o contrato HTTP). Documentação consultada em 30/11/2026:
//   - conectar e QR code: GET /instance/connect/{instancia}, https://docs.evolutionfoundation.com.br/en/evolution-api/connect-instance
//   - enviar texto: POST /message/sendText/{instancia}, https://docs.evolutionfoundation.com.br/evolution-api/send-text-message
//   - criar instância (POST /instance/create), estado (GET /instance/connectionState/{instancia}) e sair
//     (DELETE /instance/logout/{instancia}): https://doc.evolution-api.com/v2/
//
// Autenticação: cabeçalho `apikey` com a chave global (AUTHENTICATION_API_KEY da Evolution). A Evolution só escuta na rede
// interna; a chave, a URL e o número nunca vão para o log nem para os erros.
// Aviso: o WhatsApp não autoriza clientes não oficiais; o número pode ser banido (risco aceito pelo Rafael, 30/11/2026), e é por isso
// que o e-mail é sempre o caminho de reserva.
type Evolution struct {
	URL       string // ex.: http://nitrous-evolution:8080
	Chave     string
	Instancia string
	HTTP      *http.Client // opcional; o padrão tem prazo de 15 s

	// WA-02: para onde a Evolution entrega as mensagens recebidas e o segredo que ela envia em cada chamada (cabeçalho Authorization: Bearer).
	// Vazios = não configura o webhook.
	WebhookURL, WebhookSegredo string
	// CH: eventos que o webhook recebe (padrão: só MESSAGES_UPSERT, do atendente da plataforma). Os canais por empresa pedem também
	// MESSAGES_UPDATE (entregue e lida).
	WebhookEventos []string
	// CH: cabeçalhos a mais no webhook (ex.: a assinatura da instância, HMAC do segredo com o nome dela).
	WebhookCabecalhos map[string]string
}

func (e *Evolution) Nome() string { return "evolution" }

func (e *Evolution) cliente() *http.Client {
	if e.HTTP != nil {
		return e.HTTP
	}
	return clienteEvolution(15 * time.Second)
}

// Sem redirecionamento: o cabeçalho apikey (próprio, não tirado pelo net/http na troca de domínio) não vai para outro endereço (SEG-31).
func clienteEvolution(prazo time.Duration) *http.Client {
	return &http.Client{Timeout: prazo, CheckRedirect: rede.SemRedirecionar}
}

// prazoMidia é o tempo da resposta com o arquivo: 16 MB viram mais de 21 MB em base64, que não cabem no prazo das outras chamadas.
const prazoMidia = 90 * time.Second

func (e *Evolution) chamar(ctx context.Context, op, metodo, caminho string, corpo, saida any) (int, error) {
	return e.chamarLimite(ctx, op, metodo, caminho, corpo, saida, 1<<20)
}

// chamarLimite é chamar com o teto da resposta escolhido por quem chama (a mídia em base64 passa de 1 MiB).
func (e *Evolution) chamarLimite(ctx context.Context, op, metodo, caminho string, corpo, saida any, limite int64) (int, error) {
	var rd io.Reader
	if corpo != nil {
		b, err := json.Marshal(corpo)
		if err != nil {
			return 0, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, metodo, strings.TrimRight(e.URL, "/")+caminho, rd)
	if err != nil {
		return 0, &Erro{Op: op}
	}
	req.Header.Set("apikey", e.Chave)
	if corpo != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := e.cliente().Do(req)
	if err != nil { // o erro do net/http carrega a URL: não o propagamos
		return 0, &Erro{Op: op}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return resp.StatusCode, &Erro{Status: resp.StatusCode, Op: op}
	}
	if saida != nil {
		// Corpo vazio (ou só espaços) vale como sucesso, como fazia o json.Decoder com io.EOF.
		b, err := rede.LerCorpo(resp.Body, limite)
		if errors.Is(err, rede.ErrCorpoGrande) {
			return resp.StatusCode, &Erro{Status: resp.StatusCode, Op: op + " (resposta grande demais)", Causa: err}
		}
		if err != nil {
			return resp.StatusCode, &Erro{Status: resp.StatusCode, Op: op + " (resposta ilegível)"}
		}
		if len(bytes.TrimSpace(b)) > 0 {
			if err := json.Unmarshal(b, saida); err != nil {
				return resp.StatusCode, &Erro{Status: resp.StatusCode, Op: op + " (resposta ilegível)"}
			}
		}
	}
	return resp.StatusCode, nil
}

func (e *Evolution) inst() string { return url.PathEscape(e.Instancia) }

// Enviar manda um texto. O número vai só com dígitos (E.164 sem o +), como a Evolution espera.
func (e *Evolution) Enviar(ctx context.Context, m Mensagem) (string, error) {
	var out struct {
		Key struct {
			ID string `json:"id"`
		} `json:"key"`
	}
	_, err := e.chamar(ctx, "o envio", http.MethodPost, "/message/sendText/"+e.inst(),
		map[string]any{"number": strings.TrimPrefix(m.Para, "+"), "text": m.Texto}, &out)
	return out.Key.ID, err
}

// EnviarDocumento (CH) manda um arquivo (PDF) com legenda por POST /message/sendMedia/{instancia}: mediatype=document, media em base64
// (sem prefixo data:), mimetype, fileName e caption. O envio por conteúdo evita expor uma URL do nosso armazenamento à Evolution.
// Formato conforme https://doc.evolution-api.com/v2/ (send-media); conferir na primeira conexão real.
func (e *Evolution) EnviarDocumento(ctx context.Context, para, nome, mime, legenda string, dados []byte) (string, error) {
	var out struct {
		Key struct {
			ID string `json:"id"`
		} `json:"key"`
	}
	_, err := e.chamar(ctx, "o envio do documento", http.MethodPost, "/message/sendMedia/"+e.inst(),
		map[string]any{"number": strings.TrimPrefix(para, "+"), "mediatype": "document", "mimetype": mime, "fileName": nome, "caption": legenda,
			"media": base64.StdEncoding.EncodeToString(dados)}, &out)
	return out.Key.ID, err
}

// Estado lê o estado da conexão: open = conectado, connecting = esperando o QR, close = desconectado.
func (e *Evolution) Estado(ctx context.Context) (Estado, error) {
	var out struct {
		Instance struct {
			State string `json:"state"`
		} `json:"instance"`
	}
	st, err := e.chamar(ctx, "a consulta do estado", http.MethodGet, "/instance/connectionState/"+e.inst(), nil, &out)
	if st == http.StatusNotFound {
		return Estado{Situacao: "ausente"}, nil
	}
	if err != nil {
		return Estado{}, err
	}
	switch out.Instance.State {
	case "open":
		return Estado{Conectado: true, Situacao: "conectado"}, nil
	case "connecting":
		return Estado{Situacao: "conectando"}, nil
	}
	return Estado{Situacao: "desconectado"}, nil
}

type respQR struct {
	Base64      string `json:"base64"`
	Code        string `json:"code"`
	PairingCode string `json:"pairingCode"`
	QRCode      struct {
		Base64      string `json:"base64"`
		Code        string `json:"code"`
		PairingCode string `json:"pairingCode"`
	} `json:"qrcode"`
}

func (r respQR) qr() QR {
	img := r.Base64
	if img == "" {
		img = r.QRCode.Base64
	}
	cod := r.PairingCode
	if cod == "" {
		cod = r.QRCode.PairingCode
	}
	// só aceitamos imagem PNG em data URL: o que a tela mostra num <img> nunca é outro tipo de conteúdo
	if !strings.HasPrefix(img, "data:image/png;base64,") {
		img = ""
	}
	return QR{Imagem: img, Codigo: cod}
}

// Conectar garante a instância (cria se não existir), o webhook das mensagens recebidas (WA-02) e devolve o QR code para parear o número.
func (e *Evolution) Conectar(ctx context.Context) (QR, error) {
	q, err := e.conectar(ctx)
	if err == nil {
		e.garantirWebhook(ctx)
	}
	return q, err
}

func (e *Evolution) conectar(ctx context.Context) (QR, error) {
	est, err := e.Estado(ctx)
	if err != nil {
		return QR{}, err
	}
	if est.Conectado {
		return QR{}, nil
	}
	if est.Situacao == "ausente" {
		var out respQR
		if _, err := e.chamar(ctx, "a criação da instância", http.MethodPost, "/instance/create",
			map[string]any{"instanceName": e.Instancia, "integration": "WHATSAPP-BAILEYS", "qrcode": true}, &out); err != nil {
			return QR{}, err
		}
		if q := out.qr(); q.Imagem != "" {
			return q, nil
		}
	}
	var out respQR
	if _, err := e.chamar(ctx, "a leitura do QR code", http.MethodGet, "/instance/connect/"+e.inst(), nil, &out); err != nil {
		return QR{}, err
	}
	return out.qr(), nil
}

// Desconectar sai do WhatsApp (a instância fica, pronta para um novo QR).
func (e *Evolution) Desconectar(ctx context.Context) error {
	_, err := e.chamar(ctx, "a desconexão", http.MethodDelete, "/instance/logout/"+e.inst(), nil, nil)
	return err
}

// Remover apaga a instância na Evolution (DELETE /instance/delete/{instancia}); instância que já não existe (404) conta como apagada.
func (e *Evolution) Remover(ctx context.Context) error {
	st, err := e.chamar(ctx, "a remoção da instância", http.MethodDelete, "/instance/delete/"+e.inst(), nil, nil)
	if st == http.StatusNotFound {
		return nil
	}
	return err
}

// BaixarAudio baixa o áudio de uma mensagem recebida (a nota de voz do atendente, CO-04).
func (e *Evolution) BaixarAudio(ctx context.Context, mensagemID string, max int) ([]byte, error) {
	return e.BaixarMidia(ctx, mensagemID, max)
}

// BaixarMidia pede à Evolution a mídia da mensagem recebida (POST /chat/getBase64FromMediaMessage/{instancia}) e devolve os bytes.
// Documentação consultada em 02/12/2026: https://doc.evolution-api.com/v2/ (endpoint Get Base64 From Media Message). Pendência de
// conferência na primeira conexão real: o campo da resposta é `base64`. Passou de max: ErrMidiaGrande.
func (e *Evolution) BaixarMidia(ctx context.Context, mensagemID string, max int) ([]byte, error) {
	var out struct {
		Base64 string `json:"base64"`
	}
	// o arquivo vem em base64 dentro do JSON: o teto da resposta acompanha o dele (4/3 + folga do envelope)
	lento := *e
	if lento.HTTP == nil {
		lento.HTTP = clienteEvolution(prazoMidia)
	}
	_, err := lento.chamarLimite(ctx, "o download do arquivo", http.MethodPost, "/chat/getBase64FromMediaMessage/"+e.inst(),
		map[string]any{"message": map[string]any{"key": map[string]any{"id": mensagemID}}, "convertToMp4": false}, &out, int64(max)*4/3+(64<<10))
	if errors.Is(err, rede.ErrCorpoGrande) {
		return nil, ErrMidiaGrande
	}
	if err != nil {
		return nil, err
	}
	b64 := out.Base64
	if i := strings.Index(b64, ","); i >= 0 && strings.HasPrefix(b64, "data:") {
		b64 = b64[i+1:]
	}
	if len(b64) > max*4/3+8 {
		return nil, ErrMidiaGrande
	}
	b, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(b) == 0 {
		return nil, &Erro{Op: "o download do arquivo (conteúdo inválido)"}
	}
	if len(b) > max {
		return nil, ErrMidiaGrande
	}
	return b, nil
}
