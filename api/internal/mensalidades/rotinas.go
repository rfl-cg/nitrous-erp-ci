package mensalidades

// A rodada da cobrança (R9 a R18): aplica o que foi agendado, encerra o cancelado, gera e envia as faturas, avisa pela régua e só então
// restringe quem passou da carência, sempre depois de consultar o provedor (R11). Avisos e restrição só saem em dia útil (R9).

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/integracoes/asaas"
	"nitrous/api/internal/platform/br"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/jobs"
)

// Rótulos das rotinas (nomes na tela em plataforma/tarefas.go).
const (
	rotinaRegua       = "mensalidades: rodada"
	rotinaConciliacao = "mensalidades: conciliação"
)

// Iniciar roda a régua, o envio, a conciliação e a nota; desligada, não programa nada. O canal fecha quando termina.
func (s *Service) Iniciar(ctx context.Context) <-chan struct{} {
	pronto := make(chan struct{})
	if !s.Ligada() {
		close(pronto)
		return pronto
	}
	regua := jobs.Periodica(ctx, jobs.Rotina{Rotulo: rotinaRegua, AtrasoInicial: time.Minute, Intervalo: time.Hour}, s.Rodar)
	var completa time.Time // dia da última conciliação completa
	conc := jobs.Periodica(ctx, jobs.Rotina{Rotulo: rotinaConciliacao, AtrasoInicial: 3 * time.Minute, Intervalo: time.Hour},
		func(c context.Context) error {
			hoje := s.hoje()
			_, err := s.Conciliar(c, uuid.Nil, !completa.Equal(hoje))
			if err == nil {
				completa = hoje
			}
			return err
		})
	jobs.Go(ctx, "mensalidades: encerramento", func() { // só espera os dois laços acabarem
		<-regua
		<-conc
		close(pronto)
	})
	return pronto
}

