package telegram

import (
	"crypto/sha256"
	"encoding/base64"
	"regexp"
	"strconv"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/segredo"
	tokens "nitrous/api/internal/platform/token"
)

var reToken = regexp.MustCompile(`\d{6,}:[A-Za-z0-9_\-]{20,}|[A-Za-z0-9_\-]{40,}`)

// Tipos de botão (primeiro caractere dos dados assinados).
const (
	BotaoAlcada   = 'a' // aprovação de compra ou pagamento acima da alçada
	BotaoMCP      = 'm' // pedido de um agente de IA (MCP)
	BotaoProposta = 'p' // proposta do Assistente
	BotaoConsent  = 'c' // consentimento do cliente (id do código do convite)
)

// Operações do botão.
const (
	OpAprovar  = 'y'
	OpRejeitar = 'n'
)

// Assinador assina os dados dos botões (callback_data, até 64 bytes). O Telegram devolve exatamente o que mandamos, mas qualquer
// pessoa que veja o bot pode forjar uma chamada com dados inventados; por isso cada botão leva um HMAC amarrado ao chat de destino
// (um botão repassado a outro chat não funciona) e, no clique, as permissões da pessoa são conferidas de novo.
type Assinador struct{ chave []byte }

// NovoAssinador deriva a chave do segredo da aplicação.
func NovoAssinador(segredo string) Assinador {
	h := sha256.Sum256([]byte("nitrous-telegram-callback-v1|" + segredo))
	return Assinador{chave: h[:]}
}

func (a Assinador) mac(tipo, op byte, id uuid.UUID, chat int64) []byte {
	return segredo.HMAC(a.chave, []byte{tipo, op}, id[:], []byte(strconv.FormatInt(chat, 10)))[:12]
}

// Dados monta os dados do botão: «t1.» + tipo + operação + id + HMAC (43 caracteres).
func (a Assinador) Dados(tipo, op byte, id uuid.UUID, chat int64) string {
	return "t1." + string([]byte{tipo, op}) + base64.RawURLEncoding.EncodeToString(id[:]) + base64.RawURLEncoding.EncodeToString(a.mac(tipo, op, id, chat))
}

// Conferir valida os dados recebidos de um chat. ok=false: adulterado, de outro chat ou malformado.
func (a Assinador) Conferir(dados string, chat int64) (tipo, op byte, id uuid.UUID, ok bool) {
	if len(dados) != 3+2+22+16 || dados[:3] != "t1." {
		return
	}
	tipo, op = dados[3], dados[4]
	raw, err := base64.RawURLEncoding.DecodeString(dados[5:27])
	if err != nil || len(raw) != 16 {
		return
	}
	copy(id[:], raw)
	mac, err := base64.RawURLEncoding.DecodeString(dados[27:])
	if err != nil || !tokens.Igual(string(mac), string(a.mac(tipo, op, id, chat))) {
		return 0, 0, uuid.Nil, false
	}
	return tipo, op, id, true
}
