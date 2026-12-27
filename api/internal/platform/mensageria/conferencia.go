package mensageria

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// ConferenciaNoEnvio decide, na hora de enviar e na empresa da mensagem, se o que esperou na fila ainda vale: motivo não vazio
// bloqueia o envio e fica registrado na mensagem.
type ConferenciaNoEnvio func(ctx context.Context, tx pgx.Tx, chave, destino string) (motivo string, err error)

// ConferirNoEnvio registra a conferência das mensagens de uma origem: quem enfileirou sabe o que pode ter mudado desde então.
// Registre na subida.
func (s *Service) ConferirNoEnvio(origem string, c ConferenciaNoEnvio) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conferencias == nil {
		s.conferencias = map[string]ConferenciaNoEnvio{}
	}
	s.conferencias[origem] = c
}

func (s *Service) conferirNaHora(ctx context.Context, tx pgx.Tx, origem, chave, destino string) (string, error) {
	s.mu.RLock()
	c := s.conferencias[origem]
	s.mu.RUnlock()
	if c == nil {
		return "", nil
	}
	return c(ctx, tx, chave, destino)
}

// EsperarFimDoSilencio: o aviso com hora marcada desta origem, em vez de encerrado no horário de silêncio, espera o fim dele (se couber
// no prazo do aviso). Só faz sentido com uma conferência registrada, porque o assunto pode ter se resolvido durante a espera (APROV-01).
func (s *Service) EsperarFimDoSilencio(origem string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.esperamSilencio == nil {
		s.esperamSilencio = map[string]bool{}
	}
	s.esperamSilencio[origem] = true
}

func (s *Service) esperaFimDoSilencio(origem string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.esperamSilencio[origem]
}
