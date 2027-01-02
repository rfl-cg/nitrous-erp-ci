package vendas

// GRAVA-77: o envio ao cliente não se repete. A chave de idempotência é reservada ANTES de qualquer mensagem sair (a resposta guardada
// são os ids das linhas de «Envios» que o envio vai gravar), e cada linha é gravada logo depois da sua mensagem. A repetição da mesma
// chave não envia nada: lê o histórico e diz o que saiu, o que falhou e o que ficou sem confirmação.

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
)

// envioReservado é o que a chave guarda: o que ia ser enviado e o que já se sabia antes de enviar.
type envioReservado struct {
	Em    time.Time      `json:"em"`
	Itens []envioPlano   `json:"itens"`
	Antes EnvioResultado `json:"antes"`
}

type envioPlano struct {
	Envio  uuid.UUID `json:"envio"`
	Numero int64     `json:"numero"`
}

// prazoDoEnvio é quanto se espera pelo envio em andamento antes de dar por perdido o que não entrou no histórico: cada mensagem tem
// no máximo 15 s de conexão (mail.TimeoutPadrao).
func prazoDoEnvio(itens int) time.Duration {
	return 2*time.Minute + time.Duration(itens)*20*time.Second
}

// envioRepetido monta a resposta da repetição pelo histórico, sem enviar nada.
func (s *Service) envioRepetido(ctx context.Context, r envioReservado) (EnvioResultado, error) {
	out := r.Antes
	ids := make([]uuid.UUID, len(r.Itens))
	for i, it := range r.Itens {
		ids[i] = it.Envio
	}
	type gravado struct {
		status, erro string
	}
	feitos := map[uuid.UUID]gravado{}
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, status, coalesce(erro,'') FROM pedido_envios WHERE id = ANY($1)`, ids)
		if err != nil {
			return err
		}
		var id uuid.UUID
		var g gravado
		_, err = pgx.ForEachRow(rows, []any{&id, &g.status, &g.erro}, func() error {
			feitos[id] = g
			return nil
		})
		return err
	})
	if err != nil {
		return out, err
	}
	if len(feitos) < len(r.Itens) && time.Since(r.Em) < prazoDoEnvio(len(r.Itens)) {
		return out, apperr.Conflict("O envio anterior ainda está em andamento. Aguarde e confira a aba «Envios» antes de enviar novamente.")
	}
	for _, it := range r.Itens {
		g, ok := feitos[it.Envio]
		switch {
		case !ok:
			out.Falhas = append(out.Falhas, fmt.Sprintf("nº %d: envio sem confirmação. Confira com o cliente antes de enviar novamente", it.Numero))
		case g.status == "enviado":
			out.Enviados++
		default:
			out.Falhas = append(out.Falhas, fmt.Sprintf("nº %d: %s", it.Numero, g.erro))
		}
	}
	return out, nil
}
