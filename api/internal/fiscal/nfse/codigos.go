package nfse

import "nitrous/api/internal/fiscal"

// Códigos estruturados de erro que decidem o destino de uma nota no ERP. Texto de erro (rede, TLS, HTTP) nunca decide nada:
// só um código que a Sefin (ou o simulado) devolveu no corpo da resposta. Códigos desconhecidos deixam a nota como está,
// que é o lado seguro: o usuário consulta e a Sefin diz o que aconteceu. Confirmar os códigos reais na homologação (PENDENCIAS.md).
var (
	codigosDPSDuplicada     = map[string]bool{"SIM_DUPLICADA": true}
	codigosDPSNaoEncontrada = map[string]bool{"SIM_DPS_NAO_ENCONTRADA": true}
)

func tem(r fiscal.RetornoNFSe, codigos map[string]bool) bool {
	for _, e := range r.Erros {
		if codigos[e.Codigo] {
			return true
		}
	}
	return false
}

// DPSDuplicada diz se a Sefin rejeitou o envio porque já recebeu esta DPS: a nota pode ter sido autorizada, então não é rejeição.
func DPSDuplicada(r fiscal.RetornoNFSe) bool { return tem(r, codigosDPSDuplicada) }

// DPSNaoEncontrada diz se a Sefin respondeu, com código próprio, que não tem esta DPS: só então ela pode ser tratada como não recebida.
func DPSNaoEncontrada(r fiscal.RetornoNFSe) bool { return tem(r, codigosDPSNaoEncontrada) }
