// Package jobs é o motor comum dos agendadores por empresa (resumo diário, relatórios agendados): um laço que acorda a cada intervalo,
// pergunta ao banco quais empresas têm trabalho na hora (função SECURITY DEFINER que só devolve ids, para o papel nitrous_sys) e roda
// o trabalho de cada empresa com o contexto do agendador, sob RLS. Quem usa decide a concessão por linha (várias réplicas podem rodar).
package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"nitrous/api/internal/platform/authctx"
	"nitrous/api/internal/platform/observ"
	"nitrous/api/internal/platform/registro"
)

// Proteger é o recover único das goroutines e rodadas de fundo: use com `defer jobs.Proteger(ctx, rotulo, aoPanico, attrs...)`
// (precisa ser o próprio adiado, senão o recover não pega). Um pânico vira log (rotulo, a pilha e attrs) e aviso no Sentry
// (observ.Panico, se o contexto o carrega) e nunca é relançado: um pânico de fundo não derruba o processo de todas as empresas.
// aoPanico, se houver, roda depois do registro (limpar estado, devolver erro por um resultado nomeado).
func Proteger(ctx context.Context, rotulo string, aoPanico func(valor any), attrs ...any) {
	r := recover()
	if r == nil {
		return
	}
	slog.ErrorContext(ctx, rotulo, append([]any{"panic", fmt.Sprint(r), "stack", string(debug.Stack())}, attrs...)...)
	observ.Panico(ctx, rotulo, r)
	if aoPanico != nil {
		aoPanico(r)
	}
}

// Seguro roda fn e engole o pânico (registrado em log; sem contexto, não vai ao Sentry: prefira Go ou Proteger com ctx).
func Seguro(rotulo string, fn func()) {
	defer Proteger(context.Background(), rotulo, nil)
	fn()
}

// Go roda fn em outra goroutine com o pânico contido (log e Sentry). O ctx só carrega o observ e os ids do aviso:
// não cancela nada. Todo `go` de fundo do projeto passa por aqui (guarda de arquitetura em jobs/arquitetura_test.go).
// attrs (pares chave/valor do slog) entram no log do pânico.
func Go(ctx context.Context, rotulo string, fn func(), attrs ...any) {
	go func() { //jobs:ok implementação do Go
		defer Proteger(ctx, rotulo, nil, attrs...)
		fn()
	}()
}

// Rotina descreve uma rotina periódica de fundo: o rótulo (do log, do pânico e da rodada), o monitor de crons do Sentry (zero: sem
// check-in), quanto esperar antes da primeira rodada e o intervalo entre as seguintes.
type Rotina struct {
	Rotulo        string
	Monitor       observ.Monitor
	AtrasoInicial time.Duration
	Intervalo     time.Duration
	// ErroJaRegistrado: a rodada já registra os próprios erros (o erro continua indo ao check-in, mas Periodica não o repete no log).
	ErroJaRegistrado bool
}

// Periodica é o laço único das rotinas de fundo: espera AtrasoInicial, roda a rodada e repete a cada Intervalo até o contexto acabar.
// Com Monitor, a rodada leva o check-in do Sentry (Rodar); sem, é só Rodada. O pânico da rodada vira erro daquela rodada e o laço
// segue; o erro só é registrado, e não quando o contexto já acabou (desligamento). O canal fecha quando o laço termina.
func Periodica(ctx context.Context, r Rotina, rodada func(context.Context) error) <-chan struct{} {
	pronto := make(chan struct{})
	Go(ctx, r.Rotulo, func() {
		defer close(pronto)
		espera := r.AtrasoInicial
		for {
			// espera:ok este é o relógio do laço periódico (a variável espera é a duração; o auxiliar não cabe sem renomear)
			select {
			case <-ctx.Done():
				return
			case <-time.After(espera):
			}
			var err error
			op := registro.Tarefa(ctx, r.Rotulo) // um código de operação por rodada
			if r.Monitor.Slug == "" {
				err = Rodada(op, r.Rotulo, rodada)
			} else {
				err = Rodar(op, r.Rotulo, r.Monitor, func() error { return rodada(op) })
			}
			if err != nil && ctx.Err() == nil && !r.ErroJaRegistrado {
				slog.ErrorContext(op, r.Rotulo, "err", err)
			}
			espera = r.Intervalo
		}
	})
	return pronto
}

// Iniciar chama rodada a cada intervalo (a primeira, só depois de um intervalo), sem monitor, até o contexto acabar. O canal fecha
// quando o laço termina. Erro da rodada só é registrado.
func Iniciar(ctx context.Context, intervalo time.Duration, rotulo string, rodada func(context.Context) error) <-chan struct{} {
	return Periodica(ctx, Rotina{Rotulo: rotulo, AtrasoInicial: intervalo, Intervalo: intervalo}, rodada)
}

// Rodar é Rodada com o check-in do monitor de crons do Sentry (observ.RodarJob): o check-in fecha como erro e o pânico é contido.
func Rodar(ctx context.Context, rotulo string, monitor observ.Monitor, fn func() error) error {
	return Rodada(ctx, rotulo, func(ctx context.Context) error { return observ.RodarJob(ctx, monitor, fn) })
}

// Rodada roda uma rodada de um laço de fundo: o pânico vira erro daquela rodada e o laço segue para a próxima.
func Rodada(ctx context.Context, rotulo string, rodada func(context.Context) error) (err error) {
	defer Proteger(ctx, rotulo+": pânico na rodada", func(r any) { err = fmt.Errorf("pânico: %v", r) })
	return rodada(ctx)
}

// PorEmpresa executa consulta (SELECT tenant_id FROM função($1)) no pool sys e roda fn para cada empresa, com um principal de sistema
// daquela empresa. Uma empresa com erro não impede as outras; devolve o primeiro erro.
func PorEmpresa(ctx context.Context, sys *pgxpool.Pool, consulta string, agora time.Time, rotulo, nome string, fn func(ctx context.Context) error) error {
	rows, err := sys.Query(ctx, consulta, agora)
	if err != nil {
		return err
	}
	empresas, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	var primeiro error
	for _, id := range empresas {
		c := authctx.With(registro.NovaOperacao(ctx), authctx.Principal{TenantID: id, Nome: nome, Tipo: "sistema", Canal: "agendador"})
		if err := fn(c); err != nil {
			slog.ErrorContext(c, rotulo+": empresa", "tenant", id, "err", err)
			if primeiro == nil {
				primeiro = err
			}
		}
	}
	return primeiro
}
