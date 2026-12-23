package db

import (
	"errors"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

// SQLSTATEs do Postgres que o código reconhece. Este pacote é o único lugar que os escreve: o teste de arquitetura
// reprova qualquer literal de SQLSTATE fora dele (use db.Violou com estas constantes).
const (
	PGLockIndisponivel  = "55P03" // lock_not_available: SELECT ... FOR UPDATE NOWAIT não conseguiu o lock
	PGConsultaCancelada = "57014" // query_canceled: statement_timeout estourou
	PGChaveEstrangeira  = "23503" // foreign_key_violation
	PGFalhaSerializacao = "40001" // serialization_failure: outra transação gravou a linha depois do snapshot (REPEATABLE READ)
	PGDeadlock          = "40P01" // deadlock_detected
	PGCheck             = "23514" // check_violation
	PGSomenteLeitura    = "25006" // read_only_sql_transaction: gravação numa transação só de leitura (acesso de suporte, CD-17)
	PGParametroInvalido = "22023" // invalid_parameter_value
	// PGTetoGrupo é próprio do Nitrous: app_grupo_vincular_membro (migration 1130) o levanta quando o grupo econômico já está no teto.
	PGTetoGrupo = "NG001"
	// PGChatOcupado é próprio do Nitrous: app_telegram_vincular (migration 1479) o levanta quando o chat do Telegram já é de outra pessoa.
	PGChatOcupado = "NT001"
	// PGEquipeCiclo é próprio do Nitrous: app_equipes_ciclo (migration 1603, PERM-04) o levanta quando uma equipe viraria filha dela mesma ou de uma descendente.
	PGEquipeCiclo = "NE001"
)

// Violou diz se err (mesmo embrulhado com %w) é um erro do Postgres com algum dos SQLSTATE dados.
func Violou(err error, codigo ...string) bool {
	var pg *pgconn.PgError
	if !errors.As(err, &pg) {
		return false
	}
	for _, c := range codigo {
		if pg.Code == c {
			return true
		}
	}
	return false
}

// ClasseDeDado diz se err é um erro do Postgres das classes 22 (dado inválido) ou 23 (violação de integridade).
func ClasseDeDado(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && (strings.HasPrefix(pg.Code, "22") || strings.HasPrefix(pg.Code, "23"))
}
