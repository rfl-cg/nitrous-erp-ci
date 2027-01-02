package mensalidades

// O estado da cobrança vem sempre do provedor (R22): o aviso só diz qual conferir. Depois de cada mudança o acesso é reavaliado (R8, R12, R13).

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"nitrous/api/internal/integracoes/asaas"
	"nitrous/api/internal/platform/eventos"
)

// pagarTx registra o efeito de uma fatura paga ou isenta: período coberto, ativação no primeiro pagamento (R8). A assinatura é gravada
// por quem chama.
func (s *Service) pagarTx(ctx context.Context, tx pgx.Tx, a *assinatura, f *fatura) ([]aviso, error) {
	var out []aviso
	if f.Estado == FaturaPaga {
		out = append(out, aviso{empresa: f.Empresa, evento: eventos.MensalidadePaga, fatura: f})
	}
	if a == nil || f.Tipo == TipoAvulsa {
		return out, nil
	}
	if f.Tipo == TipoMensalidade && f.PeriodoFim != nil && (a.PagoAte == nil || f.PeriodoFim.After(*a.PagoAte)) {
		fim := *f.PeriodoFim
		a.PagoAte = &fim
	}
	if a.Estado == AssinaturaAguardando {
		a.Estado = AssinaturaAtiva
	}
	return out, s.ativarEmpresa(ctx, tx, a)
}

// ativarEmpresa passa a empresa a «ativa» no plano contratado. Nunca desfaz uma suspensão ou cancelamento feito pelo dono.
func (s *Service) ativarEmpresa(ctx context.Context, tx pgx.Tx, a *assinatura) error {
	e, err := lerEmpresa(ctx, tx, a.Empresa)
	if err != nil {
		return err
	}
	if (e.Situacao != "teste" && e.Situacao != "ativa") || (e.Situacao == "ativa" && e.Plano == a.Plano) {
		return nil
	}
	_, err = tx.Exec(ctx, `SELECT app_console_tenant_atualizar($1, 'ativa', $2, NULL)`, a.Empresa, a.Plano)
	return err
}

// acessoTx recalcula o atraso, solta a restrição quando couber e grava a situação de cobrança. Nunca restringe: isso é da rotina, depois
// de consultar o provedor (R11).
func (s *Service) acessoTx(ctx context.Context, tx pgx.Tx, a *assinatura, isenta bool) ([]aviso, error) {
	if a == nil {
		return nil, nil
	}
	regua, err := lerRegua(ctx, tx)
	if err != nil {
		return nil, err
	}
	l, err := faturas(ctx, tx, `empresa_id = $1 AND estado IN ('aberta', 'vencida')`, a.Empresa)
	if err != nil {
		return nil, err
	}
	hoje := s.hoje()
	a.AtrasoDesde = nil
	alem := false // há fatura vencida além da carência
	for _, f := range l {
		if !f.Vencimento.Before(hoje) {
			continue
		}
		if a.AtrasoDesde == nil {
			v := f.Vencimento
			a.AtrasoDesde = &v
		}
		alem = alem || dias(f.Vencimento, hoje) >= regua.RestringirDias
	}
	var out []aviso
	soltar := a.RestritaDesde != nil && (isenta ||
		(a.RestricaoMotivo == RestricaoAtraso && !alem) ||
		(a.RestricaoMotivo == RestricaoCancelamento && a.Estado == AssinaturaAtiva && a.PagoAte != nil && !a.PagoAte.Before(hoje)))
	if soltar {
		a.RestritaDesde, a.RestricaoMotivo = nil, ""
		out = append(out, aviso{empresa: a.Empresa, evento: eventos.MensalidadeReativada})
	}
	status := "em_dia"
	switch {
	case isenta || a.Estado == AssinaturaCancelada:
		status = "nenhuma"
	case a.RestritaDesde != nil:
		status = "atrasada"
	case a.AtrasoDesde != nil:
		status = "pendente"
	case a.Estado == AssinaturaAguardando:
		status = "nenhuma"
	}
	_, err = tx.Exec(ctx, `SELECT app_console_tenant_cobranca($1, $2)`, a.Empresa, status)
	return out, err
}

// mudarEmpresa trava a empresa, entrega a assinatura a fn, grava, reavalia o acesso e, depois do commit, avisa.
func (s *Service) mudarEmpresa(ctx context.Context, empresa uuid.UUID, fn func(tx pgx.Tx, a *assinatura) ([]aviso, error)) error {
	var avisos []aviso
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		avisos = nil
		if err := travarEmpresa(ctx, tx, empresa); err != nil {
			return err
		}
		a, err := lerAssinatura(ctx, tx, empresa)
		if err != nil {
			return err
		}
		if avisos, err = fn(tx, a); err != nil {
			return err
		}
		if a == nil {
			if a, err = lerAssinatura(ctx, tx, empresa); err != nil || a == nil {
				return err
			}
		}
		isenta, err := s.isenta(ctx, tx, empresa)
		if err != nil {
			return err
		}
		mais, err := s.acessoTx(ctx, tx, a, isenta)
		if err != nil {
			return err
		}
		avisos = append(avisos, mais...)
		return gravarAssinatura(ctx, tx, a)
	})
	if err != nil {
		return err
	}
	if s.AoMudarAcesso != nil {
		s.AoMudarAcesso() // a ativação e a restrição valem na hora neste processo (R12)
	}
	s.avisar(ctx, avisos)
	return nil
}

