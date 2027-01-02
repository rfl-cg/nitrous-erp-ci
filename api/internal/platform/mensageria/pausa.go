package mensageria

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// ChavePausaWhatsApp é a linha de plataforma_config com a pausa dos envios de WhatsApp das empresas (CD-36). O valor é um
// JSON com «pausado»; sem a linha, nada está pausado. Quem grava é o console do dono; aqui só se lê.
const ChavePausaWhatsApp = "whatsapp_envios_pausa"

// Limites de um canal novo (os padrões das colunas de msg_canais; cada empresa pode mudar os seus).
const (
	LimitePorMinutoPadrao     = 20
	LimitePorDiaPadrao        = 300
	LimitePorContatoDiaPadrao = 3
)

// motivoPausa é o que quem pediu um envio imediato recebe enquanto a plataforma está em pausa.
const motivoPausa = "os envios por WhatsApp estão pausados na plataforma"

// sqlPausado é a condição «a plataforma está em pausa», usada na reserva da rodada e na conferência do envio.
const sqlPausado = `EXISTS (SELECT 1 FROM plataforma_config WHERE chave = '` + ChavePausaWhatsApp + `' AND valor::jsonb ->> 'pausado' = 'true')`

// whatsappPausado lê a pausa como nitrous_sys: o papel da aplicação não enxerga a configuração da plataforma.
func (s *Service) whatsappPausado(ctx context.Context) (pausado bool, err error) {
	err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT `+sqlPausado).Scan(&pausado) // x:ok sql: sqlPausado é constante deste arquivo
	})
	return pausado, err
}
