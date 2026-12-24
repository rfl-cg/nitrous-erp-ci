package dbtest

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// Padrões do banco de teste do compose de dev (porta 5433). A CI e o scripts/test-api.sh passam as variáveis; sem elas, valem estes.
const (
	urlAdminPadrao = "postgres://nitrous:nitrous@localhost:5433/nitrous_test?sslmode=disable"
	urlAppPadrao   = "postgres://nitrous_app:nitrous_app@localhost:5433/nitrous_test?sslmode=disable"
)

// URLs são as três conexões do banco de teste: o superusuário (migrations e preparo de dados), o papel da aplicação (com RLS) e o
// papel nitrous_sys (a conexão "Sys" da API em produção).
type URLs struct{ Admin, App, Sys string }

// Ambiente lê o ambiente do banco de teste: NITROUS_TEST_DATABASE_ADMIN_URL, NITROUS_TEST_DATABASE_URL e NITROUS_TEST_DATABASE_SYS_URL.
// Variável ausente ou vazia vale o padrão; a Sys sem variável é a App com o usuário trocado por nitrous_sys, assim os comandos de teste
// que só passam as duas URLs de sempre continuam servindo. É o único lugar que conhece esses nomes e padrões: o teste que abre o banco
// por conta própria chama aqui (o guarda scripts/check-go-testes.mjs reprova a URL escrita à mão).
func Ambiente() URLs {
	u := URLs{
		Admin: ambiente("NITROUS_TEST_DATABASE_ADMIN_URL", urlAdminPadrao),
		App:   ambiente("NITROUS_TEST_DATABASE_URL", urlAppPadrao),
	}
	u.Sys = ambiente("NITROUS_TEST_DATABASE_SYS_URL", strings.Replace(u.App, "nitrous_app:nitrous_app@", "nitrous_sys:nitrous_sys@", 1))
	return u
}

func ambiente(chave, padrao string) string {
	if v := os.Getenv(chave); v != "" {
		return v
	}
	return padrao
}

// Exigir é o Ambiente para o teste que não tem como seguir sem banco: pula («banco de teste ausente») só quando ninguém configurou
// o banco (variável de administrador ausente) e o padrão do compose de dev não responde. Com a variável definida (CI, test-api.sh),
// o teste segue e falha de verdade se o banco estiver fora, como os testes que não pulam.
func Exigir(t testing.TB) URLs {
	t.Helper()
	u := Ambiente()
	if os.Getenv("NITROUS_TEST_DATABASE_ADMIN_URL") == "" && !responde(u.Admin) {
		t.Skip("banco de teste ausente")
	}
	return u
}

func responde(url string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	c, err := pgx.Connect(ctx, url)
	if err != nil {
		return false
	}
	_ = c.Close(ctx)
	return true
}
