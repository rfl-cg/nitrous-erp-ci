// Package retencao é o registro único das rotinas que apagam dado velho (DB-01): cada rotina declara nome, tabelas, regra,
// intervalo e atraso inicial, e UM agendador roda todas, com check-in de cron no Sentry por rotina (mesmo padrão do O-03,
// observ.RodarJob) e contador de linhas apagadas. A regra de cada rotina continua no pacote dono da tabela; aqui ficam o
// agendamento, a observabilidade e a lista de tabelas que nunca podem ter retenção (protegidas.go).
package retencao

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"nitrous/api/internal/platform/db"
	"nitrous/api/internal/platform/espera"
	"nitrous/api/internal/platform/jobs"
	"nitrous/api/internal/platform/observ"
)

// LotePadrao é o tamanho de cada lote de exclusão: transações curtas, sem segurar trava por muito tempo.
const LotePadrao = 5000

var nomeValido = regexp.MustCompile(`^[a-z][a-z0-9-]{1,48}$`)

// Rotina descreve uma retenção. Executar apaga em lotes e devolve quantas linhas apagou (ou alterou, no caso de anonimização).
type Rotina struct {
	Nome      string        // identificador estável (vira o slug do monitor "retencao-<nome>" no Sentry)
	Tabelas   []string      // tabelas tocadas; nenhuma pode ser protegida (protegidas.go)
	Regra     string        // a regra em uma frase, para o documento e o log
	Intervalo time.Duration // entre rodadas; zero ou negativo desliga a rotina
	Atraso    time.Duration // espera antes da primeira rodada, depois da subida
	Excecao   string        // só para tabela de exceção autorizada (audit_log): a decisão que permite apagar dentro do prazo
	Executar  func(ctx context.Context) (int64, error)
}

// Estatistica é o que o registro guarda de cada rotina desde a subida.
type Estatistica struct {
	Rodadas  int64
	Apagadas int64
	Erros    int64
	Ultima   time.Time
	UltimoOK bool
}

type item struct {
	Rotina
	job jobs.Rotina // o laço periódico (platform/jobs) com o monitor de crons do Sentry da rotina
	est Estatistica
}

// Registro guarda as rotinas e o agendador.
type Registro struct {
	mu      sync.Mutex
	itens   []*item
	porNome map[string]*item
	db      *db.DB // quando presente, cada rodada trava a rotina por advisory lock (várias réplicas não rodam a mesma ao mesmo tempo)
}

func NovoRegistro() *Registro { return &Registro{porNome: map[string]*item{}} }

// ComTrava liga a trava entre réplicas: antes de cada rodada a rotina pega pg_try_advisory_lock numa conexão própria e, se outra
// réplica já a roda, pula a rodada.
func (r *Registro) ComTrava(d *db.DB) *Registro { r.db = d; return r }

// TempoMaximoRodada limita uma rodada: passado esse tempo o contexto da rotina é cancelado e a próxima rodada retoma.
var TempoMaximoRodada = 30 * time.Minute

// PausaEntreLotes dá folga ao banco entre dois lotes cheios; TempoMaximoLote é o statement_timeout de cada lote.
var (
	PausaEntreLotes = 100 * time.Millisecond
	TempoMaximoLote = 60 * time.Second
)

