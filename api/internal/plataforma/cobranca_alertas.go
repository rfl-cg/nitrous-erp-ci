package plataforma

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/texto"
)

// alertasDeCobranca (SAAS-06) conta o que pede a atenção do dono. Nunca leva nome de empresa.
func (s *Service) alertasDeCobranca(ctx context.Context, agora time.Time) ([]condicao, error) {
	var contestadas, divergencias, paradas, avisos int
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT
				(SELECT count(*) FROM plataforma_faturas WHERE estado = 'contestada'),
				(SELECT count(*) FROM plataforma_faturas WHERE divergencia <> '' AND estado <> 'contestada'),
				(SELECT count(*) FROM plataforma_faturas WHERE estado = 'a_enviar' AND criada_em < $1),
				(SELECT count(*) FROM plataforma_cobranca_eventos WHERE estado = 'erro' AND recebido_em > $2)`,
			agora.Add(-time.Hour), agora.AddDate(0, 0, -7)).Scan(&contestadas, &divergencias, &paradas, &avisos)
	})
	if err != nil {
		return nil, err
	}
	var out []condicao
	por := func(chave string, n int, titulo, um, varios string) {
		if n > 0 {
			out = append(out, condicao{chave: itemCobranca + "|" + chave, item: itemCobranca, nivel: "atencao", titulo: titulo, detalhe: texto.Plural(n, um, varios)})
		}
	}
	por("contestada", contestadas, "Pagamento de mensalidade contestado", "fatura contestada pelo pagador.", "faturas contestadas pelo pagador.")
	por("divergencia", divergencias, "Divergência na cobrança das mensalidades", "fatura diverge do Asaas.", "faturas divergem do Asaas.")
	por("envio", paradas, "Fatura de mensalidade sem envio", "fatura sem envio ao Asaas há mais de uma hora.", "faturas sem envio ao Asaas há mais de uma hora.")
	por("aviso", avisos, "Aviso do Asaas com erro", "aviso recebido sem conclusão.", "avisos recebidos sem conclusão.")
	return out, nil
}
