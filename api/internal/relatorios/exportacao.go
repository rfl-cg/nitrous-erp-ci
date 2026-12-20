package relatorios

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"nitrous/api/internal/aprovacao"
	"nitrous/api/internal/platform/acesso"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/audit"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/token"
)

func (s *Service) protegerSaida(ctx context.Context, p Pedido, t Tabela) (Tabela, error) {
	u := authctx.Atual(ctx)
	if acesso.ModoEm(u.AcessoModos, "relatorios") != acesso.ModoAtivo {
		if p.pedirAprovacao {
			return Tabela{}, apperr.Conflict("O relatório não exige aprovação.")
		}
		return t, nil
	}
	n := len(t.Linhas)
	motivo := strings.TrimSpace(p.MotivoExportacao)
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var justificar, aprovar *int
		var marca bool
		if err := tx.QueryRow(ctx, `SELECT exportar_motivo_acima,exportar_aprovar_acima,exportar_marca FROM acesso_config`).Scan(&justificar, &aprovar, &marca); err != nil {
			return err
		}
		exige := aprovar != nil && n > *aprovar
		if (exige || justificar != nil && n > *justificar) && motivo == "" {
			return apperr.InvalidMsg("Informe o motivo da exportação.")
		}
		if exige {
			b, err := json.Marshal([]any{t.Titulo, t.Cabecalho, t.Linhas, motivo})
			if err != nil {
				return err
			}
			if err = aprovacao.NewService(s.db).Exportacao(ctx, tx, token.Hash(string(b)), n, t.Titulo, motivo, p.pedirAprovacao); err != nil {
				return err
			}
			if p.pedirAprovacao {
				return nil
			}
		} else if p.pedirAprovacao {
			return apperr.Conflict("O relatório não exige aprovação.")
		}
		id := uuid.Must(uuid.NewV7())
		if marca {
			t.origem = u.Nome + " · " + time.Now().In(br.Fuso).Format("02/01/2006 15:04") + " · " + id.String()
		}
		return audit.Log(ctx, tx, "exportacao", id, "exportada", map[string]any{"linhas": n, "motivo": motivo, "relatorio": t.Titulo})
	})
	if err != nil {
		return Tabela{}, err
	}
	return t, nil
}