func (s *Service) assinantes(ctx context.Context) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT empresa_id FROM plataforma_assinaturas ORDER BY empresa_id`)
		if err != nil {
			return err
		}
		ids, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		return err
	})
	return ids, err
}

// Rodar é uma passada completa; uma empresa com erro não impede as outras.
func (s *Service) Rodar(ctx context.Context) error {
	if !s.Ligada() {
		return nil
	}
	ids, err := s.assinantes(ctx)
	if err != nil {
		return err
	}
	var erros []error
	for _, id := range ids {
		if err := s.Reavaliar(ctx, id); err != nil {
			erros = append(erros, err)
		}
	}
	s.enviarPendentes(ctx, uuid.Nil)
	for _, id := range ids {
		if err := s.cobrar(ctx, id); err != nil {
			erros = append(erros, err)
		}
	}
	if s.notas != nil {
		if err := s.notas.Rodada(ctx); err != nil {
			erros = append(erros, err)
		}
	}
	return errors.Join(erros...)
}

// Reavaliar refaz isenção, mudança agendada, fim de cancelamento e a próxima fatura de uma empresa (também depois de o dono trocar o plano ou
// a liberação). Sem assinatura, nada.
func (s *Service) Reavaliar(ctx context.Context, empresa uuid.UUID) error {
	if !s.Ligada() {
		return nil
	}
	var canceladas []*fatura
	err := s.mudarEmpresa(ctx, empresa, func(tx pgx.Tx, a *assinatura) ([]aviso, error) {
		canceladas = nil
		if a == nil {
			return nil, nil
		}
		hoje, agora := s.hoje(), s.Now()
		isenta, err := s.isenta(ctx, tx, empresa)
		if err != nil {
			return nil, err
		}
		regua, err := lerRegua(ctx, tx)
		if err != nil {
			return nil, err
		}
		var avisos []aviso
		if m := a.Mudanca; m != nil && !hoje.Before(m.ValeEm) {
			a.Ciclo, a.Plano, a.Valor, a.Adicionais, a.Mudanca = m.Ciclo, m.Plano, m.Valor, m.Adicionais, nil
			if a.Estado == AssinaturaAtiva {
				if err := s.ativarEmpresa(ctx, tx, a); err != nil {
					return nil, err
				}
			}
		}
		if a.CancelaNoFim && a.PagoAte != nil && hoje.After(*a.PagoAte) {
			a.Estado, a.CancelaNoFim = AssinaturaCancelada, false
			if a.RestritaDesde == nil && !isenta {
				a.RestritaDesde, a.RestricaoMotivo = &agora, RestricaoCancelamento
				avisos = append(avisos, aviso{empresa: empresa, evento: eventos.MensalidadeAcessoRestrito, motivo: RestricaoCancelamento})
			}
		}
		if isenta { // nada a cobrar: o que estava aberto sai e os períodos passam sem fatura
			if canceladas, err = cancelarAbertas(ctx, tx, empresa, func(f *fatura) bool { return f.Tipo != TipoAvulsa }); err != nil {
				return nil, err
			}
			for a.Proximo != nil && !hoje.AddDate(0, 0, antecedencia(a.Ciclo, regua)).Before(*a.Proximo) {
				inicio := *a.Proximo
				prox := somarMeses(inicio, mesesDoCiclo(a.Ciclo), a.DiaCiclo)
				a.InicioPeriodo, a.Proximo = &inicio, &prox
			}
			return avisos, nil
		}
		if a.Estado != AssinaturaAtiva || a.CancelaNoFim {
			return avisos, nil
		}
		// no máximo dois períodos por passada: um servidor parado não despeja meses de uma vez
		for n := 0; n < 2 && a.Proximo != nil && !hoje.AddDate(0, 0, antecedencia(a.Ciclo, regua)).Before(*a.Proximo); n++ {
			mais, err := s.gerarMensalidade(ctx, tx, a, *a.Proximo)
			if err != nil {
				return nil, err
			}
			avisos = append(avisos, mais...)
		}
		return avisos, nil
	})
	if err != nil {
		slog.ErrorContext(ctx, "cobrança: assinatura não reavaliada", "tenant", empresa, "err", err)
		return err
	}
	s.cancelarNoProvedor(ctx, canceladas)
	return nil
}

// cobrar marca o vencido, avisa o passo da régua e restringe quem passou da carência, depois de consultar a cobrança (R11).
func (s *Service) cobrar(ctx context.Context, empresa uuid.UUID) error {
	hoje := s.hoje()
	var regua ReguaCobranca
	var devidas []*fatura
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) (err error) {
		if regua, err = lerRegua(ctx, tx); err != nil {
			return err
		}
		devidas, err = faturas(ctx, tx, `empresa_id = $1 AND estado IN ('aberta', 'vencida') AND vencimento <= $2`, empresa, hoje.AddDate(0, 0, -regua.RestringirDias))
		return err
	}); err != nil {
		return err
	}
	confirmadas := map[uuid.UUID]bool{} // vencidas além da carência que o provedor respondeu nesta passada
	if br.DiaUtil(hoje, "") {
		for _, f := range devidas {
			if f.Externo == "" {
				continue
			}
			if _, err := s.conferir(ctx, f); err != nil {
				slog.ErrorContext(ctx, "cobrança: sem resposta do provedor, acesso mantido", "fatura", f.ID, "err", err)
				s.marcarSemResposta(ctx, f.ID)
				if errors.Is(err, asaas.ErrLimite) {
					break
				}
				continue
			}
			confirmadas[f.ID] = true
		}
	}
	return s.mudarEmpresa(ctx, empresa, func(tx pgx.Tx, a *assinatura) ([]aviso, error) {
		if a == nil {
			return nil, nil
		}
		l, err := faturas(ctx, tx, `empresa_id = $1 AND estado IN ('aberta', 'vencida')`, empresa)
		if err != nil {
			return nil, err
		}
		isenta, err := s.isenta(ctx, tx, empresa)
		if err != nil || isenta {
			return nil, err
		}
		var avisos []aviso
		restringir := false
		for _, f := range l {
			atraso := dias(f.Vencimento, hoje)
			mudou := false
			if f.Estado == FaturaAberta && atraso > 0 {
				f.Estado, mudou = FaturaVencida, true
			}
			if br.DiaUtil(hoje, "") {
				passo, evento := passoDaRegua(a, f, atraso, regua)
				if passo != "" && f.Avisos[passo] == "" {
					f.Avisos[passo], mudou = data(hoje), true
					avisos = append(avisos, aviso{empresa: empresa, evento: evento, passo: passo, fatura: f})
				}
			}
			restringir = restringir || (confirmadas[f.ID] && atraso >= regua.RestringirDias)
			if mudou {
				if err := gravarFatura(ctx, tx, f); err != nil {
					return nil, err
				}
			}
		}
		if restringir && a.RestritaDesde == nil && a.Estado != AssinaturaCancelada {
			agora := s.Now()
			a.RestritaDesde, a.RestricaoMotivo = &agora, RestricaoAtraso
			avisos = append(avisos, aviso{empresa: empresa, evento: eventos.MensalidadeAcessoRestrito, motivo: RestricaoAtraso})
		}
		return avisos, nil
	})
}

// passoDaRegua é o aviso que cabe hoje para a fatura; vazio quando não há.
func passoDaRegua(a *assinatura, f *fatura, atraso int, r ReguaCobranca) (string, string) {
	falta := -atraso
	switch {
	case falta > r.AvisoAntesDias:
		if a.Ciclo == CicloAnual && a.PagoAte != nil && f.Tipo == TipoMensalidade && falta <= avisoRenovacaoDias {
			return passoRenovacao, eventos.MensalidadeAVencer
		}
	case falta > 0:
		return passoAntes, eventos.MensalidadeAVencer
	case atraso < r.AvisoDepoisDias:
		return passoVencimento, eventos.MensalidadeVencida
	default:
		return passoDepois, eventos.MensalidadeVencida
	}
	return "", ""
}

func (s *Service) marcarSemResposta(ctx context.Context, id uuid.UUID) {
	if err := s.db.SysTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE plataforma_faturas SET divergencia = 'sem_resposta', divergencia_em = coalesce(divergencia_em, now())
			WHERE id = $1 AND divergencia = ''`, id)
		return err
	}); err != nil {
		slog.ErrorContext(ctx, "cobrança: divergência não gravada", "err", err)
	}
}
