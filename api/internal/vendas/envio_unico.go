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

// envioReservado é o que a chave guarda: o que ia ser enviado e o que já se sabia antes de enviar. O link público não entra: em
// links_publicos ele só existe cifrado (LINK-01), e a repetição o lê de lá.
type envioReservado struct {
	Em    time.Time      `json:"em"`
	Itens []envioPlano   `json:"itens"`
	Antes EnvioResultado `json:"antes"`
}

type envioPlano struct {
	Envio  uuid.UUID `json:"envio"`
	Numero int64     `json:"numero"`
}

// prazoSemHistorico é quanto se espera, desde a última linha gravada em «Envios», antes de dar o envio por interrompido. Cada mensagem
// tem prazo próprio (prazoDaMensagem) e o registro dela também (prazoDoRegistro): enquanto o envio anda, o intervalo entre duas linhas
// fica abaixo deste, e a repetição não convida a reenviar com mensagens ainda por sair.
const (
	prazoDaMensagem   = time.Minute
	prazoDoRegistro   = 30 * time.Second
	prazoSemHistorico = 2 * time.Minute
)

// envioRepetido monta a resposta da repetição pelo histórico, sem enviar nada. Quem perdeu o acesso a um dos documentos não a recebe.
func (s *Service) envioRepetido(ctx context.Context, ids []uuid.UUID, canal string, r envioReservado) (EnvioResultado, error) {
	out := r.Antes
	planejados := make([]uuid.UUID, len(r.Itens))
	for i, it := range r.Itens {
		planejados[i] = it.Envio
	}
	type gravado struct {
		status, erro, destino string
	}
	feitos := map[uuid.UUID]gravado{}
	ultimo := r.Em
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		for _, id := range ids {
			if err := exigirLojaDoPedido(ctx, tx, id); err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, `SELECT id, status, coalesce(erro,''), destino, created_at FROM pedido_envios WHERE id = ANY($1)`, planejados)
		if err != nil {
			return err
		}
		var id uuid.UUID
		var g gravado
		var em time.Time
		if _, err := pgx.ForEachRow(rows, []any{&id, &g.status, &g.erro, &g.destino, &em}, func() error {
			feitos[id] = g
			if em.After(ultimo) {
				ultimo = em
			}
			return nil
		}); err != nil {
			return err
		}
		// o link (e o texto do WhatsApp) da resposta original, que é o do último documento
		p, err := obterPedido(ctx, tx, ids[len(ids)-1], false)
		if err != nil {
			return err
		}
		s.preencherLink(ctx, &p)
		out.Link = p.Link
		if canal == "whatsapp" {
			v, err := s.vars(ctx, tx, p, false)
			if err != nil {
				return err
			}
			out.Texto = preencher(textoWhatsApp, v)
		}
		return nil
	})
	if err != nil {
		return EnvioResultado{}, err
	}
	if len(feitos) < len(r.Itens) && time.Since(ultimo) < prazoSemHistorico {
		return EnvioResultado{}, apperr.Conflict("O envio anterior ainda está em andamento. Aguarde e confira a aba «Envios» antes de enviar novamente.")
	}
	for _, it := range r.Itens {
		g, ok := feitos[it.Envio]
		switch {
		case !ok:
			out.Falhas = append(out.Falhas, fmt.Sprintf("nº %d: envio sem confirmação. Confira com o cliente antes de enviar novamente", it.Numero))
		case g.status == "enviado":
			out.Enviados++
			if len(ids) == 1 {
				out.Destino = g.destino
			}
		default:
			out.Falhas = append(out.Falhas, fmt.Sprintf("nº %d: %s", it.Numero, g.erro))
		}
	}
	return out, nil
}
