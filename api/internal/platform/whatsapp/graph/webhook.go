package graph

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"nitrous/api/internal/platform/segredo"
)

// CabecalhoAssinatura é o cabeçalho com que a Meta assina o corpo do webhook: «sha256=<hex>», HMAC-SHA256 do corpo BRUTO com o
// segredo do aplicativo (app secret).
const CabecalhoAssinatura = "X-Hub-Signature-256"

// AssinaturaConfere diz, em tempo constante, se o cabeçalho é a assinatura do corpo com o segredo do aplicativo. Cabeçalho sem o
// prefixo «sha256=», vazio ou com hexadecimal inválido não confere; segredo vazio também não (nunca aceita sem segredo).
func AssinaturaConfere(appSecret string, corpo []byte, cabecalho string) bool {
	cabecalho = strings.TrimSpace(cabecalho)
	hex, ok := strings.CutPrefix(cabecalho, "sha256=")
	if !ok || appSecret == "" || hex == "" {
		return false
	}
	return segredo.HMACHexIgual([]byte(appSecret), hex, corpo)
}

// Assinar calcula o cabeçalho de um corpo (o falso e os testes assinam como a Meta).
func Assinar(appSecret string, corpo []byte) string {
	return "sha256=" + segredo.HMACHex([]byte(appSecret), corpo)
}

// MensagemDaMeta é uma mensagem recebida do cliente.
type MensagemDaMeta struct {
	De       string // wa_id: número só com dígitos
	ID       string // wamid
	Nome     string
	Tipo     string // texto ou outro
	Texto    string
	Instante time.Time
	// Arquivo que veio junto (imagem, áudio ou documento; vídeo e figurinha ficam de fora). Categoria vazia: nada a guardar.
	Categoria   string // imagem, audio ou documento
	MidiaID     string // id da mídia na Meta, para o BaixarMidia
	NomeArquivo string // dado de quem mandou: nunca vira caminho
}

type midiaDaMeta struct {
	ID       string `json:"id"`
	Filename string `json:"filename"`
}

// Recibo é o retorno da Meta sobre uma mensagem que enviamos.
type Recibo struct {
	ID        string
	Situacao  string // sent, delivered, read, failed
	Categoria string // service, utility, marketing, authentication (pricing.category; vazio quando não veio)
	Codigo    int    // error.code, quando falhou
}

// EventoDaMeta é o que um webhook traz sobre UM número da empresa (phone_number_id).
type EventoDaMeta struct {
	PhoneNumberID string
	Mensagens     []MensagemDaMeta
	Recibos       []Recibo
}

type cargaWebhook struct {
	Object string `json:"object"`
	Entry  []struct {
		Changes []struct {
			Field string `json:"field"`
			Value struct {
				Metadata struct {
					PhoneNumberID string `json:"phone_number_id"`
				} `json:"metadata"`
				Contacts []struct {
					WaID    string `json:"wa_id"`
					Profile struct {
						Name string `json:"name"`
					} `json:"profile"`
				} `json:"contacts"`
				Messages []struct {
					From      string       `json:"from"`
					ID        string       `json:"id"`
					Timestamp string       `json:"timestamp"`
					Type      string       `json:"type"`
					Image     *midiaDaMeta `json:"image"`
					Audio     *midiaDaMeta `json:"audio"`
					Document  *midiaDaMeta `json:"document"`
					Text      *struct {
						Body string `json:"body"`
					} `json:"text"`
					Button *struct {
						Text string `json:"text"`
					} `json:"button"`
					Interactive *struct {
						ButtonReply *struct {
							Title string `json:"title"`
						} `json:"button_reply"`
						ListReply *struct {
							Title string `json:"title"`
						} `json:"list_reply"`
					} `json:"interactive"`
				} `json:"messages"`
				Statuses []struct {
					ID      string `json:"id"`
					Status  string `json:"status"`
					Pricing *struct {
						Category string `json:"category"`
					} `json:"pricing"`
					Errors []struct {
						Code int `json:"code"`
					} `json:"errors"`
				} `json:"statuses"`
			} `json:"value"`
		} `json:"changes"`
	} `json:"entry"`
}

