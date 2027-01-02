package mensageria

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/authctx"
)

// limiteSigiloso limita quanto a requisição de quem pediu fica esperando o provedor.
const limiteSigiloso = 10 * time.Second

// Recusa é o motivo, em pt-BR e sem dado sensível, de uma mensagem não ter saído; os outros erros são falha interna.
type Recusa string

func (r Recusa) Error() string { return string(r) }

// EnviarSigiloso envia agora, à equipe, uma mensagem cujo texto leva um segredo (o link de aprovação). O segredo só existe na
// memória: a fila guarda e.Texto (que não pode tê-lo), nada vai para a caixa de conversas e não há nova tentativa (uma retomada
// depois de queda manda só o e.Texto). O erro, que nunca traz o segredo, diz em pt-BR por que não saiu: quem chama usa outro canal.
func (s *Service) EnviarSigiloso(ctx context.Context, e Entrada, sigiloso string, validade time.Duration) error {
	ctx = context.WithoutCancel(ctx)
	e.Finalidade, e.Tipo, e.MaxTentativas = FinalidadeEquipe, TipoTexto, 1
	motivo, err := s.SituacaoTextoLivre(ctx, e.Canal, e.Destino)
	switch {
	case err != nil:
		return err
	case motivo == ImpedeSemCanal:
		return Recusa("a empresa não tem o canal ativado")
	case motivo == ImpedeForaDaJanela24:
		return Recusa("o WhatsApp oficial só envia texto a quem escreveu nas últimas 24 h")
	}
	if e.Canal == CanalWhatsApp { // CD-36: pausa da plataforma; quem pediu usa outro canal
		if pausado, err := s.whatsappPausado(ctx); err != nil {
			return err
		} else if pausado {
			return Recusa(motivoPausa)
		}
	}
	var saiu bool
	if err := s.db.Tx(ctx, func(tx pgx.Tx) (e2 error) {
		saiu, e2 = ContatoRevogado(ctx, tx, e.Canal, e.Destino) // quem pediu para sair não recebe, nem sendo da equipe
		return e2
	}); err != nil {
		return err
	}
	if saiu {
		return Recusa("o número pediu para não receber mensagens")
	}
	if em, err := s.CanalEmSilencio(ctx, e.Canal); err != nil {
		return err
	} else if em {
		return Recusa("o canal está no horário de silêncio")
	}
	token := uuid.New()
	expira := s.agora().Add(validade)
	e.reserva, e.ExpiraEm = &token, &expira
	m, err := s.Enfileirar(ctx, e)
	if err != nil {
		return err
	}
	if m.Duplicada || m.Estado != EstadoEmAndamento {
		return Recusa("a mensagem não pôde ser enviada")
	}
	envio, cancelar := context.WithTimeout(ctx, limiteSigiloso)
	defer cancelar()
	s.enviar(envio, reserva{id: m.ID, tenant: authctx.Atual(ctx).TenantID, token: token, sigiloso: sigiloso, canal: e.Canal})
	var estado string
	if err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT estado FROM msg_outbox WHERE id = $1`, m.ID).Scan(&estado)
	}); err != nil {
		return err
	}
	switch estado {
	case EstadoEnviada, EstadoEntregue, EstadoLida:
		return nil
	}
	return Recusa("o envio falhou")
}
