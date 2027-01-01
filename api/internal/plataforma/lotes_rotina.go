package plataforma

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/texto"
)

// registrarPublicacao roda uma vez em cada subida (vps.go, Iniciar), em TODOS os processos da API: por isso a gravação não muda nada
// quando a versão já está registrada (dois processos ou um reinício deixam uma linha só, com a hora da primeira subida). Binário sem
// versão (desenvolvimento) não é publicação.
func (s *Service) registrarPublicacao(ctx context.Context) error {
	versao := texto.LimitarAparando(s.versao, 100)
	if versao == "" {
		return nil
	}
	return s.db.SysTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO plataforma_publicacoes (versao, migration, ambiente) VALUES ($1, $2, $3) ON CONFLICT (versao) DO NOTHING`,
			versao, s.versaoProducao(ctx, tx).UltimaMigrat, observ.Ambiente(s.env))
		return err
	})
}

// esperasDoRegistro: a subida pode encontrar o banco ainda indisponível, e a rotina só roda uma vez por processo.
var esperasDoRegistro = []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute}

// insistir roda f e, se falhar, tenta de novo depois de cada espera; devolve o último erro. Encerrar o processo interrompe a espera.
func insistir(ctx context.Context, esperas []time.Duration, f func(context.Context) error) error {
	err := f(ctx)
	for _, espera := range esperas {
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(espera):
		}
		err = f(ctx)
	}
	return err
}

func (s *Service) registrarPublicacaoInsistindo(ctx context.Context) error {
	return insistir(ctx, esperasDoRegistro, s.registrarPublicacao)
}

// RegistrarPublicacao é o mesmo registro, para os testes (Iniciar liga as demais rotinas do console).
func (s *Service) RegistrarPublicacao(ctx context.Context) error { return s.registrarPublicacao(ctx) }
