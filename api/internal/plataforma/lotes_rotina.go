package plataforma

import (
	"context"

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

// RegistrarPublicacao é o mesmo registro, para os testes (Iniciar liga as demais rotinas do console).
func (s *Service) RegistrarPublicacao(ctx context.Context) error { return s.registrarPublicacao(ctx) }
