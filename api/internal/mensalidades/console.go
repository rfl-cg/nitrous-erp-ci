package mensalidades

// O que o console (72C e 72D) pede ao motor. As listas e os números o console lê direto das tabelas (plataforma_assinaturas e
// plataforma_faturas, papel sys); o que muda dinheiro, acesso ou o provedor passa por aqui. Cortesia é a liberação manual que já existe e
// a troca de plano é a rota de empresas que já existe: depois delas, chame Reavaliar.

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Avulsa cria uma cobrança fora do ciclo.
func (s *Service) Avulsa(context.Context, NovaFaturaAvulsa, Ato) (FaturaMensalidade, error) {
	return FaturaMensalidade{}, errPendente
}

// Reenviar manda de novo o aviso da fatura aberta («Cobrar agora» e «Segunda via»).
func (s *Service) Reenviar(context.Context, uuid.UUID, Ato) (FaturaMensalidade, error) {
	return FaturaMensalidade{}, errPendente
}

// CancelarFatura exclui a cobrança não paga no provedor e marca a fatura.
func (s *Service) CancelarFatura(context.Context, uuid.UUID, Ato) (FaturaMensalidade, error) {
	return FaturaMensalidade{}, errPendente
}

// Estornar devolve total ou parte (R19). Não muda o acesso.
func (s *Service) Estornar(context.Context, uuid.UUID, EntradaEstornoMensalidade, Ato) (EstornoMensalidade, error) {
	return EstornoMensalidade{}, errPendente
}

// DarDesconto grava o desconto do dono, que vale nas próximas faturas.
func (s *Service) DarDesconto(context.Context, uuid.UUID, DescontoAssinatura, Ato) error {
	return errPendente
}

// Conferir concilia agora as faturas da empresa com o provedor (R24).
func (s *Service) Conferir(context.Context, uuid.UUID, Ato) (ConferenciaCobranca, error) {
	return ConferenciaCobranca{}, errPendente
}

// Reavaliar refaz valor, isenção e acesso da assinatura depois de uma mudança feita fora daqui (plano, liberação). Sem assinatura, nada.
func (s *Service) Reavaliar(context.Context, uuid.UUID) error { return errPendente }

// Estado é a faixa de estado do console.
func (s *Service) Estado(context.Context) (EstadoCobranca, error) {
	return EstadoCobranca{Modo: "desligada", VariaveisFaltam: []string{}}, errPendente
}

// LerRegua devolve a régua gravada em plataforma_config, ou a padrão (tx do papel sys).
func (s *Service) LerRegua(context.Context, pgx.Tx) (ReguaCobranca, error) {
	return ReguaPadrao(), nil
}

// GravarRegua valida e grava a régua; o console audita na mesma transação.
func (s *Service) GravarRegua(context.Context, pgx.Tx, ReguaCobranca) error { return errPendente }

// Competencia calcula o preço de uma competência (AAAA-MM-DD) com cupons e desconto vigentes (R17), em tx do papel sys.
func (s *Service) Competencia(context.Context, pgx.Tx, uuid.UUID, string) (ValorCompetencia, error) {
	return ValorCompetencia{}, errPendente
}
