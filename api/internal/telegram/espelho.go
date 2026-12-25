package telegram

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/notificacoes"
	"nitrous/api/internal/platform/mensageria"
	pt "nitrous/api/internal/platform/texto"
)

// Espelhar copia para o Telegram os avisos do sino que a pessoa LIGOU (opt-in: espelho e categorias começam desligados, porque o texto passa pelos servidores do Telegram), pela fila da mensageria (tentativas, limite por
// minuto e caixa dos mortos). É idempotente por (evento, pessoa): o consumidor do sino entrega «pelo menos uma vez». Os pedidos de
// aprovação levam botões Aprovar e Rejeitar com dados assinados; a decisão é conferida de novo no clique.
func (s *Service) Espelhar(ctx context.Context, avisos []notificacoes.AvisoGerado) error {
	if len(avisos) == 0 {
		return nil
	}
	tenant := avisos[0].TenantID
	ectx := ctxEmpresa(ctx, tenant)
	if _, ligado := s.canalLigado(ectx, tenant); !ligado {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(avisos))
	for _, a := range avisos {
		ids = append(ids, a.UserID)
	}
	chats := map[uuid.UUID]int64{}
	ligados := map[string]bool{} // usuário|categoria que a pessoa ligou (opt-in)
	err := s.db.Tx(ectx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ectx, `SELECT user_id, chat_id FROM telegram_vinculos WHERE tipo = 'equipe' AND espelhar AND user_id = ANY($1)`, ids)
		if err != nil {
			return err
		}
		for rows.Next() {
			var u uuid.UUID
			var c int64
			if err := rows.Scan(&u, &c); err != nil {
				rows.Close()
				return err
			}
			chats[u] = c
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		rows, err = tx.Query(ectx, `SELECT user_id, categoria FROM telegram_preferencias WHERE ativo AND user_id = ANY($1)`, ids)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var u uuid.UUID
			var c string
			if err := rows.Scan(&u, &c); err != nil {
				return err
			}
			ligados[u.String()+"|"+c] = true
		}
		return rows.Err()
	})
	if err != nil || len(chats) == 0 {
		return err
	}
	var primeiro error
	for _, a := range avisos {
		chat, ok := chats[a.UserID]
		if !ok || !ligados[a.UserID.String()+"|"+a.Categoria] {
			continue
		}
		e := mensageria.Entrada{Canal: mensageria.CanalTelegram, Finalidade: mensageria.FinalidadeEquipe, Destino: chatEmTexto(chat), Texto: textoDoAviso(a, s.cfg.AppURL),
			Chave: "tg-sino:" + a.EventoID.String() + ":" + a.UserID.String(), Origem: "sino", OrigemID: &a.EventoID}
		switch a.Aviso {
		case notificacoes.AprovacaoPedida:
			e.Botoes = s.BotoesDeAprovacao(BotaoAlcada, a.Alvo, chat)
		case notificacoes.McpPedida:
			e.Botoes = s.BotoesDeAprovacao(BotaoMCP, a.Alvo, chat)
		}
		if _, err := s.msg.Enfileirar(ectx, e); err != nil && primeiro == nil && err != mensageria.ErroCanalInativo {
			primeiro = err
		}
	}
	return primeiro
}

func textoDoAviso(a notificacoes.AvisoGerado, urlApp string) string {
	var b strings.Builder
	if a.Importancia == notificacoes.ImpCritica {
		b.WriteString("Crítico: ")
	}
	b.WriteString(pt.UmaLinha(a.Titulo))
	if t := pt.UmaLinha(a.Texto); t != "" {
		b.WriteString("\n" + t)
	}
	if base := strings.TrimRight(urlApp, "/"); base != "" && strings.HasPrefix(a.Link, "/") {
		b.WriteString("\n" + base + a.Link)
	}
	return b.String()
}
