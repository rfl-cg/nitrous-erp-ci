package pacote

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/apperr"
	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/eventos"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/observ"
)

const (
	atrasoInicial = 45 * time.Second
	intervalo     = time.Hour
)

// Iniciar liga a rotina do envio automático: a primeira rodada sai pouco depois da subida e as seguintes, de hora em hora.
// O mês de cada empresa é reservado (ultimo_mes) antes de gerar, então rodar mais de uma instância ou mais de uma vez por hora não repete o envio.
func (s *Service) Iniciar(ctx context.Context) <-chan struct{} {
	return jobs.Periodica(ctx, jobs.Rotina{Rotulo: "pacote do contador: rodada", Monitor: observ.MonitorIntervalo("pacote-contador", intervalo, 15, 60), AtrasoInicial: atrasoInicial, Intervalo: intervalo}, func(ctx context.Context) error {
		return s.Rodar(ctx)
	})
}

// Rodar faz uma rodada agora.
func (s *Service) Rodar(ctx context.Context) error { return s.RodarEm(ctx, s.agora()) }

// RodarEm faz uma rodada como se fosse o instante dado (os testes usam).
func (s *Service) RodarEm(ctx context.Context, agora time.Time) error {
	rows, err := s.db.Sys.Query(ctx, `SELECT tenant_id FROM pacote_contador_config WHERE ativo`)
	if err != nil {
		return err
	}
	empresas, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	var primeiro error
	defer s.limparEmpresas(ctx)
	for _, id := range empresas {
		c := authctx.With(ctx, authctx.Principal{TenantID: id, Nome: "Pacote do contador (envio automático)", Tipo: "sistema", Canal: "agendador", TodasLojas: true, Perms: []string{Permissao}})
		if err := s.rodarEmpresa(c, agora); err != nil {
			slog.ErrorContext(ctx, "pacote do contador: empresa", "tenant", id, "err", err)
			if primeiro == nil {
				primeiro = err
			}
		}
	}
	return primeiro
}

// RodarEmpresaEm roda só a empresa da sessão (rota de teste).
func (s *Service) RodarEmpresaEm(ctx context.Context, agora time.Time) error {
	return s.rodarEmpresa(ctx, agora)
}

func (s *Service) rodarEmpresa(ctx context.Context, agora time.Time) error {
	var cfg linhaConfig
	var pacote time.Time
	var criado Pacote
	var vazio, devido bool
	// Reservar o mês (ultimo_mes) e registrar o pacote «gerando» é uma transação só: se o registro falha, a reserva volta junto e a
	// rodada seguinte tenta de novo; se o registro vale, nenhuma outra rodada repete o mês.
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		if cfg, err = lerConfig(ctx, tx, true); err != nil {
			return err
		}
		if !cfg.Ativo {
			return nil
		}
		if pacote, devido = vencido(cfg.Dia, cfg.ultimoMes, agora); !devido {
			return nil
		}
		if _, err = tx.Exec(ctx, `UPDATE pacote_contador_config SET ultimo_mes = $1 WHERE tenant_id = app_tenant()`, pacote.Format("2006-01-02")); err != nil {
			return err
		}
		criado, vazio, err = s.registrar(ctx, tx, pacote, cfg.LojaIDs, cfg.Conteudo, "automatico", ComoAutomatico, cfg.Email)
		return err
	})
	if err != nil {
		devido = false
		var ae *apperr.Error
		if errors.As(err, &ae) && ae.Kind == apperr.KindConflict {
			return nil // há um pacote sendo gerado na empresa: nada foi reservado, a próxima rodada tenta de novo
		}
		if pacote.IsZero() {
			return err
		}
		// Erro que não passa sozinho (loja apagada, por exemplo): fecha o mês com a falha no histórico e avisa, em vez de repetir toda hora.
		s.registrarFalhaAutomatica(ctx, pacote, apperrMsg(err))
		return err
	}
	if devido {
		s.disparar(ctx, criado, vazio, cfg.CopiaPara, false)
	}
	return nil
}

// registrarFalhaAutomatica deixa no histórico (e no sino) o mês que o envio automático não conseguiu montar.
func (s *Service) registrarFalhaAutomatica(ctx context.Context, mes time.Time, motivo string) {
	id := uuid.Must(uuid.NewV7())
	err := s.db.Tx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE pacote_contador_config SET ultimo_mes = $1 WHERE tenant_id = app_tenant()`, mes.Format("2006-01-02")); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO pacotes_contador (id, tenant_id, mes, origem, como, status, erro, ator_nome) VALUES ($1, app_tenant(), $2, 'automatico', 'automatico', 'falhou', $3, $4)`,
			id, mes.Format("2006-01-02"), motivo, authctx.Atual(ctx).Nome)
		return err
	})
	if err != nil {
		slog.ErrorContext(ctx, "pacote do contador: registrar a falha", "erro", err)
		return
	}
	s.avisar(ctx, id, eventos.PacoteContadorFalhou, nomeMes(mes), motivo)
}

// limparEmpresas apaga o histórico e os ZIP que passaram de 12 meses, empresa por empresa (o papel nitrous_sys só enxerga quais
// têm pacote vencido; a leitura e o apagamento são sob RLS).
func (s *Service) limparEmpresas(ctx context.Context) {
	rows, err := s.db.Sys.Query(ctx, `SELECT DISTINCT tenant_id FROM pacotes_contador`)
	if err != nil {
		slog.WarnContext(ctx, "pacote do contador: listar empresas para limpar", "erro", err)
		return
	}
	empresas, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return
	}
	for _, id := range empresas {
		s.limpar(authctx.With(ctx, authctx.Principal{TenantID: id, Nome: "Pacote do contador (limpeza)", Tipo: "sistema", Canal: "agendador", TodasLojas: true, Perms: []string{Permissao}}))
	}
}
