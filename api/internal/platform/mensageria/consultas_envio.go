package mensageria

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Consultas para quem monta um aviso à equipe (AG-13): embrulhos finos sobre as regras que a fila já aplica, sem repeti-las fora daqui.

// Impedimentos de SituacaoTextoLivre.
const (
	ImpedeSemCanal       = "sem_canal"
	ImpedeForaDaJanela24 = "fora_da_janela"
)

// SituacaoTextoLivre diz se um texto livre pode sair agora para o contato: vazio quando pode; senão, o motivo (canal desligado, ou
// WhatsApp oficial com a janela de 24 h fechada).
func (s *Service) SituacaoTextoLivre(ctx context.Context, tipo, contato string) (string, error) {
	var motivo string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		c, err := canalDoTipo(ctx, tx, tipo)
		if err != nil {
			return err
		}
		if c == nil || !c.ativo {
			motivo = ImpedeSemCanal
			return nil
		}
		if c.provedor != ProvedorMetaCloud || contato == "" {
			return nil
		}
		normal, err := NormalizarContato(tipo, contato)
		if err != nil {
			return err
		}
		aberta, err := janelaAberta(ctx, tx, c.id, normal)
		if err == nil && !aberta {
			motivo = ImpedeForaDaJanela24
		}
		return err
	})
	return motivo, err
}

// ContatoRevogado diz se o registro de consentimento mais novo do contato é uma saída (SAIR, PARAR ou revogação registrada).
func ContatoRevogado(ctx context.Context, tx pgx.Tx, canal, contato string) (bool, error) {
	normal, err := NormalizarContato(canal, contato)
	if err != nil {
		return false, err
	}
	return consentimentoRevogado(ctx, tx, canal, normal)
}

// TentativaUnica limita a mensagem ainda pendente a uma tentativa: aviso com hora marcada não serve depois, então uma falha não volta à fila.
func (s *Service) TentativaUnica(ctx context.Context, id uuid.UUID) error {
	return s.db.Tx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE msg_outbox SET max_tentativas = 1 WHERE id = $1`, id)
		return err
	})
}
