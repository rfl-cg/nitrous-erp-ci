package plataforma

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"nitrous/api/internal/platform/authctx"
)

func TestRedeDeLimitesEFormatos(t *testing.T) {
	for entrada, quer := range map[string]string{
		"::ffff:203.0.113.7": "203.0.113.7/32", // IPv4 escrito como IPv6 vale como IPv4
		"203.0.113.9/24":     "203.0.113.0/24",
		"2001:db8:1::/48":    "2001:db8:1::/48",
	} {
		if p, msg := redeDe(entrada); msg != "" || p.String() != quer {
			t.Errorf("%s: %s %q", entrada, p, msg)
		}
	}
	for _, recusada := range []string{"2001:db8::/47", "203.0.0.0/15", "::ffff:10.0.0.1"} {
		if _, msg := redeDe(recusada); msg == "" {
			t.Errorf("%s devia ser recusada", recusada)
		}
	}
}

// Anual em 29 de fevereiro: nos anos comuns vence no dia 28 e volta ao 29 no bissexto.
func TestProximaDataAnualDe29DeFevereiro(t *testing.T) {
	d := time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC)
	for _, quer := range []string{"2029-02-28", "2030-02-28", "2031-02-28", "2032-02-29"} {
		d = proximaData(d, 12, 29)
		if got := d.Format("2006-01-02"); got != quer {
			t.Fatalf("próxima: %s, esperada %s", got, quer)
		}
	}
}

func TestSessaoDeSuporteNaoAceitaTermos(t *testing.T) {
	p := authctx.Principal{Tipo: "usuario", TenantID: uuid.New(), UserID: uuid.New()}
	if _, ok := pessoaQueAceita(authctx.With(context.Background(), p)); !ok {
		t.Fatal("o usuário comum aceita os termos")
	}
	p.Suporte = &authctx.SessaoSuporte{}
	if _, ok := pessoaQueAceita(authctx.With(context.Background(), p)); ok {
		t.Fatal("o acesso de suporte não aceita termos por ninguém")
	}
}
