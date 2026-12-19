package agendados

import (
	"context"

	"github.com/google/uuid"

	"nitrous/api/internal/relatorios"
)

// Destino é um lugar a mais, além do e-mail, para onde a tabela gerada de um agendamento vai (CON-08: a planilha Google). Cada módulo
// que oferece um destino o registra com ComDestino; o motor de agendamento não conhece nenhum deles.
type Destino interface {
	// Entregar leva a tabela ao destino do agendamento. ativo = false: este agendamento não usa o destino (nada a fazer e nada a avisar).
	// aviso vazio: entregue; senão o motivo da falha, que entra no histórico da execução junto dos avisos do e-mail.
	Entregar(ctx context.Context, agendamento uuid.UUID, nome string, t relatorios.Tabela) (ativo bool, aviso string)
}

// ComDestino acrescenta um destino extra para os relatórios agendados.
func (s *Service) ComDestino(d Destino) { s.extras = append(s.extras, d) }

// entregarDestinos leva a tabela do dono a cada destino extra do agendamento. entregue: ao menos um destino recebeu.
func (s *Service) entregarDestinos(ctx context.Context, ag linhaAg, t relatorios.Tabela) (entregue bool, avisos []string) {
	for _, d := range s.extras {
		ativo, aviso := d.Entregar(ctx, ag.ID, ag.Nome, t)
		switch {
		case !ativo:
		case aviso == "":
			entregue = true
		default:
			avisos = append(avisos, aviso)
		}
	}
	return entregue, avisos
}
