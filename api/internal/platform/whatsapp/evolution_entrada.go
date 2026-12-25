package whatsapp

// Leitura do que a Evolution manda ao webhook (mensagem recebida e recibo). É a única leitura do formato: o Assistente da plataforma
// (atendente) e os canais das empresas (platform/mensageria) usam estas funções; cada um decide o que fazer com o resultado.

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// Evento é o envelope do webhook. Nome vem normalizado ("messages.upsert", "messages.update"…), qualquer que seja a grafia.
type Evento struct {
	Nome      string
	Instancia string
	dados     json.RawMessage
}

// LerEvento lê o envelope; ok=false quando o corpo não é um evento da Evolution com o nome da instância.
func LerEvento(corpo []byte) (Evento, bool) {
	var ev struct {
		Evento    string          `json:"event"`
		Instancia string          `json:"instance"`
		Data      json.RawMessage `json:"data"`
	}
	if json.Unmarshal(corpo, &ev) != nil || ev.Instancia == "" {
		return Evento{}, false
	}
	return Evento{Nome: strings.ToLower(strings.ReplaceAll(ev.Evento, "_", ".")), Instancia: ev.Instancia, dados: ev.Data}, true
}

// Conexao lê o evento connection.update (WA-03): o estado da conexão da instância, open, connecting ou close (a Evolution manda em
// data.state; aceitamos também data.connection). ok=false quando o evento é de outro tipo ou o estado não é um dos três.
func (e Evento) Conexao() (estado string, ok bool) {
	if e.Nome != "connection.update" {
		return "", false
	}
	var d struct {
		State      string `json:"state"`
		Connection string `json:"connection"`
	}
	if json.Unmarshal(e.dados, &d) != nil {
		return "", false
	}
	estado = strings.ToLower(d.State)
	if estado == "" {
		estado = strings.ToLower(d.Connection)
	}
	switch estado {
	case "open", "connecting", "close":
		return estado, true
	}
	return "", false
}

// Itens devolve o campo data como lista (a Evolution manda um objeto ou uma lista).
func (e Evento) Itens() []json.RawMessage {
	if len(e.dados) > 0 && e.dados[0] == '[' {
		var l []json.RawMessage
		_ = json.Unmarshal(e.dados, &l) //json:ok corpo de parceiro: lista ilegível não vira mensagem
		return l
	}
	if len(e.dados) > 0 {
		return []json.RawMessage{e.dados}
	}
	return nil
}

// Chave identifica uma mensagem no WhatsApp.
type Chave struct {
	RemoteJid    string `json:"remoteJid"`
	RemoteJidAlt string `json:"remoteJidAlt"`
	FromMe       bool   `json:"fromMe"`
	ID           string `json:"id"`
}

// Numero devolve o E.164 do contato. Só contato individual (@s.whatsapp.net) de celular do Brasil: grupo, status e lista de
// transmissão são recusados. O número real do remetente que vem como @lid está em remoteJidAlt. O WhatsApp antigo omite o
// nono dígito (5571 9999-1234): acrescentamos para casar com o número cadastrado.
func (k Chave) Numero() (string, bool) { return k.numero(Normalizar) }

// Telefone é o Numero que aceita também o fixo (WhatsApp Business): a caixa de conversas da empresa envia a fixo, então precisa ouvir a
// resposta dele, inclusive o «SAIR».
func (k Chave) Telefone() (string, bool) { return k.numero(NormalizarTelefone) }

func (k Chave) numero(normalizar func(string) (string, error)) (string, bool) {
	jid := k.RemoteJid
	if strings.HasSuffix(jid, "@lid") && strings.HasSuffix(k.RemoteJidAlt, "@s.whatsapp.net") {
		jid = k.RemoteJidAlt
	}
	dig, dom, ok := strings.Cut(jid, "@")
	if !ok || dom != "s.whatsapp.net" {
		return "", false
	}
	if i := strings.IndexByte(dig, ':'); i >= 0 { // 5571999991234:12@s.whatsapp.net (aparelho)
		dig = dig[:i]
	}
	if len(dig) == 12 && strings.HasPrefix(dig, "55") && dig[4] >= '6' {
		dig = dig[:4] + "9" + dig[4:]
	}
	n, err := normalizar("+" + dig)
	return n, err == nil
}

