package whatsapp

import "nitrous/api/internal/platform/segredo"

// CabecalhoAssinatura leva, em cada chamada do webhook das instâncias das empresas, o HMAC-SHA256 (hex) do nome da instância com o
// segredo compartilhado. Quem só conhece o Bearer não consegue falar em nome de uma instância (empresa) que não é a dele.
const CabecalhoAssinatura = "X-Nitrous-Assinatura"

// AssinaturaInstancia calcula o valor de CabecalhoAssinatura para a instância.
func AssinaturaInstancia(segredoWebhook, instancia string) string {
	return segredo.HMACHex([]byte(segredoWebhook), []byte(instancia))
}

// AssinaturaConfere diz, em tempo constante, se o cabeçalho recebido é a assinatura da instância.
func AssinaturaConfere(segredoWebhook, instancia, recebida string) bool {
	return segredo.HMACHexIgual([]byte(segredoWebhook), recebida, []byte(instancia))
}
