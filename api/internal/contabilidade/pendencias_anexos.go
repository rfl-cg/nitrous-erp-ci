package contabilidade

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/cadastros"
	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
)

// CT-09: anexos da pendência, sobre o motor de anexos comum (cadastros). A empresa usa as rotas /anexos; o contador, que não tem
// as permissões da empresa, as do portal, que conferem o escopo dele antes de chamar o mesmo motor.

// ComAnexos liga o motor de anexos e o aviso de arquivo novo (e-mail ao outro lado e, se veio do contador, o sino da empresa).
func (s *Service) ComAnexos(c *cadastros.Service) *Service {
	s.anexos = c
	if c.AoAnexar == nil {
		c.AoAnexar = map[string]func(context.Context, uuid.UUID, cadastros.Anexo){}
	}
	c.AoAnexar[cadastros.EntidadePendenciaContador] = s.anexoNaPendencia
	return s
}

func (s *Service) anexoNaPendencia(ctx context.Context, id uuid.UUID, a cadastros.Anexo) {
	p := authctx.Atual(ctx)
	lado := "empresa"
	if p.Tipo == "contador" {
		lado = "contador"
	}
	var titulo, empresa, emailContador string
	var usuarios []string
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT titulo FROM contab_pendencias WHERE id = $1`, id).Scan(&titulo); err != nil {
			return err
		}
		if err := tocarSino(ctx, tx, lado, a.ID, titulo, p.Nome+" anexou o arquivo "+a.Nome+"."); err != nil {
			return err
		}
		var err error
		empresa, emailContador, usuarios, err = destinosDoAviso(ctx, tx)
		return err
	})
	if err != nil {
		slog.ErrorContext(ctx, "contabilidade: aviso de anexo da pendência", "err", err)
		return
	}
	s.avisarPendencia(ctx, id, lado, empresa, titulo, p.Nome+" anexou o arquivo «"+a.Nome+"».", emailContador, usuarios)
}

// AnexarNaPendencia é o envio do contador.
func (s *Service) AnexarNaPendencia(ctx context.Context, id uuid.UUID, nome string, dados []byte) (ContabAnexo, error) {
	lado, err := s.ladoPendencia(ctx, true)
	if err != nil {
		return ContabAnexo{}, err
	}
	if lado != "contador" {
		return ContabAnexo{}, apperr.Forbidden("Esta área é do portal do contador.")
	}
	a, err := s.anexos.AnexarConferido(ctx, s.st, cadastros.EntidadePendenciaContador, id, nome, dados)
	return ContabAnexo{ID: a.ID, Nome: a.Nome, Tamanho: a.Tamanho, CriadoEm: a.CriadoEm}, err
}

// BaixarAnexoDaPendencia é a leitura do contador.
func (s *Service) BaixarAnexoDaPendencia(ctx context.Context, id, anexo uuid.UUID) (cadastros.Anexo, []byte, error) {
	lado, err := s.ladoPendencia(ctx, false)
	if err != nil {
		return cadastros.Anexo{}, nil, err
	}
	if lado != "contador" {
		return cadastros.Anexo{}, nil, apperr.Forbidden("Esta área é do portal do contador.")
	}
	return s.anexos.BaixarConferido(ctx, s.st, cadastros.EntidadePendenciaContador, id, anexo)
}
