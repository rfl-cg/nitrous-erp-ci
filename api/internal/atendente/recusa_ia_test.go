package atendente

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"nitrous/api/internal/iagasto"
	"nitrous/api/internal/platform/apperr"
)

// CD-41: a resposta no WhatsApp e no Telegram diz a causa certa quando quem recusa é um controle do console.
func TestRespostaDaRecusaDeIANaoCulpaAEmpresa(t *testing.T) {
	s := &Service{}
	for _, caso := range []struct{ codigo, msg, tipo string }{
		{iagasto.CodigoDesligada, iagasto.MsgFuncaoDesligada, "recusa"},
		{iagasto.CodigoTetoPlataforma, "O limite de uso de IA do sistema foi atingido neste mês.", "teto"},
	} {
		r := s.erroDoAssistente(context.Background(), apperr.ConflictCode(caso.codigo, caso.msg), uuid.Nil)
		if r.tipo != caso.tipo || r.resposta != caso.msg || strings.Contains(r.resposta, "configurações da empresa") {
			t.Fatalf("%s: %+v", caso.codigo, r)
		}
	}
}
