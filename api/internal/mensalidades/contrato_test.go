package mensalidades

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/httpapi"
)

// O contrato A0: 72B, 72C e 72D compilam contra estas assinaturas. Mudar uma delas quebra a compilação daqui de propósito.
var (
	_ func(*Service, context.Context) (ContaAssinatura, error)                                               = (*Service).Conta
	_ func(*Service, context.Context, httpapi.ListParams) (httpapi.Page[FaturaMensalidade], error)           = (*Service).Faturas
	_ func(*Service, context.Context, PedidoAssinatura) (SimulacaoAssinatura, error)                         = (*Service).Simular
	_ func(*Service, context.Context, PedidoAssinatura) (ContaAssinatura, error)                             = (*Service).Contratar
	_ func(*Service, context.Context, PedidoAssinatura) (ContaAssinatura, error)                             = (*Service).Alterar
	_ func(*Service, context.Context, CancelamentoAssinatura) (ContaAssinatura, error)                       = (*Service).Cancelar
	_ func(*Service, context.Context) (ContaAssinatura, error)                                               = (*Service).Retomar
	_ func(*Service, context.Context, NovaFaturaAvulsa, Ato) (FaturaMensalidade, error)                      = (*Service).Avulsa
	_ func(*Service, context.Context, uuid.UUID, Ato) (FaturaMensalidade, error)                             = (*Service).Reenviar
	_ func(*Service, context.Context, uuid.UUID, Ato) (FaturaMensalidade, error)                             = (*Service).CancelarFatura
	_ func(*Service, context.Context, uuid.UUID, EntradaEstornoMensalidade, Ato) (EstornoMensalidade, error) = (*Service).Estornar
	_ func(*Service, context.Context, uuid.UUID, DescontoAssinatura, Ato) error                              = (*Service).DarDesconto
	_ func(*Service, context.Context, uuid.UUID, Ato) (ConferenciaCobranca, error)                           = (*Service).Conferir
	_ func(*Service, context.Context, uuid.UUID) error                                                       = (*Service).Reavaliar
	_ func(*Service, context.Context) (EstadoCobranca, error)                                                = (*Service).Estado
	_ func(*Service, context.Context, pgx.Tx) (ReguaCobranca, error)                                         = (*Service).LerRegua
	_ func(*Service, context.Context, pgx.Tx, ReguaCobranca) error                                           = (*Service).GravarRegua
	_ func(*Service, context.Context, pgx.Tx, uuid.UUID, string) (ValorCompetencia, error)                   = (*Service).Competencia
	_ func(*Notas, context.Context, uuid.UUID, Ato) (FaturaMensalidade, error)                               = (*Notas).Emitir
)
