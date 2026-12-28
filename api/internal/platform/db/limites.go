package db

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"nitrous/api/internal/platform/apperr"
)

// ROB-23: uma consulta lenta ou uma transação esquecida segura conexão do pool e trava a fila dos outros.
// Os limites abaixo valem em toda conexão dos dois pools; trabalho longo e legítimo pede um prazo maior com Prazo.

// Padrões dos limites (0 desliga o limite).
const (
	PadraoStatementTimeout = 60 * time.Second
	PadraoIdleTxTimeout    = 60 * time.Second
	PadraoLockTimeout      = 15 * time.Second
)

// pgStatementTimeout (57014, query_canceled) é o SQLSTATE que o Postgres devolve quando statement_timeout estoura.
// Fica aqui porque este pacote é o único lugar que escreve SQLSTATE (guarda do DUP-38).
const pgStatementTimeout = "57014"

// Limites são os prazos do banco por sessão. Zero em um campo não define o parâmetro (sem limite).
type Limites struct {
	Statement time.Duration // statement_timeout: tempo máximo de uma consulta
	IdleTx    time.Duration // idle_in_transaction_session_timeout: transação aberta e parada
	Lock      time.Duration // lock_timeout: espera por lock de outra transação
}

// LimitesPadrao devolve os padrões de produção (60 s, 60 s e 15 s).
func LimitesPadrao() Limites {
	return Limites{Statement: PadraoStatementTimeout, IdleTx: PadraoIdleTxTimeout, Lock: PadraoLockTimeout}
}

// aplicar escreve os limites em RuntimeParams, sem sobrescrever o que a URL de conexão já trouxer.
func (l Limites) aplicar(rp map[string]string) {
	for nome, d := range map[string]time.Duration{"statement_timeout": l.Statement, "idle_in_transaction_session_timeout": l.IdleTx, "lock_timeout": l.Lock} {
		if _, ok := rp[nome]; !ok && d > 0 {
			rp[nome] = ms(d)
		}
	}
}

func ms(d time.Duration) string { return strconv.FormatInt(d.Milliseconds(), 10) + "ms" }

// Prazo dá à transação em curso um prazo próprio (SET LOCAL, vale até o fim dela) para trabalho longo e legítimo:
// SPED, importações e prévias de migração. statement é o máximo de cada consulta; idleTx, o de espera entre consultas
// (por exemplo, enquanto a prévia busca a página seguinte na API de fora). Zero deixa o limite como está.
func Prazo(ctx context.Context, tx pgx.Tx, statement, idleTx time.Duration) error {
	for _, l := range []struct {
		nome string
		d    time.Duration
	}{{"statement_timeout", statement}, {"idle_in_transaction_session_timeout", idleTx}} { // ordem fixa: as duas chamadas saem sempre na mesma ordem (ROB-78)
		if l.d <= 0 {
			continue
		}
		if _, err := tx.Exec(ctx, "SELECT set_config($1, $2, true)", l.nome, ms(l.d)); err != nil {
			return err
		}
	}
	return nil
}

// estouroDeLimite converte o estouro do statement_timeout ou do lock_timeout em 503 com Retry-After (o pedido pode
// estar certo; o banco só estava ocupado). Cancelamento pedido pelo cliente e o NOWAIT (55P03 sem lock_timeout) ficam como estão.
func estouroDeLimite(err error) error {
	var pg *pgconn.PgError
	if !errors.As(err, &pg) {
		return nil
	}
	switch {
	case pg.Code == pgStatementTimeout && strings.Contains(pg.Message, "statement timeout"),
		pg.Code == PGLockIndisponivel && strings.Contains(pg.Message, "lock timeout"):
		return apperr.Indisponivel("O servidor excedeu o tempo de resposta desta solicitação. Tente novamente em instantes.", 30*time.Second)
	}
	return nil
}

// LimitesEmSegundos monta os Limites das variáveis NITROUS_DB_*_TIMEOUT (em segundos; 0 desliga).
func LimitesEmSegundos(statement, idleTx, lock int) Limites {
	s := func(n int) time.Duration { return time.Duration(n) * time.Second }
	return Limites{Statement: s(statement), IdleTx: s(idleTx), Lock: s(lock)}
}