// MensagemEvento é um item de messages.upsert.
type MensagemEvento struct {
	Key      Chave  `json:"key"`
	PushName string `json:"pushName"`
	Message  struct {
		Conversation        string `json:"conversation"`
		ExtendedTextMessage struct {
			Text string `json:"text"`
		} `json:"extendedTextMessage"`
		ImageMessage    *json.RawMessage `json:"imageMessage"`
		AudioMessage    *json.RawMessage `json:"audioMessage"`
		VideoMessage    *json.RawMessage `json:"videoMessage"`
		DocumentMessage *json.RawMessage `json:"documentMessage"`
		StickerMessage  *json.RawMessage `json:"stickerMessage"`
		// documento com legenda vem embrulhado numa outra mensagem
		DocumentWithCaptionMessage *struct {
			Message struct {
				DocumentMessage *json.RawMessage `json:"documentMessage"`
			} `json:"message"`
		} `json:"documentWithCaptionMessage"`
	} `json:"message"`
	MessageType      string          `json:"messageType"`
	MessageTimestamp json.RawMessage `json:"messageTimestamp"` // segundos Unix; a Evolution manda número, texto ou {low, high}
}

// Texto é o texto da mensagem (vazio quando não é texto).
func (m MensagemEvento) Texto() string {
	t := m.Message.Conversation
	if t == "" {
		t = m.Message.ExtendedTextMessage.Text
	}
	return strings.TrimSpace(t)
}

// AudioSegundos é a duração, em segundos, que o WhatsApp informa para a nota de voz (0 quando não é áudio ou não vem).
func (m MensagemEvento) AudioSegundos() int {
	if m.Message.AudioMessage == nil {
		return 0
	}
	var a struct {
		Seconds int `json:"seconds"`
	}
	_ = json.Unmarshal(*m.Message.AudioMessage, &a) //json:ok corpo de parceiro: sem duração, o atendente assume 1 s
	return a.Seconds
}

// Documento é o documento da mensagem, venha ele sozinho ou embrulhado com legenda (nil quando não é documento).
func (m MensagemEvento) Documento() *json.RawMessage {
	if m.Message.DocumentMessage == nil && m.Message.DocumentWithCaptionMessage != nil {
		return m.Message.DocumentWithCaptionMessage.Message.DocumentMessage
	}
	return m.Message.DocumentMessage
}

// Arquivo diz o que a mensagem traz de arquivo que se guarda: "imagem", "audio" ou "documento" (vazio: nada, vídeo e figurinha ficam
// de fora) e o nome que veio no documento (dado de quem mandou: nunca vira caminho).
func (m MensagemEvento) Arquivo() (categoria, nome string) {
	switch {
	case m.Message.ImageMessage != nil:
		return "imagem", ""
	case m.Message.AudioMessage != nil:
		return "audio", ""
	case m.Documento() != nil:
		var d struct {
			FileName string `json:"fileName"`
			Title    string `json:"title"`
		}
		_ = json.Unmarshal(*m.Documento(), &d) //json:ok corpo de parceiro: sem nome, o arquivo ganha o nome comum
		if d.FileName == "" {
			d.FileName = d.Title
		}
		return "documento", d.FileName
	}
	return "", ""
}

// Instante lê messageTimestamp; ok=false quando não vem ou não dá para entender (a mensagem então não é descartada por idade).
func (m MensagemEvento) Instante() (time.Time, bool) {
	var n int64
	if json.Unmarshal(m.MessageTimestamp, &n) != nil {
		var str string
		var obj struct {
			Low int64 `json:"low"`
		}
		switch {
		case json.Unmarshal(m.MessageTimestamp, &str) == nil:
			v, err := strconv.ParseInt(str, 10, 64)
			if err != nil {
				return time.Time{}, false
			}
			n = v
		case json.Unmarshal(m.MessageTimestamp, &obj) == nil && obj.Low > 0:
			n = obj.Low
		default:
			return time.Time{}, false
		}
	}
	if n <= 0 {
		return time.Time{}, false
	}
	return time.Unix(n, 0), true
}

// Mensagens devolve as mensagens recebidas de um messages.upsert, já sem as nossas (fromMe), as sem id e as de id absurdo.
// Outros eventos devolvem nada.
func (e Evento) Mensagens() []MensagemEvento {
	if e.Nome != "messages.upsert" {
		return nil
	}
	var out []MensagemEvento
	for _, raw := range e.Itens() {
		var m MensagemEvento
		if json.Unmarshal(raw, &m) != nil || m.Key.FromMe || m.Key.ID == "" || len(m.Key.ID) > 200 {
			continue
		}
		out = append(out, m)
	}
	return out
}
