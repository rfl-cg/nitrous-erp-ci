package pacote

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// ProximoParaAgenda devolve a próxima saída do pacote automático (a mesma conta da tela de configuração: proximoEnvio, que já
// considera o último mês tratado) ou nil quando o envio está desligado. Lê dentro da transação de quem chama, para a camada
// «Fiscal» da Agenda (AG-09b) não recontar a regra. A permissão é conferida por quem chama.
func (s *Service) ProximoParaAgenda(ctx context.Context, tx pgx.Tx) (*ProximoEnvio, error) {
	c, err := lerConfig(ctx, tx, false)
	if err != nil || !c.Ativo {
		return nil, err
	}
	p := proximoEnvio(c.Dia, c.ultimoMes, s.agora())
	return &p, nil
}
