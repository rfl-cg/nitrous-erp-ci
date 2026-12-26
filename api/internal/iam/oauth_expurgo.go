package iam

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/retencao"
)

// Limpeza dos clientes OAuth que nunca foram usados (SEG-14, auditoria L3): o cadastro dinâmico (/oauth/register) é aberto, então
// quem o enche de lixo não pode deixar a tabela crescer para sempre. Só saem os clientes com mais de DiasClienteOAuthSemUso dias e
// nenhuma concessão (nem revogada); o cliente que alguém chegou a autorizar fica.
const (
	DiasClienteOAuthSemUso = 7
	intervaloExpurgoOAuth  = 6 * time.Hour
	atrasoInicialOAuth     = 5 * time.Minute
	loteExpurgoOAuth       = 1000
)

// ExpurgarClientesOAuth apaga, em lotes, os clientes sem concessão criados antes do corte. Devolve quantos apagou.
func (s *Service) ExpurgarClientesOAuth(ctx context.Context, dias int) (int64, error) {
	var total int64
	for ctx.Err() == nil {
		var n int64
		err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `DELETE FROM oauth_clients WHERE id IN (
				SELECT c.id FROM oauth_clients c
				WHERE c.created_at < now() - make_interval(days => $2)
				  AND NOT EXISTS (SELECT 1 FROM oauth_concessoes g WHERE g.client_id = c.id)
				LIMIT $1)`, loteExpurgoOAuth, dias)
			n = tag.RowsAffected()
			return err
		})
		if err != nil {
			return total, err
		}
		total += n
		if n < loteExpurgoOAuth {
			break
		}
	}
	return total, ctx.Err()
}

// RotinaRetencao é a limpeza dos clientes OAuth sem uso no registro único (platform/retencao): a cada poucas horas, a primeira rodada
// pouco depois da subida.
func (s *Service) RotinaRetencao() retencao.Rotina {
	return retencao.Rotina{
		Nome: "oauth-clientes", Tabelas: []string{"oauth_clients"}, Intervalo: intervaloExpurgoOAuth, Atraso: atrasoInicialOAuth,
		Regra:    fmt.Sprintf("clientes OAuth cadastrados há mais de %d dias e sem nenhuma concessão (nem revogada)", DiasClienteOAuthSemUso),
		Executar: func(ctx context.Context) (int64, error) { return s.ExpurgarClientesOAuth(ctx, DiasClienteOAuthSemUso) },
	}
}