// rotulosTipo é o texto que a caixa de conversas mostra numa mídia (como a Evolution); o arquivo, quando se guarda, vem pelo MidiaID.
var rotulosTipo = map[string]string{"image": "[imagem]", "audio": "[áudio]", "video": "[vídeo]", "document": "[documento]", "sticker": "[figurinha]",
	"location": "[localização]", "contacts": "[contato]", "reaction": "", "unsupported": "[mensagem sem texto]"}

// LerEventos separa o corpo do webhook por número da empresa. Corpo que não é de WhatsApp Business, ou sem mensagem nem recibo,
// devolve lista vazia. Mensagem sem id ou sem remetente é descartada.
func LerEventos(corpo []byte) []EventoDaMeta {
	var c cargaWebhook
	if json.Unmarshal(corpo, &c) != nil || c.Object != "whatsapp_business_account" {
		return nil
	}
	porNumero := map[string]*EventoDaMeta{}
	var ordem []string
	pegar := func(id string) *EventoDaMeta {
		if e, ok := porNumero[id]; ok {
			return e
		}
		e := &EventoDaMeta{PhoneNumberID: id}
		porNumero[id] = e
		ordem = append(ordem, id)
		return e
	}
	for _, en := range c.Entry {
		for _, ch := range en.Changes {
			if ch.Field != "messages" || ch.Value.Metadata.PhoneNumberID == "" {
				continue
			}
			ev := pegar(ch.Value.Metadata.PhoneNumberID)
			nomes := map[string]string{}
			for _, ct := range ch.Value.Contacts {
				nomes[ct.WaID] = ct.Profile.Name
			}
			for _, m := range ch.Value.Messages {
				if m.ID == "" || m.From == "" || len(m.ID) > 200 {
					continue
				}
				texto, tipo := "", "texto"
				switch {
				case m.Text != nil:
					texto = m.Text.Body
				case m.Button != nil:
					texto = m.Button.Text
				case m.Interactive != nil && m.Interactive.ButtonReply != nil:
					texto = m.Interactive.ButtonReply.Title
				case m.Interactive != nil && m.Interactive.ListReply != nil:
					texto = m.Interactive.ListReply.Title
				}
				if strings.TrimSpace(texto) == "" {
					tipo = "outro"
					r, ok := rotulosTipo[m.Type]
					if !ok {
						r = "[mensagem sem texto]"
					}
					if r == "" { // reação: não é mensagem
						continue
					}
					texto = r
				}
				var inst time.Time
				if s, err := strconv.ParseInt(m.Timestamp, 10, 64); err == nil && s > 0 {
					inst = time.Unix(s, 0)
				}
				msg := MensagemDaMeta{De: m.From, ID: m.ID, Nome: nomes[m.From], Tipo: tipo, Texto: texto, Instante: inst}
				for _, a := range []struct {
					categoria string
					m         *midiaDaMeta
				}{{"imagem", m.Image}, {"audio", m.Audio}, {"documento", m.Document}} {
					if a.m != nil && a.m.ID != "" && len(a.m.ID) <= 200 {
						msg.Categoria, msg.MidiaID, msg.NomeArquivo = a.categoria, a.m.ID, a.m.Filename
						break
					}
				}
				ev.Mensagens = append(ev.Mensagens, msg)
			}
			for _, s := range ch.Value.Statuses {
				if s.ID == "" || len(s.ID) > 200 {
					continue
				}
				r := Recibo{ID: s.ID, Situacao: strings.ToLower(s.Status)}
				if s.Pricing != nil {
					r.Categoria = strings.ToLower(s.Pricing.Category)
				}
				if len(s.Errors) > 0 {
					r.Codigo = s.Errors[0].Code
				}
				ev.Recibos = append(ev.Recibos, r)
			}
		}
	}
	out := make([]EventoDaMeta, 0, len(ordem))
	for _, id := range ordem {
		if e := porNumero[id]; len(e.Mensagens) > 0 || len(e.Recibos) > 0 {
			out = append(out, *e)
		}
	}
	return out
}

// CategoriaValida diz se é uma das categorias de cobrança que o Nitrous registra.
func CategoriaValida(c string) bool {
	switch c {
	case CategoriaServico, CategoriaUtilidade, CategoriaMarketing, CategoriaAutenticacao:
		return true
	}
	return false
}
