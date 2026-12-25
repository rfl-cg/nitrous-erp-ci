package mensageria

import (
	"context"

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

// SituacaoNoHistorico e MotivoNoHistorico leem um histórico de envios de documento (alias e, colunas status, erro e outbox_id): a
// mensagem que a fila segurou só na hora de enviar (saída do contato, janela do WhatsApp oficial, canal desligado) passa a «retido»,
// e a que falhou de vez (MP-04d) a «falhou»; nenhuma das duas continua como «enviado». Lido da própria fila, então um reenvio que
// saia volta a «enviado» sozinho.
const (
	paradaNaFila = `e.status = 'enviado' AND EXISTS (SELECT 1 FROM msg_outbox f WHERE f.id = e.outbox_id AND f.estado IN ('` + EstadoBloqueada + `', '` + EstadoMorta + `'))`

	SituacaoNoHistorico = `CASE WHEN ` + paradaNaFila + ` THEN (SELECT CASE f.estado WHEN '` + EstadoMorta + `' THEN 'falhou' ELSE 'retido' END FROM msg_outbox f WHERE f.id = e.outbox_id) ELSE e.status END`
	MotivoNoHistorico   = `CASE WHEN ` + paradaNaFila + ` THEN (SELECT f.erro FROM msg_outbox f WHERE f.id = e.outbox_id) ELSE coalesce(e.erro, '') END`
)