// aplicar leva para a fatura o que o provedor diz da cobrança. Aviso fora de ordem não desfaz pagamento.
func (s *Service) aplicar(ctx context.Context, id uuid.UUID, c asaas.Cobranca) (mudou bool, err error) {
	var empresa uuid.UUID
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT empresa_id FROM plataforma_faturas WHERE id = $1`, id).Scan(&empresa)
	}); err != nil {
		return false, err
	}
	err = s.mudarEmpresa(ctx, empresa, func(tx pgx.Tx, a *assinatura) ([]aviso, error) {
		mudou = false
		f, err := umaFatura(ctx, tx, id)
		if err != nil || f == nil {
			return nil, err
		}
		antes := *f
		var out []aviso
		switch {
		case c.Excluida:
			if f.aberta() { // excluída por fora: não cobra, mantém o acesso e mostra ao dono
				f.Estado, f.Divergencia = FaturaCancelada, "excluida_no_provedor"
			} else if f.Divergencia == "exclusao_pendente" {
				f.Divergencia = ""
			}
		case c.Status == asaas.StatusEstornada:
			f.Estado, f.Estornado, f.EstornoPendente = FaturaEstornada, c.Estornado(), decimal.Zero
		case c.Status == asaas.StatusContestada || c.Status == asaas.StatusDisputa || c.Status == asaas.StatusAguardaRev:
			if f.Estado != FaturaContestada { // R20: alerta ao dono, sem restringir
				f.Estado, f.Divergencia = FaturaContestada, "contestada"
			}
		case c.Paga():
			if c.Valor.LessThan(f.Valor) {
				f.Divergencia = "valor_diferente"
				break
			}
			estornado := c.Estornado()
			if estornado.GreaterThan(f.Estornado) {
				f.EstornoPendente = decimal.Max(decimal.Zero, f.EstornoPendente.Sub(estornado.Sub(f.Estornado)))
				f.Estornado = estornado
			}
			f.Forma = c.Forma
			if f.Estado != FaturaPaga && f.Estado != FaturaEstornada {
				if f.Estado == FaturaCancelada {
					f.Divergencia = "paga_depois_de_cancelada"
				}
				agora := s.Now()
				f.Estado, f.PagoEm, f.Externo = FaturaPaga, &agora, c.ID
				if out, err = s.pagarTx(ctx, tx, a, f); err != nil {
					return nil, err
				}
			}
		case f.Estado == FaturaPaga || f.Estado == FaturaEstornada:
			if c.Status == asaas.StatusPendente || c.Status == asaas.StatusVencida {
				f.Divergencia = "paga_aqui_aberta_no_provedor"
			}
		case f.aberta() && c.Status == asaas.StatusVencida:
			f.Estado, f.Externo = FaturaVencida, c.ID
		case f.aberta() && c.Status == asaas.StatusPendente:
			f.Estado, f.Externo, f.Link, f.LinkBoleto = FaturaAberta, c.ID, asaas.LinkSeguro(c.Link), asaas.LinkSeguro(c.LinkBoleto)
		}
		if f.Divergencia == "sem_resposta" {
			f.Divergencia = ""
		}
		mudou = f.Estado != antes.Estado || f.Divergencia != antes.Divergencia || !f.Estornado.Equal(antes.Estornado)
		return out, gravarFatura(ctx, tx, f)
	})
	if err != nil {
		slog.ErrorContext(ctx, "cobrança: estado não aplicado", "fatura", id, "err", err)
	}
	return mudou, err
}

// conferir consulta o provedor e aplica. Fatura ainda não enviada é procurada pela referência.
func (s *Service) conferir(ctx context.Context, f *fatura) (bool, error) {
	var c asaas.Cobranca
	var err error
	if f.Externo != "" {
		if c, err = s.asaas.ObterCobranca(ctx, f.Externo); err != nil {
			return false, err
		}
	} else {
		achadas, _, err := s.asaas.ListarCobrancas(ctx, asaas.Filtro{ReferenciaExterna: f.ID.String()})
		if err != nil || len(achadas) == 0 {
			return false, err
		}
		c = achadas[0]
	}
	if c.ReferenciaExterna != f.ID.String() {
		return false, nil
	}
	return s.aplicar(ctx, f.ID, c)
}
