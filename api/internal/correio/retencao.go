package correio

import (
	"context"
	"errors"
	"io/fs"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/retencao"
)

// Prazos de guarda (LGPD). A cópia no Gmail segue a retenção do Gmail, fora do sistema.
const (
	DiasDescartadas = 30
	DiasBruto       = 90
	DiasAnexos      = 365
	AnosArquivadas  = 2

	loteRetencao = 500
)

// RotinaRetencao entra no agendador único de retenção (platform/retencao).
func (s *Service) RotinaRetencao() retencao.Rotina {
	return retencao.Rotina{
		Nome: "correio", Tabelas: []string{"plataforma_correio_conversas", "plataforma_correio_mensagens", "plataforma_correio_anexos"},
		Intervalo: 6 * time.Hour, Atraso: 3 * time.Minute,
		Regra: "e-mail da empresa: descartadas 30 dias; conteúdo bruto 90 dias; anexos 1 ano; conversa arquivada sem chamado 2 anos",
		Executar: func(ctx context.Context) (int64, error) {
			n, err := s.Purgar(ctx)
			return int64(n), err
		},
	}
}

// apagarArquivo tira do armazenamento ANTES de a linha sair: se falhar, a linha fica e a próxima rodada tenta de novo.
func (s *Service) apagarArquivo(ctx context.Context, chave string) error {
	if err := s.st.Delete(ctx, chave); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

type arquivoVencido struct {
	id    uuid.UUID
	chave string
}

// Purgar aplica os prazos e devolve quantas conversas, conteúdos brutos e anexos saíram. O que falha não impede o resto.
func (s *Service) Purgar(ctx context.Context) (int, error) {
	agora := s.relogio()
	total := 0
	var primeiro error
	anotar := func(err error) {
		if primeiro == nil {
			primeiro = err
		}
	}

	// conversa com mensagem por enviar fica: a limpeza nunca apaga um envio em silêncio
	const vencida = `((estado = 'descartada' AND estado_em < $1) OR (estado = 'arquivada' AND chamado_id IS NULL AND estado_em < $2))
		AND NOT EXISTS (SELECT 1 FROM plataforma_correio_mensagens p WHERE p.conversa_id = plataforma_correio_conversas.id AND p.estado_envio IN ('agendada', 'enviando'))`
	cortes := []any{agora.AddDate(0, 0, -DiasDescartadas), agora.AddDate(-AnosArquivadas, 0, 0)}
	var conversas []uuid.UUID
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id FROM plataforma_correio_conversas WHERE `+vencida+` LIMIT $3`, append(cortes, loteRetencao)...)
		if err != nil {
			return err
		}
		conversas, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		return err
	})
	if err != nil {
		return 0, err
	}
	for _, id := range conversas {
		saiu := false
		err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, trava); err != nil {
				return err
			}
			var ainda bool // uma mensagem nova pode ter reaberto a conversa depois da lista
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM plataforma_correio_conversas WHERE id = $3 AND `+vencida+`)`, append(cortes, id)...).Scan(&ainda); err != nil || !ainda {
				return err
			}
			chaves, err := s.Excluir(ctx, tx, id)
			if err != nil {
				return err
			}
			for _, c := range chaves {
				if err := s.apagarArquivo(ctx, c); err != nil {
					return err
				}
			}
			saiu = true
			return nil
		})
		if err != nil {
			anotar(err)
		} else if saiu {
			total++
		}
	}

	n, err := s.purgarArquivos(ctx, agora.AddDate(0, 0, -DiasBruto),
		`SELECT id, chave_bruto FROM plataforma_correio_mensagens WHERE chave_bruto IS NOT NULL AND recebida_em < $1 LIMIT $2`,
		`UPDATE plataforma_correio_mensagens SET chave_bruto = NULL, bruto_bytes = 0 WHERE id = $1`)
	total += n
	anotar(err)
	n, err = s.purgarArquivos(ctx, agora.AddDate(0, 0, -DiasAnexos),
		`SELECT id, chave FROM plataforma_correio_anexos a WHERE criado_em < $1
			AND NOT EXISTS (SELECT 1 FROM plataforma_correio_mensagens p WHERE p.id = a.mensagem_id AND p.estado_envio IN ('agendada', 'enviando')) LIMIT $2`,
		`DELETE FROM plataforma_correio_anexos WHERE id = $1`)
	total += n
	anotar(err)
	return total, primeiro
}

func (s *Service) purgarArquivos(ctx context.Context, corte time.Time, listar, baixar string) (int, error) {
	var vencidos []arquivoVencido
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, listar, corte, loteRetencao)
		if err != nil {
			return err
		}
		vencidos, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (arquivoVencido, error) {
			var a arquivoVencido
			err := row.Scan(&a.id, &a.chave)
			return a, err
		})
		return err
	})
	if err != nil {
		return 0, err
	}
	n := 0
	var primeiro error
	for _, a := range vencidos {
		err := s.apagarArquivo(ctx, a.chave)
		if err == nil {
			err = s.db.SysTx(ctx, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, baixar, a.id)
				return err
			})
		}
		if err == nil {
			n++
		} else if primeiro == nil {
			primeiro = err
		}
	}
	return n, primeiro
}