// travar devolve a função que solta a trava, ou ok=false se outra réplica está rodando a rotina.
func (r *Registro) travar(ctx context.Context, nome string) (liberar func(), ok bool, err error) {
	if r.db == nil {
		return func() {}, true, nil
	}
	conn, err := r.db.Sys.Acquire(ctx)
	if err != nil {
		return nil, false, err
	}
	var pegou bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtext($1))`, "retencao:"+nome).Scan(&pegou); err != nil || !pegou {
		conn.Release()
		return nil, false, err
	}
	return func() {
		c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if _, err := conn.Exec(c, `SELECT pg_advisory_unlock(hashtext($1))`, "retencao:"+nome); err != nil {
			conn.Conn().Close(c) // sem soltar a trava não devolvemos a conexão ao pool: fechá-la solta
		}
		conn.Release()
	}, true, nil
}

// Registrar valida e guarda a rotina. Rotina com intervalo zero fica desligada (não é registrada, não é erro).
func (r *Registro) Registrar(rot Rotina) error {
	if err := Validar(rot); err != nil {
		return err
	}
	if rot.Intervalo <= 0 {
		slog.Info("retencao: rotina desligada", "rotina", rot.Nome)
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ja := r.porNome[rot.Nome]; ja {
		return fmt.Errorf("retencao: rotina %q registrada duas vezes", rot.Nome)
	}
	margem := max(int64(rot.Intervalo/time.Minute)/4, 15)
	it := &item{Rotina: rot, job: jobs.Rotina{Rotulo: "retencao: " + rot.Nome, Monitor: observ.MonitorIntervalo("retencao-"+rot.Nome, rot.Intervalo, margem, 120),
		AtrasoInicial: rot.Atraso, Intervalo: rot.Intervalo, ErroJaRegistrado: true}}
	r.itens = append(r.itens, it)
	r.porNome[rot.Nome] = it
	return nil
}

// Validar confere a rotina sem registrá-la: nome, executor e tabelas fora da lista de protegidas.
func Validar(rot Rotina) error {
	if !nomeValido.MatchString(rot.Nome) {
		return fmt.Errorf("retencao: nome %q inválido", rot.Nome)
	}
	if rot.Executar == nil || len(rot.Tabelas) == 0 || rot.Regra == "" {
		return fmt.Errorf("retencao: rotina %q precisa de executor, tabelas e regra", rot.Nome)
	}
	for _, t := range rot.Tabelas {
		if motivo, protegida := Protegidas[t]; protegida {
			return fmt.Errorf("retencao: a tabela %q é protegida (%s) e não pode ter rotina de retenção (%s)", t, motivo, rot.Nome)
		}
		if just, ok := Excecoes[t]; ok && rot.Excecao == "" {
			return fmt.Errorf("retencao: a tabela %q só aceita rotina com a exceção declarada (%s)", t, just)
		}
	}
	return nil
}

// Rotinas devolve as rotinas registradas, em ordem de nome.
func (r *Registro) Rotinas() []Rotina {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Rotina, 0, len(r.itens))
	for _, it := range r.itens {
		out = append(out, it.Rotina)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Nome < out[j].Nome })
	return out
}

// Estatisticas devolve, por rotina, rodadas, linhas apagadas e erros desde a subida.
func (r *Registro) Estatisticas() map[string]Estatistica {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]Estatistica, len(r.itens))
	for _, it := range r.itens {
		out[it.Nome] = it.est
	}
	return out
}

// Rodar executa uma rotina agora (testes e operação), com check-in e contador como no agendador.
func (r *Registro) Rodar(ctx context.Context, nome string) (int64, error) {
	r.mu.Lock()
	it := r.porNome[nome]
	r.mu.Unlock()
	if it == nil {
		return 0, fmt.Errorf("retencao: rotina %q não registrada", nome)
	}
	return r.executar(ctx, it)
}

// executar roda a rotina com o check-in do monitor (uso manual: testes e operação). O agendador passa o check-in pelo
// jobs.Periodica e chama rodada direto.
func (r *Registro) executar(ctx context.Context, it *item) (n int64, err error) {
	err = jobs.Rodar(ctx, it.job.Rotulo, it.job.Monitor, func() (e error) { n, e = r.rodada(ctx, it); return e })
	return n, err
}

// rodada é uma rodada da rotina: trava entre réplicas, teto de tempo, contador e registro do erro.
func (r *Registro) rodada(ctx context.Context, it *item) (n int64, err error) {
	liberar, ok, err := r.travar(ctx, it.Nome)
	if err != nil {
		slog.ErrorContext(ctx, "retencao: trava da rotina", "rotina", it.Nome, "err", err)
		return 0, err
	}
	if !ok {
		slog.InfoContext(ctx, "retencao: outra réplica roda a rotina, rodada pulada", "rotina", it.Nome)
		return 0, nil
	}
	defer liberar()
	ctx, cancel := context.WithTimeout(ctx, TempoMaximoRodada)
	defer cancel()
	func() {
		defer jobs.Proteger(ctx, "retencao: pânico na rotina "+it.Nome, func(p any) { err = fmt.Errorf("pânico: %v", p) })
		n, err = it.Executar(ctx)
	}()
	r.mu.Lock()
	it.est.Rodadas++
	it.est.Apagadas += n
	it.est.Ultima = time.Now()
	it.est.UltimoOK = err == nil
	if err != nil {
		it.est.Erros++
	}
	r.mu.Unlock()
	switch {
	case err != nil && ctx.Err() == nil:
		observ.Falha(ctx, "retencao."+it.Nome, err)
		slog.ErrorContext(ctx, "retencao: rotina falhou", "rotina", it.Nome, "apagadas", n, "err", err)
	case n > 0:
		slog.InfoContext(ctx, "retencao: linhas excluídas", "rotina", it.Nome, "apagadas", n)
	}
	return n, err
}

// Iniciar liga o agendador: um só registro, com um laço do platform/jobs por rotina (uma purga lenta, como a do audit_log, não
// atrasa as horárias). Cada rotina espera o próprio atraso inicial, roda e reagenda, com o check-in do Sentry. O canal fecha
// quando todas pararam.
func (r *Registro) Iniciar(ctx context.Context) <-chan struct{} {
	pronto := make(chan struct{})
	r.mu.Lock()
	itens := append([]*item(nil), r.itens...)
	r.mu.Unlock()
	slog.InfoContext(ctx, "retencao: agendador ligado", "rotinas", len(itens))
	lacos := make([]<-chan struct{}, 0, len(itens))
	for _, it := range itens {
		lacos = append(lacos, jobs.Periodica(ctx, it.job, func(ctx context.Context) error {
			_, err := r.rodada(ctx, it)
			return err
		}))
	}
	jobs.Go(ctx, "retencao: agendador", func() {
		defer close(pronto)
		for _, l := range lacos {
			<-l
		}
	})
	return pronto
}

// EmLotes roda passo, cada vez numa transação nitrous_sys, até apagar menos que um lote: a base das rotinas de exclusão.
func EmLotes(ctx context.Context, d *db.DB, lote int, passo func(ctx context.Context, tx pgx.Tx, lote int) (int64, error)) (int64, error) {
	var total int64
	for ctx.Err() == nil {
		var n int64
		err := d.SysTx(ctx, func(tx pgx.Tx) error {
			// x:ok sql: duração constante em milissegundos
			if _, err := tx.Exec(ctx, fmt.Sprintf(`SET LOCAL statement_timeout = %d`, TempoMaximoLote.Milliseconds())); err != nil {
				return err
			}
			var err error
			n, err = passo(ctx, tx, lote)
			return err
		})
		total += n
		if err != nil || n < int64(lote) {
			return total, err
		}
		_ = espera.Dormir(ctx, PausaEntreLotes) // folga entre lotes cheios; cancelado: o laço confere o contexto e sai
	}
	return total, ctx.Err()
}

var identificador = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// Apagar devolve o executor padrão: apaga em lotes, entre empresas, as linhas de tabela (com coluna id) que cumprem
// condicao (SQL fixo, nunca montado com dado de fora). A policy sys_expurgar da migration repete o prazo no banco.
// maximo > 0 limita as linhas apagadas por rodada (o resto sai na próxima).
func Apagar(d *db.DB, tabela, condicao string, maximo int64) func(ctx context.Context) (int64, error) {
	if !identificador.MatchString(tabela) {
		panic("retencao: tabela inválida: " + tabela)
	}
	sql := fmt.Sprintf(`DELETE FROM %[1]s WHERE id IN (SELECT id FROM %[1]s WHERE %[2]s LIMIT $1)`, tabela, condicao)
	return func(ctx context.Context) (int64, error) {
		var feitas int64
		return EmLotes(ctx, d, LotePadrao, func(ctx context.Context, tx pgx.Tx, lote int) (int64, error) {
			if maximo > 0 && feitas >= maximo {
				return 0, nil
			}
			// x:ok sql: comandos fixos das rotinas de retenção, lote parametrizado
			tag, err := tx.Exec(ctx, sql, lote)
			feitas += tag.RowsAffected()
			return tag.RowsAffected(), err
		})
	}
}
