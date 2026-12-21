package plataforma

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"nitrous/api/internal/platform/config"
)

// servidorAcimaDoTeto responde 200 com um JSON válido seguido de espaços até teto+1 bytes: dentro do teto seria lido inteiro,
// e o json.Decoder antigo com io.LimitReader o aceitava cortando o resto. Agora a resposta inteira passa do teto e é recusada.
func servidorAcimaDoTeto(t *testing.T, corpo string, teto int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(corpo + strings.Repeat(" ", teto+1-len(corpo))))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// ROB-43: Sentry, Docker e saldo da IA acima do teto viram «indisponível», nunca dado cortado.
func TestConsoleRecusaRespostaAcimaDoTeto(t *testing.T) {
	sentry := servidorAcimaDoTeto(t, `[{"shortId":"NITROUS-1","title":"x","count":"1"}]`, 2<<20)
	docker := servidorAcimaDoTeto(t, `[{"Id":"a","Names":["/nitrous-api"],"Image":"x:1","State":"running","Status":"Up"}]`, 4<<20)
	ia := servidorAcimaDoTeto(t, `{"is_available":true,"balance_infos":[{"currency":"USD","total_balance":"10.00"}]}`, 1<<16)
	s := &Service{cfg: config.Console{SentryToken: "tok", SentryOrg: "org", SentryProj: "proj", SentryURL: sentry.URL, DockerURL: docker.URL},
		deepseekKey: "chave", deepseekURL: ia.URL, Now: time.Now, httpCli: http.DefaultClient}
	if st := s.sentryProblemas(context.Background()); !st.Configurado || st.Disponivel || len(st.Problemas) != 0 {
		t.Fatalf("sentry acima do teto: %+v", st)
	}
	if l, ok := s.conteineres(context.Background()); ok || len(l) != 0 {
		t.Fatalf("docker acima do teto: %v %+v", ok, l)
	}
	if st := s.saldoDeepSeek(context.Background(), 1); !st.Configurado || st.Disponivel || st.Saldo != 0 {
		t.Fatalf("saldo acima do teto: %+v", st)
	}
}
