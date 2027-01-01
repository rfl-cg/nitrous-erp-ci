package atendente

import (
	"context"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// DecidirProposta confirma ou cancela UMA proposta do Assistente pelo id (botão do canal), só se ela estiver entre as propostas ainda
// válidas que ESTE canal mostrou a esta pessoa. O ctx leva o acesso da pessoa; o service do Assistente confere de novo a permissão da
// ação e os dados (a proposta pode ter ficado velha).
func (s *Service) DecidirProposta(ctx context.Context, canal string, uid, id uuid.UUID, confirmar bool) string {
	pend, err := s.pendentes(ctx, canal, uid, uuid.Nil)
	if err != nil {
		return msgIndisponivel
	}
	for i, a := range pend {
		if a.ID != id {
			continue
		}
		if confirmar {
			return s.confirmar(ctx, pend, strconv.Itoa(i+1)).resposta
		}
		return s.cancelar(ctx, pend[i:i+1]).resposta
	}
	return msgNadaConfirmar
}

// TextoSimples converte o texto do Assistente para um canal sem *negrito* (Telegram sem parse_mode) e o divide em mensagens de até
// 1500 caracteres. Só ficam links do app.
func TextoSimples(texto, urlApp string) []string {
	t := paraWhatsApp(texto, urlApp)
	t = strings.ReplaceAll(reNegritoSimples.ReplaceAllString(t, "$1"), "\u00a0", " ")
	return dividir(t)
}
